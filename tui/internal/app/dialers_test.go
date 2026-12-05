package app

import (
	"strings"
	"testing"

	"core"
)

func TestCustomProfileDialers(t *testing.T) {
	application := newTestApplication(t)
	profile, err := application.CreateCustomProfile("dialers")
	if err != nil {
		t.Fatal(err)
	}
	document := `proxies:
  - {name: a, type: direct}
  - {name: b, type: direct}
proxy-groups:
  - {name: Proxy, type: select, proxies: [a, b]}
rules:
  - MATCH,Proxy
`
	if err := application.ApplyCustomProfileDocument(profile.Name, []byte(document)); err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileDialer(profile.Name, "a", "b"); err != nil {
		t.Fatal(err)
	}
	dialers, err := application.ProfileDialers(profile.Name)
	if err != nil {
		t.Fatal(err)
	}
	if dialers["a"] != "b" {
		t.Fatalf("dialers = %+v", dialers)
	}
	rendered, err := application.CustomProfileDocument(profile.Name)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rendered), "dialers:") || !strings.Contains(string(rendered), "a: b") {
		t.Fatalf("document has no dialer:\n%s", rendered)
	}
	if err := application.SetProfileDialer(profile.Name, "b", "a"); err == nil || !strings.Contains(err.Error(), "loop") {
		t.Fatalf("dialer loop error = %v", err)
	}
	loopDocument := document + "dialers:\n  a: b\n  b: a\n"
	if err := application.ApplyCustomProfileDocument(profile.Name, []byte(loopDocument)); err == nil || !strings.Contains(err.Error(), "loop") {
		t.Fatalf("document dialer loop error = %v", err)
	}
	if err := application.UnsetProfileDialer(profile.Name, "a"); err != nil {
		t.Fatal(err)
	}
	dialers, err = application.ProfileDialers(profile.Name)
	if err != nil || len(dialers) != 0 {
		t.Fatalf("dialers after unset = %+v, %v", dialers, err)
	}
}

func TestCustomProfileProxyValidation(t *testing.T) {
	application := newTestApplication(t)
	profile, err := application.CreateCustomProfile("validated")
	if err != nil {
		t.Fatal(err)
	}
	document := `proxies:
  - {name: bad, type: ss, server: example.com, port: 8388, cipher: nope, password: secret}
proxy-groups:
  - {name: Proxy, type: select, proxies: [bad]}
rules:
  - MATCH,Proxy
`
	application.validateProxies = func(proxies []map[string]any) ([]core.ValidationIssue, error) {
		return []core.ValidationIssue{{Index: 0, Message: "unsupported cipher"}}, nil
	}
	err = application.ApplyCustomProfileDocument(profile.Name, []byte(document))
	if err == nil || !strings.Contains(err.Error(), "bad: unsupported cipher") {
		t.Fatalf("validation error = %v", err)
	}
	application.validateProxies = func([]map[string]any) ([]core.ValidationIssue, error) {
		return nil, nil
	}
	if err := application.ApplyCustomProfileDocument(profile.Name, []byte(document)); err != nil {
		t.Fatal(err)
	}
}
