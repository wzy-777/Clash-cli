package coreclient

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testSessionID = "0123456789abcdef0123456789abcdef"

type fakeCall struct {
	ID        string          `json:"id"`
	Method    string          `json:"method"`
	Arguments json.RawMessage `json:"arguments"`
}

type fakeCore struct {
	conn net.Conn
}

func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "fct-")
	if err != nil {
		t.Fatalf("create temporary directory: %v", err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(dir)
	})
	return dir
}

func newTestRemote(t *testing.T, timeouts RemoteTimeouts, peerCheck func(uid, pid uint32) error) *RemoteClient {
	t.Helper()
	client, err := NewRemote(RemoteConfig{
		DataDir:    shortTempDir(t),
		RuntimeDir: shortTempDir(t),
		SessionID:  testSessionID,
		CorePID:    os.Getpid(),
		Timeouts:   timeouts,
		PeerCheck:  peerCheck,
	})
	if err != nil {
		t.Fatalf("NewRemote: %v", err)
	}
	return client
}

func allowPeers(uint32, uint32) error {
	return nil
}

func startRemotePair(t *testing.T, timeouts RemoteTimeouts) (*RemoteClient, *fakeCore) {
	t.Helper()
	client := newTestRemote(t, timeouts, allowPeers)
	if err := client.Listen(); err != nil {
		t.Fatalf("Listen: %v", err)
	}
	conn, err := net.Dial("unix", client.SocketPath())
	if err != nil {
		t.Fatalf("dial fake core: %v", err)
	}
	if err := client.Accept(); err != nil {
		_ = conn.Close()
		t.Fatalf("Accept: %v", err)
	}
	fake := &fakeCore{conn: conn}
	t.Cleanup(func() {
		client.Close()
		_ = conn.Close()
	})
	return client, fake
}

func readTestFrame(conn net.Conn) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return nil, err
	}
	size := binary.LittleEndian.Uint32(header[:])
	payload := make([]byte, size)
	if _, err := io.ReadFull(conn, payload); err != nil {
		return nil, err
	}
	return payload, nil
}

func writeTestFrame(t *testing.T, conn net.Conn, payload []byte) {
	t.Helper()
	frame := make([]byte, 4+len(payload))
	binary.LittleEndian.PutUint32(frame[:4], uint32(len(payload)))
	copy(frame[4:], payload)
	if _, err := conn.Write(frame); err != nil {
		t.Fatalf("fake core write frame: %v", err)
	}
}

func (f *fakeCore) writeJSON(t *testing.T, value any) {
	t.Helper()
	payload, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("fake core encode: %v", err)
	}
	writeTestFrame(t, f.conn, payload)
}

func (f *fakeCore) readCall(t *testing.T) fakeCall {
	t.Helper()
	payload, err := readTestFrame(f.conn)
	if err != nil {
		t.Fatalf("fake core read call: %v", err)
	}
	var call fakeCall
	if err := json.Unmarshal(payload, &call); err != nil {
		t.Fatalf("fake core decode call: %v", err)
	}
	if call.ID == "" {
		t.Fatalf("fake core received a call without an id: %s", payload)
	}
	return call
}

func (f *fakeCore) respondJSON(t *testing.T, id, result string) {
	t.Helper()
	f.writeJSON(t, map[string]any{"id": id, "result": json.RawMessage(result)})
}

func (f *fakeCore) respondError(t *testing.T, id, code, message string) {
	t.Helper()
	f.writeJSON(t, map[string]any{
		"id":    id,
		"error": map[string]any{"code": code, "message": message},
	})
}

func (f *fakeCore) respondFile(t *testing.T, id, path string) {
	t.Helper()
	f.writeJSON(t, map[string]any{"id": id, "file": path})
}

func (f *fakeCore) sendEvents(t *testing.T, events ...Event) {
	t.Helper()
	f.writeJSON(t, struct {
		Method    string  `json:"method"`
		Arguments []Event `json:"arguments"`
	}{Method: "message", Arguments: events})
}

func waitFor[T any](t *testing.T, channel <-chan T) T {
	t.Helper()
	select {
	case value := <-channel:
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for a result")
		var zero T
		return zero
	}
}

func remoteErrorCode(err error) string {
	var clientErr *Error
	if errors.As(err, &clientErr) {
		return clientErr.Code
	}
	return ""
}

