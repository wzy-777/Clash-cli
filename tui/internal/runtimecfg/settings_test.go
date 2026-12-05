package runtimecfg

import (
	"reflect"
	"strings"
	"testing"
)

func TestBuildInjectsBaselineDNS(t *testing.T) {
	result := buildOK(t, Input{
		Profile:   []byte(minimalProfile),
		MixedPort: 7890,
		Mode:      "rule",
		LogLevel:  "info",
		TunStack:  "gvisor",
	})
	dns := valueOf[map[string]any](t, decodeDocument(t, result.YAML), "dns")
	if !valueOf[bool](t, dns, "enable") {
		t.Fatal("baseline DNS did not enable DNS")
	}
	if mode := valueOf[string](t, dns, "enhanced-mode"); mode != "fake-ip" {
		t.Fatalf("dns.enhanced-mode = %q, want fake-ip", mode)
	}
	want := []string{"https://doh.pub/dns-query", "https://dns.alidns.com/dns-query"}
	if nameservers := stringList(t, dns, "nameserver"); !reflect.DeepEqual(nameservers, want) {
		t.Fatalf("dns.nameserver = %v, want %v", nameservers, want)
	}
}

func TestBuildAppendsSystemDNS(t *testing.T) {
	input := inputFor(minimalProfile)
	input.AppendSystemDNS = true
	dns := valueOf[map[string]any](t, decodeDocument(t, buildOK(t, input).YAML), "dns")
	nameservers := stringList(t, dns, "nameserver")
	if len(nameservers) != 3 || nameservers[2] != "system://" {
		t.Fatalf("dns.nameserver = %v, want system:// appended", nameservers)
	}

	duplicate := inputFor("dns:\n  enable: true\n  nameserver: [1.1.1.1, 'system://']\n")
	duplicate.AppendSystemDNS = true
	dns = valueOf[map[string]any](t, decodeDocument(t, buildOK(t, duplicate).YAML), "dns")
	if nameservers := stringList(t, dns, "nameserver"); !reflect.DeepEqual(nameservers, []string{"1.1.1.1", "system://"}) {
		t.Fatalf("dns.nameserver = %v, want no duplicate system://", nameservers)
	}
}

func TestBuildAppliesInboundSettings(t *testing.T) {
	input := inputFor(`external-controller: 0.0.0.0:9999
secret: profile-secret
authentication:
  - profile:profile
skip-auth-prefixes:
  - 127.0.0.1/32
`)
	input.HTTPPort = 8080
	input.SocksPort = 1080
	input.RedirPort = 1081
	input.TProxyPort = 1082
	input.Authentication = []string{"user:pass"}
	input.ExternalController = true
	input.ExternalControllerAddress = "127.0.0.1:9090"
	input.ExternalControllerSecret = "controller-secret"

	document := decodeDocument(t, buildOK(t, input).YAML)
	if port := valueOf[int](t, document, "port"); port != 8080 {
		t.Fatalf("port = %d", port)
	}
	if port := valueOf[int](t, document, "socks-port"); port != 1080 {
		t.Fatalf("socks-port = %d", port)
	}
	if port := valueOf[int](t, document, "redir-port"); port != 1081 {
		t.Fatalf("redir-port = %d", port)
	}
	if port := valueOf[int](t, document, "tproxy-port"); port != 1082 {
		t.Fatalf("tproxy-port = %d", port)
	}
	if authentication := stringList(t, document, "authentication"); !reflect.DeepEqual(authentication, []string{"user:pass"}) {
		t.Fatalf("authentication = %v", authentication)
	}
	if prefixes := valueOf[[]any](t, document, "skip-auth-prefixes"); len(prefixes) != 0 {
		t.Fatalf("skip-auth-prefixes = %v, want empty", prefixes)
	}
	if address := valueOf[string](t, document, "external-controller"); address != "127.0.0.1:9090" {
		t.Fatalf("external-controller = %q", address)
	}
	if secret := valueOf[string](t, document, "secret"); secret != "controller-secret" {
		t.Fatalf("secret = %q", secret)
	}
}

