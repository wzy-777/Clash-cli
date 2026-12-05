package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chen08209/flclash-tui/internal/webdav"
)

func testWebDAVSettings(serverURL string) WebDAVSettings {
	return WebDAVSettings{
		URL:        serverURL + "/dav",
		Username:   "user",
		Password:   "secret",
		RemotePath: "FlClashTUI",
	}
}

func TestWebDAVSettingsSaveLoadAndRedaction(t *testing.T) {
	dataDir := t.TempDir()
	settings := WebDAVSettings{
		URL:        "https://dav.example.com/remote.php/dav/files/user",
		Username:   "alice",
		Password:   "correct horse battery staple",
		RemotePath: "backups",
	}
	if err := SaveWebDAVSettings(dataDir, settings); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dataDir, "webdav.json")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("webdav.json mode = %v, want 0600", info.Mode().Perm())
	}
	loaded, err := LoadWebDAVSettings(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded != settings {
		t.Fatalf("loaded = %+v, want %+v", loaded, settings)
	}
	redacted := loaded.Redacted()
	if redacted.Password == settings.Password {
		t.Fatal("redacted settings exposed the password")
	}
	if redacted.Password == "" {
		t.Fatal("redacted settings did not mark the password")
	}
	if loaded.Password != settings.Password {
		t.Fatal("redaction mutated the original settings")
	}
	data, err := json.Marshal(redacted)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(settings.Password)) {
		t.Fatalf("redacted JSON contains the password: %s", data)
	}
}

func TestLoadWebDAVSettingsDefaultsRemotePath(t *testing.T) {
	dataDir := t.TempDir()
	writeTestFile(t, filepath.Join(dataDir, "webdav.json"),
		`{"url":"https://dav.example.com","username":"alice","password":"secret"}`)
	settings, err := LoadWebDAVSettings(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if settings.RemotePath != DefaultWebDAVRemotePath {
		t.Fatalf("remote path = %q, want %q", settings.RemotePath, DefaultWebDAVRemotePath)
	}
}

func TestLoadWebDAVSettingsMissing(t *testing.T) {
	_, err := LoadWebDAVSettings(t.TempDir())
	if !errors.Is(err, ErrWebDAVNotConfigured) {
		t.Fatalf("error = %v, want ErrWebDAVNotConfigured", err)
	}
	if !strings.Contains(err.Error(), "webdav set") {
		t.Fatalf("error does not name the configuring command: %q", err)
	}
}

func TestWebDAVSettingsValidation(t *testing.T) {
	valid := WebDAVSettings{
		URL:        "https://dav.example.com/dav",
		Username:   "alice",
		Password:   "secret",
		RemotePath: "FlClashTUI",
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid settings rejected: %v", err)
	}
	tests := map[string]func(*WebDAVSettings){
		"empty url":            func(s *WebDAVSettings) { s.URL = "" },
		"ftp url":              func(s *WebDAVSettings) { s.URL = "ftp://dav.example.com" },
		"url without host":     func(s *WebDAVSettings) { s.URL = "https:///dav" },
		"url with user info":   func(s *WebDAVSettings) { s.URL = "https://alice:secret@dav.example.com" },
		"url with query":       func(s *WebDAVSettings) { s.URL += "?token=1" },
		"url with fragment":    func(s *WebDAVSettings) { s.URL += "#fragment" },
		"empty remote path":    func(s *WebDAVSettings) { s.RemotePath = "" },
		"absolute remote path": func(s *WebDAVSettings) { s.RemotePath = "/backups" },
		"parent remote path":   func(s *WebDAVSettings) { s.RemotePath = "../backups" },
		"nested parent":        func(s *WebDAVSettings) { s.RemotePath = "a/../b" },
		"dot segment":          func(s *WebDAVSettings) { s.RemotePath = "./backups" },
		"empty segment":        func(s *WebDAVSettings) { s.RemotePath = "a//b" },
		"backslash":            func(s *WebDAVSettings) { s.RemotePath = `a\b` },
		"query":                func(s *WebDAVSettings) { s.RemotePath = "a?b" },
		"encoded parent":       func(s *WebDAVSettings) { s.RemotePath = "%2e%2e/backups" },
		"control character":    func(s *WebDAVSettings) { s.RemotePath = "a\x00b" },
		"missing username":     func(s *WebDAVSettings) { s.Username = " " },
		"missing password":     func(s *WebDAVSettings) { s.Password = "" },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			settings := valid
			mutate(&settings)
			if err := settings.Validate(); err == nil {
				t.Fatalf("Validate accepted %+v", settings)
			}
		})
	}
}

