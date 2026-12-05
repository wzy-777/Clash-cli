package coreclient

import "core"

type Backend interface {
	Init(version int) error
	Initialized() (bool, error)
	SetupConfig(options Options, selectedMap map[string]string) error
	UpdateConfig(params UpdateParams) error
	StartListener() error
	StopListener() error
	ValidateConfig(path string) error
	DecryptConfig(path, ageSecretKey string) ([]byte, error)
	StartLog() error
	StopLog() error
	Proxies() (ProxiesData, error)
	Select(group, proxy string) (ChangeProxyResult, error)
	TestDelay(name, url string, timeoutMs int64) (*core.Delay, error)
	Traffic(onlyStatisticsProxy bool) (Traffic, error)
	TotalTraffic(onlyStatisticsProxy bool) (Traffic, error)
	ResetTraffic() error
	NetworkChanged() error
	WatchRoute(watch bool) (*core.RouteState, error)
	CheckRoutes(routes [][]core.RouteHit) (*core.RouteCheck, error)
	Connections() (Snapshot, error)
	CloseConnection(id string) error
	CloseAllConnections() error
	ResetConnections() error
	Memory() (MemoryStats, error)
	GC() error
	OutboundIP(proxyName string, urls []string, timeoutMs int64) (*core.OutboundIpResult, error)
	ServiceCheck(proxyName string, names []string, timeoutMs int64) ([]core.ServiceCheckItem, error)
	ClearDNSCache() error

	Providers() ([]core.ExternalProvider, error)
	Provider(name string) (*core.ExternalProvider, error)
	UpdateProvider(name string) error
	SideLoadProvider(name, data string) error
	RuleSetDump(path string) (string, error)
	RuleSetCompile(name, url string) (*core.RuleSetInfo, error)
	GeoUpdate(geoType string) error
	ConvertProxies(path string) ([]map[string]any, error)
	ValidateProxies(proxies []map[string]any) ([]core.ValidationIssue, error)
	ValidateFilters(filters []string) ([]core.ValidationIssue, error)
	ProxyDefinition(name string) (map[string]any, error)
	EncodeShareLinks(proxies []map[string]any) ([]string, error)
	DecodeShareLinks(lines []string) ([][]map[string]any, error)
}

var (
	_ Backend = (*Client)(nil)
	_ Backend = (*RemoteClient)(nil)
)
