//go:build unix && !solaris && !aix

package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/chen08209/flclash-tui/internal/app"
	"github.com/chen08209/flclash-tui/internal/control"
	"github.com/chen08209/flclash-tui/internal/coreclient"
)

// Peer UID rejection needs a second local account or credential-switching
// privileges to simulate, so checkPeer is covered by inspection only.

type runningDaemon struct {
	server *Server
	cancel context.CancelFunc
	done   chan error
	once   sync.Once
	err    error
}

func startDaemon(t *testing.T, config Config) *runningDaemon {
	t.Helper()
	server, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	return runDaemon(t, server)
}

func runDaemon(t *testing.T, server *Server) *runningDaemon {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx) }()
	daemon := &runningDaemon{server: server, cancel: cancel, done: done}
	waitForSocket(t, server)
	t.Cleanup(func() {
		if err := daemon.stop(); err != nil {
			t.Errorf("daemon Run: %v", err)
		}
	})
	return daemon
}

func (d *runningDaemon) stop() error {
	d.once.Do(func() {
		d.cancel()
		select {
		case d.err = <-d.done:
		case <-time.After(5 * time.Second):
			d.err = errors.New("daemon did not stop")
		}
	})
	return d.err
}

func waitForSocket(t *testing.T, server *Server) {
	t.Helper()
	path := server.SocketPath()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		info, err := os.Lstat(path)
		if err == nil && info.Mode()&os.ModeSocket != 0 && server.Addr() != nil {
			return
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("inspect socket %s: %v", path, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("socket %s did not appear", path)
}

func checkFileMode(t *testing.T, path string, perm, kind os.FileMode) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if info.Mode()&os.ModeType != kind {
		t.Fatalf("%s type = %v, want %v", path, info.Mode().Type(), kind)
	}
	if got := info.Mode().Perm(); got != perm {
		t.Fatalf("%s mode = %04o, want %04o", path, got, perm)
	}
}

func checkAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s still exists: %v", path, err)
	}
}

func secureTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatalf("chmod %s: %v", dir, err)
	}
	return dir
}

func ping(t *testing.T, client *control.Client) {
	t.Helper()
	var pong struct {
		Pong bool `json:"pong"`
	}
	if err := client.Call(control.MethodDaemonPing, nil, &pong); err != nil {
		t.Fatal(err)
	}
	if !pong.Pong {
		t.Fatal("ping did not answer")
	}
}