func assertJSONEqual(t *testing.T, actual []byte, expected string) {
	t.Helper()
	var actualValue, expectedValue any
	if err := json.Unmarshal(actual, &actualValue); err != nil {
		t.Fatalf("decode actual arguments %s: %v", actual, err)
	}
	if err := json.Unmarshal([]byte(expected), &expectedValue); err != nil {
		t.Fatalf("decode expected arguments %s: %v", expected, err)
	}
	if !reflect.DeepEqual(actualValue, expectedValue) {
		t.Fatalf("arguments = %s, want %s", actual, expected)
	}
}

func TestRemoteFrameRoundTripAndLimit(t *testing.T) {
	var buffer bytes.Buffer
	payload := []byte(`{"id":"1","result":{"rss":7}}`)
	if err := writeRemoteFrame(&buffer, payload); err != nil {
		t.Fatalf("writeRemoteFrame: %v", err)
	}
	decoded, err := readRemoteFrame(&buffer)
	if err != nil {
		t.Fatalf("readRemoteFrame: %v", err)
	}
	if !bytes.Equal(decoded, payload) {
		t.Fatalf("decoded = %s, want %s", decoded, payload)
	}

	var header [4]byte
	binary.LittleEndian.PutUint32(header[:], remoteFrameMax+1)
	if _, err := readRemoteFrame(bytes.NewReader(header[:])); !errors.Is(err, errRemoteFrameTooLarge) {
		t.Fatalf("oversized header error = %v, want %v", err, errRemoteFrameTooLarge)
	}
	if err := writeRemoteFrame(io.Discard, make([]byte, remoteFrameMax+1)); !errors.Is(err, errRemoteFrameTooLarge) {
		t.Fatalf("oversized write error = %v, want %v", err, errRemoteFrameTooLarge)
	}
	if _, err := readRemoteFrame(bytes.NewReader([]byte{4, 0, 0, 0, 'x'})); err == nil {
		t.Fatal("truncated frame was accepted")
	}
}

func TestRemoteConfigValidation(t *testing.T) {
	valid := RemoteConfig{
		DataDir:    shortTempDir(t),
		RuntimeDir: shortTempDir(t),
		SessionID:  testSessionID,
		CorePID:    os.Getpid(),
	}
	if _, err := NewRemote(valid); err != nil {
		t.Fatalf("valid config: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(*RemoteConfig)
	}{
		{"missing data dir", func(config *RemoteConfig) { config.DataDir = "" }},
		{"missing runtime dir", func(config *RemoteConfig) { config.RuntimeDir = "" }},
		{"relative runtime dir", func(config *RemoteConfig) { config.RuntimeDir = "run" }},
		{"short session", func(config *RemoteConfig) { config.SessionID = testSessionID[:31] }},
		{"uppercase session", func(config *RemoteConfig) {
			config.SessionID = "0123456789ABCDEF0123456789abcdef"
		}},
		{"non-hex session", func(config *RemoteConfig) {
			config.SessionID = "0123456789abcdef0123456789abcdeg"
		}},
		{"negative core pid", func(config *RemoteConfig) { config.CorePID = -1 }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			config := valid
			testCase.mutate(&config)
			if _, err := NewRemote(config); err == nil {
				t.Fatal("invalid config was accepted")
			}
		})
	}
}

