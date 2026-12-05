package runtimecfg

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/chen08209/flclash-tui/internal/catalog"
	"github.com/chen08209/flclash-tui/internal/customprofile"
)

func applyProxyProviderOptions(document map[string]any, options map[string]catalog.ProxyProviderOptions) []Issue {
	if len(options) == 0 {
		return nil
	}
	providers, ok := document["proxy-providers"].(map[string]any)
	if !ok {
		providers = map[string]any{}
	}
	issues := make([]Issue, 0)
	labels := make([]string, 0, len(options))
	for label := range options {
		labels = append(labels, label)
	}
	sort.Strings(labels)
	for _, label := range labels {
		provider, ok := providers[label].(map[string]any)
		if !ok {
			issues = append(issues, Issue{
				Section:  "proxy-providers." + label,
				Severity: SeverityWarning,
				Message:  "proxy provider options do not match a declared provider",
			})
			continue
		}
		catalog.ApplyProxyProviderOptions(provider, options[label])
	}
	return issues
}

func applyOverrides(document map[string]any, input Input) {
	if input.Custom {
		mergeSection(document, "dns", baselineOverrideValues(input.Overrides.DNS))
		mergeUnder(document, "tun", input.AppTUN)
	} else {
		mergeSection(document, "dns", filterNormalDNS(input.AppDNS))
		mergeSection(document, "dns", input.Overrides.DNS)
		mergeSection(document, "tun", input.AppTUN)
		mergeSection(document, "tun", input.Overrides.TUN)
	}
	mergeSection(document, "ntp", input.Overrides.NTP)
	mergeSection(document, "sniffer", input.Overrides.Sniffer)
	if sniffer, ok := document["sniffer"].(map[string]any); ok {
		uppercaseSniffProtocols(sniffer)
	}
}

func baselineOverrideValues(values map[string]any) map[string]any {
	filtered := make(map[string]any, 3)
	for _, key := range []string{"enable", "enhanced-mode", "nameserver"} {
		if value, ok := values[key]; ok {
			filtered[key] = value
		}
	}
	return filtered
}

func mergeUnder(document map[string]any, key string, base map[string]any) {
	if len(base) == 0 {
		return
	}
	merged, _ := cloneValue(base).(map[string]any)
	if merged == nil {
		merged = map[string]any{}
	}
	if existing, ok := document[key].(map[string]any); ok {
		deepMerge(merged, existing)
	}
	document[key] = merged
}

func mergeSection(document map[string]any, key string, values map[string]any) {
	if len(values) == 0 {
		return
	}
	base, ok := document[key].(map[string]any)
	if !ok {
		base = map[string]any{}
	}
	deepMerge(base, values)
	document[key] = base
}

func deepMerge(base, override map[string]any) {
	for key, value := range override {
		if nested, ok := value.(map[string]any); ok {
			if existing, ok := base[key].(map[string]any); ok {
				deepMerge(existing, nested)
				continue
			}
		}
		base[key] = cloneValue(value)
	}
}

func cloneValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		clone := make(map[string]any, len(typed))
		for key, item := range typed {
			clone[key] = cloneValue(item)
		}
		return clone
	case []any:
		clone := make([]any, len(typed))
		for index := range typed {
			clone[index] = cloneValue(typed[index])
		}
		return clone
	default:
		return value
	}
}

func uppercaseSniffProtocols(sniffer map[string]any) {
	sniff, ok := sniffer["sniff"].(map[string]any)
	if !ok {
		return
	}
	for protocol, value := range sniff {
		upper := strings.ToUpper(protocol)
		if upper == protocol {
			continue
		}
		delete(sniff, protocol)
		sniff[upper] = value
	}
}

func denyInbounds(document map[string]any) []Issue {
	issues := make([]Issue, 0, 8)
	add := func(section, message string) {
		issues = append(issues, Issue{Section: section, Severity: SeverityWarning, Message: message})
	}

	if clearList(document, "listeners") {
		add("listeners", "profile listeners were removed; the TUI exposes only its mixed-port")
	}
	if clearList(document, "tunnels") {
		add("tunnels", "profile tunnels were removed; the TUI owns its inbounds")
	}
	if clearText(document, "ss-config") {
		add("ss-config", "profile ss-config was removed; the TUI exposes only its mixed-port")
	}
	if clearText(document, "vmess-config") {
		add("vmess-config", "profile vmess-config was removed; the TUI exposes only its mixed-port")
	}
	if disableMap(document, "tuic-server") {
		add("tuic-server", "profile tuic-server was disabled; the TUI exposes only its mixed-port")
	}
	return issues
}

