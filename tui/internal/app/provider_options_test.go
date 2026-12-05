package app

import (
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestFileProfileProviderOptionsApply(t *testing.T) {
	dataDir := t.TempDir()
	source := filepath.Join(t.TempDir(), "profile.yaml")
	document := `proxy-providers:
  airport:
    type: http
    url: https://example.com/sub
proxy-groups:
  - {name: Auto, type: url-test, use: [airport]}
rules:
  - MATCH,Auto
`
	if err := os.WriteFile(source, []byte(document), 0o600); err != nil {
		t.Fatal(err)
	}
	application, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	application.validate = func(string) error { return nil }
	profile, err := application.ImportProfile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileProviderOption(profile.Name, "airport", "filter", "HK"); err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileProviderOption(profile.Name, "airport", "health-check.interval", 600); err != nil {
		t.Fatal(err)
	}
	options, err := application.ProfileProviderOptions(profile.Name)
	if err != nil {
		t.Fatal(err)
	}
	if options["airport"].Filter != "HK" || options["airport"].HealthCheck.Interval == nil {
		t.Fatalf("options = %+v", options)
	}
	configPath := filepath.Join(dataDir, "provider-options.yaml")
	if err := application.writeProfileConfig(profile, configPath, defaultSettings()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var runtime struct {
		Providers map[string]struct {
			Filter      string `yaml:"filter"`
			HealthCheck struct {
				Interval int `yaml:"interval"`
			} `yaml:"health-check"`
		} `yaml:"proxy-providers"`
	}
	if err := yaml.Unmarshal(data, &runtime); err != nil {
		t.Fatal(err)
	}
	provider := runtime.Providers["airport"]
	if provider.Filter != "HK" || provider.HealthCheck.Interval != 600 {
		t.Fatalf("provider = %+v", provider)
	}
	if err := application.UnsetProfileProviderOption(profile.Name, "airport", "filter"); err != nil {
		t.Fatal(err)
	}
	options, err = application.ProfileProviderOptions(profile.Name)
	if err != nil {
		t.Fatal(err)
	}
	if options["airport"].Filter != "" {
		t.Fatalf("filter was not unset: %+v", options)
	}
	if err := application.SetProfileProviderOption(profile.Name, "airport", "unknown", true); err == nil {
		t.Fatal("unknown provider option was accepted")
	}
}
