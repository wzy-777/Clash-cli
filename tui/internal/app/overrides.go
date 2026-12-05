package app

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/chen08209/flclash-tui/internal/catalog"
)

func overrideSection(overrides *catalog.ProfileOverrides, name string) (*catalog.OverrideSection, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "dns":
		return &overrides.DNS, nil
	case "ntp":
		return &overrides.NTP, nil
	case "sniffer":
		return &overrides.Sniffer, nil
	case "tun":
		return &overrides.TUN, nil
	default:
		return nil, fmt.Errorf("unknown override section %q (want dns, ntp, sniffer, or tun)", name)
	}
}

func (a *App) ProfileOverrides(name string) (catalog.ProfileOverrides, error) {
	store, err := a.catalog.Load()
	if err != nil {
		return catalog.ProfileOverrides{}, err
	}
	entry := findCatalogProfile(store, name)
	if entry == nil {
		return catalog.ProfileOverrides{}, profileNotFound(name)
	}
	return entry.Overrides, nil
}

func (a *App) OverrideDocument(name, section string) ([]byte, error) {
	overrides, err := a.ProfileOverrides(name)
	if err != nil {
		return nil, err
	}
	target, err := overrideSection(&overrides, section)
	if err != nil {
		return nil, err
	}
	return yaml.Marshal(overrideValues(*target))
}

func (a *App) ApplyOverrideDocument(name, section string, data []byte) error {
	var values map[string]any
	if err := yaml.Unmarshal(data, &values); err != nil {
		return fmt.Errorf("override document: %w", err)
	}
	if values == nil {
		values = map[string]any{}
	}
	return a.ReplaceProfileOverrideSection(name, section, values)
}

func (a *App) ReplaceProfileOverrideSection(name, section string, values map[string]any) error {
	_, err := a.updateCatalog(func(store *catalog.Store) error {
		entry := findCatalogProfile(store, name)
		if entry == nil {
			return profileNotFound(name)
		}
		target, err := overrideSection(&entry.Overrides, section)
		if err != nil {
			return err
		}
		target.Values = cloneDefinition(values)
		target.Keys = sortedAnyKeys(target.Values)
		return catalogValidationError(store)
	})
	return err
}

func (a *App) SetProfileOverride(name, section, key string, value any) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("override key is empty")
	}
	_, err := a.updateCatalog(func(store *catalog.Store) error {
		entry := findCatalogProfile(store, name)
		if entry == nil {
			return profileNotFound(name)
		}
		target, err := overrideSection(&entry.Overrides, section)
		if err != nil {
			return err
		}
		if target.Values == nil {
			target.Values = map[string]any{}
		}
		target.Values[key] = value
		if !containsString(target.Keys, key) {
			target.Keys = append(target.Keys, key)
			sort.Strings(target.Keys)
		}
		return catalogValidationError(store)
	})
	return err
}

func (a *App) UnsetProfileOverride(name, section, key string) error {
	key = strings.TrimSpace(key)
	_, err := a.updateCatalog(func(store *catalog.Store) error {
		entry := findCatalogProfile(store, name)
		if entry == nil {
			return profileNotFound(name)
		}
		target, err := overrideSection(&entry.Overrides, section)
		if err != nil {
			return err
		}
		delete(target.Values, key)
		kept := target.Keys[:0]
		for _, existing := range target.Keys {
			if existing != key {
				kept = append(kept, existing)
			}
		}
		target.Keys = kept
		return nil
	})
	return err
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
