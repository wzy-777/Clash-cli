package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chen08209/flclash-tui/internal/catalog"
	"github.com/chen08209/flclash-tui/internal/coreclient"
)

func waitForEvent(t *testing.T, events <-chan coreclient.Event, eventType string) coreclient.Event {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case event, ok := <-events:
			if !ok {
				t.Fatalf("event channel closed before %s", eventType)
			}
			if event.Type == eventType {
				return event
			}
		case <-deadline:
			t.Fatalf("timed out waiting for %s", eventType)
		}
	}
}

func drainAppEvents(events <-chan coreclient.Event) {
	for {
		select {
		case <-events:
		default:
			return
		}
	}
}

func TestModifySettingPublishesSettingsChanged(t *testing.T) {
	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	drainAppEvents(application.Events())

	if _, err := application.ModifySetting("mode", "global"); err != nil {
		t.Fatal(err)
	}
	event := waitForEvent(t, application.Events(), EventTypeSettingsChanged)
	payload, ok := AppEventOf(event)
	if !ok || payload.Settings == nil || payload.Settings.Mode != "global" {
		t.Fatalf("event = %+v", payload)
	}
}

func TestCatalogMutationPublishesRevision(t *testing.T) {
	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	drainAppEvents(application.Events())

	if _, err := application.CreateCustomProfile("alpha"); err != nil {
		t.Fatal(err)
	}
	event := waitForEvent(t, application.Events(), EventTypeProfilesChanged)
	payload, ok := AppEventOf(event)
	if !ok || payload.Revision <= 0 {
		t.Fatalf("event = %+v", payload)
	}
	if got := application.CatalogRevision(); got != payload.Revision {
		t.Fatalf("catalog revision = %d, want %d", got, payload.Revision)
	}
}

func TestExternalSettingsWriteIsReconciled(t *testing.T) {
	dir := t.TempDir()
	application, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	drainAppEvents(application.Events())

	settings := defaultSettings()
	settings.Mode = "direct"
	settings.MixedPort = 8899
	data, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	application.reconcileExternalState()
	event := waitForEvent(t, application.Events(), EventTypeSettingsChanged)
	payload, ok := AppEventOf(event)
	if !ok || payload.Settings == nil || payload.Settings.Mode != "direct" {
		t.Fatalf("event = %+v", payload)
	}
	if got := application.GetSettings().MixedPort; got != 8899 {
		t.Fatalf("in-memory mixed port = %d", got)
	}
}

func TestExternalCatalogWriteIsReconciled(t *testing.T) {
	dir := t.TempDir()
	application, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	drainAppEvents(application.Events())

	previous := application.CatalogRevision()
	if _, err := application.catalog.Update(func(store *catalog.Store) error {
		store.Profiles = append(store.Profiles, catalog.Profile{
			ID:        catalog.NewID(),
			Label:     "external",
			Type:      catalog.ProfileTypeCustom,
			Order:     len(store.Profiles),
			Overrides: catalog.EmptyOverrides(),
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	application.reconcileExternalState()
	event := waitForEvent(t, application.Events(), EventTypeProfilesChanged)
	payload, ok := AppEventOf(event)
	if !ok || payload.Revision <= previous {
		t.Fatalf("event = %+v, previous = %d", payload, previous)
	}
}

func TestExternalConfigWritePublishesRulesChanged(t *testing.T) {
	dir := t.TempDir()
	application, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	drainAppEvents(application.Events())

	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("rules: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	application.reconcileExternalState()
	if event := waitForEvent(t, application.Events(), EventTypeRulesChanged); event.Type == "" {
		t.Fatal("empty rules event")
	}
}

func TestWorkGuardsRejectOverlappingRuns(t *testing.T) {
	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()

	application.updateRunning.Store(true)
	if _, err := application.UpdateProfile("demo"); err != ErrUpdateInProgress {
		t.Fatalf("update error = %v, want ErrUpdateInProgress", err)
	}
	application.updateRunning.Store(false)
	application.backupRunning.Store(true)
	if _, err := application.BackupToWebDAV(t.Context()); err != ErrBackupInProgress {
		t.Fatalf("backup error = %v, want ErrBackupInProgress", err)
	}
}
