package control

import (
	"context"
	"fmt"
	"sync"
	"time"

	"core"

	"github.com/chen08209/flclash-tui/internal/app"
	"github.com/chen08209/flclash-tui/internal/catalog"
	"github.com/chen08209/flclash-tui/internal/coreclient"
)

type Call struct {
	Method string
	Args   []string
}

type FakeBackend struct {
	mu     sync.Mutex
	calls  []Call
	errors map[string]error

	StatusValue           app.Status
	SettingsValue         app.Settings
	ProfilesValue         []app.Profile
	ProfileValue          app.Profile
	ProxiesValue          coreclient.ProxiesData
	SelectValue           coreclient.ChangeProxyResult
	DelayValue            *core.Delay
	TrafficValue          coreclient.Traffic
	TotalTrafficValue     coreclient.Traffic
	ConnectionsValue      coreclient.Snapshot
	MemoryValue           coreclient.MemoryStats
	LocalProxyValue       app.LocalProxyResult
	RulesValue            []app.Rule
	CustomProfileValue    app.Profile
	CustomDocumentValue   []byte
	OverrideDocumentValue []byte
	OverridesValue        catalog.ProfileOverrides
	ProviderOptionsValue  map[string]catalog.ProxyProviderOptions
	SourceValue           []byte
	AutoUpdateProfile     app.Profile
	AutoUpdateProfiles    []app.Profile
	AutoUpdateDueValue    bool
	WebDAVDueValue        bool
	BackupValue           app.BackupSummary
	RestoreValue          app.RestoreSummary
	WebDAVSettingsValue   app.WebDAVSettings
	LogsValue             []coreclient.Event
	OutboundIPValue       *core.OutboundIpResult
	ServiceCheckValue     []core.ServiceCheckItem
	ProvidersValue        []core.ExternalProvider
	ProviderPreviewValue  string
	RuleProvidersValue    []catalog.RuleProvider
	RuleProviderValue     catalog.RuleProvider
	RulePreviewValue      string
	ProxyLinksValue       []string
	AddedRulesValue       []catalog.Rule
	AddedRuleValue        catalog.Rule
	CustomImportValue     app.CustomImportResult
	ExtendValue           app.ProfileExtendInfo
	PreviewValue          app.RuntimePreview
	DialersValue          map[string]string
	ScriptsValue          []catalog.Script
	ScriptValue           catalog.Script
}

func NewFakeBackend() *FakeBackend {
	return &FakeBackend{}
}

func (f *FakeBackend) SetError(method string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.errors == nil {
		f.errors = map[string]error{}
	}
	f.errors[method] = err
}

func (f *FakeBackend) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Call(nil), f.calls...)
}

func (f *FakeBackend) Reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = nil
	f.errors = nil
}

func (f *FakeBackend) record(method string, args ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, Call{Method: method, Args: args})
	return f.errors[method]
}

func (f *FakeBackend) Status() app.Status {
	_ = f.record("Status")
	return f.StatusValue
}

func (f *FakeBackend) Start() error {
	return f.record("Start")
}

func (f *FakeBackend) Stop() error {
	return f.record("Stop")
}

func (f *FakeBackend) Reload() error {
	return f.record("Reload")
}

func (f *FakeBackend) GetSettings() app.Settings {
	_ = f.record("GetSettings")
	return f.SettingsValue
}

func (f *FakeBackend) ModifySetting(key, value string) (app.Settings, error) {
	return f.SettingsValue, f.record("ModifySetting", key, value)
}

func (f *FakeBackend) ListProfiles() ([]app.Profile, error) {
	return f.ProfilesValue, f.record("ListProfiles")
}

func (f *FakeBackend) ImportProfile(source string) (app.Profile, error) {
	return f.ProfileValue, f.record("ImportProfile", source)
}

func (f *FakeBackend) UpdateProfile(name string) (app.Profile, error) {
	return f.ProfileValue, f.record("UpdateProfile", name)
}

func (f *FakeBackend) DeleteProfile(name string) error {
	return f.record("DeleteProfile", name)
}

func (f *FakeBackend) Activate(name string) error {
	return f.record("Activate", name)
}

func (f *FakeBackend) ValidateProfile(name string) error {
	return f.record("ValidateProfile", name)
}

func (f *FakeBackend) CreateCustomProfile(label string) (app.Profile, error) {
	return f.CustomProfileValue, f.record("CreateCustomProfile", label)
}

func (f *FakeBackend) CustomProfileDocument(name string) ([]byte, error) {
	return f.CustomDocumentValue, f.record("CustomProfileDocument", name)
}

