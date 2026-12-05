package catalog

import "testing"

func TestParseRuleMatchesFlutterAlgorithm(t *testing.T) {
	tests := []struct {
		raw       string
		action    string
		content   string
		target    string
		provider  string
		subRule   string
		src       bool
		noResolve bool
		encoded   string
	}{
		{
			raw:     "DOMAIN,example.com,DIRECT",
			action:  "DOMAIN",
			content: "example.com",
			target:  "DIRECT",
			encoded: "DOMAIN,example.com,DIRECT",
		},
		{
			raw:     "MATCH,DIRECT",
			action:  "MATCH",
			target:  "DIRECT",
			encoded: "MATCH,DIRECT",
		},
		{
			raw:      "RULE-SET,ads,REJECT",
			action:   "RULE-SET",
			target:   "REJECT",
			provider: "ads",
			encoded:  "RULE-SET,ads,REJECT",
		},
		{
			raw:     "SUB-RULE,(AND,(NETWORK,tcp),(NETWORK,udp)),sub",
			action:  "SUB-RULE",
			content: "(AND,(NETWORK,tcp),(NETWORK,udp))",
			subRule: "sub",
			encoded: "SUB-RULE,(AND,(NETWORK,tcp),(NETWORK,udp)),sub",
		},
		{
			raw:       "IP-CIDR,1.2.3.0/24,DIRECT,no-resolve",
			action:    "IP-CIDR",
			content:   "1.2.3.0/24",
			target:    "DIRECT",
			noResolve: true,
			encoded:   "IP-CIDR,1.2.3.0/24,DIRECT,no-resolve",
		},
		{
			raw:     "GEOIP,CN,DIRECT,src",
			action:  "GEOIP",
			content: "CN",
			target:  "DIRECT",
			src:     true,
			encoded: "GEOIP,CN,DIRECT,src",
		},
		{
			raw:     "DOMAIN-REGEX,^a,b$,Proxy",
			action:  "DOMAIN-REGEX",
			content: "^a,b$",
			target:  "Proxy",
			encoded: "DOMAIN-REGEX,^a,b$,Proxy",
		},
		{
			raw:     "  domain , example.org , Proxy  ",
			action:  "DOMAIN",
			content: "example.org",
			target:  "Proxy",
			encoded: "DOMAIN,example.org,Proxy",
		},
		{
			raw:     "",
			action:  "DOMAIN",
			target:  "DIRECT",
			encoded: "DOMAIN,DIRECT",
		},
		{
			raw:     "FOO,bar,baz",
			action:  "DOMAIN",
			content: "bar",
			target:  "baz",
			encoded: "DOMAIN,bar,baz",
		},
	}
	for _, test := range tests {
		t.Run(test.raw, func(t *testing.T) {
			rule := ParseRule(test.raw)
			if rule.Action != test.action || rule.Content != test.content || rule.Target != test.target {
				t.Fatalf("parse = %+v", rule)
			}
			if rule.RuleProvider != test.provider || rule.SubRule != test.subRule {
				t.Fatalf("parse provider/sub = %+v", rule)
			}
			if rule.Src != test.src || rule.NoResolve != test.noResolve {
				t.Fatalf("parse flags = %+v", rule)
			}
			if encoded := rule.RawValue(); encoded != test.encoded {
				t.Fatalf("RawValue = %q, want %q", encoded, test.encoded)
			}
		})
	}
}

func TestRuleRefreshRecomputesCaches(t *testing.T) {
	rule := Rule{
		Raw:     "IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
		Action:  "STALE",
		Content: "stale",
		Target:  "stale",
	}
	rule.Refresh()
	if rule.Action != "IP-CIDR" || rule.Content != "10.0.0.0/8" || rule.Target != "DIRECT" || !rule.NoResolve {
		t.Fatalf("refreshed rule = %+v", rule)
	}
}

func TestActionKnown(t *testing.T) {
	for _, action := range []string{"DOMAIN", "domain", "MATCH", "RULE-SET", "SUB-RULE"} {
		if !ActionKnown(action) {
			t.Fatalf("%q is not known", action)
		}
	}
	for _, action := range []string{"", "FOO", "DOMAIN_LOOKUP"} {
		if ActionKnown(action) {
			t.Fatalf("%q is known", action)
		}
	}
}

func TestParseRanges(t *testing.T) {
	valid := map[string][]int{
		"80":       {80},
		"80-90":    {80, 90},
		"80/90":    {80, 90},
		"[80, 90]": {80, 90},
		"1-2,3-4":  {1, 2, 3, 4},
	}
	for value, want := range valid {
		got, ok := parseRanges(value)
		if !ok {
			t.Fatalf("parseRanges(%q) failed", value)
		}
		if len(got) != len(want) {
			t.Fatalf("parseRanges(%q) = %v, want %v", value, got, want)
		}
		for index := range want {
			if got[index] != want[index] {
				t.Fatalf("parseRanges(%q) = %v, want %v", value, got, want)
			}
		}
	}
	for _, value := range []string{"", "*", "a", "1-2-3", "-1"} {
		if _, ok := parseRanges(value); ok {
			t.Fatalf("parseRanges(%q) succeeded", value)
		}
	}
}
