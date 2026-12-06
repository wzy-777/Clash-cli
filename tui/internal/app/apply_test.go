package app

import "testing"

func TestApplySetting(t *testing.T) {
	settings := Settings{MixedPort: 7890, Mode: "rule", TestURL: "https://example.com"}
	updated, err := ApplySetting(settings, "mode", "global")
	if err != nil || updated.Mode != "global" {
		t.Fatalf("mode = %q, err = %v", updated.Mode, err)
	}
	if _, err := ApplySetting(settings, "mode", "nope"); err == nil {
		t.Fatal("invalid mode accepted")
	}
	if _, err := ApplySetting(settings, "mixed-port", "70000"); err == nil {
		t.Fatal("invalid port accepted")
	}
	updated, err = ApplySetting(settings, "allow-lan", "on")
	if err != nil || !updated.AllowLan {
		t.Fatalf("allow-lan = %v, err = %v", updated.AllowLan, err)
	}
	if _, err := ApplySetting(settings, "test-url", "not-a-url"); err == nil {
		t.Fatal("invalid test URL accepted")
	}
	updated, err = ApplySetting(settings, "auto-update", "true")
	if err != nil || !updated.AutoUpdate {
		t.Fatalf("auto-update = %v, err = %v", updated.AutoUpdate, err)
	}
	updated, err = ApplySetting(settings, "update-interval", "12")
	if err != nil || updated.UpdateInterval != 12 {
		t.Fatalf("update-interval = %d, err = %v", updated.UpdateInterval, err)
	}
	for _, invalid := range []string{"0", "-1", "100000", "daily"} {
		if _, err := ApplySetting(settings, "update-interval", invalid); err == nil {
			t.Fatalf("invalid update interval %q accepted", invalid)
		}
	}
}

func TestApplySettingInbound(t *testing.T) {
	settings := defaultSettings()
	updated, err := ApplySetting(settings, "http-port", "8080")
	if err != nil || updated.HTTPPort != 8080 {
		t.Fatalf("http-port = %d, err = %v", updated.HTTPPort, err)
	}
	updated, err = ApplySetting(updated, "socks-port", "1080")
	if err != nil || updated.SocksPort != 1080 {
		t.Fatalf("socks-port = %d, err = %v", updated.SocksPort, err)
	}
	updated, err = ApplySetting(updated, "redir-port", "1081")
	if err != nil || updated.RedirPort != 1081 {
		t.Fatalf("redir-port = %d, err = %v", updated.RedirPort, err)
	}
	if _, err := ApplySetting(updated, "tproxy-port", "1081"); err == nil {
		t.Fatal("tproxy-port accepted a conflicting port")
	}
	updated, err = ApplySetting(updated, "tproxy-port", "0")
	if err != nil || updated.TProxyPort != 0 {
		t.Fatalf("tproxy-port = %d, err = %v", updated.TProxyPort, err)
	}
	for _, value := range []string{"80", "49152", "70000", "nope"} {
		if _, err := ApplySetting(settings, "http-port", value); err == nil {
			t.Fatalf("http-port accepted %q", value)
		}
	}

	updated, err = ApplySetting(settings, "authentication", "true")
	if err != nil {
		t.Fatal(err)
	}
	if !updated.Authentication || updated.AuthUsername == "" || updated.AuthPassword == "" {
		t.Fatalf("authentication credentials were not generated: %+v", updated)
	}
	if credentials := updated.credentials(); len(credentials) != 1 {
		t.Fatalf("credentials = %v", credentials)
	}
	if _, err := ApplySetting(updated, "auth-username", ""); err == nil {
		t.Fatal("empty account accepted while authentication is enabled")
	}
	updated, err = ApplySetting(updated, "auth-username", "user:name")
	if err != nil || updated.AuthUsername != "username" {
		t.Fatalf("auth-username = %q, err = %v", updated.AuthUsername, err)
	}
}

