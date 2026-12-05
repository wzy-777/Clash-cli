//go:build unix

package daemonclient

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

func TestAttachToRealDaemonSocket(t *testing.T) {
	dataDir := t.TempDir()
	if err := os.Chmod(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	socketPath := filepath.Join(dataDir, daemon.SocketName)
	fake := control.NewFakeBackend()
	fake.SettingsValue = app.Settings{MixedPort: 7890, ActiveProfile: "demo"}
	fake.StatusValue = app.Status{Settings: fake.SettingsValue, ActiveProfile: "demo", DataDir: dataDir}
	fake.ProfilesValue = []app.Profile{{ID: "p1", Name: "demo"}}
	server, err := daemon.New(daemon.Config{
		DataDir:    dataDir,
		SocketPath: socketPath,
		Backend:    fake,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	runErr := make(chan error, 1)
	go func() { runErr <- server.Run(ctx) }()
	select {
	case <-server.Ready():
	case err := <-runErr:
		t.Fatalf("daemon exited before ready: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("daemon did not become ready")
	}

	application, err := Dial(socketPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := application.StorageDir(); got != dataDir {
		t.Fatalf("StorageDir() = %q, want %q", got, dataDir)
	}
	profile, ok := application.ActiveProfile()
	if !ok || profile.ID != "p1" {
		t.Fatalf("ActiveProfile = %+v, %t", profile, ok)
	}
	if err := application.Close(); err != nil {
		t.Fatal(err)
	}
	if err := daemon.StopDataDir(dataDir, socketPath); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-runErr:
		if err != nil {
			t.Fatalf("daemon Run: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("daemon did not stop")
	}
	cancel()
}
