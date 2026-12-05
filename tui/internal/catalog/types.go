// Package catalog stores custom profiles, groups, rules, proxies, dialers,
// and rule providers in a single versioned JSON document.
package catalog

import (
	"encoding/json"
	"path"
	"sort"
	"time"
)

const (
	SchemaVersion = 6

	MaxScriptBytes = 1 << 20

	StoreFileName      = "store.json"
	LockFileName       = "tui.lock"
	ProfilesDirName    = "profiles"
	LegacyProfilesFile = "profiles.json"
	LegacySettingsFile = "settings.json"
)

type ProfileType string

const (
	ProfileTypeFile   ProfileType = "file"
	ProfileTypeURL    ProfileType = "url"
	ProfileTypeCustom ProfileType = "custom"
)

const (
	ExtendTypeStandard = "standard"
	ExtendTypeScript   = "script"
)

type Store struct {
	Schema         int                          `json:"schema"`
	Revision       int64                        `json:"revision"`
	Profiles       []Profile                    `json:"profiles"`
	Groups         map[string][]Group           `json:"groups"`
	Rules          map[string][]Rule            `json:"rules"`
	GlobalRules    []Rule                       `json:"global_rules"`
	Proxies        []CustomProxy                `json:"proxies"`
	ProxyProviders []ProxyProvider              `json:"proxy_providers"`
	Dialers        map[string]map[string]string `json:"dialers"`
	RuleProviders  []RuleProvider               `json:"rule_providers"`
	Scripts        []Script                     `json:"scripts"`
}

// Script content is stored inline so backups and attached clients see it.
type Script struct {
	ID      string    `json:"id"`
	Label   string    `json:"label"`
	Content string    `json:"content"`
	URL     string    `json:"url,omitempty"`
	Updated time.Time `json:"updated,omitzero"`
	Order   int       `json:"order"`
}

type Profile struct {
	ID       string            `json:"id"`
	Label    string            `json:"label"`
	Type     ProfileType       `json:"type"`
	Path     string            `json:"path,omitempty"`
	URL      string            `json:"url,omitempty"`
	Updated  time.Time         `json:"updated,omitzero"`
	Order    int               `json:"order"`
	Selected map[string]string `json:"selected,omitempty"`

	AgeSecretKey       string `json:"age_secret_key,omitempty"`
	AutoUpdate         bool   `json:"auto_update,omitempty"`
	AutoUpdateInterval int    `json:"auto_update_interval,omitempty"`

	ExtendType      string   `json:"extend_type,omitempty"`
	ScriptID        string   `json:"script_id,omitempty"`
	MatchTarget     string   `json:"match_target,omitempty"`
	DisabledRuleIDs []string `json:"disabled_rule_ids,omitempty"`

	Overrides ProfileOverrides `json:"overrides"`
}

func (p Profile) EffectiveExtendType() string {
	if p.ExtendType == "" {
		return ExtendTypeStandard
	}
	return p.ExtendType
}

type ProfileOverrides struct {
	DNS            OverrideSection                 `json:"dns"`
	NTP            OverrideSection                 `json:"ntp"`
	Sniffer        OverrideSection                 `json:"sniffer"`
	TUN            OverrideSection                 `json:"tun"`
	ProxyProviders map[string]ProxyProviderOptions `json:"proxy_providers,omitempty"`
}

type OverrideSection struct {
	Values map[string]any `json:"values"`
	Keys   []string       `json:"keys"`
}

type ProxyProviderOptions struct {
	HealthCheck   ProviderHealthCheck `json:"health-check,omitzero" yaml:"health-check,omitempty"`
	Filter        string              `json:"filter,omitempty" yaml:"filter,omitempty"`
	ExcludeFilter string              `json:"exclude-filter,omitempty" yaml:"exclude-filter,omitempty"`
	Override      ProviderOverride    `json:"override,omitzero" yaml:"override,omitempty"`
}

type ProviderHealthCheck struct {
	URL            string `json:"url,omitempty" yaml:"url,omitempty"`
	Interval       *int   `json:"interval,omitempty" yaml:"interval,omitempty"`
	Timeout        *int   `json:"timeout,omitempty" yaml:"timeout,omitempty"`
	Lazy           *bool  `json:"lazy,omitempty" yaml:"lazy,omitempty"`
	ExpectedStatus string `json:"expected-status,omitempty" yaml:"expected-status,omitempty"`
}

