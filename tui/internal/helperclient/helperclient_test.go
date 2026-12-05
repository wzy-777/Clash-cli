//go:build unix

package helperclient

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	testSessionID = "0123456789abcdef0123456789abcdef"
	testAddress   = "/run/user/4242/flclash-tui/core-" + testSessionID + ".sock"
)

var testCoreBytes = []byte("test core executable")

func testCoreSHA(t *testing.T) string {
	t.Helper()
	sum := sha256.Sum256(testCoreBytes)
	return hex.EncodeToString(sum[:])
}

func newTestClient(t *testing.T, handler http.HandlerFunc, configure func(*Config)) *Client {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatalf("chmod temp dir: %v", err)
	}
	socketPath := filepath.Join(dir, "helper.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatalf("listen on unix socket: %v", err)
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: time.Second,
	}
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		_ = server.Serve(listener)
	}()
	t.Cleanup(func() {
		_ = server.Close()
		_ = listener.Close()
		<-serveDone
	})

	corePath := filepath.Join(dir, "core")
	if err := os.WriteFile(corePath, testCoreBytes, 0o755); err != nil {
		t.Fatalf("write core file: %v", err)
	}
	config := Config{
		SocketPath: socketPath,
		CorePath:   corePath,
		Timeout:    5 * time.Second,
	}
	if configure != nil {
		configure(&config)
	}
	client, err := New(config)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return client
}

func assertHelperError(t *testing.T, err error, code string, status int) *Error {
	t.Helper()
	if err == nil {
		t.Fatalf("error = nil, want helper error %q", code)
	}
	var helperErr *Error
	if !errors.As(err, &helperErr) {
		t.Fatalf("error %v is not a *helperclient.Error", err)
	}
	if helperErr.Code != code {
		t.Fatalf("error code = %q, want %q (error: %v)", helperErr.Code, code, err)
	}
	if status != 0 && helperErr.Status != status {
		t.Fatalf("error status = %d, want %d", helperErr.Status, status)
	}
	return helperErr
}

func writeJSON(t *testing.T, w http.ResponseWriter, status int, value any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		t.Errorf("encode response: %v", err)
	}
}

func TestPingSendsCoreDigestAndReturnsHelperPath(t *testing.T) {
	const helperPath = "/usr/lib/flclash-tui/flclash-tui-helper"
	wantDigest := testCoreSHA(t)
	var requests atomic.Int64
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if r.URL.Path != "/ping" {
			t.Errorf("path = %s, want /ping", r.URL.Path)
		}
		if got := r.URL.Query().Get("coreSha256"); got != wantDigest {
			t.Errorf("coreSha256 = %q, want %q", got, wantDigest)
		}
		if got := r.Header.Get("User-Agent"); got != userAgent {
			t.Errorf("User-Agent = %q, want %q", got, userAgent)
		}
		if got := r.Host; got != "FlClashHelperService" {
			t.Errorf("Host = %q, want FlClashHelperService", got)
		}
		w.Header().Set(protocolHeader, ProtocolVersion)
		_, _ = io.WriteString(w, helperPath+"\n")
	}, nil)

	got, err := client.Ping(context.Background())
	if err != nil {
		t.Fatalf("Ping() error = %v", err)
	}
	if got != helperPath {
		t.Fatalf("Ping() = %q, want %q", got, helperPath)
	}
	if requests.Load() != 1 {
		t.Fatalf("helper received %d requests, want 1", requests.Load())
	}
}

func TestPingRejectsProtocolHeaderMismatch(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(protocolHeader, "6")
		_, _ = io.WriteString(w, "/usr/lib/flclash-tui/flclash-tui-helper")
	}, nil)

	_, err := client.Ping(context.Background())
	helperErr := assertHelperError(t, err, "protocolMismatch", http.StatusOK)
	if !strings.Contains(helperErr.Message, "6") || !strings.Contains(helperErr.Message, ProtocolVersion) {
		t.Fatalf("message = %q, want both protocol versions", helperErr.Message)
	}
}

func TestPingSurfacesCoreSHA256Mismatch(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(protocolHeader, ProtocolVersion)
		writeJSON(t, w, http.StatusConflict, map[string]string{
			"code":    "coreSha256Mismatch",
			"message": "Core SHA256 mismatch",
		})
	}, nil)

	_, err := client.Ping(context.Background())
	helperErr := assertHelperError(t, err, "coreSha256Mismatch", http.StatusConflict)
	if helperErr.Message != "Core SHA256 mismatch" {
		t.Fatalf("message = %q", helperErr.Message)
	}
}