func TestWebDAVURLValidationRedactsUserInfo(t *testing.T) {
	err := validateWebDAVURL("https://alice:supersecret@dav.example.com/dav")
	if err == nil {
		t.Fatal("url with user info was accepted")
	}
	if strings.Contains(err.Error(), "supersecret") {
		t.Fatalf("error exposed the password: %v", err)
	}
}

func TestWebDAVURLValidationRedactsMalformedUserInfo(t *testing.T) {
	err := validateWebDAVURL("https://alice:supersecret@dav .example.com/dav")
	if err == nil {
		t.Fatal("malformed url was accepted")
	}
	if strings.Contains(err.Error(), "supersecret") {
		t.Fatalf("error exposed the password: %v", err)
	}
}

func TestSaveWebDAVSettingsRejectsUnsafePath(t *testing.T) {
	dataDir := t.TempDir()
	settings := testWebDAVSettings("https://dav.example.com")
	settings.RemotePath = "../escape"
	if err := SaveWebDAVSettings(dataDir, settings); err == nil {
		t.Fatal("unsafe remote path was saved")
	}
	if _, err := os.Stat(filepath.Join(dataDir, "webdav.json")); !os.IsNotExist(err) {
		t.Fatalf("settings file was written after rejection: %v", err)
	}
}

func TestCheckWebDAV(t *testing.T) {
	var mu sync.Mutex
	var method, path, user, password string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser, gotPassword, _ := r.BasicAuth()
		mu.Lock()
		method, path, user, password = r.Method, r.URL.Path, gotUser, gotPassword
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	if err := CheckWebDAV(context.Background(), testWebDAVSettings(server.URL)); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if method != http.MethodOptions || path != "/dav/" {
		t.Fatalf("request = %s %s", method, path)
	}
	if user != "user" || password != "secret" {
		t.Fatalf("credentials = %q / %q", user, password)
	}
}

func TestCheckWebDAVErrors(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer server.Close()
		err := CheckWebDAV(context.Background(), testWebDAVSettings(server.URL))
		if err == nil {
			t.Fatal("unauthorized server was accepted")
		}
		if !strings.Contains(err.Error(), "authentication") {
			t.Fatalf("error is not actionable: %v", err)
		}
		var status *webdav.StatusError
		if !errors.As(err, &status) || status.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status error was lost: %v", err)
		}
	})
	t.Run("redirect loop", func(t *testing.T) {
		var server *httptest.Server
		server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", server.URL+"/dav/")
			w.WriteHeader(http.StatusTemporaryRedirect)
		}))
		defer server.Close()
		err := CheckWebDAV(context.Background(), testWebDAVSettings(server.URL))
		if !errors.Is(err, webdav.ErrTooManyRedirects) {
			t.Fatalf("error = %v, want ErrTooManyRedirects", err)
		}
		if !strings.Contains(err.Error(), "redirected too many times") {
			t.Fatalf("error is not actionable: %v", err)
		}
	})
}