func TestDaemonServesControlCalls(t *testing.T) {
	dataDir := t.TempDir()
	socketDir := secureTempDir(t)
	socketPath := filepath.Join(socketDir, SocketName)
	fake := control.NewFakeBackend()
	fake.StatusValue = app.Status{Running: true, ActiveProfile: "test"}

	daemon := startDaemon(t, Config{DataDir: dataDir, SocketPath: socketPath, Backend: fake})
	if got := daemon.server.SocketPath(); got != socketPath {
		t.Fatalf("socket path = %s, want %s", got, socketPath)
	}
	if daemon.server.Addr() == nil {
		t.Fatal("daemon has no address while running")
	}

	client, err := Dial(socketPath)
	if err != nil {
		t.Fatal(err)
	}
	ping(t, client)
	var status app.Status
	if err := client.Call(control.MethodDaemonStatus, nil, &status); err != nil {
		t.Fatal(err)
	}
	if !status.Running || status.ActiveProfile != "test" {
		t.Fatalf("status = %+v", status)
	}

	checkFileMode(t, socketPath, 0o600, os.ModeSocket)
	checkFileMode(t, socketDir, 0o700, os.ModeDir)
	checkFileMode(t, filepath.Join(dataDir, LockName), 0o600, 0)

	if err := client.Close(); err != nil {
		t.Fatalf("close client: %v", err)
	}
	if err := daemon.stop(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	checkAbsent(t, socketPath)
	if daemon.server.Addr() != nil {
		t.Fatal("daemon address survived shutdown")
	}
}

func TestDaemonRejectsSecondInstance(t *testing.T) {
	dataDir := secureTempDir(t)
	socketPath := filepath.Join(dataDir, SocketName)
	first := startDaemon(t, Config{DataDir: dataDir, SocketPath: socketPath, Backend: control.NewFakeBackend()})

	second, err := New(Config{DataDir: dataDir, SocketPath: socketPath, Backend: control.NewFakeBackend()})
	if err != nil {
		t.Fatal(err)
	}
	err = second.Run(context.Background())
	if !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("error = %v, want ErrAlreadyRunning", err)
	}
	var already *AlreadyRunningError
	if !errors.As(err, &already) {
		t.Fatalf("error type = %T", err)
	}
	if already.PID != os.Getpid() {
		t.Fatalf("lock pid = %d, want %d", already.PID, os.Getpid())
	}

	client, err := Dial(socketPath)
	if err != nil {
		t.Fatal(err)
	}
	ping(t, client)
	_ = client.Close()
	if err := first.stop(); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestDaemonRecoversStaleSocket(t *testing.T) {
	dataDir := secureTempDir(t)
	socketPath := filepath.Join(dataDir, SocketName)
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socketPath, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	listener.SetUnlinkOnClose(false)
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(socketPath)
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		t.Fatalf("stale socket was not left behind: %v", err)
	}

	daemon := startDaemon(t, Config{DataDir: dataDir, SocketPath: socketPath, Backend: control.NewFakeBackend()})
	client, err := Dial(socketPath)
	if err != nil {
		t.Fatal(err)
	}
	ping(t, client)
	_ = client.Close()
	if err := daemon.stop(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	checkAbsent(t, socketPath)
}

func TestDaemonRefusesRegularFileAtSocketPath(t *testing.T) {
	dir := secureTempDir(t)
	socketPath := filepath.Join(dir, SocketName)
	if err := os.WriteFile(socketPath, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	server, err := New(Config{DataDir: dir, SocketPath: socketPath, Backend: control.NewFakeBackend()})
	if err != nil {
		t.Fatal(err)
	}
	if err := server.Run(context.Background()); err == nil {
		t.Fatal("Run replaced a regular file with a socket")
	}
	content, err := os.ReadFile(socketPath)
	if err != nil || string(content) != "keep me" {
		t.Fatalf("regular file changed: %q, %v", content, err)
	}
}

func TestDaemonRejectsSecondInstanceWithDifferentSocket(t *testing.T) {
	dataDir := secureTempDir(t)
	first := startDaemon(t, Config{
		DataDir:    dataDir,
		SocketPath: filepath.Join(dataDir, "first.sock"),
		Backend:    control.NewFakeBackend(),
	})
	second, err := New(Config{
		DataDir:    dataDir,
		SocketPath: filepath.Join(dataDir, "second.sock"),
		Backend:    control.NewFakeBackend(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Run(context.Background()); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("error = %v, want ErrAlreadyRunning", err)
	}
	if err := first.stop(); err != nil {
		t.Fatal(err)
	}
}

func TestDaemonRejectsInsecureSocketDirectory(t *testing.T) {
	dir := t.TempDir()
	socketDir := filepath.Join(dir, "sockets")
	if err := os.Mkdir(socketDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(socketDir, 0o755); err != nil {
		t.Fatal(err)
	}
	server, err := New(Config{
		DataDir:    dir,
		SocketPath: filepath.Join(socketDir, SocketName),
		Backend:    control.NewFakeBackend(),
	})
	if err != nil {
		t.Fatal(err)
	}
	err = server.Run(context.Background())
	if err == nil {
		t.Fatal("Run accepted a group-readable socket directory")
	}
	checkAbsent(t, filepath.Join(dir, LockName))
}

func TestDaemonUsesXDGRuntimeDir(t *testing.T) {
	runtimeDir := secureTempDir(t)
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
	server, err := New(Config{DataDir: t.TempDir(), Backend: control.NewFakeBackend()})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(runtimeDir, "flclash-tui", SocketName)
	if got := server.SocketPath(); got != want {
		t.Fatalf("socket path = %s, want %s", got, want)
	}

	daemon := runDaemon(t, server)
	checkFileMode(t, filepath.Dir(want), 0o700, os.ModeDir)
	client, err := Dial(want)
	if err != nil {
		t.Fatal(err)
	}
	ping(t, client)
	_ = client.Close()
	if err := daemon.stop(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	checkAbsent(t, want)
}

func TestDefaultSocketPath(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", "")
	got, err := DefaultSocketPath(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dataDir, SocketName); got != want {
		t.Fatalf("fallback socket path = %s, want %s", got, want)
	}

	runtimeDir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
	got, err = DefaultSocketPath(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(runtimeDir, "flclash-tui", SocketName); got != want {
		t.Fatalf("runtime socket path = %s, want %s", got, want)
	}

	t.Setenv("XDG_RUNTIME_DIR", "relative/runtime")
	got, err = DefaultSocketPath(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dataDir, SocketName); got != want {
		t.Fatalf("relative runtime path = %s, want %s", got, want)
	}

	worldWritable := filepath.Join(t.TempDir(), "runtime")
	if err := os.Mkdir(worldWritable, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(worldWritable, 0o777); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_RUNTIME_DIR", worldWritable)
	got, err = DefaultSocketPath(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dataDir, SocketName); got != want {
		t.Fatalf("world-writable runtime path = %s, want %s", got, want)
	}

	if _, err := DefaultSocketPath(""); err == nil {
		t.Fatal("empty data directory was accepted")
	}
}

func TestNewValidatesConfig(t *testing.T) {
	backend := control.NewFakeBackend()
	if _, err := New(Config{Backend: backend}); err == nil {
		t.Fatal("empty data directory was accepted")
	}
	if _, err := New(Config{DataDir: "relative", Backend: backend}); err == nil {
		t.Fatal("relative data directory was accepted")
	}
	if _, err := New(Config{DataDir: t.TempDir()}); err == nil {
		t.Fatal("nil backend was accepted")
	}
	if _, err := New(Config{DataDir: t.TempDir(), SocketPath: "relative.sock", Backend: backend}); err == nil {
		t.Fatal("relative socket path was accepted")
	}
}

func TestDaemonBroadcastDeliversSubscribedEvents(t *testing.T) {
	dataDir := secureTempDir(t)
	socketPath := filepath.Join(dataDir, SocketName)
	daemon := startDaemon(t, Config{DataDir: dataDir, SocketPath: socketPath, Backend: control.NewFakeBackend()})

	client, err := Dial(socketPath)
	if err != nil {
		t.Fatal(err)
	}
	var subscription control.SubscribeResult
	if err := client.Call(control.MethodAppSubscribe, nil, &subscription); err != nil {
		t.Fatal(err)
	}
	if !subscription.Subscribed {
		t.Fatal("daemon did not confirm the subscription")
	}

	event := coreclient.Event{Type: "log", Data: json.RawMessage(`{"Payload":"hello"}`)}
	daemon.server.Broadcast(event)
	select {
	case received := <-client.Events():
		if received.Type != event.Type || string(received.Data) != string(event.Data) {
			t.Fatalf("event = %+v", received)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("subscribed client did not receive an event")
	}

	_ = client.Close()
	if err := daemon.stop(); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestDaemonLimitsConnections(t *testing.T) {
	dataDir := secureTempDir(t)
	socketPath := filepath.Join(dataDir, SocketName)
	daemon := startDaemon(t, Config{DataDir: dataDir, SocketPath: socketPath, Backend: control.NewFakeBackend()})

	clients := make([]*control.Client, maxConnections)
	for index := range clients {
		client, err := Dial(socketPath)
		if err != nil {
			t.Fatalf("dial %d: %v", index, err)
		}
		clients[index] = client
		ping(t, client)
	}

	rejected, err := Dial(socketPath)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case event, ok := <-rejected.Events():
		if !ok {
			t.Fatal("rejected connection closed without a message")
		}
		if event.Type != EventTypeDaemonError {
			t.Fatalf("rejection event = %+v", event)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no rejection message for the connection beyond the limit")
	}
	_ = rejected.Close()
	for _, client := range clients {
		_ = client.Close()
	}
	if err := daemon.stop(); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestDaemonClosesIdleConnectionsOnShutdown(t *testing.T) {
	dataDir := secureTempDir(t)
	socketPath := filepath.Join(dataDir, SocketName)
	daemon := startDaemon(t, Config{DataDir: dataDir, SocketPath: socketPath, Backend: control.NewFakeBackend()})

	client, err := Dial(socketPath)
	if err != nil {
		t.Fatal(err)
	}
	ping(t, client)

	start := time.Now()
	if err := daemon.stop(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if elapsed := time.Since(start); elapsed < time.Second {
		t.Fatalf("shutdown returned after %v without draining connections", elapsed)
	}
	if err := client.Call(control.MethodDaemonPing, nil, nil); err == nil {
		t.Fatal("client still reached the daemon after shutdown")
	}
	_ = client.Close()
}

func TestDaemonRunWithCanceledContext(t *testing.T) {
	dataDir := secureTempDir(t)
	socketPath := filepath.Join(dataDir, SocketName)
	server, err := New(Config{DataDir: dataDir, SocketPath: socketPath, Backend: control.NewFakeBackend()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := server.Run(ctx); err != nil {
		t.Fatalf("Run: %v", err)
	}
	checkAbsent(t, socketPath)
}

func TestDialMissingSocket(t *testing.T) {
	if _, err := Dial(filepath.Join(t.TempDir(), SocketName)); err == nil {
		t.Fatal("dial to a missing socket succeeded")
	}
	if _, err := (DialConfig{}).Dial(); err == nil {
		t.Fatal("dial without a socket path succeeded")
	}
}

func TestStopSignalsTheRunningDaemon(t *testing.T) {
	dataDir := t.TempDir()
	socketDir := t.TempDir()
	if err := os.Chmod(socketDir, 0o700); err != nil {
		t.Fatal(err)
	}
	server, err := New(Config{
		DataDir:    dataDir,
		SocketPath: filepath.Join(socketDir, SocketName),
		Backend:    control.NewFakeBackend(),
	})
	if err != nil {
		t.Fatal(err)
	}
	runDaemon(t, server)
	if err := Stop(server.SocketPath()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := Stop(server.SocketPath())
		if errors.Is(err, ErrNotRunning) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("daemon did not stop: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestDialRejectsRegularFilesAndInsecureSockets(t *testing.T) {
	dir := secureTempDir(t)
	regular := filepath.Join(dir, "regular.sock")
	if err := os.WriteFile(regular, []byte("not a socket"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Dial(regular); err == nil {
		t.Fatal("Dial accepted a regular file")
	}

	socketPath := filepath.Join(dir, "daemon.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := os.Chmod(socketPath, 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := Dial(socketPath); err == nil {
		t.Fatal("Dial accepted a group-writable socket")
	}
}

func TestStopDataDirAllowsImmediateRestart(t *testing.T) {
	dataDir := secureTempDir(t)
	socketPath := filepath.Join(dataDir, SocketName)
	startDaemon(t, Config{DataDir: dataDir, SocketPath: socketPath, Backend: control.NewFakeBackend()})

	if err := StopDataDir(dataDir, socketPath); err != nil {
		t.Fatal(err)
	}
	second, err := New(Config{DataDir: dataDir, SocketPath: socketPath, Backend: control.NewFakeBackend()})
	if err != nil {
		t.Fatal(err)
	}
	runDaemon(t, second)
}
