// Package customprofile renders the base mihomo YAML of a catalog custom
// profile. runtimecfg.Build applies forced ports, mode, log level, TUN and
// sanitization afterwards, so this package emits only the profile's content.
//
// Catalog validation errors that concern the profile are returned as
// error-severity issues with no YAML; err is reserved for caller mistakes
// such as an unknown profile, a non-custom profile, or a relative ProvidersDir.
package customprofile

import (
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/chen08209/flclash-tui/internal/catalog"
)

type Input struct {
	Store        *catalog.Store
	ProfileID    string
	ProvidersDir string
}

// Build renders the base YAML for a custom profile.
func Build(input Input) (yamlData []byte, issues []catalog.Issue, err error) {
	if input.Store == nil {
		return nil, nil, errors.New("customprofile: store is nil")
	}
	profile := input.Store.ProfileByID(input.ProfileID)
	if profile == nil {
		return nil, nil, fmt.Errorf("customprofile: profile %q not found", input.ProfileID)
	}
	if profile.Type != catalog.ProfileTypeCustom {
		return nil, nil, fmt.Errorf("customprofile: profile %q is %s, not custom", input.ProfileID, profile.Type)
	}
	if input.ProvidersDir != "" && !filepath.IsAbs(input.ProvidersDir) {
		return nil, nil, fmt.Errorf("customprofile: providers dir %q is not absolute", input.ProvidersDir)
	}

	issues = profileIssues(input.Store, input.ProfileID)
	for _, issue := range issues {
		if issue.Severity == catalog.SeverityError {
			return nil, issues, nil
		}
	}
	document, warnings := render(input, profile)
	issues = append(issues, warnings...)
	data, err := yaml.Marshal(document)
	if err != nil {
		return nil, issues, fmt.Errorf("customprofile: encode config: %w", err)
	}
	return data, issues, nil
}

func profileIssues(store *catalog.Store, profileID string) []catalog.Issue {
	groupIDs := itemIDs(store.Groups[profileID], func(group catalog.Group) string { return group.ID })
	ruleIDs := itemIDs(store.Rules[profileID], func(rule catalog.Rule) string { return rule.ID })
	dialerIDs := make(map[string]bool, len(store.Dialers[profileID]))
	for proxyID := range store.Dialers[profileID] {
		dialerIDs[proxyID] = true
	}
	namedNames := namedProxyNames(store.Groups[profileID])
	namedIDs := make(map[string]bool)
	for _, proxy := range store.Proxies {
		name, _ := proxy.Definition["name"].(string)
		if namedNames[name] {
			namedIDs[proxy.ID] = true
		}
	}

	issues := make([]catalog.Issue, 0)
	for _, issue := range catalog.Validate(store) {
		switch issue.Scope {
		case catalog.ScopeProfile, catalog.ScopeDNS, catalog.ScopeNTP, catalog.ScopeSniffer, catalog.ScopeTUN:
			if issue.ItemID == profileID || issue.ItemID == "" {
				issues = append(issues, issue)
			}
		case catalog.ScopeGroup:
			if groupIDs[issue.ItemID] {
				issues = append(issues, issue)
			}
		case catalog.ScopeRule:
			if ruleIDs[issue.ItemID] {
				issues = append(issues, issue)
			}
		case catalog.ScopeDialer:
			if dialerIDs[issue.ItemID] {
				issues = append(issues, issue)
			}
		case catalog.ScopeProxy:
			if namedIDs[issue.ItemID] {
				issues = append(issues, issue)
			}
		case catalog.ScopeProvider:
			issues = append(issues, issue)
		case catalog.ScopeProxyProvider:
			issues = append(issues, issue)
		}
	}
	return issues
}

func render(input Input, profile *catalog.Profile) (map[string]any, []catalog.Issue) {
	groups := orderedGroups(input.Store.Groups[profile.ID])
	named := namedProxyNames(groups)
	issues := make([]catalog.Issue, 0)
	proxies := buildProxies(input.Store, profile.ID, named, groups, &issues)

	document := map[string]any{
		"proxies": proxies,
		"rules":   ruleStrings(input.Store.Rules[profile.ID]),
	}
	if len(groups) > 0 {
		definitions := make([]any, 0, len(groups))
		for _, group := range groups {
			definitions = append(definitions, deepCopy(group.Definition))
		}
		document["proxy-groups"] = definitions
	}
	if len(input.Store.RuleProviders) > 0 {
		document["rule-providers"], issues = buildRuleProviders(input.Store.RuleProviders, input.ProvidersDir, issues)
	}
	if len(input.Store.ProxyProviders) > 0 {
		document["proxy-providers"] = buildProxyProviders(input.Store.ProxyProviders, profile.Overrides.ProxyProviders, &issues)
	}
	for _, section := range []struct {
		key     string
		value   catalog.OverrideSection
		allowed func(string) bool
	}{
		{"dns", profile.Overrides.DNS, nil},
		{"ntp", profile.Overrides.NTP, nil},
		{"sniffer", profile.Overrides.Sniffer, nil},
		{"tun", profile.Overrides.TUN, tunOverrideKey},
	} {
		mapping := overrideMapping(section.value, section.allowed)
		if section.key == "sniffer" {
			uppercaseSniffProtocols(mapping)
		}
		if len(mapping) > 0 {
			document[section.key] = mapping
		}
	}
	return document, issues
}

