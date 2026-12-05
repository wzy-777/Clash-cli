//go:build darwin

package platform

import (
	"errors"
	"fmt"
	"os/exec"
)

const fallbackNetworksetupPath = "/usr/sbin/networksetup"

func resolveNetworksetup(lookPath func(string) (string, error)) string {
	path, err := lookPath("networksetup")
	if err != nil || path == "" {
		return fallbackNetworksetupPath
	}
	return path
}

func SetSystemProxy(port int, enable bool, bypassDomains []string) error {
	if enable {
		if err := validateProxyPort(port); err != nil {
			return err
		}
	}
	tool := resolveNetworksetup(exec.LookPath)
	output, err := runOutput(tool, "-listallnetworkservices")
	if err != nil {
		return fmt.Errorf("list network services: %w", err)
	}
	services := parseNetworkServices(string(output))
	if len(services) == 0 {
		return errors.New("no enabled network services found")
	}
	var errs []error
	for _, service := range services {
		if err := applyProxyToService(tool, service, port, enable, bypassDomains); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func applyProxyToService(tool, service string, port int, enable bool, bypassDomains []string) error {
	for _, args := range darwinProxyCommands(service, port, enable, bypassDomains) {
		if err := run(tool, args...); err != nil {
			return fmt.Errorf("service %q: %w", service, err)
		}
	}
	return nil
}

func CheckTunPrivilege() error {
	return errors.New("TUN mode on macOS requires a privileged helper that is not available yet")
}
