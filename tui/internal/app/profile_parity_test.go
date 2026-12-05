package app

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
	"github.com/wzy-777/Clash-cli/tui/internal/coreclient"
)

const (
	testAgeSecretKey = "AGE-SECRET-KEY-12K26NFXRKF8DTJUWGEPMXNLUAEMR5D7XJT3ML9Q8CDDVQRPSWJEQJCL56P"
	testAgePayload   = "LS0tLS1CRUdJTiBBR0UgRU5DUllQVEVEIEZJTEUtLS0tLQpZV2RsTFdWdVkzSjVjSFJwYjI0dWIzSm5MM1l4Q2kwK0lGZ3lOVFV4T1NCQlZ6VnhjalZ1U3pkeVdrTmlhbFF5CkwwdFpXbWxWYUVsYVkxZFVWSGsyV1RGNEsybDFaelJaY0VobkNsVkVOV2xvTTJGNk5FaDVWSEUxWlZWNlpWTXgKVTNWUFpHWmtMM0pZZFVWUk56QjNPRnBZYzNwQlVEUUtMUzB0SUV4R1VtZHpNbEJ4UjNNeFEwMVdWVmcxTURCdQphM1Z1ZFRKRk4zZFBZUzlYVjNGWlV6SnVjVlpGWlRRS1YzYVNFRnh4cEVMMGhiT3RJS1RTMDNwNUVSNXZFeDRsCjdHQ2dnUSsvcWt2R2JwQTgwcWtUMTdGMCt0d1k4N2JhczlUdHl4dngwbnNNQjFpUmoycEFhTSt2QmRVPQotLS0tLUVORCBBR0UgRU5DUllQVEVEIEZJTEUtLS0tLQo="
)

func newTestApplication(t *testing.T) *App {
	t.Helper()
	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	application.validate = func(string) error { return nil }
	t.Cleanup(application.Close)
	return application
}

func importTestProfile(t *testing.T, application *App, label string) Profile {
	t.Helper()
	source := filepath.Join(t.TempDir(), label+".yaml")
	if err := os.WriteFile(source, []byte("proxies: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	profile, err := application.ImportProfileWithOptions(ImportRequest{Source: source, Label: label})
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

func profileNames(profiles []Profile) string {
	names := make([]string, 0, len(profiles))
	for _, profile := range profiles {
		names = append(names, profile.Name)
	}
	return strings.Join(names, ",")
}

func TestListProfilesFollowsStoredOrder(t *testing.T) {
	application := newTestApplication(t)
	importTestProfile(t, application, "alpha")
	importTestProfile(t, application, "beta")
	importTestProfile(t, application, "gamma")

	profiles, err := application.ListProfiles()
	if err != nil {
		t.Fatal(err)
	}
	if got := profileNames(profiles); got != "alpha,beta,gamma" {
		t.Fatalf("initial order = %s", got)
	}
	if err := application.MoveProfile(2, 0); err != nil {
		t.Fatal(err)
	}
	profiles, err = application.ListProfiles()
	if err != nil {
		t.Fatal(err)
	}
	if got := profileNames(profiles); got != "gamma,alpha,beta" {
		t.Fatalf("moved order = %s", got)
	}
	dataDir := application.DataDir
	if err := application.RenameProfile("alpha", "alpha2"); err != nil {
		t.Fatal(err)
	}
	application.Close()

	reopened, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	profiles, err = reopened.ListProfiles()
	if err != nil {
		t.Fatal(err)
	}
	if got := profileNames(profiles); got != "gamma,alpha2,beta" {
		t.Fatalf("persisted order = %s", got)
	}
}

func TestImportRejectsDuplicateSubscriptionURL(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		requests++
		_, _ = writer.Write([]byte("proxies: []\n"))
	}))
	defer server.Close()
	application := newTestApplication(t)

	if _, err := application.ImportProfile(server.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := application.ImportProfile(server.URL); err == nil || !strings.Contains(err.Error(), "already imported") {
		t.Fatalf("duplicate error = %v", err)
	}
	outcomes := application.ImportProfiles([]ImportRequest{
		{Source: server.URL + "/one"},
		{Source: server.URL + "/one"},
	})
	if len(outcomes) != 2 || outcomes[0].Err != nil || outcomes[1].Err == nil {
		t.Fatalf("batch outcomes = %+v", outcomes)
	}
	if requests != 4 {
		t.Fatalf("requests = %d", requests)
	}
}

func TestImportUsesExplicitAndDerivedLabels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Disposition", `attachment; filename="From Header.yaml"`)
		_, _ = writer.Write([]byte("proxies: []\n"))
	}))
	defer server.Close()
	application := newTestApplication(t)

	profile, err := application.ImportProfile(server.URL + "/subscription")
	if err != nil {
		t.Fatal(err)
	}
	if profile.Name != "From-Header" {
		t.Fatalf("derived label = %q", profile.Name)
	}
	explicit, err := application.ImportProfileWithOptions(ImportRequest{
		Source: server.URL + "/other",
		Label:  "chosen",
	})
	if err != nil {
		t.Fatal(err)
	}
	if explicit.Name != "chosen" {
		t.Fatalf("explicit label = %q", explicit.Name)
	}
	if _, err := application.ImportProfileWithOptions(ImportRequest{
		Source: server.URL + "/third",
		Label:  "chosen",
	}); err == nil {
		t.Fatal("duplicate explicit label was accepted")
	}
}

