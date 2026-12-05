package webdav

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newTestClient(t *testing.T, server *httptest.Server) *Client {
	t.Helper()
	client, err := New(server.URL+"/dav", "user", "secret", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestNewRejectsInvalidBaseURL(t *testing.T) {
	tests := []string{
		"",
		"ftp://example.com/dav",
		"https://",
		"/dav",
		"https://user:pass@example.com/dav",
		"https://example.com/dav?token=1",
		"https://example.com/dav#fragment",
	}
	for _, base := range tests {
		t.Run(base, func(t *testing.T) {
			if _, err := New(base, "user", "secret", nil); err == nil {
				t.Fatalf("New(%q) succeeded", base)
			}
		})
	}
}

func TestNilHTTPClientUsesDefaultTimeout(t *testing.T) {
	client, err := New("https://example.com/dav", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if client.httpClient.Timeout != DefaultTimeout {
		t.Fatalf("timeout = %v, want %v", client.httpClient.Timeout, DefaultTimeout)
	}
}

func TestOptionsSendsBasicAuth(t *testing.T) {
	var mu sync.Mutex
	var user, password, method, path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser, gotPassword, _ := r.BasicAuth()
		mu.Lock()
		user, password, method, path = gotUser, gotPassword, r.Method, r.URL.Path
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := newTestClient(t, server)
	if err := client.Options(context.Background(), ""); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	if user != "user" || password != "secret" {
		t.Fatalf("credentials = %q / %q", user, password)
	}
	if method != http.MethodOptions || path != "/dav/" {
		t.Fatalf("request = %s %s", method, path)
	}
}

func TestMkcol(t *testing.T) {
	tests := []struct {
		name   string
		status int
	}{
		{"created", http.StatusCreated},
		{"already exists", http.StatusMethodNotAllowed},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var mu sync.Mutex
			var method, path string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				method, path = r.Method, r.URL.Path
				mu.Unlock()
				w.WriteHeader(test.status)
			}))
			defer server.Close()

			client := newTestClient(t, server)
			if err := client.Mkcol(context.Background(), "backups"); err != nil {
				t.Fatal(err)
			}

			mu.Lock()
			defer mu.Unlock()
			if method != methodMkcol || path != "/dav/backups/" {
				t.Fatalf("request = %s %s", method, path)
			}
		})
	}
}

func TestPutGetRoundTrip(t *testing.T) {
	var mu sync.Mutex
	files := map[string][]byte{}
	var contentType string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			data, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			mu.Lock()
			files[r.URL.Path] = data
			contentType = r.Header.Get("Content-Type")
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			mu.Lock()
			data, ok := files[r.URL.Path]
			mu.Unlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(data)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()

	client := newTestClient(t, server)
	payload := []byte("archive contents")
	if err := client.Put(context.Background(), "backups/archive.zip", payload); err != nil {
		t.Fatal(err)
	}
	got, err := client.Get(context.Background(), "backups/archive.zip")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("GET body = %q, want %q", got, payload)
	}

	mu.Lock()
	defer mu.Unlock()
	if !bytes.Equal(files["/dav/backups/archive.zip"], payload) {
		t.Fatalf("stored body = %q", files["/dav/backups/archive.zip"])
	}
	if contentType != "application/octet-stream" {
		t.Fatalf("content type = %q", contentType)
	}
}

func TestRedirectPreservesMethod(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		status     int
		startPath  string
		targetPath string
		call       func(context.Context, *Client) error
	}{
		{
			name:       "put found",
			method:     http.MethodPut,
			status:     http.StatusFound,
			startPath:  "/dav/old",
			targetPath: "/dav/new",
			call: func(ctx context.Context, client *Client) error {
				return client.Put(ctx, "old", []byte("payload"))
			},
		},
		{
			name:       "mkcol temporary",
			method:     methodMkcol,
			status:     http.StatusTemporaryRedirect,
			startPath:  "/dav/old/",
			targetPath: "/dav/new",
			call: func(ctx context.Context, client *Client) error {
				return client.Mkcol(ctx, "old")
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var mu sync.Mutex
			var methods []string
			var body []byte
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data, _ := io.ReadAll(r.Body)
				mu.Lock()
				methods = append(methods, r.Method+" "+r.URL.Path)
				if r.URL.Path == test.targetPath {
					body = data
				}
				mu.Unlock()
				if r.URL.Path == test.startPath {
					w.Header().Set("Location", test.targetPath)
					w.WriteHeader(test.status)
					return
				}
				w.WriteHeader(http.StatusCreated)
			}))
			defer server.Close()

			client := newTestClient(t, server)
			if err := test.call(context.Background(), client); err != nil {
				t.Fatal(err)
			}

			mu.Lock()
			defer mu.Unlock()
			want := []string{
				test.method + " " + test.startPath,
				test.method + " " + test.targetPath,
			}
			if !slices.Equal(methods, want) {
				t.Fatalf("methods = %v, want %v", methods, want)
			}
			if test.method == http.MethodPut && !bytes.Equal(body, []byte("payload")) {
				t.Fatalf("redirected body = %q", body)
			}
		})
	}
}

