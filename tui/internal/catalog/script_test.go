package catalog

import (
	"strings"
	"testing"
)

func TestSchemaFiveUpgradeAddsScriptCollection(t *testing.T) {
	dir := t.TempDir()
	repo, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	store := `{
  "schema": 5,
  "revision": 4,
  "profiles": [
    {"id": "first", "label": "first", "type": "url", "path": "profiles/first.yaml", "url": "https://example.com/first", "order": 0, "extend_type": "script", "overrides": {"dns": {"values": {}, "keys": []}, "ntp": {"values": {}, "keys": []}, "sniffer": {"values": {}, "keys": []}, "tun": {"values": {}, "keys": []}}}
  ],
  "groups": {}, "rules": {}, "global_rules": [], "proxies": [], "proxy_providers": [], "dialers": {}, "rule_providers": []
}`
	writeTestFile(t, repo.StorePath(), store)
	writeTestFile(t, dir+"/profiles/first.yaml", "proxies: []\n")

	loaded := mustLoad(t, repo)
	if loaded.Schema != SchemaVersion || loaded.Revision != 5 {
		t.Fatalf("store = schema %d revision %d", loaded.Schema, loaded.Revision)
	}
	if loaded.Scripts == nil || len(loaded.Scripts) != 0 {
		t.Fatalf("scripts = %#v", loaded.Scripts)
	}
	first := loaded.ProfileByID("first")
	if first == nil || first.ExtendType != ExtendTypeScript || first.ScriptID != "" {
		t.Fatalf("first = %+v", first)
	}
}

func TestRepositoryPersistsScriptsInOrder(t *testing.T) {
	repo := openTestRepo(t)
	_, err := repo.Update(func(store *Store) error {
		store.Scripts = append(store.Scripts,
			Script{ID: "second", Label: "second", Content: "main()", Order: 5},
			Script{ID: "first", Label: "first", Content: "main()", Order: 2},
		)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	loaded := mustLoad(t, repo)
	if len(loaded.Scripts) != 2 {
		t.Fatalf("scripts = %+v", loaded.Scripts)
	}
	if loaded.Scripts[0].ID != "first" || loaded.Scripts[0].Order != 0 ||
		loaded.Scripts[1].ID != "second" || loaded.Scripts[1].Order != 1 {
		t.Fatalf("scripts = %+v", loaded.Scripts)
	}
	if script := loaded.FindScript("second"); script == nil || script.Label != "second" {
		t.Fatalf("FindScript = %+v", script)
	}
	if script := loaded.FindScript("first"); script == nil || script.Content != "main()" {
		t.Fatalf("FindScript = %+v", script)
	}
}

func TestValidateScriptsAndProfileSelection(t *testing.T) {
	store := NewStore()
	store.Scripts = []Script{
		{ID: "good", Label: "Good", Content: "main()"},
		{ID: "good", Label: "Good", Content: "main()", URL: "ftp://example.com/script.js"},
	}
	issues := Validate(store)
	messages := issueMessages(issues)
	for _, want := range []string{"script id \"good\" is duplicated", "script label \"Good\" is duplicated", "script url must be an http or https URL"} {
		if !strings.Contains(messages, want) {
			t.Fatalf("issues = %s, want %q", messages, want)
		}
	}

	store = NewStore()
	store.Scripts = []Script{{ID: "script1", Label: "script1"}}
	store.Profiles = []Profile{
		{ID: "file1", Label: "file", Type: ProfileTypeFile, Path: "profiles/file.yaml", ScriptID: "missing", Overrides: EmptyOverrides()},
		{ID: "custom1", Label: "custom", Type: ProfileTypeCustom, ScriptID: "script1", Overrides: EmptyOverrides()},
	}
	messages = issueMessages(Validate(store))
	for _, want := range []string{"profile selects unknown script \"missing\"", "custom profile must not select a script"} {
		if !strings.Contains(messages, want) {
			t.Fatalf("issues = %s, want %q", messages, want)
		}
	}
}

func issueMessages(issues []Issue) string {
	messages := make([]string, 0, len(issues))
	for _, issue := range issues {
		messages = append(messages, issue.Message)
	}
	return strings.Join(messages, "\n")
}
