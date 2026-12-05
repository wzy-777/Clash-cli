package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
)

type CustomImportResult struct {
	Profile  Profile  `json:"profile"`
	Warnings []string `json:"warnings,omitempty"`
}

var customImportSections = []string{
	"proxies", "proxy-groups", "proxy-providers", "rule-providers",
	"rules", "dns", "ntp", "sniffer", "tun",
}

func (a *App) ImportCustomProfile(source, label string, replace bool) (CustomImportResult, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return CustomImportResult{}, errors.New("profile source is empty")
	}
	data, _, suggested, err := a.fetchProfileSource(source, "")
	if err != nil {
		return CustomImportResult{}, err
	}
	config, err := decodeCustomImport(data)
	if err != nil {
		return CustomImportResult{}, err
	}
	store, err := a.catalog.Load()
	if err != nil {
		return CustomImportResult{}, err
	}
	importer := &customImporter{
		store:    store,
		config:   config,
		document: existingCustomDocument(store),
		warnings: []string{},
	}
	if err := importer.parse(); err != nil {
		return CustomImportResult{}, err
	}
	if err := a.validateCustomProxies(importer.importedProxies); err != nil {
		return CustomImportResult{}, err
	}

	requested := strings.TrimSpace(label)
	if requested == "" {
		requested = profileName(source, isRemoteSource(source))
		if strings.TrimSpace(suggested) != "" {
			requested = sanitizeProfileLabel(suggested)
		}
	}
	if len([]rune(requested)) > catalog.MaxLabelLength {
		return CustomImportResult{}, fmt.Errorf("profile label is longer than %d characters", catalog.MaxLabelLength)
	}

	explicit := strings.TrimSpace(label) != ""
	var entry catalog.Profile
	_, err = a.updateCatalog(func(current *catalog.Store) error {
		if explicit {
			if existing := current.ProfileByLabel(requested); existing != nil {
				if existing.Type != catalog.ProfileTypeCustom {
					return fmt.Errorf("profile %q is not a custom profile", requested)
				}
				if !replace {
					return fmt.Errorf("profile %q already exists; pass -yes to replace its document", requested)
				}
				entry = *existing
			}
		}
		if entry.ID == "" {
			entry = catalog.Profile{
				ID:        catalog.NewID(),
				Label:     current.UniqueProfileLabel(requested, "custom", ""),
				Type:      catalog.ProfileTypeCustom,
				Order:     catalog.NextOrder(current.Profiles, func(item catalog.Profile) int { return item.Order }),
				Overrides: catalog.EmptyOverrides(),
			}
			entry.ExtendType = catalog.ExtendTypeStandard
			current.Profiles = append(current.Profiles, entry)
		}
		if err := applyCustomDocument(current, entry.ID, importer.document); err != nil {
			return err
		}
		if err := catalogValidationError(current); err != nil {
			return err
		}
		entry = *current.ProfileByID(entry.ID)
		return nil
	})
	if err != nil {
		return CustomImportResult{}, err
	}
	if err := a.saveProfileMetadata(entry.Label, "", entry.Updated, SubscriptionInfo{}); err != nil {
		return CustomImportResult{}, err
	}
	return CustomImportResult{
		Profile:  Profile{ID: entry.ID, Name: entry.Label, Custom: true, Updated: entry.Updated},
		Warnings: importer.warnings,
	}, nil
}

type customImporter struct {
	store    *catalog.Store
	config   map[string]any
	document customProfileDocument
	warnings []string

	importedProxies []map[string]any
	proxyNames      map[string]string
	groupNames      map[string]string
	proxyProviders  map[string]string
	ruleProviders   map[string]string
	dialers         map[string]string
}

func decodeCustomImport(data []byte) (map[string]any, error) {
	var document map[string]any
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, fmt.Errorf("profile is not valid YAML: %w", err)
	}
	if document == nil {
		return nil, errors.New("profile is empty")
	}
	found := false
	for _, section := range customImportSections {
		if _, ok := document[section]; ok {
			found = true
			break
		}
	}
	if !found {
		return nil, errors.New("config has no proxies, groups, rules, providers, or override sections")
	}
	return document, nil
}

func existingCustomDocument(store *catalog.Store) customProfileDocument {
	document := customProfileDocument{
		Proxies:     []map[string]any{},
		ProxyGroups: []map[string]any{},
		Rules:       []string{},
	}
	for _, proxy := range store.Proxies {
		document.Proxies = append(document.Proxies, cloneDefinition(proxy.Definition))
	}
	for _, provider := range store.RuleProviders {
		document.RuleProviders = append(document.RuleProviders, customRuleProvider{
			Label:    provider.Label,
			URL:      provider.URL,
			Behavior: provider.Behavior,
			Format:   provider.Format,
		})
	}
	for _, provider := range store.ProxyProviders {
		definition := cloneDefinition(provider.Definition)
		definition["label"] = provider.Label
		document.ProxyProviders = append(document.ProxyProviders, definition)
	}
	return document
}