func TestRedirectLimit(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Location", "/dav/again")
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer server.Close()

	client := newTestClient(t, server)
	err := client.Options(context.Background(), "")
	if !errors.Is(err, ErrTooManyRedirects) {
		t.Fatalf("error = %v, want ErrTooManyRedirects", err)
	}
	if got := requests.Load(); got != maxRedirects+1 {
		t.Fatalf("requests = %d, want %d", got, maxRedirects+1)
	}
}

func TestRedirectDropsAuthorizationAcrossOrigins(t *testing.T) {
	var mu sync.Mutex
	var authorization string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		authorization = r.Header.Get("Authorization")
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer target.Close()

	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", target.URL+"/dav/")
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer source.Close()

	client, err := New(source.URL+"/dav", "user", "secret", source.Client())
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Options(context.Background(), ""); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	if authorization != "" {
		t.Fatalf("authorization was forwarded: %q", authorization)
	}
}

func TestUnsafePaths(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := newTestClient(t, server)
	tests := []string{
		"/absolute",
		"../up",
		"..",
		".",
		"a/../b",
		"./a",
		"a//b",
		`a\b`,
		"a?b",
		"a#b",
		"%2e%2e/x",
		"a/%2F/b",
		"a/%00b",
		"a/%zz",
		"/",
	}
	for _, path := range tests {
		t.Run(path, func(t *testing.T) {
			if _, err := client.Get(context.Background(), path); !errors.Is(err, ErrUnsafePath) {
				t.Fatalf("Get(%q) error = %v, want ErrUnsafePath", path, err)
			}
		})
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("server received %d requests for unsafe paths", got)
	}
}

func TestResolveEscapesSafePath(t *testing.T) {
	var mu sync.Mutex
	var path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		path = r.URL.Path
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := newTestClient(t, server)
	if err := client.Options(context.Background(), "my backups/2026"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if path != "/dav/my backups/2026/" {
		t.Fatalf("path = %q", path)
	}
}

func TestStatusErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		method string
		path   string
		call   func(context.Context, *Client) error
	}{
		{
			name:   "get missing",
			status: http.StatusNotFound,
			method: http.MethodGet,
			path:   "missing.zip",
			call: func(ctx context.Context, client *Client) error {
				_, err := client.Get(ctx, "missing.zip")
				return err
			},
		},
		{
			name:   "put forbidden",
			status: http.StatusForbidden,
			method: http.MethodPut,
			path:   "readonly.zip",
			call: func(ctx context.Context, client *Client) error {
				return client.Put(ctx, "readonly.zip", []byte("payload"))
			},
		},
		{
			name:   "mkcol failed",
			status: http.StatusInternalServerError,
			method: methodMkcol,
			path:   "backups",
			call: func(ctx context.Context, client *Client) error {
				return client.Mkcol(ctx, "backups")
			},
		},
		{
			name:   "options unauthorized",
			status: http.StatusUnauthorized,
			method: http.MethodOptions,
			path:   "backups",
			call: func(ctx context.Context, client *Client) error {
				return client.Options(ctx, "backups")
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
			}))
			defer server.Close()

			client := newTestClient(t, server)
			err := test.call(context.Background(), client)
			var statusErr *StatusError
			if !errors.As(err, &statusErr) {
				t.Fatalf("error = %v, want *StatusError", err)
			}
			if statusErr.Method != test.method || statusErr.Path != test.path || statusErr.StatusCode != test.status {
				t.Fatalf("status error = %+v", statusErr)
			}
			if !strings.Contains(err.Error(), http.StatusText(test.status)) {
				t.Fatalf("error = %q, want status text", err)
			}
		})
	}
}

