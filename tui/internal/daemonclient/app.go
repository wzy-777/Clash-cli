package daemonclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"core"

	"github.com/wzy-777/Clash-cli/tui/internal/app"
	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
	"github.com/wzy-777/Clash-cli/tui/internal/control"
	"github.com/wzy-777/Clash-cli/tui/internal/coreclient"
	"github.com/wzy-777/Clash-cli/tui/internal/daemon"
	"github.com/wzy-777/Clash-cli/tui/internal/ipquality"
	"github.com/wzy-777/Clash-cli/tui/internal/tui"
)

type App struct {
	client *control.Client

	protocolVersion int
	methods         map[string]struct{}
	socketPath      string
	events          chan coreclient.Event
	ipQuality       *ipquality.Cache

	mu       sync.RWMutex
	status   app.Status
	settings app.Settings
	profiles []app.Profile
	active   string
	closed   bool
}

var _ tui.Application = (*App)(nil)

func Dial(socketPath string) (*App, error) {
	client, err := daemon.DialConfig{SocketPath: socketPath, Timeout: 5 * time.Second}.Dial()
	if err != nil {
		return nil, err
	}
	application, err := New(client)
	if err != nil {
		_ = client.Close()
		return nil, err
	}
	application.mu.Lock()
	application.socketPath = socketPath
	application.mu.Unlock()
	return application, nil
}

func New(client *control.Client) (*App, error) {
	if client == nil {
		return nil, errors.New("daemonclient: control client is required")
	}
	application := &App{
		client:          client,
		protocolVersion: control.ProtocolVersion,
		events:          make(chan coreclient.Event, clientEventQueue),
		ipQuality:       ipquality.NewCache(),
	}
	if err := application.handshake(); err != nil {
		return nil, err
	}
	var subscription control.SubscribeResult
	if err := client.Call(control.MethodAppSubscribe, nil, &subscription); err != nil {
		return nil, fmt.Errorf("daemonclient: subscribe: %w", err)
	}
	if err := application.refreshStatus(); err != nil {
		return nil, err
	}
	if _, err := application.ListProfiles(); err != nil {
		return nil, err
	}
	go application.forwardEvents()
	return application, nil
}

const clientEventQueue = 256

func (a *App) forwardEvents() {
	defer close(a.events)
	for event := range a.client.Events() {
		a.applyEvent(event)
		select {
		case a.events <- event:
		default:
		}
	}
}

func (a *App) applyEvent(event coreclient.Event) {
	payload, ok := app.AppEventOf(event)
	if !ok {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	switch event.Type {
	case app.EventTypeSettingsChanged:
		if payload.Settings != nil {
			a.settings = *payload.Settings
			a.status.Settings = *payload.Settings
		}
		if payload.ActiveProfile != "" || payload.Settings != nil {
			a.active = payload.ActiveProfile
			a.status.ActiveProfile = payload.ActiveProfile
		}
	case app.EventTypeProfilesChanged:
		a.profiles = nil
	case app.EventTypeCoreState:
		if payload.Running != nil {
			a.status.Running = *payload.Running
		}
		if payload.Settings != nil {
			a.settings = *payload.Settings
			a.status.Settings = *payload.Settings
		}
		a.active = payload.ActiveProfile
		a.status.ActiveProfile = payload.ActiveProfile
	}
}

func (a *App) handshake() error {
	var hello control.HelloResult
	err := a.client.Call(control.MethodDaemonHello, nil, &hello)
	if err != nil {
		if control.IsNotImplemented(err) {
			return nil
		}
		return fmt.Errorf("daemonclient: handshake: %w", err)
	}
	a.protocolVersion = hello.ProtocolVersion
	a.methods = make(map[string]struct{}, len(hello.Methods))
	for _, method := range hello.Methods {
		a.methods[method] = struct{}{}
	}
	return nil
}

func (a *App) ProtocolVersion() int {
	return a.protocolVersion
}

func (a *App) CapabilitiesKnown() bool {
	return a.methods != nil
}

func (a *App) Supports(method string) bool {
	_, ok := a.methods[method]
	return ok
}

func (a *App) Close() error {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return nil
	}
	a.closed = true
	a.mu.Unlock()
	_ = a.client.Call(control.MethodAppUnsubscribe, nil, nil)
	return a.client.Close()
}

