package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chen08209/flclash-tui/internal/catalog"
)

func TestImportProfileCreatesOneCatalogEntry(t *testing.T) {
	dataDir := t.TempDir()
	source := filepath.Join(t.TempDir(), "direct.yaml")
	document := "proxies:\n  - {name: local, type: direct}\nproxy-groups:\n  - {name: Proxy, type: select, proxies: [local]}\nrules:\n  - MATCH,Proxy\n"
	if err := os.WriteFile(source, []byte(document), 0o600); err != nil {
		t.Fatal(err)
	}
	application, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	application.validate = func(string) error { return nil }
	profile, err := application.ImportProfile(source)
	if err != nil {
		t.Fatal(err)
	}
	if profile.Name != "direct" || profile.ID == "" {
		t.Fatalf("profile = %+v", profile)
	}
	profiles, err := application.ListProfiles()
	if err != nil {
		t.Fatal(err)
	}
	application.Close()
	if len(profiles) != 1 || profiles[0].ID != profile.ID {
		t.Fatalf("profiles after import = %+v", profiles)
	}

	reopened, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	profiles, err = reopened.ListProfiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 1 || profiles[0].ID != profile.ID {
		t.Fatalf("profiles after reopen = %+v", profiles)
	}
}

func TestListProfilesRejectsUnsafeCatalogPaths(t *testing.T) {
	dataDir := t.TempDir()
	store := catalog.NewStore()
	store.Profiles = append(store.Profiles, catalog.Profile{
		ID:        "unsafe",
		Label:     "unsafe",
		Type:      catalog.ProfileTypeFile,
		Path:      "../outside.yaml",
		Overrides: catalog.EmptyOverrides(),
	})
	data, err := json.Marshal(store)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "store.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "profiles.json"), []byte(`{"entries":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	application, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	if _, err := application.ListProfiles(); err == nil || !strings.Contains(err.Error(), "unsafe source path") {
		t.Fatalf("ListProfiles error = %v", err)
	}
}

func TestDeleteProfileKeepsCatalogWhenSourceCannotBeMoved(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}
	dataDir := t.TempDir()
	source := filepath.Join(t.TempDir(), "direct.yaml")
	document := "proxies:\n  - {name: local, type: direct}\nproxy-groups:\n  - {name: Proxy, type: select, proxies: [local]}\nrules:\n  - MATCH,Proxy\n"
	if err := os.WriteFile(source, []byte(document), 0o600); err != nil {
		t.Fatal(err)
	}
	application, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	application.validate = func(string) error { return nil }
	profile, err := application.ImportProfile(source)
	if err != nil {
		t.Fatal(err)
	}
	profilesDir := filepath.Dir(profile.Path)
	if err := os.Chmod(profilesDir, 0o500); err != nil {
		t.Fatal(err)
	}
	err = application.DeleteProfile(profile.Name)
	if err := os.Chmod(profilesDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err == nil {
		t.Fatal("delete succeeded in a read-only profiles directory")
	}
	profiles, listErr := application.ListProfiles()
	if listErr != nil {
		t.Fatal(listErr)
	}
	if len(profiles) != 1 || profiles[0].ID != profile.ID {
		t.Fatalf("profile was lost after a failed delete: %+v", profiles)
	}
	if err := application.DeleteProfile(profile.Name); err != nil {
		t.Fatal(err)
	}
}

func TestFetchProfileUsesUserAgentAndCertificatePolicy(t *testing.T) {
	var receivedUA string
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		receivedUA = request.Header.Get("User-Agent")
		_, _ = writer.Write([]byte("proxies: []\n"))
	}))
	defer server.Close()

	if _, _, _, err := fetchProfile(server.URL, "agent/1", true); err == nil {
		t.Fatal("self-signed certificate accepted while certificate checks are on")
	}
	data, _, _, err := fetchProfile(server.URL, "agent/1", false)
	if err != nil {
		t.Fatalf("fetchProfile with certificate checks off: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("fetchProfile returned no data")
	}
	if receivedUA != "agent/1" {
		t.Fatalf("User-Agent = %q, want agent/1", receivedUA)
	}
	if _, _, _, err := fetchProfile(server.URL, "", false); err != nil {
		t.Fatalf("default user agent: %v", err)
	}
	if receivedUA != DefaultUserAgent {
		t.Fatalf("default User-Agent = %q, want %q", receivedUA, DefaultUserAgent)
	}
}
