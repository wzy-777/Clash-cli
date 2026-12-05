package helperclient

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDefaultCorePath(t *testing.T) {
	t.Setenv(corePathEnv, "/opt/flclash/flclash-tui-core")
	got, err := DefaultCorePath()
	if err != nil {
		t.Fatalf("DefaultCorePath() error = %v", err)
	}
	if got != "/opt/flclash/flclash-tui-core" {
		t.Fatalf("DefaultCorePath() = %q, want the environment override", got)
	}

	candidates := corePathCandidates()
	want := map[string]bool{defaultCorePath: false, "/usr/local/lib/flclash-tui/flclash-tui-core": false}
	for _, candidate := range candidates {
		if _, ok := want[candidate]; ok {
			want[candidate] = true
		}
	}
	for candidate, found := range want {
		if !found {
			t.Fatalf("core path candidates are missing %q: %v", candidate, candidates)
		}
	}
}

func newTestCorePath(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "flclash-tui-core")
	if err := os.WriteFile(path, []byte("core"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCoreSHA256(t *testing.T) {
	corePath := filepath.Join(t.TempDir(), "core")
	if err := os.WriteFile(corePath, []byte("test"), 0o600); err != nil {
		t.Fatalf("write core file: %v", err)
	}
	got, err := CoreSHA256(corePath)
	if err != nil {
		t.Fatalf("CoreSHA256() error = %v", err)
	}
	const want = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	if got != want {
		t.Fatalf("CoreSHA256() = %q, want %q", got, want)
	}

	if _, err := CoreSHA256(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("CoreSHA256() error = nil for a missing file")
	}
	if _, err := CoreSHA256(""); err == nil {
		t.Fatal("CoreSHA256() error = nil for an empty path")
	}
}

func TestNewDefaults(t *testing.T) {
	corePath := newTestCorePath(t)
	t.Setenv(corePathEnv, corePath)
	client, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if client.corePath != corePath {
		t.Fatalf("core path = %q, want %q", client.corePath, corePath)
	}
	if client.timeout != defaultTimeout {
		t.Fatalf("timeout = %v, want %v", client.timeout, defaultTimeout)
	}
	transport, ok := client.httpClient.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport = %T, want *http.Transport", client.httpClient.Transport)
	}
	if transport.Proxy != nil {
		t.Fatal("transport proxy is set, want a direct Unix connection")
	}
	if transport.DialContext == nil {
		t.Fatal("transport has no Unix dialer")
	}
}

func TestNewDoesNotMutateCallerClient(t *testing.T) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyFromEnvironment
	transport.DialContext = func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("caller dialer must stay untouched")
	}
	caller := &http.Client{Transport: transport, Timeout: time.Minute}

	t.Setenv(corePathEnv, newTestCorePath(t))
	client, err := New(Config{HTTPClient: caller})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if client.httpClient == caller {
		t.Fatal("New() kept the caller's client, want a copy")
	}
	if caller.Transport != transport {
		t.Fatal("New() replaced the caller's transport")
	}
	if transport.Proxy == nil {
		t.Fatal("New() cleared the caller's proxy")
	}
	if transport.DialContext == nil {
		t.Fatal("New() cleared the caller's dialer")
	}
	if client.httpClient.Timeout != time.Minute {
		t.Fatalf("client timeout = %v, want the caller's timeout", client.httpClient.Timeout)
	}
	cloned, ok := client.httpClient.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport = %T, want *http.Transport", client.httpClient.Transport)
	}
	if cloned == transport {
		t.Fatal("New() reused the caller's transport")
	}
	if cloned.Proxy != nil {
		t.Fatal("client transport proxy is set, want a direct Unix connection")
	}
}

type stubRoundTripper struct{}

func (stubRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("unused")
}

func TestNewReplacesUnknownTransport(t *testing.T) {
	t.Setenv(corePathEnv, newTestCorePath(t))
	client, err := New(Config{HTTPClient: &http.Client{Transport: stubRoundTripper{}}})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	transport, ok := client.httpClient.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport = %T, want the Unix transport", client.httpClient.Transport)
	}
	if transport.DialContext == nil || transport.Proxy != nil {
		t.Fatal("replacement transport is not a direct Unix transport")
	}
}

func TestErrorFormatting(t *testing.T) {
	helperErr := &Error{Code: "coreVerificationFailed", Message: "Core executable is not a regular file", Status: 409}
	const want = "helperclient: coreVerificationFailed: Core executable is not a regular file (HTTP 409)"
	if got := helperErr.Error(); got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}

	localErr := &Error{Code: "invalidSessionId", Message: "bad session"}
	if got := localErr.Error(); strings.Contains(got, "HTTP") {
		t.Fatalf("Error() = %q, want no HTTP status for a local error", got)
	}
}

func TestValidSessionID(t *testing.T) {
	if !validSessionID("0123456789abcdef0123456789abcdef") {
		t.Fatal("validSessionID() rejected a valid ID")
	}
	for _, id := range []string{
		"",
		"0123456789abcdef0123456789abcde",
		"0123456789abcdef0123456789abcdef0",
		"ABCDEF0123456789abcdef0123456789",
		"0123456789abcdef0123456789abcdeg",
		"0123456789abcdef0123456789abcde-",
	} {
		if validSessionID(id) {
			t.Fatalf("validSessionID(%q) = true", id)
		}
	}
}

func TestValidSocketAddress(t *testing.T) {
	for _, address := range []string{
		"/run/user/4242/flclash-tui/core-0123456789abcdef0123456789abcdef.sock",
		"/tmp/helper.sock",
	} {
		if !validSocketAddress(address) {
			t.Fatalf("validSocketAddress(%q) = false", address)
		}
	}
	for _, address := range []string{
		"",
		"/",
		"run/user/4242/core.sock",
		"/run//user/4242/core.sock",
		"/run/user/4242/core.sock/",
		"/run/user/4242/../core.sock",
		"/run/user/4242/core.sock\x00",
	} {
		if validSocketAddress(address) {
			t.Fatalf("validSocketAddress(%q) = true", address)
		}
	}
}
