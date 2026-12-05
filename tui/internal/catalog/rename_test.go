package catalog

import (
	"strings"
	"testing"
)

func renameTestStore() *Store {
	store := NewStore()
	store.Profiles = []Profile{{
		ID:        "p1",
		Label:     "main",
		Type:      ProfileTypeCustom,
		Selected:  map[string]string{"Proxy": "local"},
		Overrides: EmptyOverrides(),
	}}
	store.Proxies = []CustomProxy{
		{ID: "proxy1", Definition: map[string]any{"name": "local", "type": "ss"}},
	}
	store.Groups["p1"] = []Group{
		{ID: "group1", Definition: map[string]any{
			"name":    "Proxy",
			"type":    "select",
			"proxies": []any{"local", "Auto"},
			"use":     []any{"pool"},
		}},
		{ID: "group2", Definition: map[string]any{
			"name":    "Auto",
			"type":    "url-test",
			"proxies": []any{"Proxy"},
		}},
	}
	store.Rules["p1"] = []Rule{
		{ID: "rule1", Raw: "MATCH,Proxy"},
		{ID: "rule2", Raw: "DOMAIN,example.com,local"},
		{ID: "rule3", Raw: "RULE-SET,ads,DIRECT"},
	}
	store.RuleProviders = []RuleProvider{{
		ID: "provider1", Label: "ads", URL: "https://example.com/ads.yaml",
		Behavior: "domain", Format: "yaml",
	}}
	store.ProxyProviders = []ProxyProvider{{
		ID: "provider2", Label: "pool",
		Definition: map[string]any{"type": "inline", "payload": []any{"a"}},
	}}
	store.SetDialer("p1", "local", "Proxy")
	store.Profiles[0].Overrides.ProxyProviders = map[string]ProxyProviderOptions{
		"pool": {},
	}
	for index := range store.Rules["p1"] {
		store.Rules["p1"][index].Refresh()
	}
	return store
}

func TestRenameProxyRewritesEveryReference(t *testing.T) {
	store := renameTestStore()
	if err := store.RenameProxy("local", "direct-node"); err != nil {
		t.Fatal(err)
	}
	if name := store.Proxies[0].Definition["name"]; name != "direct-node" {
		t.Fatalf("proxy name = %v", name)
	}
	members := mustDefinitionStrings(store.Groups["p1"][0].Definition["proxies"])
	if strings.Join(members, ",") != "direct-node,Auto" {
		t.Fatalf("group members = %v", members)
	}
	if raw := store.Rules["p1"][1].Raw; raw != "DOMAIN,example.com,direct-node" {
		t.Fatalf("rule = %q", raw)
	}
	if got := store.Profiles[0].Selected["Proxy"]; got != "direct-node" {
		t.Fatalf("selected = %q", got)
	}
	if got := store.Dialers["p1"]["local"]; got != "Proxy" {
		t.Fatalf("dialer target = %q", got)
	}
}

func TestRenameGroupRewritesOwnProfile(t *testing.T) {
	store := renameTestStore()
	if err := store.RenameGroup("p1", "Proxy", "Main"); err != nil {
		t.Fatal(err)
	}
	if name := store.Groups["p1"][0].Definition["name"]; name != "Main" {
		t.Fatalf("group name = %v", name)
	}
	members := mustDefinitionStrings(store.Groups["p1"][1].Definition["proxies"])
	if strings.Join(members, ",") != "Main" {
		t.Fatalf("nested members = %v", members)
	}
	if raw := store.Rules["p1"][0].Raw; raw != "MATCH,Main" {
		t.Fatalf("rule = %q", raw)
	}
	if _, ok := store.Profiles[0].Selected["Proxy"]; ok {
		t.Fatalf("selected key was not renamed: %+v", store.Profiles[0].Selected)
	}
	if got := store.Profiles[0].Selected["Main"]; got != "local" {
		t.Fatalf("selected value = %q", got)
	}
	if got := store.Dialers["p1"]["local"]; got != "Main" {
		t.Fatalf("dialer target = %q", got)
	}
}

func TestRenameProvidersRewriteReferences(t *testing.T) {
	store := renameTestStore()
	if err := store.RenameRuleProvider("ads", "ads2"); err != nil {
		t.Fatal(err)
	}
	if raw := store.Rules["p1"][2].Raw; raw != "RULE-SET,ads2,DIRECT" {
		t.Fatalf("rule = %q", raw)
	}
	if err := store.RenameProxyProvider("pool", "pool2"); err != nil {
		t.Fatal(err)
	}
	use := mustDefinitionStrings(store.Groups["p1"][0].Definition["use"])
	if strings.Join(use, ",") != "pool2" {
		t.Fatalf("group use = %v", use)
	}
	if _, ok := store.Profiles[0].Overrides.ProxyProviders["pool"]; ok {
		t.Fatalf("override key was not renamed: %+v", store.Profiles[0].Overrides.ProxyProviders)
	}
	if _, ok := store.Profiles[0].Overrides.ProxyProviders["pool2"]; !ok {
		t.Fatalf("override key missing: %+v", store.Profiles[0].Overrides.ProxyProviders)
	}
}

func TestRenameProfileLabelRejectsDuplicates(t *testing.T) {
	store := renameTestStore()
	store.Profiles = append(store.Profiles, Profile{
		ID: "p2", Label: "other", Type: ProfileTypeCustom, Overrides: EmptyOverrides(),
	})
	if err := store.RenameProfileLabel("p1", "other"); err == nil {
		t.Fatal("duplicate label was accepted")
	}
	if err := store.RenameProfileLabel("p1", "renamed"); err != nil {
		t.Fatal(err)
	}
	if store.Profiles[0].Label != "renamed" {
		t.Fatalf("label = %q", store.Profiles[0].Label)
	}
}

func TestRenameRejectsNameThatBreaksValidation(t *testing.T) {
	store := renameTestStore()
	if err := store.RenameProxy("local", "GLOBAL"); err == nil {
		t.Fatal("reserved proxy name was accepted")
	}
	if err := store.RenameGroup("p1", "Proxy", "local"); err == nil {
		t.Fatal("group name colliding with a proxy was accepted")
	}
}

func mustDefinitionStrings(value any) []string {
	switch typed := value.(type) {
	case []string:
		return typed
	case []any:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok {
				values = append(values, text)
			}
		}
		return values
	default:
		return nil
	}
}
