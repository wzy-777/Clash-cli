package app

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
	"github.com/wzy-777/Clash-cli/tui/internal/filelock"
)

const maxProfileBytes = 32 << 20

var (
	profileNameSanitizer = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
	ageHeader            = []byte("age-encryption.org/v1")
	ageArmorHeader       = []byte("-----BEGIN AGE ENCRYPTED FILE-----")
)

type Profile struct {
	ID                 string    `json:"id,omitempty"`
	Name               string    `json:"name"`
	Path               string    `json:"path,omitempty"`
	URL                string    `json:"url,omitempty"`
	Custom             bool      `json:"custom,omitempty"`
	Updated            time.Time `json:"updated,omitempty"`
	Order              int       `json:"order"`
	AgeKey             bool      `json:"age_key,omitempty"`
	AutoUpdate         bool      `json:"auto_update"`
	AutoUpdateInterval int       `json:"auto_update_interval,omitempty"`
	ExtendType         string    `json:"extend_type,omitempty"`
	ScriptID           string    `json:"script_id,omitempty"`
	ScriptLabel        string    `json:"script_label,omitempty"`
	SubscriptionInfo
}

type profileEntry struct {
	URL     string    `json:"url,omitempty"`
	Updated time.Time `json:"updated,omitempty"`
	SubscriptionInfo
}

type profileIndex struct {
	Entries map[string]profileEntry `json:"entries"`
}

func loadProfileIndex(path string) profileIndex {
	index := profileIndex{Entries: map[string]profileEntry{}}
	data, err := os.ReadFile(path)
	if err != nil {
		return index
	}
	if err := json.Unmarshal(data, &index); err != nil || index.Entries == nil {
		return profileIndex{Entries: map[string]profileEntry{}}
	}
	return index
}

func (a *App) saveProfileIndexLocked() error {
	a.stateMu.RLock()
	index := cloneProfileIndex(a.profileIndex)
	a.stateMu.RUnlock()
	return a.withProfileIndex(func(target *profileIndex) {
		*target = index
	})
}

func cloneProfileIndex(index profileIndex) profileIndex {
	clone := profileIndex{Entries: make(map[string]profileEntry, len(index.Entries))}
	for name, entry := range index.Entries {
		clone.Entries[name] = entry
	}
	return clone
}

func (a *App) withProfileIndex(mutate func(*profileIndex)) error {
	lock, err := filelock.Acquire(filepath.Join(a.DataDir, "profiles.lock"))
	if err != nil {
		return err
	}
	defer lock.Close()
	index := loadProfileIndex(a.profileIndexPath)
	mutate(&index)
	data, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomic(a.profileIndexPath, append(data, '\n'), 0o600); err != nil {
		return err
	}
	a.stateMu.Lock()
	a.profileIndex = index
	a.stateMu.Unlock()
	return nil
}

func (a *App) refreshProfileIndex() {
	lock, err := filelock.Acquire(filepath.Join(a.DataDir, "profiles.lock"))
	if err != nil {
		return
	}
	defer lock.Close()
	index := loadProfileIndex(a.profileIndexPath)
	a.stateMu.Lock()
	a.profileIndex = index
	a.stateMu.Unlock()
}

func (a *App) saveProfileMetadata(name, address string, updated time.Time, info SubscriptionInfo) error {
	entry := profileEntry{URL: address, Updated: updated, SubscriptionInfo: info}
	return a.withProfileIndex(func(index *profileIndex) {
		index.Entries[name] = entry
	})
}

func (a *App) forgetProfileMetadata(name string) error {
	return a.withProfileIndex(func(index *profileIndex) {
		delete(index.Entries, name)
	})
}

func (a *App) profileSourcePath(relative string) string {
	absolute := filepath.Join(a.DataDir, filepath.FromSlash(relative))
	rel, err := filepath.Rel(a.DataDir, absolute)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	return absolute
}

func (a *App) ListProfiles() ([]Profile, error) {
	store, err := a.catalog.Load()
	if err != nil {
		return nil, err
	}
	a.refreshProfileIndex()
	a.stateMu.RLock()
	metadata := make(map[string]profileEntry, len(a.profileIndex.Entries))
	for name, entry := range a.profileIndex.Entries {
		metadata[name] = entry
	}
	a.stateMu.RUnlock()

	profiles := make([]Profile, 0, len(store.Profiles))
	for index := range store.Profiles {
		entry := &store.Profiles[index]
		profile := Profile{
			ID:                 entry.ID,
			Name:               entry.Label,
			URL:                entry.URL,
			Updated:            entry.Updated,
			Custom:             entry.Type == catalog.ProfileTypeCustom,
			Order:              entry.Order,
			AgeKey:             entry.AgeSecretKey != "",
			AutoUpdate:         entry.AutoUpdate,
			AutoUpdateInterval: entry.AutoUpdateInterval,
			ExtendType:         entry.EffectiveExtendType(),
			ScriptID:           entry.ScriptID,
		}
		if script := store.ScriptByID(entry.ScriptID); script != nil {
			profile.ScriptLabel = script.Label
		}
		if !profile.Custom && entry.Path != "" {
			profile.Path = a.profileSourcePath(entry.Path)
			if profile.Path == "" {
				return nil, fmt.Errorf("profile %q has an unsafe source path", entry.Label)
			}
		}
		meta := metadata[entry.Label]
		if profile.URL == "" {
			profile.URL = meta.URL
		}
		if profile.Updated.IsZero() {
			profile.Updated = meta.Updated
		}
		profile.SubscriptionInfo = meta.SubscriptionInfo
		profiles = append(profiles, profile)
	}
	sort.SliceStable(profiles, func(i, j int) bool {
		if profiles[i].Order != profiles[j].Order {
			return profiles[i].Order < profiles[j].Order
		}
		return strings.ToLower(profiles[i].Name) < strings.ToLower(profiles[j].Name)
	})
	return profiles, nil
}