func TestWebDAVBackupUploadsArchive(t *testing.T) {
	dataDir := t.TempDir()
	writeTestFile(t, filepath.Join(dataDir, "settings.json"), `{"mixed_port": 7890}`)
	writeTestFile(t, filepath.Join(dataDir, "profiles.json"), `{"entries":{}}`)
	writeTestFile(t, filepath.Join(dataDir, "profiles", "alpha.yaml"), "proxies: []\n")
	tempDir := t.TempDir()
	t.Setenv("TMPDIR", tempDir)

	var mu sync.Mutex
	var mkcolPath, putPath, contentType, user, password string
	var uploaded []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			data, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			gotUser, gotPassword, _ := r.BasicAuth()
			mu.Lock()
			putPath, uploaded = r.URL.Path, data
			contentType, user, password = r.Header.Get("Content-Type"), gotUser, gotPassword
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
		case "MKCOL":
			mu.Lock()
			mkcolPath = r.URL.Path
			mu.Unlock()
			w.WriteHeader(http.StatusMethodNotAllowed)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()

	summary, err := WebDAVBackup(context.Background(), dataDir, "", testWebDAVSettings(server.URL), "")
	if err != nil {
		t.Fatal(err)
	}
	if summary.Profiles != 1 {
		t.Fatalf("profiles = %d, want 1", summary.Profiles)
	}
	wantPath := server.URL + "/dav/FlClashTUI/flclash-tui-backup.zip"
	if summary.Path != wantPath {
		t.Fatalf("summary path = %q, want %q", summary.Path, wantPath)
	}

	mu.Lock()
	defer mu.Unlock()
	if mkcolPath != "/dav/FlClashTUI/" {
		t.Fatalf("MKCOL path = %q", mkcolPath)
	}
	if putPath != "/dav/FlClashTUI/flclash-tui-backup.zip" {
		t.Fatalf("PUT path = %q", putPath)
	}
	if contentType != "application/octet-stream" {
		t.Fatalf("content type = %q", contentType)
	}
	if user != "user" || password != "secret" {
		t.Fatalf("credentials = %q / %q", user, password)
	}
	reader, err := zip.NewReader(bytes.NewReader(uploaded), int64(len(uploaded)))
	if err != nil {
		t.Fatalf("uploaded archive is not a zip: %v", err)
	}
	names := map[string]bool{}
	for _, file := range reader.File {
		names[file.Name] = true
	}
	for _, name := range []string{"manifest.json", "settings.json", "profiles.json", "profiles/alpha.yaml"} {
		if !names[name] {
			t.Fatalf("uploaded archive is missing %s: %v", name, names)
		}
	}
	entries, err := os.ReadDir(tempDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("temporary files were left behind: %v", entries)
	}
}

func TestWebDAVBackupKeepsExplicitArchive(t *testing.T) {
	dataDir := t.TempDir()
	var uploaded []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			uploaded, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusCreated)
		case "MKCOL":
			w.WriteHeader(http.StatusMethodNotAllowed)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()

	archivePath := filepath.Join(t.TempDir(), "local.zip")
	if err := os.WriteFile(archivePath, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := WebDAVBackup(context.Background(), dataDir, archivePath, testWebDAVSettings(server.URL), "daily.zip"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("explicit archive mode = %04o, want 0600", info.Mode().Perm())
	}
	local, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatalf("explicit archive path was not kept: %v", err)
	}
	if !bytes.Equal(local, uploaded) {
		t.Fatal("uploaded archive differs from the local archive")
	}
}

