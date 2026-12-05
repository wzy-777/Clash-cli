package tui

import (
	"context"

	"core"

	"github.com/chen08209/flclash-tui/internal/app"
	"github.com/chen08209/flclash-tui/internal/catalog"
	"github.com/chen08209/flclash-tui/internal/coreclient"
	"github.com/chen08209/flclash-tui/internal/ipquality"
)

type Application interface {
	StorageDir() string
	Events() <-chan coreclient.Event

	Running() bool
	Start() error
	Stop() error
	Reload() error
	ToggleSystemProxy() (bool, error)

	GetSettings() app.Settings
	ModifySetting(key, value string) (app.Settings, error)
	ModifySettings(update func(app.Settings) app.Settings) error

	ListProfiles() ([]app.Profile, error)
	ImportProfile(source string) (app.Profile, error)
	UpdateProfile(name string) (app.Profile, error)
	UpdateProfiles(names []string, concurrency int) []app.ProfileUpdateOutcome
	MoveProfile(from, to int) error
	DeleteProfile(name string) error
	Activate(name string) error
	ValidateProfile(name string) error
	ActiveProfile() (app.Profile, bool)
	CreateCustomProfile(label string) (app.Profile, error)
	CustomProfileDocument(name string) ([]byte, error)
	ApplyCustomProfileDocument(name string, data []byte) error
	ProfileSource(name string) ([]byte, error)
	ApplyProfileSource(name string, data []byte) error
	OverrideDocument(name, section string) ([]byte, error)
	ApplyOverrideDocument(name, section string, data []byte) error
	PreviewProfileRuntime(name string) (app.RuntimePreview, error)
	ProfileExtension(name string) (app.ProfileExtendInfo, error)
	SetProfileScript(name, script string) error

	Scripts() ([]catalog.Script, error)
	AddScript(request app.ScriptRequest) (catalog.Script, error)
	UpdateScript(reference string, request app.ScriptRequest) (catalog.Script, error)
	FetchScript(reference string) (catalog.Script, error)
	DeleteScript(reference string) error

	AddedRules() ([]catalog.Rule, error)
	AddAddedRule(raw string) (catalog.Rule, error)
	UpdateAddedRule(id, raw string) error
	DeleteAddedRule(id string) error
	MoveAddedRule(from, to int) error

	Proxies() (coreclient.ProxiesData, error)
	Select(group, proxy string) (coreclient.ChangeProxyResult, error)
	TestDelay(name, url string) (*core.Delay, error)
	Traffic() (coreclient.Traffic, error)
	TotalTraffic() (coreclient.Traffic, error)
	Memory() (coreclient.MemoryStats, error)
	GC() error
	AddProxyToLocal(name string) (app.LocalProxyResult, error)
	LookupIPQuality(ctx context.Context, ip string) (*ipquality.Quality, error)
	Connections() (coreclient.Snapshot, error)
	CloseConnection(id string) error
	CloseAllConnections() error
	Rules() ([]app.Rule, error)
	OutboundIP(proxyName string, urls []string, timeoutMs int64) (*core.OutboundIpResult, error)
	ServiceCheck(proxyName string, names []string, timeoutMs int64) ([]core.ServiceCheckItem, error)
	ClearDNSCache() error
	RecentLogs() []coreclient.Event

	Providers() ([]core.ExternalProvider, error)
	UpdateProvider(name string) error
	SideLoadProvider(name string, data []byte) error
	SideLoadProviderFile(name, path string) error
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
	ImportShareLinks(source, label string) (app.Profile, error)
	AddShareLinksToProfile(profileName, source string) (app.Profile, error)
	ProxyShareLink(name string) (string, error)

	BackupToWebDAV(ctx context.Context) (app.BackupSummary, error)
}

var _ Application = (*app.App)(nil)
