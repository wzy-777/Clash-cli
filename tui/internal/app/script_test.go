package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/chen08209/flclash-tui/internal/catalog"
)

func TestScriptCRUDAndURLFetch(t *testing.T) {
	application := newTestApplication(t)
	created, err := application.AddScript(ScriptRequest{
		Label:   "marker",
		Content: `function main(config) { config.marker = 'yes'; return config }`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Label != "marker" || created.Order != 0 || created.Updated.IsZero() {
		t.Fatalf("created = %+v", created)
	}
	scripts, err := application.Scripts()
	if err != nil || len(scripts) != 1 || scripts[0].ID != created.ID {
		t.Fatalf("scripts = %+v, %v", scripts, err)
	}
	updated, err := application.UpdateScript(created.ID, ScriptRequest{Label: "renamed", Content: "function main(c) { return c }"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Label != "renamed" || !strings.Contains(updated.Content, "return c") {
		t.Fatalf("updated = %+v", updated)
	}
	if _, err := application.AddScript(ScriptRequest{Label: "renamed"}); err == nil {
		t.Fatal("duplicate label was accepted")
	}

	var payload atomic.Value
	payload.Store(`function main(config) { config.remote = true; return config }`)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = writer.Write([]byte(payload.Load().(string)))
	}))
	defer server.Close()
	remote, err := application.AddScript(ScriptRequest{Label: "remote", URL: server.URL + "/script.js"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(remote.Content, "config.remote = true") {
		t.Fatalf("remote content = %q", remote.Content)
	}
	if _, err := application.FetchScript(created.ID); err == nil || !strings.Contains(err.Error(), "no URL") {
		t.Fatalf("fetch without url error = %v", err)
	}
	payload.Store(`function main(c) { c.synced = true; return c }`)
	synced, err := application.FetchScript(remote.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(synced.Content, "c.synced = true") {
		t.Fatalf("synced content = %q", synced.Content)
	}
	server.Close()
	if _, err := application.FetchScript(remote.ID); err == nil {
		t.Fatal("failed fetch updated the script")
	}

	profile := importTestProfile(t, application, "base")
	if err := application.SetProfileScript(profile.Name, created.ID); err != nil {
		t.Fatal(err)
	}
	if err := application.DeleteScript(created.ID); err != nil {
		t.Fatal(err)
	}
	store, err := application.catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	if store.ScriptByID(created.ID) != nil {
		t.Fatal("script was not deleted")
	}
	if entry := store.ProfileByID(profile.ID); entry == nil || entry.ScriptID != "" {
		t.Fatalf("profile still selects the deleted script: %+v", entry)
	}
}

func TestScriptPipelineRunsBeforeAddedRulesAndOverrides(t *testing.T) {
	application := newTestApplication(t)
	source := filepath.Join(t.TempDir(), "base.yaml")
	document := `proxies:
  - {name: node, type: direct}
proxy-groups:
  - {name: Proxy, type: select, proxies: [node]}
rules:
  - MATCH,DIRECT
`
	if err := os.WriteFile(source, []byte(document), 0o600); err != nil {
		t.Fatal(err)
	}
	profile, err := application.ImportProfile(source)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.AddAddedRule("DOMAIN-SUFFIX,ads.test,REJECT"); err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileOverride(profile.Name, "dns", "nameserver", []any{"8.8.8.8"}); err != nil {
		t.Fatal(err)
	}
	selected, err := application.AddScript(ScriptRequest{
		Label: "pipeline",
		Content: `function main(config) {
  config['script-marker'] = 'yes';
  config.rules = ['DOMAIN-SUFFIX,script.test,DIRECT'].concat(config.rules || []);
  config.dns = {nameserver: ['1.1.1.1']};
  return config;
}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileScript(profile.Name, selected.ID); err != nil {
		t.Fatal(err)
	}
	result, err := application.profileRuntimeResult(profile, filepath.Join(application.DataDir, "config.yaml"), defaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	var runtime struct {
		Marker string   `yaml:"script-marker"`
		Rules  []string `yaml:"rules"`
		DNS    struct {
			Nameserver []string `yaml:"nameserver"`
		} `yaml:"dns"`
	}
	if err := yaml.Unmarshal(result.YAML, &runtime); err != nil {
		t.Fatal(err)
	}
	if runtime.Marker != "yes" {
		t.Fatalf("script transform was not applied:\n%s", result.YAML)
	}
	wantRules := []string{"DOMAIN-SUFFIX,ads.test,REJECT", "DOMAIN-SUFFIX,script.test,DIRECT", "MATCH,DIRECT"}
	if len(runtime.Rules) != len(wantRules) {
		t.Fatalf("rules = %+v", runtime.Rules)
	}
	for index := range wantRules {
		if runtime.Rules[index] != wantRules[index] {
			t.Fatalf("rule %d = %q, want %q", index, runtime.Rules[index], wantRules[index])
		}
	}
	if len(runtime.DNS.Nameserver) != 1 || runtime.DNS.Nameserver[0] != "8.8.8.8" {
		t.Fatalf("override did not win over the script: %+v", runtime.DNS.Nameserver)
	}

	preview, err := application.PreviewProfileRuntime(profile.Name)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(preview.YAML), "script-marker: \"yes\"") &&
		!strings.Contains(string(preview.YAML), "script-marker: yes") {
		t.Fatalf("preview lacks the script transform:\n%s", preview.YAML)
	}
}

func TestScriptExtensionErrorsAndEmptyFallback(t *testing.T) {
	application := newTestApplication(t)
	profile := importTestProfile(t, application, "base")
	if _, err := application.AddAddedRule("DOMAIN-SUFFIX,ads.test,REJECT"); err != nil {
		t.Fatal(err)
	}
	empty, err := application.AddScript(ScriptRequest{Label: "empty", Content: "  \n"})
	if err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileScript(profile.Name, empty.ID); err != nil {
		t.Fatal(err)
	}
	result, err := application.profileRuntimeResult(profile, filepath.Join(application.DataDir, "config.yaml"), defaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(result.YAML), "ads.test") {
		t.Fatalf("empty script dropped added rules:\n%s", result.YAML)
	}
	found := false
	for _, issue := range result.Issues {
		if issue.Section == "extend" && strings.Contains(issue.Message, "is empty") {
			found = true
		}
	}
	if !found {
		t.Fatalf("empty script warning is missing: %+v", result.Issues)
	}

	if _, err := application.catalog.Update(func(store *catalog.Store) error {
		store.ProfileByID(profile.ID).ScriptID = "missing"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	_, err = application.profileRuntimeResult(profile, filepath.Join(application.DataDir, "config.yaml"), defaultSettings())
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("missing script error = %v", err)
	}
	if _, err := application.catalog.Update(func(store *catalog.Store) error {
		store.ProfileByID(profile.ID).ScriptID = empty.ID
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	failing, err := application.AddScript(ScriptRequest{Label: "failing", Content: `function main() { throw new Error('nope') }`})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.catalog.Update(func(store *catalog.Store) error {
		store.ProfileByID(profile.ID).ScriptID = failing.ID
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	_, err = application.profileRuntimeResult(profile, filepath.Join(application.DataDir, "config.yaml"), defaultSettings())
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("script failure error = %v", err)
	}
}

func TestScriptLinksAndCustomProfiles(t *testing.T) {
	application := newTestApplication(t)
	script, err := application.AddScript(ScriptRequest{Label: "one", Content: "function main(c) { return c }"})
	if err != nil {
		t.Fatal(err)
	}
	custom, err := application.CreateCustomProfile("custom")
	if err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileScript(custom.Name, script.ID); err == nil {
		t.Fatal("custom profile accepted a script")
	}
	if err := application.DeleteScript("missing"); err == nil {
		t.Fatal("missing script was deleted")
	}
	if _, err := application.FetchScript("missing"); err == nil {
		t.Fatal("missing script was fetched")
	}
}
