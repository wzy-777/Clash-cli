package platform

import (
	"reflect"
	"testing"
)

func TestValidateProxyPort(t *testing.T) {
	for _, port := range []int{1, 65535} {
		if err := validateProxyPort(port); err != nil {
			t.Fatalf("validateProxyPort(%d) = %v, want nil", port, err)
		}
	}
	for _, port := range []int{-1, 0, 65536} {
		if err := validateProxyPort(port); err == nil {
			t.Fatalf("validateProxyPort(%d) = nil, want error", port)
		}
	}
}

func TestParseNetworkServices(t *testing.T) {
	output := "An asterisk (*) denotes that a network service is disabled.\nWi-Fi\n*Thunderbolt Bridge\n\nUSB 10/100/1000 LAN\n"
	want := []string{"Wi-Fi", "USB 10/100/1000 LAN"}
	if got := parseNetworkServices(output); !reflect.DeepEqual(got, want) {
		t.Fatalf("parseNetworkServices() = %q, want %q", got, want)
	}
}

func TestParseNetworkServicesEmpty(t *testing.T) {
	output := "An asterisk (*) denotes that a network service is disabled.\n*Thunderbolt Bridge\n"
	if got := parseNetworkServices(output); len(got) != 0 {
		t.Fatalf("parseNetworkServices() = %q, want empty", got)
	}
}

func TestDarwinProxyCommandsEnable(t *testing.T) {
	bypass := append([]string{"-setproxybypassdomains", "Wi-Fi"}, defaultBypassDomains...)
	want := [][]string{
		{"-setwebproxy", "Wi-Fi", "127.0.0.1", "7890"},
		{"-setsecurewebproxy", "Wi-Fi", "127.0.0.1", "7890"},
		{"-setsocksfirewallproxy", "Wi-Fi", "127.0.0.1", "7890"},
		bypass,
		{"-setwebproxystate", "Wi-Fi", "on"},
		{"-setsecurewebproxystate", "Wi-Fi", "on"},
		{"-setsocksfirewallproxystate", "Wi-Fi", "on"},
	}
	if got := darwinProxyCommands("Wi-Fi", 7890, true, nil); !reflect.DeepEqual(got, want) {
		t.Fatalf("darwinProxyCommands() = %q, want %q", got, want)
	}
}

func TestDarwinProxyCommandsCustomBypass(t *testing.T) {
	domains := []string{"localhost", "*.example.test"}
	got := darwinProxyCommands("Wi-Fi", 7890, true, domains)
	want := append([]string{"-setproxybypassdomains", "Wi-Fi"}, domains...)
	if !reflect.DeepEqual(got[3], want) {
		t.Fatalf("bypass command = %q, want %q", got[3], want)
	}
}

func TestDarwinProxyCommandsDisable(t *testing.T) {
	want := [][]string{
		{"-setwebproxystate", "Wi-Fi", "off"},
		{"-setsecurewebproxystate", "Wi-Fi", "off"},
		{"-setsocksfirewallproxystate", "Wi-Fi", "off"},
	}
	got := darwinProxyCommands("Wi-Fi", 7890, false, []string{"localhost"})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("darwinProxyCommands() = %q, want %q", got, want)
	}
	for _, args := range got {
		for _, arg := range args {
			if arg == "127.0.0.1" || arg == "7890" {
				t.Fatalf("disable command %q touched the proxy address", args)
			}
		}
	}
}

func TestDefaultBypassDomains(t *testing.T) {
	domains := make(map[string]bool, len(defaultBypassDomains))
	for _, domain := range defaultBypassDomains {
		domains[domain] = true
	}
	for _, required := range []string{"localhost", "127.*", "::1", "*.local", "10.*", "172.16.*", "192.168.*"} {
		if !domains[required] {
			t.Fatalf("defaultBypassDomains is missing %q", required)
		}
	}
}
