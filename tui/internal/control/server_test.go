package control

import (
	"encoding/json"
	"errors"
	"net"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/wzy-777/Clash-cli/tui/internal/app"
	"github.com/wzy-777/Clash-cli/tui/internal/coreclient"
)

func startTestServer(t *testing.T, backend Backend) *Client {
	t.Helper()
	return serveClient(t, NewServer(backend))
}

func serveClient(t *testing.T, server *Server) *Client {
	t.Helper()
	serverConn, clientConn := net.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = server.ServeConn(serverConn)
	}()
	client := NewClient(clientConn, "")
	t.Cleanup(func() {
		_ = client.Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("server connection did not stop")
		}
	})
	return client
}

func TestServerDispatchesToFakeBackend(t *testing.T) {
	fake := NewFakeBackend()
	fake.SettingsValue = app.Settings{Mode: "global"}
	fake.ProxiesValue = coreclient.ProxiesData{All: []string{"group"}}
	client := startTestServer(t, fake)

	var settings settingsResult
	if err := client.Call(MethodSettingsSet, map[string]string{"key": "mode", "value": "global"}, &settings); err != nil {
		t.Fatal(err)
	}
	if settings.Settings.Mode != "global" {
		t.Fatalf("mode = %q", settings.Settings.Mode)
	}
	want := []Call{{Method: "ModifySetting", Args: []string{"mode", "global"}}}
	if calls := fake.Calls(); !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %+v, want %+v", calls, want)
	}

	fake.Reset()
	var proxies coreclient.ProxiesData
	if err := client.Call(MethodProxyList, nil, &proxies); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(proxies.All, []string{"group"}) {
		t.Fatalf("proxies = %+v", proxies)
	}
	want = []Call{{Method: "EnsureInspection"}, {Method: "Proxies"}}
	if calls := fake.Calls(); !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %+v, want %+v", calls, want)
	}
}

func TestServerErrorPropagation(t *testing.T) {
	fake := NewFakeBackend()
	fake.SetError("Start", &Error{Code: "state_error", Message: "boom"})
	client := startTestServer(t, fake)

	err := client.Call(MethodAppStart, nil, nil)
	var controlErr *Error
	if !errors.As(err, &controlErr) {
		t.Fatalf("error = %v", err)
	}
	if controlErr.Code != "state_error" || controlErr.Message != "boom" {
		t.Fatalf("error = %+v", controlErr)
	}

	fake.Reset()
	fake.SetError("Stop", errors.New("plain failure"))
	err = client.Call(MethodAppStop, nil, nil)
	if !errors.As(err, &controlErr) {
		t.Fatalf("error = %v", err)
	}
	if controlErr.Code != CodeRequestFailed || controlErr.Message != "plain failure" {
		t.Fatalf("error = %+v", controlErr)
	}

	fake.Reset()
	err = client.Call("no.such.method", nil, nil)
	if !errors.As(err, &controlErr) {
		t.Fatalf("error = %v", err)
	}
	if controlErr.Code != CodeNotImplemented {
		t.Fatalf("error = %+v", controlErr)
	}
	if calls := fake.Calls(); len(calls) != 0 {
		t.Fatalf("unknown method reached the backend: %+v", calls)
	}
}

func TestServerProfilesDeleteRequiresConfirmation(t *testing.T) {
	fake := NewFakeBackend()
	client := startTestServer(t, fake)

	err := client.Call(MethodProfilesDelete, map[string]any{"name": "alpha"}, nil)
	var controlErr *Error
	if !errors.As(err, &controlErr) || controlErr.Code != CodeConfirmationRequired {
		t.Fatalf("error = %v", err)
	}
	if calls := fake.Calls(); len(calls) != 0 {
		t.Fatalf("delete without yes reached the backend: %+v", calls)
	}
	if err := client.Call(MethodProfilesDelete, map[string]any{"name": "alpha", "yes": true}, nil); err != nil {
		t.Fatal(err)
	}
	want := []Call{{Method: "DeleteProfile", Args: []string{"alpha"}}, {Method: "Status"}}
	if calls := fake.Calls(); !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %+v, want %+v", calls, want)
	}
}

