package control

import (
	"context"
	"time"

	"core"

	"github.com/chen08209/flclash-tui/internal/app"
	"github.com/chen08209/flclash-tui/internal/catalog"
	"github.com/chen08209/flclash-tui/internal/coreclient"
)

type Backend interface {
	Status() app.Status

	Start() error
	Stop() error
	Reload() error

	GetSettings() app.Settings
	ModifySetting(key, value string) (app.Settings, error)

	ListProfiles() ([]app.Profile, error)
	ImportProfile(source string) (app.Profile, error)
	UpdateProfile(name string) (app.Profile, error)
	MoveProfile(from, to int) error
	DeleteProfile(name string) error
	Activate(name string) error
	ValidateProfile(name string) error
	CreateCustomProfile(label string) (app.Profile, error)
	CustomProfileDocument(name string) ([]byte, error)
	ApplyCustomProfileDocument(name string, data []byte) error
	ProfileSource(name string) ([]byte, error)
	ApplyProfileSource(name string, data []byte) error
	OverrideDocument(name, section string) ([]byte, error)
	ApplyOverrideDocument(name, section string, data []byte) error
	ProfileOverrides(name string) (catalog.ProfileOverrides, error)
	SetProfileOverride(name, section, key string, value any) error
	UnsetProfileOverride(name, section, key string) error
	ProfileProviderOptions(name string) (map[string]catalog.ProxyProviderOptions, error)
	SetProfileProviderOption(name, provider, field string, value any) error
	UnsetProfileProviderOption(name, provider, field string) error
	ImportCustomProfile(source, label string, replace bool) (app.CustomImportResult, error)
	ProfileExtension(name string) (app.ProfileExtendInfo, error)
	SetProfileExtend(name, extendType string) error
	SetProfileScript(name, script string) error
	SetProfileMatchTarget(name, target string) error
	SetProfileRuleDisabled(name, ruleID string, disabled bool) error
	PreviewProfileRuntime(name string) (app.RuntimePreview, error)
	ProfileDialers(name string) (map[string]string, error)
	SetProfileDialer(name, proxy, target string) error
	UnsetProfileDialer(name, proxy string) error

	AddedRules() ([]catalog.Rule, error)
	AddAddedRule(raw string) (catalog.Rule, error)
	UpdateAddedRule(id, raw string) error
	DeleteAddedRule(id string) error
	MoveAddedRule(from, to int) error

	DueProfiles(now time.Time) []app.Profile
	WebDAVBackupDue(now time.Time) bool
	BackupToWebDAV(ctx context.Context) (app.BackupSummary, error)
	WebDAVBackup(ctx context.Context, archivePath, remote string) (app.BackupSummary, error)
	WebDAVSettings() (app.WebDAVSettings, error)
	SaveWebDAVSettings(settings app.WebDAVSettings) error
	CheckWebDAV(ctx context.Context) error
	CreateBackup(archivePath string) (app.BackupSummary, error)
	RestoreBackup(archivePath string) (app.RestoreSummary, error)
	RestoreBackupWithOptions(archivePath string, options app.RestoreOptions) (app.RestoreSummary, error)

	Rules() ([]app.Rule, error)

	EnsureInspection() error
	Proxies() (coreclient.ProxiesData, error)
	Select(group, proxy string) (coreclient.ChangeProxyResult, error)
	TestDelay(name, url string) (*core.Delay, error)
	Traffic() (coreclient.Traffic, error)
	TotalTraffic() (coreclient.Traffic, error)
	ResetTraffic() error
	NetworkChanged() error
	WatchRoute(watch bool) (*core.RouteState, error)
	CheckRoutes(routes [][]core.RouteHit) (*core.RouteCheck, error)
	Connections() (coreclient.Snapshot, error)
	CloseConnection(id string) error
	CloseAllConnections() error
	Memory() (coreclient.MemoryStats, error)
	GC() error
	AddProxyToLocal(name string) (app.LocalProxyResult, error)
	OutboundIP(proxyName string, urls []string, timeoutMs int64) (*core.OutboundIpResult, error)
	ServiceCheck(proxyName string, names []string, timeoutMs int64) ([]core.ServiceCheckItem, error)
	ClearDNSCache() error
	RecentLogs() []coreclient.Event

	Providers() ([]core.ExternalProvider, error)
	UpdateProvider(name string) error
	SideLoadProvider(name string, data []byte) error
	PreviewProvider(name string) (string, error)

	RuleProviders() ([]catalog.RuleProvider, error)
	AddRuleProvider(label, url, behavior, format string) (catalog.RuleProvider, error)
	AddRuleProviderFile(label, path string) (catalog.RuleProvider, error)
	UpdateRuleProvider(reference, label, url, behavior, format string) (catalog.RuleProvider, error)
	DeleteRuleProvider(reference string) error
	MoveRuleProvider(reference string, delta int) error
	SyncRuleProvider(reference string) (catalog.RuleProvider, error)
	PreviewRuleProvider(reference string) (string, error)

	UpdateGeo(resource string) error

	Scripts() ([]catalog.Script, error)
	AddScript(request app.ScriptRequest) (catalog.Script, error)
	UpdateScript(reference string, request app.ScriptRequest) (catalog.Script, error)
	FetchScript(reference string) (catalog.Script, error)
	DeleteScript(reference string) error
	ImportShareLinks(source, label string) (app.Profile, error)
	AddShareLinksToProfile(profileName, source string) (app.Profile, error)
	ProxyShareLinks(names []string) ([]string, error)
}