func TestBuildLayersAppOverrides(t *testing.T) {
	profile := `dns:
  enable: false
  nameserver: [1.1.1.1]
tun:
  mtu: 1500
`
	input := inputFor(profile)
	input.AppDNS = map[string]any{
		"nameserver":        []any{"https://app.example/dns-query"},
		"nameserver-policy": map[string]any{"example.com": "1.1.1.1"},
	}
	input.AppTUN = map[string]any{"mtu": 9000, "udp-timeout": 60}
	document := decodeDocument(t, buildOK(t, input).YAML)

	dns := valueOf[map[string]any](t, document, "dns")
	if nameservers := stringList(t, dns, "nameserver"); !reflect.DeepEqual(nameservers, []string{"https://app.example/dns-query"}) {
		t.Fatalf("dns.nameserver = %v", nameservers)
	}
	if _, ok := dns["nameserver-policy"]; ok {
		t.Fatal("app DNS wrote a key outside the normal-profile set")
	}
	tun := valueOf[map[string]any](t, document, "tun")
	if mtu := valueOf[int](t, tun, "mtu"); mtu != 9000 {
		t.Fatalf("tun.mtu = %d, want the app-wide layer over the profile", mtu)
	}
	if timeout := valueOf[int](t, tun, "udp-timeout"); timeout != 60 {
		t.Fatalf("tun.udp-timeout = %d", timeout)
	}

	input.Overrides = Overrides{
		DNS: map[string]any{"nameserver": []any{"https://profile.example/dns-query"}},
		TUN: map[string]any{"mtu": 8000},
	}
	document = decodeDocument(t, buildOK(t, input).YAML)
	dns = valueOf[map[string]any](t, document, "dns")
	if nameservers := stringList(t, dns, "nameserver"); !reflect.DeepEqual(nameservers, []string{"https://profile.example/dns-query"}) {
		t.Fatalf("profile override nameserver = %v", nameservers)
	}
	tun = valueOf[map[string]any](t, document, "tun")
	if mtu := valueOf[int](t, tun, "mtu"); mtu != 8000 {
		t.Fatalf("tun.mtu = %d, want the profile override over the app-wide layer", mtu)
	}
}

func TestBuildCustomProfileIgnoresAppDNSAndKeepsOwnTUN(t *testing.T) {
	input := inputFor(`dns:
  enable: true
  nameserver: [1.1.1.1]
tun:
  mtu: 1500
`)
	input.Custom = true
	input.AppDNS = map[string]any{"nameserver": []any{"https://app.example/dns-query"}}
	input.AppTUN = map[string]any{"mtu": 9000, "udp-timeout": 60}
	input.Overrides = Overrides{DNS: map[string]any{
		"enable":     false,
		"nameserver": []any{"https://custom.example/dns-query"},
	}}
	document := decodeDocument(t, buildOK(t, input).YAML)

	dns := valueOf[map[string]any](t, document, "dns")
	if valueOf[bool](t, dns, "enable") {
		t.Fatal("custom DNS override did not turn DNS off")
	}
	if nameservers := stringList(t, dns, "nameserver"); !reflect.DeepEqual(nameservers, []string{"https://custom.example/dns-query"}) {
		t.Fatalf("dns.nameserver = %v", nameservers)
	}
	tun := valueOf[map[string]any](t, document, "tun")
	if mtu := valueOf[int](t, tun, "mtu"); mtu != 1500 {
		t.Fatalf("tun.mtu = %d, want the custom profile's own value", mtu)
	}
	if timeout := valueOf[int](t, tun, "udp-timeout"); timeout != 60 {
		t.Fatalf("tun.udp-timeout = %d, want the app-wide layer beneath", timeout)
	}
}

