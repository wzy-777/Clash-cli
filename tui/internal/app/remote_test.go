package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStartTunFailsClosedWithoutHelper(t *testing.T) {
	dir := t.TempDir()
	corePath := filepath.Join(dir, "flclash-tui-core")
	if err := os.WriteFile(corePath, []byte("core"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FLCLASH_TUI_CORE", corePath)
	t.Setenv("FLCLASH_TUI_HELPER_SOCKET", filepath.Join(dir, "missing-helper.sock"))

	application, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	profile, err := application.CreateCustomProfile("Tun")
	if err != nil {
		t.Fatal(err)
	}
	document := "proxies: []\nproxy-groups: []\nrules: []\n"
	if err := application.ApplyCustomProfileDocument(profile.Name, []byte(document)); err != nil {
		t.Fatal(err)
	}
	if err := application.Activate(profile.Name); err != nil {
		t.Fatal(err)
	}
	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.Tun = true
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	err = application.Start()
	if err == nil {
		_ = application.Stop()
		t.Fatal("TUN started without the helper")
	}
	if !strings.Contains(err.Error(), "TUN helper is not available") {
		t.Fatalf("error = %v", err)
	}
	if application.Running() {
		t.Fatal("app reports a running core after a failed TUN start")
	}
}

func TestSessionIDsAreRemoteSocketsNames(t *testing.T) {
	id, err := newSessionID()
	if err != nil {
		t.Fatal(err)
	}
	if len(id) != 32 || strings.ToLower(id) != id {
		t.Fatalf("session id = %q", id)
	}
	for _, char := range id {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			t.Fatalf("session id has %q", char)
		}
	}
}
