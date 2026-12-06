package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"core"

	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
	"github.com/wzy-777/Clash-cli/tui/internal/coreclient"
	"github.com/wzy-777/Clash-cli/tui/internal/dashboard"
	"github.com/wzy-777/Clash-cli/tui/internal/helperclient"
	"github.com/wzy-777/Clash-cli/tui/internal/ipquality"
	"github.com/wzy-777/Clash-cli/tui/internal/platform"
	"github.com/wzy-777/Clash-cli/tui/internal/service"
)

var ErrClosed = errors.New("app is closed")

type App struct {
	DataDir string

	closed atomic.Bool

	stateMu      sync.RWMutex
	Settings     Settings
	profileIndex profileIndex
	catalog      *catalog.Repository
	configIssues []string

	lifecycleMu        sync.Mutex
	clientMu           sync.RWMutex
	client             coreclient.Backend
	local              *coreclient.Client
	remote             *coreclient.RemoteClient
	helper             *helperclient.Client
	sessionID          string
	running            bool
	coreInitialized    bool
	systemProxyApplied bool
	notice             string
	noticeAt           time.Time
	events             chan coreclient.Event

	inspectionKey   inspectionKey
	inspectionValid bool
	setup           func(coreclient.Options, map[string]string) error
	validate        func(string) error
	validateProxies func([]map[string]any) ([]core.ValidationIssue, error)
	validateFilters func([]string) ([]core.ValidationIssue, error)
	setSystemProxy  func(int, bool, []string) error

	sinksMu  sync.RWMutex
	sinks    map[SinkID]func(coreclient.Event)
	nextSink SinkID

	logMu      sync.Mutex
	recentLogs []coreclient.Event

	coherence   coherenceState
	watchCancel context.CancelFunc
	watchWG     sync.WaitGroup

	watchMu            sync.Mutex
	connectivityCancel context.CancelFunc

	updateRunning atomic.Bool
	backupRunning atomic.Bool
	schedulerMu   sync.Mutex
	scheduler     *Scheduler
	schedulerCtx  context.Context

	restoreMu sync.Mutex
	routeMu   sync.Mutex
	route     routeState

	settingsPath     string
	profilesDir      string
	profileIndexPath string
	configPath       string

	ipQuality *ipquality.Cache
}

func New(dataDir string) (*App, error) {
	dataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	profilesDir := filepath.Join(dataDir, "profiles")
	if err := os.MkdirAll(profilesDir, 0o700); err != nil {
		return nil, err
	}
	if err := dashboard.Ensure(dataDir); err != nil {
		return nil, err
	}
	app := &App{
		DataDir:          dataDir,
		profilesDir:      profilesDir,
		settingsPath:     filepath.Join(dataDir, "settings.json"),
		profileIndexPath: filepath.Join(dataDir, "profiles.json"),
		configPath:       filepath.Join(dataDir, "config.yaml"),
		events:           make(chan coreclient.Event, 4096),
		ipQuality:        ipquality.NewCache(),
	}
	app.Settings, err = loadSettings(app.settingsPath)
	if err != nil {
		return nil, err
	}
	app.profileIndex = loadProfileIndex(app.profileIndexPath)
	repository, err := catalog.Open(dataDir)
	if err != nil {
		return nil, err
	}
	if _, err := repository.Load(); err != nil {
		return nil, err
	}
	app.catalog = repository
	app.local = coreclient.New(dataDir)
	app.setClient(app.local)
	app.setup = app.local.SetupConfig
	app.validate = func(path string) error {
		return app.activeClient().ValidateConfig(path)
	}
	app.validateFilters = app.local.ValidateFilters
	app.setSystemProxy = platform.SetSystemProxy
	app.local.SetEventListener(app.dispatchCoreEvents)
	app.recordInitialStamps()
	app.startExternalWatch()
	return app, nil
}

