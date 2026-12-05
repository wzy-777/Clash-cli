package catalog

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSchemaThreeUpgradePreservesDataAndSeedsProfileFields(t *testing.T) {
	dir := t.TempDir()
	repo, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	store := `{
  "schema": 3,
  "revision": 9,
  "profiles": [
    {"id": "first", "label": "first", "type": "url", "path": "profiles/first.yaml", "url": "https://example.com/first", "updated": "2026-01-02T03:04:05Z", "order": 0, "overrides": {"dns": {"values": {}, "keys": []}, "ntp": {"values": {}, "keys": []}, "sniffer": {"values": {}, "keys": []}, "tun": {"values": {}, "keys": []}}},
    {"id": "second", "label": "second", "type": "file", "path": "profiles/second.yaml", "updated": "2026-01-03T03:04:05Z", "order": 1, "selected": {"Proxy": "local"}, "overrides": {"dns": {"values": {}, "keys": []}, "ntp": {"values": {}, "keys": []}, "sniffer": {"values": {}, "keys": []}, "tun": {"values": {}, "keys": []}}}
  ],
  "groups": {}, "rules": {}, "proxies": [], "proxy_providers": [], "dialers": {}, "rule_providers": []
}`
	writeTestFile(t, repo.StorePath(), store)
	writeTestFile(t, filepath.Join(dir, "profiles", "first.yaml"), "proxies: []\n")
	writeTestFile(t, filepath.Join(dir, "profiles", "second.yaml"), "proxies: []\n")
	writeTestFile(t, filepath.Join(dir, "settings.json"), `{
  "active_profile": "first",
  "auto_update": true,
  "update_interval": 12,
  "selected_map": {"Proxy": "remote", "Auto": "node"}
}`)

	loaded := mustLoad(t, repo)
	if loaded.Schema != SchemaVersion || loaded.Revision != 10 {
		t.Fatalf("store = schema %d revision %d", loaded.Schema, loaded.Revision)
	}
	first := loaded.ProfileByID("first")
	if first == nil || first.AutoUpdateInterval != 12 {
		t.Fatalf("first = %+v", first)
	}
	if !first.AutoUpdate {
		t.Fatal("first profile did not inherit auto update")
	}
	if first.Selected["Proxy"] != "remote" || first.Selected["Auto"] != "node" {
		t.Fatalf("first selected = %+v", first.Selected)
	}
	second := loaded.ProfileByID("second")
	if second == nil || second.Selected["Proxy"] != "local" {
		t.Fatalf("second selected was lost: %+v", second)
	}
	if second.AutoUpdate {
		t.Fatal("non-url profile gained auto update")
	}
	if !first.Updated.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Fatalf("first updated = %v", first.Updated)
	}
}

func TestSchemaFourUpgradeSeedsExtendFields(t *testing.T) {
	dir := t.TempDir()
	repo, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	store := `{
  "schema": 4,
  "revision": 3,
  "profiles": [
    {"id": "first", "label": "first", "type": "url", "path": "profiles/first.yaml", "url": "https://example.com/first", "order": 0, "overrides": {"dns": {"values": {}, "keys": []}, "ntp": {"values": {}, "keys": []}, "sniffer": {"values": {}, "keys": []}, "tun": {"values": {}, "keys": []}}}
  ],
  "groups": {}, "rules": {}, "proxies": [], "proxy_providers": [], "dialers": {}, "rule_providers": []
}`
	writeTestFile(t, repo.StorePath(), store)
	writeTestFile(t, filepath.Join(dir, "profiles", "first.yaml"), "proxies: []\n")

	loaded := mustLoad(t, repo)
	if loaded.Schema != SchemaVersion || loaded.Revision != 4 {
		t.Fatalf("store = schema %d revision %d", loaded.Schema, loaded.Revision)
	}
	first := loaded.ProfileByID("first")
	if first == nil || first.ExtendType != ExtendTypeStandard {
		t.Fatalf("first = %+v", first)
	}
	if first.DisabledRuleIDs == nil || len(first.DisabledRuleIDs) != 0 {
		t.Fatalf("disabled rule ids = %#v", first.DisabledRuleIDs)
	}
	if loaded.GlobalRules == nil || len(loaded.GlobalRules) != 0 {
		t.Fatalf("global rules = %#v", loaded.GlobalRules)
	}
	if first.URL != "https://example.com/first" {
		t.Fatalf("profile fields were lost: %+v", first)
	}

	again := mustLoad(t, repo)
	if again.Revision != 4 {
		t.Fatalf("second load rewrote the store: revision %d", again.Revision)
	}
}

