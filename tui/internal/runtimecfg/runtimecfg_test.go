package runtimecfg

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
)

func buildOK(t *testing.T, input Input) Result {
	t.Helper()
	result, err := Build(input)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	return result
}

func decodeDocument(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var document map[string]any
	if err := yaml.Unmarshal(data, &document); err != nil {
		t.Fatalf("decode runtime config: %v", err)
	}
	return document
}

func valueOf[T any](t *testing.T, mapping map[string]any, key string) T {
	t.Helper()
	raw, ok := mapping[key]
	if !ok {
		t.Fatalf("missing key %q", key)
	}
	typed, ok := raw.(T)
	if !ok {
		t.Fatalf("key %q has type %T", key, raw)
	}
	return typed
}

func stringList(t *testing.T, mapping map[string]any, key string) []string {
	t.Helper()
	raw := valueOf[[]any](t, mapping, key)
	result := make([]string, 0, len(raw))
	for _, item := range raw {
		text, ok := item.(string)
		if !ok {
			t.Fatalf("key %q contains %T", key, item)
		}
		result = append(result, text)
	}
	return result
}

func inputFor(profile string) Input {
	return Input{
		Profile:            []byte(profile),
		MixedPort:          17890,
		AllowLan:           true,
		Mode:               "global",
		LogLevel:           "debug",
		IPv6:               true,
		Tun:                true,
		TunStack:           "mixed",
		Device:             "ClashCLI",
		TestURL:            "https://example.com/generate_204",
		DelayTimeout:       5000,
		UnifiedDelay:       true,
		TCPConcurrent:      true,
		GeodataLoader:      "memconservative",
		GlobalUA:           "clash-cli/0.1",
		InterfaceNameMode:  "clear",
		BypassPrivateRoute: true,
		KeepAliveIdle:      15,
		KeepAliveInterval:  30,
	}
}

const minimalProfile = `proxies:
  - name: node
    type: direct
proxy-groups:
  - name: group
    type: select
    proxies: [node]
rules:
  - MATCH,group
`

func TestBuildMinimalGolden(t *testing.T) {
	result := buildOK(t, inputFor(minimalProfile))
	const want = `allow-lan: true
authentication: []
disable-keep-alive: false
dns:
    enable: true
    enhanced-mode: fake-ip
    nameserver:
        - https://doh.pub/dns-query
        - https://dns.alidns.com/dns-query
external-controller: ""
external-ui: ""
external-ui-name: ""
external-ui-url: ""
geodata-loader: memconservative
global-ua: clash-cli/0.1
interface-name: ""
ipv6: true
keep-alive-idle: 15
keep-alive-interval: 30
log-level: debug
mixed-port: 17890
mode: global
port: 0
proxies:
    - name: node
      type: direct
proxy-groups:
    - name: group
      proxies:
        - node
      type: select
redir-port: 0
routing-mark: 0
rules:
    - MATCH,group
secret: ""
skip-auth-prefixes: []
socks-port: 0
tcp-concurrent: true
tproxy-port: 0
tun:
    auto-detect-interface: true
    auto-route: true
    device: ClashCLI
    dns-hijack:
        - any:53
    enable: true
    route-exclude-address:
        - 0.0.0.0/8
        - 10.0.0.0/8
        - 127.0.0.0/8
        - 169.254.0.0/16
        - 172.16.0.0/12
        - 192.168.0.0/16
        - 224.0.0.0/4
        - 255.255.255.255/32
        - fc00::/7
        - fe80::/10
        - ff00::/8
    stack: mixed
unified-delay: true
`
	if string(result.YAML) != want {
		t.Fatalf("runtime config mismatch:\n--- got ---\n%s--- want ---\n%s", result.YAML, want)
	}
	wantCounts := Counts{Proxies: 1, ProxyGroups: 1, Rules: 1}
	if result.Counts != wantCounts {
		t.Fatalf("Counts = %+v, want %+v", result.Counts, wantCounts)
	}
	sum := md5.Sum(result.YAML)
	if result.MD5 != hex.EncodeToString(sum[:]) {
		t.Fatalf("MD5 = %q, want the document's md5", result.MD5)
	}
	if len(result.Issues) != 0 {
		t.Fatalf("Issues = %+v, want none", result.Issues)
	}
}