func (f *FakeBackend) ApplyCustomProfileDocument(name string, data []byte) error {
	return f.record("ApplyCustomProfileDocument", name, string(data))
}

func (f *FakeBackend) ProfileSource(name string) ([]byte, error) {
	return f.SourceValue, f.record("ProfileSource", name)
}

func (f *FakeBackend) ApplyProfileSource(name string, data []byte) error {
	return f.record("ApplyProfileSource", name, string(data))
}

func (f *FakeBackend) ProfileOverrides(name string) (catalog.ProfileOverrides, error) {
	return f.OverridesValue, f.record("ProfileOverrides", name)
}

func (f *FakeBackend) SetProfileOverride(name, section, key string, value any) error {
	return f.record("SetProfileOverride", name, section, key, fmt.Sprint(value))
}

func (f *FakeBackend) UnsetProfileOverride(name, section, key string) error {
	return f.record("UnsetProfileOverride", name, section, key)
}

func (f *FakeBackend) ProfileProviderOptions(name string) (map[string]catalog.ProxyProviderOptions, error) {
	return f.ProviderOptionsValue, f.record("ProfileProviderOptions", name)
}

func (f *FakeBackend) SetProfileProviderOption(name, provider, field string, value any) error {
	return f.record("SetProfileProviderOption", name, provider, field, fmt.Sprint(value))
}

func (f *FakeBackend) UnsetProfileProviderOption(name, provider, field string) error {
	return f.record("UnsetProfileProviderOption", name, provider, field)
}

func (f *FakeBackend) OverrideDocument(name, section string) ([]byte, error) {
	return f.OverrideDocumentValue, f.record("OverrideDocument", name, section)
}

func (f *FakeBackend) ApplyOverrideDocument(name, section string, data []byte) error {
	return f.record("ApplyOverrideDocument", name, section, string(data))
}

func (f *FakeBackend) AutoUpdateDue(now time.Time) (app.Profile, bool) {
	_ = f.record("AutoUpdateDue", now.Format(time.RFC3339Nano))
	return f.AutoUpdateProfile, f.AutoUpdateDueValue
}

func (f *FakeBackend) DueProfiles(now time.Time) []app.Profile {
	_ = f.record("DueProfiles", now.Format(time.RFC3339Nano))
	if !f.AutoUpdateDueValue {
		return []app.Profile{}
	}
	if len(f.AutoUpdateProfiles) > 0 {
		return f.AutoUpdateProfiles
	}
	return []app.Profile{f.AutoUpdateProfile}
}

func (f *FakeBackend) MoveProfile(from, to int) error {
	return f.record("MoveProfile", fmt.Sprintf("%d", from), fmt.Sprintf("%d", to))
}

func (f *FakeBackend) WebDAVBackupDue(now time.Time) bool {
	_ = f.record("WebDAVBackupDue", now.Format(time.RFC3339Nano))
	return f.WebDAVDueValue
}

func (f *FakeBackend) BackupToWebDAV(context.Context) (app.BackupSummary, error) {
	return f.BackupValue, f.record("BackupToWebDAV")
}

func (f *FakeBackend) WebDAVBackup(_ context.Context, archivePath, remote string) (app.BackupSummary, error) {
	return f.BackupValue, f.record("WebDAVBackup", archivePath, remote)
}

func (f *FakeBackend) WebDAVSettings() (app.WebDAVSettings, error) {
	return f.WebDAVSettingsValue, f.record("WebDAVSettings")
}

func (f *FakeBackend) SaveWebDAVSettings(settings app.WebDAVSettings) error {
	return f.record("SaveWebDAVSettings", settings.URL, settings.Username, settings.RemotePath)
}

func (f *FakeBackend) CheckWebDAV(context.Context) error {
	return f.record("CheckWebDAV")
}

func (f *FakeBackend) CreateBackup(path string) (app.BackupSummary, error) {
	return f.BackupValue, f.record("CreateBackup", path)
}

func (f *FakeBackend) RestoreBackup(path string) (app.RestoreSummary, error) {
	return f.RestoreValue, f.record("RestoreBackup", path)
}

func (f *FakeBackend) RestoreBackupWithOptions(path string, options app.RestoreOptions) (app.RestoreSummary, error) {
	return f.RestoreValue, f.record(
		"RestoreBackupWithOptions",
		path,
		fmt.Sprint(options.ProfilesOnly),
		string(options.Strategy),
	)
}

