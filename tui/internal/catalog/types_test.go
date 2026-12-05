package catalog

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestNewStoreJSONShape(t *testing.T) {
	data, err := json.Marshal(NewStore())
	if err != nil {
		t.Fatal(err)
	}
	encoded := string(data)
	for _, want := range []string{
		fmt.Sprintf(`"schema":%d`, SchemaVersion),
		`"revision":0`,
		`"profiles":[]`,
		`"groups":{}`,
		`"rules":{}`,
		`"global_rules":[]`,
		`"proxies":[]`,
		`"proxy_providers":[]`,
		`"dialers":{}`,
		`"rule_providers":[]`,
		`"scripts":[]`,
	} {
		if !strings.Contains(encoded, want) {
			t.Fatalf("store JSON is missing %s: %s", want, encoded)
		}
	}
}

func TestProfileOmitsZeroUpdated(t *testing.T) {
	profile := Profile{
		ID:        "id",
		Label:     "Label",
		Type:      ProfileTypeCustom,
		Overrides: EmptyOverrides(),
	}
	data, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"updated"`) {
		t.Fatalf("zero updated was encoded: %s", data)
	}
	if !strings.Contains(string(data), `"overrides":{"dns":{"values":{},"keys":[]}`) {
		t.Fatalf("empty overrides shape changed: %s", data)
	}
}

func TestProxyProviderOptionsOmitEmptySections(t *testing.T) {
	data, err := json.Marshal(ProxyProviderOptions{Filter: "hk"})
	if err != nil {
		t.Fatal(err)
	}
	encoded := string(data)
	if strings.Contains(encoded, "health-check") || strings.Contains(encoded, "override") {
		t.Fatalf("empty provider sections were encoded: %s", encoded)
	}
	if !strings.Contains(encoded, `"filter":"hk"`) {
		t.Fatalf("filter was not encoded: %s", encoded)
	}
}

func TestNormalizeConvertsJSONNumbers(t *testing.T) {
	store := NewStore()
	store.Proxies = []CustomProxy{{
		ID: "p",
		Definition: map[string]any{
			"port":   json.Number("9000"),
			"weight": json.Number("1.5"),
			"nested": []any{json.Number("2")},
			"huge":   json.Number("999999999999999999999999"),
		},
	}}
	normalize(store)
	definition := store.Proxies[0].Definition
	if port, ok := definition["port"].(int64); !ok || port != 9000 {
		t.Fatalf("port = %#v", definition["port"])
	}
	if weight, ok := definition["weight"].(float64); !ok || weight != 1.5 {
		t.Fatalf("weight = %#v", definition["weight"])
	}
	nested, ok := definition["nested"].([]any)
	if !ok || len(nested) != 1 || nested[0] != int64(2) {
		t.Fatalf("nested = %#v", definition["nested"])
	}
	if huge, ok := definition["huge"].(float64); !ok || huge == 0 {
		t.Fatalf("huge = %#v", definition["huge"])
	}
}

func TestProfileSourcePathUsesID(t *testing.T) {
	if got := ProfileSourcePath("abc123"); got != "profiles/abc123.yaml" {
		t.Fatalf("path = %q", got)
	}
	unsafe := ProfileSourcePath("../escape")
	if strings.Contains(unsafe, "..") || !strings.HasPrefix(unsafe, "profiles/legacy-") {
		t.Fatalf("unsafe path = %q", unsafe)
	}
}
