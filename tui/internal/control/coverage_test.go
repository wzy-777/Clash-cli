package control

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"testing"
	"time"

	"core"

	"github.com/chen08209/flclash-tui/internal/app"
	"github.com/chen08209/flclash-tui/internal/catalog"
)

func TestDaemonHelloReportsProtocolAndMethods(t *testing.T) {
	client := startTestServer(t, NewFakeBackend())
	var hello HelloResult
	if err := client.Call(MethodDaemonHello, nil, &hello); err != nil {
		t.Fatal(err)
	}
	if hello.ProtocolVersion != ProtocolVersion {
		t.Fatalf("protocol version = %d, want %d", hello.ProtocolVersion, ProtocolVersion)
	}
	if len(hello.Methods) == 0 || !sort.StringsAreSorted(hello.Methods) {
		t.Fatalf("methods are empty or unsorted: %v", hello.Methods)
	}
	methods := map[string]bool{}
	for _, method := range hello.Methods {
		methods[method] = true
	}
	for _, method := range []string{
		MethodDNSClearCache,
		MethodProfilesProviderOptions,
		MethodProfilesOverrideSet,
		MethodProfilesSource,
		MethodWebDAVSettings,
		MethodBackupCreate,
		MethodLogsRecent,
	} {
		if !methods[method] {
			t.Fatalf("hello does not report %s: %v", method, hello.Methods)
		}
	}
}

func TestRemovedProtocolSurfaceIsNotImplemented(t *testing.T) {
	client := startTestServer(t, NewFakeBackend())
	for _, method := range []string{"app.restart", "proxy.testDelayGroup"} {
		err := client.Call(method, nil, nil)
		if !IsNotImplemented(err) {
			t.Fatalf("%s error = %v, want not_implemented", method, err)
		}
	}
}

