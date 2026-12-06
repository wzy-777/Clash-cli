package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsAutoUpdateDefaults(t *testing.T) {
	settings := defaultSettings()
	if settings.AutoUpdate {
		t.Fatal("auto update is enabled by default")
	}
	if settings.UpdateInterval != DefaultUpdateInterval {
		t.Fatalf("update interval = %d, want %d", settings.UpdateInterval, DefaultUpdateInterval)
	}
	for _, invalid := range []int{0, -1, MaxUpdateInterval + 1} {
		candidate := defaultSettings()
		candidate.UpdateInterval = invalid
		if got := candidate.withDefaults().UpdateInterval; got != DefaultUpdateInterval {
			t.Fatalf("withDefaults kept invalid interval %d as %d", invalid, got)
		}
	}
	for _, valid := range []int{MinUpdateInterval, 48, MaxUpdateInterval} {
		candidate := defaultSettings()
		candidate.UpdateInterval = valid
		if got := candidate.withDefaults().UpdateInterval; got != valid {
			t.Fatalf("withDefaults changed valid interval %d to %d", valid, got)
		}
	}
}

func TestSettingsAutoUpdateJSON(t *testing.T) {
	data, err := json.Marshal(defaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"auto_update":false`, `"update_interval":24`} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("settings JSON is missing %s: %s", want, data)
		}
	}
}

func TestLoadSettingsDefaultsNewFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	legacy := `{"mixed_port":7897,"mode":"global"}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	settings, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if !settings.UnifiedDelay || !settings.TCPConcurrent || !settings.CheckCertificate ||
		!settings.BypassPrivateRoute || settings.DisableKeepAlive {
		t.Fatalf("boolean defaults = %+v", settings)
	}
	if settings.GeodataLoader != "memconservative" || settings.InterfaceNameMode != "clear" {
		t.Fatalf("string defaults = %+v", settings)
	}
	if settings.KeepAliveIdle != defaultKeepAliveIdle || settings.KeepAliveInterval != defaultKeepAliveInterval {
		t.Fatalf("keep-alive defaults = %d/%d", settings.KeepAliveIdle, settings.KeepAliveInterval)
	}
	if settings.ExternalControllerAddress != DefaultExternalControllerAddress {
		t.Fatalf("controller address = %q", settings.ExternalControllerAddress)
	}
	if settings.ExternalUI {
		t.Fatal("dashboard is enabled by default")
	}
	if len(settings.UserAgents) == 0 || len(settings.BypassDomain) == 0 {
		t.Fatalf("list defaults = %v / %v", settings.UserAgents, settings.BypassDomain)
	}
}

func TestLoadSettingsDisablesDashboardWithoutController(t *testing.T) {
	for _, testCase := range []struct {
		document string
		want     bool
	}{
		{`{"external_controller":false,"external_ui":true}`, false},
		{`{"external_controller":true,"external_ui":true}`, true},
	} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(testCase.document), 0o600); err != nil {
			t.Fatal(err)
		}
		settings, err := loadSettings(path)
		if err != nil {
			t.Fatal(err)
		}
		if settings.ExternalUI != testCase.want {
			t.Fatalf("%s: external-ui = %t, want %t", testCase.document, settings.ExternalUI, testCase.want)
		}
	}
}

func TestLoadSettingsResolvesPortConflicts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	conflicting := `{"mixed_port":7890,"http_port":7890,"socks_port":1080}`
	if err := os.WriteFile(path, []byte(conflicting), 0o600); err != nil {
		t.Fatal(err)
	}
	settings, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if settings.HTTPPort != 0 || settings.SocksPort != 1080 {
		t.Fatalf("ports = mixed %d, http %d, socks %d", settings.MixedPort, settings.HTTPPort, settings.SocksPort)
	}
}

func TestSettingsLanguageDefaults(t *testing.T) {
	cases := map[string]string{
		"auto":  "auto",
		"ja_JP": "ja",
		"ru":    "ru",
		"de":    "auto",
		"":      "auto",
	}
	for setting, want := range cases {
		candidate := defaultSettings()
		candidate.Language = setting
		if got := candidate.withDefaults().Language; got != want {
			t.Fatalf("withDefaults language %q = %q, want %q", setting, got, want)
		}
	}
}

func TestLoadSettingsWithoutAutoUpdateFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	legacy := `{"mixed_port":7897,"mode":"global","update_interval":0}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	settings, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if settings.AutoUpdate {
		t.Fatal("legacy settings enabled auto update")
	}
	if settings.UpdateInterval != DefaultUpdateInterval {
		t.Fatalf("update interval = %d, want %d", settings.UpdateInterval, DefaultUpdateInterval)
	}
}