func buildProxyProviders(providers []catalog.ProxyProvider, options map[string]catalog.ProxyProviderOptions, issues *[]catalog.Issue) map[string]any {
	result := make(map[string]any, len(providers))
	ordered := append([]catalog.ProxyProvider(nil), providers...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Order != ordered[j].Order {
			return ordered[i].Order < ordered[j].Order
		}
		return ordered[i].ID < ordered[j].ID
	})
	applied := make(map[string]bool, len(options))
	for _, provider := range ordered {
		definition, ok := deepCopy(provider.Definition).(map[string]any)
		if !ok {
			definition = map[string]any{}
		}
		if providerOptions, ok := options[provider.Label]; ok {
			catalog.ApplyProxyProviderOptions(definition, providerOptions)
			applied[provider.Label] = true
		}
		result[provider.Label] = definition
	}
	for _, label := range sortedProxyProviderLabels(options) {
		if applied[label] {
			continue
		}
		*issues = append(*issues, catalog.Issue{
			Scope:    catalog.ScopeProfile,
			ItemID:   label,
			Severity: catalog.SeverityWarning,
			Message:  fmt.Sprintf("proxy provider options for %q do not match a declared provider", label),
		})
	}
	return result
}

// appProxiesPayload in lib/providers/state/custom.dart emits only proxies a
// group names and drops a dialer that leads back to its proxy.
func DialerChains(store *catalog.Store, profileID string) map[string]string {
	groups := orderedGroups(store.Groups[profileID])
	named := namedProxyNames(groups)
	chain := make(map[string]string)
	for _, proxy := range orderedProxies(store.Proxies) {
		name, _ := proxy.Definition["name"].(string)
		if !named[name] {
			continue
		}
		if target := strings.TrimSpace(store.Dialers[profileID][proxy.ID]); target != "" {
			chain[name] = target
			continue
		}
		target, _ := proxy.Definition["dialer-proxy"].(string)
		if target = strings.TrimSpace(target); target != "" {
			chain[name] = target
		}
	}
	return chain
}

func LoopingDialers(store *catalog.Store, profileID string) map[string]string {
	chain := DialerChains(store, profileID)
	looping := loopingDialers(store.Groups[profileID], chain)
	if len(looping) == 0 {
		return nil
	}
	result := make(map[string]string, len(looping))
	for name := range looping {
		result[name] = chain[name]
	}
	return result
}

func buildProxies(store *catalog.Store, profileID string, named map[string]bool, groups []catalog.Group, issues *[]catalog.Issue) []any {
	ordered := orderedProxies(store.Proxies)
	chain := DialerChains(store, profileID)
	looping := loopingDialers(groups, chain)
	proxies := make([]any, 0, len(chain))
	for _, proxy := range ordered {
		name, _ := proxy.Definition["name"].(string)
		if !named[name] {
			continue
		}
		definition, ok := deepCopy(proxy.Definition).(map[string]any)
		if !ok {
			definition = make(map[string]any)
		}
		target := chain[name]
		if target != "" {
			if looping[name] {
				*issues = append(*issues, catalog.Issue{
					Scope:    catalog.ScopeDialer,
					ItemID:   proxy.ID,
					Severity: catalog.SeverityWarning,
					Message:  fmt.Sprintf("dialer %q was dropped: it leads back to %q", target, name),
				})
				delete(definition, "dialer-proxy")
			} else {
				definition["dialer-proxy"] = target
			}
		}
		proxies = append(proxies, definition)
	}
	return proxies
}

func namedProxyNames(groups []catalog.Group) map[string]bool {
	named := make(map[string]bool)
	for _, group := range groups {
		for _, name := range stringList(group.Definition["proxies"]) {
			named[name] = true
		}
	}
	return named
}