func TestBuildKeepsTunAndDNSDetails(t *testing.T) {
	const profile = `tun:
  enable: false
  mtu: 9000
  stack: system
  strict-route: true
  route-address: [0.0.0.0/1]
  dns-hijack: [tcp://any:53]
dns:
  enable: true
  listen: 0.0.0.0:53
  nameserver:
    - https://doh.pub/dns-query
`
	result := buildOK(t, inputFor(profile))
	document := decodeDocument(t, result.YAML)

	tun := valueOf[map[string]any](t, document, "tun")
	if enabled := valueOf[bool](t, tun, "enable"); !enabled {
		t.Fatal("tun.enable was not forced")
	}
	if device := valueOf[string](t, tun, "device"); device != "ClashCLI" {
		t.Fatalf("tun.device = %q", device)
	}
	if stack := valueOf[string](t, tun, "stack"); stack != "mixed" {
		t.Fatalf("tun.stack = %q", stack)
	}
	if !valueOf[bool](t, tun, "auto-route") || !valueOf[bool](t, tun, "auto-detect-interface") {
		t.Fatal("tun routing flags were not forced")
	}
	if hijack := stringList(t, tun, "dns-hijack"); !reflect.DeepEqual(hijack, []string{"any:53"}) {
		t.Fatalf("tun.dns-hijack = %v", hijack)
	}
	if mtu := valueOf[int](t, tun, "mtu"); mtu != 9000 {
		t.Fatalf("tun.mtu = %d", mtu)
	}
	if strict := valueOf[bool](t, tun, "strict-route"); !strict {
		t.Fatal("tun.strict-route was lost")
	}
	if routes := stringList(t, tun, "route-address"); !reflect.DeepEqual(routes, []string{"0.0.0.0/1"}) {
		t.Fatalf("tun.route-address = %v", routes)
	}

	dns := valueOf[map[string]any](t, document, "dns")
	if listen := valueOf[string](t, dns, "listen"); listen != "" {
		t.Fatalf("dns.listen = %q, want empty", listen)
	}
	if !valueOf[bool](t, dns, "enable") {
		t.Fatal("dns.enable was lost")
	}
	if nameservers := stringList(t, dns, "nameserver"); !reflect.DeepEqual(nameservers, []string{"https://doh.pub/dns-query"}) {
		t.Fatalf("dns.nameserver = %v", nameservers)
	}
	if len(result.Issues) != 1 || result.Issues[0].Section != "dns.listen" {
		t.Fatalf("Issues = %+v, want one dns.listen warning", result.Issues)
	}
}

const dangerousProfile = `listeners:
  - name: open
tunnels:
  - tcp: 8080
ss-config: ss.json
vmess-config: vmess.json
tuic-server:
  enable: true
  listen: 0.0.0.0:443
iptables:
  enable: true
  inbound-interface: eth0
dns:
  enable: true
  listen: 0.0.0.0:53
external-controller: 0.0.0.0:9090
external-controller-tls: 0.0.0.0:9443
external-controller-unix: /tmp/clash.sock
external-controller-pipe: clash-pipe
external-ui: ui
external-ui-url: https://example.com/ui.zip
external-ui-name: metacubexd
secret: hunter2
authentication:
  - user:pass
skip-auth-prefixes:
  - 127.0.0.1/32
`

