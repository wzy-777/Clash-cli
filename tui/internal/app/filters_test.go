package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultFiltersMatchTheGUIList(t *testing.T) {
	settings := defaultSettings()
	if len(settings.Filters) != len(defaultFilterPresets) || len(settings.Filters) == 0 {
		t.Fatalf("default filters = %d, want %d", len(settings.Filters), len(defaultFilterPresets))
	}
	labels := map[string]bool{}
	for _, filter := range settings.Filters {
		if labels[filter.Label] {
			t.Fatalf("duplicate default filter %q", filter.Label)
		}
		labels[filter.Label] = true
		if filter.Regex == "" {
			t.Fatalf("default filter %q has no regex", filter.Label)
		}
	}
	for _, label := range []string{"Hong Kong", "Taiwan", "Japan", "United States", "Website & Notices"} {
		if !labels[label] {
			t.Fatalf("default filter %q is missing", label)
		}
	}
}

func TestCloneSettingsCopiesFilters(t *testing.T) {
	settings := defaultSettings()
	clone := cloneSettings(settings)
	clone.Filters[0].Label = "changed"
	if settings.Filters[0].Label == "changed" {
		t.Fatal("cloneSettings shared the filters slice")
	}
}

func TestLoadSettingsFilterDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte(`{"mixed_port":7897}`), 0o600); err != nil {
		t.Fatal(err)
	}
	settings, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(settings.Filters) != len(defaultFilterPresets) {
		t.Fatalf("legacy settings lost default filters: %d", len(settings.Filters))
	}

	for name, document := range map[string]string{
		"empty":  `{"filters":[]}`,
		"null":   `{"filters":null}`,
		"custom": `{"filters":[{"label":"Only","regex":"only"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(path, []byte(document), 0o600); err != nil {
				t.Fatal(err)
			}
			loaded, err := loadSettings(path)
			if err != nil {
				t.Fatal(err)
			}
			switch name {
			case "empty", "null":
				if len(loaded.Filters) != 0 {
					t.Fatalf("%s filters = %+v", name, loaded.Filters)
				}
			case "custom":
				if len(loaded.Filters) != 1 || loaded.Filters[0].Label != "Only" {
					t.Fatalf("custom filters = %+v", loaded.Filters)
				}
			}
		})
	}
}

func TestApplySettingFilters(t *testing.T) {
	settings := defaultSettings()
	updated, err := ApplySetting(settings, "filters", "- label: HK\n  regex: '(?i)hk'\n- label: JP\n  regex: jp\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Filters) != 2 || updated.Filters[0].Label != "HK" || updated.Filters[1].Regex != "jp" {
		t.Fatalf("filters = %+v", updated.Filters)
	}
	cleared, err := ApplySetting(updated, "filters", "")
	if err != nil || len(cleared.Filters) != 0 {
		t.Fatalf("cleared filters = %+v, err = %v", cleared.Filters, err)
	}
	for name, document := range map[string]string{
		"duplicate":    "- {label: HK, regex: a}\n- {label: HK, regex: b}\n",
		"empty label":  "- {label: '', regex: a}\n",
		"empty regex":  "- {label: HK, regex: ''}\n",
		"not a list":   "label: HK\n",
		"invalid yaml": "- [\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ApplySetting(settings, "filters", document); err == nil {
				t.Fatalf("%s was accepted", name)
			}
		})
	}
}

func TestModifySettingValidatesFiltersThroughCore(t *testing.T) {
	application := newTestApplication(t)
	if err := application.validateFilterList(application.GetSettings().Filters); err != nil {
		t.Fatalf("default presets do not validate: %v", err)
	}
	before := application.GetSettings().Filters

	if _, err := application.ModifySetting("filters", "- {label: Broken, regex: '(abc'}\n"); err == nil {
		t.Fatal("invalid regex was saved")
	} else if !strings.Contains(err.Error(), "invalid regex") || !strings.Contains(err.Error(), "Broken") {
		t.Fatalf("error = %v", err)
	}
	if len(application.GetSettings().Filters) != len(before) {
		t.Fatal("failed validation changed settings")
	}
	if data, err := os.ReadFile(application.settingsPath); err == nil && strings.Contains(string(data), "Broken") {
		t.Fatal("failed validation wrote the filter to disk")
	}

	updated, err := application.ModifySetting("filters", "- {label: HK, regex: '(?i)hk'}\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Filters) != 1 || updated.Filters[0].Label != "HK" {
		t.Fatalf("filters = %+v", updated.Filters)
	}
	saved, err := loadSettings(application.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Filters) != 1 || saved.Filters[0].Regex != "(?i)hk" {
		t.Fatalf("persisted filters = %+v", saved.Filters)
	}
}

func TestFilterCRUDHelpers(t *testing.T) {
	filters := []Filter{{Label: "HK", Regex: "hk"}, {Label: "JP", Regex: "jp"}}

	if index, err := FilterIndex(filters, "JP"); err != nil || index != 1 {
		t.Fatalf("FilterIndex(JP) = %d, %v", index, err)
	}
	if index, err := FilterIndex(filters, "2"); err != nil || index != 1 {
		t.Fatalf("FilterIndex(2) = %d, %v", index, err)
	}
	if _, err := FilterIndex(filters, "3"); err == nil {
		t.Fatal("out-of-range index accepted")
	}

	added, err := AddFilter(filters, "US", "us")
	if err != nil || len(added) != 3 || added[2].Label != "US" {
		t.Fatalf("AddFilter = %+v, %v", added, err)
	}
	if _, err := AddFilter(filters, "HK", "other"); err == nil {
		t.Fatal("duplicate label accepted")
	}
	if _, err := AddFilter(filters, " ", "other"); err == nil {
		t.Fatal("empty label accepted")
	}

	replaced, err := ReplaceFilter(filters, 0, "Hong Kong", "(?i)hk")
	if err != nil || replaced[0].Label != "Hong Kong" || filters[0].Label != "HK" {
		t.Fatalf("ReplaceFilter = %+v, %v", replaced, err)
	}
	if _, err := ReplaceFilter(filters, 5, "x", "y"); err == nil {
		t.Fatal("out-of-range replace accepted")
	}

	removed, err := RemoveFilter(filters, 0)
	if err != nil || len(removed) != 1 || removed[0].Label != "JP" {
		t.Fatalf("RemoveFilter = %+v, %v", removed, err)
	}
	if _, err := RemoveFilter(filters, -1); err == nil {
		t.Fatal("negative remove accepted")
	}

	moved, err := MoveFilter(filters, 0, 1)
	if err != nil || moved[0].Label != "JP" || moved[1].Label != "HK" {
		t.Fatalf("MoveFilter = %+v, %v", moved, err)
	}
	moved, err = MoveFilter(filters, 1, 0)
	if err != nil || moved[0].Label != "JP" || moved[1].Label != "HK" {
		t.Fatalf("MoveFilter back = %+v, %v", moved, err)
	}
	if _, err := MoveFilter(filters, 0, 5); err == nil {
		t.Fatal("out-of-range move accepted")
	}
}