func TestRemoteRuntimeDirectoryChecks(t *testing.T) {
	t.Run("creates 0700 directory and 0600 socket", func(t *testing.T) {
		client := newTestRemote(t, RemoteTimeouts{}, allowPeers)
		if err := client.Listen(); err != nil {
			t.Fatalf("Listen: %v", err)
		}
		dirInfo, err := os.Stat(filepath.Dir(client.SocketPath()))
		if err != nil {
			t.Fatalf("stat runtime directory: %v", err)
		}
		if !dirInfo.IsDir() || dirInfo.Mode().Perm() != 0o700 {
			t.Fatalf("runtime directory mode = %v, want 0700 directory", dirInfo.Mode())
		}
		socketInfo, err := os.Lstat(client.SocketPath())
		if err != nil {
			t.Fatalf("stat socket: %v", err)
		}
		if socketInfo.Mode()&os.ModeSocket == 0 {
			t.Fatalf("socket mode = %v, want a socket", socketInfo.Mode())
		}
		if socketInfo.Mode().Perm() != 0o600 {
			t.Fatalf("socket permissions = %04o, want 0600", socketInfo.Mode().Perm())
		}
		client.Close()
		if _, err := os.Lstat(client.SocketPath()); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("socket still exists after close: %v", err)
		}
	})

	t.Run("rejects permissive directory", func(t *testing.T) {
		runtimeDir := shortTempDir(t)
		dir := filepath.Join(runtimeDir, remoteRuntimeDirName)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatalf("create directory: %v", err)
		}
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatalf("chmod directory: %v", err)
		}
		client, err := NewRemote(RemoteConfig{
			DataDir:    shortTempDir(t),
			RuntimeDir: runtimeDir,
			SessionID:  testSessionID,
			CorePID:    os.Getpid(),
		})
		if err != nil {
			t.Fatalf("NewRemote: %v", err)
		}
		if err := client.Listen(); err == nil {
			client.Close()
			t.Fatal("Listen accepted a group-writable runtime directory")
		}
	})

	t.Run("rejects non-directory runtime path", func(t *testing.T) {
		runtimeDir := shortTempDir(t)
		path := filepath.Join(runtimeDir, remoteRuntimeDirName)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatalf("create file: %v", err)
		}
		client, err := NewRemote(RemoteConfig{
			DataDir:    shortTempDir(t),
			RuntimeDir: runtimeDir,
			SessionID:  testSessionID,
			CorePID:    os.Getpid(),
		})
		if err != nil {
			t.Fatalf("NewRemote: %v", err)
		}
		if err := client.Listen(); err == nil {
			client.Close()
			t.Fatal("Listen accepted a regular file as the runtime directory")
		}
	})

	t.Run("rejects symlinked runtime directory", func(t *testing.T) {
		runtimeDir := shortTempDir(t)
		target := filepath.Join(shortTempDir(t), "target")
		if err := os.Mkdir(target, 0o700); err != nil {
			t.Fatalf("create target: %v", err)
		}
		path := filepath.Join(runtimeDir, remoteRuntimeDirName)
		if err := os.Symlink(target, path); err != nil {
			t.Fatalf("create symlink: %v", err)
		}
		client, err := NewRemote(RemoteConfig{
			DataDir:    shortTempDir(t),
			RuntimeDir: runtimeDir,
			SessionID:  testSessionID,
			CorePID:    os.Getpid(),
		})
		if err != nil {
			t.Fatalf("NewRemote: %v", err)
		}
		if err := client.Listen(); err == nil {
			client.Close()
			t.Fatal("Listen accepted a symlinked runtime directory")
		}
	})
}

func TestRemoteAcceptDeadlineAndCleanup(t *testing.T) {
	client := newTestRemote(t, RemoteTimeouts{Accept: 100 * time.Millisecond}, allowPeers)
	if err := client.Listen(); err != nil {
		t.Fatalf("Listen: %v", err)
	}
	err := client.Accept()
	if err == nil {
		t.Fatal("Accept succeeded without a core connection")
	}
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("Accept error = %v, want a deadline error", err)
	}
	client.Close()
	if _, err := os.Lstat(client.SocketPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("socket still exists after close: %v", err)
	}
}

func TestRemoteDefaultPeerCheck(t *testing.T) {
	client := &RemoteClient{corePID: 4242}
	euid := uint32(os.Geteuid())
	if err := client.checkPeer(euid, 4242); err != nil {
		t.Fatalf("matching peer rejected: %v", err)
	}
	if err := client.checkPeer(euid+1, 4242); err == nil {
		t.Fatal("wrong uid accepted")
	}
	if err := client.checkPeer(euid, 4243); err == nil {
		t.Fatal("wrong pid accepted")
	}
}

func TestRemoteDefaultPeerAcceptsCurrentProcess(t *testing.T) {
	client := newTestRemote(t, RemoteTimeouts{Accept: 2 * time.Second}, nil)
	if err := client.Listen(); err != nil {
		t.Fatalf("Listen: %v", err)
	}
	conn, err := net.Dial("unix", client.SocketPath())
	if err != nil {
		t.Fatalf("dial fake core: %v", err)
	}
	defer conn.Close()
	defer client.Close()
	if err := client.Accept(); err != nil {
		t.Fatalf("Accept rejected the current process: %v", err)
	}
}

