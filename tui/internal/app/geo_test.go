package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSeedGeoDataCopiesMissingAssets(t *testing.T) {
	assets := t.TempDir()
	if err := os.WriteFile(filepath.Join(assets, "GEOIP.metadb"), []byte("asset-db"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FLCLASH_TUI_GEO_DIR", assets)

	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	if err := application.seedGeoData(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(application.DataDir, "GEOIP.metadb"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "asset-db" {
		t.Fatalf("seeded content = %q", data)
	}
}

func TestSeedGeoDataKeepsExistingFiles(t *testing.T) {
	assets := t.TempDir()
	if err := os.WriteFile(filepath.Join(assets, "GEOIP.dat"), []byte("asset-db"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FLCLASH_TUI_GEO_DIR", assets)

	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	local := filepath.Join(application.DataDir, "GEOIP.dat")
	if err := os.WriteFile(local, []byte("local-db"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := application.seedGeoData(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(local)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "local-db" {
		t.Fatalf("existing file was overwritten: %q", data)
	}
}

func TestSeedGeoDataWithoutAssetsIsNoop(t *testing.T) {
	t.Setenv("FLCLASH_TUI_GEO_DIR", t.TempDir())
	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	if err := application.seedGeoData(); err != nil {
		t.Fatal(err)
	}
}