func TestGetBodyLimit(t *testing.T) {
	const limit = 8
	tests := []struct {
		name    string
		size    int
		chunked bool
		wantErr bool
	}{
		{"at limit", limit, false, false},
		{"over limit", limit + 1, false, true},
		{"over limit chunked", limit + 1, true, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				if test.chunked {
					w.(http.Flusher).Flush()
				}
				_, _ = w.Write(bytes.Repeat([]byte("x"), test.size))
			}))
			defer server.Close()

			client := newTestClient(t, server)
			client.MaxResponseBytes = limit
			data, err := client.Get(context.Background(), "file")
			if test.wantErr {
				if !errors.Is(err, ErrResponseTooLarge) {
					t.Fatalf("error = %v, want ErrResponseTooLarge", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(data) != test.size {
				t.Fatalf("body length = %d, want %d", len(data), test.size)
			}
		})
	}
}

func TestContextDeadline(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()

	client := newTestClient(t, server)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := client.Get(ctx, "slow"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want context.DeadlineExceeded", err)
	}
}

func TestStatusErrorFormat(t *testing.T) {
	err := (&StatusError{Method: http.MethodPut, Path: "", StatusCode: 403, Status: "403 Forbidden"}).Error()
	want := fmt.Sprintf("webdav %s / failed: 403 Forbidden", http.MethodPut)
	if err != want {
		t.Fatalf("error = %q, want %q", err, want)
	}
}

type digestTestServer struct {
	username  string
	password  string
	realm     string
	algorithm string
	qop       string
	opaque    string
	stale     bool

	mu         sync.Mutex
	nonce      string
	challenges int
	requests   map[string]int
	files      map[string][]byte
	failures   []string
	cnonces    []string
	staleSent  bool
}

func newDigestTestServer() *digestTestServer {
	return &digestTestServer{
		username:  "user",
		password:  "secret",
		realm:     "dav",
		algorithm: "MD5",
		qop:       "auth",
		opaque:    "opaque-token",
		requests:  map[string]int{},
		files:     map[string][]byte{},
	}
}

func (s *digestTestServer) handle(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.requests[r.Method]++
	s.mu.Unlock()

	authorization := r.Header.Get("Authorization")
	if strings.HasPrefix(strings.ToLower(authorization), "digest ") {
		s.handleDigest(w, r, authorization)
		return
	}
	s.challenge(w, false)
}

func (s *digestTestServer) handleDigest(w http.ResponseWriter, r *http.Request, authorization string) {
	params, err := parseDigestAuthorization(authorization)
	if err != nil {
		s.recordFailure(err)
		s.challenge(w, false)
		return
	}
	s.mu.Lock()
	s.cnonces = append(s.cnonces, params["cnonce"])
	stale := s.stale && !s.staleSent
	if stale {
		s.staleSent = true
	}
	nonce := s.nonce
	s.mu.Unlock()
	if stale {
		s.challenge(w, true)
		return
	}
	if err := s.verify(r, params, nonce); err != nil {
		s.recordFailure(err)
		s.challenge(w, false)
		return
	}
	s.serve(w, r)
}

func (s *digestTestServer) recordFailure(err error) {
	s.mu.Lock()
	s.failures = append(s.failures, err.Error())
	s.mu.Unlock()
}

func (s *digestTestServer) challenge(w http.ResponseWriter, stale bool) {
	s.mu.Lock()
	s.challenges++
	s.nonce = fmt.Sprintf("nonce-%d", s.challenges)
	var value strings.Builder
	fmt.Fprintf(&value, `Digest realm=%q, nonce=%q`, s.realm, s.nonce)
	if s.qop != "" {
		fmt.Fprintf(&value, `, qop=%q`, s.qop)
	}
	if s.algorithm != "" {
		value.WriteString(", algorithm=" + s.algorithm)
	}
	if s.opaque != "" {
		fmt.Fprintf(&value, `, opaque=%q`, s.opaque)
	}
	if stale {
		value.WriteString(", stale=true")
	}
	s.mu.Unlock()
	w.Header().Set("WWW-Authenticate", value.String())
	w.WriteHeader(http.StatusUnauthorized)
}

