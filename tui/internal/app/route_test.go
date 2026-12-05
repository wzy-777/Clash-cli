package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"core"

	"github.com/wzy-777/Clash-cli/tui/internal/coreclient"
)

type routeTestBackend struct {
	coreclient.Backend

	mu           sync.Mutex
	networkCalls int
	resetCalls   int
	watchCalls   []bool
	checkRoutes  [][]core.RouteHit
	checkResult  *core.RouteCheck
}

func (b *routeTestBackend) SetupConfig(coreclient.Options, map[string]string) error {
	return nil
}

func (b *routeTestBackend) StartListener() error {
	return nil
}

func (b *routeTestBackend) StopListener() error {
	return nil
}

func (b *routeTestBackend) ResetTraffic() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.resetCalls++
	return nil
}

func (b *routeTestBackend) NetworkChanged() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.networkCalls++
	return nil
}

func (b *routeTestBackend) WatchRoute(watch bool) (*core.RouteState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.watchCalls = append(b.watchCalls, watch)
	return &core.RouteState{CoreEpoch: 1, RouteVersion: 1}, nil
}

func (b *routeTestBackend) CheckRoutes(routes [][]core.RouteHit) (*core.RouteCheck, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.checkRoutes = routes
	if b.checkResult != nil {
		return b.checkResult, nil
	}
	return &core.RouteCheck{Held: make([]bool, len(routes))}, nil
}

func (b *routeTestBackend) counts() (network, resets int, watches []bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.networkCalls, b.resetCalls, append([]bool(nil), b.watchCalls...)
}

func TestRouteChangedEventPublishesAppEvent(t *testing.T) {
	application := newTestApplication(t)
	application.running = true
	application.dispatchCoreEvents([]byte(
		`{"method":"message","arguments":[{"type":"routeChanged","data":{"core-epoch":4,"route-version":9}}]}`,
	))

	state := application.RouteState()
	if state.CoreEpoch != 4 || state.RouteVersion != 9 {
		t.Fatalf("route state = %+v", state)
	}
	deadline := time.After(time.Second)
	for {
		select {
		case event := <-application.Events():
			payload, ok := AppEventOf(event)
			if event.Type == EventTypeRouteChanged && ok {
				if payload.Route == nil || payload.Route.CoreEpoch != 4 || payload.Route.RouteVersion != 9 {
					t.Fatalf("route payload = %+v", payload.Route)
				}
				return
			}
		case <-deadline:
			t.Fatal("route change event was not published")
		}
	}
}

func TestConnectivityLoopDebouncesNetworkChanges(t *testing.T) {
	application := newTestApplication(t)
	backend := &routeTestBackend{}
	application.setClient(backend)
	application.running = true

	previousDebounce := connectivityDebounce
	connectivityDebounce = 20 * time.Millisecond
	defer func() { connectivityDebounce = previousDebounce }()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan struct{}, 4)
	done := make(chan struct{})
	go func() {
		defer close(done)
		application.connectivityLoop(ctx, events)
	}()
	events <- struct{}{}
	events <- struct{}{}

	deadline := time.After(time.Second)
	for {
		network, _, _ := backend.counts()
		if network == 1 {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("network change calls = %d", network)
		case <-time.After(5 * time.Millisecond):
		}
	}
	time.Sleep(20 * time.Millisecond)
	if network, _, _ := backend.counts(); network != 1 {
		t.Fatalf("network change calls = %d, want 1", network)
	}
	if application.HostEpoch() != 1 {
		t.Fatalf("host epoch = %d", application.HostEpoch())
	}
	cancel()
	<-done
}

func TestNetworkChangeIgnoredWhileStopped(t *testing.T) {
	application := newTestApplication(t)
	backend := &routeTestBackend{}
	application.setClient(backend)

	previousDebounce := connectivityDebounce
	connectivityDebounce = time.Millisecond
	defer func() { connectivityDebounce = previousDebounce }()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		application.connectivityLoop(ctx, events)
	}()
	events <- struct{}{}
	time.Sleep(20 * time.Millisecond)
	if network, _, _ := backend.counts(); network != 0 {
		t.Fatalf("network change calls = %d while stopped", network)
	}
	cancel()
	<-done
}

func TestStartResetsTrafficAndWatchesRoute(t *testing.T) {
	application := newTestApplication(t)
	profile := importTestProfile(t, application, "alpha")
	backend := &routeTestBackend{}
	application.setClient(backend)
	application.coreInitialized = true
	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.ActiveProfile = profile.Name
		return settings
	}); err != nil {
		t.Fatal(err)
	}

	if err := application.Start(); err != nil {
		t.Fatal(err)
	}
	_, resets, watches := backend.counts()
	if resets != 1 {
		t.Fatalf("reset calls after start = %d", resets)
	}
	if len(watches) != 1 || !watches[0] {
		t.Fatalf("route watches after start = %v", watches)
	}

	if err := application.Stop(); err != nil {
		t.Fatal(err)
	}
	_, resets, watches = backend.counts()
	if resets != 2 {
		t.Fatalf("reset calls after stop = %d", resets)
	}
	if len(watches) != 2 || watches[1] {
		t.Fatalf("route watches after stop = %v", watches)
	}
}

func TestCheckRoutesUsesActiveClient(t *testing.T) {
	application := newTestApplication(t)
	backend := &routeTestBackend{
		checkResult: &core.RouteCheck{CoreEpoch: 2, RouteVersion: 5, Held: []bool{false}},
	}
	application.setClient(backend)
	hit := core.RouteHit{Host: "example.com", Proxy: "node", Exit: "node"}
	check, err := application.CheckRoutes([][]core.RouteHit{{hit}})
	if err != nil {
		t.Fatal(err)
	}
	if check.CoreEpoch != 2 || len(check.Held) != 1 || check.Held[0] {
		t.Fatalf("check = %+v", check)
	}
	if len(backend.checkRoutes) != 1 || backend.checkRoutes[0][0] != hit {
		t.Fatalf("routes = %+v", backend.checkRoutes)
	}
}
