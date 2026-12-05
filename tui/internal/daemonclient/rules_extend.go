package daemonclient

import (
	"github.com/wzy-777/Clash-cli/tui/internal/app"
	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
	"github.com/wzy-777/Clash-cli/tui/internal/control"
)

func (a *App) ImportCustomProfile(source, label string, replace bool) (app.CustomImportResult, error) {
	var result app.CustomImportResult
	err := a.client.Call(control.MethodProfilesImportCustom, map[string]any{
		"source":  localSourcePath(source),
		"label":   label,
		"replace": replace,
	}, &result)
	if err == nil {
		_, _ = a.ListProfiles()
	}
	return result, err
}

func (a *App) ProfileExtension(name string) (app.ProfileExtendInfo, error) {
	var result app.ProfileExtendInfo
	err := a.client.Call(control.MethodProfilesExtend, map[string]string{"name": name}, &result)
	return result, err
}

func (a *App) SetProfileExtend(name, extendType string) error {
	return a.callStatus(control.MethodProfilesExtendSet, map[string]string{
		"name":        name,
		"extend_type": extendType,
	})
}

func (a *App) SetProfileMatchTarget(name, target string) error {
	return a.callStatus(control.MethodProfilesMatchTarget, map[string]string{
		"name":   name,
		"target": target,
	})
}

func (a *App) SetProfileRuleDisabled(name, ruleID string, disabled bool) error {
	return a.callStatus(control.MethodProfilesRuleDisabled, map[string]any{
		"name":     name,
		"rule_id":  ruleID,
		"disabled": disabled,
	})
}

func (a *App) PreviewProfileRuntime(name string) (app.RuntimePreview, error) {
	var result app.RuntimePreview
	err := a.client.Call(control.MethodProfilesPreview, map[string]string{"name": name}, &result)
	return result, err
}

func (a *App) ProfileDialers(name string) (map[string]string, error) {
	var result map[string]string
	err := a.client.Call(control.MethodProfilesDialers, map[string]string{"name": name}, &result)
	if result == nil {
		result = map[string]string{}
	}
	return result, err
}

func (a *App) SetProfileDialer(name, proxy, target string) error {
	return a.callStatus(control.MethodProfilesDialerSet, map[string]string{
		"name":   name,
		"proxy":  proxy,
		"target": target,
	})
}

func (a *App) UnsetProfileDialer(name, proxy string) error {
	return a.callStatus(control.MethodProfilesDialerUnset, map[string]string{
		"name":  name,
		"proxy": proxy,
	})
}

func (a *App) AddedRules() ([]catalog.Rule, error) {
	var rules []catalog.Rule
	err := a.client.Call(control.MethodRulesAdded, nil, &rules)
	if rules == nil {
		rules = []catalog.Rule{}
	}
	return rules, err
}

func (a *App) AddAddedRule(raw string) (catalog.Rule, error) {
	var rule catalog.Rule
	err := a.client.Call(control.MethodRulesAdd, map[string]string{"raw": raw}, &rule)
	return rule, err
}

func (a *App) UpdateAddedRule(id, raw string) error {
	return a.client.Call(control.MethodRulesUpdate, map[string]string{
		"id":  id,
		"raw": raw,
	}, nil)
}

func (a *App) DeleteAddedRule(id string) error {
	return a.client.Call(control.MethodRulesDelete, map[string]any{
		"id":  id,
		"yes": true,
	}, nil)
}

func (a *App) MoveAddedRule(from, to int) error {
	return a.client.Call(control.MethodRulesMove, map[string]int{
		"from": from,
		"to":   to,
	}, nil)
}
