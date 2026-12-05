package service

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type recordedCall struct {
	name string
	args []string
}

func newFakeRunner(status map[string]string) (func(string, ...string) (string, error), *[]recordedCall) {
	calls := &[]recordedCall{}
	run := func(name string, args ...string) (string, error) {
		*calls = append(*calls, recordedCall{name: name, args: append([]string(nil), args...)})
		key := strings.Join(args, " ")
		for prefix, value := range status {
			if strings.HasPrefix(key, prefix) {
				return value, nil
			}
		}
		return "", nil
	}
	return run, calls
}

func requireLinux(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("systemd user units are Linux-only")
	}
}

func TestUnitContents(t *testing.T) {
	unit := Unit("flclash-tui.service", "/opt/My Apps/flclash-tui", "/home/alice/My Data")
	for _, expected := range []string{
		"Description=FlClash TUI daemon",
		`ExecStart="/opt/My Apps/flclash-tui" daemon run -start --data-dir "/home/alice/My Data"`,
		"WantedBy=default.target",
		"Restart=on-failure",
	} {
		if !strings.Contains(unit, expected) {
			t.Fatalf("unit is missing %q:\n%s", expected, unit)
		}
	}
}

func TestInstallWritesUnitAndEnablesService(t *testing.T) {
	requireLinux(t)
	unitDir := t.TempDir()
	run, calls := newFakeRunner(map[string]string{
		"daemon-reload": "",
		"enable":        "",
		"is-enabled":    "enabled",
		"is-active":     "active",
	})
	status, err := Install(Options{
		UnitName:   "flclash-tui.service",
		Executable: "/usr/bin/flclash-tui",
		DataDir:    "/home/alice/.local/share/flclash-tui",
		UnitDir:    unitDir,
		Run:        run,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !status.Installed || !status.Enabled || !status.Active {
		t.Fatalf("status = %+v", status)
	}
	unitPath := filepath.Join(unitDir, "flclash-tui.service")
	data, err := os.ReadFile(unitPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "daemon run -start") {
		t.Fatalf("unit = %s", data)
	}
	var actions []string
	for _, call := range *calls {
		actions = append(actions, strings.Join(call.args, " "))
	}
	joined := strings.Join(actions, "\n")
	for _, expected := range []string{
		"daemon-reload",
		"enable --now flclash-tui.service",
		"is-enabled flclash-tui.service",
		"is-active flclash-tui.service",
	} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("systemctl calls are missing %q:\n%s", expected, joined)
		}
	}
}

func TestUninstallRemovesUnitAndDisablesService(t *testing.T) {
	requireLinux(t)
	unitDir := t.TempDir()
	unitPath := filepath.Join(unitDir, "flclash-tui.service")
	if err := os.WriteFile(unitPath, []byte("unit"), 0o644); err != nil {
		t.Fatal(err)
	}
	run, calls := newFakeRunner(nil)
	if err := Uninstall(Options{
		UnitName: "flclash-tui.service",
		UnitDir:  unitDir,
		Run:      run,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(unitPath); !os.IsNotExist(err) {
		t.Fatalf("unit still exists: %v", err)
	}
	var actions []string
	for _, call := range *calls {
		actions = append(actions, strings.Join(call.args, " "))
	}
	joined := strings.Join(actions, "\n")
	if !strings.Contains(joined, "disable --now flclash-tui.service") ||
		!strings.Contains(joined, "daemon-reload") {
		t.Fatalf("systemctl calls:\n%s", joined)
	}
}

func TestQueryReportsInstalledDisabledUnit(t *testing.T) {
	requireLinux(t)
	unitDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(unitDir, "flclash-tui.service"), []byte("unit"), 0o644); err != nil {
		t.Fatal(err)
	}
	run, _ := newFakeRunner(map[string]string{
		"is-enabled": "disabled",
		"is-active":  "inactive",
	})
	status, err := Query(Options{UnitDir: unitDir, Run: run})
	if err != nil {
		t.Fatal(err)
	}
	if !status.Installed || status.Enabled || status.Active {
		t.Fatalf("status = %+v", status)
	}
}

func TestInvalidUnitName(t *testing.T) {
	requireLinux(t)
	if _, err := Install(Options{UnitName: "../evil.service"}); err == nil {
		t.Fatal("unsafe unit name was accepted")
	}
	if _, err := Install(Options{UnitName: "flclash-tui"}); err == nil {
		t.Fatal("unit name without .service was accepted")
	}
}
