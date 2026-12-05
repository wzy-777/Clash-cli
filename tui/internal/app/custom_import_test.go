package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const importConfig = `proxies:
  - {name: node, type: direct}
proxy-groups:
  - {name: Proxy, type: select, proxies: [node], use: [airport, localfile]}
rules:
  - RULE-SET,ads,REJECT
  - DOMAIN-SUFFIX,example.com,Proxy
  - RULE-SET,local,REJECT
  - SUB-RULE,(NETWORK,TCP),sub
  - MATCH,Proxy
proxy-providers:
  airport:
    type: http
    url: https://example.com/airport
    interval: 3600
  localfile:
    type: file
    path: ./local.yaml
rule-providers:
  ads:
    type: http
    url: https://example.com/ads.yaml
    behavior: domain
    format: yaml
  local:
    type: file
    path: ./local-rule.yaml
dns:
  enable: true
  enhanced-mode: fake-ip
`

func writeImportConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "full.yaml")
	if err := os.WriteFile(path, []byte(importConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestImportCustomProfile(t *testing.T) {
	application := newTestApplication(t)
	source := writeImportConfig(t)
	result, err := application.ImportCustomProfile(source, "Imported", false)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Profile.Custom || result.Profile.Name != "Imported" {
		t.Fatalf("profile = %+v", result.Profile)
	}
	warnings := strings.Join(result.Warnings, "\n")
	if !strings.Contains(warnings, "SUB-RULE") || !strings.Contains(warnings, "localfile") || !strings.Contains(warnings, "local") {
		t.Fatalf("warnings = %v", result.Warnings)
	}
	document, err := application.CustomProfileDocument(result.Profile.Name)
	if err != nil {
		t.Fatal(err)
	}
	rendered := string(document)
	for _, want := range []string{
		"name: node", "name: Proxy", "RULE-SET,ads,REJECT",
		"DOMAIN-SUFFIX,example.com,Proxy", "MATCH,Proxy",
		"label: airport", "label: ads", "enable: true",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("document is missing %q:\n%s", want, rendered)
		}
	}
	for _, unwanted := range []string{"SUB-RULE", "localfile", "RULE-SET,local"} {
		if strings.Contains(rendered, unwanted) {
			t.Fatalf("document kept %q:\n%s", unwanted, rendered)
		}
	}
	overrides, err := application.ProfileOverrides(result.Profile.Name)
	if err != nil {
		t.Fatal(err)
	}
	if enabled, _ := overrides.DNS.Values["enable"].(bool); !enabled {
		t.Fatalf("dns override = %+v", overrides.DNS)
	}

	if _, err := application.ImportCustomProfile(source, "Imported", false); err == nil {
		t.Fatal("import without replace overwrote an existing profile")
	}
	replaced, err := application.ImportCustomProfile(source, "Imported", true)
	if err != nil {
		t.Fatal(err)
	}
	if replaced.Profile.ID != result.Profile.ID {
		t.Fatalf("replace created a new profile: %s -> %s", result.Profile.ID, replaced.Profile.ID)
	}
}

func TestImportCustomProfileDerivesUniqueLabel(t *testing.T) {
	application := newTestApplication(t)
	source := writeImportConfig(t)
	first, err := application.ImportCustomProfile(source, "", false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := application.ImportCustomProfile(source, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if first.Profile.Name == second.Profile.Name {
		t.Fatalf("derived labels collide: %q", first.Profile.Name)
	}
}

func TestImportCustomProfileKeepsDialerOnReusedProxy(t *testing.T) {
	application := newTestApplication(t)
	existing, err := application.CreateCustomProfile("existing")
	if err != nil {
		t.Fatal(err)
	}
	base := `proxies:
  - {name: node, type: direct}
proxy-groups:
  - {name: Existing, type: select, proxies: [node]}
rules:
  - MATCH,Existing
`
	if err := application.ApplyCustomProfileDocument(existing.Name, []byte(base)); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "dialers.yaml")
	config := `proxies:
  - {name: node, type: direct, dialer-proxy: relay}
  - {name: relay, type: direct}
proxy-groups:
  - {name: Proxy, type: select, proxies: [node, relay]}
rules:
  - MATCH,Proxy
`
	if err := os.WriteFile(source, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := application.ImportCustomProfile(source, "Imported", false)
	if err != nil {
		t.Fatal(err)
	}
	document, err := application.CustomProfileDocument(result.Profile.Name)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(document), "dialers:") || !strings.Contains(string(document), "node: relay") {
		t.Fatalf("reused proxy lost its dialer:\n%s", document)
	}
}

func TestPreviewProfileRuntimeDoesNotWriteConfig(t *testing.T) {
	application := newTestApplication(t)
	profile := importTestProfile(t, application, "preview")
	if _, err := application.AddAddedRule("DOMAIN-SUFFIX,ads.test,REJECT"); err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileMatchTarget(profile.Name, "Proxy"); err != nil {
		t.Fatal(err)
	}
	preview, err := application.PreviewProfileRuntime(profile.Name)
	if err != nil {
		t.Fatal(err)
	}
	yamlText := string(preview.YAML)
	for _, want := range []string{
		fmt.Sprintf("mixed-port: %d", defaultSettings().MixedPort),
		"mode: rule",
		"DOMAIN-SUFFIX,ads.test,REJECT",
	} {
		if !strings.Contains(yamlText, want) {
			t.Fatalf("preview is missing %q:\n%s", want, yamlText)
		}
	}
	if _, err := os.Stat(filepath.Join(application.DataDir, "config.yaml")); !os.IsNotExist(err) {
		t.Fatalf("preview wrote config.yaml: %v", err)
	}
	if application.GetSettings().ActiveProfile != "" {
		t.Fatalf("preview changed the active profile: %q", application.GetSettings().ActiveProfile)
	}
	if err := application.SetProfileExtend(profile.Name, "script"); err != nil {
		t.Fatal(err)
	}
	preview, err = application.PreviewProfileRuntime(profile.Name)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, issue := range preview.Issues {
		if issue.Section == "extend" {
			found = true
		}
	}
	if !found {
		t.Fatalf("preview issues = %+v", preview.Issues)
	}
}