func TestPingDoesNotContactHelperWithoutACoreFile(t *testing.T) {
	var requests atomic.Int64
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusOK)
	}, nil)
	if err := os.Remove(client.corePath); err != nil {
		t.Fatalf("remove core file: %v", err)
	}

	_, err := client.Ping(context.Background())
	if err == nil {
		t.Fatal("Ping() error = nil, want a core hashing error")
	}
	if requests.Load() != 0 {
		t.Fatalf("helper received %d requests, want 0", requests.Load())
	}
}

func TestStartSendsValidatedRequest(t *testing.T) {
	received := make(chan startParams, 1)
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if r.URL.Path != "/start" {
			t.Errorf("path = %s, want /start", r.URL.Path)
		}
		if got := r.Header.Get("Content-Type"); got != jsonContentType {
			t.Errorf("Content-Type = %q, want %q", got, jsonContentType)
		}
		var params startParams
		if err := json.NewDecoder(r.Body).Decode(&params); err != nil {
			t.Errorf("decode start request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		received <- params
		writeJSON(t, w, http.StatusOK, StartResult{SessionID: params.SessionID, PID: 4242})
	}, nil)

	result, err := client.Start(context.Background(), testSessionID, testAddress)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if result != (StartResult{SessionID: testSessionID, PID: 4242}) {
		t.Fatalf("Start() = %+v", result)
	}
	sent := <-received
	if sent != (startParams{Address: testAddress, SessionID: testSessionID}) {
		t.Fatalf("request body = %+v", sent)
	}
}

func TestStartRejectsInvalidArgumentsWithoutSending(t *testing.T) {
	var requests atomic.Int64
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}, nil)

	cases := []struct {
		name      string
		sessionID string
		address   string
		code      string
	}{
		{"uppercase session", strings.ToUpper(testSessionID), testAddress, "invalidSessionId"},
		{"short session", testSessionID[:31], testAddress, "invalidSessionId"},
		{"non-hex session", "g" + testSessionID[1:], testAddress, "invalidSessionId"},
		{"empty session", "", testAddress, "invalidSessionId"},
		{"relative address", testSessionID, "run/flclash-tui/core.sock", "invalidAddress"},
		{"empty address", testSessionID, "", "invalidAddress"},
		{"root address", testSessionID, "/", "invalidAddress"},
		{"unclean address", testSessionID, "/run//user/4242/flclash-tui/core-" + testSessionID + ".sock", "invalidAddress"},
		{"nul address", testSessionID, testAddress + "\x00", "invalidAddress"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := client.Start(context.Background(), testCase.sessionID, testCase.address)
			assertHelperError(t, err, testCase.code, 0)
		})
	}

	if requests.Load() != 0 {
		t.Fatalf("helper received %d requests, want 0", requests.Load())
	}
}

func TestStartSurfacesHelperErrorCodes(t *testing.T) {
	cases := []struct {
		name   string
		status int
		code   string
	}{
		{"core mismatch", http.StatusConflict, "coreSha256Mismatch"},
		{"core verification", http.StatusConflict, "coreVerificationFailed"},
		{"launch failure", http.StatusInternalServerError, "processLaunchFailed"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				writeJSON(t, w, testCase.status, map[string]string{
					"code":    testCase.code,
					"message": "helper refused the launch",
				})
			}, nil)

			result, err := client.Start(context.Background(), testSessionID, testAddress)
			if result != (StartResult{}) {
				t.Fatalf("Start() result = %+v, want zero value", result)
			}
			helperErr := assertHelperError(t, err, testCase.code, testCase.status)
			if helperErr.Message != "helper refused the launch" {
				t.Fatalf("message = %q", helperErr.Message)
			}
		})
	}
}

func TestStartRejectsAProtocolHeaderMismatch(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(protocolHeader, "6")
		writeJSON(t, w, http.StatusOK, StartResult{SessionID: testSessionID, PID: 4242})
	}, nil)

	_, err := client.Start(context.Background(), testSessionID, testAddress)
	assertHelperError(t, err, "protocolMismatch", http.StatusOK)
}

func TestStopAcceptsNotRunning(t *testing.T) {
	want := StopResult{SessionID: testSessionID, Stopped: false, Reason: "notRunning"}
	received := make(chan stopParams, 1)
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if r.URL.Path != "/stop" {
			t.Errorf("path = %s, want /stop", r.URL.Path)
		}
		var params stopParams
		if err := json.NewDecoder(r.Body).Decode(&params); err != nil {
			t.Errorf("decode stop request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		received <- params
		writeJSON(t, w, http.StatusOK, want)
	}, nil)

	result, err := client.Stop(context.Background(), testSessionID)
	if err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if result != want {
		t.Fatalf("Stop() = %+v, want %+v", result, want)
	}
	if sent := <-received; sent != (stopParams{SessionID: testSessionID}) {
		t.Fatalf("request body = %+v", sent)
	}
}