type ProviderOverride struct {
	AdditionalPrefix string `json:"additional-prefix,omitempty" yaml:"additional-prefix,omitempty"`
	AdditionalSuffix string `json:"additional-suffix,omitempty" yaml:"additional-suffix,omitempty"`
	UDP              *bool  `json:"udp,omitempty" yaml:"udp,omitempty"`
	SkipCertVerify   *bool  `json:"skip-cert-verify,omitempty" yaml:"skip-cert-verify,omitempty"`
	IPVersion        string `json:"ip-version,omitempty" yaml:"ip-version,omitempty"`
}

type Group struct {
	ID         string         `json:"id"`
	Order      int            `json:"order"`
	Definition map[string]any `json:"definition"`
}

type Rule struct {
	ID           string `json:"id"`
	Order        int    `json:"order"`
	Raw          string `json:"raw"`
	Action       string `json:"action,omitempty"`
	Content      string `json:"content,omitempty"`
	Target       string `json:"target,omitempty"`
	RuleProvider string `json:"rule_provider,omitempty"`
	SubRule      string `json:"sub_rule,omitempty"`
	NoResolve    bool   `json:"no_resolve,omitempty"`
	Src          bool   `json:"src,omitempty"`
}

type CustomProxy struct {
	ID         string         `json:"id"`
	Order      int            `json:"order"`
	Definition map[string]any `json:"definition"`
}

type ProxyProvider struct {
	ID         string         `json:"id"`
	Label      string         `json:"label"`
	Order      int            `json:"order"`
	Definition map[string]any `json:"definition"`
}

type RuleProvider struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	URL      string `json:"url"`
	Behavior string `json:"behavior"`
	Format   string `json:"format"`
	Order    int    `json:"order"`
}

type Dialer struct {
	ProfileID string
	ProxyID   string
	Target    string
}

func NewStore() *Store {
	return &Store{
		Schema:         SchemaVersion,
		Profiles:       []Profile{},
		Groups:         map[string][]Group{},
		Rules:          map[string][]Rule{},
		GlobalRules:    []Rule{},
		Proxies:        []CustomProxy{},
		ProxyProviders: []ProxyProvider{},
		Dialers:        map[string]map[string]string{},
		RuleProviders:  []RuleProvider{},
		Scripts:        []Script{},
	}
}

func EmptyOverrides() ProfileOverrides {
	return ProfileOverrides{
		DNS:     OverrideSection{Values: map[string]any{}, Keys: []string{}},
		NTP:     OverrideSection{Values: map[string]any{}, Keys: []string{}},
		Sniffer: OverrideSection{Values: map[string]any{}, Keys: []string{}},
		TUN:     OverrideSection{Values: map[string]any{}, Keys: []string{}},
	}
}

// ProfileSourcePath is the relative source path of a file or url profile.
// It is derived from the opaque id, never from the label.
func ProfileSourcePath(id string) string {
	if !ValidID(id) {
		id = legacyProfileID(id)
	}
	return path.Join(ProfilesDirName, id+".yaml")
}

func (s *Store) ProfileByID(id string) *Profile {
	for index := range s.Profiles {
		if s.Profiles[index].ID == id {
			return &s.Profiles[index]
		}
	}
	return nil
}

func (s *Store) ProfileByLabel(label string) *Profile {
	for index := range s.Profiles {
		if s.Profiles[index].Label == label {
			return &s.Profiles[index]
		}
	}
	return nil
}

func (s *Store) ScriptByID(id string) *Script {
	for index := range s.Scripts {
		if s.Scripts[index].ID == id {
			return &s.Scripts[index]
		}
	}
	return nil
}

func (s *Store) ScriptByLabel(label string) *Script {
	for index := range s.Scripts {
		if s.Scripts[index].Label == label {
			return &s.Scripts[index]
		}
	}
	return nil
}

func (s *Store) FindScript(reference string) *Script {
	if script := s.ScriptByLabel(reference); script != nil {
		return script
	}
	return s.ScriptByID(reference)
}

// FindProfile resolves a label first, then an id, then a legacy file stem.
func (s *Store) FindProfile(reference string) *Profile {
	if profile := s.ProfileByLabel(reference); profile != nil {
		return profile
	}
	if profile := s.ProfileByID(reference); profile != nil {
		return profile
	}
	for index := range s.Profiles {
		profile := &s.Profiles[index]
		if profile.Path == "" {
			continue
		}
		base := path.Base(filepathToSlash(profile.Path))
		if base == reference || trimExtension(base) == reference {
			return profile
		}
	}
	return nil
}

