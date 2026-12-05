package main

import (
	"strings"
	"testing"

	"github.com/chen08209/flclash-tui/internal/app"
)

func loadFilterLabels(t *testing.T, dataDir string) string {
	t.Helper()
	settings, err := app.LoadSettings(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	labels := make([]string, len(settings.Filters))
	for index, filter := range settings.Filters {
		labels[index] = filter.Label
	}
	return strings.Join(labels, ",")
}

func TestFiltersCommandsCRUD(t *testing.T) {
	dataDir := t.TempDir()
	defaults := app.DefaultFilters()
	if err := run([]string{"filters", "add", "Test HK", `(?i)hk`, "-data-dir", dataDir}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-data-dir", dataDir, "filters", "add", "Test JP", "jp"}); err != nil {
		t.Fatal(err)
	}
	if got := loadFilterLabels(t, dataDir); !strings.HasSuffix(got, ",Test HK,Test JP") {
		t.Fatalf("labels after add = %s", got)
	}

	if err := run([]string{"filters", "edit", "Test JP", "-label", "JP", "-regex", "japan", "-data-dir", dataDir}); err != nil {
		t.Fatal(err)
	}
	settings, err := app.LoadSettings(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	last := settings.Filters[len(settings.Filters)-1]
	if last.Label != "JP" || last.Regex != "japan" {
		t.Fatalf("edited filter = %+v", last)
	}

	if err := run([]string{"filters", "move", "JP", "up", "-data-dir", dataDir}); err != nil {
		t.Fatal(err)
	}
	if got := loadFilterLabels(t, dataDir); !strings.HasSuffix(got, ",JP,Test HK") {
		t.Fatalf("labels after move = %s", got)
	}

	if err := run([]string{"filters", "delete", "Test HK", "-yes", "-data-dir", dataDir}); err != nil {
		t.Fatal(err)
	}
	if got := loadFilterLabels(t, dataDir); !strings.HasSuffix(got, ",JP") || len(strings.Split(got, ",")) != len(defaults)+1 {
		t.Fatalf("labels after delete = %s", got)
	}
	if err := run([]string{"filters", "list", "-data-dir", dataDir}); err != nil {
		t.Fatal(err)
	}
}

func TestFiltersCommandsRejectInvalidInput(t *testing.T) {
	dataDir := t.TempDir()
	before := loadFilterLabels(t, dataDir)

	if err := run([]string{"filters", "add", "Broken", "(abc", "-data-dir", dataDir}); err == nil {
		t.Fatal("invalid regex was accepted")
	} else if !strings.Contains(err.Error(), "invalid regex") || !strings.Contains(err.Error(), "Broken") {
		t.Fatalf("error = %v", err)
	}
	if got := loadFilterLabels(t, dataDir); got != before {
		t.Fatal("failed validation changed the settings")
	}
	if err := run([]string{"filters", "add", "Test Only", "testonly", "-data-dir", dataDir}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"filters", "add", "Test Only", "testonly", "-data-dir", dataDir}); err == nil {
		t.Fatal("duplicate label was accepted")
	}
	if err := run([]string{"filters", "delete", "Test Only", "-data-dir", dataDir}); err == nil {
		t.Fatal("delete without -yes was accepted")
	}
	if err := run([]string{"filters", "move", app.DefaultFilters()[0].Label, "up", "-data-dir", dataDir}); err == nil {
		t.Fatal("moving the first filter up was accepted")
	}
	if err := run([]string{"filters", "edit", "missing", "-regex", "x", "-data-dir", dataDir}); err == nil {
		t.Fatal("editing a missing filter was accepted")
	}
	if err := run([]string{"filters", "add", "Only Label", "-data-dir", dataDir}); err == nil {
		t.Fatal("missing regex was accepted")
	}
}