func TestServerBroadcastReachesOnlySubscribedClients(t *testing.T) {
	server := NewServer(NewFakeBackend())
	subscribed := serveClient(t, server)
	quiet := serveClient(t, server)

	var subscription SubscribeResult
	if err := subscribed.Call(MethodAppSubscribe, nil, &subscription); err != nil {
		t.Fatal(err)
	}
	if !subscription.Subscribed {
		t.Fatal("subscribe result did not confirm the subscription")
	}

	event := coreclient.Event{Type: "log", Data: json.RawMessage(`{"Payload":"broadcast"}`)}
	server.Broadcast(event)

	select {
	case received := <-subscribed.Events():
		if received.Type != event.Type || string(received.Data) != string(event.Data) {
			t.Fatalf("event = %+v", received)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("subscribed client did not receive the broadcast")
	}
	select {
	case received := <-quiet.Events():
		t.Fatalf("unsubscribed client received %+v", received)
	case <-time.After(150 * time.Millisecond):
	}

	for _, client := range []*Client{subscribed, quiet} {
		var pong struct {
			Pong bool `json:"pong"`
		}
		if err := client.Call(MethodDaemonPing, nil, &pong); err != nil {
			t.Fatal(err)
		}
		if !pong.Pong {
			t.Fatal("ping did not answer after a broadcast")
		}
	}
}

func TestServerUnsubscribeStopsBroadcast(t *testing.T) {
	server := NewServer(NewFakeBackend())
	client := serveClient(t, server)

	for range 2 {
		var subscription SubscribeResult
		if err := client.Call(MethodAppSubscribe, nil, &subscription); err != nil {
			t.Fatal(err)
		}
		if !subscription.Subscribed {
			t.Fatal("duplicate subscribe was not idempotent")
		}
	}
	server.Broadcast(coreclient.Event{Type: "log"})
	select {
	case <-client.Events():
	case <-time.After(2 * time.Second):
		t.Fatal("event was not delivered before unsubscribe")
	}

	for range 2 {
		if err := client.Call(MethodAppUnsubscribe, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	server.Broadcast(coreclient.Event{Type: "log"})
	select {
	case received := <-client.Events():
		t.Fatalf("event %+v was delivered after unsubscribe", received)
	case <-time.After(150 * time.Millisecond):
	}

	var subscription SubscribeResult
	if err := client.Call(MethodAppSubscribe, nil, &subscription); err != nil {
		t.Fatal(err)
	}
	server.Broadcast(coreclient.Event{Type: "log"})
	select {
	case <-client.Events():
	case <-time.After(2 * time.Second):
		t.Fatal("event was not delivered after re-subscribing")
	}
}

func TestServerSlowSubscriberDoesNotStallOthers(t *testing.T) {
	server := NewServer(NewFakeBackend())
	slowServerConn, slowClientConn := net.Pipe()
	slowDone := make(chan struct{})
	go func() {
		defer close(slowDone)
		_ = server.ServeConn(slowServerConn)
	}()
	t.Cleanup(func() {
		_ = slowClientConn.Close()
		select {
		case <-slowDone:
		case <-time.After(2 * time.Second):
			t.Error("slow connection did not stop")
		}
	})

	payload, err := json.Marshal(Request{ID: "slow", Method: MethodAppSubscribe})
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteFrame(slowClientConn, payload); err != nil {
		t.Fatal(err)
	}
	reply, err := ReadFrame(slowClientConn)
	if err != nil {
		t.Fatal(err)
	}
	var response Response
	if err := json.Unmarshal(reply, &response); err != nil {
		t.Fatal(err)
	}
	if response.Error != nil {
		t.Fatalf("subscribe failed: %+v", response.Error)
	}
	// Stop reading: the connection's event writer blocks on the next frame.

	fast := serveClient(t, server)
	var subscription SubscribeResult
	if err := fast.Call(MethodAppSubscribe, nil, &subscription); err != nil {
		t.Fatal(err)
	}

	broadcastDone := make(chan struct{})
	go func() {
		defer close(broadcastDone)
		for range 1000 {
			server.Broadcast(coreclient.Event{Type: "log"})
		}
	}()
	select {
	case <-broadcastDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Broadcast blocked on a subscriber that stopped reading")
	}

	select {
	case <-fast.Events():
	case <-time.After(2 * time.Second):
		t.Fatal("healthy subscriber did not receive the broadcast")
	}
	var pong struct {
		Pong bool `json:"pong"`
	}
	if err := fast.Call(MethodDaemonPing, nil, &pong); err != nil {
		t.Fatal(err)
	}
	if !pong.Pong {
		t.Fatal("server did not answer while a subscriber was stalled")
	}
}

func TestServerBroadcastWhileConnectionsClose(t *testing.T) {
	server := NewServer(NewFakeBackend())
	clients := make([]*Client, 4)
	for index := range clients {
		clients[index] = serveClient(t, server)
		if err := clients[index].Call(MethodAppSubscribe, nil, nil); err != nil {
			t.Fatal(err)
		}
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 500 {
			server.Broadcast(coreclient.Event{Type: "log"})
		}
	}()
	for _, client := range clients {
		_ = client.Close()
	}
	wg.Wait()

	late := serveClient(t, server)
	if err := late.Call(MethodAppSubscribe, nil, nil); err != nil {
		t.Fatal(err)
	}
	server.Broadcast(coreclient.Event{Type: "log"})
	select {
	case <-late.Events():
	case <-time.After(2 * time.Second):
		t.Fatal("server stopped broadcasting after connections closed")
	}
}

type blockingBackend struct {
	*FakeBackend
	started chan struct{}
	release chan struct{}
}

func (b *blockingBackend) Start() error {
	close(b.started)
	<-b.release
	return nil
}

func TestServerWaitWaitsForInflightHandlers(t *testing.T) {
	backend := &blockingBackend{
		FakeBackend: NewFakeBackend(),
		started:     make(chan struct{}),
		release:     make(chan struct{}),
	}
	server := NewServer(backend)
	client := serveClient(t, server)
	callErr := make(chan error, 1)
	go func() { callErr <- client.Call(MethodAppStart, nil, nil) }()
	<-backend.started

	waited := make(chan struct{})
	go func() { server.Wait(); close(waited) }()
	select {
	case <-waited:
		t.Fatal("Wait returned while a handler was still running")
	case <-time.After(50 * time.Millisecond):
	}

	close(backend.release)
	if err := <-callErr; err != nil {
		t.Fatal(err)
	}
	select {
	case <-waited:
	case <-time.After(2 * time.Second):
		t.Fatal("Wait did not return after the handler finished")
	}
}
