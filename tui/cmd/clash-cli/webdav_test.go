package main

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/wzy-777/Clash-cli/tui/internal/app"
)

func writeWebDAVTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func saveWebDAVTestSettings(t *testing.T, dataDir, serverURL string) app.WebDAVSettings {
	t.Helper()
	settings := app.WebDAVSettings{
		URL:        serverURL + "/dav",
		Username:   "alice",
		Password:   "secret",
		RemotePath: app.DefaultWebDAVRemotePath,
	}
	if err := app.SaveWebDAVSettings(dataDir, settings); err != nil {
		t.Fatal(err)
	}
	return settings
}

func TestWebDAVCommands(t *testing.T) {
	dataDir := t.TempDir()
	var mu sync.Mutex
	options := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodOptions {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		mu.Lock()
		options++
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	t.Setenv("CLASH_CLI_WEBDAV_PASSWORD", "env-secret")
	if err := run([]string{"webdav", "set", "-url", server.URL + "/dav", "-user", "alice", "-data-dir", dataDir}); err != nil {
		t.Fatal(err)
	}
	settings, err := app.LoadWebDAVSettings(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if settings.Password != "env-secret" {
		t.Fatal("password was not read from the environment")
	}
	if settings.RemotePath != app.DefaultWebDAVRemotePath {
		t.Fatalf("remote path = %q, want %q", settings.RemotePath, app.DefaultWebDAVRemotePath)
	}

	if err := run([]string{"-data-dir", dataDir, "webdav", "set", "-url", server.URL + "/dav", "-user", "alice", "-password", "flag-secret", "-path", "Nightly"}); err != nil {
		t.Fatal(err)
	}
	settings, err = app.LoadWebDAVSettings(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if settings.Password != "flag-secret" || settings.RemotePath != "Nightly" {
		t.Fatalf("settings = %+v", settings.Redacted())
	}

	var output bytes.Buffer
	printWebDAVSettings(&output, settings.Redacted())
	if strings.Contains(output.String(), "flag-secret") {
		t.Fatalf("show output exposed the password: %s", output.String())
	}
	if !strings.Contains(output.String(), app.RedactedPassword) {
		t.Fatalf("show output did not redact the password: %s", output.String())
	}
	if !strings.Contains(output.String(), "remote-path=Nightly") {
		t.Fatalf("show output = %s", output.String())
	}

	if err := run([]string{"webdav", "show", "-data-dir", dataDir}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"webdav", "test", "-data-dir", dataDir}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if options != 1 {
		t.Fatalf("OPTIONS requests = %d, want 1", options)
	}
}

func TestWebDAVSetRequiresCredentials(t *testing.T) {
	t.Setenv("CLASH_CLI_WEBDAV_PASSWORD", "")
	tests := map[string][]string{
		"missing password": {"webdav", "set", "-url", "https://dav.example.com/dav", "-user", "alice"},
		"missing username": {"webdav", "set", "-url", "https://dav.example.com/dav", "-password", "secret"},
		"missing url":      {"webdav", "set", "-user", "alice", "-password", "secret"},
	}
	for name, args := range tests {
		t.Run(name, func(t *testing.T) {
			dataDir := t.TempDir()
			err := run(append(args, "-data-dir", dataDir))
			if err == nil {
				t.Fatal("set accepted missing credentials")
			}
			if _, statErr := os.Stat(filepath.Join(dataDir, "webdav.json")); !os.IsNotExist(statErr) {
				t.Fatalf("settings file was written after rejection: %v", statErr)
			}
		})
	}
}

func TestWebDAVMissingConfiguration(t *testing.T) {
	dataDir := t.TempDir()
	commands := [][]string{
		{"webdav", "show"},
		{"webdav", "test"},
		{"backup", "--webdav"},
		{"restore", "--webdav", "-yes"},
	}
	for _, command := range commands {
		err := run(append(append([]string{}, command...), "-data-dir", dataDir))
		if err == nil {
			t.Fatalf("%v succeeded without webdav.json", command)
		}
		if !strings.Contains(err.Error(), "webdav set") {
			t.Fatalf("%v error does not name the configuring command: %v", command, err)
		}
	}
}

func TestBackupWebDAVCommand(t *testing.T) {
	dataDir := t.TempDir()
	writeWebDAVTestFile(t, filepath.Join(dataDir, "settings.json"), `{"mixed_port": 7890}`)
	writeWebDAVTestFile(t, filepath.Join(dataDir, "profiles.json"), `{"entries":{}}`)
	writeWebDAVTestFile(t, filepath.Join(dataDir, "profiles", "alpha.yaml"), "proxies: []\n")
	tempDir := t.TempDir()
	t.Setenv("TMPDIR", tempDir)

	var mu sync.Mutex
	var paths []string
	var uploaded []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "MKCOL":
			w.WriteHeader(http.StatusCreated)
		case http.MethodPut:
			data, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			mu.Lock()
			paths = append(paths, r.URL.Path)
			uploaded = data
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()
	saveWebDAVTestSettings(t, dataDir, server.URL)

	if err := run([]string{"backup", "--webdav", "-remote", "nightly.zip", "-data-dir", dataDir}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if len(paths) != 1 || paths[0] != "/dav/ClashCLI/nightly.zip" {
		mu.Unlock()
		t.Fatalf("PUT paths = %v", paths)
	}
	mu.Unlock()
	if _, err := zip.NewReader(bytes.NewReader(uploaded), int64(len(uploaded))); err != nil {
		t.Fatalf("uploaded archive is not a zip: %v", err)
	}
	entries, err := os.ReadDir(tempDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("temporary files were left behind: %v", entries)
	}

	localArchive := filepath.Join(t.TempDir(), "local.zip")
	if err := run([]string{"backup", "--webdav", localArchive, "-data-dir", dataDir}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(localArchive); err != nil {
		t.Fatalf("explicit archive path was not written: %v", err)
	}
}

func TestRestoreWebDAVCommand(t *testing.T) {
	sourceDir := t.TempDir()
	writeWebDAVTestFile(t, filepath.Join(sourceDir, "settings.json"), `{"mixed_port": 7899}`)
	writeWebDAVTestFile(t, filepath.Join(sourceDir, "profiles.json"), `{"entries":{}}`)
	writeWebDAVTestFile(t, filepath.Join(sourceDir, "profiles", "alpha.yaml"), "proxies: []\n")
	archivePath := filepath.Join(t.TempDir(), "backup.zip")
	if _, err := app.CreateBackup(sourceDir, archivePath); err != nil {
		t.Fatal(err)
	}
	archive, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}

	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		requests.Add(1)
		_, _ = w.Write(archive)
	}))
	defer server.Close()

	targetDir := t.TempDir()
	saveWebDAVTestSettings(t, targetDir, server.URL)
	err = run([]string{"restore", "--webdav", "-data-dir", targetDir})
	if err == nil || !strings.Contains(err.Error(), "-yes") {
		t.Fatalf("restore without -yes error = %v", err)
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("server received %d requests before -yes", got)
	}

	if err := run([]string{"restore", "--webdav", "-yes", "-data-dir", targetDir}); err != nil {
		t.Fatal(err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("GET requests = %d, want 1", got)
	}
	settings, err := os.ReadFile(filepath.Join(targetDir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(settings) != `{"mixed_port": 7899}` {
		t.Fatalf("restored settings = %q", settings)
	}
	if _, err := os.Stat(filepath.Join(targetDir, "webdav.json")); err != nil {
		t.Fatalf("webdav.json was not preserved: %v", err)
	}
}

func TestBackupWebDAVRejectsUnsafeRemote(t *testing.T) {
	dataDir := t.TempDir()
	var puts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "MKCOL":
			w.WriteHeader(http.StatusMethodNotAllowed)
		case http.MethodPut:
			puts.Add(1)
			w.WriteHeader(http.StatusCreated)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()
	saveWebDAVTestSettings(t, dataDir, server.URL)

	err := run([]string{"backup", "--webdav", "-remote", "../escape.zip", "-data-dir", dataDir})
	if err == nil || !strings.Contains(err.Error(), "unsafe remote path") {
		t.Fatalf("error = %v", err)
	}
	if got := puts.Load(); got != 0 {
		t.Fatalf("server received %d PUT requests for an unsafe path", got)
	}
}

func TestTakeStringFlag(t *testing.T) {
	value, found, rest, err := takeStringFlag([]string{"a", "-remote", "first", "--remote=second", "-remote=third", "b"}, "remote")
	if err != nil {
		t.Fatal(err)
	}
	if !found || value != "third" {
		t.Fatalf("value = %q, found = %v", value, found)
	}
	if len(rest) != 2 || rest[0] != "a" || rest[1] != "b" {
		t.Fatalf("rest = %v", rest)
	}
	if _, _, _, err := takeStringFlag([]string{"-remote"}, "remote"); err == nil {
		t.Fatal("missing flag value was accepted")
	}
}