func (a *App) FindProfile(name string) (Profile, bool) {
	profiles, err := a.ListProfiles()
	if err != nil {
		return Profile{}, false
	}
	for _, profile := range profiles {
		if profile.Name == name || profile.ID == name {
			return profile, true
		}
		if profile.Path != "" {
			base := filepath.Base(profile.Path)
			if base == name || strings.TrimSuffix(base, filepath.Ext(base)) == name {
				return profile, true
			}
		}
	}
	return Profile{}, false
}

// ImportRequest describes one profile import. Label and AgeSecretKey override
// or supply what cannot be derived from the source.
type ImportRequest struct {
	Source       string
	Label        string
	AgeSecretKey string
}

type ImportOutcome struct {
	Profile Profile
	Err     error
}

// ImportProfiles imports every request in order and reports each result.
func (a *App) ImportProfiles(requests []ImportRequest) []ImportOutcome {
	outcomes := make([]ImportOutcome, 0, len(requests))
	for _, request := range requests {
		profile, err := a.ImportProfileWithOptions(request)
		outcomes = append(outcomes, ImportOutcome{Profile: profile, Err: err})
	}
	return outcomes
}

func (a *App) ImportProfile(source string) (Profile, error) {
	return a.ImportProfileWithOptions(ImportRequest{Source: source})
}

func (a *App) ImportProfileWithOptions(request ImportRequest) (Profile, error) {
	source := strings.TrimSpace(request.Source)
	if source == "" {
		return Profile{}, errors.New("profile source is empty")
	}
	remote := isRemoteSource(source)
	data, info, suggested, err := a.fetchProfileSource(source, request.AgeSecretKey)
	if err != nil {
		return Profile{}, err
	}
	requested := strings.TrimSpace(request.Label)
	explicit := requested != ""
	if !explicit {
		requested = sanitizeProfileLabel(suggested)
	}
	if requested == "" {
		requested = profileName(source, remote)
	}
	if explicit {
		if len([]rune(requested)) > catalog.MaxLabelLength {
			return Profile{}, fmt.Errorf("profile label is longer than %d characters", catalog.MaxLabelLength)
		}
	}

	id := catalog.NewID()
	relative := catalog.ProfileSourcePath(id)
	absolute := a.profileSourcePath(relative)
	if err := writeFileAtomic(absolute, data, 0o600); err != nil {
		return Profile{}, err
	}
	if err := a.validate(absolute); err != nil {
		_ = os.Remove(absolute)
		return Profile{}, err
	}

	settings := a.GetSettings()
	updated := time.Now()
	var entry catalog.Profile
	if _, err := a.updateCatalog(func(store *catalog.Store) error {
		if remote {
			for index := range store.Profiles {
				if store.Profiles[index].URL == source {
					return fmt.Errorf("subscription %q is already imported as %q", source, store.Profiles[index].Label)
				}
			}
		}
		if explicit && store.ProfileByLabel(requested) != nil {
			return fmt.Errorf("profile label %q is already in use", requested)
		}
		kept := store.Profiles[:0]
		for _, existing := range store.Profiles {
			if existing.ID != id && existing.Path != relative {
				kept = append(kept, existing)
			}
		}
		store.Profiles = kept
		entry = catalog.Profile{
			ID:                 id,
			Label:              store.UniqueProfileLabel(requested, "profile", ""),
			Type:               catalog.ProfileTypeFile,
			Path:               relative,
			Updated:            updated,
			Order:              catalog.NextOrder(store.Profiles, func(item catalog.Profile) int { return item.Order }),
			Overrides:          catalog.EmptyOverrides(),
			AgeSecretKey:       strings.TrimSpace(request.AgeSecretKey),
			AutoUpdate:         true,
			AutoUpdateInterval: settings.UpdateInterval,
		}
		if remote {
			entry.Type = catalog.ProfileTypeURL
			entry.URL = source
		}
		store.Profiles = append(store.Profiles, entry)
		return nil
	}); err != nil {
		_ = os.Remove(absolute)
		return Profile{}, err
	}
	profile := Profile{
		ID:                 entry.ID,
		Name:               entry.Label,
		Path:               absolute,
		URL:                entry.URL,
		Updated:            updated,
		Order:              entry.Order,
		AgeKey:             entry.AgeSecretKey != "",
		AutoUpdate:         entry.AutoUpdate,
		AutoUpdateInterval: entry.AutoUpdateInterval,
		SubscriptionInfo:   info,
	}
	return profile, a.saveProfileMetadata(profile.Name, profile.URL, updated, info)
}

