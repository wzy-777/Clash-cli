package catalog

import (
	"strings"
	"testing"
)

func validTestStore() *Store {
	store := NewStore()
	store.Profiles = []Profile{
		{
			ID:        "file1",
			Label:     "File",
			Type:      ProfileTypeFile,
			Path:      "profiles/file1.yaml",
			Overrides: EmptyOverrides(),
		},
		{
			ID:        "custom1",
			Label:     "Custom",
			Type:      ProfileTypeCustom,
			Overrides: EmptyOverrides(),
		},
	}
	store.Groups = map[string][]Group{
		"custom1": {{
			ID:         "g1",
			Definition: map[string]any{"name": "Proxy", "type": "select", "proxies": []any{"node"}},
		}},
	}
	store.Rules = map[string][]Rule{
		"custom1": {{ID: "r1", Raw: "DOMAIN,example.com,Proxy"}},
	}
	store.Proxies = []CustomProxy{{
		ID:         "p1",
		Definition: map[string]any{"name": "node", "type": "ss"},
	}}
	store.RuleProviders = []RuleProvider{{
		ID:       "rp1",
		Label:    "ads",
		URL:      "https://example.com/ads.yaml",
		Behavior: "domain",
		Format:   "yaml",
	}}
	store.Dialers = map[string]map[string]string{"custom1": {"node": "Proxy"}}
	return store
}

func issueWith(issues []Issue, scope Scope, severity Severity, contains string) bool {
	for _, issue := range issues {
		if issue.Scope == scope && issue.Severity == severity && strings.Contains(issue.Message, contains) {
			return true
		}
	}
	return false
}

func TestValidateAcceptsValidStore(t *testing.T) {
	for _, issue := range Validate(validTestStore()) {
		if issue.Severity == SeverityError {
			t.Fatalf("unexpected error issue: %+v", issue)
		}
	}
}

func TestValidateAcceptsProfileBackedProxyProvider(t *testing.T) {
	store := validTestStore()
	store.Groups["custom1"][0].Definition["use"] = []any{"File"}
	for _, issue := range Validate(store) {
		if issue.Severity == SeverityError && strings.Contains(issue.Message, "proxy provider") {
			t.Fatalf("profile-backed provider was rejected: %+v", issue)
		}
	}
}

func TestValidateRejectsUnknownGroupProvider(t *testing.T) {
	store := validTestStore()
	store.Groups["custom1"][0].Definition["use"] = []any{"missing"}
	if !issueWith(Validate(store), ScopeGroup, SeverityError, "unknown proxy provider") {
		t.Fatal("unknown group use label was accepted")
	}
}

func TestValidateAddedRules(t *testing.T) {
	store := validTestStore()
	store.GlobalRules = []Rule{{ID: "gr1", Raw: "RULE-SET,ads,REJECT"}}
	store.Profiles[0].DisabledRuleIDs = []string{"gr1"}
	for _, issue := range Validate(store) {
		if issue.Severity == SeverityError {
			t.Fatalf("unexpected error issue: %+v", issue)
		}
	}
	store.GlobalRules[0].Raw = "NOPE,payload,DIRECT"
	if !issueWith(Validate(store), ScopeRule, SeverityError, "unknown") {
		t.Fatal("unknown added rule action was accepted")
	}
	store.GlobalRules[0].Raw = "MATCH,DIRECT"
	store.Profiles[0].DisabledRuleIDs = []string{"missing"}
	if !issueWith(Validate(store), ScopeProfile, SeverityError, "not an added rule") {
		t.Fatal("unknown disabled rule id was accepted")
	}
}

