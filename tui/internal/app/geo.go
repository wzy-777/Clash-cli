package app

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// The Core reads these from its home directory and otherwise downloads them
// from GitHub while applying a config with GEOIP/GEOSITE rules. Seeding them
// from the packaged assets keeps the first start offline-safe, matching the
// Flutter client.
var geoFileNames = []string{"GEOIP.metadb", "GEOIP.dat", "GEOSITE.dat", "ASN.mmdb"}

var GeoResources = []string{"MMDB", "ASN", "GEOIP", "GEOSITE"}

func ValidGeoResource(value string) (string, bool) {
	value = strings.ToUpper(strings.TrimSpace(value))
	for _, resource := range GeoResources {
		if value == resource {
			return resource, true
		}
	}
	return "", false
}

func (a *App) UpdateGeo(resource string) error {
	resource, ok := ValidGeoResource(resource)
	if !ok {
		return fmt.Errorf("unknown geo resource %q (use MMDB, ASN, GEOIP, or GEOSITE)", resource)
	}
	return a.activeClient().GeoUpdate(resource)
}

func geoAssetDirs() []string {
	if dir := os.Getenv("FLCLASH_TUI_GEO_DIR"); dir != "" {
		return []string{dir}
	}
	dirs := make([]string, 0, 3)
	if executable, err := os.Executable(); err == nil {
		dir := filepath.Dir(executable)
		dirs = append(dirs,
			filepath.Join(dir, "assets", "data"),
			filepath.Join(dir, "..", "lib", "flclash-tui", "assets", "data"),
		)
	}
	return append(dirs,
		"/usr/local/lib/flclash-tui/assets/data",
		"/usr/lib/flclash-tui/assets/data",
	)
}

func (a *App) seedGeoData() error {
	assets := geoAssetDirs()
	for _, name := range geoFileNames {
		destination := filepath.Join(a.DataDir, name)
		if _, err := os.Stat(destination); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return err
		}
		source := findGeoAsset(assets, name)
		if source == "" {
			continue
		}
		if err := copyGeoFile(source, destination); err != nil {
			return fmt.Errorf("seed %s: %w", name, err)
		}
	}
	return nil
}

func findGeoAsset(dirs []string, name string) string {
	for _, dir := range dirs {
		candidate := filepath.Join(dir, name)
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return candidate
		}
	}
	return ""
}

func copyGeoFile(source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	temp, err := os.CreateTemp(filepath.Dir(destination), filepath.Base(destination)+".tmp")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	if _, err := io.Copy(temp, input); err != nil {
		_ = temp.Close()
		_ = os.Remove(tempName)
		return err
	}
	if err := temp.Chmod(0o644); err != nil {
		_ = temp.Close()
		_ = os.Remove(tempName)
		return err
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempName)
		return err
	}
	if err := os.Rename(tempName, destination); err != nil {
		_ = os.Remove(tempName)
		return err
	}
	return nil
}
