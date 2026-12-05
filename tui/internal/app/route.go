package app

import (
	"context"
	"time"

	"core"

	"github.com/chen08209/flclash-tui/internal/coreclient"
	"github.com/chen08209/flclash-tui/internal/platform"
)

var connectivityDebounce = 200 * time.Millisecond

type routeState struct {
	CoreEpoch    uint64
	RouteVersion uint64
	HostEpoch    uint64
	ChangedAt    time.Time
}

func (a *App) RouteState() core.RouteState {
	a.routeMu.Lock()
	defer a.routeMu.Unlock()
	return core.RouteState{CoreEpoch: a.route.CoreEpoch, RouteVersion: a.route.RouteVersion}
}

func (a *App) HostEpoch() uint64 {
	a.routeMu.Lock()
	defer a.routeMu.Unlock()
	return a.route.HostEpoch
}

func (a *App) WatchRoute(watch bool) (*core.RouteState, error) {
	state, err := a.activeClient().WatchRoute(watch)
	if err != nil {
		return nil, err
	}
	if state != nil {
		a.recordRouteState(*state)
	}
	return state, nil
}

func (a *App) CheckRoutes(routes [][]core.RouteHit) (*core.RouteCheck, error) {
	return a.activeClient().CheckRoutes(routes)
}

func (a *App) ResetTraffic() error {
	return a.activeClient().ResetTraffic()
}

func (a *App) NetworkChanged() error {
	return a.activeClient().NetworkChanged()
}

func (a *App) recordRouteState(state core.RouteState) {
	a.routeMu.Lock()
	moved := a.route.CoreEpoch != state.CoreEpoch || a.route.RouteVersion != state.RouteVersion
	a.route.CoreEpoch = state.CoreEpoch
	a.route.RouteVersion = state.RouteVersion
	a.route.ChangedAt = time.Now()
	hostEpoch := a.route.HostEpoch
	a.routeMu.Unlock()
	if moved {
		a.publishRouteChanged(state, hostEpoch)
	}
}

func (a *App) publishRouteChanged(state core.RouteState, hostEpoch uint64) {
	a.publishAppEvent(EventTypeRouteChanged, AppEvent{
		Route:     &state,
		HostEpoch: hostEpoch,
	})
}

func (a *App) handleRouteEvent(event coreclient.Event) {
	state, ok := event.RouteChanged()
	if !ok {
		return
	}
	a.recordRouteState(state)
}

func (a *App) handleNetworkChange() {
	if a.closed.Load() || !a.Running() {
		return
	}
	a.routeMu.Lock()
	a.route.HostEpoch++
	hostEpoch := a.route.HostEpoch
	state := core.RouteState{CoreEpoch: a.route.CoreEpoch, RouteVersion: a.route.RouteVersion}
	a.routeMu.Unlock()
	if err := a.activeClient().NetworkChanged(); err != nil {
		a.setNotice("network change: " + err.Error())
		return
	}
	a.publishRouteChanged(state, hostEpoch)
}

func (a *App) StartConnectivityWatch(ctx context.Context) {
	a.watchMu.Lock()
	if a.connectivityCancel != nil {
		a.watchMu.Unlock()
		return
	}
	watchCtx, cancel := context.WithCancel(ctx)
	a.connectivityCancel = cancel
	a.watchMu.Unlock()
	events := platform.WatchNetwork(watchCtx)
	a.watchWG.Add(1)
	go func() {
		defer a.watchWG.Done()
		a.connectivityLoop(watchCtx, events)
	}()
}

func (a *App) StopConnectivityWatch() {
	a.watchMu.Lock()
	cancel := a.connectivityCancel
	a.connectivityCancel = nil
	a.watchMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) connectivityLoop(ctx context.Context, events <-chan struct{}) {
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-events:
			if !ok {
				return
			}
		}
		timer := time.NewTimer(connectivityDebounce)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		for {
			select {
			case <-events:
				continue
			default:
			}
			break
		}
		a.handleNetworkChange()
	}
}

func (a *App) watchRouteLocked(watch bool) {
	if state, err := a.activeClient().WatchRoute(watch); err == nil && state != nil {
		a.recordRouteState(*state)
	}
}