func TestBuildDeniesDangerousSections(t *testing.T) {
	result := buildOK(t, inputFor(dangerousProfile))
	document := decodeDocument(t, result.YAML)

	if listeners := valueOf[[]any](t, document, "listeners"); len(listeners) != 0 {
		t.Fatalf("listeners = %v", listeners)
	}
	if tunnels := valueOf[[]any](t, document, "tunnels"); len(tunnels) != 0 {
		t.Fatalf("tunnels = %v", tunnels)
	}
	for _, key := range []string{
		"ss-config", "vmess-config", "external-controller", "external-controller-tls",
		"external-controller-unix", "external-controller-pipe", "external-ui",
		"external-ui-url", "external-ui-name", "secret",
	} {
		if text := valueOf[string](t, document, key); text != "" {
			t.Fatalf("%s = %q, want empty", key, text)
		}
	}
	tuic := valueOf[map[string]any](t, document, "tuic-server")
	if valueOf[bool](t, tuic, "enable") {
		t.Fatal("tuic-server.enable was not disabled")
	}
	iptables := valueOf[map[string]any](t, document, "iptables")
	if valueOf[bool](t, iptables, "enable") {
		t.Fatal("iptables.enable was not disabled")
	}
	dns := valueOf[map[string]any](t, document, "dns")
	if listen := valueOf[string](t, dns, "listen"); listen != "" {
		t.Fatalf("dns.listen = %q", listen)
	}
	if authentication := valueOf[[]any](t, document, "authentication"); len(authentication) != 0 {
		t.Fatalf("authentication = %v", authentication)
	}
	if prefixes := valueOf[[]any](t, document, "skip-auth-prefixes"); len(prefixes) != 0 {
		t.Fatalf("skip-auth-prefixes = %v", prefixes)
	}

	wantSections := map[string]bool{
		"listeners": true, "tunnels": true, "ss-config": true, "vmess-config": true,
		"tuic-server": true, "iptables": true, "dns.listen": true,
		"external-controller": true, "external-controller-tls": true,
		"external-controller-unix": true, "external-controller-pipe": true,
		"external-ui": true, "external-ui-url": true, "external-ui-name": true, "secret": true,
		"authentication": true, "skip-auth-prefixes": true,
	}
	if len(result.Issues) != len(wantSections) {
		t.Fatalf("Issues = %+v, want %d warnings", result.Issues, len(wantSections))
	}
	gotSections := make(map[string]bool, len(result.Issues))
	for _, issue := range result.Issues {
		if issue.Severity != SeverityWarning {
			t.Fatalf("issue %+v is not a warning", issue)
		}
		if issue.Message == "" {
			t.Fatalf("issue %+v has no message", issue)
		}
		gotSections[issue.Section] = true
	}
	if !reflect.DeepEqual(gotSections, wantSections) {
		t.Fatalf("issue sections = %v, want %v", gotSections, wantSections)
	}
}

func TestBuildUsesAppOwnedDashboardDirectory(t *testing.T) {
	input := inputFor(`external-ui: /tmp/profile-ui
external-ui-url: https://example.com/ui.zip
external-ui-name: profile-ui
`)
	input.ExternalUIDir = "/tmp/app-ui"
	result := buildOK(t, input)
	document := decodeDocument(t, result.YAML)

	if text := valueOf[string](t, document, "external-ui"); text != "/tmp/app-ui" {
		t.Fatalf("external-ui = %q, want the app directory", text)
	}
	for _, key := range []string{"external-ui-url", "external-ui-name"} {
		if text := valueOf[string](t, document, key); text != "" {
			t.Fatalf("%s = %q, want empty", key, text)
		}
	}
}

