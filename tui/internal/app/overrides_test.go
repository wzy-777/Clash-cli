package app

import (
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestFileProfileOverridesApply(t *testing.T) {
	dataDir := t.TempDir()
	source := filepath.Join(t.TempDir(), "profile.yaml")
	document := `dns:
  enable: false
  nameserver: [1.1.1.1]
sniffer:
  enable: true
  sniff:
    http:
      ports: [80]
tun:
  mtu: 1500
proxies: []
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
	if err := application.SetProfileOverride(profile.Name, "dns", "enable", true); err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileOverride(profile.Name, "dns", "nameserver", []any{"8.8.8.8"}); err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileOverride(profile.Name, "sniffer", "sniff", map[string]any{
		"http": map[string]any{"ports": []any{8080}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileOverride(profile.Name, "tun", "mtu", 9000); err != nil {
		t.Fatal(err)
	}
	overrides, err := application.ProfileOverrides(profile.Name)
	if err != nil {
		t.Fatal(err)
	}
	if len(overrides.DNS.Keys) != 2 || len(overrides.TUN.Keys) != 1 {
		t.Fatalf("overrides = %+v", overrides)
	}
	configPath := filepath.Join(dataDir, "override-config.yaml")
	if err := application.writeProfileConfig(profile, configPath, defaultSettings()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var runtime struct {
		DNS struct {
			Enable     bool     `yaml:"enable"`
			Nameserver []string `yaml:"nameserver"`
		} `yaml:"dns"`
		Sniffer struct {
			Sniff map[string]struct {
				Ports []int `yaml:"ports"`
			} `yaml:"sniff"`
		} `yaml:"sniffer"`
		TUN struct {
			MTU int `yaml:"mtu"`
		} `yaml:"tun"`
	}
	if err := yaml.Unmarshal(data, &runtime); err != nil {
		t.Fatal(err)
	}
	if !runtime.DNS.Enable || len(runtime.DNS.Nameserver) != 1 || runtime.DNS.Nameserver[0] != "8.8.8.8" {
		t.Fatalf("dns = %+v", runtime.DNS)
	}
	ports := runtime.Sniffer.Sniff["HTTP"].Ports
	if len(ports) != 1 || ports[0] != 8080 {
		t.Fatalf("sniffer = %+v", runtime.Sniffer.Sniff)
	}
	if runtime.TUN.MTU != 9000 {
		t.Fatalf("tun = %+v", runtime.TUN)
	}

	if err := application.UnsetProfileOverride(profile.Name, "tun", "mtu"); err != nil {
		t.Fatal(err)
	}
	overrides, err = application.ProfileOverrides(profile.Name)
	if err != nil {
		t.Fatal(err)
	}
	if len(overrides.TUN.Keys) != 0 {
		t.Fatalf("tun overrides = %+v", overrides.TUN)
	}
}

func TestOverrideDocumentReplacesSection(t *testing.T) {
	dataDir := t.TempDir()
	source := filepath.Join(t.TempDir(), "profile.yaml")
	if err := os.WriteFile(source, []byte("proxies: []\n"), 0o600); err != nil {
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
	if err := application.SetProfileOverride(profile.Name, "dns", "enable", true); err != nil {
		t.Fatal(err)
	}
	document, err := application.OverrideDocument(profile.Name, "dns")
	if err != nil {
		t.Fatal(err)
	}
	if string(document) == "" {
		t.Fatal("override document is empty")
	}
	if err := application.ApplyOverrideDocument(profile.Name, "dns", []byte("enable: false\nnameserver: [9.9.9.9]\n")); err != nil {
		t.Fatal(err)
	}
	overrides, err := application.ProfileOverrides(profile.Name)
	if err != nil {
		t.Fatal(err)
	}
	if len(overrides.DNS.Keys) != 2 || overrides.DNS.Values["enable"] != false {
		t.Fatalf("dns overrides = %+v", overrides.DNS)
	}
	if err := application.ApplyOverrideDocument(profile.Name, "dns", []byte("{}\n")); err != nil {
		t.Fatal(err)
	}
	overrides, err = application.ProfileOverrides(profile.Name)
	if err != nil {
		t.Fatal(err)
	}
	if len(overrides.DNS.Keys) != 0 || len(overrides.DNS.Values) != 0 {
		t.Fatalf("dns overrides were not cleared: %+v", overrides.DNS)
	}
}
