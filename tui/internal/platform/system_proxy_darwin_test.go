//go:build darwin

package platform

import (
	"errors"
	"testing"
)

func TestResolveNetworksetup(t *testing.T) {
	found := func(string) (string, error) { return "/custom/networksetup", nil }
	if got := resolveNetworksetup(found); got != "/custom/networksetup" {
		t.Fatalf("resolveNetworksetup() = %q, want %q", got, "/custom/networksetup")
	}
	missing := func(string) (string, error) { return "", errors.New("not found") }
	if got := resolveNetworksetup(missing); got != fallbackNetworksetupPath {
		t.Fatalf("resolveNetworksetup() = %q, want %q", got, fallbackNetworksetupPath)
	}
	empty := func(string) (string, error) { return "", nil }
	if got := resolveNetworksetup(empty); got != fallbackNetworksetupPath {
		t.Fatalf("resolveNetworksetup() = %q, want %q", got, fallbackNetworksetupPath)
	}
}

func TestSetSystemProxyRejectsInvalidPort(t *testing.T) {
	for _, port := range []int{0, 65536} {
		if err := SetSystemProxy(port, true, nil); err == nil {
			t.Fatalf("SetSystemProxy(%d, true) = nil, want error", port)
		}
	}
}

func TestCheckTunPrivilegeFailsClosed(t *testing.T) {
	if err := CheckTunPrivilege(); err == nil {
		t.Fatal("CheckTunPrivilege() = nil, want error")
	}
}
