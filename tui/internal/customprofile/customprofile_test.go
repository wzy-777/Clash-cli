package customprofile

import (
	"bytes"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
)

func testStore() *catalog.Store {
	store := catalog.NewStore()
	overrides := catalog.EmptyOverrides()
	overrides.DNS = catalog.OverrideSection{
		Values: map[string]any{
			"enable":     true,
			"nameserver": []any{"https://doh.example/dns-query"},
			"fallback-filter": map[string]any{
				"geoip":      true,
				"geoip-code": "CN",
			},
			"unlisted": "drop-me",
		},
		Keys: []string{"enable", "nameserver", "fallback-filter.geoip-code"},
	}
	overrides.NTP = catalog.OverrideSection{
		Values: map[string]any{
			"enable":          true,
			"server":          "time.example",
			"port":            123,
			"write-to-system": true,
		},
		Keys: []string{"enable", "server", "write-to-system"},
	}
	overrides.Sniffer = catalog.OverrideSection{
		Values: map[string]any{
			"enable": true,
			"sniff": map[string]any{
				"HTTP": map[string]any{
					"ports":                []any{"80", "8080"},
					"override-destination": true,
				},
			},
		},
		Keys: []string{"enable", "sniff.HTTP.ports"},
	}
	overrides.TUN = catalog.OverrideSection{
		Values: map[string]any{
			"mtu":                   9000,
			"congestion-controller": "bbr",
			"enable":                true,
			"stack":                 "system",
			"auto-route":            true,
			"route-exclude-address": []any{
				"10.0.0.0/8",
			},
		},
		Keys: []string{
			"mtu", "congestion-controller", "enable", "stack", "auto-route", "route-exclude-address",
		},
	}
	overrides.ProxyProviders = map[string]catalog.ProxyProviderOptions{"sub": {Filter: "HK"}}

	store.Profiles = []catalog.Profile{{
		ID:        "custom1",
		Label:     "Custom",
		Type:      catalog.ProfileTypeCustom,
		Order:     0,
		Overrides: overrides,
	}}
	store.Groups = map[string][]catalog.Group{
		"custom1": {
			{
				ID:    "g-relay",
				Order: 1,
				Definition: map[string]any{
					"name":    "Relay",
					"type":    "select",
					"proxies": []any{"Work"},
				},
			},
			{
				ID:    "g-proxy",
				Order: 0,
				Definition: map[string]any{
					"name":    "Proxy",
					"type":    "select",
					"proxies": []any{"Home", "Work", "Relay"},
					"use":     []any{"sub"},
				},
			},
		},
	}
	store.Rules = map[string][]catalog.Rule{
		"custom1": {
			{ID: "r-match", Order: 2, Raw: "MATCH,Proxy"},
			{ID: "r-provider", Order: 1, Raw: "RULE-SET,ads,REJECT"},
			{ID: "r-domain", Order: 0, Raw: "DOMAIN-SUFFIX,example.com,Proxy"},
		},
	}
	store.ProxyProviders = []catalog.ProxyProvider{{
		ID:    "pp1",
		Label: "sub",
		Order: 0,
		Definition: map[string]any{
			"type":     "http",
			"url":      "https://example.com/sub",
			"interval": 3600,
		},
	}}
	store.Proxies = []catalog.CustomProxy{
		{
			ID:    "p-work",
			Order: 1,
			Definition: map[string]any{
				"name":         "Work",
				"type":         "ss",
				"server":       "127.0.0.1",
				"port":         8389,
				"dialer-proxy": "Old",
			},
		},
		{
			ID:    "p-home",
			Order: 0,
			Definition: map[string]any{
				"name":   "Home",
				"type":   "ss",
				"server": "127.0.0.1",
				"port":   8388,
				"plugin-opts": map[string]any{
					"mode": "websocket",
					"host": "example.com",
				},
			},
		},
		{
			ID:    "p-unused",
			Order: 2,
			Definition: map[string]any{
				"name":   "Unused",
				"type":   "ss",
				"server": "127.0.0.1",
				"port":   8390,
			},
		},
	}
	store.Dialers = map[string]map[string]string{
		"custom1": {
			"p-home":   "Relay",
			"p-work":   "Relay",
			"p-unused": "Proxy",
		},
	}
	store.RuleProviders = []catalog.RuleProvider{{
		ID:       "rp-ads",
		Label:    "ads",
		URL:      "https://example.com/ads.yaml",
		Behavior: "domain",
		Format:   "yaml",
		Order:    0,
	}}
	return store
}

