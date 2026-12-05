package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chen08209/flclash-tui/internal/catalog"
)

func createRestoreFixture(t *testing.T) string {
	t.Helper()
	source := newTestApplication(t)
	first := importTestProfile(t, source, "alpha")
	importTestProfile(t, source, "beta")
	if err := source.ModifySettings(func(settings Settings) Settings {
		settings.ActiveProfile = first.Name
		settings.MixedPort = 1111
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := source.AddRuleProvider("ads", "https://example.com/ads.yaml", "domain", "yaml"); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "backup.zip")
	if _, err := source.CreateBackup(archive); err != nil {
		t.Fatal(err)
	}
	return archive
}

func newRestoreTarget(t *testing.T) (*App, Profile) {
	t.Helper()
	target := newTestApplication(t)
	existing := importTestProfile(t, target, "existing")
	if err := target.ModifySettings(func(settings Settings) Settings {
		settings.ActiveProfile = existing.Name
		settings.MixedPort = 9999
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := target.AddRuleProvider("local", "https://example.com/local.yaml", "domain", "yaml"); err != nil {
		t.Fatal(err)
	}
	return target, existing
}

func profileNamesSet(profiles []Profile) map[string]bool {
	names := make(map[string]bool, len(profiles))
	for _, profile := range profiles {
		names[profile.Name] = true
	}
	return names
}

func TestRestoreProfilesOnlyCompatibleMergesCatalog(t *testing.T) {
	archive := createRestoreFixture(t)
	target, existing := newRestoreTarget(t)

	summary, err := target.RestoreBackupWithOptions(archive, RestoreOptions{
		ProfilesOnly: true,
		Strategy:     RestoreStrategyCompatible,
	})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Profiles != 2 {
		t.Fatalf("restored profiles = %d", summary.Profiles)
	}
	profiles, err := target.ListProfiles()
	if err != nil {
		t.Fatal(err)
	}
	names := profileNamesSet(profiles)
	for _, name := range []string{"existing", "alpha", "beta"} {
		if !names[name] {
			t.Fatalf("profile %q is missing from %v", name, names)
		}
	}
	settings := target.GetSettings()
	if settings.MixedPort != 9999 {
		t.Fatalf("profiles-only restore changed settings: %+v", settings)
	}
	if settings.ActiveProfile != existing.Name {
		t.Fatalf("active profile = %q", settings.ActiveProfile)
	}
	providers, err := target.RuleProviders()
	if err != nil {
		t.Fatal(err)
	}
	labels := make(map[string]bool, len(providers))
	for _, provider := range providers {
		labels[provider.Label] = true
	}
	if !labels["local"] || !labels["ads"] {
		t.Fatalf("rule providers = %v", labels)
	}
	profile, ok := target.FindProfile("alpha")
	if !ok {
		t.Fatal("restored profile not found")
	}
	if _, err := os.Stat(profile.Path); err != nil {
		t.Fatalf("restored profile source: %v", err)
	}
	store, err := target.catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range catalog.Validate(store) {
		if issue.Severity == catalog.SeverityError {
			t.Fatalf("restored catalog is invalid: %s", issue.Message)
		}
	}
}

func TestRestoreProfilesOnlyOverrideReplacesCatalog(t *testing.T) {
	archive := createRestoreFixture(t)
	target, existing := newRestoreTarget(t)

	if _, err := target.RestoreBackupWithOptions(archive, RestoreOptions{
		ProfilesOnly: true,
		Strategy:     RestoreStrategyOverride,
	}); err != nil {
		t.Fatal(err)
	}
	profiles, err := target.ListProfiles()
	if err != nil {
		t.Fatal(err)
	}
	names := profileNamesSet(profiles)
	if names["existing"] {
		t.Fatalf("override kept old profiles: %v", names)
	}
	if !names["alpha"] || !names["beta"] {
		t.Fatalf("override profiles = %v", names)
	}
	settings := target.GetSettings()
	if settings.MixedPort != 9999 {
		t.Fatalf("profiles-only restore changed settings: %+v", settings)
	}
	if settings.ActiveProfile != "" {
		t.Fatalf("active profile = %q, want empty", settings.ActiveProfile)
	}
	providers, err := target.RuleProviders()
	if err != nil {
		t.Fatal(err)
	}
	if len(providers) != 1 || providers[0].Label != "ads" {
		t.Fatalf("rule providers = %+v", providers)
	}
	profile, ok := target.FindProfile("alpha")
	if !ok {
		t.Fatal("restored profile not found")
	}
	if _, err := os.Stat(profile.Path); err != nil {
		t.Fatalf("restored profile source: %v", err)
	}
	if _, err := os.Stat(existing.Path); !os.IsNotExist(err) {
		t.Fatalf("override left the removed profile source: %v", err)
	}
}

func TestParseRestoreStrategy(t *testing.T) {
	if strategy, err := ParseRestoreStrategy("Override"); err != nil || strategy != RestoreStrategyOverride {
		t.Fatalf("strategy = %q, err = %v", strategy, err)
	}
	if _, err := ParseRestoreStrategy("replace"); err == nil {
		t.Fatal("unknown strategy was accepted")
	}
}

func TestUpsertProfilesRenamesLabelConflicts(t *testing.T) {
	profiles := upsertProfiles(
		[]catalog.Profile{{ID: "one", Label: "shared"}},
		[]catalog.Profile{{ID: "two", Label: "shared"}},
	)
	if len(profiles) != 2 || profiles[1].Label == "shared" {
		t.Fatalf("profiles = %+v", profiles)
	}
}
