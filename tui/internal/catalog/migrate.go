package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type legacyEntry struct {
	URL     string    `json:"url"`
	Updated time.Time `json:"updated"`
}

type legacyIndex struct {
	Entries map[string]legacyEntry `json:"entries"`
}

type legacySettings struct {
	ActiveProfile  string            `json:"active_profile"`
	SelectedMap    map[string]string `json:"selected_map"`
	AutoUpdate     bool              `json:"auto_update"`
	UpdateInterval int               `json:"update_interval"`
}

// applySchemaMigration fills fields introduced by later schemas. It runs once,
// on the first load of an older store, while the catalog lock is held.
func applySchemaMigration(store *Store, previous int, dir string) {
	if store == nil || previous >= SchemaVersion {
		return
	}
	if previous < 4 {
		migrateStoreV4(store, dir)
	}
	if previous < 5 {
		migrateStoreV5(store)
	}
	if previous < 6 {
		migrateStoreV6(store)
	}
}

func migrateStoreV4(store *Store, dir string) {
	settings, _ := readLegacySettings(dir)
	interval := 0
	if settings.UpdateInterval >= 1 && settings.UpdateInterval <= 24*365 {
		interval = settings.UpdateInterval
	}
	for index := range store.Profiles {
		profile := &store.Profiles[index]
		if profile.Type != ProfileTypeURL {
			continue
		}
		profile.AutoUpdate = true
		if profile.AutoUpdateInterval == 0 {
			profile.AutoUpdateInterval = interval
		}
	}
	if settings.ActiveProfile == "" || len(settings.SelectedMap) == 0 {
		return
	}
	active := store.FindProfile(settings.ActiveProfile)
	if active == nil {
		return
	}
	active.Selected = cloneStringMap(settings.SelectedMap)
}

func migrateStoreV5(store *Store) {
	if store.GlobalRules == nil {
		store.GlobalRules = []Rule{}
	}
	for index := range store.Profiles {
		profile := &store.Profiles[index]
		if profile.ExtendType == "" {
			profile.ExtendType = ExtendTypeStandard
		}
		if profile.DisabledRuleIDs == nil {
			profile.DisabledRuleIDs = []string{}
		}
	}
}

func migrateStoreV6(store *Store) {
	if store.Scripts == nil {
		store.Scripts = []Script{}
	}
}

type legacyCandidate struct {
	stem     string
	fileName string
	entry    legacyEntry
	hasEntry bool
	updated  time.Time
}

func migrate(dir string) (*Store, []string, error) {
	warnings := make([]string, 0, 2)
	index, warning := readLegacyIndex(dir)
	if warning != "" {
		warnings = append(warnings, warning)
	}
	settings, warning := readLegacySettings(dir)
	if warning != "" {
		warnings = append(warnings, warning)
	}

	candidates := make([]legacyCandidate, 0, len(index.Entries))
	entries, err := os.ReadDir(filepath.Join(dir, ProfilesDirName))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	seenStems := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if !isProfileEntry(entry) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, nil, err
		}
		stem := trimExtension(entry.Name())
		legacy, hasEntry := index.Entries[stem]
		updated := info.ModTime()
		if hasEntry && !legacy.Updated.IsZero() {
			updated = legacy.Updated
		}
		candidates = append(candidates, legacyCandidate{
			stem:     stem,
			fileName: entry.Name(),
			entry:    legacy,
			hasEntry: hasEntry,
			updated:  updated,
		})
		seenStems[stem] = true
	}
	for name, entry := range index.Entries {
		if seenStems[name] {
			continue
		}
		candidates = append(candidates, legacyCandidate{
			stem:     name,
			fileName: legacyFileName(name),
			entry:    entry,
			hasEntry: true,
			updated:  entry.Updated,
		})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		left := strings.ToLower(candidates[i].stem)
		right := strings.ToLower(candidates[j].stem)
		if left != right {
			return left < right
		}
		return candidates[i].fileName < candidates[j].fileName
	})

	store := NewStore()
	takenIDs := make(map[string]bool, len(candidates))
	for position, candidate := range candidates {
		id := uniqueLegacyID(candidate.stem, candidate.fileName, takenIDs)
		takenIDs[id] = true
		profile := Profile{
			ID:        id,
			Label:     store.UniqueProfileLabel(candidate.stem, candidate.stem, ""),
			Type:      ProfileTypeFile,
			Path:      path.Join(ProfilesDirName, candidate.fileName),
			Updated:   candidate.updated,
			Order:     position,
			Overrides: EmptyOverrides(),
		}
		if candidate.hasEntry && candidate.entry.URL != "" {
			profile.Type = ProfileTypeURL
			profile.URL = candidate.entry.URL
		}
		if settings.ActiveProfile != "" && profile.Label == settings.ActiveProfile {
			profile.Selected = cloneStringMap(settings.SelectedMap)
		}
		if profile.Type == ProfileTypeURL {
			profile.AutoUpdate = true
			if settings.UpdateInterval >= 1 && settings.UpdateInterval <= 24*365 {
				profile.AutoUpdateInterval = settings.UpdateInterval
			}
		}
		store.Profiles = append(store.Profiles, profile)
	}
	return store, warnings, nil
}