func TestServerNewRPCsReachTheBackend(t *testing.T) {
	fake := NewFakeBackend()
	fake.SourceValue = []byte("proxies: []\n")
	fake.OverridesValue = catalog.ProfileOverrides{
		DNS: catalog.OverrideSection{Values: map[string]any{"enable": true}, Keys: []string{"enable"}},
	}
	fake.ProviderOptionsValue = map[string]catalog.ProxyProviderOptions{
		"airport": {Filter: "us"},
	}
	fake.WebDAVSettingsValue = app.WebDAVSettings{URL: "https://dav.example", Username: "alice"}
	client := startTestServer(t, fake)

	if err := client.Call(MethodDNSClearCache, nil, nil); err != nil {
		t.Fatal(err)
	}
	var source struct {
		Document string `json:"document"`
	}
	if err := client.Call(MethodProfilesSource, map[string]string{"name": "demo"}, &source); err != nil {
		t.Fatal(err)
	}
	if source.Document != "proxies: []\n" {
		t.Fatalf("source = %q", source.Document)
	}
	if err := client.Call(MethodProfilesSourceApply, map[string]string{
		"name":     "demo",
		"document": "proxies: []\n",
	}, nil); err != nil {
		t.Fatal(err)
	}
	var overrides catalog.ProfileOverrides
	if err := client.Call(MethodProfilesOverrides, map[string]string{"name": "demo"}, &overrides); err != nil {
		t.Fatal(err)
	}
	if enabled, _ := overrides.DNS.Values["enable"].(bool); !enabled {
		t.Fatalf("overrides = %+v", overrides)
	}
	if err := client.Call(MethodProfilesOverrideSet, map[string]any{
		"name": "demo", "section": "dns", "key": "enable", "value": true,
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.Call(MethodProfilesOverrideUnset, map[string]string{
		"name": "demo", "section": "dns", "key": "enable",
	}, nil); err != nil {
		t.Fatal(err)
	}
	var providerOptions map[string]catalog.ProxyProviderOptions
	if err := client.Call(MethodProfilesProviderOptions, map[string]string{"name": "demo"}, &providerOptions); err != nil {
		t.Fatal(err)
	}
	if providerOptions["airport"].Filter != "us" {
		t.Fatalf("provider options = %+v", providerOptions)
	}
	if err := client.Call(MethodProfilesProviderOptionSet, map[string]any{
		"name": "demo", "provider": "airport", "field": "health-check.interval", "value": 30,
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.Call(MethodProfilesProviderOptionUnset, map[string]string{
		"name": "demo", "provider": "airport", "field": "filter",
	}, nil); err != nil {
		t.Fatal(err)
	}
	var webdav app.WebDAVSettings
	if err := client.Call(MethodWebDAVSettings, nil, &webdav); err != nil {
		t.Fatal(err)
	}
	if webdav.Username != "alice" {
		t.Fatalf("webdav = %+v", webdav)
	}
	if err := client.Call(MethodWebDAVConfigure, app.WebDAVSettings{
		URL: "https://dav.example", Username: "alice", RemotePath: "backups",
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.Call(MethodWebDAVCheck, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.Call(MethodBackupCreate, map[string]string{"path": "/tmp/a.zip"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.Call(MethodBackupRestore, map[string]any{"path": "/tmp/a.zip", "yes": true}, nil); err != nil {
		t.Fatal(err)
	}
	var recent []json.RawMessage
	if err := client.Call(MethodLogsRecent, nil, &recent); err != nil {
		t.Fatal(err)
	}

	calls := map[string]Call{}
	for _, call := range fake.Calls() {
		calls[call.Method] = call
	}
	for _, method := range []string{
		"ClearDNSCache", "ProfileSource", "ApplyProfileSource", "ProfileOverrides",
		"SetProfileOverride", "UnsetProfileOverride", "ProfileProviderOptions",
		"SetProfileProviderOption", "UnsetProfileProviderOption", "WebDAVSettings",
		"SaveWebDAVSettings", "CheckWebDAV", "CreateBackup", "RestoreBackupWithOptions", "RecentLogs",
	} {
		if _, ok := calls[method]; !ok {
			t.Fatalf("backend call %q is missing", method)
		}
	}
	interval := calls["SetProfileProviderOption"]
	if interval.Args[3] != "30" {
		t.Fatalf("numeric provider option = %q, want 30", interval.Args[3])
	}
}

func TestRouteAndTrafficRPCsReachTheBackend(t *testing.T) {
	fake := NewFakeBackend()
	client := startTestServer(t, fake)
	for _, method := range []string{MethodTrafficReset, MethodNetworkChange} {
		if err := client.Call(method, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	var state core.RouteState
	if err := client.Call(MethodRouteWatch, map[string]any{"watch": true}, &state); err != nil {
		t.Fatal(err)
	}
	var check core.RouteCheck
	if err := client.Call(MethodRouteCheck, map[string]any{
		"routes": [][]core.RouteHit{{{Host: "example.com", Exit: "exit"}}},
	}, &check); err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, call := range fake.Calls() {
		found[call.Method] = true
	}
	for _, method := range []string{"ResetTraffic", "NetworkChanged", "WatchRoute", "CheckRoutes"} {
		if !found[method] {
			t.Fatalf("backend call %q is missing: %+v", method, fake.Calls())
		}
	}
}

func TestRestoreOptionsReachTheBackend(t *testing.T) {
	fake := NewFakeBackend()
	client := startTestServer(t, fake)
	if err := client.Call(MethodBackupRestore, map[string]any{
		"path":          "/tmp/a.zip",
		"yes":           true,
		"profiles_only": true,
		"strategy":      "override",
	}, nil); err != nil {
		t.Fatal(err)
	}
	calls := fake.Calls()
	if len(calls) != 1 || calls[0].Method != "RestoreBackupWithOptions" {
		t.Fatalf("calls = %+v", calls)
	}
	if calls[0].Args[1] != "true" || calls[0].Args[2] != "override" {
		t.Fatalf("restore options = %+v", calls[0].Args)
	}
	err := client.Call(MethodBackupRestore, map[string]any{
		"path":     "/tmp/a.zip",
		"yes":      true,
		"strategy": "replace",
	}, nil)
	var controlErr *Error
	if !errors.As(err, &controlErr) || controlErr.Code != CodeInvalidRequest {
		t.Fatalf("invalid strategy error = %v", err)
	}
}

func TestRulesAndExtendRPCsReachTheBackend(t *testing.T) {
	fake := NewFakeBackend()
	fake.PreviewValue = app.RuntimePreview{YAML: []byte("rules: []\n")}
	fake.ExtendValue = app.ProfileExtendInfo{ExtendType: catalog.ExtendTypeStandard}
	fake.AddedRuleValue = catalog.Rule{ID: "rule1", Raw: "MATCH,DIRECT"}
	fake.CustomImportValue = app.CustomImportResult{Profile: app.Profile{Name: "Imported", Custom: true}}
	client := startTestServer(t, fake)

	var preview app.RuntimePreview
	if err := client.Call(MethodProfilesPreview, map[string]string{"name": "demo"}, &preview); err != nil {
		t.Fatal(err)
	}
	if string(preview.YAML) != "rules: []\n" {
		t.Fatalf("preview = %+v", preview)
	}
	var info app.ProfileExtendInfo
	if err := client.Call(MethodProfilesExtend, map[string]string{"name": "demo"}, &info); err != nil {
		t.Fatal(err)
	}
	if info.ExtendType != catalog.ExtendTypeStandard {
		t.Fatalf("extend info = %+v", info)
	}
	if err := client.Call(MethodProfilesExtendSet, map[string]string{
		"name": "demo", "extend_type": "script",
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.Call(MethodProfilesMatchTarget, map[string]string{
		"name": "demo", "target": "Proxy",
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.Call(MethodProfilesRuleDisabled, map[string]any{
		"name": "demo", "rule_id": "rule1", "disabled": true,
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.Call(MethodProfilesDialerSet, map[string]string{
		"name": "demo", "proxy": "a", "target": "b",
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.Call(MethodProfilesDialerUnset, map[string]string{
		"name": "demo", "proxy": "a",
	}, nil); err != nil {
		t.Fatal(err)
	}
	var added []catalog.Rule
	if err := client.Call(MethodRulesAdded, nil, &added); err != nil {
		t.Fatal(err)
	}
	var rule catalog.Rule
	if err := client.Call(MethodRulesAdd, map[string]string{"raw": "MATCH,DIRECT"}, &rule); err != nil {
		t.Fatal(err)
	}
	if rule.ID != "rule1" {
		t.Fatalf("added rule = %+v", rule)
	}
	if err := client.Call(MethodRulesUpdate, map[string]string{
		"id": "rule1", "raw": "MATCH,Proxy",
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.Call(MethodRulesDelete, map[string]any{
		"id": "rule1", "yes": true,
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.Call(MethodRulesMove, map[string]int{"from": 0, "to": 1}, nil); err != nil {
		t.Fatal(err)
	}
	var imported app.CustomImportResult
	if err := client.Call(MethodProfilesImportCustom, map[string]any{
		"source": "/tmp/config.yaml", "label": "Imported", "replace": false,
	}, &imported); err != nil {
		t.Fatal(err)
	}
	if imported.Profile.Name != "Imported" {
		t.Fatalf("import result = %+v", imported)
	}

	calls := map[string]Call{}
	for _, call := range fake.Calls() {
		calls[call.Method] = call
	}
	for _, method := range []string{
		"PreviewProfileRuntime", "ProfileExtension", "SetProfileExtend",
		"SetProfileMatchTarget", "SetProfileRuleDisabled", "SetProfileDialer",
		"UnsetProfileDialer", "AddedRules", "AddAddedRule", "UpdateAddedRule",
		"DeleteAddedRule", "MoveAddedRule", "ImportCustomProfile",
	} {
		if _, ok := calls[method]; !ok {
			t.Fatalf("backend call %q is missing", method)
		}
	}
}

func TestRuleDeleteRequiresConfirmation(t *testing.T) {
	fake := NewFakeBackend()
	client := startTestServer(t, fake)
	err := client.Call(MethodRulesDelete, map[string]any{"id": "rule1"}, nil)
	var controlErr *Error
	if !errors.As(err, &controlErr) || controlErr.Code != CodeConfirmationRequired {
		t.Fatalf("error = %v", err)
	}
	if len(fake.Calls()) != 0 {
		t.Fatalf("delete without yes reached the backend: %+v", fake.Calls())
	}
}

func TestBackupRestoreRequiresConfirmation(t *testing.T) {
	fake := NewFakeBackend()
	client := startTestServer(t, fake)
	err := client.Call(MethodBackupRestore, map[string]string{"path": "/tmp/a.zip"}, nil)
	var controlErr *Error
	if !errors.As(err, &controlErr) || controlErr.Code != CodeConfirmationRequired {
		t.Fatalf("error = %v", err)
	}
	if len(fake.Calls()) != 0 {
		t.Fatalf("restore without yes reached the backend: %+v", fake.Calls())
	}
}

func TestProbeMethodsEnsureInspection(t *testing.T) {
	fake := NewFakeBackend()
	client := startTestServer(t, fake)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.CallContext(ctx, MethodProbeOutboundIP, map[string]any{}, nil); err != nil {
		t.Fatal(err)
	}
	calls := fake.Calls()
	if len(calls) < 2 || calls[0].Method != "EnsureInspection" {
		t.Fatalf("calls = %+v", calls)
	}
}

func TestExitCodeMapping(t *testing.T) {
	cases := []struct {
		err  error
		want int
	}{
		{nil, ExitSuccess},
		{errors.New("plain"), ExitFailure},
		{&Error{Code: CodeInvalidRequest}, ExitUsage},
		{&Error{Code: CodeConfirmationRequired}, ExitUsage},
		{&Error{Code: CodeTransportDisconnected}, ExitUnavailable},
		{&Error{Code: CodeTimeout}, ExitUnavailable},
		{&Error{Code: CodeNotImplemented}, ExitUnavailable},
		{&Error{Code: CodeBusy}, ExitConflict},
		{&Error{Code: CodeRequestFailed}, ExitFailure},
	}
	for _, test := range cases {
		if got := ExitCode(test.err); got != test.want {
			t.Fatalf("ExitCode(%v) = %d, want %d", test.err, got, test.want)
		}
	}
}

func TestScriptRPCsReachTheBackend(t *testing.T) {
	fake := NewFakeBackend()
	fake.ScriptsValue = []catalog.Script{{ID: "s1", Label: "one", Content: "main()"}}
	fake.ScriptValue = catalog.Script{ID: "s2", Label: "two", Content: "main()"}
	client := startTestServer(t, fake)

	var scripts []catalog.Script
	if err := client.Call(MethodScriptsList, nil, &scripts); err != nil {
		t.Fatal(err)
	}
	if len(scripts) != 1 || scripts[0].Label != "one" {
		t.Fatalf("scripts = %+v", scripts)
	}
	var added catalog.Script
	if err := client.Call(MethodScriptsAdd, map[string]string{
		"label": "two", "content": "main()", "url": "https://example.com/s.js",
	}, &added); err != nil {
		t.Fatal(err)
	}
	if added.ID != "s2" {
		t.Fatalf("added = %+v", added)
	}
	var updated catalog.Script
	if err := client.Call(MethodScriptsUpdate, map[string]string{
		"name": "two", "label": "third", "content": "main(c)", "url": "",
	}, &updated); err != nil {
		t.Fatal(err)
	}
	if updated.ID != "s2" {
		t.Fatalf("updated = %+v", updated)
	}
	if err := client.Call(MethodScriptsFetch, map[string]string{"name": "two"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.Call(MethodProfilesScriptSet, map[string]string{
		"name": "demo", "script": "s2",
	}, nil); err != nil {
		t.Fatal(err)
	}
	err := client.Call(MethodScriptsDelete, map[string]any{"name": "two"}, nil)
	var controlErr *Error
	if !errors.As(err, &controlErr) || controlErr.Code != CodeConfirmationRequired {
		t.Fatalf("delete without yes = %v", err)
	}
	if err := client.Call(MethodScriptsDelete, map[string]any{"name": "two", "yes": true}, nil); err != nil {
		t.Fatal(err)
	}

	calls := map[string]Call{}
	for _, call := range fake.Calls() {
		calls[call.Method] = call
	}
	for _, method := range []string{
		"Scripts", "AddScript", "UpdateScript", "FetchScript", "DeleteScript", "SetProfileScript",
	} {
		if _, ok := calls[method]; !ok {
			t.Fatalf("backend call %q is missing", method)
		}
	}
	if calls["AddScript"].Args[0] != "two" || calls["AddScript"].Args[2] != "https://example.com/s.js" {
		t.Fatalf("add args = %+v", calls["AddScript"].Args)
	}
	if calls["SetProfileScript"].Args[1] != "s2" {
		t.Fatalf("script selection args = %+v", calls["SetProfileScript"].Args)
	}
}

func TestDecodeValueNormalizesNumbers(t *testing.T) {
	value, err := decodeValue(json.RawMessage(`{"interval":30,"ratio":1.5,"nested":[1,true,"x"]}`))
	if err != nil {
		t.Fatal(err)
	}
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("value = %T", value)
	}
	if object["interval"] != 30 {
		t.Fatalf("interval = %#v", object["interval"])
	}
	if object["ratio"] != 1.5 {
		t.Fatalf("ratio = %#v", object["ratio"])
	}
	nested := object["nested"].([]any)
	if nested[0] != 1 || nested[1] != true || nested[2] != "x" {
		t.Fatalf("nested = %#v", nested)
	}
}