func TestBuildAppliesCoreAndNetworkSettings(t *testing.T) {
	input := inputFor(`hosts:
  example.com: 9.9.9.9
  other.test: 8.8.8.8
interface-name: wlan0
`)
	input.UnifiedDelay = false
	input.TCPConcurrent = true
	input.GeodataLoader = "standard"
	input.Hosts = map[string]string{"example.com": "1.2.3.4 5.6.7.8"}
	input.GlobalUA = "test-agent/1"
	input.InterfaceNameMode = "custom"
	input.InterfaceName = "eth0"
	input.KeepAliveIdle = 20
	input.KeepAliveInterval = 40
	input.DisableKeepAlive = true
	input.RoutingMark = 123
	document := decodeDocument(t, buildOK(t, input).YAML)

	if valueOf[bool](t, document, "unified-delay") {
		t.Fatal("unified-delay was not forced off")
	}
	if !valueOf[bool](t, document, "tcp-concurrent") {
		t.Fatal("tcp-concurrent was not forced on")
	}
	if loader := valueOf[string](t, document, "geodata-loader"); loader != "standard" {
		t.Fatalf("geodata-loader = %q", loader)
	}
	if agent := valueOf[string](t, document, "global-ua"); agent != "test-agent/1" {
		t.Fatalf("global-ua = %q", agent)
	}
	if name := valueOf[string](t, document, "interface-name"); name != "eth0" {
		t.Fatalf("interface-name = %q", name)
	}
	if idle := valueOf[int](t, document, "keep-alive-idle"); idle != 20 {
		t.Fatalf("keep-alive-idle = %d", idle)
	}
	if interval := valueOf[int](t, document, "keep-alive-interval"); interval != 40 {
		t.Fatalf("keep-alive-interval = %d", interval)
	}
	if !valueOf[bool](t, document, "disable-keep-alive") {
		t.Fatal("disable-keep-alive was not forced")
	}
	if mark := valueOf[int](t, document, "routing-mark"); mark != 123 {
		t.Fatalf("routing-mark = %d", mark)
	}
	hosts := valueOf[map[string]any](t, document, "hosts")
	if got := stringList(t, hosts, "example.com"); !reflect.DeepEqual(got, []string{"1.2.3.4", "5.6.7.8"}) {
		t.Fatalf("hosts.example.com = %v", got)
	}
	if got := valueOf[string](t, hosts, "other.test"); got != "8.8.8.8" {
		t.Fatalf("hosts.other.test = %q", got)
	}
	tun := valueOf[map[string]any](t, document, "tun")
	excluded := stringList(t, tun, "route-exclude-address")
	for _, route := range []string{"10.0.0.0/8", "192.168.0.0/16", "fc00::/7"} {
		if !containsAny(toAnySlice(excluded), route) {
			t.Fatalf("tun.route-exclude-address = %v, missing %s", excluded, route)
		}
	}
}

func TestBuildInterfaceNameModes(t *testing.T) {
	for mode, want := range map[string]string{"clear": "", "follow": "wlan0", "custom": "eth0"} {
		input := inputFor("interface-name: wlan0\n")
		input.InterfaceNameMode = mode
		input.InterfaceName = "eth0"
		document := decodeDocument(t, buildOK(t, input).YAML)
		if got := valueOf[string](t, document, "interface-name"); got != want {
			t.Fatalf("mode %s changed interface-name to %q, want %q", mode, got, want)
		}
	}
}

func TestBuildRejectsInvalidSettings(t *testing.T) {
	cases := []struct {
		name  string
		input Input
	}{
		{"mixed port", Input{Profile: []byte(minimalProfile), MixedPort: 0, Mode: "rule", LogLevel: "info"}},
		{"http port", Input{Profile: []byte(minimalProfile), MixedPort: 7890, HTTPPort: 70000, Mode: "rule", LogLevel: "info"}},
		{
			"controller without secret",
			Input{
				Profile: []byte(minimalProfile), MixedPort: 7890, Mode: "rule", LogLevel: "info",
				ExternalController: true, ExternalControllerAddress: "127.0.0.1:9090",
			},
		},
		{
			"controller address",
			Input{
				Profile: []byte(minimalProfile), MixedPort: 7890, Mode: "rule", LogLevel: "info",
				ExternalController: true, ExternalControllerAddress: "nope", ExternalControllerSecret: "x",
			},
		},
		{
			"geodata loader",
			Input{Profile: []byte(minimalProfile), MixedPort: 7890, Mode: "rule", LogLevel: "info", GeodataLoader: "bad"},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := Build(testCase.input); err == nil {
				t.Fatal("Build accepted invalid settings")
			}
		})
	}
	if _, err := Build(Input{}); err == nil || !strings.Contains(err.Error(), "profile source") {
		t.Fatalf("empty input error = %v", err)
	}
}

func toAnySlice(values []string) []any {
	result := make([]any, len(values))
	for index, value := range values {
		result[index] = value
	}
	return result
}