func (r *Repository) reconcileProfiles(store *Store) (bool, []string) {
	warnings := make([]string, 0, 1)
	entries, err := os.ReadDir(filepath.Join(r.dir, ProfilesDirName))
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			warnings = append(warnings, fmt.Sprintf("cannot scan profiles: %v", err))
		}
		return false, warnings
	}
	represented := make(map[string]bool, len(store.Profiles)*2)
	for index := range store.Profiles {
		profile := &store.Profiles[index]
		if profile.Path == "" {
			continue
		}
		slashed := filepathToSlash(profile.Path)
		represented[slashed] = true
		represented[path.Base(slashed)] = true
	}
	legacy, warning := readLegacyIndex(r.dir)
	if warning != "" {
		warnings = append(warnings, warning)
	}
	takenIDs := make(map[string]bool, len(store.Profiles))
	for index := range store.Profiles {
		takenIDs[store.Profiles[index].ID] = true
	}
	changed := false
	for _, entry := range entries {
		if !isProfileEntry(entry) {
			continue
		}
		if represented[entry.Name()] || represented[path.Join(ProfilesDirName, entry.Name())] {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("cannot read profile %s: %v", entry.Name(), err))
			continue
		}
		stem := trimExtension(entry.Name())
		entryData, hasEntry := legacy.Entries[stem]
		profile := Profile{
			ID:        uniqueLegacyID(stem, entry.Name(), takenIDs),
			Label:     store.UniqueProfileLabel(stem, stem, ""),
			Type:      ProfileTypeFile,
			Path:      path.Join(ProfilesDirName, entry.Name()),
			Updated:   info.ModTime(),
			Order:     NextOrder(store.Profiles, func(item Profile) int { return item.Order }),
			Overrides: EmptyOverrides(),
		}
		if hasEntry {
			profile.URL = entryData.URL
			if entryData.URL != "" {
				profile.Type = ProfileTypeURL
			}
			if !entryData.Updated.IsZero() {
				profile.Updated = entryData.Updated
			}
		}
		takenIDs[profile.ID] = true
		store.Profiles = append(store.Profiles, profile)
		represented[entry.Name()] = true
		represented[path.Join(ProfilesDirName, entry.Name())] = true
		changed = true
	}
	return changed, warnings
}

func readLegacyIndex(dir string) (legacyIndex, string) {
	index := legacyIndex{Entries: map[string]legacyEntry{}}
	filePath := filepath.Join(dir, LegacyProfilesFile)
	data, err := os.ReadFile(filePath)
	if errors.Is(err, os.ErrNotExist) {
		return index, ""
	}
	if err != nil {
		return index, fmt.Sprintf("cannot read %s: %v", LegacyProfilesFile, err)
	}
	if err := json.Unmarshal(data, &index); err != nil {
		return legacyIndex{Entries: map[string]legacyEntry{}}, fmt.Sprintf("ignored invalid %s", LegacyProfilesFile)
	}
	if index.Entries == nil {
		index.Entries = map[string]legacyEntry{}
	}
	return index, ""
}

func readLegacySettings(dir string) (legacySettings, string) {
	var settings legacySettings
	data, err := os.ReadFile(filepath.Join(dir, LegacySettingsFile))
	if errors.Is(err, os.ErrNotExist) {
		return settings, ""
	}
	if err != nil {
		return settings, fmt.Sprintf("cannot read %s: %v", LegacySettingsFile, err)
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return legacySettings{}, fmt.Sprintf("ignored invalid %s", LegacySettingsFile)
	}
	return settings, ""
}

func legacyFileName(name string) string {
	base := path.Base(filepathToSlash(name))
	if base == "." || base == "/" || base == "" {
		return "profile.yaml"
	}
	if !isProfileFile(base) {
		base += ".yaml"
	}
	return base
}

func isProfileEntry(entry os.DirEntry) bool {
	if !entry.Type().IsRegular() || strings.HasPrefix(entry.Name(), ".") {
		return false
	}
	return isProfileFile(entry.Name())
}

func isProfileFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".yaml", ".yml":
		return true
	default:
		return false
	}
}

func cloneStringMap(source map[string]string) map[string]string {
	if source == nil {
		return nil
	}
	clone := make(map[string]string, len(source))
	for key, value := range source {
		clone[key] = value
	}
	return clone
}