func (a *App) UpdateProfile(name string) (profile Profile, err error) {
	if !a.updateRunning.CompareAndSwap(false, true) {
		return Profile{}, ErrUpdateInProgress
	}
	defer a.updateRunning.Store(false)
	defer func() {
		a.publishAppEvent(EventTypeUpdateFinished, AppEvent{Profile: name, Error: errorText(err)})
	}()
	profile, ok := a.FindProfile(name)
	if !ok {
		return Profile{}, profileNotFound(name)
	}
	if profile.Custom || profile.Path == "" {
		return Profile{}, fmt.Errorf("profile %q has no subscription URL", name)
	}
	if profile.URL == "" {
		return Profile{}, fmt.Errorf("profile %q has no subscription URL", name)
	}
	store, err := a.catalog.Load()
	if err != nil {
		return Profile{}, err
	}
	entry := store.ProfileByID(profile.ID)
	if entry == nil {
		return Profile{}, profileNotFound(name)
	}
	ageKey := entry.AgeSecretKey
	data, info, _, err := a.fetchProfileSource(profile.URL, ageKey)
	if err != nil {
		return Profile{}, err
	}
	temp, err := os.CreateTemp(filepath.Dir(profile.Path), ".update-*.yaml")
	if err != nil {
		return Profile{}, err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return Profile{}, err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return Profile{}, err
	}
	if err := temp.Close(); err != nil {
		return Profile{}, err
	}
	if err := a.validate(tempPath); err != nil {
		return Profile{}, err
	}
	if err := os.Rename(tempPath, profile.Path); err != nil {
		return Profile{}, err
	}
	updated := time.Now()
	if _, err := a.updateCatalog(func(store *catalog.Store) error {
		entry := store.ProfileByID(profile.ID)
		if entry == nil {
			return profileNotFound(name)
		}
		entry.Updated = updated
		return nil
	}); err != nil {
		return Profile{}, err
	}
	profile.Updated = updated
	profile.SubscriptionInfo = info
	return profile, a.saveProfileMetadata(profile.Name, profile.URL, updated, info)
}

// MoveProfile moves the profile at position from to position to in the
// user-visible ordering and persists the new order through the catalog lock.
func (a *App) MoveProfile(from, to int) error {
	profiles, err := a.ListProfiles()
	if err != nil {
		return err
	}
	if from < 0 || from >= len(profiles) {
		return fmt.Errorf("profile position %d is out of range", from+1)
	}
	if to < 0 || to >= len(profiles) {
		return fmt.Errorf("target position %d is out of range", to+1)
	}
	if from == to {
		return nil
	}
	movedID := profiles[from].ID
	_, err = a.catalog.Update(func(store *catalog.Store) error {
		index := -1
		for candidate := range store.Profiles {
			if store.Profiles[candidate].ID == movedID {
				index = candidate
				break
			}
		}
		if index < 0 {
			return fmt.Errorf("profile %q not found", movedID)
		}
		if !store.MoveProfile(index, to) {
			return fmt.Errorf("profile position %d is out of range", to+1)
		}
		return nil
	})
	return err
}

// RenameProfile renames a profile label and follows it into the active
// profile setting and the subscription metadata index.
func (a *App) RenameProfile(reference, label string) error {
	profile, ok := a.FindProfile(reference)
	if !ok {
		return profileNotFound(reference)
	}
	if _, err := a.catalog.Update(func(store *catalog.Store) error {
		return store.RenameProfileLabel(profile.ID, label)
	}); err != nil {
		return err
	}
	renamed := strings.TrimSpace(label)
	indexErr := a.withProfileIndex(func(index *profileIndex) {
		entry, ok := index.Entries[profile.Name]
		if !ok {
			return
		}
		delete(index.Entries, profile.Name)
		index.Entries[renamed] = entry
	})
	a.stateMu.Lock()
	changed := a.Settings.ActiveProfile == profile.Name
	if changed {
		a.Settings.ActiveProfile = renamed
	}
	var settingsErr error
	if changed {
		settingsErr = a.Settings.save(a.settingsPath)
	}
	a.stateMu.Unlock()
	return errors.Join(indexErr, settingsErr)
}

// SetProfileURL sets or clears a subscription URL. Clearing turns the profile
// back into a plain file profile.
func (a *App) SetProfileURL(reference, address string) error {
	profile, ok := a.FindProfile(reference)
	if !ok {
		return profileNotFound(reference)
	}
	if profile.Custom {
		return fmt.Errorf("profile %q is a custom profile and cannot have a subscription URL", reference)
	}
	address = strings.TrimSpace(address)
	if address == "-" {
		address = ""
	}
	if address != "" {
		parsed, err := url.Parse(address)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return errors.New("subscription URL must be an http or https URL")
		}
	}
	_, err := a.catalog.Update(func(store *catalog.Store) error {
		if address != "" {
			for index := range store.Profiles {
				entry := &store.Profiles[index]
				if entry.ID != profile.ID && entry.URL == address {
					return fmt.Errorf("subscription %q is already imported as %q", address, entry.Label)
				}
			}
		}
		entry := store.ProfileByID(profile.ID)
		if entry == nil {
			return profileNotFound(reference)
		}
		entry.URL = address
		entry.Type = catalog.ProfileTypeFile
		if address != "" {
			entry.Type = catalog.ProfileTypeURL
		}
		return nil
	})
	return err
}

