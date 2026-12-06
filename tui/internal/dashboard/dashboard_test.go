package dashboard

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type zipEntry struct {
	name string
	body string
}

func archive(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, entry := range entries {
		file, err := writer.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write([]byte(entry.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func serveArchive(t *testing.T, data []byte) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(data)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestEnsureCreatesFallbackPages(t *testing.T) {
	dataDir := t.TempDir()
	if err := Ensure(dataDir); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{Dir(dataDir), DisabledDir(dataDir)} {
		if _, err := os.Stat(filepath.Join(dir, "index.html")); err != nil {
			t.Fatalf("missing fallback page in %s: %v", dir, err)
		}
		if _, err := os.Stat(filepath.Join(dir, placeholderName)); err != nil {
			t.Fatalf("missing placeholder marker in %s: %v", dir, err)
		}
	}
	if Installed(dataDir) {
		t.Fatal("empty dashboard reported as installed")
	}
	if err := Ensure(dataDir); err != nil {
		t.Fatal(err)
	}
}

func TestInstallExtractsNestedArchive(t *testing.T) {
	data := archive(t, []zipEntry{
		{name: "metacubexd-gh-pages/", body: ""},
		{name: "metacubexd-gh-pages/index.html", body: "<h1>dashboard</h1>"},
		{name: "metacubexd-gh-pages/assets/app.js", body: "console.log('ok')"},
	})
	server := serveArchive(t, data)
	dataDir := t.TempDir()
	if err := Ensure(dataDir); err != nil {
		t.Fatal(err)
	}
	dir, err := Install(context.Background(), dataDir, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if dir != Dir(dataDir) {
		t.Fatalf("dir = %q, want %q", dir, Dir(dataDir))
	}
	page, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil || string(page) != "<h1>dashboard</h1>" {
		t.Fatalf("index = %q, %v", page, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "assets", "app.js")); err != nil {
		t.Fatalf("asset was not extracted: %v", err)
	}
	if !Installed(dataDir) {
		t.Fatal("installed dashboard not detected")
	}
	if _, err := os.Stat(filepath.Join(dir, placeholderName)); !os.IsNotExist(err) {
		t.Fatal("placeholder marker survived the install")
	}
}

func TestInstallReplacesFallbackDirectory(t *testing.T) {
	data := archive(t, []zipEntry{{name: "index.html", body: "new"}})
	server := serveArchive(t, data)
	dataDir := t.TempDir()
	if err := Ensure(dataDir); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(context.Background(), dataDir, server.URL); err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile(filepath.Join(Dir(dataDir), "index.html"))
	if err != nil || string(page) != "new" {
		t.Fatalf("index = %q, %v", page, err)
	}
}

func TestInstallConfiguresMetacubexdBackend(t *testing.T) {
	data := archive(t, []zipEntry{
		{name: "index.html", body: "<h1>dashboard</h1>"},
		{name: "config.js", body: "window.__METACUBEXD_CONFIG__ = {defaultBackendURL: ''}\n"},
	})
	server := serveArchive(t, data)
	dataDir := t.TempDir()
	if _, err := Install(context.Background(), dataDir, server.URL); err != nil {
		t.Fatal(err)
	}
	config, err := os.ReadFile(filepath.Join(Dir(dataDir), "config.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(config), "window.location.origin") {
		t.Fatalf("config.js was not preconfigured: %s", config)
	}
}

func TestInstallLeavesForeignConfigAlone(t *testing.T) {
	data := archive(t, []zipEntry{
		{name: "index.html", body: "<h1>dashboard</h1>"},
		{name: "config.js", body: "window.OTHER_CONFIG = {}\n"},
	})
	server := serveArchive(t, data)
	dataDir := t.TempDir()
	if _, err := Install(context.Background(), dataDir, server.URL); err != nil {
		t.Fatal(err)
	}
	config, err := os.ReadFile(filepath.Join(Dir(dataDir), "config.js"))
	if err != nil {
		t.Fatal(err)
	}
	if string(config) != "window.OTHER_CONFIG = {}\n" {
		t.Fatalf("foreign config.js was rewritten: %s", config)
	}
}

func TestInstallRejectsEscapingEntries(t *testing.T) {
	data := archive(t, []zipEntry{{name: "../escape.html", body: "nope"}})
	server := serveArchive(t, data)
	dataDir := t.TempDir()
	if _, err := Install(context.Background(), dataDir, server.URL); err == nil {
		t.Fatal("escaping entry was accepted")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dataDir), "escape.html")); !os.IsNotExist(err) {
		t.Fatal("escaping entry was written")
	}
}

func TestInstallRejectsMissingIndex(t *testing.T) {
	data := archive(t, []zipEntry{{name: "assets/app.js", body: "x"}})
	server := serveArchive(t, data)
	if _, err := Install(context.Background(), t.TempDir(), server.URL); err == nil {
		t.Fatal("archive without index.html was accepted")
	}
}

func TestInstallRejectsNonHTTPURL(t *testing.T) {
	if _, err := Install(context.Background(), t.TempDir(), "file:///tmp/ui.zip"); err == nil {
		t.Fatal("file URL was accepted")
	}
}

func TestURL(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1:9090":    "http://127.0.0.1:9090/ui/",
		"0.0.0.0:9090":      "http://127.0.0.1:9090/ui/",
		"[::]:9090":         "http://127.0.0.1:9090/ui/",
		"192.168.1.5:9090":  "http://192.168.1.5:9090/ui/",
		"[2001:db8::1]:909": "http://[2001:db8::1]:909/ui/",
	}
	for address, want := range cases {
		if got := URL(address); got != want {
			t.Fatalf("URL(%q) = %q, want %q", address, got, want)
		}
	}
	if got := URL("not-an-address"); got != "" {
		t.Fatalf("URL(invalid) = %q", got)
	}
}

func TestDirIsAbsolute(t *testing.T) {
	relative := filepath.Join("relative", "data")
	if !filepath.IsAbs(Dir(relative)) || !filepath.IsAbs(DisabledDir(relative)) {
		t.Fatalf("Dir(%q) = %q, DisabledDir = %q", relative, Dir(relative), DisabledDir(relative))
	}
}

func TestEnsureLeavesInstalledFilesAlone(t *testing.T) {
	dataDir := t.TempDir()
	dir := Dir(dataDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("custom"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Ensure(dataDir); err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil || string(page) != "custom" {
		t.Fatalf("index = %q, %v", page, err)
	}
	if !strings.Contains(string(page), "custom") {
		t.Fatal("custom dashboard was overwritten")
	}
	if !Installed(dataDir) {
		t.Fatal("custom dashboard not detected")
	}
}
