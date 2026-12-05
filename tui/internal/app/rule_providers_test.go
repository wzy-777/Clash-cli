package app

import (
	"strings"
	"testing"
)

func TestRuleProviderCRUD(t *testing.T) {
	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()

	first, err := application.AddRuleProvider("ads", "https://example.com/ads.yaml", "domain", "yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.AddRuleProvider("cn", "https://example.com/cn.yaml", "ipcidr", "text"); err != nil {
		t.Fatal(err)
	}
	providers, err := application.RuleProviders()
	if err != nil {
		t.Fatal(err)
	}
	if len(providers) != 2 {
		t.Fatalf("providers = %d, want 2", len(providers))
	}
	if err := application.MoveRuleProvider("cn", -1); err != nil {
		t.Fatal(err)
	}
	providers, _ = application.RuleProviders()
	if providers[0].Label != "cn" || providers[1].Label != "ads" {
		t.Fatalf("move order = %q, %q", providers[0].Label, providers[1].Label)
	}
	updated, err := application.UpdateRuleProvider(first.Label, "ads2", "https://example.com/ads2.yaml", "domain", "yaml")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Label != "ads2" || updated.URL != "https://example.com/ads2.yaml" {
		t.Fatalf("updated = %+v", updated)
	}
	if err := application.DeleteRuleProvider("ads2"); err != nil {
		t.Fatal(err)
	}
	providers, _ = application.RuleProviders()
	if len(providers) != 1 || providers[0].Label != "cn" {
		t.Fatalf("delete left %+v", providers)
	}
}

func TestRuleProviderDuplicateLabelRejected(t *testing.T) {
	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	if _, err := application.AddRuleProvider("ads", "https://example.com/a.yaml", "domain", "yaml"); err != nil {
		t.Fatal(err)
	}
	if _, err := application.AddRuleProvider("ads", "https://example.com/b.yaml", "domain", "yaml"); err == nil {
		t.Fatal("duplicate label was accepted")
	}
}

func TestReferencedRuleProviderCannotBeRemovedOrRenamed(t *testing.T) {
	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	if _, err := application.AddRuleProvider("ads", "https://example.com/ads.yaml", "domain", "yaml"); err != nil {
		t.Fatal(err)
	}
	profile, err := application.CreateCustomProfile("custom")
	if err != nil {
		t.Fatal(err)
	}
	document := []byte("rule-providers:\n  - {label: ads, url: \"https://example.com/ads.yaml\", behavior: domain, format: yaml}\nrules:\n  - RULE-SET,ads,REJECT\n")
	if err := application.ApplyCustomProfileDocument(profile.Name, document); err != nil {
		t.Fatal(err)
	}
	if err := application.DeleteRuleProvider("ads"); err == nil || !strings.Contains(err.Error(), "referenced") {
		t.Fatalf("remove referenced provider = %v", err)
	}
	if _, err := application.UpdateRuleProvider("ads", "ads2", "https://example.com/ads.yaml", "domain", "yaml"); err == nil || !strings.Contains(err.Error(), "referenced") {
		t.Fatalf("rename referenced provider = %v", err)
	}
	if _, err := application.UpdateRuleProvider("ads", "ads", "https://example.com/ads2.yaml", "domain", "yaml"); err != nil {
		t.Fatal(err)
	}
}

func TestSplitShareLinks(t *testing.T) {
	links := splitShareLinks("vmess://a\n\n vless://b\ttrojan://c ")
	if len(links) != 3 || links[0] != "vmess://a" || links[2] != "trojan://c" {
		t.Fatalf("links = %#v", links)
	}
}

func TestShareLinkDocumentNames(t *testing.T) {
	document, err := shareLinkDocument([]map[string]any{
		{"name": "Proxy", "type": "ss", "server": "a", "port": 1},
		{"name": "Proxy Group", "type": "ss", "server": "b", "port": 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	text := string(document)
	if !strings.Contains(text, "MATCH,Proxy Group Group") {
		t.Fatalf("document has no unique group target:\n%s", text)
	}
	if !strings.Contains(text, "- Proxy") || !strings.Contains(text, "- Proxy Group") {
		t.Fatalf("document lost proxy names:\n%s", text)
	}
}

func TestMergeShareLinkProxies(t *testing.T) {
	document := &customProfileDocument{
		Proxies: []map[string]any{{"name": "relay", "server": "old"}},
		ProxyGroups: []map[string]any{
			{"name": "Pool", "type": "select", "proxies": []any{"relay"}},
		},
	}
	mergeShareLinkProxies(document, []map[string]any{
		{"name": "relay", "server": "new"},
		{"name": "Pool", "server": "clash"},
		{"name": "", "server": "unnamed"},
	})
	if len(document.Proxies) != 3 {
		t.Fatalf("proxies = %d, want 3", len(document.Proxies))
	}
	if document.Proxies[0]["server"] != "new" {
		t.Fatalf("existing relay was not replaced: %#v", document.Proxies[0])
	}
	if document.Proxies[1]["name"] != "Pool (2)" {
		t.Fatalf("group-colliding name = %v", document.Proxies[1]["name"])
	}
	if document.Proxies[2]["name"] != "proxy" {
		t.Fatalf("empty name = %v", document.Proxies[2]["name"])
	}
}

func TestUniqueProxyName(t *testing.T) {
	taken := map[string]bool{}
	if got := uniqueProxyName("", taken); got != "proxy" {
		t.Fatalf("empty name = %q", got)
	}
	if got := uniqueProxyName("proxy", taken); got != "proxy (2)" {
		t.Fatalf("duplicate name = %q", got)
	}
	if got := uniqueProxyName("proxy", taken); got != "proxy (3)" {
		t.Fatalf("third name = %q", got)
	}
}