func TestBuildAllowsInboundsButKeepsHostChangesDisabled(t *testing.T) {
	input := inputFor(dangerousProfile)
	input.AllowProfileInbounds = true
	result := buildOK(t, input)
	document := decodeDocument(t, result.YAML)

	if listeners := valueOf[[]any](t, document, "listeners"); len(listeners) != 1 {
		t.Fatalf("listeners = %v", listeners)
	}
	if tunnels := valueOf[[]any](t, document, "tunnels"); len(tunnels) != 1 {
		t.Fatalf("tunnels = %v", tunnels)
	}
	if text := valueOf[string](t, document, "ss-config"); text != "ss.json" {
		t.Fatalf("ss-config = %q", text)
	}
	if text := valueOf[string](t, document, "vmess-config"); text != "vmess.json" {
		t.Fatalf("vmess-config = %q", text)
	}
	tuic := valueOf[map[string]any](t, document, "tuic-server")
	if !valueOf[bool](t, tuic, "enable") {
		t.Fatal("tuic-server.enable was changed")
	}
	iptables := valueOf[map[string]any](t, document, "iptables")
	if valueOf[bool](t, iptables, "enable") {
		t.Fatal("iptables.enable was kept")
	}
	dns := valueOf[map[string]any](t, document, "dns")
	if listen := valueOf[string](t, dns, "listen"); listen != "" {
		t.Fatalf("dns.listen = %q, want empty", listen)
	}
	for _, key := range []string{
		"external-controller", "external-controller-tls", "external-controller-unix",
		"external-controller-pipe", "external-ui", "external-ui-url", "external-ui-name", "secret",
	} {
		if text := valueOf[string](t, document, key); text != "" {
			t.Fatalf("%s = %q, want empty", key, text)
		}
	}
	if authentication := valueOf[[]any](t, document, "authentication"); len(authentication) != 0 {
		t.Fatalf("authentication = %v", authentication)
	}
	if prefixes := valueOf[[]any](t, document, "skip-auth-prefixes"); len(prefixes) != 0 {
		t.Fatalf("skip-auth-prefixes = %v", prefixes)
	}
	if len(result.Issues) == 0 {
		t.Fatal("host-changing sections produced no issues")
	}
}

func TestBuildForcedFields(t *testing.T) {
	input := Input{
		Profile:   []byte("tun:\n  mtu: 9000\n"),
		MixedPort: 12345,
		AllowLan:  false,
		Mode:      "direct",
		LogLevel:  "warning",
		IPv6:      false,
		Tun:       false,
		TunStack:  "system",
		Device:    "tun0",
	}
	result := buildOK(t, input)
	document := decodeDocument(t, result.YAML)

	want := map[string]any{
		"mixed-port":  12345,
		"port":        0,
		"socks-port":  0,
		"redir-port":  0,
		"tproxy-port": 0,
		"allow-lan":   false,
		"mode":        "direct",
		"log-level":   "warning",
		"ipv6":        false,
	}
	for key, wantValue := range want {
		if !reflect.DeepEqual(document[key], wantValue) {
			t.Fatalf("%s = %#v, want %#v", key, document[key], wantValue)
		}
	}
	tun := valueOf[map[string]any](t, document, "tun")
	checks := map[string]any{
		"enable": false, "device": "tun0", "stack": "system",
		"auto-route": true, "auto-detect-interface": true, "mtu": 9000,
	}
	for key, wantValue := range checks {
		if !reflect.DeepEqual(tun[key], wantValue) {
			t.Fatalf("tun.%s = %#v, want %#v", key, tun[key], wantValue)
		}
	}
	if hijack := stringList(t, tun, "dns-hijack"); !reflect.DeepEqual(hijack, []string{"any:53"}) {
		t.Fatalf("tun.dns-hijack = %v", hijack)
	}
}

func TestBuildFindProcessMode(t *testing.T) {
	input := inputFor(minimalProfile)
	input.FindProcessMode = "always"
	result := buildOK(t, input)
	document := decodeDocument(t, result.YAML)
	if got := valueOf[string](t, document, "find-process-mode"); got != "always" {
		t.Fatalf("find-process-mode = %q, want always", got)
	}

	input.FindProcessMode = ""
	document = decodeDocument(t, buildOK(t, input).YAML)
	if _, ok := document["find-process-mode"]; ok {
		t.Fatal("empty find-process-mode was written")
	}

	input.FindProcessMode = "sometimes"
	if _, err := Build(input); err == nil {
		t.Fatal("invalid find-process-mode was accepted")
	}
}