func (s *Store) SetDialer(profileID, proxyID, target string) {
	if s.Dialers == nil {
		s.Dialers = map[string]map[string]string{}
	}
	targets := s.Dialers[profileID]
	if targets == nil {
		targets = map[string]string{}
		s.Dialers[profileID] = targets
	}
	targets[proxyID] = target
}

func (s *Store) DeleteDialer(profileID, proxyID string) {
	targets := s.Dialers[profileID]
	if targets == nil {
		return
	}
	delete(targets, proxyID)
	if len(targets) == 0 {
		delete(s.Dialers, profileID)
	}
}

func (s *Store) DialerList() []Dialer {
	profiles := make([]string, 0, len(s.Dialers))
	for profileID := range s.Dialers {
		profiles = append(profiles, profileID)
	}
	sort.Strings(profiles)
	dialers := make([]Dialer, 0)
	for _, profileID := range profiles {
		proxies := make([]string, 0, len(s.Dialers[profileID]))
		for proxyID := range s.Dialers[profileID] {
			proxies = append(proxies, proxyID)
		}
		sort.Strings(proxies)
		for _, proxyID := range proxies {
			dialers = append(dialers, Dialer{
				ProfileID: profileID,
				ProxyID:   proxyID,
				Target:    s.Dialers[profileID][proxyID],
			})
		}
	}
	return dialers
}

func (s *Store) MoveProfile(from, to int) bool {
	return moveItem(s.Profiles, from, to, func(profile *Profile, order int) {
		profile.Order = order
	})
}

func (s *Store) MoveGroup(profileID string, from, to int) bool {
	groups, ok := s.Groups[profileID]
	if !ok {
		return false
	}
	if !moveItem(groups, from, to, func(group *Group, order int) {
		group.Order = order
	}) {
		return false
	}
	s.Groups[profileID] = groups
	return true
}

func (s *Store) MoveGlobalRule(from, to int) bool {
	return moveItem(s.GlobalRules, from, to, func(rule *Rule, order int) {
		rule.Order = order
	})
}

func (s *Store) GlobalRuleByID(id string) *Rule {
	for index := range s.GlobalRules {
		if s.GlobalRules[index].ID == id {
			return &s.GlobalRules[index]
		}
	}
	return nil
}

func (s *Store) MoveRule(profileID string, from, to int) bool {
	rules, ok := s.Rules[profileID]
	if !ok {
		return false
	}
	if !moveItem(rules, from, to, func(rule *Rule, order int) {
		rule.Order = order
	}) {
		return false
	}
	s.Rules[profileID] = rules
	return true
}

func (s *Store) MoveProxy(from, to int) bool {
	return moveItem(s.Proxies, from, to, func(proxy *CustomProxy, order int) {
		proxy.Order = order
	})
}

func (s *Store) MoveRuleProvider(from, to int) bool {
	return moveItem(s.RuleProviders, from, to, func(provider *RuleProvider, order int) {
		provider.Order = order
	})
}

// NextOrder returns one past the highest order in items.
func NextOrder[T any](items []T, orderOf func(T) int) int {
	next := 0
	for _, item := range items {
		if order := orderOf(item); order >= next {
			next = order + 1
		}
	}
	return next
}

func moveItem[T any](items []T, from, to int, setOrder func(*T, int)) bool {
	if from < 0 || from >= len(items) || to < 0 || to >= len(items) {
		return false
	}
	if from != to {
		moved := items[from]
		result := make([]T, 0, len(items))
		result = append(result, items[:from]...)
		result = append(result, items[from+1:]...)
		result = append(result, moved)
		copy(result[to+1:], result[to:])
		result[to] = moved
		copy(items, result)
	}
	for index := range items {
		setOrder(&items[index], index)
	}
	return true
}

