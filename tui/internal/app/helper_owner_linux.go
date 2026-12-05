//go:build linux

package app

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func verifyInstallableHelper(path string) error {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return fmt.Errorf("resolve helper %s: %w", path, err)
	}
	for _, candidate := range []string{resolved, filepath.Dir(resolved)} {
		info, err := os.Stat(candidate)
		if err != nil {
			return fmt.Errorf("inspect helper %s: %w", candidate, err)
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || stat.Uid != 0 {
			return fmt.Errorf("helper installation requires a root-owned %s; install the package instead of a user bundle", candidate)
		}
		if info.Mode().Perm()&0o022 != 0 {
			return fmt.Errorf("helper installation refuses a group- or world-writable %s", candidate)
		}
	}
	return nil
}