func TestWebDAVRestoreDownloadsArchive(t *testing.T) {
	sourceDir := t.TempDir()
	writeTestFile(t, filepath.Join(sourceDir, "settings.json"), `{"mixed_port": 7899}`)
	writeTestFile(t, filepath.Join(sourceDir, "profiles.json"), `{"entries":{}}`)
	writeTestFile(t, filepath.Join(sourceDir, "profiles", "alpha.yaml"), "proxies: []\n")
	archivePath := filepath.Join(t.TempDir(), "backup.zip")
	if _, err := CreateBackup(sourceDir, archivePath); err != nil {
		t.Fatal(err)
	}
	archive, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var getPath, user, password string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		gotUser, gotPassword, _ := r.BasicAuth()
		mu.Lock()
		getPath, user, password = r.URL.Path, gotUser, gotPassword
		mu.Unlock()
		_, _ = w.Write(archive)
	}))
	defer server.Close()

	tempDir := t.TempDir()
	t.Setenv("TMPDIR", tempDir)
	targetDir := t.TempDir()
	summary, err := WebDAVRestore(context.Background(), targetDir, "", testWebDAVSettings(server.URL), "")
	if err != nil {
		t.Fatal(err)
	}
	if summary.Profiles != 1 {
		t.Fatalf("profiles = %d, want 1", summary.Profiles)
	}
	wantPath := server.URL + "/dav/FlClashTUI/flclash-tui-backup.zip"
	if summary.Path != wantPath {
		t.Fatalf("summary path = %q, want %q", summary.Path, wantPath)
	}
	settings, err := os.ReadFile(filepath.Join(targetDir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(settings) != `{"mixed_port": 7899}` {
		t.Fatalf("restored settings = %q", settings)
	}
	if _, err := os.Stat(filepath.Join(targetDir, "profiles", "alpha.yaml")); err != nil {
		t.Fatalf("profile was not restored: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if getPath != "/dav/FlClashTUI/flclash-tui-backup.zip" {
		t.Fatalf("GET path = %q", getPath)
	}
	if user != "user" || password != "secret" {
		t.Fatalf("credentials = %q / %q", user, password)
	}
	entries, err := os.ReadDir(tempDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("temporary files were left behind: %v", entries)
	}
}

func TestWebDAVOperationsRequireCredentials(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	missingUser := testWebDAVSettings(server.URL)
	missingUser.Username = " "
	if err := CheckWebDAV(context.Background(), missingUser); err == nil || !strings.Contains(err.Error(), "username") {
		t.Fatalf("missing username error = %v", err)
	}

	missingPassword := testWebDAVSettings(server.URL)
	missingPassword.Password = ""
	dataDir := t.TempDir()
	if _, err := WebDAVBackup(context.Background(), dataDir, "", missingPassword, ""); err == nil || !strings.Contains(err.Error(), "password") {
		t.Fatalf("missing password backup error = %v", err)
	}
	if _, err := WebDAVRestore(context.Background(), dataDir, "", missingPassword, ""); err == nil || !strings.Contains(err.Error(), "password") {
		t.Fatalf("missing password restore error = %v", err)
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("server received %d requests without credentials", got)
	}
}

func TestWebDAVBackupRejectsUnsafeRemote(t *testing.T) {
	dataDir := t.TempDir()
	var puts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			puts.Add(1)
			w.WriteHeader(http.StatusCreated)
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	}))
	defer server.Close()

	_, err := WebDAVBackup(context.Background(), dataDir, "", testWebDAVSettings(server.URL), "../escape.zip")
	if !errors.Is(err, webdav.ErrUnsafePath) {
		t.Fatalf("error = %v, want ErrUnsafePath", err)
	}
	if !strings.Contains(err.Error(), "unsafe remote path") {
		t.Fatalf("error is not actionable: %v", err)
	}
	if got := puts.Load(); got != 0 {
		t.Fatalf("server received %d PUT requests for an unsafe path", got)
	}
}

func TestWebDAVRestoreRejectsUnsafeRemote(t *testing.T) {
	var gets atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gets.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	_, err := WebDAVRestore(context.Background(), t.TempDir(), "", testWebDAVSettings(server.URL), "../escape.zip")
	if !errors.Is(err, webdav.ErrUnsafePath) {
		t.Fatalf("error = %v, want ErrUnsafePath", err)
	}
	if got := gets.Load(); got != 0 {
		t.Fatalf("server received %d GET requests for an unsafe path", got)
	}
}

