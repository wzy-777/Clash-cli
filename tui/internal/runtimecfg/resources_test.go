package runtimecfg

import (
	"path/filepath"
	"testing"

	"github.com/chen08209/flclash-tui/internal/catalog"
	"github.com/chen08209/flclash-tui/internal/customprofile"
)

func TestBuildInjectsProfileBackedProxyProvider(t *testing.T) {
	dir := t.TempDir()
	input := inputFor(`proxies: []
proxy-groups:
  - name: group
    type: select
    use: [backup]
rules:
  - MATCH,group
`)
	input.ProfilesDir = dir
	input.Store = catalog.NewStore()
	input.Store.Profiles = []catalog.Profile{{
		ID: "backup-id", Label: "backup", Type: catalog.ProfileTypeFile, Path: catalog.ProfileSourcePath("backup-id"),
	}}
	result := buildOK(t, input)
	document := decodeDocument(t, result.YAML)
	providers := valueOf[map[string]any](t, document, "proxy-providers")
	definition := providers["backup"].(map[string]any)
	if definition["type"] != "file" {
		t.Fatalf("provider type = %v", definition["type"])
	}
	want := filepath.Join(dir, filepath.FromSlash(catalog.ProfileSourcePath("backup-id")))
	if definition["path"] != want {
		t.Fatalf("provider path = %v, want %s", definition["path"], want)
	}
}

func TestBuildKeepsAppOwnedFileRuleProviderPath(t *testing.T) {
	dir := t.TempDir()
	providersDir := filepath.Join(dir, "providers")
	cachePath := filepath.Join(providersDir, "rules", "rp-local")
	input := inputFor("proxies: []\nrules:\n  - RULE-SET,local,REJECT\n")
	input.ProvidersDir = providersDir
	input.Profile = []byte(`proxies: []
rules:
  - RULE-SET,local,REJECT
rule-providers:
  local:
    type: file
    path: ` + cachePath + `
    behavior: domain
    format: yaml
`)
	result := buildOK(t, input)
	document := decodeDocument(t, result.YAML)
	definition := valueOf[map[string]any](t, document, "rule-providers")["local"].(map[string]any)
	if definition["type"] != "file" || definition["path"] != cachePath {
		t.Fatalf("app-owned file provider was rewritten: %#v", definition)
	}
}

func TestBuildInjectsReferencedRuleProvider(t *testing.T) {
	dir := t.TempDir()
	input := inputFor(`proxies: []
rules:
  - RULE-SET,ads,REJECT
  - MATCH,DIRECT
`)
	input.ProvidersDir = filepath.Join(dir, "providers")
	input.Store = catalog.NewStore()
	input.Store.RuleProviders = []catalog.RuleProvider{{
		ID: "ads-id", Label: "ads", URL: "https://example.com/ads.yaml", Behavior: "domain", Format: "yaml",
	}}
	result := buildOK(t, input)
	document := decodeDocument(t, result.YAML)
	providers := valueOf[map[string]any](t, document, "rule-providers")
	definition := providers["ads"].(map[string]any)
	if definition["type"] != "http" || definition["url"] != "https://example.com/ads.yaml" {
		t.Fatalf("rule provider = %#v", definition)
	}
	want := customprofile.RuleProviderCachePath(input.ProvidersDir, "ads")
	if definition["path"] != want {
		t.Fatalf("rule provider path = %v, want %s", definition["path"], want)
	}
}

func TestBuildInjectsLocalRuleProviderAsFile(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "local.yaml")
	input := inputFor(`proxies: []
rules:
  - RULE-SET,local,REJECT
`)
	input.ProvidersDir = filepath.Join(dir, "providers")
	input.Store = catalog.NewStore()
	input.Store.RuleProviders = []catalog.RuleProvider{{
		ID: "local-id", Label: "local", URL: source, Behavior: "domain", Format: "yaml",
	}}
	result := buildOK(t, input)
	document := decodeDocument(t, result.YAML)
	definition := valueOf[map[string]any](t, document, "rule-providers")["local"].(map[string]any)
	if definition["type"] != "file" || definition["path"] != source {
		t.Fatalf("local rule provider = %#v", definition)
	}
}

func TestBuildWritesGeoOverrides(t *testing.T) {
	input := inputFor(`proxies: []
rules:
  - MATCH,DIRECT
geox-url:
  geoip: https://profile.example/geoip.dat
`)
	input.GeoAutoUpdate = true
	input.GeoUpdateInterval = 12
	input.GeoXURL = map[string]string{"geoip": "https://example.com/geoip.dat"}
	result := buildOK(t, input)
	document := decodeDocument(t, result.YAML)
	if document["geo-auto-update"] != true || document["geo-update-interval"] != 12 {
		t.Fatalf("geo settings = %v / %v", document["geo-auto-update"], document["geo-update-interval"])
	}
	geo := valueOf[map[string]any](t, document, "geox-url")
	if geo["geoip"] != "https://example.com/geoip.dat" {
		t.Fatalf("geox-url = %#v", geo)
	}
}

func TestBuildClearsProfileGeoURLWhenSettingsEmpty(t *testing.T) {
	input := inputFor(`proxies: []
rules:
  - MATCH,DIRECT
geox-url:
  geoip: https://profile.example/geoip.dat
`)
	input.GeoUpdateInterval = 24
	result := buildOK(t, input)
	document := decodeDocument(t, result.YAML)
	if _, exists := document["geox-url"]; exists {
		t.Fatalf("geox-url was not cleared: %#v", document["geox-url"])
	}
}