func (i *customImporter) parse() error {
	i.proxyNames = map[string]string{}
	i.groupNames = map[string]string{}
	i.proxyProviders = map[string]string{}
	i.ruleProviders = map[string]string{}
	i.dialers = map[string]string{}
	if err := i.importProxies(); err != nil {
		return err
	}
	if err := i.importProxyProviders(); err != nil {
		return err
	}
	if err := i.importRuleProviders(); err != nil {
		return err
	}
	if err := i.importGroups(); err != nil {
		return err
	}
	if err := i.importRules(); err != nil {
		return err
	}
	i.rewriteDialers()
	i.importOverrides()
	return nil
}

func (i *customImporter) importProxies() error {
	existing := make(map[string]string, len(i.store.Proxies))
	proxyTaken := make(map[string]bool)
	for _, proxy := range i.store.Proxies {
		name, _ := proxy.Definition["name"].(string)
		if name == "" {
			continue
		}
		existing[name] = proxySignature(proxy.Definition)
		proxyTaken[name] = true
	}
	for _, groups := range i.store.Groups {
		for _, group := range groups {
			if name, ok := group.Definition["name"].(string); ok {
				proxyTaken[name] = true
			}
		}
	}
	for _, group := range listOfMaps(i.config["proxy-groups"]) {
		if name, ok := group["name"].(string); ok && strings.TrimSpace(name) != "" {
			proxyTaken[strings.TrimSpace(name)] = true
		}
	}
	for index, raw := range listOfMaps(i.config["proxies"]) {
		name, _ := raw["name"].(string)
		name = strings.TrimSpace(name)
		if name == "" {
			return fmt.Errorf("proxy %d has no name", index+1)
		}
		definition := cloneDefinition(raw)
		dialer, _ := definition["dialer-proxy"].(string)
		delete(definition, "dialer-proxy")
		signature := proxySignature(definition)
		if final, ok := i.proxyNames[name]; ok {
			if existing[final] == signature {
				i.warn("ignored duplicate proxy %q", name)
			} else {
				i.warn("ignored repeated proxy name %q", name)
			}
			continue
		}
		if previous, ok := existing[name]; ok {
			if previous == signature {
				i.proxyNames[name] = name
				if strings.TrimSpace(dialer) != "" {
					i.dialers[name] = strings.TrimSpace(dialer)
				}
				continue
			}
			final := uniqueImportedName(name, proxyTaken)
			definition["name"] = final
			i.proxyNames[name] = final
			i.document.Proxies = append(i.document.Proxies, definition)
			i.importedProxies = append(i.importedProxies, definition)
		} else {
			final := uniqueImportedName(name, proxyTaken)
			definition["name"] = final
			i.proxyNames[name] = final
			i.document.Proxies = append(i.document.Proxies, definition)
			i.importedProxies = append(i.importedProxies, definition)
		}
		if strings.TrimSpace(dialer) != "" {
			i.dialers[i.proxyNames[name]] = strings.TrimSpace(dialer)
		}
	}
	return nil
}

func (i *customImporter) importProxyProviders() error {
	taken := make(map[string]bool, len(i.store.ProxyProviders))
	byURL := make(map[string]string, len(i.store.ProxyProviders))
	for _, provider := range i.store.ProxyProviders {
		taken[provider.Label] = true
		if provider.Definition["type"] == "http" {
			if url, ok := provider.Definition["url"].(string); ok {
				byURL[url] = provider.Label
			}
		}
	}
	providers := mapOf(i.config["proxy-providers"])
	for _, label := range sortedAnyKeys(providers) {
		raw := providers[label]
		definition, ok := raw.(map[string]any)
		if !ok {
			i.warn("dropped proxy provider %q: definition is not a mapping", label)
			continue
		}
		providerType, _ := definition["type"].(string)
		switch providerType {
		case "http":
			url, _ := definition["url"].(string)
			if existing, ok := byURL[url]; ok && url != "" {
				i.proxyProviders[label] = existing
				continue
			}
		case "inline":
		default:
			i.warn("dropped proxy provider %q: type %q is not supported", label, providerType)
			continue
		}
		final := uniqueImportedName(strings.TrimSpace(label), taken)
		i.proxyProviders[label] = final
		clone := cloneDefinition(definition)
		delete(clone, "label")
		clone["label"] = final
		i.document.ProxyProviders = append(i.document.ProxyProviders, clone)
	}
	return nil
}