func DefaultDataDir() string {
	if dir := os.Getenv("XDG_DATA_HOME"); dir != "" {
		return filepath.Join(dir, "clash-cli")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".clash-cli"
	}
	return filepath.Join(home, ".local", "share", "clash-cli")
}

func (a *App) InitCore() error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if a.closed.Load() {
		return ErrClosed
	}
	if err := a.seedGeoData(); err != nil {
		return err
	}
	initialized, err := a.local.Initialized()
	if err != nil {
		return err
	}
	if !initialized {
		if err := a.local.Init(0); err != nil {
			return err
		}
	}
	a.coreInitialized = true
	a.validateProxies = func(proxies []map[string]any) ([]core.ValidationIssue, error) {
		return a.activeClient().ValidateProxies(proxies)
	}
	a.validateFilters = func(filters []string) ([]core.ValidationIssue, error) {
		return a.activeClient().ValidateFilters(filters)
	}
	return a.local.StartLog()
}

func (a *App) activeClient() coreclient.Backend {
	a.clientMu.RLock()
	defer a.clientMu.RUnlock()
	return a.client
}

func (a *App) setClient(client coreclient.Backend) {
	a.clientMu.Lock()
	a.client = client
	a.clientMu.Unlock()
}

func (a *App) ConfigIssues() []string {
	a.stateMu.RLock()
	defer a.stateMu.RUnlock()
	return append([]string(nil), a.configIssues...)
}

func (a *App) noticeWithConfigIssues(base string) string {
	issues := a.ConfigIssues()
	if len(issues) == 0 {
		return base
	}
	return fmt.Sprintf("%s (%d config warnings; see core.log)", base, len(issues))
}

func (a *App) Events() <-chan coreclient.Event {
	return a.events
}

func (a *App) ConfigPath() string {
	return a.configPath
}

func (a *App) StorageDir() string {
	return a.DataDir
}

func (a *App) ProfilesDir() string {
	return a.profilesDir
}

func (a *App) GetSettings() Settings {
	a.stateMu.RLock()
	defer a.stateMu.RUnlock()
	return cloneSettings(a.Settings)
}

func cloneSettings(settings Settings) Settings {
	if settings.SelectedMap != nil {
		selected := make(map[string]string, len(settings.SelectedMap))
		for name, value := range settings.SelectedMap {
			selected[name] = value
		}
		settings.SelectedMap = selected
	}
	settings.ServiceOrder = append([]string(nil), settings.ServiceOrder...)
	settings.DisabledServices = append([]string(nil), settings.DisabledServices...)
	settings.Hosts = cloneStringMap(settings.Hosts)
	settings.AppDNS = cloneAnyMap(settings.AppDNS)
	settings.AppTUN = cloneAnyMap(settings.AppTUN)
	settings.BypassDomain = append([]string(nil), settings.BypassDomain...)
	settings.UserAgents = append([]string(nil), settings.UserAgents...)
	settings.Filters = append([]Filter(nil), settings.Filters...)
	return settings
}

func cloneAnyMap(source map[string]any) map[string]any {
	if source == nil {
		return nil
	}
	clone := make(map[string]any, len(source))
	for key, value := range source {
		clone[key] = cloneAnyValue(value)
	}
	return clone
}

func cloneAnyValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneAnyMap(typed)
	case []any:
		clone := make([]any, len(typed))
		for index := range typed {
			clone[index] = cloneAnyValue(typed[index])
		}
		return clone
	default:
		return value
	}
}

func (a *App) SetSettings(settings Settings) error {
	return a.ModifySettings(func(Settings) Settings { return settings })
}

func (a *App) ModifySettings(update func(Settings) Settings) error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	return a.modifySettingsLocked(update)
}

