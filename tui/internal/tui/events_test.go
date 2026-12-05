package tui

import (
	"testing"

	"github.com/wzy-777/Clash-cli/tui/internal/app"
	"github.com/wzy-777/Clash-cli/tui/internal/coreclient"
)

func TestWaitEventClosedReturnsDisconnectMessage(t *testing.T) {
	events := make(chan coreclient.Event)
	close(events)
	message := waitEventCmd(events)()
	if _, ok := message.(eventChannelClosedMsg); !ok {
		t.Fatalf("message = %T, want eventChannelClosedMsg", message)
	}
}

func TestModelEntersReconnectStateOnClosedChannel(t *testing.T) {
	model := testModel(t)
	updated, cmd := model.Update(eventChannelClosedMsg{})
	next := updated.(*Model)
	if !next.disconnected {
		t.Fatal("model did not enter the disconnected state")
	}
	if next.err == "" {
		t.Fatal("model did not report the lost connection")
	}
	if cmd == nil {
		t.Fatal("model did not schedule a reconnect")
	}
}

func TestModelAppliesSettingsChangedEvent(t *testing.T) {
	model := testModel(t)
	event := coreclient.Event{
		Type: app.EventTypeSettingsChanged,
		Data: []byte(`{"settings":{"mixed_port":8123,"mode":"global","language":"en"},"active_profile":"demo"}`),
	}
	updated, _ := model.Update(eventMsg(event))
	next := updated.(*Model)
	if next.settings.MixedPort != 8123 || next.settings.Mode != "global" {
		t.Fatalf("settings = %+v", next.settings)
	}
	if next.activeProfile != "demo" {
		t.Fatalf("active profile = %q", next.activeProfile)
	}
}

func TestModelAppliesCoreStateEvent(t *testing.T) {
	model := testModel(t)
	payload := `{"running":true,"settings":{"mixed_port":7890},"active_profile":"demo"}`
	updated, _ := model.Update(eventMsg(coreclient.Event{
		Type: app.EventTypeCoreState,
		Data: []byte(payload),
	}))
	next := updated.(*Model)
	if !next.running || next.activeProfile != "demo" {
		t.Fatalf("running = %t, active = %q", next.running, next.activeProfile)
	}
}