func (i *customImporter) importRuleProviders() error {
	taken := make(map[string]bool, len(i.store.RuleProviders))
	byURL := make(map[string]string, len(i.store.RuleProviders))
	for _, provider := range i.store.RuleProviders {
		taken[provider.Label] = true
		if customprofileRemoteURL(provider.URL) {
			byURL[provider.URL] = provider.Label
		}
	}
	providers := mapOf(i.config["rule-providers"])
	for _, label := range sortedAnyKeys(providers) {
		raw := providers[label]
		definition, ok := raw.(map[string]any)
		if !ok {
			i.warn("dropped rule provider %q: definition is not a mapping", label)
			continue
		}
		providerType, _ := definition["type"].(string)
		if providerType != "http" {
			i.warn("dropped rule provider %q: type %q is not supported", label, providerType)
			continue
		}
		url, _ := definition["url"].(string)
		if url == "" {
			i.warn("dropped rule provider %q: url is empty", label)
			continue
		}
		if existing, ok := byURL[url]; ok {
			i.ruleProviders[label] = existing
			continue
		}
		behavior, _ := definition["behavior"].(string)
		behavior = strings.ToLower(strings.TrimSpace(behavior))
		if behavior == "" {
			behavior = "domain"
		}
		format, _ := definition["format"].(string)
		format = strings.ToLower(strings.TrimSpace(format))
		if format == "" {
			format = "yaml"
		}
		final := uniqueImportedName(strings.TrimSpace(label), taken)
		i.ruleProviders[label] = final
		i.document.RuleProviders = append(i.document.RuleProviders, customRuleProvider{
			Label:    final,
			URL:      url,
			Behavior: behavior,
			Format:   format,
		})
	}
	return nil
}

func (i *customImporter) importGroups() error {
	rawGroups := listOfMaps(i.config["proxy-groups"])
	groupTaken := make(map[string]bool, len(rawGroups))
	for _, proxy := range i.document.Proxies {
		if name, ok := proxy["name"].(string); ok {
			groupTaken[name] = true
		}
	}
	for _, name := range reservedNamesList() {
		groupTaken[name] = true
	}
	rawNames := make([]string, len(rawGroups))
	seen := make(map[string]bool, len(rawGroups))
	for index, group := range rawGroups {
		name, _ := group["name"].(string)
		name = strings.TrimSpace(name)
		if name == "" {
			return fmt.Errorf("proxy group %d has no name", index+1)
		}
		final := name
		if seen[name] {
			i.warn("renamed repeated proxy group %q", name)
			final = uniqueImportedName(name, groupTaken)
		} else {
			seen[name] = true
			if groupTaken[final] {
				final = uniqueImportedName(final, groupTaken)
			} else {
				groupTaken[final] = true
			}
			i.groupNames[name] = final
		}
		rawNames[index] = final
	}
	names := i.referenceNames()
	providers := i.availableProxyProviders()
	for index, group := range rawGroups {
		definition := cloneDefinition(group)
		definition["name"] = rawNames[index]
		renameDefinitionStrings(definition, "proxies", names)
		if _, ok := definition["use"]; ok {
			kept, dropped := mapKnownReferences(definition["use"], i.proxyProviders, providers)
			definition["use"] = kept
			for _, label := range dropped {
				i.warn("proxy group %q dropped proxy provider %q", rawNames[index], label)
			}
		}
		renameUsePositions(definition, i.proxyProviders, providers)
		if selected, ok := definition["default-selected"].(string); ok {
			definition["default-selected"] = renameReference(selected, names)
		}
		i.document.ProxyGroups = append(i.document.ProxyGroups, definition)
	}
	return nil
}

func (i *customImporter) importRules() error {
	names := i.referenceNames()
	rules, _ := i.config["rules"].([]any)
	for _, raw := range rules {
		value := strings.TrimSpace(fmt.Sprint(raw))
		if value == "" {
			continue
		}
		parsed := catalog.ParseRule(value)
		action := strings.ToUpper(strings.TrimSpace(strings.SplitN(value, ",", 2)[0]))
		if !catalog.ActionKnown(action) {
			return fmt.Errorf("rule %q has an unknown action", value)
		}
		if parsed.Action == "SUB-RULE" {
			i.warn("dropped SUB-RULE rule %q", value)
			continue
		}
		changed := false
		if parsed.Action == "RULE-SET" {
			providers := i.availableRuleProviders()
			final, ok := i.ruleProviders[parsed.RuleProvider]
			if !ok {
				final = parsed.RuleProvider
			}
			if !providers[final] {
				i.warn("dropped rule %q: rule provider %q is not available", value, parsed.RuleProvider)
				continue
			}
			if final != parsed.RuleProvider {
				parsed.RuleProvider = final
				changed = true
			}
		}
		target := parsed.Target
		if parsed.Action == "SUB-RULE" {
			target = parsed.SubRule
		}
		if final := renameReference(target, names); final != target {
			if parsed.Action == "SUB-RULE" {
				parsed.SubRule = final
			} else {
				parsed.Target = final
			}
			changed = true
		}
		if changed {
			value = parsed.RawValue()
		}
		i.document.Rules = append(i.document.Rules, value)
	}
	return nil
}