func buildRuleProviders(providers []catalog.RuleProvider, providersDir string, issues []catalog.Issue) (map[string]any, []catalog.Issue) {
	ordered := append([]catalog.RuleProvider(nil), providers...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return lessOrder(ordered[i].Order, ordered[j].Order, ordered[i].ID, ordered[j].ID)
	})
	result := make(map[string]any, len(ordered))
	for _, provider := range ordered {
		if IsRemoteRuleProviderURL(provider.URL) && providersDir == "" {
			issues = append(issues, catalog.Issue{
				Scope:    catalog.ScopeProvider,
				ItemID:   provider.ID,
				Severity: catalog.SeverityWarning,
				Message:  fmt.Sprintf("rule provider %q has no path: ProvidersDir is not set", provider.Label),
			})
		}
		result[provider.Label] = RuleProviderDefinition(provider, providersDir)
	}
	return result, issues
}

func IsRemoteRuleProviderURL(value string) bool {
	return strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://")
}

func RuleProviderDefinition(provider catalog.RuleProvider, providersDir string) map[string]any {
	if !IsRemoteRuleProviderURL(provider.URL) {
		return map[string]any{
			"type":     "file",
			"path":     provider.URL,
			"behavior": provider.Behavior,
			"format":   provider.Format,
		}
	}
	path := ""
	if providersDir != "" {
		path = ruleProviderPath(providersDir, provider.Label)
	}
	return map[string]any{
		"type":     "http",
		"url":      provider.URL,
		"behavior": provider.Behavior,
		"format":   provider.Format,
		"path":     path,
	}
}

func ruleProviderPath(providersDir, label string) string {
	sum := md5.Sum([]byte("rule-providers/" + label))
	return filepath.Join(providersDir, "rules", hex.EncodeToString(sum[:])+".yaml")
}

func RuleProviderCachePath(providersDir, label string) string {
	return ruleProviderPath(providersDir, label)
}

var tunForcedKeys = map[string]bool{
	"enable":                true,
	"device":                true,
	"stack":                 true,
	"auto-route":            true,
	"auto-detect-interface": true,
	"dns-hijack":            true,
}

func tunOverrideKey(key string) bool {
	first := key
	if index := strings.IndexByte(key, '.'); index >= 0 {
		first = key[:index]
	}
	return !tunForcedKeys[first]
}

func overrideMapping(section catalog.OverrideSection, allowed func(string) bool) map[string]any {
	mapping := make(map[string]any)
	for _, key := range section.Keys {
		if key == "" || (allowed != nil && !allowed(key)) {
			continue
		}
		value, ok := overrideValue(section.Values, key)
		if !ok || isUnset(value) {
			continue
		}
		parts := strings.Split(key, ".")
		if !validPath(parts) {
			continue
		}
		setPath(mapping, parts, deepCopy(value))
	}
	return mapping
}

func overrideValue(values map[string]any, path string) (any, bool) {
	if value, ok := values[path]; ok {
		return value, true
	}
	var current any = values
	for _, part := range strings.Split(path, ".") {
		mapping, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = mapping[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func validPath(parts []string) bool {
	for _, part := range parts {
		if part == "" {
			return false
		}
	}
	return len(parts) > 0
}

func setPath(mapping map[string]any, parts []string, value any) {
	current := mapping
	for _, part := range parts[:len(parts)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			next = make(map[string]any)
			current[part] = next
		}
		current = next
	}
	last := parts[len(parts)-1]
	existing, existingIsMap := current[last].(map[string]any)
	incoming, incomingIsMap := value.(map[string]any)
	if existingIsMap && incomingIsMap {
		mergeMaps(existing, incoming)
		return
	}
	current[last] = value
}

func mergeMaps(dst, src map[string]any) {
	for key, value := range src {
		if existing, ok := dst[key].(map[string]any); ok {
			if incoming, ok := value.(map[string]any); ok {
				mergeMaps(existing, incoming)
				continue
			}
		}
		dst[key] = value
	}
}

func isUnset(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return typed == ""
	case []any:
		return len(typed) == 0
	case []string:
		return len(typed) == 0
	case map[string]any:
		return len(typed) == 0
	default:
		return false
	}
}

func uppercaseSniffProtocols(mapping map[string]any) {
	sniff, ok := mapping["sniff"].(map[string]any)
	if !ok {
		return
	}
	normalized := make(map[string]any, len(sniff))
	for name, value := range sniff {
		normalized[strings.ToUpper(name)] = value
	}
	mapping["sniff"] = normalized
}

func orderedGroups(groups []catalog.Group) []catalog.Group {
	ordered := append([]catalog.Group(nil), groups...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return lessOrder(ordered[i].Order, ordered[j].Order, ordered[i].ID, ordered[j].ID)
	})
	return ordered
}