func decodeDocument(t *testing.T, data []byte) map[string]any {
	t.Helper()
	document := make(map[string]any)
	if err := yaml.Unmarshal(data, &document); err != nil {
		t.Fatalf("decode yaml: %v\n%s", err, data)
	}
	return document
}

func warningCount(issues []catalog.Issue, scope catalog.Scope, contains string) int {
	count := 0
	for _, issue := range issues {
		if issue.Scope == scope && issue.Severity == catalog.SeverityWarning && strings.Contains(issue.Message, contains) {
			count++
		}
	}
	return count
}

func TestBuildRendersCustomProfile(t *testing.T) {
	providersDir := t.TempDir()
	store := testStore()
	data, issues, err := Build(Input{Store: store, ProfileID: "custom1", ProvidersDir: providersDir})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	for _, issue := range issues {
		if issue.Severity == catalog.SeverityError {
			t.Fatalf("unexpected error issue: %+v", issue)
		}
	}
	document := decodeDocument(t, data)
	expected := map[string]any{
		"proxies": []any{
			map[string]any{
				"name":   "Home",
				"type":   "ss",
				"server": "127.0.0.1",
				"port":   8388,
				"plugin-opts": map[string]any{
					"mode": "websocket",
					"host": "example.com",
				},
				"dialer-proxy": "Relay",
			},
			map[string]any{
				"name":   "Work",
				"type":   "ss",
				"server": "127.0.0.1",
				"port":   8389,
			},
		},
		"proxy-groups": []any{
			map[string]any{
				"name":    "Proxy",
				"type":    "select",
				"proxies": []any{"Home", "Work", "Relay"},
				"use":     []any{"sub"},
			},
			map[string]any{
				"name":    "Relay",
				"type":    "select",
				"proxies": []any{"Work"},
			},
		},
		"rules": []any{
			"DOMAIN-SUFFIX,example.com,Proxy",
			"RULE-SET,ads,REJECT",
			"MATCH,Proxy",
		},
		"rule-providers": map[string]any{
			"ads": map[string]any{
				"type":     "http",
				"url":      "https://example.com/ads.yaml",
				"behavior": "domain",
				"format":   "yaml",
				"path":     ruleProviderPath(providersDir, "ads"),
			},
		},
		"proxy-providers": map[string]any{
			"sub": map[string]any{
				"type":     "http",
				"url":      "https://example.com/sub",
				"interval": 3600,
				"filter":   "HK",
			},
		},
		"dns": map[string]any{
			"enable":     true,
			"nameserver": []any{"https://doh.example/dns-query"},
			"fallback-filter": map[string]any{
				"geoip-code": "CN",
			},
		},
		"ntp": map[string]any{
			"enable":          true,
			"server":          "time.example",
			"write-to-system": true,
		},
		"sniffer": map[string]any{
			"enable": true,
			"sniff": map[string]any{
				"HTTP": map[string]any{
					"ports": []any{"80", "8080"},
				},
			},
		},
		"tun": map[string]any{
			"mtu":                   9000,
			"congestion-controller": "bbr",
			"route-exclude-address": []any{"10.0.0.0/8"},
		},
	}
	if !reflect.DeepEqual(document, expected) {
		t.Fatalf("document = %#v, want %#v", document, expected)
	}
	if warningCount(issues, catalog.ScopeDialer, "leads back") != 1 {
		t.Fatalf("missing dialer-loop warning: %+v", issues)
	}
	if warningCount(issues, catalog.ScopeProfile, "proxy provider options") != 0 {
		t.Fatalf("unexpected proxy provider warning: %+v", issues)
	}

	again, againIssues, err := Build(Input{Store: testStore(), ProfileID: "custom1", ProvidersDir: providersDir})
	if err != nil {
		t.Fatalf("second Build: %v", err)
	}
	if !bytes.Equal(data, again) {
		t.Fatalf("Build is not deterministic:\n%s\n%s", data, again)
	}
	if !reflect.DeepEqual(issues, againIssues) {
		t.Fatalf("issues are not deterministic: %+v vs %+v", issues, againIssues)
	}
}