// SetProfileAgeKey stores or clears the age secret key used to decrypt an
// age-encrypted subscription.
func (a *App) SetProfileAgeKey(reference, key string) error {
	profile, ok := a.FindProfile(reference)
	if !ok {
		return profileNotFound(reference)
	}
	key = strings.TrimSpace(key)
	if key == "-" {
		key = ""
	}
	_, err := a.catalog.Update(func(store *catalog.Store) error {
		entry := store.ProfileByID(profile.ID)
		if entry == nil {
			return profileNotFound(reference)
		}
		entry.AgeSecretKey = key
		return nil
	})
	return err
}

// SetProfileAutoUpdate sets a profile's auto-update flag. A zero interval
// keeps the current per-profile interval.
func (a *App) SetProfileAutoUpdate(reference string, enabled bool, interval int) error {
	if interval < 0 || (interval != 0 && !ValidUpdateInterval(interval)) {
		return fmt.Errorf(
			"update interval must be between %d and %d hours",
			MinUpdateInterval,
			MaxUpdateInterval,
		)
	}
	profile, ok := a.FindProfile(reference)
	if !ok {
		return profileNotFound(reference)
	}
	_, err := a.catalog.Update(func(store *catalog.Store) error {
		entry := store.ProfileByID(profile.ID)
		if entry == nil {
			return profileNotFound(reference)
		}
		entry.AutoUpdate = enabled
		if interval != 0 {
			entry.AutoUpdateInterval = interval
		}
		return nil
	})
	return err
}

func (a *App) DeleteProfile(name string) error {
	profile, ok := a.FindProfile(name)
	if !ok {
		return profileNotFound(name)
	}
	active := a.GetSettings().ActiveProfile == profile.Name
	if active {
		_ = a.Stop()
	}
	trash := ""
	if profile.Path != "" {
		trash = filepath.Join(filepath.Dir(profile.Path), "."+filepath.Base(profile.Path)+".delete-"+profile.ID)
	}
	if _, err := a.updateCatalog(func(store *catalog.Store) error {
		if trash != "" {
			if err := os.Rename(profile.Path, trash); err != nil {
				return err
			}
		}
		kept := store.Profiles[:0]
		for _, entry := range store.Profiles {
			if entry.ID != profile.ID && entry.Label != profile.Name {
				kept = append(kept, entry)
			}
		}
		store.Profiles = kept
		delete(store.Groups, profile.ID)
		delete(store.Rules, profile.ID)
		delete(store.Dialers, profile.ID)
		return nil
	}); err != nil {
		if trash != "" {
			_ = os.Rename(trash, profile.Path)
		}
		return err
	}
	var removeErr error
	if trash != "" {
		if err := os.Remove(trash); err != nil && !errors.Is(err, os.ErrNotExist) {
			removeErr = err
		}
	}
	a.stateMu.Lock()
	delete(a.profileIndex.Entries, profile.Name)
	if active {
		a.Settings.ActiveProfile = ""
	}
	var settingsErr error
	if active {
		settingsErr = a.Settings.save(a.settingsPath)
	}
	cleared := cloneSettings(a.Settings)
	a.stateMu.Unlock()
	if active {
		a.publishSettingsChanged(cleared)
	}
	indexErr := a.forgetProfileMetadata(profile.Name)
	return errors.Join(removeErr, indexErr, settingsErr)
}

func (a *App) CreateCustomProfile(label string) (Profile, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		return Profile{}, errors.New("custom profile label is empty")
	}
	var entry catalog.Profile
	if _, err := a.updateCatalog(func(store *catalog.Store) error {
		entry = catalog.Profile{
			ID:        catalog.NewID(),
			Label:     store.UniqueProfileLabel(label, "custom", ""),
			Type:      catalog.ProfileTypeCustom,
			Updated:   time.Now(),
			Order:     catalog.NextOrder(store.Profiles, func(item catalog.Profile) int { return item.Order }),
			Overrides: catalog.EmptyOverrides(),
		}
		store.Profiles = append(store.Profiles, entry)
		return nil
	}); err != nil {
		return Profile{}, err
	}
	if err := a.saveProfileMetadata(entry.Label, "", entry.Updated, SubscriptionInfo{}); err != nil {
		return Profile{}, err
	}
	return Profile{ID: entry.ID, Name: entry.Label, Custom: true, Updated: entry.Updated}, nil
}

type customProfileDocument struct {
	Proxies        []map[string]any     `yaml:"proxies"`
	ProxyGroups    []map[string]any     `yaml:"proxy-groups"`
	Rules          []string             `yaml:"rules"`
	RuleProviders  []customRuleProvider `yaml:"rule-providers,omitempty"`
	ProxyProviders []map[string]any     `yaml:"proxy-providers,omitempty"`
	Dialers        map[string]string    `yaml:"dialers,omitempty"`
	DNS            *map[string]any      `yaml:"dns,omitempty"`
	NTP            *map[string]any      `yaml:"ntp,omitempty"`
	Sniffer        *map[string]any      `yaml:"sniffer,omitempty"`
	TUN            *map[string]any      `yaml:"tun,omitempty"`
}

type customRuleProvider struct {
	Label    string `yaml:"label"`
	URL      string `yaml:"url"`
	Behavior string `yaml:"behavior"`
	Format   string `yaml:"format"`
}

// ProfileSource is served to attached editors instead of a shared file path.
func (a *App) ProfileSource(name string) ([]byte, error) {
	profile, ok := a.FindProfile(name)
	if !ok {
		return nil, profileNotFound(name)
	}
	if profile.Custom {
		return nil, fmt.Errorf("profile %q is a custom profile", name)
	}
	if profile.Path == "" {
		return nil, fmt.Errorf("profile %q has no source file", name)
	}
	info, err := os.Lstat(profile.Path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("profile source %s is not a regular file", profile.Path)
	}
	return os.ReadFile(profile.Path)
}

