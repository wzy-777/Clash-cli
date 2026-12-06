package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestWriteRuntimeConfigPatchesTopLevel(t *testing.T) {
	dir := t.TempDir()
	profilePath := filepath.Join(dir, "profile.yaml")
	configPath := filepath.Join(dir, "config.yaml")
	source := `mixed-port: 1
proxies:
  - name: node
    type: direct
proxy-groups:
  - name: group
    type: select
    proxies: [node]
`
	if err := os.WriteFile(profilePath, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	settings := defaultSettings()
	settings.MixedPort = 17890
	settings.AllowLan = true
	settings.Mode = "global"
	settings.LogLevel = "debug"
	settings.IPv6 = true
	settings.Tun = true
	settings.TunStack = "mixed"

	if err := writeRuntimeConfig(profilePath, configPath, settings); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		MixedPort int    `yaml:"mixed-port"`
		Port      int    `yaml:"port"`
		SocksPort int    `yaml:"socks-port"`
		AllowLan  bool   `yaml:"allow-lan"`
		Mode      string `yaml:"mode"`
		LogLevel  string `yaml:"log-level"`
		IPv6      bool   `yaml:"ipv6"`
		Proxies   []struct {
			Name string `yaml:"name"`
		} `yaml:"proxies"`
		Groups []struct {
			Name string `yaml:"name"`
		} `yaml:"proxy-groups"`
		Tun struct {
			Enable    bool     `yaml:"enable"`
			Device    string   `yaml:"device"`
			Stack     string   `yaml:"stack"`
			AutoRoute bool     `yaml:"auto-route"`
			DNSHijack []string `yaml:"dns-hijack"`
		} `yaml:"tun"`
	}
	if err := yaml.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	if config.MixedPort != 17890 || !config.AllowLan || config.Mode != "global" || config.LogLevel != "debug" || !config.IPv6 {
		t.Fatalf("unexpected config: %+v", config)
	}
	if config.Port != 0 || config.SocksPort != 0 {
		t.Fatalf("extra listeners were not disabled: %+v", config)
	}
	if len(config.Proxies) != 1 || config.Proxies[0].Name != "node" {
		t.Fatalf("proxies changed: %+v", config.Proxies)
	}
	if len(config.Groups) != 1 || config.Groups[0].Name != "group" {
		t.Fatalf("groups changed: %+v", config.Groups)
	}
	if !config.Tun.Enable || config.Tun.Device != "ClashCLI" || config.Tun.Stack != "mixed" || !config.Tun.AutoRoute {
		t.Fatalf("unexpected tun config: %+v", config.Tun)
	}
	if len(config.Tun.DNSHijack) != 1 || config.Tun.DNSHijack[0] != "any:53" {
		t.Fatalf("unexpected dns-hijack: %+v", config.Tun.DNSHijack)
	}
}

func TestWriteRuntimeConfigKeepsTunExtras(t *testing.T) {
	dir := t.TempDir()
	profilePath := filepath.Join(dir, "profile.yaml")
	configPath := filepath.Join(dir, "config.yaml")
	source := "tun:\n  enable: true\n  mtu: 9000\n"
	if err := os.WriteFile(profilePath, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	settings := defaultSettings()
	if err := writeRuntimeConfig(profilePath, configPath, settings); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Tun struct {
			Enable bool   `yaml:"enable"`
			MTU    int    `yaml:"mtu"`
			Stack  string `yaml:"stack"`
		} `yaml:"tun"`
	}
	if err := yaml.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	if config.Tun.Enable || config.Tun.MTU != 9000 || config.Tun.Stack != "gvisor" {
		t.Fatalf("unexpected tun config: %+v", config.Tun)
	}
}

func TestWriteRuntimeConfigAppliesSettings(t *testing.T) {
	dir := t.TempDir()
	profilePath := filepath.Join(dir, "profile.yaml")
	configPath := filepath.Join(dir, "config.yaml")
	source := `hosts:
  other.test: 8.8.8.8
interface-name: wlan0
external-controller: 0.0.0.0:9999
authentication: [profile:profile]
`
	if err := os.WriteFile(profilePath, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	settings := defaultSettings()
	settings.HTTPPort = 8080
	settings.SocksPort = 1080
	settings.Authentication = true
	settings.AuthUsername = "user"
	settings.AuthPassword = "pass"
	settings.ExternalController = true
	settings.ExternalControllerAddress = "127.0.0.1:9091"
	settings.ExternalControllerSecret = "secret"
	settings.ExternalUI = true
	settings.Hosts = map[string]string{"example.com": "1.2.3.4"}
	settings.UserAgent = "agent/1"
	settings.InterfaceNameMode = "custom"
	settings.InterfaceName = "eth0"
	settings.KeepAliveIdle = 20
	settings.KeepAliveInterval = 40
	settings.UnifiedDelay = false
	settings.TCPConcurrent = true
	settings.GeodataLoader = "standard"
	settings.BypassPrivateRoute = true

	if err := writeRuntimeConfig(profilePath, configPath, settings); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		HTTPPort       int            `yaml:"port"`
		SocksPort      int            `yaml:"socks-port"`
		Authentication []string       `yaml:"authentication"`
		Controller     string         `yaml:"external-controller"`
		Secret         string         `yaml:"secret"`
		ExternalUI     string         `yaml:"external-ui"`
		ExternalUIURL  string         `yaml:"external-ui-url"`
		GlobalUA       string         `yaml:"global-ua"`
		InterfaceName  string         `yaml:"interface-name"`
		KeepAliveIdle  int            `yaml:"keep-alive-idle"`
		UnifiedDelay   bool           `yaml:"unified-delay"`
		TCPConcurrent  bool           `yaml:"tcp-concurrent"`
		GeodataLoader  string         `yaml:"geodata-loader"`
		Hosts          map[string]any `yaml:"hosts"`
		DNS            struct {
			Enable     bool     `yaml:"enable"`
			Nameserver []string `yaml:"nameserver"`
		} `yaml:"dns"`
	}
	if err := yaml.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	if config.HTTPPort != 8080 || config.SocksPort != 1080 {
		t.Fatalf("ports = %d/%d", config.HTTPPort, config.SocksPort)
	}
	if len(config.Authentication) != 1 || config.Authentication[0] != "user:pass" {
		t.Fatalf("authentication = %v", config.Authentication)
	}
	if config.Controller != "127.0.0.1:9091" || config.Secret != "secret" {
		t.Fatalf("controller = %q/%q", config.Controller, config.Secret)
	}
	if config.ExternalUI != filepath.Join(dir, "ui") || config.ExternalUIURL != "" {
		t.Fatalf("external-ui = %q/%q", config.ExternalUI, config.ExternalUIURL)
	}
	if config.GlobalUA != "agent/1" || config.InterfaceName != "eth0" {
		t.Fatalf("global-ua/interface-name = %q/%q", config.GlobalUA, config.InterfaceName)
	}
	if config.KeepAliveIdle != 20 || config.UnifiedDelay || !config.TCPConcurrent || config.GeodataLoader != "standard" {
		t.Fatalf("core settings = %+v", config)
	}
	if !config.DNS.Enable || len(config.DNS.Nameserver) == 0 {
		t.Fatalf("baseline DNS was not injected: %+v", config.DNS)
	}
	if hosts, ok := config.Hosts["example.com"].([]any); !ok || len(hosts) != 1 || hosts[0] != "1.2.3.4" {
		t.Fatalf("hosts = %#v", config.Hosts)
	}
	if hosts, ok := config.Hosts["other.test"].(string); !ok || hosts != "8.8.8.8" {
		t.Fatalf("profile hosts were not preserved: %#v", config.Hosts)
	}
}

