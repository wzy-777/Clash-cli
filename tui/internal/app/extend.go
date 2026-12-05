package app

import (
	"errors"
	"fmt"
	"strings"

	"github.com/chen08209/flclash-tui/internal/catalog"
)

type ProfileExtendInfo struct {
	ExtendType      string   `json:"extend_type"`
	ScriptID        string   `json:"script_id,omitempty"`
	ScriptLabel     string   `json:"script_label,omitempty"`
	MatchTarget     string   `json:"match_target,omitempty"`
	DisabledRuleIDs []string `json:"disabled_rule_ids,omitempty"`
}

func (a *App) ProfileExtension(reference string) (ProfileExtendInfo, error) {
	store, err := a.catalog.Load()
	if err != nil {
		return ProfileExtendInfo{}, err
	}
	profile := findCatalogProfile(store, reference)
	if profile == nil {
		return ProfileExtendInfo{}, profileNotFound(reference)
	}
	if profile.Type == catalog.ProfileTypeCustom {
		return ProfileExtendInfo{}, errors.New("custom profiles edit their rules in the profile document")
	}
	info := ProfileExtendInfo{
		ExtendType:      profile.EffectiveExtendType(),
		ScriptID:        profile.ScriptID,
		MatchTarget:     profile.MatchTarget,
		DisabledRuleIDs: append([]string(nil), profile.DisabledRuleIDs...),
	}
	if selected := store.ScriptByID(profile.ScriptID); selected != nil {
		info.ScriptLabel = selected.Label
	}
	return info, nil
}

func (a *App) SetProfileExtend(reference, extendType string) error {
	extendType = strings.ToLower(strings.TrimSpace(extendType))
	switch extendType {
	case catalog.ExtendTypeStandard, catalog.ExtendTypeScript:
	default:
		return fmt.Errorf("extend type %q is not standard or script", extendType)
	}
	return a.updateProfileExtension(reference, func(profile *catalog.Profile) error {
		profile.ExtendType = extendType
		return nil
	})
}

func (a *App) SetProfileMatchTarget(reference, target string) error {
	target = strings.TrimSpace(target)
	if target == "-" {
		target = ""
	}
	return a.updateProfileExtension(reference, func(profile *catalog.Profile) error {
		profile.MatchTarget = target
		return nil
	})
}

func (a *App) SetProfileRuleDisabled(reference, ruleReference string, disabled bool) error {
	store, err := a.catalog.Load()
	if err != nil {
		return err
	}
	rule := findGlobalRule(store, ruleReference)
	if rule == nil {
		return fmt.Errorf("added rule %q not found", ruleReference)
	}
	id := rule.ID
	return a.updateProfileExtension(reference, func(profile *catalog.Profile) error {
		return setRuleDisabled(profile, id, disabled)
	})
}

func (a *App) updateProfileExtension(reference string, update func(*catalog.Profile) error) error {
	return a.updateCatalogAndReload(func(store *catalog.Store) error {
		profile := findCatalogProfile(store, reference)
		if profile == nil {
			return profileNotFound(reference)
		}
		if profile.Type == catalog.ProfileTypeCustom {
			return errors.New("custom profiles edit their rules in the profile document")
		}
		if err := update(profile); err != nil {
			return err
		}
		return catalogValidationError(store)
	})
}

func setRuleDisabled(profile *catalog.Profile, id string, disabled bool) error {
	for index, current := range profile.DisabledRuleIDs {
		if current != id {
			continue
		}
		if disabled {
			return nil
		}
		profile.DisabledRuleIDs = append(profile.DisabledRuleIDs[:index], profile.DisabledRuleIDs[index+1:]...)
		return nil
	}
	if !disabled {
		return nil
	}
	profile.DisabledRuleIDs = append(profile.DisabledRuleIDs, id)
	return nil
}