func (a *App) ApplyProfileSource(name string, data []byte) error {
	profile, ok := a.FindProfile(name)
	if !ok {
		return profileNotFound(name)
	}
	if profile.Custom {
		return fmt.Errorf("profile %q is a custom profile", name)
	}
	if profile.Path == "" {
		return fmt.Errorf("profile %q has no source file", name)
	}
	if err := validateProfileData(data); err != nil {
		return err
	}
	return writeFileAtomic(profile.Path, data, 0o600)
}

func (a *App) CustomProfileDocument(name string) ([]byte, error) {
	store, entry, err := a.customProfileEntry(name)
	if err != nil {
		return nil, err
	}
	document := customProfileDocument{
		Proxies:     []map[string]any{},
		ProxyGroups: []map[string]any{},
		Rules:       []string{},
	}
	for index := range store.Proxies {
		document.Proxies = append(document.Proxies, cloneDefinition(store.Proxies[index].Definition))
	}
	for _, group := range store.Groups[entry.ID] {
		document.ProxyGroups = append(document.ProxyGroups, cloneDefinition(group.Definition))
	}
	for _, rule := range store.Rules[entry.ID] {
		document.Rules = append(document.Rules, rule.Raw)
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
	if targets := store.Dialers[entry.ID]; len(targets) > 0 {
		names := make(map[string]string, len(store.Proxies))
		for _, proxy := range store.Proxies {
			if name, ok := proxy.Definition["name"].(string); ok {
				names[proxy.ID] = name
			}
		}
		document.Dialers = make(map[string]string, len(targets))
		for proxyID, target := range targets {
			if name := names[proxyID]; name != "" {
				document.Dialers[name] = target
			}
		}
	}
	document.DNS = overrideDocument(entry.Overrides.DNS)
	document.NTP = overrideDocument(entry.Overrides.NTP)
	document.Sniffer = overrideDocument(entry.Overrides.Sniffer)
	document.TUN = overrideDocument(entry.Overrides.TUN)
	return yaml.Marshal(document)
}

func overrideDocument(section catalog.OverrideSection) *map[string]any {
	if len(section.Keys) == 0 && len(section.Values) == 0 {
		return nil
	}
	values := make(map[string]any, len(section.Keys))
	for _, key := range section.Keys {
		if value, ok := section.Values[key]; ok {
			values[key] = cloneValue(value)
		}
	}
	if len(values) == 0 {
		for key, value := range section.Values {
			values[key] = cloneValue(value)
		}
	}
	return &values
}

func (a *App) ApplyCustomProfileDocument(name string, data []byte) error {
	var document customProfileDocument
	decoder := yaml.NewDecoder(strings.NewReader(string(data)))
	decoder.KnownFields(true)
	if err := decoder.Decode(&document); err != nil {
		return fmt.Errorf("custom profile document: %w", err)
	}
	if err := a.validateCustomProxies(document.Proxies); err != nil {
		return err
	}
	_, err := a.updateCatalog(func(store *catalog.Store) error {
		entry := findCatalogProfile(store, name)
		if entry == nil {
			return profileNotFound(name)
		}
		if entry.Type != catalog.ProfileTypeCustom {
			return fmt.Errorf("profile %q is not a custom profile", name)
		}
		applyErr := applyCustomDocument(store, entry.ID, document)
		if applyErr != nil {
			return applyErr
		}
		return catalogValidationError(store)
	})
	return err
}

func applyCustomDocument(store *catalog.Store, profileID string, document customProfileDocument) error {
	oldReferenced := referencedCustomProxies(store, profileID, store.Proxies)

	incoming := make(map[string]catalog.CustomProxy, len(document.Proxies))
	for _, definition := range document.Proxies {
		name, ok := definition["name"].(string)
		name = strings.TrimSpace(name)
		if !ok || name == "" {
			return errors.New("proxy name is required and must be a string")
		}
		if _, exists := incoming[name]; exists {
			return fmt.Errorf("proxy name %q is duplicated", name)
		}
		incoming[name] = catalog.CustomProxy{Definition: cloneDefinition(definition)}
	}
	proxies := make([]catalog.CustomProxy, 0, len(store.Proxies)+len(incoming))
	for index := range store.Proxies {
		existing := store.Proxies[index]
		name, _ := existing.Definition["name"].(string)
		if replacement, ok := incoming[name]; ok {
			existing.Definition = replacement.Definition
			delete(incoming, name)
		}
		proxies = append(proxies, existing)
	}
	for _, name := range sortedKeys(incoming) {
		proxy := incoming[name]
		proxy.ID = catalog.NewID()
		proxy.Order = len(proxies)
		proxies = append(proxies, proxy)
	}
	store.Proxies = proxies

	groups := make([]catalog.Group, 0, len(document.ProxyGroups))
	oldGroups := make(map[string]string, len(store.Groups[profileID]))
	for _, group := range store.Groups[profileID] {
		if name, ok := group.Definition["name"].(string); ok {
			oldGroups[name] = group.ID
		}
	}
	for index, definition := range document.ProxyGroups {
		name, _ := definition["name"].(string)
		groups = append(groups, catalog.Group{
			ID:         firstNonEmpty(oldGroups[name], catalog.NewID()),
			Order:      index,
			Definition: cloneDefinition(definition),
		})
	}
	store.Groups[profileID] = groups

	rules := make([]catalog.Rule, 0, len(document.Rules))
	oldRules := make(map[string]string, len(store.Rules[profileID]))
	for _, rule := range store.Rules[profileID] {
		oldRules[rule.Raw] = rule.ID
	}
	for index, raw := range document.Rules {
		rules = append(rules, catalog.Rule{ID: firstNonEmpty(oldRules[raw], catalog.NewID()), Order: index, Raw: raw})
	}
	store.Rules[profileID] = rules

	providers := make([]catalog.RuleProvider, 0, len(document.RuleProviders))
	oldProviders := make(map[string]catalog.RuleProvider, len(store.RuleProviders))
	for _, provider := range store.RuleProviders {
		oldProviders[provider.Label] = provider
	}
	seenProviders := make(map[string]bool, len(document.RuleProviders))
	for _, provider := range document.RuleProviders {
		label := strings.TrimSpace(provider.Label)
		if label == "" {
			return errors.New("rule provider label is empty")
		}
		if seenProviders[label] {
			return fmt.Errorf("rule provider label %q is duplicated", label)
		}
		seenProviders[label] = true
		entry := catalog.RuleProvider{
			ID:       catalog.NewID(),
			Label:    label,
			URL:      strings.TrimSpace(provider.URL),
			Behavior: strings.TrimSpace(provider.Behavior),
			Format:   strings.TrimSpace(provider.Format),
			Order:    len(providers),
		}
		if existing, ok := oldProviders[label]; ok {
			entry.ID = existing.ID
		}
		providers = append(providers, entry)
	}
	referencedProviders := referencedRuleProviders(store)
	for label := range oldProviders {
		if !seenProviders[label] && referencedProviders[label] {
			return fmt.Errorf("rule provider %q is still referenced by a rule", label)
		}
	}
	store.RuleProviders = providers

	proxyProviders := make([]catalog.ProxyProvider, 0, len(document.ProxyProviders))
	oldProxyProviders := make(map[string]catalog.ProxyProvider, len(store.ProxyProviders))
	for _, provider := range store.ProxyProviders {
		oldProxyProviders[provider.Label] = provider
	}
	seenProxyProviders := make(map[string]bool, len(document.ProxyProviders))
	for _, definition := range document.ProxyProviders {
		label, ok := definition["label"].(string)
		label = strings.TrimSpace(label)
		if !ok || label == "" {
			return errors.New("proxy provider label is required and must be a string")
		}
		if seenProxyProviders[label] {
			return fmt.Errorf("proxy provider label %q is duplicated", label)
		}
		seenProxyProviders[label] = true
		entry := catalog.ProxyProvider{
			ID:         catalog.NewID(),
			Label:      label,
			Order:      len(proxyProviders),
			Definition: cloneDefinition(definition),
		}
		delete(entry.Definition, "label")
		if existing, ok := oldProxyProviders[label]; ok {
			entry.ID = existing.ID
		}
		proxyProviders = append(proxyProviders, entry)
	}
	referencedProxyProviders := referencedProxyProviderLabels(store)
	for label := range oldProxyProviders {
		if !seenProxyProviders[label] && referencedProxyProviders[label] {
			return fmt.Errorf("proxy provider %q is still referenced by a group", label)
		}
	}
	store.ProxyProviders = proxyProviders

	dialers := make(map[string]string, len(document.Dialers))
	for name, target := range document.Dialers {
		name = strings.TrimSpace(name)
		target = strings.TrimSpace(target)
		if name == "" || target == "" {
			return errors.New("dialer proxy name and target are required")
		}
		proxy := findCustomProxy(store, name)
		if proxy == nil {
			return fmt.Errorf("dialer proxy %q not found", name)
		}
		dialers[proxy.ID] = target
	}
	if len(dialers) == 0 {
		delete(store.Dialers, profileID)
	} else {
		store.Dialers[profileID] = dialers
	}
	if err := dialerLoopError(store, profileID); err != nil {
		return err
	}

	entry := store.ProfileByID(profileID)
	if entry == nil {
		return profileNotFound(profileID)
	}
	applyOverrideDocument(&entry.Overrides.DNS, document.DNS)
	applyOverrideDocument(&entry.Overrides.NTP, document.NTP)
	applyOverrideDocument(&entry.Overrides.Sniffer, document.Sniffer)
	applyOverrideDocument(&entry.Overrides.TUN, document.TUN)

	stillReferenced := referencedCustomProxies(store, profileID, store.Proxies)
	remove := make(map[string]bool, len(oldReferenced))
	for name := range oldReferenced {
		if !stillReferenced[name] && !referencedElsewhere(store, profileID, name) {
			remove[name] = true
		}
	}
	if len(remove) == 0 {
		return nil
	}
	kept := store.Proxies[:0]
	for _, proxy := range store.Proxies {
		if name, _ := proxy.Definition["name"].(string); !remove[name] {
			kept = append(kept, proxy)
		}
	}
	store.Proxies = kept
	return nil
}

func applyOverrideDocument(section *catalog.OverrideSection, values *map[string]any) {
	if values == nil {
		return
	}
	section.Values = cloneDefinition(*values)
	section.Keys = sortedAnyKeys(section.Values)
}

func referencedRuleProviders(store *catalog.Store) map[string]bool {
	referenced := map[string]bool{}
	collect := func(rules []catalog.Rule) {
		for _, rule := range rules {
			parsed := catalog.ParseRule(rule.Raw)
			if parsed.Action == "RULE-SET" && parsed.RuleProvider != "" {
				referenced[parsed.RuleProvider] = true
			}
		}
	}
	for _, rules := range store.Rules {
		collect(rules)
	}
	collect(store.GlobalRules)
	return referenced
}

func referencedProxyProviderLabels(store *catalog.Store) map[string]bool {
	referenced := map[string]bool{}
	for _, groups := range store.Groups {
		for _, group := range groups {
			for _, label := range definitionStrings(group.Definition["use"]) {
				referenced[label] = true
			}
		}
	}
	return referenced
}

func referencedCustomProxies(store *catalog.Store, profileID string, proxies []catalog.CustomProxy) map[string]bool {
	known := make(map[string]bool, len(proxies))
	for _, proxy := range proxies {
		if name, ok := proxy.Definition["name"].(string); ok {
			known[name] = true
		}
	}
	referenced := map[string]bool{}
	for _, group := range store.Groups[profileID] {
		for _, member := range definitionStrings(group.Definition["proxies"]) {
			if known[member] {
				referenced[member] = true
			}
		}
	}
	return referenced
}

func referencedElsewhere(store *catalog.Store, profileID, name string) bool {
	for other, groups := range store.Groups {
		if other == profileID {
			continue
		}
		for _, group := range groups {
			for _, member := range definitionStrings(group.Definition["proxies"]) {
				if member == name {
					return true
				}
			}
		}
	}
	return false
}

func definitionStrings(value any) []string {
	list, ok := value.([]any)
	if !ok {
		if typed, ok := value.([]string); ok {
			return typed
		}
		return nil
	}
	result := make([]string, 0, len(list))
	for _, item := range list {
		if text, ok := item.(string); ok {
			result = append(result, text)
		}
	}
	return result
}

func cloneDefinition(source map[string]any) map[string]any {
	clone := make(map[string]any, len(source))
	for key, value := range source {
		clone[key] = cloneValue(value)
	}
	return clone
}

func cloneValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneDefinition(typed)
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

func sortedKeys(values map[string]catalog.CustomProxy) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedAnyKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func (a *App) customProfileEntry(name string) (*catalog.Store, *catalog.Profile, error) {
	store, err := a.catalog.Load()
	if err != nil {
		return nil, nil, err
	}
	entry := findCatalogProfile(store, name)
	if entry == nil {
		return nil, nil, profileNotFound(name)
	}
	if entry.Type != catalog.ProfileTypeCustom {
		return nil, nil, fmt.Errorf("profile %q is not a custom profile", name)
	}
	return store, entry, nil
}

func findCatalogProfile(store *catalog.Store, reference string) *catalog.Profile {
	if profile := store.ProfileByLabel(reference); profile != nil {
		return profile
	}
	if profile := store.ProfileByID(reference); profile != nil {
		return profile
	}
	return nil
}

func profileNotFound(name string) error {
	return fmt.Errorf("profile %q not found", name)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func profileIssuesError(name string, issues []catalog.Issue) error {
	messages := make([]string, 0, len(issues))
	for _, issue := range issues {
		if issue.Severity == catalog.SeverityError {
			messages = append(messages, issue.Message)
		}
	}
	return fmt.Errorf("custom profile %q is invalid: %s", name, strings.Join(messages, "; "))
}

func catalogValidationError(store *catalog.Store) error {
	issues := catalog.Validate(store)
	messages := make([]string, 0, len(issues))
	for _, issue := range issues {
		if issue.Severity == catalog.SeverityError {
			messages = append(messages, issue.Message)
		}
	}
	if len(messages) == 0 {
		return nil
	}
	return fmt.Errorf("custom profile is invalid: %s", strings.Join(messages, "; "))
}

func (a *App) fetchProfileSource(source, ageKey string) ([]byte, SubscriptionInfo, string, error) {
	remote := isRemoteSource(source)
	var (
		data      []byte
		info      SubscriptionInfo
		suggested string
		err       error
	)
	if remote {
		settings := a.GetSettings()
		data, info, suggested, err = fetchProfile(source, settings.globalUA(), settings.CheckCertificate)
	} else {
		path := source
		if strings.HasPrefix(path, "file://") {
			if parsed, parseErr := url.Parse(path); parseErr == nil {
				path = parsed.Path
			}
		}
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, SubscriptionInfo{}, "", err
	}
	if len(data) == 0 {
		return nil, SubscriptionInfo{}, "", errors.New("profile is empty")
	}
	if len(data) > maxProfileBytes {
		return nil, SubscriptionInfo{}, "", fmt.Errorf("profile is larger than %d MiB", maxProfileBytes>>20)
	}
	data, err = decodeProfileBody(data)
	if err != nil {
		return nil, SubscriptionInfo{}, "", err
	}
	if isAgeEncrypted(data) {
		data, err = a.decryptAgeProfile(data, ageKey)
		if err != nil {
			return nil, SubscriptionInfo{}, "", err
		}
	}
	if len(data) == 0 {
		return nil, SubscriptionInfo{}, "", errors.New("profile is empty")
	}
	if len(data) > maxProfileBytes {
		return nil, SubscriptionInfo{}, "", fmt.Errorf("profile is larger than %d MiB", maxProfileBytes>>20)
	}
	if err := validateProfileData(data); err != nil {
		return nil, SubscriptionInfo{}, "", err
	}
	return data, info, suggested, nil
}

// decodeProfileBody handles subscription servers that gzip or zlib the body
// without advertising a Content-Encoding.
func decodeProfileBody(data []byte) ([]byte, error) {
	switch {
	case len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b:
		reader, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("profile gzip stream: %w", err)
		}
		defer reader.Close()
		return readCappedProfile(reader, "gzip")
	case isZlibBody(data):
		reader, err := zlib.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("profile zlib stream: %w", err)
		}
		defer reader.Close()
		return readCappedProfile(reader, "zlib")
	default:
		return data, nil
	}
}