func TestStopAcceptsStopped(t *testing.T) {
	want := StopResult{SessionID: testSessionID, Stopped: true}
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusOK, want)
	}, nil)

	result, err := client.Stop(context.Background(), testSessionID)
	if err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if result != want {
		t.Fatalf("Stop() = %+v, want %+v", result, want)
	}
}

func TestStopSessionMismatchReturnsTheResultAndCode(t *testing.T) {
	want := StopResult{SessionID: testSessionID, Stopped: false, Reason: "sessionMismatch"}
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusConflict, want)
	}, nil)

	result, err := client.Stop(context.Background(), testSessionID)
	if result != want {
		t.Fatalf("Stop() = %+v, want %+v", result, want)
	}
	assertHelperError(t, err, "sessionMismatch", http.StatusConflict)
}

func TestStopSurfacesCoreStopFailure(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusInternalServerError, map[string]string{
			"code":    "coreStopFailed",
			"message": "Core did not exit",
		})
	}, nil)

	result, err := client.Stop(context.Background(), testSessionID)
	if result != (StopResult{}) {
		t.Fatalf("Stop() = %+v, want zero value", result)
	}
	assertHelperError(t, err, "coreStopFailed", http.StatusInternalServerError)
}

func TestStopRejectsInvalidSessionWithoutSending(t *testing.T) {
	var requests atomic.Int64
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusOK)
	}, nil)

	for _, sessionID := range []string{"", testSessionID[:31], strings.ToUpper(testSessionID), "g" + testSessionID[1:]} {
		if _, err := client.Stop(context.Background(), sessionID); err == nil {
			t.Fatalf("Stop(%q) error = nil", sessionID)
		}
	}
	if requests.Load() != 0 {
		t.Fatalf("helper received %d requests, want 0", requests.Load())
	}
}

func TestLogsReturnsBody(t *testing.T) {
	const logs = "line one\nline two"
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if r.URL.Path != "/logs" {
			t.Errorf("path = %s, want /logs", r.URL.Path)
		}
		_, _ = io.WriteString(w, logs)
	}, nil)

	got, err := client.Logs(context.Background())
	if err != nil {
		t.Fatalf("Logs() error = %v", err)
	}
	if got != logs {
		t.Fatalf("Logs() = %q, want %q", got, logs)
	}
}

func TestLogsAcceptsBodyAtCap(t *testing.T) {
	payload := bytes.Repeat([]byte("x"), maxResponseBytes)
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}, nil)

	got, err := client.Logs(context.Background())
	if err != nil {
		t.Fatalf("Logs() error = %v", err)
	}
	if len(got) != maxResponseBytes {
		t.Fatalf("Logs() returned %d bytes, want %d", len(got), maxResponseBytes)
	}
}

func TestLogsRejectsOversizedBody(t *testing.T) {
	payload := bytes.Repeat([]byte("x"), maxResponseBytes+1)
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}, nil)

	_, err := client.Logs(context.Background())
	if err == nil {
		t.Fatal("Logs() error = nil, want a size error")
	}
	if !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("error = %v, want a size error", err)
	}
}

func TestMalformedErrorBodyIsSynthesizedFromStatus(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, "upstream exploded")
	}, nil)

	_, err := client.Logs(context.Background())
	helperErr := assertHelperError(t, err, "httpStatus502", http.StatusBadGateway)
	if !strings.Contains(helperErr.Message, "upstream exploded") {
		t.Fatalf("message = %q, want the response snippet", helperErr.Message)
	}
}

func TestMalformedErrorSnippetIsBounded(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write(bytes.Repeat([]byte("z"), 4096))
	}, nil)

	_, err := client.Logs(context.Background())
	helperErr := assertHelperError(t, err, "httpStatus500", http.StatusInternalServerError)
	if len(helperErr.Message) > 1000 {
		t.Fatalf("message length = %d, want a bounded snippet", len(helperErr.Message))
	}
}

func TestMissingSocketReturnsATransportError(t *testing.T) {
	dir := t.TempDir()
	client, err := New(Config{
		SocketPath: filepath.Join(dir, "absent.sock"),
		CorePath:   filepath.Join(dir, "core"),
		Timeout:    time.Second,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	_, err = client.Start(context.Background(), testSessionID, testAddress)
	if err == nil {
		t.Fatal("Start() error = nil, want a transport error")
	}
	var helperErr *Error
	if errors.As(err, &helperErr) {
		t.Fatalf("transport failure became a helper error: %v", err)
	}
}

func TestTimeoutCapsTheRequest(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}, func(config *Config) {
		config.Timeout = 50 * time.Millisecond
	})

	start := time.Now()
	_, err := client.Logs(context.Background())
	if err == nil {
		t.Fatal("Logs() error = nil, want a deadline error")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Logs() took %v, want the configured timeout", elapsed)
	}
}