func (i *customImporter) rewriteDialers() {
	if len(i.dialers) == 0 {
		return
	}
	names := i.referenceNames()
	i.document.Dialers = make(map[string]string, len(i.dialers))
	for proxy, target := range i.dialers {
		i.document.Dialers[proxy] = renameReference(target, names)
	}
}

func (i *customImporter) importOverrides() {
	for _, section := range []struct {
		key    string
		target **map[string]any
	}{
		{"dns", &i.document.DNS},
		{"ntp", &i.document.NTP},
		{"sniffer", &i.document.Sniffer},
		{"tun", &i.document.TUN},
	} {
		values, ok := i.config[section.key].(map[string]any)
		if !ok {
			continue
		}
		clone := cloneDefinition(values)
		*section.target = &clone
	}
}

func (i *customImporter) availableProxyProviders() map[string]bool {
	available := make(map[string]bool, len(i.store.ProxyProviders)+len(i.proxyProviders))
	for _, provider := range i.store.ProxyProviders {
		available[provider.Label] = true
	}
	for _, label := range i.proxyProviders {
		available[label] = true
	}
	return available
}

func (i *customImporter) availableRuleProviders() map[string]bool {
	available := make(map[string]bool, len(i.store.RuleProviders)+len(i.ruleProviders))
	for _, provider := range i.store.RuleProviders {
		available[provider.Label] = true
	}
	for _, label := range i.ruleProviders {
		available[label] = true
	}
	return available
}

func (i *customImporter) referenceNames() map[string]string {
	names := make(map[string]string, len(i.proxyNames)+len(i.groupNames))
	for from, to := range i.proxyNames {
		names[from] = to
	}
	for from, to := range i.groupNames {
		names[from] = to
	}
	return names
}

func (i *customImporter) warn(format string, args ...any) {
	i.warnings = append(i.warnings, fmt.Sprintf(format, args...))
}

func proxySignature(definition map[string]any) string {
	clone := cloneDefinition(definition)
	delete(clone, "name")
	delete(clone, "dialer-proxy")
	data, _ := json.Marshal(clone)
	return string(data)
}

func listOfMaps(value any) []map[string]any {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	result := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if mapping, ok := item.(map[string]any); ok {
			result = append(result, mapping)
		}
	}
	return result
}

func mapOf(value any) map[string]any {
	mapping, _ := value.(map[string]any)
	if mapping == nil {
		return map[string]any{}
	}
	return mapping
}

func uniqueImportedName(name string, taken map[string]bool) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "imported"
	}
	if !taken[name] {
		taken[name] = true
		return name
	}
	for index := 2; ; index++ {
		candidate := fmt.Sprintf("%s (%d)", name, index)
		if !taken[candidate] {
			taken[candidate] = true
			return candidate
		}
	}
}

func renameReference(name string, names map[string]string) string {
	if final, ok := names[name]; ok {
		return final
	}
	return name
}

func renameDefinitionStrings(definition map[string]any, key string, names map[string]string) {
	if _, ok := definition[key]; !ok {
		return
	}
	values := stringListOf(definition[key])
	for index, value := range values {
		values[index] = renameReference(value, names)
	}
	definition[key] = values
}

func mapKnownReferences(value any, names map[string]string, available map[string]bool) ([]string, []string) {
	values := stringListOf(value)
	kept := make([]string, 0, len(values))
	dropped := make([]string, 0)
	for _, item := range values {
		final := renameReference(item, names)
		if available[final] {
			kept = append(kept, final)
		} else {
			dropped = append(dropped, item)
		}
	}
	return kept, dropped
}

func renameUsePositions(definition map[string]any, names map[string]string, providers map[string]bool) {
	raw, ok := definition["use-position"].(map[string]any)
	if !ok {
		return
	}
	renamed := make(map[string]any, len(raw))
	for key, value := range raw {
		final := renameReference(key, names)
		if providers[final] {
			renamed[final] = value
		}
	}
	definition["use-position"] = renamed
}

func stringListOf(value any) []string {
	switch typed := value.(type) {
	case []string:
		return append([]string(nil), typed...)
	case []any:
		result := make([]string, 0, len(typed))
		for _, item := range typed {
			result = append(result, fmt.Sprint(item))
		}
		return result
	default:
		return nil
	}
}

func reservedNamesList() []string {
	return []string{"DIRECT", "REJECT", "REJECT-DROP", "COMPATIBLE", "PASS", "PASS-RULE", "GLOBAL"}
}

func customprofileRemoteURL(value string) bool {
	return strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://")
}