// appProxiesPayload only declares proxies a group names; include-all is left
// to the core and does not pull an app proxy in.
func TestBuildIncludeAllDeclaresNoUnnamedProxy(t *testing.T) {
	store := catalog.NewStore()
	store.Profiles = []catalog.Profile{{
		ID:        "custom1",
		Label:     "Custom",
		Type:      catalog.ProfileTypeCustom,
		Overrides: catalog.EmptyOverrides(),
	}}
	store.Groups = map[string][]catalog.Group{
		"custom1": {{
			ID: "g-all",
			Definition: map[string]any{
				"name":                "All",
				"type":                "select",
				"include-all-proxies": true,
			},
		}},
	}
	store.Proxies = []catalog.CustomProxy{{
		ID:         "p-spare",
		Definition: map[string]any{"name": "Spare", "type": "ss"},
	}}
	data, _, err := Build(Input{Store: store, ProfileID: "custom1"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	proxies := decodeDocument(t, data)["proxies"]
	if !reflect.DeepEqual(proxies, []any{}) {
		t.Fatalf("proxies = %#v, want none", proxies)
	}
}

func TestBuildDoesNotMutateStore(t *testing.T) {
	store := testStore()
	snapshot := testStore()
	if _, _, err := Build(Input{Store: store, ProfileID: "custom1", ProvidersDir: t.TempDir()}); err != nil {
		t.Fatalf("Build: %v", err)
	}
	if !reflect.DeepEqual(store, snapshot) {
		t.Fatal("Build mutated the store")
	}
}

func TestBuildEmptyProfile(t *testing.T) {
	store := catalog.NewStore()
	store.Profiles = []catalog.Profile{{
		ID:        "empty",
		Label:     "Empty",
		Type:      catalog.ProfileTypeCustom,
		Overrides: catalog.EmptyOverrides(),
	}}
	data, issues, err := Build(Input{Store: store, ProfileID: "empty"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(issues) != 0 {
		t.Fatalf("issues = %+v", issues)
	}
	expected := map[string]any{
		"proxies": []any{},
		"rules":   []any{},
	}
	if document := decodeDocument(t, data); !reflect.DeepEqual(document, expected) {
		t.Fatalf("document = %#v, want %#v", document, expected)
	}
}

func TestBuildRejectsCallerMistakes(t *testing.T) {
	if _, _, err := Build(Input{ProfileID: "custom1"}); err == nil {
		t.Fatal("Build accepted a nil store")
	}
	if _, _, err := Build(Input{Store: testStore(), ProfileID: "missing"}); err == nil {
		t.Fatal("Build accepted an unknown profile")
	}
	store := testStore()
	store.Profiles = append(store.Profiles, catalog.Profile{
		ID:        "file1",
		Label:     "File",
		Type:      catalog.ProfileTypeFile,
		Path:      "profiles/file1.yaml",
		Order:     1,
		Overrides: catalog.EmptyOverrides(),
	})
	if _, _, err := Build(Input{Store: store, ProfileID: "file1"}); err == nil {
		t.Fatal("Build accepted a non-custom profile")
	}
	if _, _, err := Build(Input{Store: testStore(), ProfileID: "custom1", ProvidersDir: "relative"}); err == nil {
		t.Fatal("Build accepted a relative providers dir")
	}
}

// Catalog validation failures are reported as issues, not err.
func TestBuildReportsValidationErrorsAsIssues(t *testing.T) {
	store := testStore()
	store.Groups["custom1"] = append(store.Groups["custom1"], catalog.Group{
		ID:    "g-duplicate",
		Order: 2,
		Definition: map[string]any{
			"name":    "Proxy",
			"type":    "select",
			"proxies": []any{"Home"},
		},
	})
	data, issues, err := Build(Input{Store: store, ProfileID: "custom1", ProvidersDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Build returned err for a validation issue: %v", err)
	}
	if data != nil {
		t.Fatalf("Build produced YAML for an invalid profile:\n%s", data)
	}
	found := false
	for _, issue := range issues {
		if issue.Scope == catalog.ScopeGroup && issue.ItemID == "g-duplicate" && issue.Severity == catalog.SeverityError {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing duplicate group error: %+v", issues)
	}
}

func TestBuildIgnoresOtherProfilesErrors(t *testing.T) {
	store := testStore()
	store.Profiles = append(store.Profiles, catalog.Profile{
		ID:        "custom2",
		Label:     "Other",
		Type:      catalog.ProfileTypeCustom,
		Order:     1,
		Overrides: catalog.EmptyOverrides(),
	})
	store.Groups["custom2"] = []catalog.Group{
		{ID: "g-one", Definition: map[string]any{"name": "Same", "type": "select", "proxies": []any{"Home"}}},
		{ID: "g-two", Definition: map[string]any{"name": "Same", "type": "select", "proxies": []any{"Home"}}},
	}
	if _, _, err := Build(Input{Store: store, ProfileID: "custom1", ProvidersDir: t.TempDir()}); err != nil {
		t.Fatalf("Build: %v", err)
	}
}

func TestBuildRuleProviderPaths(t *testing.T) {
	store := testStore()
	store.RuleProviders = []catalog.RuleProvider{
		{ID: "rp-ads", Label: "ads", URL: "https://example.com/ads.yaml", Behavior: "domain", Format: "yaml"},
		{ID: "rp-escape", Label: "../../escape", URL: "https://example.com/e.yaml", Behavior: "domain", Format: "yaml", Order: 1},
		{ID: "rp-nested", Label: "nested/name", URL: "https://example.com/n.yaml", Behavior: "ipcidr", Format: "mrs", Order: 2},
	}
	providersDir := t.TempDir()
	data, _, err := Build(Input{Store: store, ProfileID: "custom1", ProvidersDir: providersDir})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	providers := decodeDocument(t, data)["rule-providers"].(map[string]any)
	rulesDir := filepath.Join(providersDir, "rules")
	for label, raw := range providers {
		provider := raw.(map[string]any)
		path := provider["path"].(string)
		relative, err := filepath.Rel(rulesDir, path)
		if err != nil || relative == "." || filepath.IsAbs(relative) || strings.HasPrefix(relative, "..") {
			t.Fatalf("provider %q path %q escapes %q", label, path, rulesDir)
		}
		if filepath.Dir(path) != rulesDir {
			t.Fatalf("provider %q path %q is outside %q", label, path, rulesDir)
		}
		if provider["type"] != "http" || provider["url"] == "" {
			t.Fatalf("provider %q = %#v", label, provider)
		}
	}

	data, issues, err := Build(Input{Store: testStore(), ProfileID: "custom1"})
	if err != nil {
		t.Fatalf("Build without providers dir: %v", err)
	}
	providers = decodeDocument(t, data)["rule-providers"].(map[string]any)
	for label, raw := range providers {
		if path := raw.(map[string]any)["path"]; path != "" {
			t.Fatalf("provider %q path = %v, want empty", label, path)
		}
	}
	if count := warningCount(issues, catalog.ScopeProvider, "ProvidersDir is not set"); count != 1 {
		t.Fatalf("provider path warnings = %d, issues = %+v", count, issues)
	}
}
