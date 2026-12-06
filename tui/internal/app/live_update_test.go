package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wzy-777/Clash-cli/tui/internal/coreclient"
)

type liveRecordingBackend struct {
	coreclient.Backend
	calls   []string
	updates []coreclient.UpdateParams
}

func (b *liveRecordingBackend) record(name string) {
	b.calls = append(b.calls, name)
}

func (b *liveRecordingBackend) SetupConfig(coreclient.Options, map[string]string) error {
	b.record("SetupConfig")
	return nil
}

func (b *liveRecordingBackend) UpdateConfig(params coreclient.UpdateParams) error {
	b.record("UpdateConfig")
	b.updates = append(b.updates, params)
	return nil
}

func (b *liveRecordingBackend) StopListener() error {
	b.record("StopListener")
	return nil
}

func liveTestApp(t *testing.T) (*App, *liveRecordingBackend) {
	t.Helper()
	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(application.Close)
	backend := &liveRecordingBackend{}
	application.setClient(backend)
	application.validate = func(string) error { return nil }
	source := filepath.Join(t.TempDir(), "profile.yaml")
	document := "proxies:\n  - {name: node, type: direct}\nproxy-groups:\n  - {name: group, type: select, proxies: [node]}\nrules:\n  - MATCH,group\n"
	if err := os.WriteFile(source, []byte(document), 0o600); err != nil {
		t.Fatal(err)
	}
	profile, err := application.ImportProfile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.ActiveProfile = profile.Name
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	application.running = true
	backend.calls = nil
	backend.updates = nil
	return application, backend
}

func TestModifySettingsPatchesLiveFields(t *testing.T) {
	application, backend := liveTestApp(t)
	err := application.ModifySettings(func(settings Settings) Settings {
		settings.Mode = "global"
		settings.LogLevel = "debug"
		settings.AllowLan = true
		settings.IPv6 = true
		settings.MixedPort = 7891
		settings.HTTPPort = 8080
		settings.SocksPort = 1080
		settings.TestURL = "https://example.test/generate_204"
		settings.SkipCertVerify = true
		settings.UnifiedDelay = false
		settings.TCPConcurrent = false
		settings.Authentication = true
		settings.AuthUsername = "user"
		settings.AuthPassword = "pass"
		settings.ExternalController = true
		settings.ExternalControllerAddress = "127.0.0.1:9091"
		settings.ExternalControllerSecret = "secret"
		settings.GeoAutoUpdate = true
		settings.GeoUpdateInterval = 12
		settings.GeoIPURL = "https://example.test/geoip.dat"
		return settings
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(backend.calls) != 1 || backend.calls[0] != "UpdateConfig" {
		t.Fatalf("calls = %v, want one UpdateConfig", backend.calls)
	}
	if len(backend.updates) != 1 {
		t.Fatalf("updates = %+v", backend.updates)
	}
	update := backend.updates[0]
	if update.Mode == nil || *update.Mode != "global" || update.LogLevel == nil || *update.LogLevel != "debug" {
		t.Fatalf("mode/log-level = %+v", update)
	}
	if update.MixedPort == nil || *update.MixedPort != 7891 ||
		update.Port == nil || *update.Port != 8080 ||
		update.SocksPort == nil || *update.SocksPort != 1080 {
		t.Fatalf("ports = %+v", update)
	}
	if update.AllowLan == nil || !*update.AllowLan || update.IPv6 == nil || !*update.IPv6 {
		t.Fatalf("allow-lan/ipv6 = %+v", update)
	}
	if update.UnifiedDelay == nil || *update.UnifiedDelay || update.TCPConcurrent == nil || *update.TCPConcurrent {
		t.Fatalf("delay/concurrency = %+v", update)
	}
	if update.Authentication == nil || len(*update.Authentication) != 1 || (*update.Authentication)[0] != "user:pass" {
		t.Fatalf("authentication = %+v", update.Authentication)
	}
	if update.ExternalController == nil || *update.ExternalController != "127.0.0.1:9091" ||
		update.Secret == nil || *update.Secret != "secret" {
		t.Fatalf("controller = %+v", update)
	}
	if update.Options == nil || update.Options.TestURL != "https://example.test/generate_204" ||
		!update.Options.SkipCertVerify {
		t.Fatalf("options = %+v", update.Options)
	}
	if update.GeoAutoUpdate == nil || !*update.GeoAutoUpdate ||
		update.GeoUpdateInterval == nil || *update.GeoUpdateInterval != 12 {
		t.Fatalf("geo settings = %+v", update)
	}
	if update.GeoXURL["geoip"] != "https://example.test/geoip.dat" {
		t.Fatalf("geo URLs = %v", update.GeoXURL)
	}
}

func TestModifySettingsReloadsConfigForDashboard(t *testing.T) {
	application, backend := liveTestApp(t)
	err := application.ModifySettings(func(settings Settings) Settings {
		settings.ExternalController = true
		settings.ExternalControllerSecret = "secret"
		settings.ExternalUI = true
		return settings
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(backend.calls) != 1 || backend.calls[0] != "SetupConfig" {
		t.Fatalf("calls = %v, want one SetupConfig", backend.calls)
	}
	data, err := os.ReadFile(application.configPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "external-ui: "+filepath.Join(application.DataDir, "ui")) {
		t.Fatalf("runtime config does not serve the dashboard directory:\n%s", data)
	}
}

func TestModifySettingsReloadsConfigOnlyFields(t *testing.T) {
	application, backend := liveTestApp(t)
	err := application.ModifySettings(func(settings Settings) Settings {
		settings.Hosts = map[string]string{"example.com": "1.2.3.4"}
		return settings
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(backend.calls) != 1 || backend.calls[0] != "SetupConfig" {
		t.Fatalf("calls = %v, want one SetupConfig", backend.calls)
	}
}