func TestRemotePeerRejection(t *testing.T) {
	var checks atomic.Int32
	var seenUID, seenPID atomic.Uint32
	client := newTestRemote(t, RemoteTimeouts{Accept: 2 * time.Second}, func(uid, pid uint32) error {
		seenUID.Store(uid)
		seenPID.Store(pid)
		if checks.Add(1) == 1 {
			return errors.New("unknown peer")
		}
		return nil
	})
	if err := client.Listen(); err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer client.Close()

	acceptCh := make(chan error, 1)
	go func() {
		acceptCh <- client.Accept()
	}()

	rejected, err := net.Dial("unix", client.SocketPath())
	if err != nil {
		t.Fatalf("dial rejected core: %v", err)
	}
	defer rejected.Close()
	_ = rejected.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := rejected.Read(make([]byte, 1)); err == nil {
		t.Fatal("rejected connection stayed open")
	}
	if checks.Load() != 1 {
		t.Fatalf("peer checks = %d, want 1 after the first connection", checks.Load())
	}

	accepted, err := net.Dial("unix", client.SocketPath())
	if err != nil {
		t.Fatalf("dial accepted core: %v", err)
	}
	defer accepted.Close()
	if err := waitFor(t, acceptCh); err != nil {
		t.Fatalf("Accept after rejection: %v", err)
	}
	if checks.Load() != 2 {
		t.Fatalf("peer checks = %d, want 2", checks.Load())
	}
	if got, want := seenUID.Load(), uint32(os.Geteuid()); got != want {
		t.Fatalf("peer uid = %d, want %d", got, want)
	}
	if got, want := seenPID.Load(), uint32(os.Getpid()); got != want {
		t.Fatalf("peer pid = %d, want %d", got, want)
	}

	statsCh := make(chan struct {
		stats MemoryStats
		err   error
	}, 1)
	go func() {
		stats, err := client.Memory()
		statsCh <- struct {
			stats MemoryStats
			err   error
		}{stats, err}
	}()
	fake := &fakeCore{conn: accepted}
	call := fake.readCall(t)
	if call.Method != "core.memory" {
		t.Fatalf("method = %q, want core.memory", call.Method)
	}
	fake.respondJSON(t, call.ID, `{"rss":99}`)
	result := waitFor(t, statsCh)
	if result.err != nil || result.stats.Rss != 99 {
		t.Fatalf("memory after accept = %+v, %v", result.stats, result.err)
	}
}

func TestRemoteOversizedCoreFrameDisconnects(t *testing.T) {
	client, fake := startRemotePair(t, RemoteTimeouts{Default: 5 * time.Second})
	statsCh := make(chan struct {
		stats MemoryStats
		err   error
	}, 1)
	go func() {
		stats, err := client.Memory()
		statsCh <- struct {
			stats MemoryStats
			err   error
		}{stats, err}
	}()
	fake.readCall(t)
	var header [4]byte
	binary.LittleEndian.PutUint32(header[:], remoteFrameMax+1)
	if _, err := fake.conn.Write(header[:]); err != nil {
		t.Fatalf("fake core write oversized header: %v", err)
	}
	result := waitFor(t, statsCh)
	if code := remoteErrorCode(result.err); code != codeTransportDisconnected {
		t.Fatalf("error code = %q, want %q (err %v)", code, codeTransportDisconnected, result.err)
	}
}

func TestRemoteRuntimeDirNameMatchesSocketPath(t *testing.T) {
	client := newTestRemote(t, RemoteTimeouts{}, allowPeers)
	want := filepath.Join(filepath.Dir(client.SocketPath()), "core-"+testSessionID+".sock")
	if client.SocketPath() != want {
		t.Fatalf("socket path = %q, want %q", client.SocketPath(), want)
	}
	if got := filepath.Base(filepath.Dir(client.SocketPath())); got != remoteRuntimeDirName {
		t.Fatalf("runtime directory = %q, want %q", got, remoteRuntimeDirName)
	}
}