func TestBuildDefaultsTunStackAndDevice(t *testing.T) {
	input := inputFor(minimalProfile)
	input.TunStack = ""
	input.Device = ""
	result := buildOK(t, input)
	tun := valueOf[map[string]any](t, decodeDocument(t, result.YAML), "tun")
	if stack := valueOf[string](t, tun, "stack"); stack != DefaultTunStack {
		t.Fatalf("tun.stack = %q, want %q", stack, DefaultTunStack)
	}
	if device := valueOf[string](t, tun, "device"); device != DefaultDevice {
		t.Fatalf("tun.device = %q, want %q", device, DefaultDevice)
	}
}

func TestBuildDeterministicAndDoesNotMutateInput(t *testing.T) {
	input := inputFor(dangerousProfile + "experimental:\n  dialer-ip4p-convert: true\n  future: 1\n")
	original := append([]byte(nil), input.Profile...)

	first := buildOK(t, input)
	second := buildOK(t, input)
	if !bytes.Equal(first.YAML, second.YAML) {
		t.Fatalf("Build is not deterministic:\n--- first ---\n%s--- second ---\n%s", first.YAML, second.YAML)
	}
	if first.MD5 != second.MD5 {
		t.Fatalf("MD5 changed between builds: %q and %q", first.MD5, second.MD5)
	}
	if !bytes.Equal(input.Profile, original) {
		t.Fatal("Build mutated the input profile bytes")
	}
}

func TestBuildPreservesUnknownSections(t *testing.T) {
	const profile = `unknown-top:
  nested: [1, 2, 3]
  flag: true
experimental:
  dialer-ip4p-convert: true
  future-knob: keep-me
proxies:
  - name: node
    type: direct
    plugin-opts:
      mode: websocket
      future: keep
`
	result := buildOK(t, inputFor(profile))
	document := decodeDocument(t, result.YAML)

	unknown := valueOf[map[string]any](t, document, "unknown-top")
	wantUnknown := map[string]any{"nested": []any{1, 2, 3}, "flag": true}
	if !reflect.DeepEqual(unknown, wantUnknown) {
		t.Fatalf("unknown-top = %#v, want %#v", unknown, wantUnknown)
	}
	experimental := valueOf[map[string]any](t, document, "experimental")
	wantExperimental := map[string]any{"dialer-ip4p-convert": true, "future-knob": "keep-me"}
	if !reflect.DeepEqual(experimental, wantExperimental) {
		t.Fatalf("experimental = %#v, want %#v", experimental, wantExperimental)
	}
	proxies := valueOf[[]any](t, document, "proxies")
	proxy, ok := proxies[0].(map[string]any)
	if !ok {
		t.Fatalf("proxy has type %T", proxies[0])
	}
	plugin, ok := proxy["plugin-opts"].(map[string]any)
	if !ok {
		t.Fatalf("plugin-opts has type %T", proxy["plugin-opts"])
	}
	wantPlugin := map[string]any{"mode": "websocket", "future": "keep"}
	if !reflect.DeepEqual(plugin, wantPlugin) {
		t.Fatalf("plugin-opts = %#v, want %#v", plugin, wantPlugin)
	}
}

func TestBuildFromPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "profile.yaml")
	if err := os.WriteFile(path, []byte("rules:\n  - MATCH,DIRECT\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	input := inputFor("")
	input.Profile = nil
	input.ProfilePath = path
	result := buildOK(t, input)
	if result.Counts.Rules != 1 {
		t.Fatalf("Counts.Rules = %d, want 1", result.Counts.Rules)
	}

	input.ProfilePath = filepath.Join(dir, "missing.yaml")
	if _, err := Build(input); err == nil {
		t.Fatal("Build() accepted a missing profile path")
	}
}

func TestBuildRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Input)
	}{
		{"missing source", func(input *Input) { input.Profile = nil }},
		{"mixed port", func(input *Input) { input.MixedPort = 0 }},
		{"mode", func(input *Input) { input.Mode = "script" }},
		{"log level", func(input *Input) { input.LogLevel = "trace" }},
		{"tun stack", func(input *Input) { input.TunStack = "wireguard" }},
		{"test url", func(input *Input) { input.TestURL = "file:///tmp/probe" }},
		{"delay timeout", func(input *Input) { input.DelayTimeout = -1 }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := inputFor(minimalProfile)
			test.mutate(&input)
			if _, err := Build(input); err == nil {
				t.Fatalf("Build() accepted invalid %s", test.name)
			}
		})
	}
}

