package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func openTestRepo(t *testing.T) *Repository {
	t.Helper()
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func mustLoad(t *testing.T, repo *Repository) *Store {
	t.Helper()
	store, err := repo.Load()
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func mustUpdate(t *testing.T, repo *Repository, update func(*Store) error) *Store {
	t.Helper()
	store, err := repo.Update(update)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func readStoreBytes(t *testing.T, repo *Repository) []byte {
	t.Helper()
	data, err := os.ReadFile(repo.StorePath())
	if err != nil {
		t.Fatal(err)
	}
	return data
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

func intPointer(value int) *int {
	return &value
}

func TestStoreRoundTrip(t *testing.T) {
	repo := openTestRepo(t)
	updatedAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	mustUpdate(t, repo, func(store *Store) error {
		store.Profiles = []Profile{
			{
				ID:       "alpha",
				Label:    "Alpha",
				Type:     ProfileTypeURL,
				Path:     "profiles/alpha.yaml",
				URL:      "https://example.com/sub",
				Updated:  updatedAt,
				Order:    3,
				Selected: map[string]string{"Proxy": "DIRECT"},
				Overrides: ProfileOverrides{
					DNS: OverrideSection{
						Values: map[string]any{
							"enable":     true,
							"nameserver": []any{"https://doh.pub/dns-query"},
						},
						Keys: []string{"enable", "nameserver"},
					},
					NTP:     OverrideSection{Values: map[string]any{}, Keys: []string{}},
					Sniffer: OverrideSection{Values: map[string]any{}, Keys: []string{}},
					TUN:     OverrideSection{Values: map[string]any{}, Keys: []string{}},
					ProxyProviders: map[string]ProxyProviderOptions{
						"sub": {
							Filter:      "hk",
							HealthCheck: ProviderHealthCheck{URL: "https://test", Interval: intPointer(30)},
						},
					},
				},
			},
			{
				ID:        "custom1",
				Label:     "Custom",
				Type:      ProfileTypeCustom,
				Order:     1,
				Overrides: EmptyOverrides(),
			},
		}
		store.Groups = map[string][]Group{
			"custom1": {{
				ID:    "g1",
				Order: 0,
				Definition: map[string]any{
					"name":    "Proxy",
					"type":    "select",
					"proxies": []any{"node"},
					"unknown": map[string]any{"nested": json.Number("1.5")},
				},
			}},
		}
		store.Rules = map[string][]Rule{
			"custom1": {{
				ID:    "r1",
				Order: 5,
				Raw:   "IP-CIDR,10.0.0.0/8,Proxy,no-resolve",
			}},
		}
		store.Proxies = []CustomProxy{{
			ID:    "p1",
			Order: 2,
			Definition: map[string]any{
				"name": "node",
				"type": "ss",
				"port": json.Number("8388"),
			},
		}}
		store.Dialers = map[string]map[string]string{"custom1": {"node": "Proxy"}}
		store.RuleProviders = []RuleProvider{{
			ID:       "rp1",
			Label:    "ads",
			URL:      "https://example.com/ads.yaml",
			Behavior: "domain",
			Format:   "yaml",
			Order:    0,
		}}
		return nil
	})

	store := mustLoad(t, repo)
	if store.Schema != SchemaVersion {
		t.Fatalf("schema = %d, want %d", store.Schema, SchemaVersion)
	}
	if store.Revision != 2 {
		t.Fatalf("revision = %d, want 2", store.Revision)
	}
	if len(store.Profiles) != 2 {
		t.Fatalf("profiles = %d, want 2", len(store.Profiles))
	}
	if store.Profiles[0].ID != "custom1" || store.Profiles[0].Order != 0 {
		t.Fatalf("profile order was not normalized: %+v", store.Profiles)
	}
	alpha := store.Profiles[1]
	if alpha.ID != "alpha" || alpha.Order != 1 {
		t.Fatalf("alpha = %+v", alpha)
	}
	if !alpha.Updated.Equal(updatedAt) {
		t.Fatalf("updated = %v, want %v", alpha.Updated, updatedAt)
	}
	if alpha.Selected["Proxy"] != "DIRECT" {
		t.Fatalf("selected = %+v", alpha.Selected)
	}
	if got := alpha.Overrides.DNS.Values["enable"]; got != true {
		t.Fatalf("dns enable = %v", got)
	}
	nameservers, ok := alpha.Overrides.DNS.Values["nameserver"].([]any)
	if !ok || len(nameservers) != 1 || nameservers[0] != "https://doh.pub/dns-query" {
		t.Fatalf("nameserver = %#v", alpha.Overrides.DNS.Values["nameserver"])
	}
	provider := alpha.Overrides.ProxyProviders["sub"]
	if provider.Filter != "hk" || provider.HealthCheck.Interval == nil || *provider.HealthCheck.Interval != 30 {
		t.Fatalf("proxy provider options = %+v", provider)
	}

	group := store.Groups["custom1"][0]
	unknown, ok := group.Definition["unknown"].(map[string]any)
	if !ok {
		t.Fatalf("unknown definition = %#v", group.Definition["unknown"])
	}
	if number, ok := unknown["nested"].(float64); !ok || number != 1.5 {
		t.Fatalf("nested number = %#v", unknown["nested"])
	}

	rule := store.Rules["custom1"][0]
	if rule.Action != "IP-CIDR" || rule.Content != "10.0.0.0/8" || rule.Target != "Proxy" || !rule.NoResolve {
		t.Fatalf("cached rule = %+v", rule)
	}
	if rule.RawValue() != "IP-CIDR,10.0.0.0/8,Proxy,no-resolve" {
		t.Fatalf("raw value = %q", rule.RawValue())
	}

	port, ok := store.Proxies[0].Definition["port"].(int64)
	if !ok || port != 8388 {
		t.Fatalf("port = %#v", store.Proxies[0].Definition["port"])
	}
	if store.Dialers["custom1"]["node"] != "Proxy" {
		t.Fatalf("dialers = %+v", store.Dialers)
	}
	if len(store.RuleProviders) != 1 || store.RuleProviders[0].Label != "ads" {
		t.Fatalf("rule providers = %+v", store.RuleProviders)
	}
	data := readStoreBytes(t, repo)
	if !bytes.Contains(data, []byte(`"nested": 1.5`)) {
		t.Fatalf("unknown definition number was rewritten:\n%s", data)
	}
}

func TestRevisionIncrements(t *testing.T) {
	repo := openTestRepo(t)
	first := mustLoad(t, repo)
	if first.Revision != 1 {
		t.Fatalf("initial revision = %d, want 1", first.Revision)
	}
	second := mustUpdate(t, repo, func(store *Store) error { return nil })
	if second.Revision != 2 {
		t.Fatalf("second revision = %d, want 2", second.Revision)
	}
	third := mustUpdate(t, repo, func(store *Store) error {
		store.Profiles = append(store.Profiles, Profile{
			ID:        "custom",
			Label:     "Custom",
			Type:      ProfileTypeCustom,
			Overrides: EmptyOverrides(),
		})
		return nil
	})
	if third.Revision != 3 {
		t.Fatalf("third revision = %d, want 3", third.Revision)
	}
	loaded := mustLoad(t, repo)
	if loaded.Revision != 3 {
		t.Fatalf("loaded revision = %d, want 3", loaded.Revision)
	}
	if len(loaded.Profiles) != 1 || loaded.Profiles[0].ID != "custom" {
		t.Fatalf("profiles = %+v", loaded.Profiles)
	}
}

func TestUpdateFailureLeavesStoreUntouched(t *testing.T) {
	repo := openTestRepo(t)
	mustLoad(t, repo)
	before := readStoreBytes(t, repo)

	if _, err := repo.Update(func(*Store) error { return errors.New("boom") }); err == nil {
		t.Fatal("update error was not returned")
	}
	if after := readStoreBytes(t, repo); !bytes.Equal(before, after) {
		t.Fatal("failed update changed store.json")
	}

	if _, err := repo.Update(func(store *Store) error {
		store.Proxies = append(store.Proxies, CustomProxy{
			ID:         "bad",
			Definition: map[string]any{"weight": math.NaN()},
		})
		return nil
	}); err == nil {
		t.Fatal("unmarshallable update was not rejected")
	}
	if after := readStoreBytes(t, repo); !bytes.Equal(before, after) {
		t.Fatal("unmarshallable update changed store.json")
	}
	if loaded := mustLoad(t, repo); loaded.Revision != 1 {
		t.Fatalf("revision = %d, want 1", loaded.Revision)
	}
}

func TestStorePermissionsAndAtomicTempFiles(t *testing.T) {
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	repo, err := Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	mustUpdate(t, repo, func(store *Store) error {
		store.Proxies = append(store.Proxies, CustomProxy{
			ID:         "proxy",
			Definition: map[string]any{"name": "node", "type": "ss"},
		})
		return nil
	})
	info, err := os.Stat(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if permission := info.Mode().Perm(); permission != 0o700 {
		t.Fatalf("data dir permission = %o, want 700", permission)
	}
	info, err = os.Stat(repo.StorePath())
	if err != nil {
		t.Fatal(err)
	}
	if permission := info.Mode().Perm(); permission != 0o600 {
		t.Fatalf("store permission = %o, want 600", permission)
	}
	info, err = os.Stat(repo.lockPath())
	if err != nil {
		t.Fatal(err)
	}
	if permission := info.Mode().Perm(); permission != 0o600 {
		t.Fatalf("lock permission = %o, want 600", permission)
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".store-") {
			t.Fatalf("temporary file was left behind: %s", entry.Name())
		}
	}
}

func TestMalformedStoreQuarantined(t *testing.T) {
	dir := t.TempDir()
	repo, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, repo.StorePath(), "{not json")
	writeTestFile(t, filepath.Join(dir, LegacyProfilesFile), `{"entries":{"alpha":{"url":"https://example.com/sub"}}}`)
	writeTestFile(t, filepath.Join(dir, ProfilesDirName, "alpha.yaml"), "proxies: []\n")

	store, err := repo.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(store.Profiles) != 1 || store.Profiles[0].ID != "alpha" || store.Profiles[0].Type != ProfileTypeURL {
		t.Fatalf("migrated profiles = %+v", store.Profiles)
	}
	if store.Revision != 1 {
		t.Fatalf("revision = %d, want 1", store.Revision)
	}
	warnings := repo.Warnings()
	if len(warnings) == 0 || !strings.Contains(warnings[0], "quarantined") {
		t.Fatalf("warnings = %v", warnings)
	}
	matches, err := filepath.Glob(repo.StorePath() + ".corrupt-*")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 {
		t.Fatalf("quarantine files = %v", matches)
	}
	if data := mustLoad(t, repo); data.Revision != 1 {
		t.Fatalf("reloaded revision = %d", data.Revision)
	}
}

func TestMissingSchemaQuarantined(t *testing.T) {
	repo := openTestRepo(t)
	writeTestFile(t, repo.StorePath(), `{}`)
	if _, err := repo.Load(); err != nil {
		t.Fatal(err)
	}
	matches, err := filepath.Glob(repo.StorePath() + ".corrupt-*")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 {
		t.Fatalf("quarantine files = %v", matches)
	}
}

func TestUnsupportedSchemaRejected(t *testing.T) {
	repo := openTestRepo(t)
	content := fmt.Sprintf(`{"schema":%d,"revision":7,"profiles":[]}`, SchemaVersion+1)
	writeTestFile(t, repo.StorePath(), content)
	_, err := repo.Load()
	if !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("error = %v, want ErrUnsupportedSchema", err)
	}
	data, readErr := os.ReadFile(repo.StorePath())
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(data) != content {
		t.Fatalf("unsupported store was modified: %s", data)
	}
	matches, _ := filepath.Glob(repo.StorePath() + ".corrupt-*")
	if len(matches) != 0 {
		t.Fatalf("unsupported store was quarantined: %v", matches)
	}
}

func TestLockContentionPreventsLostUpdates(t *testing.T) {
	repo := openTestRepo(t)
	firstStarted := make(chan struct{})
	release := make(chan struct{})
	firstDone := make(chan error, 1)
	go func() {
		_, err := repo.Update(func(store *Store) error {
			close(firstStarted)
			<-release
			store.Proxies = append(store.Proxies, CustomProxy{
				ID:         "first",
				Definition: map[string]any{"name": "first", "type": "ss"},
			})
			return nil
		})
		firstDone <- err
	}()
	waitSignal(t, firstStarted, "first update")

	secondStarted := make(chan struct{})
	secondDone := make(chan error, 1)
	secondRevision := int64(0)
	go func() {
		_, err := repo.Update(func(store *Store) error {
			close(secondStarted)
			secondRevision = store.Revision
			store.Proxies = append(store.Proxies, CustomProxy{
				ID:         "second",
				Definition: map[string]any{"name": "second", "type": "ss"},
			})
			return nil
		})
		secondDone <- err
	}()
	select {
	case <-secondStarted:
		t.Fatal("second update entered while the first held the lock")
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	waitError(t, firstDone, "first update")
	waitError(t, secondDone, "second update")

	if secondRevision != 2 {
		t.Fatalf("second update saw revision %d, want 2", secondRevision)
	}
	store := mustLoad(t, repo)
	if len(store.Proxies) != 2 {
		t.Fatalf("proxies = %d, want 2", len(store.Proxies))
	}
	if store.Revision != 3 {
		t.Fatalf("revision = %d, want 3", store.Revision)
	}
	if store.Proxies[0].ID != "first" || store.Proxies[1].ID != "second" {
		t.Fatalf("proxy order = %+v", store.Proxies)
	}
}

func waitSignal(t *testing.T, signal <-chan struct{}, name string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s did not start", name)
	}
}

func waitError(t *testing.T, result <-chan error, name string) {
	t.Helper()
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("%s did not finish", name)
	}
}

func TestSchemaTwoStoreIsUpgraded(t *testing.T) {
	repo := openTestRepo(t)
	writeTestFile(t, repo.StorePath(), `{"schema":2,"revision":7,"profiles":[],"groups":{},"rules":{},"proxies":[],"dialers":{},"rule_providers":[]}`)
	store, err := repo.Load()
	if err != nil {
		t.Fatal(err)
	}
	if store.Schema != SchemaVersion || store.Revision != 8 {
		t.Fatalf("store = schema %d revision %d", store.Schema, store.Revision)
	}
	if len(store.ProxyProviders) != 0 {
		t.Fatalf("proxy providers = %+v", store.ProxyProviders)
	}
	data, err := os.ReadFile(repo.StorePath())
	if err != nil {
		t.Fatal(err)
	}
	var encoded struct {
		Schema int `json:"schema"`
	}
	if err := json.Unmarshal(data, &encoded); err != nil {
		t.Fatal(err)
	}
	if encoded.Schema != SchemaVersion {
		t.Fatalf("stored schema = %d", encoded.Schema)
	}
}
