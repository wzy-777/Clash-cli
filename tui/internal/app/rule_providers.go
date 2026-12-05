package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"core"

	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
	"github.com/wzy-777/Clash-cli/tui/internal/customprofile"
)

const maxRuleProviderBytes = 32 << 20

var ruleProviderBehaviors = map[string]bool{"domain": true, "ipcidr": true, "classical": true}
var ruleProviderFormats = map[string]bool{"yaml": true, "text": true, "mrs": true}

func (a *App) RuleProviders() ([]catalog.RuleProvider, error) {
	store, err := a.catalog.Load()
	if err != nil {
		return nil, err
	}
	return append([]catalog.RuleProvider(nil), store.RuleProviders...), nil
}

func (a *App) AddRuleProvider(label, address, behavior, format string) (catalog.RuleProvider, error) {
	id := catalog.NewID()
	entry := catalog.RuleProvider{ID: id, Label: strings.TrimSpace(label)}
	storedURL, info, err := a.prepareRuleProvider(id, address, behavior, format)
	if err != nil {
		return catalog.RuleProvider{}, err
	}
	entry.URL = storedURL
	entry.Behavior = info.Behavior
	entry.Format = info.Format
	if err := a.updateRuleProviders(func(store *catalog.Store) error {
		entry.Label = strings.TrimSpace(label)
		if entry.Label == "" {
			return errors.New("rule provider label is empty")
		}
		entry.Order = catalog.NextOrder(store.RuleProviders, func(item catalog.RuleProvider) int { return item.Order })
		store.RuleProviders = append(store.RuleProviders, entry)
		return catalogValidationError(store)
	}); err != nil {
		return catalog.RuleProvider{}, err
	}
	return entry, nil
}

func (a *App) AddRuleProviderFile(label, path string) (catalog.RuleProvider, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return catalog.RuleProvider{}, err
	}
	if len(data) > maxRuleProviderBytes {
		return catalog.RuleProvider{}, fmt.Errorf("rule provider file is larger than %d MiB", maxRuleProviderBytes>>20)
	}
	return a.AddRuleProvider(label, path, "", "")
}

func (a *App) UpdateRuleProvider(reference, label, address, behavior, format string) (catalog.RuleProvider, error) {
	var updated catalog.RuleProvider
	if err := a.updateRuleProviders(func(store *catalog.Store) error {
		entry := findRuleProvider(store, reference)
		if entry == nil {
			return ruleProviderNotFound(reference)
		}
		label = strings.TrimSpace(label)
		if label == "" {
			return errors.New("rule provider label is empty")
		}
		if label != entry.Label && referencedRuleProviders(store)[entry.Label] {
			return fmt.Errorf("rule provider %q is still referenced by a rule", entry.Label)
		}
		storedURL, info, err := a.prepareRuleProvider(entry.ID, address, behavior, format)
		if err != nil {
			return err
		}
		entry.Label = label
		entry.URL = storedURL
		entry.Behavior = info.Behavior
		entry.Format = info.Format
		updated = *entry
		return catalogValidationError(store)
	}); err != nil {
		return catalog.RuleProvider{}, err
	}
	return updated, nil
}

func (a *App) DeleteRuleProvider(reference string) error {
	return a.updateRuleProviders(func(store *catalog.Store) error {
		entry := findRuleProvider(store, reference)
		if entry == nil {
			return ruleProviderNotFound(reference)
		}
		if referencedRuleProviders(store)[entry.Label] {
			return fmt.Errorf("rule provider %q is still referenced by a rule", entry.Label)
		}
		kept := store.RuleProviders[:0]
		for _, provider := range store.RuleProviders {
			if provider.ID != entry.ID {
				kept = append(kept, provider)
			}
		}
		store.RuleProviders = kept
		_ = os.Remove(ruleProviderCachePath(a.DataDir, entry.ID))
		_ = os.Remove(ruleProviderCachePath(a.DataDir, entry.ID) + ".mrs")
		return nil
	})
}

func (a *App) MoveRuleProvider(reference string, delta int) error {
	if delta == 0 {
		return nil
	}
	return a.updateRuleProviders(func(store *catalog.Store) error {
		entry := findRuleProvider(store, reference)
		if entry == nil {
			return ruleProviderNotFound(reference)
		}
		from := -1
		for index := range store.RuleProviders {
			if store.RuleProviders[index].ID == entry.ID {
				from = index
				break
			}
		}
		to := from + delta
		if to < 0 {
			to = 0
		}
		if to >= len(store.RuleProviders) {
			to = len(store.RuleProviders) - 1
		}
		if !store.MoveRuleProvider(from, to) {
			return errors.New("rule provider cannot be moved")
		}
		return nil
	})
}