func TestSchemaThreeUpgradePrefersSettingsSelections(t *testing.T) {
	dir := t.TempDir()
	repo, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, repo.StorePath(), `{"schema":3,"revision":1,"profiles":[{"id":"first","label":"first","type":"url","path":"profiles/first.yaml","url":"https://example.com/first","order":0,"selected":{"Proxy":"local"},"overrides":{"dns":{"values":{},"keys":[]},"ntp":{"values":{},"keys":[]},"sniffer":{"values":{},"keys":[]},"tun":{"values":{},"keys":[]}}}],"groups":{},"rules":{},"proxies":[],"proxy_providers":[],"dialers":{},"rule_providers":[]}`)
	writeTestFile(t, filepath.Join(dir, "profiles", "first.yaml"), "proxies: []\n")
	writeTestFile(t, filepath.Join(dir, "settings.json"), `{"active_profile":"first","selected_map":{"Proxy":"current","Extra":"node"}}`)

	loaded := mustLoad(t, repo)
	first := loaded.ProfileByID("first")
	if first.Selected["Proxy"] != "current" {
		t.Fatalf("settings selection did not win: %+v", first.Selected)
	}
	if first.Selected["Extra"] != "node" {
		t.Fatalf("settings selection was not copied: %+v", first.Selected)
	}
}

func TestMigrationFromLegacyProfiles(t *testing.T) {
	dir := t.TempDir()
	repo, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	indexJSON := `{
  "entries": {
    "alpha": {"url": "https://example.com/sub", "updated": "2026-01-02T03:04:05Z"},
    "beta": {"updated": "2026-02-03T04:05:06Z"},
    "missing": {"url": "https://example.com/missing"}
  }
}`
	writeTestFile(t, filepath.Join(dir, LegacyProfilesFile), indexJSON)
	writeTestFile(t, filepath.Join(dir, ProfilesDirName, "alpha.yaml"), "proxies: []\n")
	writeTestFile(t, filepath.Join(dir, ProfilesDirName, "beta.yml"), "proxies: []\n")
	writeTestFile(t, filepath.Join(dir, ProfilesDirName, "orphan.yaml"), "proxies: []\n")
	writeTestFile(t, filepath.Join(dir, LegacySettingsFile), `{"active_profile":"alpha","selected_map":{"Proxy":"DIRECT"}}`)

	store := mustLoad(t, repo)
	if store.Revision != 1 {
		t.Fatalf("revision = %d, want 1", store.Revision)
	}
	if len(store.Profiles) != 4 {
		t.Fatalf("profiles = %+v", store.Profiles)
	}
	wantOrder := []string{"alpha", "beta", "missing", "orphan"}
	for index, want := range wantOrder {
		if got := store.Profiles[index].Label; got != want {
			t.Fatalf("profile %d label = %q, want %q", index, got, want)
		}
		if store.Profiles[index].Order != index {
			t.Fatalf("profile %d order = %d", index, store.Profiles[index].Order)
		}
	}

	alpha := store.Profiles[0]
	if alpha.ID != "alpha" || alpha.Type != ProfileTypeURL || alpha.Path != "profiles/alpha.yaml" {
		t.Fatalf("alpha = %+v", alpha)
	}
	if alpha.URL != "https://example.com/sub" {
		t.Fatalf("alpha url = %q", alpha.URL)
	}
	if !alpha.Updated.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Fatalf("alpha updated = %v", alpha.Updated)
	}
	if alpha.Selected["Proxy"] != "DIRECT" {
		t.Fatalf("alpha selected = %+v", alpha.Selected)
	}
	beta := store.Profiles[1]
	if beta.Type != ProfileTypeFile || beta.Path != "profiles/beta.yml" {
		t.Fatalf("beta = %+v", beta)
	}
	if !beta.Updated.Equal(time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)) {
		t.Fatalf("beta updated = %v", beta.Updated)
	}
	if beta.Selected != nil {
		t.Fatalf("beta selected = %+v", beta.Selected)
	}
	missing := store.Profiles[2]
	if missing.Type != ProfileTypeURL || missing.Path != "profiles/missing.yaml" {
		t.Fatalf("missing = %+v", missing)
	}
	orphan := store.Profiles[3]
	if orphan.Type != ProfileTypeFile || orphan.Path != "profiles/orphan.yaml" {
		t.Fatalf("orphan = %+v", orphan)
	}
	if orphan.Updated.IsZero() {
		t.Fatal("orphan updated is zero")
	}

	data, err := os.ReadFile(filepath.Join(dir, LegacyProfilesFile))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != indexJSON {
		t.Fatal("profiles.json was modified")
	}
}