func TestDecodeProfileBodySniffsCompression(t *testing.T) {
	document := []byte("proxies: []\nrules:\n  - MATCH,DIRECT\n")
	var gzipped bytes.Buffer
	gzipWriter := gzip.NewWriter(&gzipped)
	if _, err := gzipWriter.Write(document); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	var zlibbed bytes.Buffer
	zlibWriter := zlib.NewWriter(&zlibbed)
	if _, err := zlibWriter.Write(document); err != nil {
		t.Fatal(err)
	}
	if err := zlibWriter.Close(); err != nil {
		t.Fatal(err)
	}
	for name, encoded := range map[string][]byte{
		"plain": document,
		"gzip":  gzipped.Bytes(),
		"zlib":  zlibbed.Bytes(),
	} {
		t.Run(name, func(t *testing.T) {
			decoded, err := decodeProfileBody(encoded)
			if err != nil {
				t.Fatal(err)
			}
			if string(decoded) != string(document) {
				t.Fatalf("decoded = %q", decoded)
			}
		})
	}
	if _, err := decodeProfileBody([]byte{0x1f, 0x8b, 0x00}); err == nil {
		t.Fatal("truncated gzip stream was accepted")
	}
}

func TestImportAcceptsUnlabelledGzipSubscription(t *testing.T) {
	var gzipped bytes.Buffer
	gzipWriter := gzip.NewWriter(&gzipped)
	if _, err := gzipWriter.Write([]byte("proxies: []\n")); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	body := gzipped.Bytes()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write(body)
	}))
	defer server.Close()
	application := newTestApplication(t)
	profile, err := application.ImportProfile(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(profile.Path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "proxies: []\n" {
		t.Fatalf("stored profile = %q", data)
	}
}

func TestBulkUpdateAggregatesFailures(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/bad" {
			http.Error(writer, "broken", http.StatusBadGateway)
			return
		}
		_, _ = writer.Write([]byte("proxies: []\n"))
	}))
	defer server.Close()
	application := newTestApplication(t)
	importTestProfile(t, application, "first")
	importTestProfile(t, application, "second")
	if err := application.SetProfileURL("first", server.URL+"/good"); err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileURL("second", server.URL+"/bad"); err != nil {
		t.Fatal(err)
	}

	outcomes := application.UpdateAllProfiles(2)
	if len(outcomes) != 2 {
		t.Fatalf("outcomes = %+v", outcomes)
	}
	failures := 0
	for _, outcome := range outcomes {
		if outcome.Err != nil {
			failures++
		}
	}
	if failures != 1 {
		t.Fatalf("failures = %d, outcomes = %+v", failures, outcomes)
	}
}

