//go:build unix

package app

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/wzy-777/Clash-cli/tui/internal/helperclient"
)

func TestHelperStatusUsesConfiguredSocketAndCore(t *testing.T) {
	dir := t.TempDir()
	socketPath := filepath.Join(dir, "helper.sock")
	corePath := filepath.Join(dir, "clash-cli-core")
	if err := os.WriteFile(corePath, []byte("core"), 0o700); err != nil {
		t.Fatal(err)
	}
	sum, err := helperclient.CoreSHA256(corePath)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ping" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("coreSha256") != sum {
			w.WriteHeader(http.StatusConflict)
			fmt.Fprint(w, `{"code":"coreSha256Mismatch","message":"Core SHA256 mismatch"}`)
			return
		}
		w.Header().Set("x-clash-cli-helper-protocol", helperclient.ProtocolVersion)
		fmt.Fprint(w, "/usr/lib/clash-cli/clash-cli-helper")
	})}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()

	t.Setenv("CLASH_CLI_HELPER_SOCKET", socketPath)
	t.Setenv("CLASH_CLI_CORE", corePath)
	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	status, err := application.HelperStatus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.SocketPath != socketPath || status.CorePath != corePath || status.CoreSHA256 != sum {
		t.Fatalf("status = %+v", status)
	}
	if status.Protocol != helperclient.ProtocolVersion || status.HelperPath == "" {
		t.Fatalf("status = %+v", status)
	}
}

func TestVerifyInstallableHelperRejectsUserOwnedBinary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clash-cli-helper")
	if err := os.WriteFile(path, []byte("helper"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := verifyInstallableHelper(path); err == nil {
		t.Fatal("user-owned helper was accepted for installation")
	}
}
