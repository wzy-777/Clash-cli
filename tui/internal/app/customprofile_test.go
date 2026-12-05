package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestCustomProfileLifecycle(t *testing.T) {
	dataDir := t.TempDir()
	application, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()

	profile, err := application.CreateCustomProfile("Structured")
	if err != nil {
		t.Fatal(err)
	}
	if !profile.Custom || profile.Path != "" {
		t.Fatalf("profile = %+v", profile)
	}
	document := `proxies:
  - name: local
    type: direct
proxy-groups:
  - name: Proxy
    type: select
    proxies: [local]
rules:
  - MATCH,Proxy
`
	if err := application.ApplyCustomProfileDocument(profile.Name, []byte(document)); err != nil {
		t.Fatal(err)
	}
	rendered, err := application.CustomProfileDocument(profile.Name)
	if err != nil {
		t.Fatal(err)
	}
	var parsed customProfileDocument
	if err := yaml.Unmarshal(rendered, &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Proxies) != 1 || len(parsed.ProxyGroups) != 1 || len(parsed.Rules) != 1 {
		t.Fatalf("document = %+v", parsed)
	}

	found, ok := application.FindProfile(profile.Name)
	if !ok || !found.Custom {
		t.Fatalf("custom profile was not found: %+v", found)
	}
	configPath := filepath.Join(dataDir, "custom-config.yaml")
	if err := application.writeProfileConfig(found, configPath, defaultSettings()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var runtime struct {
		MixedPort int      `yaml:"mixed-port"`
		Mode      string   `yaml:"mode"`
		Rules     []string `yaml:"rules"`
		Groups    []struct {
			Name string `yaml:"name"`
		} `yaml:"proxy-groups"`
		Proxies []struct {
			Name string `yaml:"name"`
		} `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(data, &runtime); err != nil {
		t.Fatal(err)
	}
	if runtime.MixedPort != defaultSettings().MixedPort || runtime.Mode != "rule" {
		t.Fatalf("runtime config = %+v", runtime)
	}
	if len(runtime.Proxies) != 1 || runtime.Proxies[0].Name != "local" {
		t.Fatalf("proxies = %+v", runtime.Proxies)
	}
	if len(runtime.Groups) != 1 || runtime.Groups[0].Name != "Proxy" {
		t.Fatalf("groups = %+v", runtime.Groups)
	}
	if len(runtime.Rules) != 1 || runtime.Rules[0] != "MATCH,Proxy" {
		t.Fatalf("rules = %+v", runtime.Rules)
	}
}

func TestCustomProfileDocumentRejectsUnknownFieldsAndInvalidRules(t *testing.T) {
	dataDir := t.TempDir()
	application, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	profile, err := application.CreateCustomProfile("Structured")
	if err != nil {
		t.Fatal(err)
	}
	if err := application.ApplyCustomProfileDocument(profile.Name, []byte("unknown: true\n")); err == nil {
		t.Fatal("unknown field was accepted")
	}
	invalid := "proxy-groups:\n  - name: Proxy\n    type: select\n    proxies: []\nrules:\n  - MATCH,Missing\n"
	if err := application.ApplyCustomProfileDocument(profile.Name, []byte(invalid)); err == nil {
		t.Fatal("rule with an unknown target was accepted")
	}
}

func TestCustomProfileEditPreservesUnreferencedProxies(t *testing.T) {
	dataDir := t.TempDir()
	application, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	profile, err := application.CreateCustomProfile("Structured")
	if err != nil {
		t.Fatal(err)
	}
	first := `proxies:
  - {name: keep, type: direct}
  - {name: drop, type: direct}
proxy-groups:
  - {name: Proxy, type: select, proxies: [keep, drop]}
rules:
  - MATCH,Proxy
`
	if err := application.ApplyCustomProfileDocument(profile.Name, []byte(first)); err != nil {
		t.Fatal(err)
	}
	second := strings.Replace(first, "[keep, drop]", "[keep]", 1)
	if err := application.ApplyCustomProfileDocument(profile.Name, []byte(second)); err != nil {
		t.Fatal(err)
	}
	rendered, err := application.CustomProfileDocument(profile.Name)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rendered), "name: drop") {
		t.Fatalf("unreferenced proxy was kept:\n%s", rendered)
	}
	if !strings.Contains(string(rendered), "name: keep") {
		t.Fatal("referenced proxy was removed")
	}
}

func TestCreateCustomProfileKeepsLabelsUnique(t *testing.T) {
	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	first, err := application.CreateCustomProfile("Same")
	if err != nil {
		t.Fatal(err)
	}
	second, err := application.CreateCustomProfile("Same")
	if err != nil {
		t.Fatal(err)
	}
	if first.Name == second.Name {
		t.Fatalf("labels are not unique: %q", first.Name)
	}
	profiles, err := application.ListProfiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 2 {
		t.Fatalf("profiles = %+v", profiles)
	}
}

func TestCustomProfileRuleProvidersAndOverrides(t *testing.T) {
	dataDir := t.TempDir()
	application, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	profile, err := application.CreateCustomProfile("Provided")
	if err != nil {
		t.Fatal(err)
	}
	document := `proxies:
  - {name: local, type: direct}
proxy-groups:
  - {name: Proxy, type: select, proxies: [local]}
rule-providers:
  - {label: Ads, url: "https://example.com/ads.yaml", behavior: domain, format: yaml}
rules:
  - RULE-SET,Ads,REJECT
  - MATCH,Proxy
dns:
  enable: true
  enhanced-mode: fake-ip
tun:
  mtu: 9000
`
	if err := application.ApplyCustomProfileDocument(profile.Name, []byte(document)); err != nil {
		t.Fatal(err)
	}
	rendered, err := application.CustomProfileDocument(profile.Name)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"label: Ads", "enhanced-mode: fake-ip", "mtu: 9000"} {
		if !strings.Contains(string(rendered), want) {
			t.Fatalf("document is missing %q:\n%s", want, rendered)
		}
	}

	configPath := filepath.Join(dataDir, "provided.yaml")
	if err := application.writeProfileConfig(profile, configPath, defaultSettings()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var runtime struct {
		Providers map[string]struct {
			URL      string `yaml:"url"`
			Behavior string `yaml:"behavior"`
			Format   string `yaml:"format"`
		} `yaml:"rule-providers"`
		DNS struct {
			Enable       bool   `yaml:"enable"`
			EnhancedMode string `yaml:"enhanced-mode"`
		} `yaml:"dns"`
		TUN struct {
			MTU int `yaml:"mtu"`
		} `yaml:"tun"`
	}
	if err := yaml.Unmarshal(data, &runtime); err != nil {
		t.Fatal(err)
	}
	if runtime.Providers["Ads"].URL != "https://example.com/ads.yaml" || !runtime.DNS.Enable || runtime.DNS.EnhancedMode != "fake-ip" || runtime.TUN.MTU != 9000 {
		t.Fatalf("runtime config = %+v", runtime)
	}

	withoutProvider := strings.Replace(document, "rule-providers:\n  - {label: Ads, url: \"https://example.com/ads.yaml\", behavior: domain, format: yaml}\n", "", 1)
	if err := application.ApplyCustomProfileDocument(profile.Name, []byte(withoutProvider)); err == nil {
		t.Fatal("removing a referenced rule provider was accepted")
	}
	withoutRule := strings.Replace(withoutProvider, "  - RULE-SET,Ads,REJECT\n", "", 1)
	if err := application.ApplyCustomProfileDocument(profile.Name, []byte(withoutRule)); err != nil {
		t.Fatal(err)
	}
}

func TestCustomProfileProxyProviders(t *testing.T) {
	dataDir := t.TempDir()
	application, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	profile, err := application.CreateCustomProfile("Providers")
	if err != nil {
		t.Fatal(err)
	}
	document := `proxy-providers:
  - label: airport
    type: http
    url: https://example.com/sub
    interval: 3600
proxy-groups:
  - name: Auto
    type: url-test
    use: [airport]
rules:
  - MATCH,Auto
`
	if err := application.ApplyCustomProfileDocument(profile.Name, []byte(document)); err != nil {
		t.Fatal(err)
	}
	rendered, err := application.CustomProfileDocument(profile.Name)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rendered), "label: airport") {
		t.Fatalf("document is missing the provider:\n%s", rendered)
	}
	configPath := filepath.Join(dataDir, "providers.yaml")
	if err := application.writeProfileConfig(profile, configPath, defaultSettings()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var runtime struct {
		Providers map[string]struct {
			URL  string `yaml:"url"`
			Path string `yaml:"path"`
		} `yaml:"proxy-providers"`
		Groups []struct {
			Use []string `yaml:"use"`
		} `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal(data, &runtime); err != nil {
		t.Fatal(err)
	}
	provider := runtime.Providers["airport"]
	if provider.URL != "https://example.com/sub" {
		t.Fatalf("provider = %+v", provider)
	}
	if !strings.HasPrefix(provider.Path, filepath.Join(dataDir, "providers", "proxies")+string(os.PathSeparator)) {
		t.Fatalf("provider path = %q, want a confined path", provider.Path)
	}
	if len(runtime.Groups) != 1 || len(runtime.Groups[0].Use) != 1 || runtime.Groups[0].Use[0] != "airport" {
		t.Fatalf("groups = %+v", runtime.Groups)
	}

	withoutProvider := strings.Replace(document, "proxy-providers:\n  - label: airport\n    type: http\n    url: https://example.com/sub\n    interval: 3600\n", "", 1)
	if err := application.ApplyCustomProfileDocument(profile.Name, []byte(withoutProvider)); err == nil {
		t.Fatal("removing a provider used by a group was accepted")
	}
	fileProvider := strings.Replace(document, "type: http", "type: file", 1)
	if err := application.ApplyCustomProfileDocument(profile.Name, []byte(fileProvider)); err == nil {
		t.Fatal("file proxy provider was accepted")
	}
}
