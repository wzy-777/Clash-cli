package catalog

import (
	"errors"
	"fmt"
	"strings"
)

// RenameProfileLabel changes a profile's label. Profile references are stored
// by id, so no cross-profile rewrite is needed.
func (s *Store) RenameProfileLabel(profileID, label string) error {
	profile := s.ProfileByID(profileID)
	if profile == nil {
		return fmt.Errorf("profile %q not found", profileID)
	}
	label, err := validLabel(label, "profile label")
	if err != nil {
		return err
	}
	if other := s.ProfileByLabel(label); other != nil && other.ID != profileID {
		return fmt.Errorf("profile label %q is already in use", label)
	}
	profile.Label = label
	return validateRename(s)
}

// RenameProxy renames an app-defined proxy everywhere it is referenced: group
// members, rule targets, dialer targets, and per-profile selections.
func (s *Store) RenameProxy(from, to string) error {
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(to)
	if from == to {
		return nil
	}
	if to == "" {
		return errors.New("proxy name is empty")
	}
	index := s.proxyIndex(from)
	if index < 0 {
		return fmt.Errorf("proxy %q not found", from)
	}
	if s.proxyIndex(to) >= 0 {
		return fmt.Errorf("proxy %q already exists", to)
	}
	if reservedNames[to] || to == "GLOBAL" {
		return fmt.Errorf("proxy name %q is reserved", to)
	}
	if s.groupNamed(to) {
		return fmt.Errorf("proxy name %q is already a group name", to)
	}
	s.Proxies[index].Definition["name"] = to
	for profileID, groups := range s.Groups {
		renameGroupMembers(groups, from, to)
		s.Groups[profileID] = groups
		renameRuleTargets(s.Rules[profileID], from, to)
	}
	renameRuleTargets(s.GlobalRules, from, to)
	for index := range s.Profiles {
		renameSelected(&s.Profiles[index], "", from, to)
	}
	for profileID, targets := range s.Dialers {
		for proxyID, target := range targets {
			if target == from {
				targets[proxyID] = to
			}
		}
		s.Dialers[profileID] = targets
	}
	return validateRename(s)
}

// RenameGroup renames a group in one profile and rewrites that profile's
// members, rules, selections, and dialer targets.
func (s *Store) RenameGroup(profileID, from, to string) error {
	profile := s.ProfileByID(profileID)
	if profile == nil {
		return fmt.Errorf("profile %q not found", profileID)
	}
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(to)
	if from == to {
		return nil
	}
	if to == "" {
		return errors.New("group name is empty")
	}
	if reservedNames[to] || to == "GLOBAL" {
		return fmt.Errorf("group name %q is reserved", to)
	}
	groups := s.Groups[profileID]
	index := -1
	for candidate := range groups {
		if name, _ := groups[candidate].Definition["name"].(string); name == from {
			index = candidate
			break
		}
	}
	if index < 0 {
		return fmt.Errorf("group %q not found in profile %q", from, profileID)
	}
	if s.groupNamed(to) || s.proxyIndex(to) >= 0 {
		return fmt.Errorf("group name %q is already in use", to)
	}
	groups[index].Definition["name"] = to
	renameGroupMembers(groups, from, to)
	s.Groups[profileID] = groups
	renameRuleTargets(s.Rules[profileID], from, to)
	renameSelected(profile, from, from, to)
	for proxyID, target := range s.Dialers[profileID] {
		if target == from {
			s.Dialers[profileID][proxyID] = to
		}
	}
	return validateRename(s)
}

// RenameRuleProvider renames a rule provider and every RULE-SET that names it.
func (s *Store) RenameRuleProvider(from, to string) error {
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(to)
	if from == to {
		return nil
	}
	index := -1
	for providerIndex := range s.RuleProviders {
		if s.RuleProviders[providerIndex].Label == from {
			index = providerIndex
			break
		}
	}
	if index < 0 {
		return fmt.Errorf("rule provider %q not found", from)
	}
	label, err := validLabel(to, "rule provider label")
	if err != nil {
		return err
	}
	for providerIndex := range s.RuleProviders {
		if providerIndex != index && s.RuleProviders[providerIndex].Label == label {
			return fmt.Errorf("rule provider label %q is already in use", label)
		}
	}
	s.RuleProviders[index].Label = label
	renameRuleProviderRules := func(rules []Rule) {
		for ruleIndex := range rules {
			rule := &rules[ruleIndex]
			parsed := ParseRule(rule.Raw)
			if parsed.Action != "RULE-SET" || parsed.RuleProvider != from {
				continue
			}
			if raw, changed := replaceRuleField(rule.Raw, 1, label); changed {
				rule.Raw = raw
				rule.Refresh()
			}
		}
	}
	for _, rules := range s.Rules {
		renameRuleProviderRules(rules)
	}
	renameRuleProviderRules(s.GlobalRules)
	return validateRename(s)
}

