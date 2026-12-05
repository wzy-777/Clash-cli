package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chen08209/flclash-tui/internal/catalog"
)

type zipItem struct {
	Name string
	Data []byte
	Mode os.FileMode
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeTestArchive(t *testing.T, items []zipItem) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "backup.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for _, item := range items {
		mode := item.Mode
		if mode == 0 {
			mode = 0o600
		}
		header := &zip.FileHeader{Name: item.Name, Method: zip.Deflate}
		header.SetMode(mode)
		entry, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(item.Data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func validArchiveItems(t *testing.T) []zipItem {
	t.Helper()
	manifest, err := json.Marshal(backupManifest{FormatVersion: backupFormatVersion, CreatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	return []zipItem{
		{Name: "manifest.json", Data: manifest},
		{Name: "settings.json", Data: []byte(`{"mixed_port": 7890}`)},
		{Name: "profiles.json", Data: []byte(`{"entries":{}}`)},
	}
}

func archiveWith(items []zipItem, extra ...zipItem) []zipItem {
	result := make([]zipItem, 0, len(items)+len(extra))
	result = append(result, items...)
	return append(result, extra...)
}

func TestBackupRoundTrip(t *testing.T) {
	dataDir := t.TempDir()
	writeTestFile(t, filepath.Join(dataDir, "settings.json"), `{"mixed_port": 7899, "mode": "global"}`)
	writeTestFile(t, filepath.Join(dataDir, "profiles.json"), `{"entries":{"alpha":{"url":"https://example.com/sub"}}}`)
	alpha := "proxies:\n  - name: alpha-node\n    type: direct\n"
	beta := "proxies:\n  - name: beta-node\n    type: direct\n"
	writeTestFile(t, filepath.Join(dataDir, "profiles", "alpha.yaml"), alpha)
	writeTestFile(t, filepath.Join(dataDir, "profiles", "beta.yml"), beta)
	writeTestFile(t, filepath.Join(dataDir, "profiles", "notes.txt"), "not a profile")
	writeTestFile(t, filepath.Join(dataDir, "core.log"), "log")
	writeTestFile(t, filepath.Join(dataDir, "config.yaml"), "mixed-port: 1")
	writeTestFile(t, filepath.Join(dataDir, "responses", "spill.json"), "{}")

	archive := filepath.Join(t.TempDir(), "backup.zip")
	summary, err := CreateBackup(dataDir, archive)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Profiles != 2 || summary.Path != archive || summary.CreatedAt.IsZero() {
		t.Fatalf("unexpected summary: %+v", summary)
	}

	reader, err := zip.OpenReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	names := map[string]bool{}
	for _, file := range reader.File {
		names[file.Name] = true
		if file.Mode().Perm() != 0o600 {
			t.Fatalf("entry %s mode = %v", file.Name, file.Mode())
		}
	}
	for _, name := range []string{"manifest.json", "settings.json", "profiles.json", "profiles/alpha.yaml", "profiles/beta.yml"} {
		if !names[name] {
			t.Fatalf("archive is missing %s: %v", name, names)
		}
	}
	for _, name := range []string{"core.log", "config.yaml", "responses/spill.json", "profiles/notes.txt"} {
		if names[name] {
			t.Fatalf("archive contains excluded %s", name)
		}
	}

	restoreDir := filepath.Join(t.TempDir(), "restored")
	restoreSummary, err := RestoreBackup(restoreDir, archive)
	if err != nil {
		t.Fatal(err)
	}
	if restoreSummary.Profiles != 2 || restoreSummary.Path != archive {
		t.Fatalf("unexpected restore summary: %+v", restoreSummary)
	}
	if !restoreSummary.CreatedAt.Equal(summary.CreatedAt) {
		t.Fatalf("created at = %v, want %v", restoreSummary.CreatedAt, summary.CreatedAt)
	}
	for path, want := range map[string]string{
		"settings.json":       `{"mixed_port": 7899, "mode": "global"}`,
		"profiles.json":       `{"entries":{"alpha":{"url":"https://example.com/sub"}}}`,
		"profiles/alpha.yaml": alpha,
		"profiles/beta.yml":   beta,
	} {
		got, err := os.ReadFile(filepath.Join(restoreDir, path))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Fatalf("%s = %q, want %q", path, got, want)
		}
		info, err := os.Stat(filepath.Join(restoreDir, path))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode = %v", path, info.Mode().Perm())
		}
	}
	if _, err := os.Stat(filepath.Join(restoreDir, "profiles", "notes.txt")); !os.IsNotExist(err) {
		t.Fatal("excluded profile file was restored")
	}
	info, err := os.Stat(filepath.Join(restoreDir, "profiles"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("profiles dir mode = %v", info.Mode().Perm())
	}
}

func TestRestoreKeepsUnmanagedFiles(t *testing.T) {
	sourceDir := t.TempDir()
	writeTestFile(t, filepath.Join(sourceDir, "settings.json"), `{"mixed_port": 7899}`)
	writeTestFile(t, filepath.Join(sourceDir, "profiles.json"), `{"entries":{}}`)
	archive := filepath.Join(t.TempDir(), "backup.zip")
	if _, err := CreateBackup(sourceDir, archive); err != nil {
		t.Fatal(err)
	}

	targetDir := t.TempDir()
	writeTestFile(t, filepath.Join(targetDir, "settings.json"), `{"mixed_port": 1}`)
	writeTestFile(t, filepath.Join(targetDir, "core.log"), "keep me")
	writeTestFile(t, filepath.Join(targetDir, "config.yaml"), "mixed-port: 1")
	writeTestFile(t, filepath.Join(targetDir, "responses", "spill.json"), "{}")

	if _, err := RestoreBackup(targetDir, archive); err != nil {
		t.Fatal(err)
	}
	settings, err := os.ReadFile(filepath.Join(targetDir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(settings) != `{"mixed_port": 7899}` {
		t.Fatalf("settings = %q", settings)
	}
	for path, want := range map[string]string{
		"core.log":             "keep me",
		"config.yaml":          "mixed-port: 1",
		"responses/spill.json": "{}",
	} {
		got, err := os.ReadFile(filepath.Join(targetDir, path))
		if err != nil {
			t.Fatalf("%s was not preserved: %v", path, err)
		}
		if string(got) != want {
			t.Fatalf("%s = %q, want %q", path, got, want)
		}
	}
}

func TestRestoreRejectsUnsafeArchives(t *testing.T) {
	base := func(t *testing.T) []zipItem { return validArchiveItems(t) }
	tests := map[string]func(t *testing.T) []zipItem{
		"parent traversal": func(t *testing.T) []zipItem {
			return archiveWith(base(t), zipItem{Name: "../evil.yaml", Data: []byte("x: y")})
		},
		"nested traversal": func(t *testing.T) []zipItem {
			return archiveWith(base(t), zipItem{Name: "profiles/../../evil.yaml", Data: []byte("x: y")})
		},
		"dot segment": func(t *testing.T) []zipItem {
			return archiveWith(base(t), zipItem{Name: "profiles/./evil.yaml", Data: []byte("x: y")})
		},
		"absolute path": func(t *testing.T) []zipItem {
			return archiveWith(base(t), zipItem{Name: "/tmp/evil.yaml", Data: []byte("x: y")})
		},
		"backslash path": func(t *testing.T) []zipItem {
			return archiveWith(base(t), zipItem{Name: `profiles\evil.yaml`, Data: []byte("x: y")})
		},
		"unexpected entry": func(t *testing.T) []zipItem {
			return archiveWith(base(t), zipItem{Name: "extra.txt", Data: []byte("x")})
		},
		"duplicate entry": func(t *testing.T) []zipItem {
			return archiveWith(base(t), zipItem{Name: "settings.json", Data: []byte(`{}`)})
		},
		"symlink entry": func(t *testing.T) []zipItem {
			return archiveWith(base(t), zipItem{Name: "profiles/link.yaml", Data: []byte("/etc/passwd"), Mode: os.ModeSymlink | 0o777})
		},
		"missing manifest": func(t *testing.T) []zipItem {
			return []zipItem{
				{Name: "settings.json", Data: []byte(`{}`)},
				{Name: "profiles.json", Data: []byte(`{"entries":{}}`)},
			}
		},
		"missing settings": func(t *testing.T) []zipItem {
			items := base(t)
			return []zipItem{items[0], items[2]}
		},
		"missing profile index": func(t *testing.T) []zipItem {
			items := base(t)
			return []zipItem{items[0], items[1]}
		},
		"bad manifest": func(t *testing.T) []zipItem {
			items := base(t)
			items[0].Data = []byte(`{nope`)
			return items
		},
		"unsupported version": func(t *testing.T) []zipItem {
			manifest, err := json.Marshal(backupManifest{FormatVersion: backupFormatVersion + 1, CreatedAt: time.Now()})
			if err != nil {
				t.Fatal(err)
			}
			items := base(t)
			items[0].Data = manifest
			return items
		},
		"missing creation time": func(t *testing.T) []zipItem {
			items := base(t)
			items[0].Data = []byte(`{"format_version":1}`)
			return items
		},
		"bad settings": func(t *testing.T) []zipItem {
			items := base(t)
			items[1].Data = []byte(`{`)
			return items
		},
		"bad profile index": func(t *testing.T) []zipItem {
			items := base(t)
			items[2].Data = []byte(`[1]`)
			return items
		},
		"bad profile yaml": func(t *testing.T) []zipItem {
			return archiveWith(base(t), zipItem{Name: "profiles/bad.yaml", Data: []byte("a: [unclosed")})
		},
		"empty profile yaml": func(t *testing.T) []zipItem {
			return archiveWith(base(t), zipItem{Name: "profiles/empty.yaml"})
		},
	}
	for name, build := range tests {
		t.Run(name, func(t *testing.T) {
			archive := writeTestArchive(t, build(t))
			dataDir := t.TempDir()
			writeTestFile(t, filepath.Join(dataDir, "settings.json"), `{"mixed_port": 7111}`)
			writeTestFile(t, filepath.Join(dataDir, "profiles", "keep.yaml"), "proxies: []\n")
			if _, err := RestoreBackup(dataDir, archive); err == nil {
				t.Fatal("unsafe archive was accepted")
			}
			settings, err := os.ReadFile(filepath.Join(dataDir, "settings.json"))
			if err != nil {
				t.Fatal(err)
			}
			if string(settings) != `{"mixed_port": 7111}` {
				t.Fatalf("data directory changed after rejection: %q", settings)
			}
			if _, err := os.Stat(filepath.Join(dataDir, "profiles", "keep.yaml")); err != nil {
				t.Fatalf("existing profile was removed: %v", err)
			}
		})
	}
}

func TestRestoreRejectsNonArchive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backup.zip")
	if err := os.WriteFile(path, bytes.Repeat([]byte("not a zip"), 8), 0o600); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	writeTestFile(t, filepath.Join(dataDir, "settings.json"), `{"mixed_port": 7111}`)
	if _, err := RestoreBackup(dataDir, path); err == nil {
		t.Fatal("non-archive was accepted")
	}
	data, err := os.ReadFile(filepath.Join(dataDir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"mixed_port": 7111}` {
		t.Fatalf("data directory changed after rejection: %q", data)
	}
}

func TestCreateBackupMissingDataDir(t *testing.T) {
	if _, err := CreateBackup(filepath.Join(t.TempDir(), "missing"), filepath.Join(t.TempDir(), "backup.zip")); err == nil {
		t.Fatal("missing data directory was accepted")
	}
}

func TestBackupPreservesCustomProfiles(t *testing.T) {
	sourceDir := t.TempDir()
	application, err := New(sourceDir)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := application.CreateCustomProfile("Structured")
	if err != nil {
		t.Fatal(err)
	}
	document := "proxies: []\nproxy-groups: []\nrules: []\n"
	if err := application.ApplyCustomProfileDocument(profile.Name, []byte(document)); err != nil {
		t.Fatal(err)
	}
	application.Close()

	archive := filepath.Join(t.TempDir(), "backup.zip")
	summary, err := CreateBackup(sourceDir, archive)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Profiles != 1 {
		t.Fatalf("backup profiles = %d, want 1", summary.Profiles)
	}
	reader, err := zip.OpenReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	foundStore := false
	for _, file := range reader.File {
		if file.Name == "store.json" {
			foundStore = true
		}
	}
	if !foundStore {
		t.Fatal("backup does not include store.json")
	}

	restoredDir := t.TempDir()
	oldApplication, err := New(restoredDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := oldApplication.CreateCustomProfile("Old"); err != nil {
		t.Fatal(err)
	}
	oldApplication.Close()
	if _, err := RestoreBackup(restoredDir, archive); err != nil {
		t.Fatal(err)
	}
	restored, err := New(restoredDir)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	profiles, err := restored.ListProfiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 1 || !profiles[0].Custom || profiles[0].Name != profile.Name {
		t.Fatalf("restored profiles = %+v", profiles)
	}
}

func TestRestoreRejectsInvalidStoreWithoutChangingData(t *testing.T) {
	dataDir := t.TempDir()
	writeTestFile(t, filepath.Join(dataDir, "settings.json"), `{"mixed_port": 7999}`)
	writeTestFile(t, filepath.Join(dataDir, "profiles.json"), `{"entries":{}}`)
	archive := writeTestArchive(t, archiveWith(validArchiveItems(t),
		zipItem{Name: "store.json", Data: []byte(`{"schema":2,"profiles":{}}`)},
	))
	if _, err := RestoreBackup(dataDir, archive); err == nil {
		t.Fatal("restore accepted a malformed store")
	}
	data, err := os.ReadFile(filepath.Join(dataDir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "7999") {
		t.Fatalf("settings changed after a rejected restore: %s", data)
	}

	unsafe := writeTestArchive(t, archiveWith(validArchiveItems(t),
		zipItem{Name: "store.json", Data: []byte(`{"schema":2,"profiles":[{"id":"x","label":"x","type":"file","path":"../outside.yaml","overrides":{"dns":{},"ntp":{},"sniffer":{},"tun":{}}}]}`)},
	))
	if _, err := RestoreBackup(dataDir, unsafe); err == nil {
		t.Fatal("restore accepted an unsafe profile path")
	}
}

func TestMergeCatalogStoreScripts(t *testing.T) {
	current := catalog.NewStore()
	current.Scripts = []catalog.Script{{ID: "s1", Label: "one", Content: "main()", Order: 0}}
	backup := catalog.NewStore()
	backup.Scripts = []catalog.Script{
		{ID: "s1", Label: "one", Content: "main(c)", Order: 0},
		{ID: "s2", Label: "two", Content: "main(c)", Order: 1},
	}
	if err := mergeCatalogStore(current, backup, RestoreStrategyCompatible); err != nil {
		t.Fatal(err)
	}
	if len(current.Scripts) != 2 || current.Scripts[0].Content != "main(c)" || current.Scripts[1].ID != "s2" {
		t.Fatalf("merged scripts = %+v", current.Scripts)
	}
	conflict := catalog.NewStore()
	conflict.Scripts = []catalog.Script{{ID: "other", Label: "two"}}
	if err := mergeCatalogStore(conflict, backup, RestoreStrategyCompatible); err == nil {
		t.Fatal("label conflict was accepted")
	}
	overridden := catalog.NewStore()
	if err := mergeCatalogStore(overridden, backup, RestoreStrategyOverride); err != nil {
		t.Fatal(err)
	}
	if len(overridden.Scripts) != 2 || overridden.Scripts[1].Label != "two" {
		t.Fatalf("override scripts = %+v", overridden.Scripts)
	}
}
