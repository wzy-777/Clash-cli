//go:build linux

package platform

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type proxyBackend int

const (
	backendNone proxyBackend = iota
	backendGNOME
	backendMATE
	backendKDE
)

func CheckTunPrivilege() error {
	if os.Geteuid() == 0 {
		return nil
	}
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return fmt.Errorf("TUN requires root or CAP_NET_ADMIN: %w", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "CapEff:") {
			continue
		}
		value := strings.TrimSpace(strings.TrimPrefix(line, "CapEff:"))
		caps, err := strconv.ParseUint(value, 16, 64)
		if err != nil {
			return fmt.Errorf("TUN requires root or CAP_NET_ADMIN: %w", err)
		}
		const capNetAdmin = 12
		if caps&(1<<capNetAdmin) == 0 {
			return errors.New("TUN requires root or CAP_NET_ADMIN")
		}
		return nil
	}
	return errors.New("TUN requires root or CAP_NET_ADMIN")
}

func SetSystemProxy(port int, enable bool, bypassDomains []string) error {
	backend, writer, err := resolveBackend()
	if err != nil {
		return err
	}
	if !enable {
		return stopProxy(backend, writer)
	}
	if err := validateProxyPort(port); err != nil {
		return err
	}
	return startProxy(backend, writer, port, bypassDomains)
}

func resolveBackend() (proxyBackend, string, error) {
	desktops := desktopNames()
	switch {
	case desktops["KDE"]:
		if writer := firstExecutable("kwriteconfig6", "kwriteconfig5"); writer != "" {
			return backendKDE, writer, nil
		}
		return backendNone, "", errors.New("kwriteconfig not found")
	case desktops["MATE"]:
		if hasExecutable("gsettings") {
			return backendMATE, "gsettings", nil
		}
		return backendNone, "", errors.New("gsettings not found")
	case desktops["GNOME"], desktops["CINNAMON"], desktops["BUDGIE"], desktops["UNITY"]:
		if hasExecutable("gsettings") {
			return backendGNOME, "gsettings", nil
		}
		return backendNone, "", errors.New("gsettings not found")
	}
	if hasExecutable("gsettings") {
		return backendGNOME, "gsettings", nil
	}
	if writer := firstExecutable("kwriteconfig6", "kwriteconfig5"); writer != "" {
		return backendKDE, writer, nil
	}
	return backendNone, "", errors.New("no supported desktop proxy backend found")
}

func desktopNames() map[string]bool {
	names := map[string]bool{}
	for _, value := range strings.Split(os.Getenv("XDG_CURRENT_DESKTOP"), ":") {
		value = strings.ToUpper(strings.TrimSpace(value))
		if value != "" {
			names[value] = true
		}
	}
	return names
}

func startProxy(backend proxyBackend, writer string, port int, bypassDomains []string) error {
	if bypassDomains == nil {
		bypassDomains = defaultBypassDomains
	}
	if backend == backendKDE {
		return startKDE(writer, port, bypassDomains)
	}
	schema := "org.gnome.system.proxy"
	if backend == backendMATE {
		schema = "org.mate.system.proxy"
	}
	if err := run(writer, "set", schema, "ignore-hosts", gsettingsList(bypassDomains)); err != nil {
		return err
	}
	for _, protocol := range []string{"http", "https", "socks"} {
		if err := run(writer, "set", schema+"."+protocol, "host", "127.0.0.1"); err != nil {
			return err
		}
		if err := run(writer, "set", schema+"."+protocol, "port", fmt.Sprintf("%d", port)); err != nil {
			return err
		}
	}
	return run(writer, "set", schema, "mode", "manual")
}

func stopProxy(backend proxyBackend, writer string) error {
	if backend == backendKDE {
		return stopKDE(writer)
	}
	schema := "org.gnome.system.proxy"
	if backend == backendMATE {
		schema = "org.mate.system.proxy"
	}
	return run(writer, "set", schema, "mode", "none")
}

func startKDE(writer string, port int, bypassDomains []string) error {
	file := kdeConfigPath()
	address := fmt.Sprintf("http://127.0.0.1:%d", port)
	socks := fmt.Sprintf("socks://127.0.0.1:%d", port)
	commands := [][]string{
		{"--file", file, "--group", "Proxy Settings", "--key", "NoProxyFor", strings.Join(bypassDomains, ",")},
		{"--file", file, "--group", "Proxy Settings", "--key", "httpProxy", address},
		{"--file", file, "--group", "Proxy Settings", "--key", "httpsProxy", address},
		{"--file", file, "--group", "Proxy Settings", "--key", "socksProxy", socks},
		{"--file", file, "--group", "Proxy Settings", "--key", "ProxyType", "1"},
	}
	for _, args := range commands {
		if err := run(writer, args...); err != nil {
			return err
		}
	}
	reparseKDE()
	return nil
}

func stopKDE(writer string) error {
	if err := run(
		writer,
		"--file", kdeConfigPath(),
		"--group", "Proxy Settings",
		"--key", "ProxyType",
		"0",
	); err != nil {
		return err
	}
	reparseKDE()
	return nil
}

func reparseKDE() {
	_ = runOptional(
		"dbus-send",
		"--session",
		"--type=signal",
		"/KIO/Scheduler",
		"org.kde.KIO.Scheduler.reparseSlaveConfiguration",
		"string:",
	)
}

func kdeConfigPath() string {
	configHome := os.Getenv("XDG_CONFIG_HOME")
	if configHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "kioslaverc"
		}
		configHome = filepath.Join(home, ".config")
	}
	return filepath.Join(configHome, "kioslaverc")
}

func gsettingsList(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.ReplaceAll(value, `\`, `\\`)
		value = strings.ReplaceAll(value, `'`, `\'`)
		quoted = append(quoted, "'"+value+"'")
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func hasExecutable(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func firstExecutable(names ...string) string {
	for _, name := range names {
		if hasExecutable(name) {
			return name
		}
	}
	return ""
}

func runOptional(name string, args ...string) error {
	if !hasExecutable(name) {
		return nil
	}
	return run(name, args...)
}