func isZlibBody(data []byte) bool {
	if len(data) < 2 || data[0] != 0x78 {
		return false
	}
	return (uint16(data[0])<<8|uint16(data[1]))%31 == 0
}

func readCappedProfile(reader io.Reader, kind string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, maxProfileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("profile %s stream: %w", kind, err)
	}
	if len(data) > maxProfileBytes {
		return nil, fmt.Errorf("decompressed profile is larger than %d MiB", maxProfileBytes>>20)
	}
	return data, nil
}

func isAgeEncrypted(data []byte) bool {
	return bytes.HasPrefix(data, ageHeader) || bytes.HasPrefix(data, ageArmorHeader)
}

func (a *App) decryptAgeProfile(data []byte, ageKey string) ([]byte, error) {
	ageKey = strings.TrimSpace(ageKey)
	if ageKey == "" {
		return nil, errors.New("profile is age-encrypted; provide an age secret key")
	}
	temp, err := os.CreateTemp(a.DataDir, ".decrypt-*.age")
	if err != nil {
		return nil, err
	}
	path := temp.Name()
	defer os.Remove(path)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return nil, err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return nil, err
	}
	if err := temp.Close(); err != nil {
		return nil, err
	}
	plain, err := a.activeClient().DecryptConfig(path, ageKey)
	if err != nil {
		return nil, fmt.Errorf("decrypt profile: %w", err)
	}
	if bytes.Equal(plain, data) {
		return nil, errors.New("age profile must use the armored format")
	}
	return plain, nil
}