func TestApplySettingExternalController(t *testing.T) {
	settings := defaultSettings()
	settings.ExternalControllerSecret = ""
	updated, err := ApplySetting(settings, "external-controller", "true")
	if err != nil {
		t.Fatal(err)
	}
	if !updated.ExternalController || updated.ExternalControllerSecret == "" {
		t.Fatalf("controller secret was not generated: %+v", updated)
	}
	if updated.ExternalControllerAddress != DefaultExternalControllerAddress {
		t.Fatalf("address = %q", updated.ExternalControllerAddress)
	}
	if _, err := ApplySetting(updated, "external-controller-secret", ""); err == nil {
		t.Fatal("empty controller secret accepted while enabled")
	}
	if _, err := ApplySetting(updated, "external-controller-address", "0.0.0.0"); err == nil {
		t.Fatal("address without a port accepted")
	}
	if _, err := ApplySetting(updated, "external-controller-address", "[::1]:9091"); err != nil {
		t.Fatalf("IPv6 loopback address rejected: %v", err)
	}
}

func TestApplySettingExternalUI(t *testing.T) {
	settings := defaultSettings()
	if _, err := ApplySetting(settings, "external-ui", "true"); err == nil {
		t.Fatal("dashboard accepted while the controller is disabled")
	}
	updated, err := ApplySetting(settings, "external-controller", "true")
	if err != nil {
		t.Fatal(err)
	}
	updated, err = ApplySetting(updated, "external-ui", "true")
	if err != nil {
		t.Fatal(err)
	}
	if !updated.ExternalUI {
		t.Fatal("dashboard was not enabled")
	}
	if _, err := ApplySetting(updated, "external-controller", "false"); err == nil {
		t.Fatal("controller was disabled while the dashboard is enabled")
	}
	updated, err = ApplySetting(updated, "external-ui", "false")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySetting(updated, "external-controller", "false"); err != nil {
		t.Fatalf("controller could not be disabled after the dashboard: %v", err)
	}
}

func TestApplySettingDocuments(t *testing.T) {
	settings := defaultSettings()
	updated, err := ApplySetting(settings, "hosts", "example.com: 1.2.3.4\nmulti.test: [5.6.7.8, 9.9.9.9]\n")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Hosts["example.com"] != "1.2.3.4" || updated.Hosts["multi.test"] != "5.6.7.8,9.9.9.9" {
		t.Fatalf("hosts = %+v", updated.Hosts)
	}
	if _, err := ApplySetting(settings, "hosts", "broken: [1"); err == nil {
		t.Fatal("invalid hosts YAML accepted")
	}

	updated, err = ApplySetting(settings, "app-dns", "nameserver:\n  - https://dns.example/query\nenhanced-mode: fake-ip\n")
	if err != nil || len(updated.AppDNS) != 2 {
		t.Fatalf("app-dns = %+v, err = %v", updated.AppDNS, err)
	}
	if _, err := ApplySetting(settings, "app-dns", "nameserver-policy: {example.com: 1.1.1.1}\n"); err == nil {
		t.Fatal("app-dns accepted a non-normal-profile key")
	}
	updated, err = ApplySetting(settings, "app-tun", "mtu: 9000\n")
	if err != nil || updated.AppTUN["mtu"] != 9000 {
		t.Fatalf("app-tun = %+v, err = %v", updated.AppTUN, err)
	}
	if _, err := ApplySetting(settings, "app-tun", "stack: system\n"); err == nil {
		t.Fatal("app-tun accepted a forced key")
	}
}