func TestDueProfilesUsesPerProfilePolicy(t *testing.T) {
	application := newTestApplication(t)
	importTestProfile(t, application, "stale")
	importTestProfile(t, application, "fresh")
	importTestProfile(t, application, "manual")
	if err := application.SetProfileURL("stale", "https://example.com/stale"); err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileURL("fresh", "https://example.com/fresh"); err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileURL("manual", "https://example.com/manual"); err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileAutoUpdate("stale", true, 6); err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileAutoUpdate("fresh", true, 48); err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileAutoUpdate("manual", false, 0); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	if _, err := application.catalog.Update(func(store *catalog.Store) error {
		if profile := store.ProfileByLabel("stale"); profile != nil {
			profile.Updated = now.Add(-12 * time.Hour)
		}
		if profile := store.ProfileByLabel("fresh"); profile != nil {
			profile.Updated = now.Add(-12 * time.Hour)
		}
		if profile := store.ProfileByLabel("manual"); profile != nil {
			profile.Updated = now.Add(-200 * time.Hour)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.AutoUpdate = true
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	due := application.DueProfiles(now)
	if len(due) != 1 || due[0].Name != "stale" {
		t.Fatalf("due = %+v", due)
	}
	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.AutoUpdate = false
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	if due := application.DueProfiles(now); len(due) != 0 {
		t.Fatalf("master switch ignored: %+v", due)
	}
}

func TestSelectedMapIsScopedToProfile(t *testing.T) {
	application := newTestApplication(t)
	first, err := application.CreateCustomProfile("first")
	if err != nil {
		t.Fatal(err)
	}
	second, err := application.CreateCustomProfile("second")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.catalog.Update(func(store *catalog.Store) error {
		if profile := store.ProfileByID(first.ID); profile != nil {
			profile.Selected = map[string]string{"Proxy": "alpha"}
		}
		if profile := store.ProfileByID(second.ID); profile != nil {
			profile.Selected = map[string]string{"Proxy": "beta"}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	profiles, err := application.ListProfiles()
	if err != nil {
		t.Fatal(err)
	}
	selected := map[string]string{}
	for _, profile := range profiles {
		selected[profile.Name] = application.selectedMap(profile)["Proxy"]
	}
	if selected["first"] != "alpha" || selected["second"] != "beta" {
		t.Fatalf("selected maps = %+v", selected)
	}
}

type recordingBackend struct {
	coreclient.Backend
	group string
	proxy string
}

func (r *recordingBackend) Select(group, proxy string) (coreclient.ChangeProxyResult, error) {
	r.group = group
	r.proxy = proxy
	return coreclient.ChangeProxyResult{Changed: true}, nil
}

func (r *recordingBackend) CloseAllConnections() error { return nil }

func (r *recordingBackend) ResetConnections() error { return nil }

func TestSelectPersistsOnActiveProfileOnly(t *testing.T) {
	application := newTestApplication(t)
	first, err := application.CreateCustomProfile("first")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.CreateCustomProfile("second"); err != nil {
		t.Fatal(err)
	}
	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.ActiveProfile = first.Name
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	recorder := &recordingBackend{}
	application.setClient(recorder)
	if _, err := application.Select("Proxy", "node"); err != nil {
		t.Fatal(err)
	}
	if recorder.group != "Proxy" || recorder.proxy != "node" {
		t.Fatalf("core selection = %s/%s", recorder.group, recorder.proxy)
	}
	store, err := application.catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := store.ProfileByID(first.ID).Selected["Proxy"]; got != "node" {
		t.Fatalf("active selected = %q", got)
	}
	for _, profile := range store.Profiles {
		if profile.ID != first.ID && len(profile.Selected) != 0 {
			t.Fatalf("inactive profile gained selections: %+v", profile)
		}
	}
	if settings := application.GetSettings(); len(settings.SelectedMap) != 0 {
		t.Fatalf("settings selected map changed: %+v", settings.SelectedMap)
	}
}

func TestRenameProfilePropagatesActiveAndMetadata(t *testing.T) {
	application := newTestApplication(t)
	profile, err := application.CreateCustomProfile("original")
	if err != nil {
		t.Fatal(err)
	}
	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.ActiveProfile = profile.Name
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	if err := application.saveProfileMetadata(profile.Name, "", profile.Updated, SubscriptionInfo{}); err != nil {
		t.Fatal(err)
	}
	if err := application.RenameProfile(profile.Name, "renamed"); err != nil {
		t.Fatal(err)
	}
	if got := application.GetSettings().ActiveProfile; got != "renamed" {
		t.Fatalf("active profile = %q", got)
	}
	index := loadProfileIndex(application.profileIndexPath)
	if _, ok := index.Entries["original"]; ok {
		t.Fatalf("old metadata key survived: %+v", index.Entries)
	}
	if _, ok := index.Entries["renamed"]; !ok {
		t.Fatalf("renamed metadata key missing: %+v", index.Entries)
	}
	profiles, err := application.ListProfiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 1 || profiles[0].Name != "renamed" {
		t.Fatalf("profiles = %+v", profiles)
	}
}

func TestProfileMetadataCommandsPersist(t *testing.T) {
	application := newTestApplication(t)
	profile := importTestProfile(t, application, "meta")
	if err := application.SetProfileURL(profile.Name, "https://example.com/sub"); err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileAgeKey(profile.Name, "AGE-SECRET-KEY-1TEST"); err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileAutoUpdate(profile.Name, true, 36); err != nil {
		t.Fatal(err)
	}
	profiles, err := application.ListProfiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 1 {
		t.Fatalf("profiles = %+v", profiles)
	}
	got := profiles[0]
	if got.URL != "https://example.com/sub" || !got.AgeKey || !got.AutoUpdate || got.AutoUpdateInterval != 36 {
		t.Fatalf("profile = %+v", got)
	}
	if err := application.SetProfileURL(profile.Name, "-"); err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileAgeKey(profile.Name, "-"); err != nil {
		t.Fatal(err)
	}
	profiles, err = application.ListProfiles()
	if err != nil {
		t.Fatal(err)
	}
	if profiles[0].URL != "" || profiles[0].AgeKey {
		t.Fatalf("profile after clearing = %+v", profiles[0])
	}
}

func TestAgeEncryptedImportAndUpdate(t *testing.T) {
	payload, err := base64.StdEncoding.DecodeString(testAgePayload)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write(payload)
	}))
	defer server.Close()
	application := newTestApplication(t)

	if _, err := application.ImportProfile(server.URL); err == nil || !strings.Contains(err.Error(), "age-encrypted") {
		t.Fatalf("missing key error = %v", err)
	}
	profile, err := application.ImportProfileWithOptions(ImportRequest{
		Source:       server.URL,
		Label:        "encrypted",
		AgeSecretKey: testAgeSecretKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(profile.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stored), "MATCH,DIRECT") {
		t.Fatalf("stored profile was not decrypted: %q", stored)
	}
	if !profile.AgeKey {
		t.Fatal("profile did not record the age key")
	}
	if _, err := application.UpdateProfile(profile.Name); err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileAgeKey(profile.Name, "AGE-SECRET-KEY-1INVALID"); err != nil {
		t.Fatal(err)
	}
	if _, err := application.UpdateProfile(profile.Name); err == nil || !strings.Contains(err.Error(), "decrypt") {
		t.Fatalf("wrong key error = %v", err)
	}
}

func TestProfileIndexJSONRemainsCompatible(t *testing.T) {
	application := newTestApplication(t)
	profile := importTestProfile(t, application, "compat")
	application.profileIndex = profileIndex{Entries: map[string]profileEntry{
		profile.Name: {},
	}}
	if err := application.saveProfileIndexLocked(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(application.profileIndexPath)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if _, ok := decoded["entries"]; !ok {
		t.Fatalf("metadata index shape changed: %s", data)
	}
}