func TestValidateReportsErrors(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Store)
		scope  Scope
		want   string
	}{
		{
			name:   "schema",
			mutate: func(store *Store) { store.Schema = 1 },
			scope:  ScopeProfile,
			want:   "store schema",
		},
		{
			name: "duplicate profile id",
			mutate: func(store *Store) {
				store.Profiles[1].ID = store.Profiles[0].ID
				store.Profiles[1].Label = "Other"
			},
			scope: ScopeProfile,
			want:  "duplicated",
		},
		{
			name:   "invalid profile id",
			mutate: func(store *Store) { store.Profiles[1].ID = "bad id" },
			scope:  ScopeProfile,
			want:   "invalid",
		},
		{
			name: "duplicate profile label",
			mutate: func(store *Store) {
				store.Profiles[1].Label = store.Profiles[0].Label
			},
			scope: ScopeProfile,
			want:  "label",
		},
		{
			name:   "custom profile path",
			mutate: func(store *Store) { store.Profiles[1].Path = "profiles/custom.yaml" },
			scope:  ScopeProfile,
			want:   "must not have a source path",
		},
		{
			name:   "file profile without path",
			mutate: func(store *Store) { store.Profiles[0].Path = "" },
			scope:  ScopeProfile,
			want:   "source path is empty",
		},
		{
			name: "url profile without url",
			mutate: func(store *Store) {
				store.Profiles[0].Type = ProfileTypeURL
			},
			scope: ScopeProfile,
			want:  "empty url",
		},
		{
			name: "unsafe profile path",
			mutate: func(store *Store) {
				store.Profiles[0].Path = "../outside.yaml"
			},
			scope: ScopeProfile,
			want:  "safe relative path",
		},
		{
			name: "group without type",
			mutate: func(store *Store) {
				delete(store.Groups["custom1"][0].Definition, "type")
			},
			scope: ScopeGroup,
			want:  "group type",
		},
		{
			name: "reserved group name",
			mutate: func(store *Store) {
				store.Groups["custom1"][0].Definition["name"] = "DIRECT"
			},
			scope: ScopeGroup,
			want:  "reserved",
		},
		{
			name: "duplicate group name",
			mutate: func(store *Store) {
				store.Groups["custom1"] = append(store.Groups["custom1"], Group{
					ID:         "g2",
					Definition: map[string]any{"name": "Proxy", "type": "select"},
				})
			},
			scope: ScopeGroup,
			want:  "duplicated",
		},
		{
			name: "reserved proxy name",
			mutate: func(store *Store) {
				store.Proxies[0].Definition["name"] = "GLOBAL"
			},
			scope: ScopeProxy,
			want:  "reserved",
		},
		{
			name: "proxy shares group name",
			mutate: func(store *Store) {
				store.Proxies[0].Definition["name"] = "Proxy"
			},
			scope: ScopeProxy,
			want:  "group name",
		},
		{
			name: "unknown rule action",
			mutate: func(store *Store) {
				store.Rules["custom1"] = []Rule{{ID: "r1", Raw: "FOO,bar,Proxy"}}
			},
			scope: ScopeRule,
			want:  "unknown",
		},
		{
			name: "rule without target",
			mutate: func(store *Store) {
				store.Rules["custom1"] = []Rule{{ID: "r1", Raw: "DOMAIN,example.com"}}
			},
			scope: ScopeRule,
			want:  "target is empty",
		},
		{
			name: "rule target missing",
			mutate: func(store *Store) {
				store.Rules["custom1"] = []Rule{{ID: "r1", Raw: "DOMAIN,example.com,Missing"}}
			},
			scope: ScopeRule,
			want:  "not a group",
		},
		{
			name: "rule set without provider",
			mutate: func(store *Store) {
				store.Rules["custom1"] = []Rule{{ID: "r1", Raw: "RULE-SET,,Proxy"}}
			},
			scope: ScopeRule,
			want:  "no rule provider",
		},
		{
			name: "sub-rule in custom profile",
			mutate: func(store *Store) {
				store.Rules["custom1"] = []Rule{{ID: "r1", Raw: "SUB-RULE,(NETWORK,tcp),sub"}}
			},
			scope: ScopeRule,
			want:  "SUB-RULE",
		},
		{
			name: "duplicate rule id",
			mutate: func(store *Store) {
				store.Rules["custom1"] = append(store.Rules["custom1"], Rule{
					ID:  "r1",
					Raw: "DOMAIN,example.org,Proxy",
				})
			},
			scope: ScopeRule,
			want:  "duplicated",
		},
		{
			name: "invalid dscp",
			mutate: func(store *Store) {
				store.Rules["custom1"] = []Rule{{ID: "r1", Raw: "DSCP,64,Proxy"}}
			},
			scope: ScopeRule,
			want:  "DSCP",
		},
		{
			name: "provider behavior",
			mutate: func(store *Store) {
				store.RuleProviders[0].Behavior = "bogus"
			},
			scope: ScopeProvider,
			want:  "behavior",
		},
		{
			name: "provider without url",
			mutate: func(store *Store) {
				store.RuleProviders[0].URL = ""
			},
			scope: ScopeProvider,
			want:  "url is empty",
		},
		{
			name: "dialer unknown profile",
			mutate: func(store *Store) {
				store.Dialers["missing"] = map[string]string{"node": "Proxy"}
			},
			scope: ScopeDialer,
			want:  "unknown profile",
		},
		{
			name: "duplicate override key",
			mutate: func(store *Store) {
				profile := &store.Profiles[1]
				profile.Overrides.DNS.Keys = []string{"enable", "enable"}
				profile.Overrides.DNS.Values["enable"] = true
			},
			scope: ScopeDNS,
			want:  "duplicated",
		},
		{
			name: "orphan rules",
			mutate: func(store *Store) {
				store.Rules["missing"] = []Rule{{ID: "r9", Raw: "MATCH,DIRECT"}}
			},
			scope: ScopeRule,
			want:  "unknown profile",
		},
		{
			name: "empty proxy provider label",
			mutate: func(store *Store) {
				store.Profiles[1].Overrides.ProxyProviders = map[string]ProxyProviderOptions{"": {}}
			},
			scope: ScopeProfile,
			want:  "empty label",
		},
		{
			name: "negative proxy provider interval",
			mutate: func(store *Store) {
				store.Profiles[1].Overrides.ProxyProviders = map[string]ProxyProviderOptions{
					"sub": {HealthCheck: ProviderHealthCheck{Interval: intPointer(-1)}},
				}
			},
			scope: ScopeProfile,
			want:  "negative health-check interval",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := validTestStore()
			test.mutate(store)
			issues := Validate(store)
			if !issueWith(issues, test.scope, SeverityError, test.want) {
				t.Fatalf("missing error %q at %s in %+v", test.want, test.scope, issues)
			}
		})
	}
}