func TestBuildRejectsMalformedProfiles(t *testing.T) {
	tests := map[string]string{
		"broken yaml":       "proxies: [\n",
		"non-mapping root":  "- one\n- two\n",
		"non-string key":    "outer:\n  1: value\n",
		"non-string nested": "outer:\n  inner:\n    true: value\n",
	}
	for name, profile := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := Build(inputFor(profile)); err == nil {
				t.Fatalf("Build() accepted %s", name)
			}
		})
	}
}

func TestBuildConfinesProviderPaths(t *testing.T) {
	profile := `proxy-providers:
  local:
    type: file
    path: /home/user/.bashrc
  remote:
    type: http
    url: https://example.com/sub
    path: /tmp/outside
rule-providers:
  rules:
    type: http
    url: https://example.com/rules
    path: /home/user/.ssh/authorized_keys
`
	input := inputFor(profile)
	input.ProvidersDir = "/tmp/clash-cli-providers"
	result := buildOK(t, input)
	document := decodeDocument(t, result.YAML)
	proxies := valueOf[map[string]any](t, document, "proxy-providers")
	for name, raw := range proxies {
		provider := raw.(map[string]any)
		path := valueOf[string](t, provider, "path")
		if !strings.HasPrefix(path, "/tmp/clash-cli-providers/proxies/") {
			t.Fatalf("provider %s path = %q, want confined path", name, path)
		}
	}
	rules := valueOf[map[string]any](t, document, "rule-providers")
	rule := rules["rules"].(map[string]any)
	path := valueOf[string](t, rule, "path")
	if !strings.HasPrefix(path, "/tmp/clash-cli-providers/rules/") {
		t.Fatalf("rule provider path = %q, want confined path", path)
	}
}

func TestBuildRequiresProvidersDir(t *testing.T) {
	profile := `proxy-providers:
  remote:
    type: http
    url: https://example.com/sub
`
	if _, err := Build(inputFor(profile)); err == nil {
		t.Fatal("Build accepted providers without ProvidersDir")
	}
}

func TestBuildDisablesNTPWriteToSystem(t *testing.T) {
	profile := `ntp:
  enable: true
  write-to-system: true
`
	result := buildOK(t, inputFor(profile))
	document := decodeDocument(t, result.YAML)
	ntp := valueOf[map[string]any](t, document, "ntp")
	if valueOf[bool](t, ntp, "write-to-system") {
		t.Fatal("ntp.write-to-system was not disabled")
	}
	found := false
	for _, issue := range result.Issues {
		if issue.Section == "ntp.write-to-system" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no issue for ntp.write-to-system: %+v", result.Issues)
	}
}