func (f *FakeBackend) ImportCustomProfile(source, label string, replace bool) (app.CustomImportResult, error) {
	return f.CustomImportValue, f.record("ImportCustomProfile", source, label, fmt.Sprint(replace))
}

func (f *FakeBackend) ProfileExtension(name string) (app.ProfileExtendInfo, error) {
	return f.ExtendValue, f.record("ProfileExtension", name)
}

func (f *FakeBackend) SetProfileExtend(name, extendType string) error {
	return f.record("SetProfileExtend", name, extendType)
}

func (f *FakeBackend) SetProfileScript(name, script string) error {
	return f.record("SetProfileScript", name, script)
}

func (f *FakeBackend) Scripts() ([]catalog.Script, error) {
	return f.ScriptsValue, f.record("Scripts")
}

func (f *FakeBackend) AddScript(request app.ScriptRequest) (catalog.Script, error) {
	return f.ScriptValue, f.record("AddScript", request.Label, request.Content, request.URL)
}

func (f *FakeBackend) UpdateScript(reference string, request app.ScriptRequest) (catalog.Script, error) {
	return f.ScriptValue, f.record("UpdateScript", reference, request.Label, request.Content, request.URL)
}

func (f *FakeBackend) FetchScript(reference string) (catalog.Script, error) {
	return f.ScriptValue, f.record("FetchScript", reference)
}

func (f *FakeBackend) DeleteScript(reference string) error {
	return f.record("DeleteScript", reference)
}

func (f *FakeBackend) SetProfileMatchTarget(name, target string) error {
	return f.record("SetProfileMatchTarget", name, target)
}

func (f *FakeBackend) SetProfileRuleDisabled(name, ruleID string, disabled bool) error {
	return f.record("SetProfileRuleDisabled", name, ruleID, fmt.Sprint(disabled))
}

func (f *FakeBackend) PreviewProfileRuntime(name string) (app.RuntimePreview, error) {
	return f.PreviewValue, f.record("PreviewProfileRuntime", name)
}

func (f *FakeBackend) ProfileDialers(name string) (map[string]string, error) {
	return f.DialersValue, f.record("ProfileDialers", name)
}

func (f *FakeBackend) SetProfileDialer(name, proxy, target string) error {
	return f.record("SetProfileDialer", name, proxy, target)
}

func (f *FakeBackend) UnsetProfileDialer(name, proxy string) error {
	return f.record("UnsetProfileDialer", name, proxy)
}

func (f *FakeBackend) AddedRules() ([]catalog.Rule, error) {
	return f.AddedRulesValue, f.record("AddedRules")
}

func (f *FakeBackend) AddAddedRule(raw string) (catalog.Rule, error) {
	return f.AddedRuleValue, f.record("AddAddedRule", raw)
}

func (f *FakeBackend) UpdateAddedRule(id, raw string) error {
	return f.record("UpdateAddedRule", id, raw)
}

func (f *FakeBackend) DeleteAddedRule(id string) error {
	return f.record("DeleteAddedRule", id)
}

func (f *FakeBackend) MoveAddedRule(from, to int) error {
	return f.record("MoveAddedRule", fmt.Sprint(from), fmt.Sprint(to))
}

func (f *FakeBackend) Rules() ([]app.Rule, error) {
	return f.RulesValue, f.record("Rules")
}

func (f *FakeBackend) EnsureInspection() error {
	return f.record("EnsureInspection")
}

func (f *FakeBackend) Proxies() (coreclient.ProxiesData, error) {
	return f.ProxiesValue, f.record("Proxies")
}

func (f *FakeBackend) Select(group, proxy string) (coreclient.ChangeProxyResult, error) {
	return f.SelectValue, f.record("Select", group, proxy)
}

func (f *FakeBackend) TestDelay(name, url string) (*core.Delay, error) {
	return f.DelayValue, f.record("TestDelay", name, url)
}

func (f *FakeBackend) Traffic() (coreclient.Traffic, error) {
	return f.TrafficValue, f.record("Traffic")
}

func (f *FakeBackend) TotalTraffic() (coreclient.Traffic, error) {
	return f.TotalTrafficValue, f.record("TotalTraffic")
}

func (f *FakeBackend) ResetTraffic() error {
	return f.record("ResetTraffic")
}

func (f *FakeBackend) NetworkChanged() error {
	return f.record("NetworkChanged")
}

func (f *FakeBackend) WatchRoute(watch bool) (*core.RouteState, error) {
	return &core.RouteState{}, f.record("WatchRoute", fmt.Sprint(watch))
}