func (a *App) modifySettingsLocked(update func(Settings) Settings) error {
	if a.closed.Load() {
		return ErrClosed
	}
	previous := a.GetSettings()
	updated := cloneSettings(update(previous).withDefaults())
	if !reflect.DeepEqual(previous.Filters, updated.Filters) {
		if err := a.validateFilterList(updated.Filters); err != nil {
			return err
		}
	}
	if updated.AutoStart != previous.AutoStart {
		options := service.Options{Executable: serviceExecutable(), DataDir: a.DataDir}
		if updated.AutoStart {
			if _, err := service.Install(options); err != nil {
				return err
			}
		} else if err := service.Uninstall(options); err != nil {
			return err
		}
	}
	a.stateMu.Lock()
	a.Settings = updated
	a.stateMu.Unlock()
	if err := updated.save(a.settingsPath); err != nil {
		return err
	}
	a.publishSettingsChanged(updated)
	if a.running {
		if tunNeedsRestart(previous, updated) {
			return a.restartLocked()
		}
		if settingsNeedReload(previous, updated) {
			if err := a.reloadLocked(); err != nil {
				return err
			}
		} else if err := a.activeClient().UpdateConfig(liveUpdateParams(updated)); err != nil {
			return err
		}
		return a.applySystemProxyLocked(updated.SystemProxy)
	}
	if !updated.SystemProxy {
		return a.clearSystemProxyLocked()
	}
	return nil
}

func tunNeedsRestart(previous, updated Settings) bool {
	if previous.Tun != updated.Tun {
		return true
	}
	return (previous.Tun || updated.Tun) && previous.TunStack != updated.TunStack
}

func settingsNeedReload(previous, updated Settings) bool {
	return !reflect.DeepEqual(previous.Hosts, updated.Hosts) ||
		previous.ExternalUI != updated.ExternalUI ||
		previous.GeodataLoader != updated.GeodataLoader ||
		previous.InterfaceNameMode != updated.InterfaceNameMode ||
		previous.InterfaceName != updated.InterfaceName ||
		previous.BypassPrivateRoute != updated.BypassPrivateRoute ||
		previous.DisableKeepAlive != updated.DisableKeepAlive ||
		previous.KeepAliveIdle != updated.KeepAliveIdle ||
		previous.KeepAliveInterval != updated.KeepAliveInterval ||
		previous.RoutingMark != updated.RoutingMark ||
		previous.AppendSystemDNS != updated.AppendSystemDNS ||
		!reflect.DeepEqual(previous.AppDNS, updated.AppDNS) ||
		!reflect.DeepEqual(previous.AppTUN, updated.AppTUN) ||
		!reflect.DeepEqual(previous.UserAgents, updated.UserAgents) ||
		previous.UserAgent != updated.UserAgent ||
		(!updated.Tun && previous.TunStack != updated.TunStack)
}

func liveUpdateParams(settings Settings) coreclient.UpdateParams {
	mode, logLevel := settings.Mode, settings.LogLevel
	allowLan, ipv6 := settings.AllowLan, settings.IPv6
	mixedPort, httpPort := settings.MixedPort, settings.HTTPPort
	socksPort, redirPort, tproxyPort := settings.SocksPort, settings.RedirPort, settings.TProxyPort
	unifiedDelay, tcpConcurrent := settings.UnifiedDelay, settings.TCPConcurrent
	address, secret := "", ""
	if settings.ExternalController {
		address = settings.ExternalControllerAddress
		secret = settings.ExternalControllerSecret
	}
	users := settings.credentials()
	geoAutoUpdate := settings.GeoAutoUpdate
	geoUpdateInterval := settings.GeoUpdateInterval
	findProcessMode := settings.FindProcessMode
	return coreclient.UpdateParams{
		AllowLan:           &allowLan,
		MixedPort:          &mixedPort,
		Port:               &httpPort,
		SocksPort:          &socksPort,
		RedirPort:          &redirPort,
		TProxyPort:         &tproxyPort,
		Mode:               &mode,
		LogLevel:           &logLevel,
		IPv6:               &ipv6,
		FindProcessMode:    &findProcessMode,
		TCPConcurrent:      &tcpConcurrent,
		UnifiedDelay:       &unifiedDelay,
		ExternalController: &address,
		Secret:             &secret,
		Authentication:     &users,
		GeoAutoUpdate:      &geoAutoUpdate,
		GeoUpdateInterval:  &geoUpdateInterval,
		GeoXURL: map[string]string{
			"geoip":   settings.GeoIPURL,
			"geosite": settings.GeoSiteURL,
			"mmdb":    settings.MMDBURL,
			"asn":     settings.ASNURL,
		},
		Options: &coreclient.Options{
			TestURL:          settings.TestURL,
			SkipCertVerify:   settings.SkipCertVerify,
			DelayTestTimeout: settings.DelayTestTimeout,
		},
	}
}

