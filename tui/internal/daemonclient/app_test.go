package daemonclient

import (
	"context"
	"net"
	"reflect"
	"testing"
	"time"

	"core"

	"github.com/wzy-777/Clash-cli/tui/internal/app"
	"github.com/wzy-777/Clash-cli/tui/internal/control"
	"github.com/wzy-777/Clash-cli/tui/internal/coreclient"
)

func newTestApp(t *testing.T) (*App, *control.FakeBackend) {
	t.Helper()
	application, fake, _ := newTestAppServer(t)
	return application, fake
}

func newTestAppServer(t *testing.T) (*App, *control.FakeBackend, *control.Server) {
	t.Helper()
	serverConn, clientConn := net.Pipe()
	fake := control.NewFakeBackend()
	fake.SettingsValue = app.Settings{MixedPort: 7890, Mode: "rule", TunStack: "gvisor", ActiveProfile: "demo"}
	fake.StatusValue = app.Status{
		Settings:      fake.SettingsValue,
		ActiveProfile: "demo",
		DataDir:       "/data/demo",
	}
	fake.ProfilesValue = []app.Profile{{ID: "p1", Name: "demo", Custom: true}}
	fake.CustomProfileValue = app.Profile{ID: "p2", Name: "custom", Custom: true}
	fake.CustomDocumentValue = []byte("rules: []\n")
	fake.OverrideDocumentValue = []byte("enable: true\n")
	fake.RulesValue = []app.Rule{{Type: "MATCH", Target: "DIRECT", Raw: "MATCH,DIRECT"}}
	fake.DelayValue = &core.Delay{Name: "node", Url: "https://group.example/204", Value: 42}
	fake.LocalProxyValue = app.LocalProxyResult{Name: "node", Added: true}
	fake.AutoUpdateProfile = app.Profile{ID: "p1", Name: "demo"}
	fake.AutoUpdateDueValue = true
	fake.WebDAVDueValue = true
	fake.BackupValue = app.BackupSummary{Path: "/remote/backup.zip", Profiles: 2}
	fake.OutboundIPValue = &core.OutboundIpResult{Url: "https://ipinfo.io/json", Body: "203.0.113.1"}
	fake.ServiceCheckValue = []core.ServiceCheckItem{{Name: "netflix", Status: "available"}}
	server := control.NewServer(fake)
	go func() { _ = server.ServeConn(serverConn) }()
	client := control.NewClient(clientConn, "")
	application, err := New(client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = application.Close()
	})
	return application, fake, server
}

func TestDaemonAppReadsStateAndProfiles(t *testing.T) {
	application, _ := newTestApp(t)
	if got := application.StorageDir(); got != "/data/demo" {
		t.Fatalf("StorageDir() = %q", got)
	}
	if got := application.GetSettings(); got.MixedPort != 7890 || got.Mode != "rule" {
		t.Fatalf("settings = %+v", got)
	}
	profiles, err := application.ListProfiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 1 || profiles[0].Name != "demo" {
		t.Fatalf("profiles = %+v", profiles)
	}
	profile, ok := application.ActiveProfile()
	if !ok || profile.ID != "p1" {
		t.Fatalf("active profile = %+v, %t", profile, ok)
	}
	if application.Running() {
		t.Fatal("Running() = true")
	}
}

