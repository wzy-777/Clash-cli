package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/wzy-777/Clash-cli/tui/internal/coreclient"
)

func TestConnectionSettingsDefaultsAndLegacyJSON(t *testing.T) {
	settings := defaultSettings()
	if settings.FindProcessMode != "off" {
		t.Fatalf("find process mode = %q, want off", settings.FindProcessMode)
	}
	if !settings.CloseConnectionsOnChange {
		t.Fatal("close connections on change must default to true")
	}
	if settings.OnlyStatisticsProxy {
		t.Fatal("only statistics must default to false")
	}

	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"mixed_port":7897}`), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.FindProcessMode != "off" || !loaded.CloseConnectionsOnChange {
		t.Fatalf("legacy settings = %+v", loaded)
	}
}

func TestApplyConnectionSettings(t *testing.T) {
	settings := defaultSettings()
	for _, testCase := range []struct {
		key, value string
		check      func(Settings) bool
	}{
		{"find-process-mode", "always", func(s Settings) bool { return s.FindProcessMode == "always" }},
		{"find-process-mode", "strict", func(s Settings) bool { return s.FindProcessMode == "strict" }},
		{"close-connections-on-change", "false", func(s Settings) bool { return !s.CloseConnectionsOnChange }},
		{"only-statistics-proxy", "true", func(s Settings) bool { return s.OnlyStatisticsProxy }},
	} {
		updated, err := ApplySetting(settings, testCase.key, testCase.value)
		if err != nil {
			t.Fatalf("%s=%s: %v", testCase.key, testCase.value, err)
		}
		if !testCase.check(updated) {
			t.Fatalf("%s=%s produced %+v", testCase.key, testCase.value, updated)
		}
		settings = updated
	}
	for _, testCase := range []struct{ key, value string }{
		{"find-process-mode", "sometimes"},
		{"close-connections-on-change", "maybe"},
		{"only-statistics-proxy", "maybe"},
	} {
		if _, err := ApplySetting(settings, testCase.key, testCase.value); err == nil {
			t.Fatalf("%s=%s was accepted", testCase.key, testCase.value)
		}
	}
}

type connectionRecordingBackend struct {
	coreclient.Backend

	changed bool
	closed  int
	reset   int
	traffic []bool
}

func (r *connectionRecordingBackend) Select(string, string) (coreclient.ChangeProxyResult, error) {
	return coreclient.ChangeProxyResult{Changed: r.changed}, nil
}

func (r *connectionRecordingBackend) CloseAllConnections() error {
	r.closed++
	return nil
}

func (r *connectionRecordingBackend) ResetConnections() error {
	r.reset++
	return nil
}

func (r *connectionRecordingBackend) Traffic(onlyStatisticsProxy bool) (coreclient.Traffic, error) {
	r.traffic = append(r.traffic, onlyStatisticsProxy)
	return coreclient.Traffic{}, nil
}

func (r *connectionRecordingBackend) TotalTraffic(onlyStatisticsProxy bool) (coreclient.Traffic, error) {
	r.traffic = append(r.traffic, onlyStatisticsProxy)
	return coreclient.Traffic{}, nil
}

func newConnectionRecordingApp(t *testing.T) (*App, *connectionRecordingBackend) {
	t.Helper()
	application := newTestApplication(t)
	profile := importTestProfile(t, application, "connection-settings")
	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.ActiveProfile = profile.Name
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	backend := &connectionRecordingBackend{}
	application.setClient(backend)
	return application, backend
}

func TestSelectClosesOrResetsConnections(t *testing.T) {
	application, backend := newConnectionRecordingApp(t)
	backend.changed = true

	if _, err := application.Select("Proxy", "Node"); err != nil {
		t.Fatal(err)
	}
	if backend.closed != 1 || backend.reset != 0 {
		t.Fatalf("close/reset = %d/%d, want 1/0", backend.closed, backend.reset)
	}

	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.CloseConnectionsOnChange = false
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.Select("Proxy", "Node"); err != nil {
		t.Fatal(err)
	}
	if backend.closed != 1 || backend.reset != 1 {
		t.Fatalf("close/reset = %d/%d, want 1/1", backend.closed, backend.reset)
	}

	backend.changed = false
	if _, err := application.Select("Proxy", "Node"); err != nil {
		t.Fatal(err)
	}
	if backend.closed != 1 || backend.reset != 1 {
		t.Fatalf("unchanged selection closed/reset: %d/%d", backend.closed, backend.reset)
	}
}

func TestTrafficUsesStatisticsSetting(t *testing.T) {
	application, backend := newConnectionRecordingApp(t)
	if _, err := application.Traffic(); err != nil {
		t.Fatal(err)
	}
	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.OnlyStatisticsProxy = true
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.Traffic(); err != nil {
		t.Fatal(err)
	}
	if _, err := application.TotalTraffic(); err != nil {
		t.Fatal(err)
	}
	want := []bool{false, true, true}
	if len(backend.traffic) != len(want) {
		t.Fatalf("traffic calls = %v, want %v", backend.traffic, want)
	}
	for index := range want {
		if backend.traffic[index] != want[index] {
			t.Fatalf("traffic calls = %v, want %v", backend.traffic, want)
		}
	}
}
