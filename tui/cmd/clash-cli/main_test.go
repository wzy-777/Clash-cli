package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wzy-777/Clash-cli/tui/internal/app"
	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
	"github.com/wzy-777/Clash-cli/tui/internal/control"
)

func TestSplitLeadingGlobalFlags(t *testing.T) {
	options, rest, err := splitLeadingGlobalFlags([]string{
		"--attach", "--daemon-socket", "/tmp/daemon.sock", "-data-dir", "/tmp/data",
		"profiles", "list",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !options.attach || options.daemonSocket != "/tmp/daemon.sock" || options.dataDir != "/tmp/data" {
		t.Fatalf("options = %+v", options)
	}
	if len(rest) != 2 || rest[0] != "profiles" || rest[1] != "list" {
		t.Fatalf("rest = %v", rest)
	}

	options, rest, err = splitLeadingGlobalFlags([]string{"-data-dir=/tmp/other", "proxy", "list"})
	if err != nil {
		t.Fatal(err)
	}
	if options.dataDir != "/tmp/other" || options.attach {
		t.Fatalf("options = %+v", options)
	}
	if len(rest) != 2 || rest[0] != "proxy" {
		t.Fatalf("rest = %v", rest)
	}

	if _, _, err := splitLeadingGlobalFlags([]string{"--daemon-socket"}); err == nil {
		t.Fatal("missing daemon socket value was accepted")
	}
}

func TestAttachFlagBeforeSubcommandRoutesInsteadOfStartingTUI(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "missing.sock")
	err := run([]string{"--attach", "--daemon-socket", socket, "-data-dir", t.TempDir(), "profiles", "list"})
	if err == nil {
		t.Fatal("attached command succeeded without a daemon")
	}
	if !strings.Contains(err.Error(), "attach") {
		t.Fatalf("error = %v", err)
	}
	if got := exitCode(err); got != control.ExitUnavailable {
		t.Fatalf("exit code = %d, want %d", got, control.ExitUnavailable)
	}
}

func TestDashboardInstallCommand(t *testing.T) {
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	file, err := writer.Create("metacubexd-gh-pages/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("<h1>dashboard</h1>")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(buffer.Bytes())
	}))
	defer server.Close()

	dataDir := t.TempDir()
	if err := run([]string{"dashboard", "install", "-url", server.URL, "-data-dir", dataDir}); err != nil {
		t.Fatal(err)
	}
	settings, err := app.LoadSettings(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if !settings.ExternalController || !settings.ExternalUI {
		t.Fatalf("dashboard did not enable the controller and UI: %+v", settings)
	}
	page, err := os.ReadFile(filepath.Join(dataDir, "ui", "index.html"))
	if err != nil || string(page) != "<h1>dashboard</h1>" {
		t.Fatalf("installed page = %q, %v", page, err)
	}
}

func TestTakeDataDir(t *testing.T) {
	defaultDir := app.DefaultDataDir()
	dir, rest := takeDataDir([]string{"profiles", "-data-dir", "/tmp/a", "list"})
	if dir != "/tmp/a" || len(rest) != 2 || rest[0] != "profiles" || rest[1] != "list" {
		t.Fatalf("dir = %q, rest = %v", dir, rest)
	}
	dir, rest = takeDataDir([]string{"--data-dir=/tmp/b", "settings", "show"})
	if dir != "/tmp/b" || len(rest) != 2 {
		t.Fatalf("dir = %q, rest = %v", dir, rest)
	}
	dir, _ = takeDataDir(nil)
	if dir != defaultDir {
		t.Fatalf("default dir = %q, want %q", dir, defaultDir)
	}
}

func TestDaemonStartFlagOnlyForRun(t *testing.T) {
	err := run([]string{"daemon", "status", "-start", "-data-dir", t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "-start") {
		t.Fatalf("daemon status with -start = %v", err)
	}
}

func TestBackupAndRestoreCommands(t *testing.T) {
	dataDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dataDir, "profiles"), 0o700); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		"settings.json":       `{"mixed_port":7890}`,
		"profiles.json":       `{"entries":{}}`,
		"profiles/alpha.yaml": "proxies: []\n",
	} {
		if err := os.WriteFile(filepath.Join(dataDir, path), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	archive := filepath.Join(t.TempDir(), "backup.zip")
	if err := run([]string{"-data-dir", dataDir, "backup", archive}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(archive); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"restore", "-data-dir", dataDir, archive}); err == nil {
		t.Fatal("restore without -yes was accepted")
	}
	if err := run([]string{"restore", archive, "-data-dir", dataDir, "-yes"}); err != nil {
		t.Fatal(err)
	}
}

