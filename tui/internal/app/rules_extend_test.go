package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
)

func runtimeRules(t *testing.T, application *App, profile Profile) []string {
	t.Helper()
	result, err := application.profileRuntimeResult(profile, filepath.Join(application.DataDir, "config.yaml"), defaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Rules   []string         `yaml:"rules"`
		Proxies []map[string]any `yaml:"proxies"`
		Groups  []map[string]any `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal(result.YAML, &document); err != nil {
		t.Fatal(err)
	}
	return document.Rules
}

func TestAddedRuleCRUDAndOrder(t *testing.T) {
	application := newTestApplication(t)
	first, err := application.AddAddedRule("DOMAIN-SUFFIX,ads.test,REJECT")
	if err != nil {
		t.Fatal(err)
	}
	second, err := application.AddAddedRule("DOMAIN-SUFFIX,api.test,REJECT")
	if err != nil {
		t.Fatal(err)
	}
	third, err := application.AddAddedRule("DST-PORT,853,REJECT")
	if err != nil {
		t.Fatal(err)
	}
	rules, err := application.AddedRules()
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 3 || rules[0].ID != first.ID || rules[2].ID != third.ID {
		t.Fatalf("added rules = %+v", rules)
	}
	if err := application.UpdateAddedRule(second.ID, "DOMAIN-SUFFIX,api.test,DIRECT"); err != nil {
		t.Fatal(err)
	}
	if err := application.MoveAddedRule(2, 0); err != nil {
		t.Fatal(err)
	}
	rules, err = application.AddedRules()
	if err != nil {
		t.Fatal(err)
	}
	if rules[0].ID != third.ID || rules[1].ID != first.ID || rules[2].ID != second.ID {
		t.Fatalf("reordered rules = %+v", rules)
	}
	if rules[2].Raw != "DOMAIN-SUFFIX,api.test,DIRECT" {
		t.Fatalf("edited rule = %q", rules[2].Raw)
	}
	if err := application.DeleteAddedRule("2"); err != nil {
		t.Fatal(err)
	}
	rules, err = application.AddedRules()
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 2 || rules[0].ID != third.ID || rules[1].ID != second.ID {
		t.Fatalf("rules after delete = %+v", rules)
	}
	if _, err := application.AddAddedRule("UNKNOWN,payload,DIRECT"); err == nil {
		t.Fatal("unknown rule action was accepted")
	}
}

func TestExtensionInjectsAddedRulesAndMatchTarget(t *testing.T) {
	application := newTestApplication(t)
	source := filepath.Join(t.TempDir(), "base.yaml")
	document := `proxies:
  - {name: node, type: direct}
proxy-groups:
  - {name: Proxy, type: select, proxies: [node]}
rules:
  - DOMAIN-SUFFIX,base.test,DIRECT
  - MATCH,DIRECT
`
	if err := os.WriteFile(source, []byte(document), 0o600); err != nil {
		t.Fatal(err)
	}
	profile, err := application.ImportProfile(source)
	if err != nil {
		t.Fatal(err)
	}
	ads, err := application.AddAddedRule("DOMAIN-SUFFIX,ads.test,REJECT")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.AddAddedRule("MATCH,MATCH"); err != nil {
		t.Fatal(err)
	}
	rules := runtimeRules(t, application, profile)
	if len(rules) != 4 || rules[0] != "DOMAIN-SUFFIX,ads.test,REJECT" || rules[1] != "MATCH,DIRECT" {
		t.Fatalf("default standard extension did not inject added rules: %+v", rules)
	}
	if err := application.SetProfileMatchTarget(profile.Name, "Proxy"); err != nil {
		t.Fatal(err)
	}
	rules = runtimeRules(t, application, profile)
	want := []string{
		"DOMAIN-SUFFIX,ads.test,REJECT",
		"MATCH,Proxy",
		"DOMAIN-SUFFIX,base.test,DIRECT",
		"MATCH,DIRECT",
	}
	if len(rules) != len(want) {
		t.Fatalf("rules = %+v", rules)
	}
	for index := range want {
		if rules[index] != want[index] {
			t.Fatalf("rule %d = %q, want %q", index, rules[index], want[index])
		}
	}
	if err := application.SetProfileRuleDisabled(profile.Name, ads.ID, true); err != nil {
		t.Fatal(err)
	}
	rules = runtimeRules(t, application, profile)
	if len(rules) != 3 || strings.Contains(strings.Join(rules, "\n"), "ads.test") {
		t.Fatalf("disabled rule was injected: %+v", rules)
	}
	if err := application.SetProfileMatchTarget(profile.Name, "-"); err != nil {
		t.Fatal(err)
	}
	rules = runtimeRules(t, application, profile)
	if len(rules) != 3 || rules[0] != "MATCH,DIRECT" {
		t.Fatalf("profile match target fallback = %+v", rules)
	}
	info, err := application.ProfileExtension(profile.Name)
	if err != nil {
		t.Fatal(err)
	}
	if info.ExtendType != catalog.ExtendTypeStandard || info.MatchTarget != "" || len(info.DisabledRuleIDs) != 1 {
		t.Fatalf("extension info = %+v", info)
	}
}

func TestScriptExtensionWithoutScriptFallsBackToStandard(t *testing.T) {
	application := newTestApplication(t)
	profile := importTestProfile(t, application, "base")
	if _, err := application.AddAddedRule("DOMAIN-SUFFIX,ads.test,REJECT"); err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileExtend(profile.Name, catalog.ExtendTypeScript); err != nil {
		t.Fatal(err)
	}
	result, err := application.profileRuntimeResult(profile, filepath.Join(application.DataDir, "config.yaml"), defaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(result.YAML), "ads.test") {
		t.Fatalf("fallback script profile dropped added rules:\n%s", result.YAML)
	}
	found := false
	for _, issue := range result.Issues {
		if issue.Section == "extend" && strings.Contains(issue.Message, "no script is chosen") {
			found = true
		}
	}
	if !found {
		t.Fatalf("script warning is missing: %+v", result.Issues)
	}
}
