//go:build unix

package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chen08209/flclash-tui/internal/app"
	"github.com/chen08209/flclash-tui/internal/control"
	"github.com/chen08209/flclash-tui/internal/daemon"
)

func startRoutingDaemon(t *testing.T, dataDir, socketPath string) *control.FakeBackend {
	t.Helper()
	fake := control.NewFakeBackend()
	fake.SettingsValue = app.Settings{MixedPort: 7890, ActiveProfile: "demo"}
	fake.StatusValue = app.Status{Settings: fake.SettingsValue, ActiveProfile: "demo", DataDir: dataDir}
	fake.ProfilesValue = []app.Profile{{ID: "p1", Name: "demo", URL: "https://example.test/sub"}}
	server, err := daemon.New(daemon.Config{DataDir: dataDir, SocketPath: socketPath, Backend: fake})
	if err != nil {
		t.Fatal(err)
	}
	runErr := make(chan error, 1)
	go func() { runErr <- server.Run(context.Background()) }()
	select {
	case <-server.Ready():
	case err := <-runErr:
		t.Fatalf("daemon exited before ready: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("daemon did not become ready")
	}
	t.Cleanup(func() {
		_ = daemon.StopDataDir(dataDir, socketPath)
		select {
		case <-runErr:
		case <-time.After(5 * time.Second):
			t.Error("daemon did not stop")
		}
	})
	return fake
}

func TestDataCommandsRouteThroughAttachedDaemon(t *testing.T) {
	dataDir := secureRoutingDir(t)
	socketPath := filepath.Join(dataDir, daemon.SocketName)
	fake := startRoutingDaemon(t, dataDir, socketPath)

	if err := run([]string{
		"--attach", "--daemon-socket", socketPath, "-data-dir", dataDir,
		"profiles", "list",
	}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{
		"--attach", "--daemon-socket", socketPath, "-data-dir", dataDir,
		"settings", "set", "mode", "global",
	}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{
		"--attach", "--daemon-socket", socketPath, "-data-dir", dataDir,
		"rules", "list",
	}); err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, call := range fake.Calls() {
		found[call.Method] = true
	}
	for _, method := range []string{"ListProfiles", "ModifySetting", "Rules"} {
		if !found[method] {
			t.Fatalf("daemon backend call %q is missing: %+v", method, fake.Calls())
		}
	}
}

func TestDataCommandsAutoRouteToDefaultDaemon(t *testing.T) {
	dataDir := secureRoutingDir(t)
	runtimeDir := secureRoutingDir(t)
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
	socketPath := filepath.Join(runtimeDir, "flclash-tui", daemon.SocketName)
	fake := startRoutingDaemon(t, dataDir, socketPath)

	if err := run([]string{"-data-dir", dataDir, "profiles", "list"}); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, call := range fake.Calls() {
		if call.Method == "ListProfiles" {
			found = true
		}
	}
	if !found {
		t.Fatalf("profiles list did not reach the daemon: %+v", fake.Calls())
	}
}

func TestDataCommandsFallBackWhenDaemonServesAnotherDataDir(t *testing.T) {
	dataDir := secureRoutingDir(t)
	runtimeDir := secureRoutingDir(t)
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
	socketPath := filepath.Join(runtimeDir, "flclash-tui", daemon.SocketName)
	otherDir := secureRoutingDir(t)
	startRoutingDaemon(t, otherDir, socketPath)

	if err := run([]string{"-data-dir", dataDir, "profiles", "list"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "store.json")); err != nil {
		t.Fatalf("command did not fall back to the local data directory: %v", err)
	}
}

func secureRoutingDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}