func TestBuildMergesOverridesBeforeForcedFields(t *testing.T) {
	source := `dns:
  enable: false
  nameserver: [1.1.1.1]
  fallback-filter:
    geoip: false
ntp:
  enable: true
sniffer:
  enable: true
  sniff:
    http:
      ports: [80]
tun:
  enable: true
  mtu: 1500
  stack: system
`
	result, err := Build(Input{
		Profile:   []byte(source),
		MixedPort: 7890,
		Mode:      "rule",
		LogLevel:  "info",
		Tun:       true,
		TunStack:  "gvisor",
		Overrides: Overrides{
			DNS: map[string]any{
				"enable": true,
				"fallback-filter": map[string]any{
					"geoip-code": "CN",
				},
			},
			NTP: map[string]any{"write-to-system": true},
			Sniffer: map[string]any{
				"sniff": map[string]any{
					"http": map[string]any{"ports": []any{8080}},
				},
			},
			TUN: map[string]any{"mtu": 9000, "stack": "system"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		DNS struct {
			Enable         bool     `yaml:"enable"`
			Nameserver     []string `yaml:"nameserver"`
			FallbackFilter struct {
				GeoIP     bool   `yaml:"geoip"`
				GeoIPCode string `yaml:"geoip-code"`
			} `yaml:"fallback-filter"`
		} `yaml:"dns"`
		NTP struct {
			WriteToSystem bool `yaml:"write-to-system"`
		} `yaml:"ntp"`
		Sniffer struct {
			Sniff map[string]struct {
				Ports []int `yaml:"ports"`
			} `yaml:"sniff"`
		} `yaml:"sniffer"`
		TUN struct {
			MTU   int    `yaml:"mtu"`
			Stack string `yaml:"stack"`
		} `yaml:"tun"`
	}
	if err := yaml.Unmarshal(result.YAML, &document); err != nil {
		t.Fatal(err)
	}
	if !document.DNS.Enable || len(document.DNS.Nameserver) != 2 ||
		document.DNS.Nameserver[0] != "https://doh.pub/dns-query" ||
		document.DNS.FallbackFilter.GeoIPCode != "CN" {
		t.Fatalf("dns = %+v", document.DNS)
	}
	if document.NTP.WriteToSystem {
		t.Fatal("ntp.write-to-system was not neutralized")
	}
	ports := document.Sniffer.Sniff["HTTP"].Ports
	if len(ports) != 1 || ports[0] != 8080 {
		t.Fatalf("sniffer = %+v", document.Sniffer.Sniff)
	}
	if document.TUN.MTU != 9000 || document.TUN.Stack != "gvisor" {
		t.Fatalf("tun = %+v", document.TUN)
	}
}

func TestBuildAppliesProxyProviderOptions(t *testing.T) {
	source := `proxy-providers:
  airport:
    type: http
    url: https://example.com/sub
proxy-groups:
  - {name: Auto, type: url-test, use: [airport]}
rules:
  - MATCH,Auto
`
	interval := 600
	lazy := true
	udp := false
	result, err := Build(Input{
		Profile:      []byte(source),
		MixedPort:    7890,
		Mode:         "rule",
		LogLevel:     "info",
		ProvidersDir: filepath.Join(t.TempDir(), "providers"),
		ProxyProviderOptions: map[string]catalog.ProxyProviderOptions{
			"airport": {
				Filter:        "HK",
				ExcludeFilter: "expired",
				HealthCheck: catalog.ProviderHealthCheck{
					URL:      "https://example.com/204",
					Interval: &interval,
					Lazy:     &lazy,
				},
				Override: catalog.ProviderOverride{
					AdditionalPrefix: "airport-",
					UDP:              &udp,
				},
			},
			"missing": {Filter: "US"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Providers map[string]struct {
			Filter      string `yaml:"filter"`
			Exclude     string `yaml:"exclude-filter"`
			HealthCheck struct {
				Enable   bool   `yaml:"enable"`
				URL      string `yaml:"url"`
				Interval int    `yaml:"interval"`
				Lazy     bool   `yaml:"lazy"`
			} `yaml:"health-check"`
			Override struct {
				Prefix string `yaml:"additional-prefix"`
				UDP    bool   `yaml:"udp"`
			} `yaml:"override"`
		} `yaml:"proxy-providers"`
	}
	if err := yaml.Unmarshal(result.YAML, &document); err != nil {
		t.Fatal(err)
	}
	provider := document.Providers["airport"]
	if provider.Filter != "HK" || provider.Exclude != "expired" || provider.HealthCheck.URL != "https://example.com/204" ||
		provider.HealthCheck.Interval != 600 || !provider.HealthCheck.Lazy || provider.Override.Prefix != "airport-" || provider.Override.UDP {
		t.Fatalf("provider = %+v", provider)
	}
	found := false
	for _, issue := range result.Issues {
		if strings.Contains(issue.Message, "do not match") {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing-provider warning is absent: %+v", result.Issues)
	}
}