func (f *FakeBackend) CheckRoutes(routes [][]core.RouteHit) (*core.RouteCheck, error) {
	return &core.RouteCheck{Held: make([]bool, len(routes))}, f.record("CheckRoutes", fmt.Sprint(routes))
}

func (f *FakeBackend) Connections() (coreclient.Snapshot, error) {
	return f.ConnectionsValue, f.record("Connections")
}

func (f *FakeBackend) CloseConnection(id string) error {
	return f.record("CloseConnection", id)
}

func (f *FakeBackend) CloseAllConnections() error {
	return f.record("CloseAllConnections")
}

func (f *FakeBackend) Memory() (coreclient.MemoryStats, error) {
	return f.MemoryValue, f.record("Memory")
}

func (f *FakeBackend) GC() error {
	return f.record("GC")
}

func (f *FakeBackend) AddProxyToLocal(name string) (app.LocalProxyResult, error) {
	return f.LocalProxyValue, f.record("AddProxyToLocal", name)
}

func (f *FakeBackend) OutboundIP(proxyName string, urls []string, timeoutMs int64) (*core.OutboundIpResult, error) {
	return f.OutboundIPValue, f.record("OutboundIP", proxyName, fmt.Sprint(urls), fmt.Sprint(timeoutMs))
}

func (f *FakeBackend) ServiceCheck(proxyName string, names []string, timeoutMs int64) ([]core.ServiceCheckItem, error) {
	return f.ServiceCheckValue, f.record("ServiceCheck", proxyName, fmt.Sprint(names), fmt.Sprint(timeoutMs))
}

func (f *FakeBackend) ClearDNSCache() error {
	return f.record("ClearDNSCache")
}

func (f *FakeBackend) RecentLogs() []coreclient.Event {
	_ = f.record("RecentLogs")
	return f.LogsValue
}

func (f *FakeBackend) Providers() ([]core.ExternalProvider, error) {
	return f.ProvidersValue, f.record("Providers")
}

func (f *FakeBackend) UpdateProvider(name string) error {
	return f.record("UpdateProvider", name)
}

func (f *FakeBackend) SideLoadProvider(name string, data []byte) error {
	return f.record("SideLoadProvider", name, string(data))
}

func (f *FakeBackend) PreviewProvider(name string) (string, error) {
	return f.ProviderPreviewValue, f.record("PreviewProvider", name)
}

func (f *FakeBackend) RuleProviders() ([]catalog.RuleProvider, error) {
	return f.RuleProvidersValue, f.record("RuleProviders")
}

func (f *FakeBackend) AddRuleProvider(label, url, behavior, format string) (catalog.RuleProvider, error) {
	return f.RuleProviderValue, f.record("AddRuleProvider", label, url, behavior, format)
}

func (f *FakeBackend) AddRuleProviderFile(label, path string) (catalog.RuleProvider, error) {
	return f.RuleProviderValue, f.record("AddRuleProviderFile", label, path)
}

func (f *FakeBackend) UpdateRuleProvider(reference, label, url, behavior, format string) (catalog.RuleProvider, error) {
	return f.RuleProviderValue, f.record("UpdateRuleProvider", reference, label, url, behavior, format)
}

func (f *FakeBackend) DeleteRuleProvider(reference string) error {
	return f.record("DeleteRuleProvider", reference)
}

func (f *FakeBackend) MoveRuleProvider(reference string, delta int) error {
	return f.record("MoveRuleProvider", reference, fmt.Sprint(delta))
}

func (f *FakeBackend) SyncRuleProvider(reference string) (catalog.RuleProvider, error) {
	return f.RuleProviderValue, f.record("SyncRuleProvider", reference)
}

func (f *FakeBackend) PreviewRuleProvider(reference string) (string, error) {
	return f.RulePreviewValue, f.record("PreviewRuleProvider", reference)
}

func (f *FakeBackend) UpdateGeo(resource string) error {
	return f.record("UpdateGeo", resource)
}

func (f *FakeBackend) ImportShareLinks(source, label string) (app.Profile, error) {
	return f.ProfileValue, f.record("ImportShareLinks", source, label)
}

func (f *FakeBackend) AddShareLinksToProfile(profileName, source string) (app.Profile, error) {
	return f.ProfileValue, f.record("AddShareLinksToProfile", profileName, source)
}

func (f *FakeBackend) ProxyShareLinks(names []string) ([]string, error) {
	return f.ProxyLinksValue, f.record("ProxyShareLinks", fmt.Sprint(names))
}