func (s *digestTestServer) serve(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodOptions:
		w.WriteHeader(http.StatusNoContent)
	case methodMkcol:
		w.WriteHeader(http.StatusCreated)
	case http.MethodPut:
		data, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "read body", http.StatusInternalServerError)
			return
		}
		s.mu.Lock()
		s.files[r.URL.Path] = data
		s.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
	case http.MethodGet:
		s.mu.Lock()
		data, ok := s.files[r.URL.Path]
		s.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *digestTestServer) verify(r *http.Request, params map[string]string, nonce string) error {
	switch {
	case params["username"] != s.username:
		return fmt.Errorf("username = %q", params["username"])
	case params["realm"] != s.realm:
		return fmt.Errorf("realm = %q", params["realm"])
	case params["nonce"] != nonce:
		return fmt.Errorf("nonce = %q, want %q", params["nonce"], nonce)
	case params["uri"] != r.URL.RequestURI():
		return fmt.Errorf("uri = %q, want %q", params["uri"], r.URL.RequestURI())
	case s.opaque != "" && params["opaque"] != s.opaque:
		return fmt.Errorf("opaque = %q", params["opaque"])
	}
	if s.qop == "" {
		if params["qop"] != "" || params["nc"] != "" {
			return errors.New("unexpected qop parameters")
		}
	} else {
		if params["qop"] != "auth" {
			return fmt.Errorf("qop = %q", params["qop"])
		}
		if params["nc"] != "00000001" {
			return fmt.Errorf("nc = %q", params["nc"])
		}
		if params["cnonce"] == "" {
			return errors.New("missing cnonce")
		}
	}
	if params["algorithm"] != "" {
		_, _, canonical, err := testDigestAlgorithm(params["algorithm"])
		if err != nil {
			return err
		}
		_, _, expected, err := testDigestAlgorithm(s.algorithm)
		if err != nil {
			return err
		}
		if canonical != expected {
			return fmt.Errorf("algorithm = %q", params["algorithm"])
		}
	}
	expected, err := s.expectedResponse(r, params)
	if err != nil {
		return err
	}
	if params["response"] != expected {
		return errors.New("response mismatch")
	}
	return nil
}

func (s *digestTestServer) expectedResponse(r *http.Request, params map[string]string) (string, error) {
	newHash, session, _, err := testDigestAlgorithm(s.algorithm)
	if err != nil {
		return "", err
	}
	ha1 := testDigestHex(newHash, s.username+":"+s.realm+":"+s.password)
	if session {
		ha1 = testDigestHex(newHash, ha1+":"+params["nonce"]+":"+params["cnonce"])
	}
	ha2 := testDigestHex(newHash, r.Method+":"+params["uri"])
	if params["qop"] != "" {
		return testDigestHex(newHash, ha1+":"+params["nonce"]+":"+params["nc"]+":"+params["cnonce"]+":"+params["qop"]+":"+ha2), nil
	}
	return testDigestHex(newHash, ha1+":"+params["nonce"]+":"+ha2), nil
}

func testDigestAlgorithm(name string) (func() hash.Hash, bool, string, error) {
	switch strings.ToUpper(strings.TrimSpace(name)) {
	case "", "MD5":
		return md5.New, false, "MD5", nil
	case "MD5-SESS":
		return md5.New, true, "MD5-sess", nil
	case "SHA-256":
		return sha256.New, false, "SHA-256", nil
	case "SHA-256-SESS":
		return sha256.New, true, "SHA-256-sess", nil
	default:
		return nil, false, "", fmt.Errorf("test: unsupported algorithm %q", name)
	}
}

func testDigestHex(newHash func() hash.Hash, value string) string {
	digest := newHash()
	_, _ = io.WriteString(digest, value)
	return hex.EncodeToString(digest.Sum(nil))
}

func parseDigestAuthorization(header string) (map[string]string, error) {
	const prefix = "digest "
	if len(header) < len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return nil, fmt.Errorf("scheme = %q", header)
	}
	params := map[string]string{}
	for _, field := range splitAuthFields(header[len(prefix):]) {
		name, value, ok := strings.Cut(field, "=")
		if !ok {
			return nil, fmt.Errorf("malformed authorization field %q", field)
		}
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			return nil, errors.New("empty authorization parameter")
		}
		value = strings.TrimSpace(value)
		if strings.HasPrefix(value, `"`) {
			unquoted, err := unquoteAuthValue(value)
			if err != nil {
				return nil, err
			}
			value = unquoted
		}
		params[name] = value
	}
	return params, nil
}