func TestApplySettingListsAndCoreOverrides(t *testing.T) {
	settings := defaultSettings()
	updated, err := ApplySetting(settings, "user-agents", "[agent-one/1, agent-two/2]")
	if err != nil || len(updated.UserAgents) != 2 {
		t.Fatalf("user-agents = %v, err = %v", updated.UserAgents, err)
	}
	updated, err = ApplySetting(updated, "user-agent", "agent-two/2")
	if err != nil || updated.UserAgent != "agent-two/2" {
		t.Fatalf("user-agent = %q, err = %v", updated.UserAgent, err)
	}
	if _, err := ApplySetting(updated, "user-agent", "unknown/1"); err == nil {
		t.Fatal("unknown user-agent accepted")
	}
	updated, err = ApplySetting(updated, "user-agent", "default")
	if err != nil || updated.UserAgent != "" {
		t.Fatalf("default user-agent = %q, err = %v", updated.UserAgent, err)
	}
	updated, err = ApplySetting(updated, "user-agents", "[\"agent-one/1\"]")
	if err != nil || len(updated.UserAgents) != 1 {
		t.Fatalf("user-agents = %v, err = %v", updated.UserAgents, err)
	}
	updated, err = ApplySetting(updated, "bypass-domain", "localhost, *.example.test")
	if err != nil || len(updated.BypassDomain) != 2 {
		t.Fatalf("bypass-domain = %v, err = %v", updated.BypassDomain, err)
	}
	updated, err = ApplySetting(updated, "geodata-loader", "standard")
	if err != nil || updated.GeodataLoader != "standard" {
		t.Fatalf("geodata-loader = %q, err = %v", updated.GeodataLoader, err)
	}
	updated, err = ApplySetting(updated, "interface-name-mode", "custom")
	if err == nil {
		t.Fatalf("custom interface mode accepted without a name: %+v", updated)
	}
	updated, err = ApplySetting(updated, "interface-name", "eth0")
	if err != nil {
		t.Fatal(err)
	}
	updated, err = ApplySetting(updated, "interface-name-mode", "custom")
	if err != nil || updated.InterfaceNameMode != "custom" {
		t.Fatalf("interface-name-mode = %q, err = %v", updated.InterfaceNameMode, err)
	}
	updated, err = ApplySetting(updated, "routing-mark", "4294967295")
	if err != nil || updated.RoutingMark != 4294967295 {
		t.Fatalf("routing-mark = %d, err = %v", updated.RoutingMark, err)
	}
	if _, err := ApplySetting(updated, "routing-mark", "-1"); err == nil {
		t.Fatal("negative routing-mark accepted")
	}
}

func TestApplyLanguageSetting(t *testing.T) {
	settings := defaultSettings()
	cases := map[string]string{
		"auto":    "auto",
		"en":      "en",
		"English": "en",
		"zh_CN":   "zh",
		"ja":      "ja",
		"ja_JP":   "ja",
		"ru":      "ru",
		"fr":      "fr",
		"es":      "es",
		"ko":      "ko",
	}
	for setting, want := range cases {
		updated, err := ApplySetting(settings, "language", setting)
		if err != nil || updated.Language != want {
			t.Fatalf("language %q = %q, err = %v, want %q", setting, updated.Language, err, want)
		}
	}
	if _, err := ApplySetting(settings, "language", "de"); err == nil {
		t.Fatal("invalid language accepted")
	}
}

func TestParseBool(t *testing.T) {
	for value, want := range map[string]bool{"true": true, "1": true, "on": true, "false": false, "0": false, "off": false} {
		got, err := parseBool(value)
		if err != nil || got != want {
			t.Fatalf("parseBool(%q) = %v, %v", value, got, err)
		}
	}
	if _, err := parseBool("maybe"); err == nil {
		t.Fatal("invalid boolean accepted")
	}
}

func TestModifySetting(t *testing.T) {
	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()

	updated, err := application.ModifySetting("mode", "global")
	if err != nil || updated.Mode != "global" {
		t.Fatalf("mode = %q, err = %v", updated.Mode, err)
	}
	saved, err := loadSettings(application.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Mode != "global" {
		t.Fatalf("persisted mode = %q", saved.Mode)
	}
	if _, err := application.ModifySetting("mode", "nope"); err == nil {
		t.Fatal("invalid mode accepted")
	}
	if _, err := application.ModifySetting("nope", "1"); err == nil {
		t.Fatal("unknown setting accepted")
	}
	if application.GetSettings().Mode != "global" {
		t.Fatalf("failed change altered settings: %q", application.GetSettings().Mode)
	}
}