// Host-changing sections stay disabled even when profile inbounds are allowed.
func denyHostChanges(document map[string]any) []Issue {
	issues := make([]Issue, 0, 16)
	add := func(section, message string) {
		issues = append(issues, Issue{Section: section, Severity: SeverityWarning, Message: message})
	}

	if clearNTPWrite(document) {
		add("ntp.write-to-system", "profile ntp.write-to-system was disabled; the TUI does not change the host clock")
	}
	if disableMap(document, "iptables") {
		add("iptables", "profile iptables was disabled; the TUI does not change host firewall rules")
	}
	if clearDNSListen(document) {
		add("dns.listen", "profile dns.listen was cleared; the TUI does not serve DNS on the host")
	}
	for _, key := range controllerKeys {
		if clearText(document, key) {
			add(key, "profile "+key+" was cleared; the TUI owns the core API")
		}
	}
	if clearText(document, "external-ui") {
		add("external-ui", "profile external-ui was cleared; the TUI serves no controller UI")
	}
	if clearText(document, "external-ui-url") {
		add("external-ui-url", "profile external-ui-url was cleared; the TUI serves no controller UI")
	}
	if clearText(document, "secret") {
		add("secret", "profile secret was cleared; the TUI opens no controller")
	}
	if clearList(document, "authentication") {
		add("authentication", "profile authentication was removed; the app owns inbound authentication")
	}
	if clearList(document, "skip-auth-prefixes") {
		add("skip-auth-prefixes", "profile skip-auth-prefixes was removed; it could exempt loopback from authentication")
	}
	return issues
}

var controllerKeys = []string{
	"external-controller",
	"external-controller-tls",
	"external-controller-unix",
	"external-controller-pipe",
}

func clearText(document map[string]any, key string) bool {
	value, exists := document[key]
	if !exists {
		return false
	}
	document[key] = ""
	if value == nil {
		return false
	}
	text, ok := value.(string)
	return !ok || text != ""
}

func clearList(document map[string]any, key string) bool {
	value, exists := document[key]
	if !exists {
		return false
	}
	document[key] = []any{}
	if value == nil {
		return false
	}
	list, ok := value.([]any)
	return !ok || len(list) > 0
}

func disableMap(document map[string]any, key string) bool {
	value, exists := document[key]
	if !exists {
		return false
	}
	mapping, ok := value.(map[string]any)
	if !ok {
		mapping = map[string]any{}
	}
	enabled, _ := mapping["enable"].(bool)
	mapping["enable"] = false
	document[key] = mapping
	return enabled
}

func clearDNSListen(document map[string]any) bool {
	value, exists := document["dns"]
	if !exists {
		return false
	}
	dns, ok := value.(map[string]any)
	if !ok {
		document["dns"] = map[string]any{"listen": ""}
		return value != nil
	}
	raw, exists := dns["listen"]
	if !exists {
		return false
	}
	listen, isText := raw.(string)
	dns["listen"] = ""
	return !isText || listen != ""
}

func clearNTPWrite(document map[string]any) bool {
	value, exists := document["ntp"]
	if !exists {
		return false
	}
	ntp, ok := value.(map[string]any)
	if !ok {
		document["ntp"] = map[string]any{"write-to-system": false}
		return value != nil
	}
	raw, exists := ntp["write-to-system"]
	write, isBool := raw.(bool)
	ntp["write-to-system"] = false
	return (exists && !isBool) || write
}

// Provider paths are rewritten beneath the TUI-owned directory.
func injectStoreProviders(document map[string]any, input Input) []Issue {
	if input.Store == nil {
		return nil
	}
	issues := make([]Issue, 0)
	issues = append(issues, injectProxyProviders(document, input)...)
	issues = append(issues, injectRuleProviders(document, input)...)
	return issues
}

func injectProxyProviders(document map[string]any, input Input) []Issue {
	used := usedProxyProviderLabels(document)
	if len(used) == 0 {
		return nil
	}
	existing, _ := document["proxy-providers"].(map[string]any)
	if existing == nil {
		existing = map[string]any{}
	}
	profiles := nonCustomProfiles(input.Store)
	issues := make([]Issue, 0)
	for _, label := range used {
		if _, exists := existing[label]; exists {
			continue
		}
		if provider := storeProxyProvider(input.Store, label); provider != nil {
			definition, ok := cloneValue(provider.Definition).(map[string]any)
			if !ok {
				definition = map[string]any{}
			}
			confineProviderPath(definition, label, input.ProvidersDir, "proxies")
			existing[label] = definition
			continue
		}
		profile := profiles[label]
		if profile == nil || profile.ID == input.ProfileID {
			continue
		}
		path, ok := profileProviderPath(input.ProfilesDir, profile.Path)
		if !ok {
			issues = append(issues, Issue{
				Section:  "proxy-providers." + label,
				Severity: SeverityWarning,
				Message:  fmt.Sprintf("profile %q has no usable source path for a proxy provider", label),
			})
			continue
		}
		existing[label] = map[string]any{"type": "file", "path": path}
	}
	document["proxy-providers"] = existing
	return issues
}