func TestRemoteCloseAfterAccept(t *testing.T) {
	client, fake := startRemotePair(t, RemoteTimeouts{Default: time.Second})
	client.Close()
	if _, err := os.Lstat(client.SocketPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("socket still exists after close: %v", err)
	}
	if _, err := client.Memory(); remoteErrorCode(err) != codeTransportDisconnected {
		t.Fatalf("call after close error = %v, want %q", err, codeTransportDisconnected)
	}
	_ = fake.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := fake.conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("core connection stayed open after close")
	}
	client.Shutdown()
}

func TestRemoteStaleSocketHandling(t *testing.T) {
	t.Run("rejects a non-socket at the core path", func(t *testing.T) {
		client := newTestRemote(t, RemoteTimeouts{}, allowPeers)
		dir := filepath.Dir(client.SocketPath())
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("create runtime directory: %v", err)
		}
		if err := os.WriteFile(client.SocketPath(), []byte("not a socket"), 0o600); err != nil {
			t.Fatalf("create file: %v", err)
		}
		if err := client.Listen(); err == nil {
			client.Close()
			t.Fatal("Listen accepted a regular file at the core socket path")
		}
		if _, err := os.Lstat(client.SocketPath()); err != nil {
			t.Fatalf("regular file was removed: %v", err)
		}
	})

	t.Run("replaces a stale socket", func(t *testing.T) {
		client := newTestRemote(t, RemoteTimeouts{}, allowPeers)
		dir := filepath.Dir(client.SocketPath())
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("create runtime directory: %v", err)
		}
		stale, err := net.ListenUnix("unix", &net.UnixAddr{Name: client.SocketPath(), Net: "unix"})
		if err != nil {
			t.Fatalf("create stale socket: %v", err)
		}
		stale.SetUnlinkOnClose(false)
		if err := stale.Close(); err != nil {
			t.Fatalf("close stale socket: %v", err)
		}
		if err := os.Chmod(client.SocketPath(), 0o600); err != nil {
			t.Fatalf("chmod stale socket: %v", err)
		}
		if err := client.Listen(); err != nil {
			t.Fatalf("Listen with stale socket: %v", err)
		}
		client.Close()
	})
}

func TestRemoteCorePIDCanBeSetBeforeAccept(t *testing.T) {
	client, err := NewRemote(RemoteConfig{
		DataDir:    shortTempDir(t),
		RuntimeDir: shortTempDir(t),
		SessionID:  testSessionID,
		CorePID:    0,
		PeerCheck:  allowPeers,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.SetCorePID(0); err == nil {
		t.Fatal("zero core pid was accepted")
	}
	if err := client.SetCorePID(os.Getpid()); err != nil {
		t.Fatal(err)
	}
	if _, err := NewRemote(RemoteConfig{
		DataDir:    shortTempDir(t),
		RuntimeDir: shortTempDir(t),
		SessionID:  testSessionID,
		CorePID:    0,
	}); err != nil {
		t.Fatalf("pending core pid was rejected: %v", err)
	}
}

func TestRemoteDoneClosesOnClose(t *testing.T) {
	client := newTestRemote(t, RemoteTimeouts{}, allowPeers)
	if err := client.Listen(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-client.Done():
		t.Fatal("Done closed before the transport was closed")
	default:
	}
	client.Close()
	select {
	case <-client.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("Done did not close with the transport")
	}
}

func TestRemoteListenSweepsRefusedSocketsOnly(t *testing.T) {
	client := newTestRemote(t, RemoteTimeouts{}, allowPeers)
	runtimeDir := filepath.Join(client.runtimeDir, remoteRuntimeDirName)
	if err := os.MkdirAll(runtimeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	stalePath := filepath.Join(runtimeDir, "core-"+strings.Repeat("a", 32)+".sock")
	stale, err := net.ListenUnix("unix", &net.UnixAddr{Name: stalePath, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	stale.SetUnlinkOnClose(false)
	if err := stale.Close(); err != nil {
		t.Fatal(err)
	}
	livePath := filepath.Join(runtimeDir, "core-"+strings.Repeat("b", 32)+".sock")
	live, err := net.ListenUnix("unix", &net.UnixAddr{Name: livePath, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	if err := client.Listen(); err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := os.Lstat(stalePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale socket still exists: %v", err)
	}
	if _, err := os.Lstat(livePath); err != nil {
		t.Fatalf("live socket was removed: %v", err)
	}
}