func TestExplainWebDAVError(t *testing.T) {
	status := func(code int) error {
		return &webdav.StatusError{Method: http.MethodGet, Path: "archive.zip", StatusCode: code, Status: http.StatusText(code)}
	}
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"unsafe path", fmt.Errorf("wrapped: %w", webdav.ErrUnsafePath), "unsafe remote path"},
		{"too many redirects", fmt.Errorf("wrapped: %w", webdav.ErrTooManyRedirects), "redirected too many times"},
		{"response too large", fmt.Errorf("wrapped: %w", webdav.ErrResponseTooLarge), "size limit"},
		{"unauthorized", status(http.StatusUnauthorized), "authentication"},
		{"forbidden", status(http.StatusForbidden), "authentication"},
		{"not found", status(http.StatusNotFound), "not found"},
		{"method not allowed", status(http.StatusMethodNotAllowed), "WebDAV collection"},
		{"server error", status(http.StatusInternalServerError), "HTTP 500"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			explained := ExplainWebDAVError(test.err)
			if !strings.Contains(explained.Error(), test.want) {
				t.Fatalf("error = %q, want text %q", explained, test.want)
			}
			if !errors.Is(explained, test.err) {
				t.Fatalf("error = %v, want it to wrap the original", explained)
			}
		})
	}
	if ExplainWebDAVError(nil) != nil {
		t.Fatal("ExplainWebDAVError(nil) is not nil")
	}
}

func TestWebDAVBackupSchedule(t *testing.T) {
	dataDir := t.TempDir()
	application, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()

	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	if application.WebDAVBackupDue(now) {
		t.Fatal("backup is due without being enabled")
	}
	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.WebDAVBackup = true
		settings.WebDAVInterval = 6
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	if application.WebDAVBackupDue(now) {
		t.Fatal("backup is due without WebDAV settings")
	}
	if err := SaveWebDAVSettings(dataDir, testWebDAVSettings("https://dav.example.com")); err != nil {
		t.Fatal(err)
	}
	if !application.WebDAVBackupDue(now) {
		t.Fatal("first backup is not due")
	}
	if err := saveWebDAVSyncState(dataDir, WebDAVSyncState{LastBackup: now}); err != nil {
		t.Fatal(err)
	}
	if application.WebDAVBackupDue(now) {
		t.Fatal("backup is due immediately after one succeeded")
	}
	if !application.WebDAVBackupDue(now.Add(7 * time.Hour)) {
		t.Fatal("backup is not due after the interval")
	}
	state := LoadWebDAVSyncState(dataDir)
	if !state.LastBackup.Equal(now) || state.LastError != "" {
		t.Fatalf("state = %+v", state)
	}
	if err := saveWebDAVSyncState(dataDir, WebDAVSyncState{LastAttempt: now, LastError: "upload failed"}); err != nil {
		t.Fatal(err)
	}
	if application.WebDAVBackupDue(now.Add(time.Minute)) {
		t.Fatal("a failed backup was retried before the backoff")
	}
	if !application.WebDAVBackupDue(now.Add(webDAVRetryDelay)) {
		t.Fatal("a failed backup was not retried after the backoff")
	}
	info, err := os.Stat(filepath.Join(dataDir, "webdav-state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("webdav-state.json mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestWebDAVSyncStateRecordsFailure(t *testing.T) {
	dataDir := t.TempDir()
	failure := errors.New("upload failed")
	if err := recordWebDAVSync(dataDir, "backup", failure); err != nil {
		t.Fatal(err)
	}
	state := LoadWebDAVSyncState(dataDir)
	if state.LastError != failure.Error() || !state.LastBackup.IsZero() {
		t.Fatalf("state = %+v", state)
	}
	if err := recordWebDAVSync(dataDir, "restore", nil); err != nil {
		t.Fatal(err)
	}
	state = LoadWebDAVSyncState(dataDir)
	if state.LastError != "" || state.LastRestore.IsZero() {
		t.Fatalf("state = %+v", state)
	}
}
