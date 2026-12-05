package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseRule(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want Rule
	}{
		{
			name: "simple",
			raw:  "DOMAIN-SUFFIX,example.com,DIRECT",
			want: Rule{Type: "DOMAIN-SUFFIX", Payload: "example.com", Target: "DIRECT", Raw: "DOMAIN-SUFFIX,example.com,DIRECT"},
		},
		{
			name: "match",
			raw:  "MATCH,REJECT",
			want: Rule{Type: "MATCH", Target: "REJECT", Raw: "MATCH,REJECT"},
		},
		{
			name: "nested logic",
			raw:  "AND,((DOMAIN,a.com),(OR,((NETWORK,TCP),(NOT,((DOMAIN,b.com)))))),PROXY",
			want: Rule{
				Type:    "AND",
				Payload: "((DOMAIN,a.com),(OR,((NETWORK,TCP),(NOT,((DOMAIN,b.com))))))",
				Target:  "PROXY",
				Raw:     "AND,((DOMAIN,a.com),(OR,((NETWORK,TCP),(NOT,((DOMAIN,b.com)))))),PROXY",
			},
		},
		{
			name: "rule options are not the target",
			raw:  "IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
			want: Rule{Type: "IP-CIDR", Payload: "10.0.0.0/8", Target: "DIRECT", Raw: "IP-CIDR,10.0.0.0/8,DIRECT,no-resolve"},
		},
		{
			name: "whitespace",
			raw:  "  DOMAIN-KEYWORD ,  example  ,  PROXY  ",
			want: Rule{Type: "DOMAIN-KEYWORD", Payload: "example", Target: "PROXY", Raw: "DOMAIN-KEYWORD ,  example  ,  PROXY"},
		},
		{
			name: "malformed unmatched parenthesis",
			raw:  "AND,((DOMAIN,a.com),DIRECT",
			want: Rule{Type: "AND", Payload: "((DOMAIN,a.com)", Target: "DIRECT", Raw: "AND,((DOMAIN,a.com),DIRECT"},
		},
		{
			name: "malformed type only",
			raw:  "MATCH",
			want: Rule{Type: "MATCH", Raw: "MATCH"},
		},
		{
			name: "malformed empty fields",
			raw:  " , , ",
			want: Rule{Raw: ", ,"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := parseRule(test.raw); got != test.want {
				t.Fatalf("parseRule(%q) = %+v, want %+v", test.raw, got, test.want)
			}
		})
	}
}

func TestRulesReadsGeneratedConfig(t *testing.T) {
	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()

	rules, err := application.Rules()
	if err != nil || len(rules) != 0 {
		t.Fatalf("rules without an active profile = %v, %v", rules, err)
	}

	config := "rules:\n" +
		"  - DOMAIN-SUFFIX,example.com,DIRECT\n" +
		"  - \"\"\n" +
		"  - AND,((DOMAIN,a.com),(NETWORK,TCP)),PROXY\n" +
		"  - MATCH,REJECT\n"
	if err := os.WriteFile(application.configPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.ActiveProfile = "demo"
		return settings
	}); err != nil {
		t.Fatal(err)
	}

	rules, err = application.Rules()
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 3 {
		t.Fatalf("rule count = %d, want 3: %+v", len(rules), rules)
	}
	if rules[0].Type != "DOMAIN-SUFFIX" || rules[0].Payload != "example.com" || rules[0].Target != "DIRECT" {
		t.Fatalf("first rule = %+v", rules[0])
	}
	if rules[1].Type != "AND" || rules[1].Payload != "((DOMAIN,a.com),(NETWORK,TCP))" || rules[1].Target != "PROXY" {
		t.Fatalf("logic rule = %+v", rules[1])
	}
	if rules[2].Type != "MATCH" || rules[2].Payload != "" || rules[2].Target != "REJECT" {
		t.Fatalf("match rule = %+v", rules[2])
	}
}

func TestRulesWithoutGeneratedConfig(t *testing.T) {
	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.ActiveProfile = "demo"
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	rules, err := application.Rules()
	if err != nil || len(rules) != 0 {
		t.Fatalf("rules without a config = %v, %v", rules, err)
	}
	if _, err := os.Stat(filepath.Join(application.DataDir, "config.yaml")); !os.IsNotExist(err) {
		t.Fatalf("unexpected config file: %v", err)
	}
}

func TestParseRuleRegexPayloads(t *testing.T) {
	tests := []struct {
		raw     string
		payload string
		target  string
	}{
		{"DOMAIN-REGEX,^api-v[0-9]{1,3}\\.example\\.com$,PROXY", "^api-v[0-9]{1,3}\\.example\\.com$", "PROXY"},
		{"PROCESS-NAME-REGEX,^foo,bar$,DIRECT", "^foo,bar$", "DIRECT"},
		{"PROCESS-PATH-REGEX,^/opt/(foo,bar)/bin$,REJECT", "^/opt/(foo,bar)/bin$", "REJECT"},
		{"DOMAIN-REGEX,^(foo,bar)$,PROXY", "^(foo,bar)$", "PROXY"},
	}
	for _, test := range tests {
		rule := parseRule(test.raw)
		if rule.Payload != test.payload || rule.Target != test.target {
			t.Fatalf("parseRule(%q) = %+v, want payload %q target %q", test.raw, rule, test.payload, test.target)
		}
	}
}