func sanitizeProfileLabel(name string) string {
	name = strings.TrimSpace(name)
	switch strings.ToLower(filepath.Ext(name)) {
	case ".yaml", ".yml":
		name = strings.TrimSuffix(name, filepath.Ext(name))
	}
	name = profileNameSanitizer.ReplaceAllString(name, "-")
	name = strings.Trim(name, "-._")
	if len([]rune(name)) > catalog.MaxLabelLength {
		name = string([]rune(name)[:catalog.MaxLabelLength])
	}
	return name
}

func contentDispositionName(header string) string {
	_, params, err := mime.ParseMediaType(header)
	if err != nil {
		return ""
	}
	if encoded := params["filename*"]; encoded != "" {
		if _, value, ok := strings.Cut(encoded, "''"); ok {
			if decoded, decodeErr := url.PathUnescape(value); decodeErr == nil {
				return decoded
			}
		}
		return encoded
	}
	return params["filename"]
}

func fetchProfile(address, userAgent string, checkCertificate bool) ([]byte, SubscriptionInfo, string, error) {
	request, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		return nil, SubscriptionInfo{}, "", err
	}
	if userAgent == "" {
		userAgent = DefaultUserAgent
	}
	request.Header.Set("User-Agent", userAgent)
	client := &http.Client{
		Timeout: 45 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: !checkCertificate},
		},
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, SubscriptionInfo{}, "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, SubscriptionInfo{}, "", fmt.Errorf("subscription returned %s", response.Status)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxProfileBytes+1))
	if err != nil {
		return nil, SubscriptionInfo{}, "", err
	}
	if len(data) > maxProfileBytes {
		return nil, SubscriptionInfo{}, "", fmt.Errorf("subscription is larger than %d MiB", maxProfileBytes>>20)
	}
	info := parseSubscriptionUserinfo(response.Header.Get("Subscription-Userinfo"))
	suggested := contentDispositionName(response.Header.Get("Content-Disposition"))
	return data, info, suggested, nil
}

func validateProfileData(data []byte) error {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return fmt.Errorf("profile is not valid YAML: %w", err)
	}
	root := rootMapping(&document)
	if len(root.Content) == 0 {
		return errors.New("profile is empty")
	}
	return nil
}

func isRemoteSource(source string) bool {
	return strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://")
}

func profileName(source string, remote bool) string {
	name := source
	if remote {
		if parsed, err := url.Parse(source); err == nil {
			base := filepath.Base(strings.TrimSuffix(parsed.Path, "/"))
			if base == "." || base == "/" || base == "" {
				name = parsed.Hostname()
			} else {
				name = strings.TrimSuffix(base, filepath.Ext(base))
			}
		}
	} else {
		base := filepath.Base(source)
		name = strings.TrimSuffix(base, filepath.Ext(base))
	}
	name = profileNameSanitizer.ReplaceAllString(name, "-")
	name = strings.Trim(name, "-._")
	if name == "" {
		name = "profile"
	}
	return name
}
