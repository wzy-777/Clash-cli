package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/chen08209/flclash-tui/internal/helperclient"
)

type HelperStatus struct {
	SocketPath string
	HelperPath string
	CorePath   string
	CoreSHA256 string
	Protocol   string
}

func helperCorePath(config helperclient.Config) (string, error) {
	if config.CorePath != "" {
		return config.CorePath, nil
	}
	return helperclient.DefaultCorePath()
}

func (a *App) HelperStatus(ctx context.Context) (HelperStatus, error) {
	config := helperConfig()
	client, err := helperclient.New(config)
	if err != nil {
		return HelperStatus{}, err
	}
	helperPath, err := client.Ping(ctx)
	if err != nil {
		return HelperStatus{}, err
	}
	corePath, err := helperCorePath(config)
	if err != nil {
		return HelperStatus{}, err
	}
	sum, err := helperclient.CoreSHA256(corePath)
	if err != nil {
		return HelperStatus{}, err
	}
	socketPath := config.SocketPath
	if socketPath == "" {
		socketPath = helperclient.DefaultSocketPath
	}
	return HelperStatus{
		SocketPath: socketPath,
		HelperPath: helperPath,
		CorePath:   corePath,
		CoreSHA256: sum,
		Protocol:   helperclient.ProtocolVersion,
	}, nil
}

func (a *App) HelperLogs(ctx context.Context) (string, error) {
	client, err := helperclient.New(helperConfig())
	if err != nil {
		return "", err
	}
	return client.Logs(ctx)
}

func HelperExecutable() (string, error) {
	if path := os.Getenv("FLCLASH_TUI_HELPER"); path != "" {
		return path, nil
	}
	candidates := []string{
		"/usr/lib/flclash-tui/flclash-tui-helper",
		"/usr/local/lib/flclash-tui/flclash-tui-helper",
	}
	if executable, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(executable), "flclash-tui-helper"))
	}
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return candidate, nil
		}
	}
	return "", errors.New("flclash-tui-helper not found; install the package or set FLCLASH_TUI_HELPER")
}

func RunHelperInstall(helperPath, command string) error {
	if err := verifyInstallableHelper(helperPath); err != nil {
		return err
	}
	elevator := ""
	if _, err := exec.LookPath("pkexec"); err == nil {
		elevator = "pkexec"
	} else if _, err := exec.LookPath("sudo"); err == nil {
		elevator = "sudo"
	}
	if elevator == "" {
		return fmt.Errorf("pkexec or sudo is required to run %s %s", helperPath, command)
	}
	cmd := exec.Command(elevator, helperPath, command)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s %s: %w", elevator, helperPath, command, err)
	}
	return nil
}