func normalize(store *Store) {
	if store == nil {
		return
	}
	store.Schema = SchemaVersion
	if store.Profiles == nil {
		store.Profiles = []Profile{}
	}
	if store.Proxies == nil {
		store.Proxies = []CustomProxy{}
	}
	if store.ProxyProviders == nil {
		store.ProxyProviders = []ProxyProvider{}
	}
	if store.RuleProviders == nil {
		store.RuleProviders = []RuleProvider{}
	}
	if store.Scripts == nil {
		store.Scripts = []Script{}
	}
	if store.Groups == nil {
		store.Groups = map[string][]Group{}
	}
	if store.Rules == nil {
		store.Rules = map[string][]Rule{}
	}
	if store.GlobalRules == nil {
		store.GlobalRules = []Rule{}
	}
	if store.Dialers == nil {
		store.Dialers = map[string]map[string]string{}
	}
	sort.SliceStable(store.Profiles, func(i, j int) bool {
		return lessOrder(store.Profiles[i].Order, store.Profiles[j].Order, store.Profiles[i].ID, store.Profiles[j].ID)
	})
	for index := range store.Profiles {
		store.Profiles[index].Order = index
		normalizeOverrides(&store.Profiles[index].Overrides)
	}
	for profileID, groups := range store.Groups {
		sort.SliceStable(groups, func(i, j int) bool {
			return lessOrder(groups[i].Order, groups[j].Order, groups[i].ID, groups[j].ID)
		})
		for index := range groups {
			groups[index].Order = index
			normalizeDefinition(groups[index].Definition)
		}
		store.Groups[profileID] = groups
	}
	sort.SliceStable(store.GlobalRules, func(i, j int) bool {
		return lessOrder(store.GlobalRules[i].Order, store.GlobalRules[j].Order, store.GlobalRules[i].ID, store.GlobalRules[j].ID)
	})
	for index := range store.GlobalRules {
		store.GlobalRules[index].Order = index
		store.GlobalRules[index].Refresh()
	}
	for profileID, rules := range store.Rules {
		sort.SliceStable(rules, func(i, j int) bool {
			return lessOrder(rules[i].Order, rules[j].Order, rules[i].ID, rules[j].ID)
		})
		for index := range rules {
			rules[index].Order = index
			rules[index].Refresh()
		}
		store.Rules[profileID] = rules
	}
	sort.SliceStable(store.Proxies, func(i, j int) bool {
		return lessOrder(store.Proxies[i].Order, store.Proxies[j].Order, store.Proxies[i].ID, store.Proxies[j].ID)
	})
	for index := range store.Proxies {
		store.Proxies[index].Order = index
		normalizeDefinition(store.Proxies[index].Definition)
	}
	sort.SliceStable(store.ProxyProviders, func(i, j int) bool {
		return lessOrder(store.ProxyProviders[i].Order, store.ProxyProviders[j].Order, store.ProxyProviders[i].ID, store.ProxyProviders[j].ID)
	})
	for index := range store.ProxyProviders {
		store.ProxyProviders[index].Order = index
		normalizeDefinition(store.ProxyProviders[index].Definition)
	}
	sort.SliceStable(store.RuleProviders, func(i, j int) bool {
		return lessOrder(store.RuleProviders[i].Order, store.RuleProviders[j].Order, store.RuleProviders[i].ID, store.RuleProviders[j].ID)
	})
	for index := range store.RuleProviders {
		store.RuleProviders[index].Order = index
	}
	sort.SliceStable(store.Scripts, func(i, j int) bool {
		return lessOrder(store.Scripts[i].Order, store.Scripts[j].Order, store.Scripts[i].ID, store.Scripts[j].ID)
	})
	for index := range store.Scripts {
		store.Scripts[index].Order = index
	}
}

func normalizeOverrides(overrides *ProfileOverrides) {
	normalizeSection(&overrides.DNS)
	normalizeSection(&overrides.NTP)
	normalizeSection(&overrides.Sniffer)
	normalizeSection(&overrides.TUN)
}

func normalizeSection(section *OverrideSection) {
	if section.Values == nil {
		section.Values = map[string]any{}
	}
	if section.Keys == nil {
		section.Keys = []string{}
	}
	for key, value := range section.Values {
		section.Values[key] = normalizeValue(value)
	}
}

func normalizeDefinition(definition map[string]any) {
	for key, value := range definition {
		definition[key] = normalizeValue(value)
	}
}

func normalizeValue(value any) any {
	switch typed := value.(type) {
	case json.Number:
		if integer, err := typed.Int64(); err == nil {
			return integer
		}
		if decimal, err := typed.Float64(); err == nil {
			return decimal
		}
		return typed.String()
	case []any:
		for index := range typed {
			typed[index] = normalizeValue(typed[index])
		}
		return typed
	case map[string]any:
		for key, item := range typed {
			typed[key] = normalizeValue(item)
		}
		return typed
	default:
		return value
	}
}

func lessOrder(leftOrder, rightOrder int, leftID, rightID string) bool {
	if leftOrder != rightOrder {
		return leftOrder < rightOrder
	}
	return leftID < rightID
}
