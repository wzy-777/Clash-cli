package service

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const DefaultUnitName = "flclash-tui.service"

type Status struct {
	UnitPath  string `json:"unit_path"`
	Installed bool   `json:"installed"`
	Enabled   bool   `json:"enabled"`
	Active    bool   `json:"active"`
}

type Options struct {
	UnitName   string
	Executable string
	DataDir    string
	UnitDir    string
	Run        func(name string, args ...string) (string, error)
}

func (o Options) withDefaults() Options {
	if o.UnitName == "" {
		o.UnitName = DefaultUnitName
	}
	if o.Executable == "" {
		if executable, err := os.Executable(); err == nil {
			o.Executable = executable
		}
	}
	if o.UnitDir == "" {
		o.UnitDir = defaultUnitDir()
	}
	if o.Run == nil {
		o.Run = runSystemctl
	}
	return o
}

func defaultUnitDir() string {
	if configHome := os.Getenv("XDG_CONFIG_HOME"); configHome != "" {
		return filepath.Join(configHome, "systemd", "user")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".config", "systemd", "user")
	}
	return filepath.Join(home, ".config", "systemd", "user")
}

func runSystemctl(name string, args ...string) (string, error) {
	if name != "systemctl" {
		return "", errors.New("unsupported service manager")
	}
	command := exec.Command("systemctl", append([]string{"--user"}, args...)...)
	output, err := command.CombinedOutput()
	return strings.TrimSpace(string(output)), err
}

func Unit(name, executable, dataDir string) string {
	if name == "" {
		name = DefaultUnitName
	}
	arguments := []string{"daemon", "run", "-start"}
	if dataDir != "" {
		arguments = append(arguments, "--data-dir", systemdQuote(dataDir))
	}
	return fmt.Sprintf(`[Unit]
Description=FlClash TUI daemon
Documentation=https://github.com/chen08209/FlClash
After=network.target

[Service]
Type=simple
ExecStart=%s %s
Restart=on-failure
RestartSec=3
TimeoutStopSec=15

[Install]
WantedBy=default.target
`, systemdQuote(executable), strings.Join(arguments, " "))
}

func systemdQuote(value string) string {
	if value == "" || strings.ContainsAny(value, " \t\"\\'") {
		escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value)
		return `"` + escaped + `"`
	}
	return value
}

func Install(options Options) (Status, error) {
	options = options.withDefaults()
	if runtime.GOOS != "linux" {
		return Status{}, fmt.Errorf("user services need systemd on Linux; launchd support for %s is not implemented", runtime.GOOS)
	}
	if err := validateUnitName(options.UnitName); err != nil {
		return Status{}, err
	}
	if options.Executable == "" {
		return Status{}, errors.New("cannot resolve the flclash-tui executable")
	}
	unitPath := filepath.Join(options.UnitDir, options.UnitName)
	if err := os.MkdirAll(options.UnitDir, 0o700); err != nil {
		return Status{}, err
	}
	if err := os.WriteFile(unitPath, []byte(Unit(options.UnitName, options.Executable, options.DataDir)), 0o644); err != nil {
		return Status{}, err
	}
	if output, err := options.Run("systemctl", "daemon-reload"); err != nil {
		return Status{}, serviceError("daemon-reload", output, err)
	}
	if output, err := options.Run("systemctl", "enable", "--now", options.UnitName); err != nil {
		return Status{}, serviceError("enable --now", output, err)
	}
	return Query(options)
}

func Uninstall(options Options) error {
	options = options.withDefaults()
	if runtime.GOOS != "linux" {
		return fmt.Errorf("user services need systemd on Linux; launchd support for %s is not implemented", runtime.GOOS)
	}
	if err := validateUnitName(options.UnitName); err != nil {
		return err
	}
	unitPath := filepath.Join(options.UnitDir, options.UnitName)
	_, _ = options.Run("systemctl", "disable", "--now", options.UnitName)
	if err := os.Remove(unitPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if output, err := options.Run("systemctl", "daemon-reload"); err != nil {
		return serviceError("daemon-reload", output, err)
	}
	return nil
}

func Query(options Options) (Status, error) {
	options = options.withDefaults()
	if runtime.GOOS != "linux" {
		return Status{}, fmt.Errorf("user services need systemd on Linux; launchd support for %s is not implemented", runtime.GOOS)
	}
	if err := validateUnitName(options.UnitName); err != nil {
		return Status{}, err
	}
	unitPath := filepath.Join(options.UnitDir, options.UnitName)
	status := Status{UnitPath: unitPath}
	if _, err := os.Stat(unitPath); err == nil {
		status.Installed = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return status, err
	}
	if status.Installed {
		enabled, _ := options.Run("systemctl", "is-enabled", options.UnitName)
		status.Enabled = strings.TrimSpace(enabled) == "enabled"
		active, _ := options.Run("systemctl", "is-active", options.UnitName)
		status.Active = strings.TrimSpace(active) == "active"
	}
	return status, nil
}

func validateUnitName(name string) error {
	if name == "" || name != filepath.Base(name) || !strings.HasSuffix(name, ".service") {
		return fmt.Errorf("invalid unit name %q", name)
	}
	return nil
}

func serviceError(action, output string, err error) error {
	output = strings.TrimSpace(output)
	if output == "" {
		return fmt.Errorf("systemctl --user %s: %w", action, err)
	}
	return fmt.Errorf("systemctl --user %s: %w: %s", action, err, output)
}
