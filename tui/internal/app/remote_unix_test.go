//go:build unix

package app

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeHelper struct {
	t    *testing.T
	mu   sync.Mutex
	core net.Conn
}

func (f *fakeHelper) closeCore() {
	f.mu.Lock()
	if f.core != nil {
		_ = f.core.Close()
		f.core = nil
	}
	f.mu.Unlock()
}

func (f *fakeHelper) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/ping", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("x-flclash-helper-protocol", "7")
		_, _ = w.Write([]byte("/usr/lib/flclash-tui/flclash-tui-helper"))
	})
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		var params struct {
			Address   string `json:"address"`
			SessionID string `json:"sessionId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&params); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		conn, err := net.Dial("unix", params.Address)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		f.mu.Lock()
		f.core = conn
		f.mu.Unlock()
		go serveFakeCore(conn)
		_ = json.NewEncoder(w).Encode(map[string]any{"sessionId": params.SessionID, "pid": os.Getpid()})
	})
	mux.HandleFunc("/stop", func(w http.ResponseWriter, r *http.Request) {
		var params struct {
			SessionID string `json:"sessionId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&params)
		f.mu.Lock()
		if f.core != nil {
			_ = f.core.Close()
			f.core = nil
		}
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"sessionId": params.SessionID, "stopped": true})
	})
	return mux
}

func serveFakeCore(conn net.Conn) {
	defer conn.Close()
	for {
		var header [4]byte
		if _, err := io.ReadFull(conn, header[:]); err != nil {
			return
		}
		data := make([]byte, binary.LittleEndian.Uint32(header[:]))
		if _, err := io.ReadFull(conn, data); err != nil {
			return
		}
		var call struct {
			ID     string `json:"id"`
			Method string `json:"method"`
		}
		if err := json.Unmarshal(data, &call); err != nil {
			return
		}
		var result any
		switch call.Method {
		case "core.initialized":
			result = true
		case "proxy.list":
			result = map[string]any{"all": []string{}, "proxies": map[string]any{}}
		}
		response, err := json.Marshal(map[string]any{"id": call.ID, "result": result})
		if err != nil {
			return
		}
		binary.LittleEndian.PutUint32(header[:], uint32(len(response)))
		if _, err := conn.Write(header[:]); err != nil {
			return
		}
		if _, err := conn.Write(response); err != nil {
			return
		}
	}
}

func newTunFixture(t *testing.T) (*App, *fakeHelper) {
	t.Helper()
	dir := t.TempDir()
	corePath := filepath.Join(dir, "flclash-tui-core")
	if err := os.WriteFile(corePath, []byte("core"), 0o700); err != nil {
		t.Fatal(err)
	}
	socketPath := filepath.Join(dir, "helper.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	helper := &fakeHelper{t: t}
	server := &http.Server{Handler: helper.handler()}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })

	t.Setenv("FLCLASH_TUI_CORE", corePath)
	t.Setenv("FLCLASH_TUI_HELPER_SOCKET", socketPath)

	application, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(application.Close)
	profile, err := application.CreateCustomProfile("Tun")
	if err != nil {
		t.Fatal(err)
	}
	document := `proxies:
  - {name: local, type: direct}
proxy-groups:
  - {name: Proxy, type: select, proxies: [local]}
rules:
  - MATCH,Proxy
`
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
	return application, helper
}

func TestTunBackendStartsAndStopsAgainstFakeHelper(t *testing.T) {
	application, _ := newTunFixture(t)
	if err := application.Start(); err != nil {
		t.Fatal(err)
	}
	if !application.Running() {
		t.Fatal("app is not running after a TUN start")
	}
	proxies, err := application.Proxies()
	if err != nil {
		t.Fatal(err)
	}
	if proxies.All == nil {
		t.Fatal("proxies were not read from the remote core")
	}
	if err := application.Stop(); err != nil {
		t.Fatal(err)
	}
	if application.Running() {
		t.Fatal("app is still running after Stop")
	}
}

func TestRemoteCoreExitFlipsToStopped(t *testing.T) {
	application, helper := newTunFixture(t)
	var cleared atomic.Bool
	application.setSystemProxy = func(_ int, enable bool, _ []string) error {
		if !enable {
			cleared.Store(true)
		}
		return nil
	}
	application.systemProxyApplied = true
	if err := application.Start(); err != nil {
		t.Fatal(err)
	}
	helper.closeCore()
	deadline := time.Now().Add(5 * time.Second)
	for application.Running() {
		if time.Now().After(deadline) {
			t.Fatal("app still reports running after the remote core exited")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !cleared.Load() {
		t.Fatal("system proxy was not cleared after the remote core exited")
	}
	if err := application.Start(); err != nil {
		t.Fatalf("restart after a remote exit: %v", err)
	}
	if err := application.Stop(); err != nil {
		t.Fatal(err)
	}
}

func TestFailedTunRestartClearsSystemProxy(t *testing.T) {
	dir := t.TempDir()
	corePath := filepath.Join(dir, "flclash-tui-core")
	if err := os.WriteFile(corePath, []byte("core"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FLCLASH_TUI_CORE", corePath)
	t.Setenv("FLCLASH_TUI_HELPER_SOCKET", filepath.Join(dir, "missing-helper.sock"))
	port, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	application, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	profile, err := application.CreateCustomProfile("Local")
	if err != nil {
		t.Fatal(err)
	}
	document := "proxies:\n  - {name: local, type: direct}\nproxy-groups:\n  - {name: Proxy, type: select, proxies: [local]}\nrules:\n  - MATCH,Proxy\n"
	if err := application.ApplyCustomProfileDocument(profile.Name, []byte(document)); err != nil {
		t.Fatal(err)
	}
	if err := application.Activate(profile.Name); err != nil {
		t.Fatal(err)
	}
	var applied, cleared atomic.Bool
	application.setSystemProxy = func(_ int, enable bool, _ []string) error {
		if enable {
			applied.Store(true)
		} else {
			cleared.Store(true)
		}
		return nil
	}
	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.MixedPort = port
		settings.SystemProxy = true
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	if err := application.Start(); err != nil {
		t.Fatal(err)
	}
	if !applied.Load() {
		t.Fatal("system proxy was not applied at start")
	}
	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.Tun = true
		return settings
	}); err == nil {
		t.Fatal("tun restart succeeded without a helper")
	}
	if !cleared.Load() {
		t.Fatal("system proxy was not cleared after a failed tun restart")
	}
	if application.Running() {
		t.Fatal("app reports running after a failed tun restart")
	}
}

func freePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}
