package platform

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

var defaultBypassDomains = []string{
	"localhost",
	"127.*",
	"::1",
	"*.local",
	"10.*",
	"172.16.*",
	"172.17.*",
	"172.18.*",
	"172.19.*",
	"172.2*",
	"172.30.*",
	"172.31.*",
	"192.168.*",
}

func validateProxyPort(port int) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("invalid proxy port %d", port)
	}
	return nil
}

func parseNetworkServices(output string) []string {
	var services []string
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "*") || strings.HasPrefix(line, "An asterisk") {
			continue
		}
		services = append(services, line)
	}
	return services
}

func darwinProxyCommands(service string, port int, enable bool, bypassDomains []string) [][]string {
	if !enable {
		return [][]string{
			{"-setwebproxystate", service, "off"},
			{"-setsecurewebproxystate", service, "off"},
			{"-setsocksfirewallproxystate", service, "off"},
		}
	}
	if bypassDomains == nil {
		bypassDomains = defaultBypassDomains
	}
	address := strconv.Itoa(port)
	bypass := append([]string{"-setproxybypassdomains", service}, bypassDomains...)
	return [][]string{
		{"-setwebproxy", service, "127.0.0.1", address},
		{"-setsecurewebproxy", service, "127.0.0.1", address},
		{"-setsocksfirewallproxy", service, "127.0.0.1", address},
		bypass,
		{"-setwebproxystate", service, "on"},
		{"-setsecurewebproxystate", service, "on"},
		{"-setsocksfirewallproxystate", service, "on"},
	}
}

func run(name string, args ...string) error {
	_, err := runOutput(name, args...)
	return err
}

func runOutput(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, name, args...)
	output, err := command.CombinedOutput()
	if err != nil {
		message := strings.TrimSpace(string(output))
		if message == "" {
			return output, fmt.Errorf("%s: %w", name, err)
		}
		return output, fmt.Errorf("%s: %w: %s", name, err, message)
	}
	return output, nil
}