func injectRuleProviders(document map[string]any, input Input) []Issue {
	labels := usedRuleProviderLabels(document)
	if len(labels) == 0 {
		return nil
	}
	existing, _ := document["rule-providers"].(map[string]any)
	if existing == nil {
		existing = map[string]any{}
	}
	issues := make([]Issue, 0)
	for _, provider := range input.Store.RuleProviders {
		if !labels[provider.Label] {
			continue
		}
		if _, exists := existing[provider.Label]; exists {
			continue
		}
		if customprofile.IsRemoteRuleProviderURL(provider.URL) && input.ProvidersDir == "" {
			issues = append(issues, Issue{
				Section:  "rule-providers." + provider.Label,
				Severity: SeverityWarning,
				Message:  "ProvidersDir is not set, so the provider has no cache path",
			})
		}
		existing[provider.Label] = customprofile.RuleProviderDefinition(provider, input.ProvidersDir)
	}
	document["rule-providers"] = existing
	return issues
}

func usedProxyProviderLabels(document map[string]any) []string {
	groups, _ := document["proxy-groups"].([]any)
	labels := make(map[string]bool)
	for _, value := range groups {
		group, ok := value.(map[string]any)
		if !ok {
			continue
		}
		for _, label := range textList(group["use"]) {
			if label != "" {
				labels[label] = true
			}
		}
	}
	return sortedKeys(labels)
}

func usedRuleProviderLabels(document map[string]any) map[string]bool {
	labels := make(map[string]bool)
	for _, raw := range textList(document["rules"]) {
		fields := strings.Split(raw, ",")
		if len(fields) < 2 || !strings.EqualFold(strings.TrimSpace(fields[0]), "RULE-SET") {
			continue
		}
		if label := strings.TrimSpace(fields[1]); label != "" {
			labels[label] = true
		}
	}
	return labels
}

func nonCustomProfiles(store *catalog.Store) map[string]*catalog.Profile {
	profiles := make(map[string]*catalog.Profile, len(store.Profiles))
	for index := range store.Profiles {
		profile := &store.Profiles[index]
		if profile.Type != catalog.ProfileTypeCustom {
			profiles[profile.Label] = profile
		}
	}
	return profiles
}

func storeProxyProvider(store *catalog.Store, label string) *catalog.ProxyProvider {
	for index := range store.ProxyProviders {
		if store.ProxyProviders[index].Label == label {
			return &store.ProxyProviders[index]
		}
	}
	return nil
}

func profileProviderPath(profilesDir, relative string) (string, bool) {
	if profilesDir == "" || relative == "" {
		return "", false
	}
	clean := filepath.Clean(filepath.FromSlash(relative))
	if clean == "." || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.Join(profilesDir, clean), true
}

func confineProviderPath(provider map[string]any, label, providersDir, kind string) {
	if provider["type"] == "inline" || providersDir == "" {
		return
	}
	key := label
	if address, ok := provider["url"].(string); ok && address != "" {
		key = label + "@" + address
	}
	sum := md5.Sum([]byte(key))
	provider["path"] = filepath.Join(providersDir, kind, hex.EncodeToString(sum[:]))
}

func textList(value any) []string {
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

func sortedKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func confineProviders(document map[string]any, providersDir string) error {
	for _, entry := range []struct {
		section string
		kind    string
	}{
		{"proxy-providers", "proxies"},
		{"rule-providers", "rules"},
	} {
		raw, exists := document[entry.section]
		if !exists {
			continue
		}
		providers, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		for name, value := range providers {
			provider, ok := value.(map[string]any)
			if !ok || provider["type"] == "inline" {
				continue
			}
			if provider["type"] == "file" && pathWithin(provider["path"], providersDir) {
				continue
			}
			if providersDir == "" {
				return fmt.Errorf("profile %s requires ProvidersDir to confine provider paths", entry.section)
			}
			key := entry.section + "/" + name
			if url, ok := provider["url"].(string); ok && url != "" {
				key = name + "@" + url
			}
			sum := md5.Sum([]byte(key))
			provider["path"] = filepath.Join(providersDir, entry.kind, hex.EncodeToString(sum[:]))
		}
	}
	return nil
}

func pathWithin(value any, dir string) bool {
	path, ok := value.(string)
	if !ok || path == "" || dir == "" {
		return false
	}
	relative, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}