func (a *App) SyncRuleProvider(reference string) (catalog.RuleProvider, error) {
	store, err := a.catalog.Load()
	if err != nil {
		return catalog.RuleProvider{}, err
	}
	entry := findRuleProvider(store, reference)
	if entry == nil {
		return catalog.RuleProvider{}, ruleProviderNotFound(reference)
	}
	name := ruleProviderCacheName(entry.ID)
	url := ""
	if customprofile.IsRemoteRuleProviderURL(entry.URL) {
		url = entry.URL
	}
	info, err := a.activeClient().RuleSetCompile(name, url)
	if err != nil {
		return catalog.RuleProvider{}, err
	}
	if info != nil {
		entry.Behavior = info.Behavior
		entry.Format = info.Format
	}
	if err := a.updateRuleProviders(func(store *catalog.Store) error {
		current := findRuleProvider(store, entry.ID)
		if current == nil {
			return ruleProviderNotFound(reference)
		}
		current.Behavior = entry.Behavior
		current.Format = entry.Format
		return nil
	}); err != nil {
		return catalog.RuleProvider{}, err
	}
	if a.Running() {
		_ = a.activeClient().UpdateProvider(entry.Label)
	}
	return *entry, nil
}

func (a *App) PreviewRuleProvider(reference string) (string, error) {
	store, err := a.catalog.Load()
	if err != nil {
		return "", err
	}
	entry := findRuleProvider(store, reference)
	if entry == nil {
		return "", ruleProviderNotFound(reference)
	}
	cachePath := ruleProviderCachePath(a.DataDir, entry.ID)
	if _, err := os.Stat(cachePath); err != nil {
		if customprofile.IsRemoteRuleProviderURL(entry.URL) {
			if _, compileErr := a.activeClient().RuleSetCompile(ruleProviderCacheName(entry.ID), entry.URL); compileErr != nil {
				return "", compileErr
			}
		} else {
			return "", err
		}
	}
	if entry.Format == "mrs" {
		return a.activeClient().RuleSetDump(cachePath)
	}
	data, err := os.ReadFile(cachePath)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (a *App) updateRuleProviders(update func(*catalog.Store) error) error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if a.closed.Load() {
		return ErrClosed
	}
	if _, err := a.catalog.Update(update); err != nil {
		return err
	}
	if !a.running {
		return nil
	}
	return a.reloadLocked()
}

func (a *App) prepareRuleProvider(id, address, behavior, format string) (string, *core.RuleSetInfo, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return "", nil, errors.New("rule provider url is empty")
	}
	behavior = strings.ToLower(strings.TrimSpace(behavior))
	format = strings.ToLower(strings.TrimSpace(format))
	if behavior != "" && !ruleProviderBehaviors[behavior] {
		return "", nil, fmt.Errorf("rule provider behavior %q is invalid", behavior)
	}
	if format != "" && !ruleProviderFormats[format] {
		return "", nil, fmt.Errorf("rule provider format %q is invalid", format)
	}
	storedURL := address
	detect := behavior == "" || format == ""
	if !customprofile.IsRemoteRuleProviderURL(address) {
		data, err := os.ReadFile(address)
		if err != nil {
			return "", nil, err
		}
		if len(data) > maxRuleProviderBytes {
			return "", nil, fmt.Errorf("rule provider file is larger than %d MiB", maxRuleProviderBytes>>20)
		}
		cachePath := ruleProviderCachePath(a.DataDir, id)
		if err := writeFileAtomic(cachePath, data, 0o600); err != nil {
			return "", nil, err
		}
		storedURL = cachePath
	}
	info := &core.RuleSetInfo{Behavior: behavior, Format: format}
	if detect {
		compiled, err := a.activeClient().RuleSetCompile(ruleProviderCacheName(id), func() string {
			if customprofile.IsRemoteRuleProviderURL(address) {
				return address
			}
			return ""
		}())
		if err != nil {
			return "", nil, err
		}
		if compiled != nil {
			if info.Behavior == "" {
				info.Behavior = compiled.Behavior
			}
			if info.Format == "" {
				info.Format = compiled.Format
			}
		}
	}
	if info.Behavior == "" {
		info.Behavior = "domain"
	}
	if info.Format == "" {
		info.Format = "yaml"
	}
	return storedURL, info, nil
}

func findRuleProvider(store *catalog.Store, reference string) *catalog.RuleProvider {
	reference = strings.TrimSpace(reference)
	for index := range store.RuleProviders {
		provider := &store.RuleProviders[index]
		if provider.Label == reference || provider.ID == reference {
			return provider
		}
	}
	return nil
}

func ruleProviderNotFound(reference string) error {
	return fmt.Errorf("rule provider %q not found", reference)
}

func ruleProviderCacheName(id string) string {
	return "rp-" + id
}

func ruleProviderCachePath(dataDir, id string) string {
	return filepath.Join(dataDir, "providers", "rules", ruleProviderCacheName(id))
}