func splitAuthFields(value string) []string {
	var fields []string
	start := 0
	quoted := false
	escaped := false
	for i := 0; i < len(value); i++ {
		switch {
		case escaped:
			escaped = false
		case value[i] == '\\' && quoted:
			escaped = true
		case value[i] == '"':
			quoted = !quoted
		case value[i] == ',' && !quoted:
			fields = append(fields, strings.TrimSpace(value[start:i]))
			start = i + 1
		}
	}
	return append(fields, strings.TrimSpace(value[start:]))
}

func unquoteAuthValue(value string) (string, error) {
	if len(value) < 2 || value[0] != '"' || value[len(value)-1] != '"' {
		return "", fmt.Errorf("invalid quoted value %q", value)
	}
	var unquoted strings.Builder
	for i := 1; i < len(value)-1; i++ {
		switch value[i] {
		case '\\':
			i++
			if i >= len(value)-1 {
				return "", errors.New("trailing escape in quoted value")
			}
			unquoted.WriteByte(value[i])
		case '"':
			return "", errors.New("unescaped quote in quoted value")
		default:
			unquoted.WriteByte(value[i])
		}
	}
	return unquoted.String(), nil
}

func TestDigestAuthentication(t *testing.T) {
	tests := []struct {
		name      string
		algorithm string
		opaque    string
	}{
		{"md5", "MD5", "opaque-token"},
		{"sha256", "SHA-256", ""},
		{"md5 sess", "MD5-sess", "opaque-token"},
		{"sha256 sess", "SHA-256-sess", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			digest := newDigestTestServer()
			digest.algorithm = test.algorithm
			digest.opaque = test.opaque
			server := httptest.NewServer(http.HandlerFunc(digest.handle))
			defer server.Close()

			client := newTestClient(t, server)
			payload := []byte("archive contents")
			if err := client.Options(context.Background(), ""); err != nil {
				t.Fatalf("OPTIONS: %v", err)
			}
			if err := client.Mkcol(context.Background(), "backups"); err != nil {
				t.Fatalf("MKCOL: %v", err)
			}
			if err := client.Put(context.Background(), "backups/archive.zip", payload); err != nil {
				t.Fatalf("PUT: %v", err)
			}
			got, err := client.Get(context.Background(), "backups/archive.zip")
			if err != nil {
				t.Fatalf("GET: %v", err)
			}
			if !bytes.Equal(got, payload) {
				t.Fatalf("GET body = %q, want %q", got, payload)
			}

			digest.mu.Lock()
			defer digest.mu.Unlock()
			if len(digest.failures) != 0 {
				t.Fatalf("server rejected digest: %v", digest.failures)
			}
			if digest.challenges != 4 {
				t.Fatalf("challenges = %d, want 4", digest.challenges)
			}
			for _, method := range []string{http.MethodOptions, methodMkcol, http.MethodPut, http.MethodGet} {
				if digest.requests[method] != 2 {
					t.Fatalf("%s requests = %d, want 2", method, digest.requests[method])
				}
			}
		})
	}
}

func TestDigestLegacyNoQop(t *testing.T) {
	digest := newDigestTestServer()
	digest.qop = ""
	digest.algorithm = ""
	server := httptest.NewServer(http.HandlerFunc(digest.handle))
	defer server.Close()

	client := newTestClient(t, server)
	if err := client.Options(context.Background(), ""); err != nil {
		t.Fatal(err)
	}

	digest.mu.Lock()
	defer digest.mu.Unlock()
	if len(digest.failures) != 0 {
		t.Fatalf("server rejected digest: %v", digest.failures)
	}
	if digest.requests[http.MethodOptions] != 2 {
		t.Fatalf("OPTIONS requests = %d, want 2", digest.requests[http.MethodOptions])
	}
}

func TestDigestStaleRetry(t *testing.T) {
	digest := newDigestTestServer()
	digest.stale = true
	server := httptest.NewServer(http.HandlerFunc(digest.handle))
	defer server.Close()

	client := newTestClient(t, server)
	if err := client.Options(context.Background(), ""); err != nil {
		t.Fatal(err)
	}

	digest.mu.Lock()
	defer digest.mu.Unlock()
	if len(digest.failures) != 0 {
		t.Fatalf("server rejected digest: %v", digest.failures)
	}
	if digest.requests[http.MethodOptions] != 3 {
		t.Fatalf("OPTIONS requests = %d, want 3", digest.requests[http.MethodOptions])
	}
	if digest.challenges != 2 {
		t.Fatalf("challenges = %d, want 2", digest.challenges)
	}
	if len(digest.cnonces) != 2 {
		t.Fatalf("digest attempts = %d, want 2", len(digest.cnonces))
	}
	if digest.cnonces[0] == "" || digest.cnonces[0] == digest.cnonces[1] {
		t.Fatalf("cnonce was reused: %q / %q", digest.cnonces[0], digest.cnonces[1])
	}
}