func TestValidateWarnings(t *testing.T) {
	store := validTestStore()
	store.Profiles[1].Selected = map[string]string{"Missing": "node"}
	store.Profiles[1].Overrides.DNS.Values["enable"] = true
	store.Dialers["custom1"]["node"] = "missing-provider-proxy"
	issues := Validate(store)
	for _, want := range []struct {
		scope Scope
		text  string
	}{
		{ScopeProfile, "unknown group"},
		{ScopeDNS, "has no key"},
		{ScopeDialer, "not a known group"},
	} {
		if !issueWith(issues, want.scope, SeverityWarning, want.text) {
			t.Fatalf("missing warning %q at %s in %+v", want.text, want.scope, issues)
		}
	}
}

func TestRepositoryValidateMissingSource(t *testing.T) {
	dir := t.TempDir()
	repo, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	mustUpdate(t, repo, func(store *Store) error {
		store.Profiles = append(store.Profiles, Profile{
			ID:        "missing",
			Label:     "Missing",
			Type:      ProfileTypeFile,
			Path:      "profiles/missing.yaml",
			Overrides: EmptyOverrides(),
		})
		return nil
	})
	issues, err := repo.Validate()
	if err != nil {
		t.Fatal(err)
	}
	if !issueWith(issues, ScopeProfile, SeverityError, "is missing") {
		t.Fatalf("issues = %+v", issues)
	}
}

func TestValidateRejectsUnreferenceableCustomEntries(t *testing.T) {
	store := validTestStore()
	store.Rules["custom1"] = []Rule{{ID: "r-set", Raw: "RULE-SET,missing,Proxy"}}
	if issues := Validate(store); !issueWith(issues, ScopeRule, SeverityError, "unknown provider") {
		t.Fatalf("missing provider was accepted: %+v", issues)
	}

	store = validTestStore()
	definition := store.Groups["custom1"][0].Definition
	definition["use"] = []any{"provider"}
	if issues := Validate(store); !issueWith(issues, ScopeGroup, SeverityError, "unknown proxy provider") {
		t.Fatalf("group use was accepted: %+v", issues)
	}

	store = validTestStore()
	store.RuleProviders[0].Behavior = ""
	if issues := Validate(store); !issueWith(issues, ScopeProvider, SeverityError, "behavior is empty") {
		t.Fatalf("empty provider behavior was accepted: %+v", issues)
	}
}
