package catalog

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
)

type Scope string

const (
	ScopeProfile       Scope = "profile"
	ScopeGroup         Scope = "group"
	ScopeRule          Scope = "rule"
	ScopeProxy         Scope = "proxy"
	ScopeDialer        Scope = "dialer"
	ScopeProvider      Scope = "provider"
	ScopeProxyProvider Scope = "proxy_provider"
	ScopeScript        Scope = "script"
	ScopeDNS           Scope = "dns"
	ScopeNTP           Scope = "ntp"
	ScopeSniffer       Scope = "sniffer"
	ScopeTUN           Scope = "tun"
)

type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

type Issue struct {
	Scope    Scope    `json:"scope"`
	ItemID   string   `json:"item_id,omitempty"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
}

var reservedNames = map[string]bool{
	"DIRECT": true, "REJECT": true, "REJECT-DROP": true,
	"COMPATIBLE": true, "PASS": true, "PASS-RULE": true,
}

var validRuleTargets = map[string]bool{
	"DIRECT": true, "REJECT": true, "REJECT-DROP": true,
	"COMPATIBLE": true, "PASS": true, "PASS-RULE": true, "GLOBAL": true,
}

var providerBehaviors = map[string]bool{
	"domain": true, "ipcidr": true, "classical": true,
}

var providerFormats = map[string]bool{
	"yaml": true, "text": true, "mrs": true,
}

func Validate(store *Store) []Issue {
	issues := make([]Issue, 0)
	if store == nil {
		return append(issues, Issue{Scope: ScopeProfile, Severity: SeverityError, Message: "store is empty"})
	}
	if store.Schema != SchemaVersion {
		issues = append(issues, Issue{
			Scope:    ScopeProfile,
			Severity: SeverityError,
			Message:  fmt.Sprintf("store schema is %d, want %d", store.Schema, SchemaVersion),
		})
	}
	if store.Revision < 0 {
		issues = append(issues, Issue{
			Scope:    ScopeProfile,
			Severity: SeverityError,
			Message:  "store revision is negative",
		})
	}

	globalRuleIDs := validateGlobalRules(store, &issues)
	scriptIDs := validateScripts(store, &issues)
	profiles := make(map[string]*Profile, len(store.Profiles))
	profileIDs := make(map[string]bool, len(store.Profiles))
	labels := make(map[string]bool, len(store.Profiles))
	for index := range store.Profiles {
		profile := &store.Profiles[index]
		validateProfile(profile, profileIDs, labels, globalRuleIDs, scriptIDs, &issues)
		if profile.ID != "" {
			profiles[profile.ID] = profile
		}
	}

	groupNamesByProfile := map[string]map[string]bool{}
	proxyNames := customProxyNames(store)
	providerLabels := make(map[string]bool, len(store.RuleProviders))
	for _, provider := range store.RuleProviders {
		providerLabels[provider.Label] = true
	}
	proxyProviderLabels := make(map[string]bool, len(store.ProxyProviders))
	for _, provider := range store.ProxyProviders {
		proxyProviderLabels[provider.Label] = true
	}
	profileProviderLabels := make(map[string]bool, len(store.Profiles))
	for _, profile := range store.Profiles {
		if profile.Type != ProfileTypeCustom {
			profileProviderLabels[profile.Label] = true
		}
	}
	for index := range store.Profiles {
		profile := &store.Profiles[index]
		groups := store.Groups[profile.ID]
		groupNames := make(map[string]bool, len(groups))
		groupNamesByProfile[profile.ID] = groupNames
		validateGroups(profile, groups, groupNames, proxyProviderLabels, profileProviderLabels, &issues)
		rules := store.Rules[profile.ID]
		namedProxies := namedProxyNames(groups, proxyNames)
		validateRules(profile, rules, groupNames, namedProxies, providerLabels, &issues)
		validateSelected(profile, groupNames, &issues)
		validateProfileProviders(profile, &issues)
	}

	for profileID := range store.Groups {
		if profiles[profileID] == nil {
			issues = append(issues, Issue{
				Scope:    ScopeGroup,
				ItemID:   profileID,
				Severity: SeverityError,
				Message:  fmt.Sprintf("groups reference unknown profile %q", profileID),
			})
		}
	}
	for profileID := range store.Rules {
		if profiles[profileID] == nil {
			issues = append(issues, Issue{
				Scope:    ScopeRule,
				ItemID:   profileID,
				Severity: SeverityError,
				Message:  fmt.Sprintf("rules reference unknown profile %q", profileID),
			})
		}
	}

	validateProxies(store, groupNamesByProfile, &issues)
	validateProxyProviders(store, &issues)
	validateRuleProviders(store, &issues)
	validateDialers(store, profiles, groupNamesByProfile, proxyNames, &issues)

	sortIssues(issues)
	return issues
}

func validateGlobalRules(store *Store, issues *[]Issue) map[string]bool {
	providers := make(map[string]bool, len(store.RuleProviders))
	for _, provider := range store.RuleProviders {
		providers[provider.Label] = true
	}
	ids := make(map[string]bool, len(store.GlobalRules))
	for index := range store.GlobalRules {
		rule := &store.GlobalRules[index]
		addIssue := func(message string) {
			*issues = append(*issues, Issue{
				Scope:    ScopeRule,
				ItemID:   rule.ID,
				Severity: SeverityError,
				Message:  message,
			})
		}
		if !ValidID(rule.ID) {
			addIssue(fmt.Sprintf("added rule id %q is invalid", rule.ID))
		} else if ids[rule.ID] {
			addIssue(fmt.Sprintf("added rule id %q is duplicated", rule.ID))
		} else {
			ids[rule.ID] = true
		}
		if err := ValidateAddedRule(rule.Raw, providers); err != nil {
			addIssue(err.Error())
		}
	}
	return ids
}

func validateProfile(profile *Profile, ids, labels, globalRules, scripts map[string]bool, issues *[]Issue) {
	label := strings.TrimSpace(profile.Label)
	addIssue := func(severity Severity, message string) {
		*issues = append(*issues, Issue{
			Scope:    ScopeProfile,
			ItemID:   profile.ID,
			Severity: severity,
			Message:  message,
		})
	}
	if !ValidID(profile.ID) {
		addIssue(SeverityError, fmt.Sprintf("profile id %q is invalid", profile.ID))
	} else if ids[profile.ID] {
		addIssue(SeverityError, fmt.Sprintf("profile id %q is duplicated", profile.ID))
	} else {
		ids[profile.ID] = true
	}
	switch {
	case label == "":
		addIssue(SeverityError, "profile label is empty")
	case len([]rune(label)) > MaxLabelLength:
		addIssue(SeverityError, fmt.Sprintf("profile label is longer than %d characters", MaxLabelLength))
	case labels[label]:
		addIssue(SeverityError, fmt.Sprintf("profile label %q is duplicated", label))
	default:
		labels[label] = true
	}
	switch profile.Type {
	case ProfileTypeFile, ProfileTypeURL:
		if profile.Path == "" {
			addIssue(SeverityError, "profile source path is empty")
		} else if !validProfilePath(profile.Path) {
			addIssue(SeverityError, fmt.Sprintf("profile source path %q is not a safe relative path", profile.Path))
		}
		if profile.Type == ProfileTypeURL && profile.URL == "" {
			addIssue(SeverityError, "url profile has an empty url")
		}
	case ProfileTypeCustom:
		if profile.Path != "" {
			addIssue(SeverityError, "custom profile must not have a source path")
		}
		if profile.URL != "" {
			addIssue(SeverityError, "custom profile must not have a url")
		}
	default:
		addIssue(SeverityError, fmt.Sprintf("profile type %q is invalid", profile.Type))
	}
	switch profile.ExtendType {
	case "", ExtendTypeStandard, ExtendTypeScript:
	default:
		addIssue(SeverityError, fmt.Sprintf("extend type %q is invalid", profile.ExtendType))
	}
	if profile.ScriptID != "" {
		switch {
		case profile.Type == ProfileTypeCustom:
			addIssue(SeverityError, "custom profile must not select a script")
		case !scripts[profile.ScriptID]:
			addIssue(SeverityError, fmt.Sprintf("profile selects unknown script %q", profile.ScriptID))
		}
	}
	if profile.MatchTarget != "" && strings.TrimSpace(profile.MatchTarget) == "" {
		addIssue(SeverityError, "match target is blank")
	}
	disabled := make(map[string]bool, len(profile.DisabledRuleIDs))
	for _, id := range profile.DisabledRuleIDs {
		if disabled[id] {
			addIssue(SeverityError, fmt.Sprintf("disabled rule id %q is duplicated", id))
			continue
		}
		disabled[id] = true
		if !globalRules[id] {
			addIssue(SeverityError, fmt.Sprintf("disabled rule id %q is not an added rule", id))
		}
	}
	validateOverrideSection(ScopeDNS, profile.ID, profile.Overrides.DNS, issues)
	validateOverrideSection(ScopeNTP, profile.ID, profile.Overrides.NTP, issues)
	validateOverrideSection(ScopeSniffer, profile.ID, profile.Overrides.Sniffer, issues)
	validateOverrideSection(ScopeTUN, profile.ID, profile.Overrides.TUN, issues)
}

func validateGroups(profile *Profile, groups []Group, names, proxyProviders, profileProviders map[string]bool, issues *[]Issue) {
	ids := make(map[string]bool, len(groups))
	for index := range groups {
		group := &groups[index]
		addIssue := func(severity Severity, message string) {
			*issues = append(*issues, Issue{
				Scope:    ScopeGroup,
				ItemID:   group.ID,
				Severity: severity,
				Message:  message,
			})
		}
		if !ValidID(group.ID) {
			addIssue(SeverityError, fmt.Sprintf("group id %q is invalid", group.ID))
		} else if ids[group.ID] {
			addIssue(SeverityError, fmt.Sprintf("group id %q is duplicated in profile %q", group.ID, profile.ID))
		} else {
			ids[group.ID] = true
		}
		name, nameOK := definitionString(group.Definition, "name")
		if name == "" || !nameOK {
			addIssue(SeverityError, "group name is required and must be a string")
		} else if reservedNames[name] {
			addIssue(SeverityError, fmt.Sprintf("group name %q is reserved", name))
		} else if names[name] {
			addIssue(SeverityError, fmt.Sprintf("group name %q is duplicated", name))
		} else {
			names[name] = true
		}
		if groupType, ok := definitionString(group.Definition, "type"); !ok || groupType == "" {
			addIssue(SeverityError, "group type is required and must be a string")
		}
		if _, ok := definitionStringList(group.Definition, "proxies"); !ok {
			addIssue(SeverityError, "group proxies must be a list of strings")
		}
		use, ok := definitionStringList(group.Definition, "use")
		if !ok {
			addIssue(SeverityError, "group use must be a list of strings")
		} else if profile.Type == ProfileTypeCustom {
			for _, label := range use {
				if !proxyProviders[label] && !profileProviders[label] {
					addIssue(SeverityError, fmt.Sprintf("group use names unknown proxy provider %q", label))
				}
			}
		}
	}
}

func validateRules(profile *Profile, rules []Rule, groups, proxies, providers map[string]bool, issues *[]Issue) {
	ids := make(map[string]bool, len(rules))
	for index := range rules {
		rule := &rules[index]
		addIssue := func(severity Severity, message string) {
			*issues = append(*issues, Issue{
				Scope:    ScopeRule,
				ItemID:   rule.ID,
				Severity: severity,
				Message:  message,
			})
		}
		if !ValidID(rule.ID) {
			addIssue(SeverityError, fmt.Sprintf("rule id %q is invalid", rule.ID))
		} else if ids[rule.ID] {
			addIssue(SeverityError, fmt.Sprintf("rule id %q is duplicated in profile %q", rule.ID, profile.ID))
		} else {
			ids[rule.ID] = true
		}
		if strings.TrimSpace(rule.Raw) == "" {
			addIssue(SeverityError, "rule is empty")
			continue
		}
		parsed := ParseRule(rule.Raw)
		action := ruleActionField(rule.Raw)
		if !ActionKnown(action) {
			addIssue(SeverityError, fmt.Sprintf("rule action %q is unknown", action))
			continue
		}
		if message := parsed.payloadError(); message != "" {
			addIssue(SeverityError, message)
		}
		if parsed.Action == "SUB-RULE" {
			if profile.Type == ProfileTypeCustom {
				addIssue(SeverityError, "SUB-RULE is not supported for custom profiles")
			}
			if parsed.SubRule == "" {
				addIssue(SeverityError, "SUB-RULE rule has no sub-rule name")
			}
			continue
		}
		if parsed.Target == "" {
			addIssue(SeverityError, "rule target is empty")
		} else if !validRuleTargets[parsed.Target] && !groups[parsed.Target] && !proxies[parsed.Target] {
			addIssue(SeverityError, fmt.Sprintf("rule target %q is not a group, named proxy, or reserved target", parsed.Target))
		}
		if parsed.Action == "RULE-SET" && parsed.RuleProvider == "" {
			addIssue(SeverityError, "RULE-SET rule has no rule provider")
		} else if parsed.Action == "RULE-SET" && !providers[parsed.RuleProvider] {
			addIssue(SeverityError, fmt.Sprintf("RULE-SET rule names unknown provider %q", parsed.RuleProvider))
		}
	}
}

func validateSelected(profile *Profile, groups map[string]bool, issues *[]Issue) {
	names := make([]string, 0, len(profile.Selected))
	for name := range profile.Selected {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, group := range names {
		if !groups[group] {
			*issues = append(*issues, Issue{
				Scope:    ScopeProfile,
				ItemID:   profile.ID,
				Severity: SeverityWarning,
				Message:  fmt.Sprintf("selected map names unknown group %q", group),
			})
		}
		if strings.TrimSpace(profile.Selected[group]) == "" {
			*issues = append(*issues, Issue{
				Scope:    ScopeProfile,
				ItemID:   profile.ID,
				Severity: SeverityWarning,
				Message:  fmt.Sprintf("selected proxy for group %q is empty", group),
			})
		}
	}
}

func validateProfileProviders(profile *Profile, issues *[]Issue) {
	labels := make([]string, 0, len(profile.Overrides.ProxyProviders))
	for label := range profile.Overrides.ProxyProviders {
		labels = append(labels, label)
	}
	sort.Strings(labels)
	for _, label := range labels {
		if strings.TrimSpace(label) == "" {
			*issues = append(*issues, Issue{
				Scope:    ScopeProfile,
				ItemID:   profile.ID,
				Severity: SeverityError,
				Message:  "proxy provider options have an empty label",
			})
			continue
		}
		options := profile.Overrides.ProxyProviders[label]
		if options.HealthCheck.Interval != nil && *options.HealthCheck.Interval < 0 {
			*issues = append(*issues, Issue{
				Scope:    ScopeProfile,
				ItemID:   profile.ID,
				Severity: SeverityError,
				Message:  fmt.Sprintf("proxy provider %q has a negative health-check interval", label),
			})
		}
		if options.HealthCheck.Timeout != nil && *options.HealthCheck.Timeout < 0 {
			*issues = append(*issues, Issue{
				Scope:    ScopeProfile,
				ItemID:   profile.ID,
				Severity: SeverityError,
				Message:  fmt.Sprintf("proxy provider %q has a negative health-check timeout", label),
			})
		}
	}
}

func validateScripts(store *Store, issues *[]Issue) map[string]bool {
	ids := make(map[string]bool, len(store.Scripts))
	labels := make(map[string]bool, len(store.Scripts))
	for index := range store.Scripts {
		script := &store.Scripts[index]
		addIssue := func(severity Severity, message string) {
			*issues = append(*issues, Issue{
				Scope:    ScopeScript,
				ItemID:   script.ID,
				Severity: severity,
				Message:  message,
			})
		}
		if !ValidID(script.ID) {
			addIssue(SeverityError, fmt.Sprintf("script id %q is invalid", script.ID))
		} else if ids[script.ID] {
			addIssue(SeverityError, fmt.Sprintf("script id %q is duplicated", script.ID))
		} else {
			ids[script.ID] = true
		}
		label := strings.TrimSpace(script.Label)
		switch {
		case label == "":
			addIssue(SeverityError, "script label is empty")
		case len([]rune(label)) > MaxLabelLength:
			addIssue(SeverityError, fmt.Sprintf("script label is longer than %d characters", MaxLabelLength))
		case labels[label]:
			addIssue(SeverityError, fmt.Sprintf("script label %q is duplicated", label))
		default:
			labels[label] = true
		}
		if len(script.Content) > MaxScriptBytes {
			addIssue(SeverityError, fmt.Sprintf("script content is larger than %d KiB", MaxScriptBytes>>10))
		}
		if script.URL != "" {
			parsed, err := url.Parse(strings.TrimSpace(script.URL))
			if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
				addIssue(SeverityError, "script url must be an http or https URL")
			}
		}
	}
	return ids
}

func validateProxies(store *Store, groupNamesByProfile map[string]map[string]bool, issues *[]Issue) {
	ids := make(map[string]bool, len(store.Proxies))
	names := make(map[string]bool, len(store.Proxies))
	for index := range store.Proxies {
		proxy := &store.Proxies[index]
		addIssue := func(severity Severity, message string) {
			*issues = append(*issues, Issue{
				Scope:    ScopeProxy,
				ItemID:   proxy.ID,
				Severity: severity,
				Message:  message,
			})
		}
		if !ValidID(proxy.ID) {
			addIssue(SeverityError, fmt.Sprintf("proxy id %q is invalid", proxy.ID))
		} else if ids[proxy.ID] {
			addIssue(SeverityError, fmt.Sprintf("proxy id %q is duplicated", proxy.ID))
		} else {
			ids[proxy.ID] = true
		}
		name, nameOK := definitionString(proxy.Definition, "name")
		if name == "" || !nameOK {
			addIssue(SeverityError, "proxy name is required and must be a string")
		} else if reservedNames[name] || name == "GLOBAL" {
			addIssue(SeverityError, fmt.Sprintf("proxy name %q is reserved", name))
		} else if names[name] {
			addIssue(SeverityError, fmt.Sprintf("proxy name %q is duplicated", name))
		} else {
			names[name] = true
		}
		if proxyType, ok := definitionString(proxy.Definition, "type"); !ok || proxyType == "" {
			addIssue(SeverityError, "proxy type is required and must be a string")
		}
		if name != "" {
			for profileID, groupNames := range groupNamesByProfile {
				if groupNames[name] {
					addIssue(SeverityError, fmt.Sprintf("proxy name %q is also a group name in profile %q", name, profileID))
				}
			}
		}
	}
}

func validateProxyProviders(store *Store, issues *[]Issue) {
	ids := make(map[string]bool, len(store.ProxyProviders))
	labels := make(map[string]bool, len(store.ProxyProviders))
	for index := range store.ProxyProviders {
		provider := &store.ProxyProviders[index]
		addIssue := func(severity Severity, message string) {
			*issues = append(*issues, Issue{
				Scope:    ScopeProxyProvider,
				ItemID:   provider.ID,
				Severity: severity,
				Message:  message,
			})
		}
		if !ValidID(provider.ID) {
			addIssue(SeverityError, fmt.Sprintf("proxy provider id %q is invalid", provider.ID))
		} else if ids[provider.ID] {
			addIssue(SeverityError, fmt.Sprintf("proxy provider id %q is duplicated", provider.ID))
		} else {
			ids[provider.ID] = true
		}
		label := strings.TrimSpace(provider.Label)
		switch {
		case label == "":
			addIssue(SeverityError, "proxy provider label is empty")
		case len([]rune(label)) > MaxLabelLength:
			addIssue(SeverityError, fmt.Sprintf("proxy provider label is longer than %d characters", MaxLabelLength))
		case labels[label]:
			addIssue(SeverityError, fmt.Sprintf("proxy provider label %q is duplicated", label))
		default:
			labels[label] = true
		}
		providerType, ok := definitionString(provider.Definition, "type")
		if !ok || providerType == "" {
			addIssue(SeverityError, "proxy provider type is required and must be a string")
			continue
		}
		switch providerType {
		case "http":
			address, _ := definitionString(provider.Definition, "url")
			parsed, err := url.Parse(strings.TrimSpace(address))
			if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
				addIssue(SeverityError, "http proxy provider url must be an http or https URL")
			}
		case "inline":
			if _, ok := provider.Definition["payload"].([]any); !ok {
				addIssue(SeverityError, "inline proxy provider payload must be a list")
			}
		case "file":
			addIssue(SeverityError, "file proxy providers are not supported; use an http provider")
		default:
			addIssue(SeverityError, fmt.Sprintf("proxy provider type %q is invalid", providerType))
		}
	}
}

func validateRuleProviders(store *Store, issues *[]Issue) {
	ids := make(map[string]bool, len(store.RuleProviders))
	labels := make(map[string]bool, len(store.RuleProviders))
	for index := range store.RuleProviders {
		provider := &store.RuleProviders[index]
		addIssue := func(severity Severity, message string) {
			*issues = append(*issues, Issue{
				Scope:    ScopeProvider,
				ItemID:   provider.ID,
				Severity: severity,
				Message:  message,
			})
		}
		if !ValidID(provider.ID) {
			addIssue(SeverityError, fmt.Sprintf("rule provider id %q is invalid", provider.ID))
		} else if ids[provider.ID] {
			addIssue(SeverityError, fmt.Sprintf("rule provider id %q is duplicated", provider.ID))
		} else {
			ids[provider.ID] = true
		}
		label := strings.TrimSpace(provider.Label)
		switch {
		case label == "":
			addIssue(SeverityError, "rule provider label is empty")
		case len([]rune(label)) > MaxLabelLength:
			addIssue(SeverityError, fmt.Sprintf("rule provider label is longer than %d characters", MaxLabelLength))
		case labels[label]:
			addIssue(SeverityError, fmt.Sprintf("rule provider label %q is duplicated", label))
		default:
			labels[label] = true
		}
		if provider.URL == "" {
			addIssue(SeverityError, "rule provider url is empty")
		}
		if provider.Behavior == "" {
			addIssue(SeverityError, "rule provider behavior is empty")
		} else if !providerBehaviors[provider.Behavior] {
			addIssue(SeverityError, fmt.Sprintf("rule provider behavior %q is invalid", provider.Behavior))
		}
		if provider.Format == "" {
			addIssue(SeverityWarning, "rule provider format is empty")
		} else if !providerFormats[provider.Format] {
			addIssue(SeverityError, fmt.Sprintf("rule provider format %q is invalid", provider.Format))
		}
	}
}

func validateDialers(store *Store, profiles map[string]*Profile, groupNamesByProfile map[string]map[string]bool, proxyNames map[string]bool, issues *[]Issue) {
	for _, dialer := range store.DialerList() {
		addIssue := func(severity Severity, message string) {
			*issues = append(*issues, Issue{
				Scope:    ScopeDialer,
				ItemID:   dialer.ProxyID,
				Severity: severity,
				Message:  message,
			})
		}
		if profiles[dialer.ProfileID] == nil {
			addIssue(SeverityError, fmt.Sprintf("dialer references unknown profile %q", dialer.ProfileID))
			continue
		}
		if strings.TrimSpace(dialer.ProxyID) == "" {
			addIssue(SeverityError, "dialer proxy id is empty")
		}
		if strings.TrimSpace(dialer.Target) == "" {
			addIssue(SeverityError, fmt.Sprintf("dialer target for proxy %q is empty", dialer.ProxyID))
			continue
		}
		if validRuleTargets[dialer.Target] || groupNamesByProfile[dialer.ProfileID][dialer.Target] || proxyNames[dialer.Target] {
			continue
		}
		addIssue(SeverityWarning, fmt.Sprintf("dialer target %q is not a known group or app proxy", dialer.Target))
	}
}

func validateOverrideSection(scope Scope, profileID string, section OverrideSection, issues *[]Issue) {
	addIssue := func(severity Severity, message string) {
		*issues = append(*issues, Issue{
			Scope:    scope,
			ItemID:   profileID,
			Severity: severity,
			Message:  message,
		})
	}
	keys := make(map[string]bool, len(section.Keys))
	for _, key := range section.Keys {
		if strings.TrimSpace(key) == "" {
			addIssue(SeverityError, "override key is empty")
			continue
		}
		if keys[key] {
			addIssue(SeverityError, fmt.Sprintf("override key %q is duplicated", key))
			continue
		}
		keys[key] = true
		if _, ok := section.Values[key]; !ok {
			addIssue(SeverityWarning, fmt.Sprintf("override key %q has no value", key))
		}
	}
	values := make([]string, 0, len(section.Values))
	for key := range section.Values {
		values = append(values, key)
	}
	sort.Strings(values)
	for _, key := range values {
		if !keys[key] {
			addIssue(SeverityWarning, fmt.Sprintf("override value %q has no key", key))
		}
	}
}

func sortIssues(issues []Issue) {
	sort.SliceStable(issues, func(i, j int) bool {
		if issues[i].Scope != issues[j].Scope {
			return issues[i].Scope < issues[j].Scope
		}
		if issues[i].ItemID != issues[j].ItemID {
			return issues[i].ItemID < issues[j].ItemID
		}
		if issues[i].Severity != issues[j].Severity {
			return issues[i].Severity < issues[j].Severity
		}
		return issues[i].Message < issues[j].Message
	})
}

func validProfilePath(value string) bool {
	slashed := filepathToSlash(value)
	if slashed == "" || strings.HasPrefix(slashed, "/") {
		return false
	}
	if len(slashed) >= 2 && slashed[1] == ':' {
		return false
	}
	clean := pathClean(slashed)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return false
	}
	return clean == slashed
}

func pathClean(value string) string {
	parts := strings.Split(value, "/")
	cleaned := make([]string, 0, len(parts))
	for _, part := range parts {
		switch part {
		case "", ".":
			continue
		case "..":
			if len(cleaned) == 0 {
				return ".."
			}
			cleaned = cleaned[:len(cleaned)-1]
		default:
			cleaned = append(cleaned, part)
		}
	}
	if len(cleaned) == 0 {
		return "."
	}
	return strings.Join(cleaned, "/")
}

func definitionString(definition map[string]any, key string) (string, bool) {
	value, ok := definition[key]
	if !ok {
		return "", false
	}
	text, ok := value.(string)
	return text, ok
}

func definitionStringList(definition map[string]any, key string) ([]string, bool) {
	value, ok := definition[key]
	if !ok {
		return nil, true
	}
	switch typed := value.(type) {
	case []string:
		return typed, true
	case []any:
		result := make([]string, 0, len(typed))
		for _, item := range typed {
			text, ok := item.(string)
			if !ok {
				return nil, false
			}
			result = append(result, text)
		}
		return result, true
	default:
		return nil, false
	}
}

// namedProxyNames are the app proxies a profile's groups actually list; a
// rule may target only one of those, since config building injects only them.
func namedProxyNames(groups []Group, proxyNames map[string]bool) map[string]bool {
	named := map[string]bool{}
	for index := range groups {
		members, ok := definitionStringList(groups[index].Definition, "proxies")
		if !ok {
			continue
		}
		for _, member := range members {
			if proxyNames[member] {
				named[member] = true
			}
		}
	}
	return named
}

func customProxyNames(store *Store) map[string]bool {
	names := make(map[string]bool, len(store.Proxies))
	for index := range store.Proxies {
		if name, ok := definitionString(store.Proxies[index].Definition, "name"); ok && name != "" {
			names[name] = true
		}
	}
	return names
}

func ruleActionField(raw string) string {
	action := raw
	if index := strings.IndexByte(action, ','); index >= 0 {
		action = action[:index]
	}
	return strings.ToUpper(strings.TrimSpace(action))
}