func (a *App) restartLocked() error {
	if !a.running {
		return a.startLocked()
	}
	if err := a.clearSystemProxyLocked(); err != nil {
		return err
	}
	remoteActive := a.remote != nil
	a.watchRouteLocked(false)
	listenerErr := a.activeClient().StopListener()
	a.running = false
	remoteErr := a.stopRemoteLocked()
	var restoreErr error
	if remoteActive && remoteErr == nil {
		restoreErr = a.ensureLocalLocked()
	}
	if remoteErr != nil {
		return errors.Join(listenerErr, remoteErr, restoreErr)
	}
	startErr := a.startLocked()
	return errors.Join(listenerErr, restoreErr, startErr)
}

func (a *App) ToggleSystemProxy() (bool, error) {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	enabled := false
	err := a.modifySettingsLocked(func(settings Settings) Settings {
		settings.SystemProxy = !settings.SystemProxy
		enabled = settings.SystemProxy
		return settings
	})
	return enabled, err
}

func (a *App) ActiveProfile() (Profile, bool) {
	a.stateMu.RLock()
	name := a.Settings.ActiveProfile
	a.stateMu.RUnlock()
	if name == "" {
		return Profile{}, false
	}
	return a.FindProfile(name)
}

func (a *App) Activate(name string) error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	return a.activateLocked(name)
}

func (a *App) activateLocked(name string) error {
	if a.closed.Load() {
		return ErrClosed
	}
	profile, ok := a.FindProfile(name)
	if !ok {
		return fmt.Errorf("profile %q not found", name)
	}
	settings := a.GetSettings()
	if err := a.writeProfileConfig(profile, a.configPath, settings); err != nil {
		return err
	}
	if a.running {
		if err := a.activeClient().SetupConfig(a.options(settings), a.selectedMap(profile)); err != nil {
			return err
		}
	}
	a.stateMu.Lock()
	a.Settings.ActiveProfile = profile.Name
	updated := cloneSettings(a.Settings)
	a.stateMu.Unlock()
	if err := updated.save(a.settingsPath); err != nil {
		return err
	}
	a.publishSettingsChanged(updated)
	if !a.running {
		a.inspectionValid = false
	}
	a.setNotice(a.noticeWithConfigIssues("activated profile " + profile.Name))
	return nil
}

func (a *App) Start() error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	return a.startLocked()
}

func (a *App) startLocked() error {
	if a.closed.Load() {
		return ErrClosed
	}
	if a.running {
		return nil
	}
	profile, ok := a.ActiveProfile()
	if !ok {
		return errors.New("no active profile; import one first")
	}
	settings := a.GetSettings()
	var err error
	if settings.Tun {
		err = a.startRemoteLocked(profile, settings)
	} else {
		err = a.startLocalLocked(profile, settings)
	}
	if err != nil {
		return err
	}
	a.running = true
	if err := a.activeClient().ResetTraffic(); err != nil {
		a.setNotice("reset traffic: " + err.Error())
	}
	a.watchRouteLocked(true)
	if settings.SystemProxy {
		if err := a.applySystemProxyLocked(true); err != nil {
			a.setNotice("system proxy failed: " + err.Error())
			return err
		}
	}
	a.setNotice(a.noticeWithConfigIssues("core started"))
	a.publishCoreState()
	return nil
}