func TestDaemonAppModifySettingsSendsOnlyChanges(t *testing.T) {
	application, fake := newTestApp(t)
	err := application.ModifySettings(func(settings app.Settings) app.Settings {
		settings.MixedPort = 8899
		settings.Tun = true
		settings.ExternalUI = true
		return settings
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := fake.Calls()
	keys := map[string]string{}
	for _, call := range calls {
		if call.Method == "ModifySetting" {
			keys[call.Args[0]] = call.Args[1]
		}
	}
	want := map[string]string{"mixed-port": "8899", "tun": "true", "external-ui": "true"}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("settings changes = %v, want %v", keys, want)
	}
}

func TestDaemonAppMapsOperations(t *testing.T) {
	application, fake := newTestApp(t)
	profile, err := application.CreateCustomProfile("custom")
	if err != nil || profile.ID != "p2" {
		t.Fatalf("CreateCustomProfile = %+v, %v", profile, err)
	}
	document, err := application.CustomProfileDocument("custom")
	if err != nil || string(document) != "rules: []\n" {
		t.Fatalf("CustomProfileDocument = %q, %v", document, err)
	}
	if err := application.ApplyCustomProfileDocument("custom", document); err != nil {
		t.Fatal(err)
	}
	overrideDocument, err := application.OverrideDocument("custom", "dns")
	if err != nil || string(overrideDocument) != "enable: true\n" {
		t.Fatalf("OverrideDocument = %q, %v", overrideDocument, err)
	}
	if err := application.ApplyOverrideDocument("custom", "dns", overrideDocument); err != nil {
		t.Fatal(err)
	}
	rules, err := application.Rules()
	if err != nil || len(rules) != 1 || rules[0].Target != "DIRECT" {
		t.Fatalf("Rules = %+v, %v", rules, err)
	}
	due := application.DueProfiles(time.Unix(1, 0))
	if len(due) != 1 || due[0].ID != "p1" {
		t.Fatalf("DueProfiles = %+v", due)
	}
	if !application.WebDAVBackupDue(time.Unix(1, 0)) {
		t.Fatal("WebDAVBackupDue = false")
	}
	summary, err := application.BackupToWebDAV(context.Background())
	if err != nil || summary.Profiles != 2 {
		t.Fatalf("BackupToWebDAV = %+v, %v", summary, err)
	}
	ip, err := application.OutboundIP("node", []string{"https://ipinfo.io/json"}, 10000)
	if err != nil || ip == nil || ip.Body != "203.0.113.1" {
		t.Fatalf("OutboundIP = %+v, %v", ip, err)
	}
	services, err := application.ServiceCheck("node", nil, 10000)
	if err != nil || len(services) != 1 || services[0].Name != "netflix" {
		t.Fatalf("ServiceCheck = %+v, %v", services, err)
	}
	delay, err := application.TestDelay("node", "https://group.example/204")
	if err != nil || delay == nil || delay.Value != 42 {
		t.Fatalf("TestDelay = %+v, %v", delay, err)
	}
	if err := application.GC(); err != nil {
		t.Fatal(err)
	}
	local, err := application.AddProxyToLocal("node")
	if err != nil || !local.Added || local.Name != "node" {
		t.Fatalf("AddProxyToLocal = %+v, %v", local, err)
	}
	if _, err := application.Proxies(); err != nil {
		t.Fatal(err)
	}
	if _, err := application.Traffic(); err != nil {
		t.Fatal(err)
	}
	if err := application.ResetTraffic(); err != nil {
		t.Fatal(err)
	}
	if err := application.NetworkChanged(); err != nil {
		t.Fatal(err)
	}
	if _, err := application.WatchRoute(true); err != nil {
		t.Fatal(err)
	}
	if _, err := application.CheckRoutes(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := application.Connections(); err != nil {
		t.Fatal(err)
	}
	if err := application.CloseConnection("c1"); err != nil {
		t.Fatal(err)
	}
	if err := application.CloseAllConnections(); err != nil {
		t.Fatal(err)
	}
	if err := application.Stop(); err != nil {
		t.Fatal(err)
	}
	calls := fake.Calls()
	found := map[string]bool{}
	for _, call := range calls {
		found[call.Method] = true
	}
	for _, method := range []string{
		"CreateCustomProfile",
		"CustomProfileDocument",
		"ApplyCustomProfileDocument",
		"OverrideDocument",
		"ApplyOverrideDocument",
		"Rules",
		"DueProfiles",
		"WebDAVBackupDue",
		"WebDAVBackup",
		"OutboundIP",
		"ServiceCheck",
		"TestDelay",
		"GC",
		"AddProxyToLocal",
		"Proxies",
		"Traffic",
		"ResetTraffic",
		"NetworkChanged",
		"WatchRoute",
		"CheckRoutes",
		"Connections",
		"CloseConnection",
		"CloseAllConnections",
		"Stop",
	} {
		if !found[method] {
			t.Fatalf("backend call %q is missing: %+v", method, calls)
		}
	}
}

func TestSettingsChangesCoverEveryKey(t *testing.T) {
	current := app.Settings{MixedPort: 1, Mode: "rule", LogLevel: "info", TunStack: "gvisor", TestURL: "https://a", DelayTestTimeout: 1, UpdateInterval: 24, WebDAVInterval: 24}
	updated := app.Settings{
		MixedPort: 2, Mode: "global", LogLevel: "debug", AllowLan: true, IPv6: true, Tun: true,
		TunStack: "system", SystemProxy: true, TestURL: "https://b", DelayTestTimeout: 2,
		SkipCertVerify: true, AutoUpdate: true, UpdateInterval: 48, WebDAVBackup: true, WebDAVInterval: 12,
		HideIP: true, ServiceOrder: []string{"netflix", "google"}, DisabledServices: []string{"google"},
		FindProcessMode: "always", CloseConnectionsOnChange: true, OnlyStatisticsProxy: true,
		Filters: []app.Filter{{Label: "HK", Regex: "hk"}},
	}
	changes := settingsChanges(current, updated)
	want := []settingChange{
		{"mixed-port", "2"},
		{"mode", "global"},
		{"log-level", "debug"},
		{"allow-lan", "true"},
		{"ipv6", "true"},
		{"tun", "true"},
		{"tun-stack", "system"},
		{"system-proxy", "true"},
		{"test-url", "https://b"},
		{"delay-timeout", "2"},
		{"skip-cert-verify", "true"},
		{"auto-update", "true"},
		{"update-interval", "48"},
		{"webdav-backup", "true"},
		{"webdav-interval", "12"},
		{"hide-ip", "true"},
		{"service-order", "netflix,google"},
		{"service-disabled", "google"},
		{"filters", `[{"label":"HK","regex":"hk"}]`},
		{"find-process-mode", "always"},
		{"close-connections-on-change", "true"},
		{"only-statistics-proxy", "true"},
	}
	if !reflect.DeepEqual(changes, want) {
		t.Fatalf("changes = %+v, want %+v", changes, want)
	}
	if len(settingsChanges(current, current)) != 0 {
		t.Fatal("identical settings produced changes")
	}
}

func TestDaemonAppHandshakeReportsCapabilities(t *testing.T) {
	application, _ := newTestApp(t)
	if application.ProtocolVersion() != control.ProtocolVersion {
		t.Fatalf("protocol version = %d", application.ProtocolVersion())
	}
	if !application.CapabilitiesKnown() {
		t.Fatal("capabilities were not discovered")
	}
	for _, method := range []string{
		control.MethodDNSClearCache,
		control.MethodProfilesProviderOptions,
		control.MethodWebDAVSettings,
	} {
		if !application.Supports(method) {
			t.Fatalf("daemon does not support %s", method)
		}
	}
	if application.Supports("no.such.method") {
		t.Fatal("unknown method reported as supported")
	}
}

func TestDaemonAppForwardsEventsAndInvalidatesCaches(t *testing.T) {
	application, _, server := newTestAppServer(t)
	payload := `{"settings":{"mixed_port":9999,"mode":"global"},"active_profile":"demo"}`
	server.Broadcast(coreclient.Event{Type: app.EventTypeSettingsChanged, Data: []byte(payload)})

	select {
	case event := <-application.Events():
		if event.Type != app.EventTypeSettingsChanged {
			t.Fatalf("event = %+v", event)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("settings event was not forwarded")
	}
	application.mu.RLock()
	if application.settings.MixedPort != 9999 {
		t.Fatalf("cached settings = %+v", application.settings)
	}
	application.mu.RUnlock()

	server.Broadcast(coreclient.Event{Type: app.EventTypeProfilesChanged, Data: []byte(`{"revision":7}`)})
	select {
	case <-application.Events():
	case <-time.After(2 * time.Second):
		t.Fatal("profiles event was not forwarded")
	}
	application.mu.RLock()
	if application.profiles != nil {
		t.Fatalf("profiles cache was not invalidated: %+v", application.profiles)
	}
	application.mu.RUnlock()
}

func TestDaemonAppEventChannelClosesOnDisconnect(t *testing.T) {
	application, _ := newTestApp(t)
	if err := application.client.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-application.Events():
			if !ok {
				if application.Running() {
					t.Fatal("Running() reported true after disconnect")
				}
				return
			}
		case <-deadline:
			t.Fatal("event channel did not close after disconnect")
		}
	}
}

func TestDaemonAppReconnectWithoutSocket(t *testing.T) {
	application, _ := newTestApp(t)
	if _, err := application.Reconnect(); err == nil {
		t.Fatal("reconnect without a socket succeeded")
	}
}
