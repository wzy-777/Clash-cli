package app

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/chen08209/flclash-tui/internal/catalog"
)

func (a *App) AddedRules() ([]catalog.Rule, error) {
	store, err := a.catalog.Load()
	if err != nil {
		return nil, err
	}
	return append([]catalog.Rule(nil), store.GlobalRules...), nil
}

func (a *App) AddAddedRule(raw string) (catalog.Rule, error) {
	var added catalog.Rule
	if err := a.updateAddedRules(func(store *catalog.Store) error {
		raw = strings.TrimSpace(raw)
		if err := validateAddedRule(store, raw); err != nil {
			return err
		}
		added = catalog.Rule{
			ID:    catalog.NewID(),
			Order: catalog.NextOrder(store.GlobalRules, func(item catalog.Rule) int { return item.Order }),
			Raw:   raw,
		}
		added.Refresh()
		store.GlobalRules = append(store.GlobalRules, added)
		return nil
	}); err != nil {
		return catalog.Rule{}, err
	}
	return added, nil
}

func (a *App) UpdateAddedRule(reference, raw string) error {
	return a.updateAddedRules(func(store *catalog.Store) error {
		rule := findGlobalRule(store, reference)
		if rule == nil {
			return fmt.Errorf("added rule %q not found", reference)
		}
		raw = strings.TrimSpace(raw)
		if err := validateAddedRule(store, raw); err != nil {
			return err
		}
		rule.Raw = raw
		rule.Refresh()
		return nil
	})
}

func (a *App) DeleteAddedRule(reference string) error {
	return a.updateAddedRules(func(store *catalog.Store) error {
		rule := findGlobalRule(store, reference)
		if rule == nil {
			return fmt.Errorf("added rule %q not found", reference)
		}
		id := rule.ID
		kept := store.GlobalRules[:0]
		for _, item := range store.GlobalRules {
			if item.ID != id {
				kept = append(kept, item)
			}
		}
		store.GlobalRules = kept
		for index := range store.Profiles {
			profile := &store.Profiles[index]
			disabled := profile.DisabledRuleIDs[:0]
			for _, disabledID := range profile.DisabledRuleIDs {
				if disabledID != id {
					disabled = append(disabled, disabledID)
				}
			}
			profile.DisabledRuleIDs = disabled
		}
		return nil
	})
}

func (a *App) MoveAddedRule(from, to int) error {
	return a.updateAddedRules(func(store *catalog.Store) error {
		if from < 0 || from >= len(store.GlobalRules) {
			return fmt.Errorf("added rule position %d is out of range", from+1)
		}
		if to < 0 || to >= len(store.GlobalRules) {
			return fmt.Errorf("target position %d is out of range", to+1)
		}
		if !store.MoveGlobalRule(from, to) {
			return errors.New("added rule cannot be moved")
		}
		return nil
	})
}

func (a *App) updateAddedRules(update func(*catalog.Store) error) error {
	return a.updateCatalogAndReload(func(store *catalog.Store) error {
		if err := update(store); err != nil {
			return err
		}
		return catalogValidationError(store)
	})
}

func findGlobalRule(store *catalog.Store, reference string) *catalog.Rule {
	if rule := store.GlobalRuleByID(reference); rule != nil {
		return rule
	}
	index, err := strconv.Atoi(strings.TrimSpace(reference))
	if err != nil || index < 1 || index > len(store.GlobalRules) {
		return nil
	}
	return &store.GlobalRules[index-1]
}

func validateAddedRule(store *catalog.Store, raw string) error {
	providers := make(map[string]bool, len(store.RuleProviders))
	for _, provider := range store.RuleProviders {
		providers[provider.Label] = true
	}
	if err := catalog.ValidateAddedRule(raw, providers); err != nil {
		return fmt.Errorf("added rule is invalid: %w", err)
	}
	return nil
}