func (a *App) Stop() error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	return a.stopLocked()
}

func (a *App) stopLocked() error {
	if !a.running {
		return a.clearSystemProxyLocked()
	}
	remoteActive := a.remote != nil
	a.watchRouteLocked(false)
	listenerErr := a.activeClient().StopListener()
	a.running = false
	_ = a.activeClient().ResetTraffic()
	remoteErr := a.stopRemoteLocked()
	var localErr error
	if remoteActive && remoteErr == nil {
		localErr = a.ensureLocalLocked()
	}
	proxyErr := a.clearSystemProxyLocked()
	a.setNotice("core stopped")
	a.publishCoreState()
	return errors.Join(listenerErr, remoteErr, localErr, proxyErr)
}

func (a *App) Reload() error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	return a.reloadLocked()
}

func (a *App) reloadLocked() error {
	if a.closed.Load() {
		return ErrClosed
	}
	profile, ok := a.ActiveProfile()
	if !ok {
		return errors.New("no active profile; import one first")
	}
	settings := a.GetSettings()
	if err := a.writeProfileConfig(profile, a.configPath, settings); err != nil {
		return err
	}
	if a.running {
		if err := a.activeClient().SetupConfig(a.options(settings), a.selectedMap(profile)); err != nil {
			return err
		}
	}
	if !a.running {
		a.inspectionValid = false
	}
	a.setNotice(a.noticeWithConfigIssues("profile reloaded"))
	return nil
}

func (a *App) Running() bool {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	return a.running
}

func (a *App) Notice() (string, time.Time) {
	a.stateMu.RLock()
	defer a.stateMu.RUnlock()
	return a.notice, a.noticeAt
}

func (a *App) setNotice(notice string) {
	a.stateMu.Lock()
	a.notice = notice
	a.noticeAt = time.Now()
	a.stateMu.Unlock()
}

func (a *App) Proxies() (coreclient.ProxiesData, error) {
	return a.activeClient().Proxies()
}

func (a *App) Select(group, proxy string) (coreclient.ChangeProxyResult, error) {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if a.closed.Load() {
		return coreclient.ChangeProxyResult{}, ErrClosed
	}
	profile, ok := a.ActiveProfile()
	if !ok {
		return coreclient.ChangeProxyResult{}, errors.New("no active profile")
	}
	result, err := a.activeClient().Select(group, proxy)
	if err != nil || result.Message != "" {
		return result, err
	}
	if result.Changed {
		settings := a.GetSettings()
		if settings.CloseConnectionsOnChange {
			_ = a.activeClient().CloseAllConnections()
		} else {
			_ = a.activeClient().ResetConnections()
		}
	}
	if _, err := a.updateCatalog(func(store *catalog.Store) error {
		entry := store.ProfileByID(profile.ID)
		if entry == nil {
			return profileNotFound(profile.Name)
		}
		if entry.Selected == nil {
			entry.Selected = map[string]string{}
		}
		if proxy == "" {
			delete(entry.Selected, group)
		} else {
			entry.Selected[group] = proxy
		}
		return nil
	}); err != nil {
		return result, err
	}
	return result, nil
}

// selectedMap returns only the active profile's selections.
func (a *App) selectedMap(profile Profile) map[string]string {
	selected := map[string]string{}
	if profile.ID == "" {
		return selected
	}
	store, err := a.catalog.Load()
	if err != nil {
		return selected
	}
	entry := store.ProfileByID(profile.ID)
	if entry == nil {
		return selected
	}
	for group, proxy := range entry.Selected {
		selected[group] = proxy
	}
	return selected
}