func (a *App) Reconnect() (tui.Application, error) {
	a.mu.RLock()
	socket := a.socketPath
	closed := a.closed
	a.mu.RUnlock()
	if socket == "" {
		return nil, errors.New("daemonclient: no daemon socket to reconnect")
	}
	if !closed {
		_ = a.Close()
	}
	return Dial(socket)
}

func (a *App) StorageDir() string {
	a.mu.RLock()
	dir := a.status.DataDir
	a.mu.RUnlock()
	return dir
}

func (a *App) Events() <-chan coreclient.Event {
	return a.events
}

func (a *App) refreshStatus() error {
	var status app.Status
	if err := a.client.Call(control.MethodAppState, nil, &status); err != nil {
		return fmt.Errorf("daemonclient: read state: %w", err)
	}
	a.mu.Lock()
	a.status = status
	a.settings = status.Settings
	a.active = status.ActiveProfile
	a.mu.Unlock()
	return nil
}

func (a *App) Running() bool {
	if err := a.refreshStatus(); err != nil {
		a.mu.RLock()
		defer a.mu.RUnlock()
		return a.status.Running
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.status.Running
}

func (a *App) GetSettings() app.Settings {
	var settings app.Settings
	if err := a.client.Call(control.MethodSettingsGet, nil, &settings); err == nil {
		a.mu.Lock()
		a.settings = settings
		a.mu.Unlock()
		return settings
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.settings
}

func (a *App) ListProfiles() ([]app.Profile, error) {
	var result struct {
		Profiles []app.Profile `json:"profiles"`
		Active   string        `json:"active"`
	}
	if err := a.client.Call(control.MethodProfilesList, nil, &result); err != nil {
		return nil, err
	}
	if result.Profiles == nil {
		result.Profiles = []app.Profile{}
	}
	a.mu.Lock()
	a.profiles = result.Profiles
	a.active = result.Active
	a.mu.Unlock()
	return result.Profiles, nil
}

func (a *App) ActiveProfile() (app.Profile, bool) {
	a.mu.RLock()
	active := a.active
	profiles := append([]app.Profile(nil), a.profiles...)
	a.mu.RUnlock()
	if active == "" {
		return app.Profile{}, false
	}
	for _, profile := range profiles {
		if profile.Name == active || profile.ID == active {
			return profile, true
		}
	}
	profiles, err := a.ListProfiles()
	if err != nil {
		return app.Profile{}, false
	}
	for _, profile := range profiles {
		if profile.Name == active || profile.ID == active {
			return profile, true
		}
	}
	return app.Profile{}, false
}

func (a *App) Start() error {
	return a.callStatus(control.MethodAppStart, nil)
}

func (a *App) Stop() error {
	return a.callStatus(control.MethodAppStop, nil)
}

func (a *App) Reload() error {
	return a.callStatus(control.MethodProfilesReload, nil)
}

func (a *App) callStatus(method string, args any) error {
	var result struct {
		State app.Status `json:"state"`
	}
	if err := a.client.Call(method, args, &result); err != nil {
		return err
	}
	a.mu.Lock()
	a.status = result.State
	a.settings = result.State.Settings
	a.active = result.State.ActiveProfile
	a.mu.Unlock()
	return nil
}

func (a *App) ToggleSystemProxy() (bool, error) {
	settings := a.GetSettings()
	enabled := !settings.SystemProxy
	err := a.ModifySettings(func(settings app.Settings) app.Settings {
		settings.SystemProxy = enabled
		return settings
	})
	return enabled, err
}

func (a *App) ModifySetting(key, value string) (app.Settings, error) {
	var result struct {
		Settings app.Settings `json:"settings"`
	}
	err := a.client.Call(control.MethodSettingsSet, map[string]string{
		"key":   key,
		"value": value,
	}, &result)
	if err != nil {
		return a.GetSettings(), err
	}
	a.mu.Lock()
	a.settings = result.Settings
	a.active = result.Settings.ActiveProfile
	a.mu.Unlock()
	return result.Settings, nil
}

func (a *App) ModifySettings(update func(app.Settings) app.Settings) error {
	if update == nil {
		return errors.New("daemonclient: settings update is nil")
	}
	current := a.GetSettings()
	updated := update(current)
	for _, change := range settingsChanges(current, updated) {
		var result struct {
			Settings app.Settings `json:"settings"`
		}
		err := a.client.Call(control.MethodSettingsSet, map[string]string{
			"key":   change.key,
			"value": change.value,
		}, &result)
		if err != nil {
			return err
		}
		current = result.Settings
		a.mu.Lock()
		a.settings = current
		a.mu.Unlock()
	}
	return nil
}

type settingChange struct {
	key   string
	value string
}

func settingsChanges(current, updated app.Settings) []settingChange {
	changes := make([]settingChange, 0, 4)
	addBool := func(key string, before, after bool) {
		if before != after {
			changes = append(changes, settingChange{key: key, value: strconv.FormatBool(after)})
		}
	}
	addInt := func(key string, before, after int) {
		if before != after {
			changes = append(changes, settingChange{key: key, value: strconv.Itoa(after)})
		}
	}
	addInt64 := func(key string, before, after int64) {
		if before != after {
			changes = append(changes, settingChange{key: key, value: strconv.FormatInt(after, 10)})
		}
	}
	addJoined := func(key string, before, after []string) {
		beforeValue := strings.Join(before, ",")
		afterValue := strings.Join(after, ",")
		if beforeValue != afterValue {
			changes = append(changes, settingChange{key: key, value: afterValue})
		}
	}
	addString := func(key, before, after string) {
		if before != after {
			changes = append(changes, settingChange{key: key, value: after})
		}
	}
	addJSON := func(key string, before, after any) {
		if reflect.DeepEqual(before, after) {
			return
		}
		data, err := json.Marshal(after)
		if err == nil {
			changes = append(changes, settingChange{key: key, value: string(data)})
		}
	}
	addInt("mixed-port", current.MixedPort, updated.MixedPort)
	addInt("http-port", current.HTTPPort, updated.HTTPPort)
	addInt("socks-port", current.SocksPort, updated.SocksPort)
	addInt("redir-port", current.RedirPort, updated.RedirPort)
	addInt("tproxy-port", current.TProxyPort, updated.TProxyPort)
	addString("mode", current.Mode, updated.Mode)
	addString("log-level", current.LogLevel, updated.LogLevel)
	addBool("allow-lan", current.AllowLan, updated.AllowLan)
	addBool("ipv6", current.IPv6, updated.IPv6)
	addBool("tun", current.Tun, updated.Tun)
	addString("tun-stack", current.TunStack, updated.TunStack)
	addBool("system-proxy", current.SystemProxy, updated.SystemProxy)
	addString("test-url", current.TestURL, updated.TestURL)
	addInt64("delay-timeout", current.DelayTestTimeout, updated.DelayTestTimeout)
	addBool("skip-cert-verify", current.SkipCertVerify, updated.SkipCertVerify)
	addBool("auto-update", current.AutoUpdate, updated.AutoUpdate)
	addInt("update-interval", current.UpdateInterval, updated.UpdateInterval)
	addBool("webdav-backup", current.WebDAVBackup, updated.WebDAVBackup)
	addInt("webdav-interval", current.WebDAVInterval, updated.WebDAVInterval)
	addBool("geo-auto-update", current.GeoAutoUpdate, updated.GeoAutoUpdate)
	addInt("geo-update-interval", current.GeoUpdateInterval, updated.GeoUpdateInterval)
	addString("geoip-url", current.GeoIPURL, updated.GeoIPURL)
	addString("geosite-url", current.GeoSiteURL, updated.GeoSiteURL)
	addString("mmdb-url", current.MMDBURL, updated.MMDBURL)
	addString("asn-url", current.ASNURL, updated.ASNURL)
	addBool("auto-start", current.AutoStart, updated.AutoStart)
	addString("language", current.Language, updated.Language)
	addBool("hide-ip", current.HideIP, updated.HideIP)
	addJoined("service-order", current.ServiceOrder, updated.ServiceOrder)
	addJoined("service-disabled", current.DisabledServices, updated.DisabledServices)
	addBool("authentication", current.Authentication, updated.Authentication)
	addString("auth-username", current.AuthUsername, updated.AuthUsername)
	addString("auth-password", current.AuthPassword, updated.AuthPassword)
	addBool("external-controller", current.ExternalController, updated.ExternalController)
	addString("external-controller-address", current.ExternalControllerAddress, updated.ExternalControllerAddress)
	addString("external-controller-secret", current.ExternalControllerSecret, updated.ExternalControllerSecret)
	addBool("external-ui", current.ExternalUI, updated.ExternalUI)
	addJSON("hosts", current.Hosts, updated.Hosts)
	addBool("unified-delay", current.UnifiedDelay, updated.UnifiedDelay)
	addBool("tcp-concurrent", current.TCPConcurrent, updated.TCPConcurrent)
	addString("geodata-loader", current.GeodataLoader, updated.GeodataLoader)
	addBool("append-system-dns", current.AppendSystemDNS, updated.AppendSystemDNS)
	addJSON("app-dns", current.AppDNS, updated.AppDNS)
	addJSON("app-tun", current.AppTUN, updated.AppTUN)
	addString("interface-name-mode", current.InterfaceNameMode, updated.InterfaceNameMode)
	addString("interface-name", current.InterfaceName, updated.InterfaceName)
	addBool("bypass-private-route", current.BypassPrivateRoute, updated.BypassPrivateRoute)
	addBool("disable-keep-alive", current.DisableKeepAlive, updated.DisableKeepAlive)
	addInt("keep-alive-idle", current.KeepAliveIdle, updated.KeepAliveIdle)
	addInt("keep-alive-interval", current.KeepAliveInterval, updated.KeepAliveInterval)
	addInt("routing-mark", current.RoutingMark, updated.RoutingMark)
	addJSON("bypass-domain", current.BypassDomain, updated.BypassDomain)
	addJSON("user-agents", current.UserAgents, updated.UserAgents)
	addJSON("filters", current.Filters, updated.Filters)
	addString("user-agent", current.UserAgent, updated.UserAgent)
	addBool("check-certificate", current.CheckCertificate, updated.CheckCertificate)
	addString("find-process-mode", current.FindProcessMode, updated.FindProcessMode)
	addBool("close-connections-on-change", current.CloseConnectionsOnChange, updated.CloseConnectionsOnChange)
	addBool("only-statistics-proxy", current.OnlyStatisticsProxy, updated.OnlyStatisticsProxy)
	return changes
}

func (a *App) ImportProfile(source string) (app.Profile, error) {
	source = localSourcePath(source)
	var result struct {
		Profile app.Profile `json:"profile"`
	}
	err := a.client.Call(control.MethodProfilesImport, map[string]string{"source": source}, &result)
	if err == nil {
		_, _ = a.ListProfiles()
	}
	return result.Profile, err
}

func localSourcePath(source string) string {
	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") ||
		strings.HasPrefix(source, "file://") {
		return source
	}
	if absolute, err := filepath.Abs(source); err == nil {
		return absolute
	}
	return source
}

func (a *App) UpdateProfile(name string) (app.Profile, error) {
	var result struct {
		Profile app.Profile `json:"profile"`
	}
	err := a.client.Call(control.MethodProfilesUpdate, map[string]string{"name": name}, &result)
	if err == nil {
		_, _ = a.ListProfiles()
	}
	return result.Profile, err
}

func (a *App) UpdateProfiles(names []string, concurrency int) []app.ProfileUpdateOutcome {
	outcomes := make([]app.ProfileUpdateOutcome, len(names))
	if len(names) == 0 {
		return outcomes
	}
	if concurrency <= 0 {
		concurrency = 4
	}
	if concurrency > len(names) {
		concurrency = len(names)
	}
	jobs := make(chan int)
	var workers sync.WaitGroup
	workers.Add(concurrency)
	for worker := 0; worker < concurrency; worker++ {
		go func() {
			defer workers.Done()
			for index := range jobs {
				profile, err := a.UpdateProfile(names[index])
				outcomes[index] = app.ProfileUpdateOutcome{
					Name:    profile.Name,
					Profile: profile,
					Err:     err,
				}
				if outcomes[index].Name == "" {
					outcomes[index].Name = names[index]
				}
			}
		}()
	}
	for index := range names {
		jobs <- index
	}
	close(jobs)
	workers.Wait()
	return outcomes
}

func (a *App) MoveProfile(from, to int) error {
	err := a.client.Call(control.MethodProfilesMove, map[string]int{"from": from, "to": to}, nil)
	if err == nil {
		_, _ = a.ListProfiles()
	}
	return err
}

func (a *App) DeleteProfile(name string) error {
	err := a.client.Call(control.MethodProfilesDelete, map[string]any{"name": name, "yes": true}, nil)
	if err == nil {
		_, _ = a.ListProfiles()
	}
	return err
}

func (a *App) Activate(name string) error {
	return a.callStatus(control.MethodProfilesActivate, map[string]string{"name": name})
}

func (a *App) ValidateProfile(name string) error {
	return a.client.Call(control.MethodProfilesValidate, map[string]string{"name": name}, nil)
}

func (a *App) CreateCustomProfile(label string) (app.Profile, error) {
	var result struct {
		Profile app.Profile `json:"profile"`
	}
	err := a.client.Call(control.MethodProfilesCreateCustom, map[string]string{"label": label}, &result)
	if err == nil {
		_, _ = a.ListProfiles()
	}
	return result.Profile, err
}

func (a *App) CustomProfileDocument(name string) ([]byte, error) {
	var result struct {
		Document string `json:"document"`
	}
	if err := a.client.Call(control.MethodProfilesDocument, map[string]string{"name": name}, &result); err != nil {
		return nil, err
	}
	return []byte(result.Document), nil
}

func (a *App) ApplyCustomProfileDocument(name string, data []byte) error {
	return a.callStatus(control.MethodProfilesApplyDocument, map[string]string{
		"name":     name,
		"document": string(data),
	})
}

func (a *App) OverrideDocument(name, section string) ([]byte, error) {
	var result struct {
		Document string `json:"document"`
	}
	if err := a.client.Call(control.MethodProfilesOverrideDoc, map[string]string{
		"name":    name,
		"section": section,
	}, &result); err != nil {
		return nil, err
	}
	return []byte(result.Document), nil
}

func (a *App) ApplyOverrideDocument(name, section string, data []byte) error {
	return a.callStatus(control.MethodProfilesOverrideApply, map[string]string{
		"name":     name,
		"section":  section,
		"document": string(data),
	})
}

func (a *App) Proxies() (coreclient.ProxiesData, error) {
	var data coreclient.ProxiesData
	err := a.client.Call(control.MethodProxyList, nil, &data)
	return data, err
}

func (a *App) Select(group, proxy string) (coreclient.ChangeProxyResult, error) {
	var result struct {
		Changed bool   `json:"changed"`
		Message string `json:"message"`
	}
	err := a.client.Call(control.MethodProxySelect, map[string]string{
		"group": group,
		"proxy": proxy,
	}, &result)
	return coreclient.ChangeProxyResult{Changed: result.Changed, Message: result.Message}, err
}

func (a *App) TestDelay(name, url string) (*core.Delay, error) {
	var delay *core.Delay
	err := a.client.Call(control.MethodProxyTestDelay, map[string]string{"name": name, "url": url}, &delay)
	return delay, err
}

func (a *App) Traffic() (coreclient.Traffic, error) {
	var traffic coreclient.Traffic
	err := a.client.Call(control.MethodTrafficCurrent, nil, &traffic)
	return traffic, err
}

func (a *App) TotalTraffic() (coreclient.Traffic, error) {
	var traffic coreclient.Traffic
	err := a.client.Call(control.MethodTrafficTotal, nil, &traffic)
	return traffic, err
}

func (a *App) Memory() (coreclient.MemoryStats, error) {
	var stats coreclient.MemoryStats
	err := a.client.Call(control.MethodCoreMemory, nil, &stats)
	return stats, err
}

func (a *App) GC() error {
	return a.client.Call(control.MethodCoreGC, nil, nil)
}

func (a *App) AddProxyToLocal(name string) (app.LocalProxyResult, error) {
	var result app.LocalProxyResult
	err := a.client.Call(control.MethodProxyAddLocal, map[string]string{"name": name}, &result)
	return result, err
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
	var result *core.OutboundIpResult
	err := a.client.Call(control.MethodProbeOutboundIP, map[string]any{
		"proxy-name": proxyName,
		"urls":       urls,
		"timeout":    timeoutMs,
	}, &result)
	return result, err
}

func (a *App) ServiceCheck(proxyName string, names []string, timeoutMs int64) ([]core.ServiceCheckItem, error) {
	var items []core.ServiceCheckItem
	err := a.client.Call(control.MethodProbeServices, map[string]any{
		"proxy-name": proxyName,
		"names":      names,
		"timeout":    timeoutMs,
	}, &items)
	if items == nil {
		items = []core.ServiceCheckItem{}
	}
	return items, err
}

func (a *App) Connections() (coreclient.Snapshot, error) {
	var snapshot coreclient.Snapshot
	err := a.client.Call(control.MethodConnectionsList, nil, &snapshot)
	return snapshot, err
}

func (a *App) CloseConnection(id string) error {
	return a.client.Call(control.MethodConnectionsClose, map[string]string{"id": id}, nil)
}

func (a *App) CloseAllConnections() error {
	return a.client.Call(control.MethodConnectionsCloseAll, nil, nil)
}

func (a *App) Rules() ([]app.Rule, error) {
	var rules []app.Rule
	err := a.client.Call(control.MethodRulesList, nil, &rules)
	if rules == nil {
		rules = []app.Rule{}
	}
	return rules, err
}

func (a *App) DueProfiles(now time.Time) []app.Profile {
	var result struct {
		Profiles []app.Profile `json:"profiles"`
	}
	if err := a.client.Call(control.MethodAppAutoUpdate, map[string]any{"now": now}, &result); err != nil {
		return []app.Profile{}
	}
	if result.Profiles == nil {
		return []app.Profile{}
	}
	return result.Profiles
}

func (a *App) WebDAVBackupDue(now time.Time) bool {
	var result struct {
		Due bool `json:"due"`
	}
	if err := a.client.Call(control.MethodWebDAVBackupDue, map[string]any{"now": now}, &result); err != nil {
		return false
	}
	return result.Due
}

func (a *App) BackupToWebDAV(ctx context.Context) (app.BackupSummary, error) {
	return a.WebDAVBackup(ctx, "", "")
}

func (a *App) WebDAVBackup(ctx context.Context, archivePath, remote string) (app.BackupSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
	}
	var summary app.BackupSummary
	err := a.client.CallContext(ctx, control.MethodWebDAVBackup, map[string]string{
		"archive_path": archivePath,
		"remote":       remote,
	}, &summary)
	return summary, err
}

func (a *App) FindProfile(name string) (app.Profile, bool) {
	a.mu.RLock()
	profiles := append([]app.Profile(nil), a.profiles...)
	a.mu.RUnlock()
	if len(profiles) == 0 {
		var err error
		profiles, err = a.ListProfiles()
		if err != nil {
			return app.Profile{}, false
		}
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
	return app.Profile{}, false
}

func (a *App) ApplyProfileForInspection() error {
	return nil
}

func (a *App) ProfileSource(name string) ([]byte, error) {
	var result struct {
		Document string `json:"document"`
	}
	if err := a.client.Call(control.MethodProfilesSource, map[string]string{"name": name}, &result); err != nil {
		return nil, err
	}
	return []byte(result.Document), nil
}

func (a *App) ApplyProfileSource(name string, data []byte) error {
	return a.callStatus(control.MethodProfilesSourceApply, map[string]string{
		"name":     name,
		"document": string(data),
	})
}

func (a *App) ProfileOverrides(name string) (catalog.ProfileOverrides, error) {
	var overrides catalog.ProfileOverrides
	err := a.client.Call(control.MethodProfilesOverrides, map[string]string{"name": name}, &overrides)
	return overrides, err
}

func (a *App) SetProfileOverride(name, section, key string, value any) error {
	return a.callStatus(control.MethodProfilesOverrideSet, map[string]any{
		"name":    name,
		"section": section,
		"key":     key,
		"value":   value,
	})
}

func (a *App) UnsetProfileOverride(name, section, key string) error {
	return a.callStatus(control.MethodProfilesOverrideUnset, map[string]string{
		"name":    name,
		"section": section,
		"key":     key,
	})
}

func (a *App) ProfileProviderOptions(name string) (map[string]catalog.ProxyProviderOptions, error) {
	var options map[string]catalog.ProxyProviderOptions
	err := a.client.Call(control.MethodProfilesProviderOptions, map[string]string{"name": name}, &options)
	if options == nil {
		options = map[string]catalog.ProxyProviderOptions{}
	}
	return options, err
}

func (a *App) SetProfileProviderOption(name, provider, field string, value any) error {
	return a.callStatus(control.MethodProfilesProviderOptionSet, map[string]any{
		"name":     name,
		"provider": provider,
		"field":    field,
		"value":    value,
	})
}

func (a *App) UnsetProfileProviderOption(name, provider, field string) error {
	return a.callStatus(control.MethodProfilesProviderOptionUnset, map[string]string{
		"name":     name,
		"provider": provider,
		"field":    field,
	})
}

func (a *App) ClearDNSCache() error {
	return a.client.Call(control.MethodDNSClearCache, nil, nil)
}

func (a *App) RecentLogs() []coreclient.Event {
	var logs []coreclient.Event
	if err := a.client.Call(control.MethodLogsRecent, nil, &logs); err != nil {
		return nil
	}
	return logs
}

func (a *App) WebDAVSettings() (app.WebDAVSettings, error) {
	var settings app.WebDAVSettings
	err := a.client.Call(control.MethodWebDAVSettings, nil, &settings)
	return settings, err
}

func (a *App) SaveWebDAVSettings(settings app.WebDAVSettings) error {
	return a.client.Call(control.MethodWebDAVConfigure, settings, nil)
}

func (a *App) CheckWebDAV(ctx context.Context) error {
	return a.client.CallContext(ctx, control.MethodWebDAVCheck, nil, nil)
}

func (a *App) CreateBackup(archivePath string) (app.BackupSummary, error) {
	var summary app.BackupSummary
	err := a.client.Call(control.MethodBackupCreate, map[string]string{"path": archivePath}, &summary)
	return summary, err
}

func (a *App) RestoreBackup(archivePath string) (app.RestoreSummary, error) {
	return a.RestoreBackupWithOptions(archivePath, app.RestoreOptions{})
}

func (a *App) RestoreBackupWithOptions(archivePath string, options app.RestoreOptions) (app.RestoreSummary, error) {
	var summary app.RestoreSummary
	err := a.client.Call(control.MethodBackupRestore, map[string]any{
		"path":          archivePath,
		"yes":           true,
		"profiles_only": options.ProfilesOnly,
		"strategy":      string(options.Strategy),
	}, &summary)
	return summary, err
}

func (a *App) ResetTraffic() error {
	return a.client.Call(control.MethodTrafficReset, nil, nil)
}

func (a *App) NetworkChanged() error {
	return a.client.Call(control.MethodNetworkChange, nil, nil)
}

func (a *App) WatchRoute(watch bool) (*core.RouteState, error) {
	var state *core.RouteState
	err := a.client.Call(control.MethodRouteWatch, map[string]any{"watch": watch}, &state)
	return state, err
}

func (a *App) CheckRoutes(routes [][]core.RouteHit) (*core.RouteCheck, error) {
	if routes == nil {
		routes = [][]core.RouteHit{}
	}
	var check *core.RouteCheck
	err := a.client.Call(control.MethodRouteCheck, map[string]any{"routes": routes}, &check)
	return check, err
}