func TestMigrationUnsafeLegacyStem(t *testing.T) {
	dir := t.TempDir()
	repo, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, ProfilesDirName, "my profile.yaml"), "proxies: []\n")
	writeTestFile(t, filepath.Join(dir, ProfilesDirName, "safe.name.yaml"), "proxies: []\n")

	store := mustLoad(t, repo)
	if len(store.Profiles) != 2 {
		t.Fatalf("profiles = %+v", store.Profiles)
	}
	if store.Profiles[0].ID != legacyProfileID("my profile") {
		t.Fatalf("unsafe id = %q", store.Profiles[0].ID)
	}
	if !strings.HasPrefix(store.Profiles[0].ID, "legacy-") {
		t.Fatalf("unsafe id = %q", store.Profiles[0].ID)
	}
	if store.Profiles[0].Label != "my profile" || store.Profiles[0].Path != "profiles/my profile.yaml" {
		t.Fatalf("unsafe profile = %+v", store.Profiles[0])
	}
	if store.Profiles[1].ID != "safe.name" {
		t.Fatalf("safe id = %q", store.Profiles[1].ID)
	}
}

func TestMigrationIgnoresMalformedLegacyIndex(t *testing.T) {
	dir := t.TempDir()
	repo, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, LegacyProfilesFile), "{broken")
	writeTestFile(t, filepath.Join(dir, ProfilesDirName, "alpha.yaml"), "proxies: []\n")

	store := mustLoad(t, repo)
	if len(store.Profiles) != 1 || store.Profiles[0].ID != "alpha" {
		t.Fatalf("profiles = %+v", store.Profiles)
	}
	warnings := repo.Warnings()
	if len(warnings) != 1 || !strings.Contains(warnings[0], "profiles.json") {
		t.Fatalf("warnings = %v", warnings)
	}
}

func TestReconcileImportsNewProfileFiles(t *testing.T) {
	dir := t.TempDir()
	repo, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	first := mustLoad(t, repo)
	if len(first.Profiles) != 0 {
		t.Fatalf("profiles = %+v", first.Profiles)
	}
	writeTestFile(t, filepath.Join(dir, LegacyProfilesFile), `{"entries":{"newsub":{"url":"https://example.com/new"}}}`)
	writeTestFile(t, filepath.Join(dir, ProfilesDirName, "newsub.yaml"), "proxies: []\n")

	second := mustLoad(t, repo)
	if second.Revision != first.Revision+1 {
		t.Fatalf("revision = %d, want %d", second.Revision, first.Revision+1)
	}
	if len(second.Profiles) != 1 {
		t.Fatalf("profiles = %+v", second.Profiles)
	}
	profile := second.Profiles[0]
	if profile.ID != "newsub" || profile.Label != "newsub" || profile.Type != ProfileTypeURL {
		t.Fatalf("profile = %+v", profile)
	}
	if profile.URL != "https://example.com/new" || profile.Path != "profiles/newsub.yaml" {
		t.Fatalf("profile = %+v", profile)
	}
	third := mustLoad(t, repo)
	if third.Revision != second.Revision {
		t.Fatalf("reconcile rewrote an unchanged store: %d -> %d", second.Revision, third.Revision)
	}
}

func TestMigrationDuplicateStemsGetUniqueIDs(t *testing.T) {
	dir := t.TempDir()
	repo, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, ProfilesDirName, "same.yaml"), "proxies: []\n")
	writeTestFile(t, filepath.Join(dir, ProfilesDirName, "same.yml"), "proxies: []\n")
	store := mustLoad(t, repo)
	if len(store.Profiles) != 2 {
		t.Fatalf("profiles = %+v", store.Profiles)
	}
	if store.Profiles[0].ID == store.Profiles[1].ID {
		t.Fatalf("duplicate ids: %+v", store.Profiles)
	}
	if store.Profiles[0].Label == store.Profiles[1].Label {
		t.Fatalf("duplicate labels: %+v", store.Profiles)
	}
	if store.Profiles[0].Path != "profiles/same.yaml" || store.Profiles[1].Path != "profiles/same.yml" {
		t.Fatalf("paths = %+v", store.Profiles)
	}
}

func TestMigrationIgnoresHiddenTempFiles(t *testing.T) {
	dir := t.TempDir()
	repo, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, ProfilesDirName, ".update-123.yaml"), "proxies: []\n")
	writeTestFile(t, filepath.Join(dir, ProfilesDirName, "visible.yaml"), "proxies: []\n")
	store := mustLoad(t, repo)
	if len(store.Profiles) != 1 || store.Profiles[0].ID != "visible" {
		t.Fatalf("profiles = %+v", store.Profiles)
	}
}

func TestLoadLeavesLegacyProfilesJSONUntouched(t *testing.T) {
	dir := t.TempDir()
	repo, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	legacy := []byte(`{"entries":{"alpha":{"url":"https://example.com/sub"}}}`)
	path := filepath.Join(dir, LegacyProfilesFile)
	if err := os.WriteFile(path, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	mustLoad(t, repo)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, legacy) {
		t.Fatal("legacy profiles.json changed")
	}
}