func (a *App) TestDelay(name, testURL string) (*core.Delay, error) {
	settings := a.GetSettings()
	if strings.TrimSpace(testURL) == "" {
		testURL = settings.TestURL
	}
	return a.activeClient().TestDelay(name, testURL, settings.DelayTestTimeout)
}

func (a *App) ValidateProfile(name string) error {
	profile, ok := a.FindProfile(name)
	if !ok {
		return profileNotFound(name)
	}
	return a.validateProfileConfig(profile)
}

func (a *App) Traffic() (coreclient.Traffic, error) {
	return a.activeClient().Traffic(a.GetSettings().OnlyStatisticsProxy)
}

func (a *App) TotalTraffic() (coreclient.Traffic, error) {
	return a.activeClient().TotalTraffic(a.GetSettings().OnlyStatisticsProxy)
}

func (a *App) Connections() (coreclient.Snapshot, error) {
	return a.activeClient().Connections()
}

func (a *App) CloseConnection(id string) error {
	return a.activeClient().CloseConnection(id)
}

func (a *App) CloseAllConnections() error {
	return a.activeClient().CloseAllConnections()
}

func (a *App) Memory() (coreclient.MemoryStats, error) {
	return a.activeClient().Memory()
}

func (a *App) GC() error {
	return a.activeClient().GC()
}

func (a *App) LookupIPQuality(ctx context.Context, ip string) (*ipquality.Quality, error) {
	if a.ipQuality == nil {
		return nil, errors.New("IP quality cache is unavailable")
	}
	lookupCtx, cancel := context.WithTimeout(ctx, ipquality.DefaultTimeout)
	defer cancel()
	return a.ipQuality.Lookup(lookupCtx, ip)
}

func (a *App) OutboundIP(proxyName string, urls []string, timeoutMs int64) (*core.OutboundIpResult, error) {
	return a.activeClient().OutboundIP(proxyName, urls, timeoutMs)
}

func (a *App) ServiceCheck(proxyName string, names []string, timeoutMs int64) ([]core.ServiceCheckItem, error) {
	return a.activeClient().ServiceCheck(proxyName, names, timeoutMs)
}

func (a *App) ClearDNSCache() error {
	return a.activeClient().ClearDNSCache()
}

func (a *App) Close() {
	// Detach the callback before taking lifecycleMu; a sink may call an App
	// method that needs that lock while the core is still delivering events.
	a.StopScheduler()
	a.StopConnectivityWatch()
	a.stopExternalWatch()
	a.local.SetEventListener(func([]byte) {})
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if a.closed.Swap(true) {
		return
	}
	if a.running {
		_ = a.activeClient().StopListener()
		a.running = false
	}
	_ = a.stopRemoteLocked()
	_ = a.clearSystemProxyLocked()
	if a.coreInitialized {
		_ = a.local.StopLog()
		a.local.Shutdown()
		a.coreInitialized = false
		a.validateProxies = nil
		a.validateFilters = nil
	}
	a.setClient(a.local)
	a.local.SetEventListener(nil)
	a.sinksMu.Lock()
	a.sinks = nil
	a.sinksMu.Unlock()
}

func (a *App) applySystemProxyLocked(enable bool) error {
	if !enable {
		return a.clearSystemProxyLocked()
	}
	settings := a.GetSettings()
	if err := a.setSystemProxy(settings.MixedPort, true, settings.BypassDomain); err != nil {
		a.systemProxyApplied = false
		return err
	}
	a.systemProxyApplied = true
	return nil
}

func (a *App) clearSystemProxyLocked() error {
	if !a.systemProxyApplied {
		return nil
	}
	if err := a.setSystemProxy(0, false, nil); err != nil {
		return err
	}
	a.systemProxyApplied = false
	return nil
}

func (a *App) options(settings Settings) coreclient.Options {
	return coreclient.Options{
		TestURL:          settings.TestURL,
		SkipCertVerify:   settings.SkipCertVerify,
		DelayTestTimeout: settings.DelayTestTimeout,
	}
}