func orderedProxies(proxies []catalog.CustomProxy) []catalog.CustomProxy {
	ordered := append([]catalog.CustomProxy(nil), proxies...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return lessOrder(ordered[i].Order, ordered[j].Order, ordered[i].ID, ordered[j].ID)
	})
	return ordered
}

func ruleStrings(rules []catalog.Rule) []string {
	ordered := append([]catalog.Rule(nil), rules...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return lessOrder(ordered[i].Order, ordered[j].Order, ordered[i].ID, ordered[j].ID)
	})
	result := make([]string, 0, len(ordered))
	for _, rule := range ordered {
		result = append(result, rule.Raw)
	}
	return result
}

func lessOrder(leftOrder, rightOrder int, leftID, rightID string) bool {
	if leftOrder != rightOrder {
		return leftOrder < rightOrder
	}
	return leftID < rightID
}

func itemIDs[T any](items []T, idOf func(T) string) map[string]bool {
	ids := make(map[string]bool, len(items))
	for _, item := range items {
		ids[idOf(item)] = true
	}
	return ids
}

func sortedProxyProviderLabels(options map[string]catalog.ProxyProviderOptions) []string {
	labels := make([]string, 0, len(options))
	for label := range options {
		labels = append(labels, label)
	}
	sort.Strings(labels)
	return labels
}

func stringList(value any) []string {
	switch typed := value.(type) {
	case []string:
		return typed
	case []any:
		result := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok {
				result = append(result, text)
			}
		}
		return result
	default:
		return nil
	}
}

func deepCopy(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		copied := make(map[string]any, len(typed))
		for key, item := range typed {
			copied[key] = deepCopy(item)
		}
		return copied
	case []any:
		copied := make([]any, len(typed))
		for index, item := range typed {
			copied[index] = deepCopy(item)
		}
		return copied
	case []string:
		return append([]string(nil), typed...)
	default:
		return value
	}
}

type dialerGraph struct {
	declared map[string]bool
	members  map[string][]string
	parents  map[string][]string
}

func newDialerGraph(groups []catalog.Group, dialers map[string]string) *dialerGraph {
	graph := &dialerGraph{
		declared: make(map[string]bool),
		members:  make(map[string][]string),
		parents:  make(map[string][]string),
	}
	for _, group := range groups {
		for _, name := range stringList(group.Definition["proxies"]) {
			graph.declared[name] = true
		}
	}
	chained := make(map[string]bool)
	for name, target := range dialers {
		if graph.declared[name] {
			chained[name] = true
			graph.members[name] = []string{target}
		}
	}
	for _, group := range groups {
		name, _ := group.Definition["name"].(string)
		if name == "" {
			continue
		}
		members := append([]string(nil), stringList(group.Definition["proxies"])...)
		if takesEveryProxy(group.Definition) {
			for proxy := range chained {
				members = append(members, proxy)
			}
		}
		graph.members[name] = members
	}
	for name, members := range graph.members {
		for _, member := range members {
			graph.parents[member] = append(graph.parents[member], name)
		}
	}
	return graph
}

// reaches reports whether target can reach proxy through group membership or
// another proxy's dialer, mirroring _DialerGraph.loopsOf.
func (graph *dialerGraph) reaches(proxy, target string) bool {
	if !graph.declared[proxy] {
		return false
	}
	seen := make(map[string]bool)
	pending := append([]string(nil), graph.parents[proxy]...)
	for len(pending) > 0 {
		name := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[name] {
			continue
		}
		seen[name] = true
		pending = append(pending, graph.parents[name]...)
	}
	return seen[target]
}

func loopingDialers(groups []catalog.Group, dialers map[string]string) map[string]bool {
	if len(dialers) == 0 {
		return map[string]bool{}
	}
	graph := newDialerGraph(groups, dialers)
	looping := make(map[string]bool)
	for proxy, target := range dialers {
		if target == proxy || graph.reaches(proxy, target) {
			looping[proxy] = true
		}
	}
	return looping
}

func takesEveryProxy(definition map[string]any) bool {
	include, _ := definition["include-all-proxies"].(bool)
	legacy, _ := definition["include-all"].(bool)
	if !include && !legacy {
		return false
	}
	for _, key := range []string{"filter", "exclude-filter", "exclude-type"} {
		if text, _ := definition[key].(string); text != "" {
			return false
		}
	}
	return true
}