func TestDigestWrongPassword(t *testing.T) {
	digest := newDigestTestServer()
	server := httptest.NewServer(http.HandlerFunc(digest.handle))
	defer server.Close()

	client, err := New(server.URL+"/dav", "user", "wrong-secret", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	err = client.Options(context.Background(), "")
	var statusErr *StatusError
	if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("error = %v, want 401 StatusError", err)
	}
	if strings.Contains(err.Error(), "wrong-secret") {
		t.Fatalf("error leaked the password: %q", err)
	}

	digest.mu.Lock()
	defer digest.mu.Unlock()
	if digest.requests[http.MethodOptions] != 2 {
		t.Fatalf("OPTIONS requests = %d, want 2", digest.requests[http.MethodOptions])
	}
	if len(digest.cnonces) != 1 || strings.Contains(err.Error(), digest.cnonces[0]) {
		t.Fatalf("error leaked the cnonce: %q", err)
	}
}

func TestDigestAuthIntUnsupported(t *testing.T) {
	digest := newDigestTestServer()
	digest.qop = "auth-int"
	server := httptest.NewServer(http.HandlerFunc(digest.handle))
	defer server.Close()

	client := newTestClient(t, server)
	err := client.Options(context.Background(), "")
	if !errors.Is(err, ErrDigestUnsupported) {
		t.Fatalf("error = %v, want ErrDigestUnsupported", err)
	}
	if !strings.Contains(err.Error(), "auth-int") {
		t.Fatalf("error = %q, want the offered qop", err)
	}

	digest.mu.Lock()
	defer digest.mu.Unlock()
	if digest.requests[http.MethodOptions] != 1 {
		t.Fatalf("OPTIONS requests = %d, want 1", digest.requests[http.MethodOptions])
	}
	if len(digest.cnonces) != 0 {
		t.Fatalf("digest retry was sent for auth-int: %v", digest.cnonces)
	}
}

func TestDigestChallengeAcrossOriginsIgnored(t *testing.T) {
	digest := newDigestTestServer()
	var mu sync.Mutex
	var authorization string
	var requests atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		mu.Lock()
		authorization = r.Header.Get("Authorization")
		mu.Unlock()
		digest.challenge(w, false)
	}))
	defer target.Close()

	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", target.URL+"/dav/")
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer source.Close()

	client, err := New(source.URL+"/dav", "user", "secret", source.Client())
	if err != nil {
		t.Fatal(err)
	}
	err = client.Options(context.Background(), "")
	var statusErr *StatusError
	if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("error = %v, want 401 StatusError", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if authorization != "" {
		t.Fatalf("authorization leaked across origins: %q", authorization)
	}
	if requests.Load() != 1 {
		t.Fatalf("target requests = %d, want 1", requests.Load())
	}
}

func TestParseDigestChallenge(t *testing.T) {
	header := `Basic realm="basic", DIGEST Realm="my \"realm\"", nonce="a\\b", qop="auth,auth-int", opaque="token", stale=TRUE, algorithm=sha-256-sess, userhash=true`
	challenge, ok := findDigestChallenge([]string{header})
	if !ok {
		t.Fatal("digest challenge not found")
	}
	if challenge.realm != `my "realm"` {
		t.Fatalf("realm = %q", challenge.realm)
	}
	if challenge.nonce != `a\b` {
		t.Fatalf("nonce = %q", challenge.nonce)
	}
	if challenge.qop != "auth,auth-int" || challenge.opaque != "token" {
		t.Fatalf("qop / opaque = %q / %q", challenge.qop, challenge.opaque)
	}
	if !challenge.stale || !challenge.userhash || !challenge.hasAlgorithm {
		t.Fatalf("flags = stale:%t userhash:%t algorithm:%t", challenge.stale, challenge.userhash, challenge.hasAlgorithm)
	}
	if challenge.algorithm != "sha-256-sess" {
		t.Fatalf("algorithm = %q", challenge.algorithm)
	}

	oversized := `Digest realm="dav", nonce="` + strings.Repeat("n", maxAuthChallengeBytes) + `"`
	if _, ok := findDigestChallenge([]string{oversized}); ok {
		t.Fatal("oversized challenge was parsed")
	}
}