func TestScriptCommandsAndProfileSelection(t *testing.T) {
	dataDir := t.TempDir()
	scriptFile := filepath.Join(t.TempDir(), "marker.js")
	if err := os.WriteFile(scriptFile, []byte(`function main(config) { config.marker = 'yes'; return config }`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-data-dir", dataDir, "scripts", "add", "marker", "-file", scriptFile}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-data-dir", dataDir, "scripts", "list"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-data-dir", dataDir, "scripts", "show", "marker"}); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = writer.Write([]byte(`function main(config) { config.remote = true; return config }`))
	}))
	defer server.Close()
	if err := run([]string{"-data-dir", dataDir, "scripts", "add", "remote", "-url", server.URL + "/s.js"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-data-dir", dataDir, "scripts", "update", "remote"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-data-dir", dataDir, "scripts", "update", "marker"}); err == nil {
		t.Fatal("update without a URL succeeded")
	}

	repo, err := catalog.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Update(func(store *catalog.Store) error {
		store.Profiles = append(store.Profiles, catalog.Profile{
			ID:        "p1",
			Label:     "demo",
			Type:      catalog.ProfileTypeFile,
			Path:      "profiles/p1.yaml",
			Overrides: catalog.EmptyOverrides(),
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "profiles", "p1.yaml"), []byte("proxies: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-data-dir", dataDir, "profiles", "script", "set", "demo", "marker"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-data-dir", dataDir, "profiles", "script", "show", "demo"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-data-dir", dataDir, "profiles", "preview", "demo"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-data-dir", dataDir, "profiles", "extend", "show", "demo"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-data-dir", dataDir, "profiles", "script", "clear", "demo"}); err != nil {
		t.Fatal(err)
	}
	loaded, err := repo.Load()
	if err != nil {
		t.Fatal(err)
	}
	if profile := loaded.ProfileByID("p1"); profile == nil || profile.ScriptID != "" {
		t.Fatalf("profile script was not cleared: %+v", profile)
	}
	if err := run([]string{"-data-dir", dataDir, "scripts", "delete", "marker"}); err == nil {
		t.Fatal("delete without -yes succeeded")
	}
	if err := run([]string{"-data-dir", dataDir, "scripts", "delete", "marker", "-yes"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-data-dir", dataDir, "scripts", "delete", "remote", "-yes"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-data-dir", dataDir, "scripts", "list"}); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureDisclaimer(t *testing.T) {
	t.Setenv("CLASH_CLI_ACCEPT_DISCLAIMER", "")
	dir := t.TempDir()
	if err := ensureDisclaimer(dir, false, false, strings.NewReader(""), io.Discard); err == nil ||
		!strings.Contains(err.Error(), "disclaimer not accepted") {
		t.Fatalf("unattended error = %v", err)
	}
	if err := ensureDisclaimer(dir, false, true, strings.NewReader("no\n"), io.Discard); !errors.Is(err, errDisclaimerDeclined) {
		t.Fatalf("decline error = %v", err)
	}
	if err := ensureDisclaimer(dir, false, true, strings.NewReader("agree\n"), io.Discard); err != nil {
		t.Fatal(err)
	}
	settings, err := app.LoadSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if settings.AcceptedDisclaimerVersion != app.DisclaimerVersion {
		t.Fatalf("accepted version = %d", settings.AcceptedDisclaimerVersion)
	}
	if err := ensureDisclaimer(dir, false, false, strings.NewReader(""), io.Discard); err != nil {
		t.Fatalf("accepted disclaimer was asked again: %v", err)
	}
}

func TestEnsureDisclaimerUnattendedAcceptance(t *testing.T) {
	t.Setenv("CLASH_CLI_ACCEPT_DISCLAIMER", "")
	flagDir := t.TempDir()
	if err := ensureDisclaimer(flagDir, true, false, strings.NewReader(""), io.Discard); err != nil {
		t.Fatal(err)
	}
	envDir := t.TempDir()
	t.Setenv("CLASH_CLI_ACCEPT_DISCLAIMER", "1")
	if err := ensureDisclaimer(envDir, false, false, strings.NewReader(""), io.Discard); err != nil {
		t.Fatal(err)
	}
	settings, err := app.LoadSettings(envDir)
	if err != nil {
		t.Fatal(err)
	}
	if settings.AcceptedDisclaimerVersion != app.DisclaimerVersion {
		t.Fatalf("accepted version = %d", settings.AcceptedDisclaimerVersion)
	}
}

func TestParseImportRequests(t *testing.T) {
	requests, err := parseImportRequests([]string{
		"label=first", "age-key=AGE-SECRET-KEY-1TEST", "https://example.com/a",
		"/tmp/b.yaml",
		"label=third", "https://example.com/c",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != 3 {
		t.Fatalf("requests = %+v", requests)
	}
	if requests[0].Label != "first" || requests[0].AgeSecretKey != "AGE-SECRET-KEY-1TEST" {
		t.Fatalf("first = %+v", requests[0])
	}
	if requests[1].Label != "" || requests[1].AgeSecretKey != "" {
		t.Fatalf("second = %+v", requests[1])
	}
	if requests[2].Label != "third" {
		t.Fatalf("third = %+v", requests[2])
	}
	if _, err := parseImportRequests([]string{"label=only"}); err == nil {
		t.Fatal("empty request list was accepted")
	}
	if _, err := parseImportRequests([]string{"label=", "https://example.com"}); err == nil {
		t.Fatal("empty label was accepted")
	}
}

func TestProfilePositionResolvesNamesAndNumbers(t *testing.T) {
	profiles := []app.Profile{{ID: "p1", Name: "first"}, {ID: "p2", Name: "second"}}
	tests := []struct {
		value string
		want  int
		ok    bool
	}{
		{"first", 0, true},
		{"p2", 1, true},
		{"1", 0, true},
		{"2", 1, true},
		{"3", 0, false},
		{"missing", 0, false},
	}
	for _, test := range tests {
		got, err := profilePosition(profiles, test.value)
		if (err == nil) != test.ok || (test.ok && got != test.want) {
			t.Fatalf("profilePosition(%q) = %d, %v", test.value, got, err)
		}
	}
}