func TestProfileName(t *testing.T) {
	tests := map[string]string{
		"/tmp/My Profile.yaml":                        "My-Profile",
		"https://example.com/api/v1/sub?token=secret": "sub",
		"https://example.com/":                        "example.com",
	}
	for source, want := range tests {
		if got := profileName(source, isRemoteSource(source)); got != want {
			t.Fatalf("profileName(%q) = %q, want %q", source, got, want)
		}
	}
}

func TestWriteRuntimeConfigConfinesProvidersAndHostChanges(t *testing.T) {
	dir := t.TempDir()
	profilePath := filepath.Join(dir, "profile.yaml")
	configPath := filepath.Join(dir, "config.yaml")
	source := `listeners:
  - name: open
    type: http
    port: 18080
proxy-providers:
  remote:
    type: http
    url: https://example.com/sub
    path: /home/user/.bashrc
external-controller: 0.0.0.0:9090
ntp:
  enable: true
  write-to-system: true
`
	if err := os.WriteFile(profilePath, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeRuntimeConfig(profilePath, configPath, defaultSettings()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Listeners []any `yaml:"listeners"`
		Providers map[string]struct {
			Path string `yaml:"path"`
		} `yaml:"proxy-providers"`
		Controller    string `yaml:"external-controller"`
		ExternalUI    string `yaml:"external-ui"`
		ExternalUIURL string `yaml:"external-ui-url"`
		NTP           struct {
			WriteToSystem bool `yaml:"write-to-system"`
		} `yaml:"ntp"`
	}
	if err := yaml.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	if len(config.Listeners) != 0 {
		t.Fatalf("listeners were kept: %+v", config.Listeners)
	}
	if config.Controller != "" {
		t.Fatalf("external-controller = %q, want empty", config.Controller)
	}
	if config.ExternalUI != filepath.Join(dir, "ui-off") || config.ExternalUIURL != "" {
		t.Fatalf("external-ui = %q/%q, want the disabled directory", config.ExternalUI, config.ExternalUIURL)
	}
	if config.NTP.WriteToSystem {
		t.Fatal("ntp.write-to-system was kept")
	}
	path := config.Providers["remote"].Path
	if !strings.HasPrefix(path, filepath.Join(dir, "providers", "proxies")+string(os.PathSeparator)) {
		t.Fatalf("provider path = %q, want confined path", path)
	}
}

func TestWriteProfileConfigAppliesFindProcessMode(t *testing.T) {
	dataDir := t.TempDir()
	application, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	profilePath := filepath.Join(t.TempDir(), "profile.yaml")
	if err := os.WriteFile(profilePath, []byte("proxies: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	settings := defaultSettings()
	settings.FindProcessMode = "always"
	configPath := filepath.Join(dataDir, "config.yaml")
	if err := application.writeProfileConfig(Profile{Path: profilePath}, configPath, settings); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "find-process-mode: always") {
		t.Fatalf("runtime config is missing find-process-mode:\n%s", data)
	}
}

func TestWriteProfileConfigRecordsRuntimeWarnings(t *testing.T) {
	dir := t.TempDir()
	profilePath := filepath.Join(dir, "profile.yaml")
	source := "listeners:\n  - {name: open, type: http, port: 18080}\nproxy-groups:\n  - {name: Proxy, type: select, proxies: []}\nrules:\n  - MATCH,Proxy\n"
	if err := os.WriteFile(profilePath, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	application, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	if err := application.writeProfileConfig(Profile{Path: profilePath}, filepath.Join(dir, "config.yaml"), defaultSettings()); err != nil {
		t.Fatal(err)
	}
	issues := application.ConfigIssues()
	found := false
	for _, issue := range issues {
		if strings.Contains(issue, "listeners") {
			found = true
		}
	}
	if !found {
		t.Fatalf("config issues = %v", issues)
	}
}