// RenameProxyProvider renames a proxy provider and every group use and
// per-profile option override that names it.
func (s *Store) RenameProxyProvider(from, to string) error {
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(to)
	if from == to {
		return nil
	}
	index := -1
	for providerIndex := range s.ProxyProviders {
		if s.ProxyProviders[providerIndex].Label == from {
			index = providerIndex
			break
		}
	}
	if index < 0 {
		return fmt.Errorf("proxy provider %q not found", from)
	}
	label, err := validLabel(to, "proxy provider label")
	if err != nil {
		return err
	}
	for providerIndex := range s.ProxyProviders {
		if providerIndex != index && s.ProxyProviders[providerIndex].Label == label {
			return fmt.Errorf("proxy provider label %q is already in use", label)
		}
	}
	s.ProxyProviders[index].Label = label
	for profileID, groups := range s.Groups {
		for groupIndex := range groups {
			renameStringList(groups[groupIndex].Definition, "use", from, label)
		}
		s.Groups[profileID] = groups
	}
	for profileIndex := range s.Profiles {
		profile := &s.Profiles[profileIndex]
		if profile.Overrides.ProxyProviders == nil {
			continue
		}
		options, ok := profile.Overrides.ProxyProviders[from]
		if !ok {
			continue
		}
		delete(profile.Overrides.ProxyProviders, from)
		profile.Overrides.ProxyProviders[label] = options
	}
	return validateRename(s)
}

func (s *Store) proxyIndex(name string) int {
	for index := range s.Proxies {
		if candidate, _ := s.Proxies[index].Definition["name"].(string); candidate == name {
			return index
		}
	}
	return -1
}

func (s *Store) groupNamed(name string) bool {
	for _, groups := range s.Groups {
		for index := range groups {
			if candidate, _ := groups[index].Definition["name"].(string); candidate == name {
				return true
			}
		}
	}
	return false
}

func renameGroupMembers(groups []Group, from, to string) {
	for index := range groups {
		renameStringList(groups[index].Definition, "proxies", from, to)
	}
}

func renameStringList(definition map[string]any, key, from, to string) {
	switch values := definition[key].(type) {
	case []string:
		for index := range values {
			if values[index] == from {
				values[index] = to
			}
		}
	case []any:
		for index := range values {
			if values[index] == from {
				values[index] = to
			}
		}
	}
}

func renameRuleTargets(rules []Rule, from, to string) {
	for index := range rules {
		rule := &rules[index]
		parsed := ParseRule(rule.Raw)
		if parsed.Action == "SUB-RULE" || parsed.Target != from {
			continue
		}
		fields := strings.Split(rule.Raw, ",")
		targetIndex := 2
		switch {
		case parsed.Action == "MATCH":
			targetIndex = 1
		case commaPayloadActions[parsed.Action]:
			targetIndex = len(fields) - 1
		}
		if raw, changed := replaceRuleField(rule.Raw, targetIndex, to); changed {
			rule.Raw = raw
			rule.Refresh()
		}
	}
}

func replaceRuleField(raw string, index int, value string) (string, bool) {
	fields := strings.Split(raw, ",")
	if index < 0 || index >= len(fields) {
		return raw, false
	}
	fields[index] = value
	return strings.Join(fields, ","), true
}

// renameSelected rewrites a per-profile selection map. A group rename moves
// keys; a proxy rename follows values; either can appear in both places.
func renameSelected(profile *Profile, keyFrom, valueFrom, to string) {
	if len(profile.Selected) == 0 {
		return
	}
	if keyFrom != "" {
		if value, ok := profile.Selected[keyFrom]; ok {
			delete(profile.Selected, keyFrom)
			profile.Selected[to] = value
		}
	}
	if valueFrom == "" {
		return
	}
	for group, value := range profile.Selected {
		if value == valueFrom {
			profile.Selected[group] = to
		}
	}
}

func validLabel(label, what string) (string, error) {
	label = strings.TrimSpace(label)
	switch {
	case label == "":
		return "", fmt.Errorf("%s is empty", what)
	case len([]rune(label)) > MaxLabelLength:
		return "", fmt.Errorf("%s is longer than %d characters", what, MaxLabelLength)
	default:
		return label, nil
	}
}

func validateRename(store *Store) error {
	issues := Validate(store)
	messages := make([]string, 0, len(issues))
	for _, issue := range issues {
		if issue.Severity == SeverityError {
			messages = append(messages, issue.Message)
		}
	}
	if len(messages) == 0 {
		return nil
	}
	return fmt.Errorf("rename would leave the catalog invalid: %s", strings.Join(messages, "; "))
}
