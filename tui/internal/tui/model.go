package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"core"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/wzy-777/Clash-cli/tui/internal/app"
	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
	"github.com/wzy-777/Clash-cli/tui/internal/coreclient"
	"github.com/wzy-777/Clash-cli/tui/internal/format"
	"github.com/wzy-777/Clash-cli/tui/internal/i18n"
	"github.com/wzy-777/Clash-cli/tui/internal/ipquality"
)

type Page int

const (
	PageDashboard Page = iota
	PageProxies
	PageConnections
	PageLogs
	PageProfiles
	PageSettings
	PageDNS
	PageRules
	PageIP
	PageProviders
	pageCount
)

var pageTitles = []string{"Dash", "Proxies", "Conns", "Logs", "Profiles", "Settings", "DNS", "Rules", "IP", "Providers"}

type delayState struct {
	Value  int32
	Tested bool
}

type proxyNode struct {
	Name   string
	Type   string
	Group  bool
	Delay  int32
	Tested bool
}

type proxyGroup struct {
	Name    string
	Type    string
	Now     string
	TestURL string
	Fixed   string
	Nodes   []proxyNode
}

type proxySortMode int

const (
	proxySortDefault proxySortMode = iota
	proxySortDelay
	proxySortName
)

const (
	maxTrafficSamples = 30
	maxServiceNodes   = 16
)

const (
	proxyPaneGroups = iota
	proxyPaneNodes
)

// Dashboard rows, in renderDashboard order.
const (
	dashStatus = iota
	dashProfile
	dashListen
	dashMode
	dashLog
	dashSystem
	dashOutbound
	dashTraffic
	dashTotal
	dashMemory
	dashData
	dashRowCount
)

type logEntry struct {
	Time    time.Time
	Level   string
	Payload string
	Parsed  logPayload
}

type Model struct {
	app Application

	language i18n.Language

	page          Page
	menuFocus     bool
	width, height int
	running       bool
	activeProfile string
	settings      app.Settings
	profiles      []app.Profile
	profileIndex  int
	dashIndex     int

	groups            []proxyGroup
	allGroups         []proxyGroup
	groupIndex        int
	nodeIndex         int
	proxyPane         int
	proxyQuery        string
	proxySearch       bool
	proxySort         proxySortMode
	hideTimeouts      bool
	proxySearchBox    textinput.Model
	proxyFilterMatch  func(string) bool
	proxyFilterPreset string

	connections []coreclient.TrackerInfo
	connIndex   int
	connFeed    connFeedKind
	connSort    connSortKey
	connSortAsc bool
	connGroup   connGroupKind
	connFilter  connFilterState
	connMenu    connMenuKind
	connFacet   int
	connValue   int
	connSearch  string
	connDetail  *coreclient.TrackerInfo
	connSamples map[string]connSample
	connSpeeds  map[string]connSpeed
	recent      *recentRequests

	rules          []app.Rule
	ruleIndex      int
	addedRules     []catalog.Rule
	rulesAddedView bool
	ruleSearch     string
	ruleConfirmID  string
	ruleEditorMode int
	ruleEditorID   string
	ruleInput      textinput.Model
	rulePresetMode bool
	rulePreset     int
	rulePresetSet  map[int]bool

	ruleProviders     []catalog.RuleProvider
	ruleProviderIndex int
	confirmProvider   string
	pendingProvider   catalog.RuleProvider

	scripts        []catalog.Script
	scriptIndex    int
	scriptsMode    bool
	scriptNameMode bool
	scriptInput    textinput.Model
	confirmScript  string

	providersMode     bool
	externalProviders []core.ExternalProvider
	providerIndex     int

	previewMode   bool
	previewTitle  string
	previewText   string
	previewOffset int

	shareLinkMode   bool
	shareLinkTarget string
	shareInput      textinput.Model

	geoUpdating map[string]bool

	ipResult     *core.OutboundIpResult
	ipInfo       *ipquality.Info
	ipQuality    *ipquality.Quality
	ipQualityErr string
	ipServices   []core.ServiceCheckItem
	ipIndex      int
	ipTarget     string
	ipCheckedAt  time.Time
	serviceInfos map[string]*ipquality.Info

	serviceManage         bool
	serviceManageIndex    int
	serviceManageOrder    []string
	serviceManageDisabled map[string]bool

	outboundInfo      *ipquality.Info
	outboundCheckedAt time.Time
	outboundTarget    string
	outboundPending   bool

	memoryStats     coreclient.MemoryStats
	memoryMode      bool
	memoryFreed     uint64
	memoryFreedAt   time.Time
	memoryReleasing bool

	logs       []logEntry
	logLevels  [4]bool
	logFollow  bool
	logOffset  int
	logSearch  string
	logMenu    bool
	logMenuRow int

	queries   dnsRing
	dnsFollow bool
	dnsOffset int
	dnsSearch string
	dnsFilter dnsFilterState
	dnsMenu   bool
	dnsFacet  int
	dnsValue  int
	dnsDetail *coreclient.DNSEvent

	traffic        coreclient.Traffic
	total          coreclient.Traffic
	trafficHistory []coreclient.Traffic
	memory         uint64
	delays         map[string]delayState

	busy          string
	err           string
	notice        string
	noticeAt      time.Time
	help          bool
	importMode    bool
	createCustom  bool
	importInput   textinput.Model
	confirmDelete string

	settingIndex int
	editMode     bool
	editField    string
	editInput    textinput.Model
	searchMode   string
	searchInput  textinput.Model

	filtersManage    bool
	filterIndex      int
	filterEditor     int
	filterEditIndex  int
	filterFocus      int
	filterConfirm    int
	filterError      string
	filterLabelInput textinput.Model
	filterRegexInput textinput.Model

	tick    int
	eventCh <-chan coreclient.Event

	disconnected     bool
	reconnectAttempt int

	updating  atomic.Bool
	backingUp atomic.Bool
}

type tickMsg time.Time

type eventMsg coreclient.Event

type eventChannelClosedMsg struct{}

type reconnectMsg struct {
	app Application
	err error
}

type reconnectRetryMsg struct{}

type recentLogsMsg []coreclient.Event

type profilesMsg struct {
	profiles []app.Profile
	err      error
}

type actionMsg struct {
	note string
	err  error
}

type delayResultMsg struct {
	name   string
	value  int32
	tested bool
	err    error
}

type delaysResultMsg struct {
	results map[string]int32
}

type ipResultMsg struct {
	result *core.OutboundIpResult
	err    error
}

type qualityResultMsg struct {
	ip      string
	quality *ipquality.Quality
	err     error
}

type outboundInfoMsg struct {
	target string
	info   *ipquality.Info
	err    error
}

type serviceInfosMsg struct {
	infos map[string]*ipquality.Info
}

type memoryReleaseMsg struct {
	before coreclient.MemoryStats
	after  coreclient.MemoryStats
	err    error
}

type servicesResultMsg struct {
	items []core.ServiceCheckItem
	err   error
}

type sourceEditorFinishedMsg struct {
	name string
	path string
	err  error
}

type customEditorFinishedMsg struct {
	name string
	path string
	err  error
}

type overrideEditorFinishedMsg struct {
	name    string
	section string
	path    string
	err     error
}

type settingEditorFinishedMsg struct {
	key  string
	path string
	err  error
}

type refreshMsg struct {
	proxies       *coreclient.ProxiesData
	traffic       *coreclient.Traffic
	total         *coreclient.Traffic
	memory        *coreclient.MemoryStats
	snapshot      *coreclient.Snapshot
	rules         *[]app.Rule
	addedRules    *[]catalog.Rule
	ruleProviders *[]catalog.RuleProvider
	scripts       *[]catalog.Script
	running       bool
	settings      app.Settings
	activeProfile string
	err           error
}

type scriptsMsg struct {
	scripts  []catalog.Script
	profiles []app.Profile
	note     string
	err      error
}

type scriptEditorFinishedMsg struct {
	id   string
	path string
	err  error
}

type externalProvidersMsg struct {
	providers []core.ExternalProvider
	err       error
}

type previewMsg struct {
	title string
	text  string
	err   error
}

type shareLinkResultMsg struct {
	name string
	link string
	err  error
}

func New(a Application) *Model {
	input := textinput.New()
	input.Placeholder = "https://... or /path/to/config.yaml"
	input.CharLimit = 4096
	input.Prompt = "> "
	input.Width = 88

	editInput := textinput.New()
	editInput.CharLimit = 4096
	editInput.Prompt = "> "
	editInput.Width = 88

	proxySearchBox := textinput.New()
	proxySearchBox.Placeholder = "filter groups and nodes"
	proxySearchBox.CharLimit = 128
	proxySearchBox.Prompt = "/ "
	proxySearchBox.Width = 60

	searchInput := textinput.New()
	searchInput.CharLimit = 4096
	searchInput.Prompt = "> "
	searchInput.Width = 88

	shareInput := textinput.New()
	shareInput.Placeholder = "vmess://, vless://, ss://, trojan://, ..."
	shareInput.CharLimit = 8192
	shareInput.Prompt = "> "
	shareInput.Width = 88

	ruleInput := textinput.New()
	ruleInput.Placeholder = "DOMAIN-SUFFIX,example.com,DIRECT"
	ruleInput.CharLimit = 4096
	ruleInput.Prompt = "> "
	ruleInput.Width = 88

	scriptInput := textinput.New()
	scriptInput.Placeholder = "script label"
	scriptInput.CharLimit = 64
	scriptInput.Prompt = "> "
	scriptInput.Width = 88
	filterLabelInput := textinput.New()
	filterLabelInput.Placeholder = "Hong Kong"
	filterLabelInput.CharLimit = 128
	filterLabelInput.Prompt = "> "
	filterLabelInput.Width = 60

	filterRegexInput := textinput.New()
	filterRegexInput.Placeholder = `(?i)hk|hong\s*kong`
	filterRegexInput.CharLimit = 8192
	filterRegexInput.Prompt = "> "
	filterRegexInput.Width = 76

	model := &Model{
		app:                   a,
		language:              i18n.Resolve(a.GetSettings().Language),
		eventCh:               a.Events(),
		delays:                map[string]delayState{},
		importInput:           input,
		editInput:             editInput,
		searchInput:           searchInput,
		shareInput:            shareInput,
		proxySearchBox:        proxySearchBox,
		ruleInput:             ruleInput,
		scriptInput:           scriptInput,
		filterLabelInput:      filterLabelInput,
		filterRegexInput:      filterRegexInput,
		filterConfirm:         -1,
		rulePresetSet:         map[int]bool{},
		geoUpdating:           map[string]bool{},
		serviceInfos:          map[string]*ipquality.Info{},
		serviceManageDisabled: map[string]bool{},
		logLevels:             [4]bool{true, true, true, true},
		logFollow:             true,
		queries:               newDNSRing(maxDNSQueries),
		dnsFollow:             true,
		connSort:              connSortStart,
		connSamples:           map[string]connSample{},
		connSpeeds:            map[string]connSpeed{},
		recent:                newRecentRequests(maxRecentRequests),
		running:               a.Running(),
		settings:              a.GetSettings(),
		menuFocus:             true,
		proxyPane:             proxyPaneNodes,
		width:                 100,
		height:                30,
	}
	if profile, ok := a.ActiveProfile(); ok {
		model.activeProfile = profile.Name
	} else {
		model.page = PageProfiles
	}
	return model
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(
		tickCmd(),
		waitEventCmd(m.eventCh),
		m.refreshCmd(true),
		m.loadProfilesCmd(),
		m.loadRecentLogsCmd(),
	)
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.width = msg.Width
		}
		if msg.Height > 0 {
			m.height = msg.Height
		}
		m.importInput.Width = max(20, m.pageWidth()-12)
		m.editInput.Width = max(20, m.pageWidth()-12)
		m.searchInput.Width = max(20, m.pageWidth()-12)
		m.shareInput.Width = max(20, m.pageWidth()-12)
		m.proxySearchBox.Width = max(20, m.pageWidth()-12)
		m.ruleInput.Width = max(20, m.pageWidth()-12)
		m.scriptInput.Width = max(20, m.pageWidth()-12)
		m.filterLabelInput.Width = max(20, m.pageWidth()-12)
		m.filterRegexInput.Width = max(20, m.pageWidth()-12)
		return m, nil
	case tea.KeyMsg:
		return m.handleKey(msg)
	case tickMsg:
		return m.handleTick()
	case eventMsg:
		return m.handleEvent(coreclient.Event(msg))
	case eventChannelClosedMsg:
		return m.handleEventChannelClosed()
	case reconnectMsg:
		return m.handleReconnect(msg)
	case reconnectRetryMsg:
		if m.disconnected {
			return m, m.reconnectCmd()
		}
		return m, nil
	case recentLogsMsg:
		m.prependLogs(msg)
		return m, nil
	case refreshMsg:
		m.applyRefresh(msg)
		return m, nil
	case profilesMsg:
		m.profiles = msg.profiles
		m.clampProfileIndex()
		if msg.err != nil {
			m.err = msg.err.Error()
		}
		return m, nil
	case actionMsg:
		return m.handleAction(msg)
	case delayResultMsg:
		m.busy = ""
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		m.setDelay(msg.name, msg.value, msg.tested)
		m.notice = fmt.Sprintf("%s: %s", msg.name, formatDelay(msg.value, msg.tested))
		m.noticeAt = time.Now()
		return m, nil
	case delaysResultMsg:
		m.busy = ""
		for name, value := range msg.results {
			m.setDelay(name, value, true)
		}
		m.notice = fmt.Sprintf("tested %d nodes", len(msg.results))
		m.noticeAt = time.Now()
		return m, nil
	case ipResultMsg:
		m.busy = ""
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		m.ipResult = msg.result
		m.ipCheckedAt = time.Now()
		m.ipInfo = ipquality.ParseResult(msg.result)
		m.ipQuality = nil
		m.ipQualityErr = ""
		if m.ipInfo == nil {
			if msg.result != nil && msg.result.Error != "" {
				m.notice = "outbound IP check: " + msg.result.Error
			} else {
				m.notice = "outbound IP check returned no address"
			}
			m.noticeAt = time.Now()
			return m, nil
		}
		m.notice = "outbound IP checked"
		m.noticeAt = time.Now()
		m.busy = "looking up IP quality"
		return m, m.qualityCmd(m.ipInfo.IP)
	case qualityResultMsg:
		m.busy = ""
		if m.ipInfo == nil || m.ipInfo.IP != msg.ip {
			return m, nil
		}
		if msg.err != nil {
			m.ipQualityErr = msg.err.Error()
			return m, nil
		}
		m.ipQuality = msg.quality
		m.ipQualityErr = ""
		return m, nil
	case outboundInfoMsg:
		m.outboundPending = false
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		m.outboundInfo = msg.info
		m.outboundCheckedAt = time.Now()
		m.outboundTarget = msg.target
		return m, nil
	case serviceInfosMsg:
		for name, info := range msg.infos {
			if info != nil {
				m.serviceInfos[name] = info
			}
		}
		return m, nil
	case memoryReleaseMsg:
		m.busy = ""
		m.memoryReleasing = false
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		m.memoryStats = msg.after
		m.memory = msg.after.Rss
		m.memoryFreed = 0
		if msg.before.Rss > msg.after.Rss {
			m.memoryFreed = msg.before.Rss - msg.after.Rss
		}
		m.memoryFreedAt = time.Now()
		if m.memoryFreed > 0 {
			m.notice = fmt.Sprintf("released %s", format.Bytes(int64(m.memoryFreed)))
		} else {
			m.notice = "memory released"
		}
		m.noticeAt = time.Now()
		return m, nil
	case servicesResultMsg:
		m.busy = ""
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		if len(msg.items) == 1 && len(m.ipServices) > 0 {
			m.mergeService(msg.items[0])
		} else {
			m.ipServices = msg.items
			m.ipIndex = 0
		}
		m.ipCheckedAt = time.Now()
		m.notice = fmt.Sprintf("checked %d services", len(msg.items))
		m.noticeAt = time.Now()
		return m, m.resolveServiceInfosCmd(m.ipServices)
	case externalProvidersMsg:
		m.busy = ""
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		m.externalProviders = msg.providers
		if m.providerIndex >= len(m.externalProviders) {
			m.providerIndex = max(0, len(m.externalProviders)-1)
		}
		return m, nil
	case previewMsg:
		m.busy = ""
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		m.previewMode = true
		m.previewTitle = msg.title
		m.previewText = msg.text
		m.previewOffset = 0
		return m, nil
	case shareLinkResultMsg:
		m.busy = ""
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		m.previewMode = true
		m.previewTitle = "Share link: " + msg.name
		m.previewText = msg.link
		return m, nil
	case sourceEditorFinishedMsg:
		m.busy = ""
		data, readErr := os.ReadFile(msg.path)
		_ = os.Remove(msg.path)
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		if readErr != nil {
			m.err = readErr.Error()
			return m, nil
		}
		if err := m.app.ApplyProfileSource(msg.name, data); err != nil {
			m.err = err.Error()
			return m, nil
		}
		m.busy = "validating profile"
		return m, m.validateProfileCmd(msg.name)
	case customEditorFinishedMsg:
		m.busy = ""
		data, readErr := os.ReadFile(msg.path)
		_ = os.Remove(msg.path)
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		if readErr != nil {
			m.err = readErr.Error()
			return m, nil
		}
		if err := m.app.ApplyCustomProfileDocument(msg.name, data); err != nil {
			m.err = err.Error()
			return m, nil
		}
		m.busy = "validating profile"
		return m, m.validateProfileCmd(msg.name)
	case overrideEditorFinishedMsg:
		m.busy = ""
		data, readErr := os.ReadFile(msg.path)
		_ = os.Remove(msg.path)
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		if readErr != nil {
			m.err = readErr.Error()
			return m, nil
		}
		if err := m.app.ApplyOverrideDocument(msg.name, msg.section, data); err != nil {
			m.err = err.Error()
			return m, nil
		}
		m.busy = "validating profile"
		return m, m.validateProfileCmd(msg.name)
	case settingEditorFinishedMsg:
		m.busy = ""
		data, readErr := os.ReadFile(msg.path)
		_ = os.Remove(msg.path)
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		if readErr != nil {
			m.err = readErr.Error()
			return m, nil
		}
		if err := validateSetting(m.settings, msg.key, string(data)); err != nil {
			m.err = err.Error()
			return m, nil
		}
		settings, err := m.app.ModifySetting(msg.key, string(data))
		if err != nil {
			m.err = err.Error()
			return m, nil
		}
		m.settings = settings
		m.notice = msg.key + " updated"
		m.noticeAt = time.Now()
		return m, nil
	case scriptsMsg:
		m.busy = ""
		if msg.scripts != nil {
			m.scripts = msg.scripts
			if m.scriptIndex >= len(m.scripts) {
				m.scriptIndex = max(0, len(m.scripts)-1)
			}
		}
		if msg.profiles != nil {
			m.profiles = msg.profiles
			m.clampProfileIndex()
		}
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		if msg.note != "" {
			m.notice = msg.note
			m.noticeAt = time.Now()
		}
		return m, nil
	case scriptEditorFinishedMsg:
		m.busy = ""
		data, readErr := os.ReadFile(msg.path)
		_ = os.Remove(msg.path)
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		if readErr != nil {
			m.err = readErr.Error()
			return m, nil
		}
		current, ok := m.scriptByID(msg.id)
		if !ok {
			m.err = "script not found"
			return m, nil
		}
		updated, err := m.app.UpdateScript(current.ID, app.ScriptRequest{
			Label:   current.Label,
			Content: string(data),
			URL:     current.URL,
		})
		if err != nil {
			m.err = err.Error()
			return m, nil
		}
		m.busy = "loading scripts"
		return m, m.loadScriptsCmd("saved script " + updated.Label)
	case filtersSavedMsg:
		return m.handleFiltersSaved(msg)
	}
	return m, nil
}

func (m *Model) handleTick() (tea.Model, tea.Cmd) {
	m.tick++
	if m.disconnected {
		return m, tickCmd()
	}
	cmds := []tea.Cmd{tickCmd(), m.refreshCmd(m.tick%3 == 0 || m.page == PageConnections)}
	if m.outboundDue() {
		m.outboundPending = true
		cmds = append(cmds, m.outboundInfoCmd(""))
	}
	return m, tea.Batch(cmds...)
}

func (m *Model) handleEvent(event coreclient.Event) (tea.Model, tea.Cmd) {
	next := waitEventCmd(m.eventCh)
	switch event.Type {
	case "log":
		if entry, ok := event.Log(); ok {
			m.appendLog(entry)
		}
	case "delay":
		if delay, ok := event.Delay(); ok {
			m.setDelay(delay.Name, delay.Value, true)
		}
	case "loaded":
		if value, ok := event.StringData(); ok {
			m.notice = "provider loaded: " + value
			m.noticeAt = time.Now()
		}
	case "dialerLoop":
		if value, ok := event.StringData(); ok {
			m.notice = "dialer loop: " + value
			m.noticeAt = time.Now()
		}
	case "crash":
		if value, ok := event.StringData(); ok {
			m.err = "core crashed: " + value
		}
	case "geoUpdate":
		if update, ok := event.GeoUpdate(); ok {
			m.geoUpdating[update.Type] = update.Updating
			switch {
			case update.Updating:
				m.notice = update.Type + " update started"
			case update.Error != "":
				delete(m.geoUpdating, update.Type)
				m.err = update.Type + " update failed: " + update.Error
			case update.Skipped:
				delete(m.geoUpdating, update.Type)
				m.notice = update.Type + " update skipped"
			default:
				delete(m.geoUpdating, update.Type)
				m.notice = update.Type + " updated"
			}
			m.noticeAt = time.Now()
		}
	case "dns":
		if query, ok := event.DNS(); ok {
			m.appendDNS(query)
		}
	case "request":
		if info, ok := event.Request(); ok {
			m.recent.Set(info, time.Now())
		}
	case "requestTraffic":
		if traffic, ok := event.RequestTraffic(); ok {
			now := time.Now()
			for _, item := range traffic {
				m.recent.Traffic(item.ID, item.Upload, item.Download, now)
			}
		}
	case "routeChanged":
		if state, ok := event.RouteChanged(); ok {
			m.outboundCheckedAt = time.Time{}
			m.notice = fmt.Sprintf("route changed (version %d)", state.RouteVersion)
			m.noticeAt = time.Now()
			return m, tea.Batch(next, m.refreshCmd(true))
		}
	case app.EventTypeRouteChanged:
		m.outboundCheckedAt = time.Time{}
		return m, tea.Batch(next, m.refreshCmd(true))
	case app.EventTypeSettingsChanged:
		return m.handleAppEvent(event, next)
	case app.EventTypeProfilesChanged:
		return m, tea.Batch(next, m.loadProfilesCmd(), m.refreshCmd(true))
	case app.EventTypeCoreState:
		return m.handleAppEvent(event, next)
	case app.EventTypeUpdateFinished, app.EventTypeBackupFinished:
		return m.handleAppEvent(event, next)
	case app.EventTypeRulesChanged:
		if m.page == PageRules {
			return m, tea.Batch(next, m.refreshCmd(true))
		}
	}
	return m, next
}

func (m *Model) handleAppEvent(event coreclient.Event, next tea.Cmd) (tea.Model, tea.Cmd) {
	payload, ok := app.AppEventOf(event)
	if !ok {
		return m, next
	}
	if payload.Settings != nil {
		m.settings = *payload.Settings
		m.language = i18n.Resolve(m.settings.Language)
	}
	if payload.Running != nil {
		m.running = *payload.Running
	}
	if payload.ActiveProfile != "" || payload.Settings != nil {
		m.activeProfile = payload.ActiveProfile
	}
	switch event.Type {
	case app.EventTypeUpdateFinished:
		if payload.Error != "" {
			m.err = "update " + payload.Profile + ": " + payload.Error
		} else {
			m.notice = "updated " + payload.Profile
			m.noticeAt = time.Now()
		}
	case app.EventTypeBackupFinished:
		if payload.Error != "" {
			m.err = "webdav backup: " + payload.Error
		} else {
			m.notice = "webdav backup uploaded"
			m.noticeAt = time.Now()
		}
	}
	return m, tea.Batch(next, m.refreshCmd(true))
}

func (m *Model) handleEventChannelClosed() (tea.Model, tea.Cmd) {
	if m.disconnected {
		return m, nil
	}
	m.disconnected = true
	m.busy = ""
	m.err = "daemon connection lost; reconnecting"
	return m, m.reconnectCmd()
}

func (m *Model) handleReconnect(msg reconnectMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil || msg.app == nil {
		m.reconnectAttempt++
		if msg.err != nil {
			m.err = "reconnect failed: " + msg.err.Error()
		}
		return m, tea.Tick(2*time.Second, func(time.Time) tea.Msg { return reconnectRetryMsg{} })
	}
	m.reconnectAttempt = 0
	m.disconnected = false
	m.app = msg.app
	m.eventCh = msg.app.Events()
	m.err = ""
	m.notice = "reconnected to daemon"
	m.noticeAt = time.Now()
	m.running = m.app.Running()
	m.settings = m.app.GetSettings()
	m.language = i18n.Resolve(m.settings.Language)
	if profile, ok := m.app.ActiveProfile(); ok {
		m.activeProfile = profile.Name
	}
	return m, tea.Batch(
		waitEventCmd(m.eventCh),
		m.loadProfilesCmd(),
		m.loadRecentLogsCmd(),
		m.refreshCmd(true),
	)
}

func (m *Model) reconnectCmd() tea.Cmd {
	current := m.app
	return func() tea.Msg {
		reconnectable, ok := current.(interface {
			Reconnect() (Application, error)
		})
		if !ok {
			return reconnectMsg{err: errors.New("this session cannot reconnect")}
		}
		next, err := reconnectable.Reconnect()
		return reconnectMsg{app: next, err: err}
	}
}

func (m *Model) loadRecentLogsCmd() tea.Cmd {
	return func() tea.Msg {
		return recentLogsMsg(m.app.RecentLogs())
	}
}

func (m *Model) prependLogs(events []coreclient.Event) {
	if len(events) == 0 {
		return
	}
	entries := make([]logEntry, 0, len(events))
	for _, event := range events {
		entry, ok := event.Log()
		if !ok {
			continue
		}
		level := strings.ToLower(entry.LogLevel)
		entries = append(entries, logEntry{
			Time:    entry.Time,
			Level:   level,
			Payload: entry.Payload,
			Parsed:  parseLogPayload(entry.Payload),
		})
	}
	m.logs = append(entries, m.logs...)
	limit := maxLogs
	if !m.logFollow {
		limit = pausedMaxLogs
	}
	if len(m.logs) > limit {
		m.logs = m.logs[len(m.logs)-limit:]
	}
}

func (m *Model) handleAction(msg actionMsg) (tea.Model, tea.Cmd) {
	m.busy = ""
	m.running = m.app.Running()
	m.settings = m.app.GetSettings()
	m.language = i18n.Resolve(m.settings.Language)
	if profile, ok := m.app.ActiveProfile(); ok {
		m.activeProfile = profile.Name
	} else {
		m.activeProfile = ""
	}
	if msg.err != nil {
		m.err = msg.err.Error()
		return m, tea.Batch(m.loadProfilesCmd(), m.refreshCmd(true))
	}
	m.err = ""
	m.notice = msg.note
	m.noticeAt = time.Now()
	cmds := []tea.Cmd{m.loadProfilesCmd(), m.refreshCmd(true)}
	if m.providersMode {
		cmds = append(cmds, m.loadExternalProvidersCmd())
	}
	return m, tea.Batch(cmds...)
}

func (m *Model) applyRefresh(msg refreshMsg) {
	m.running = msg.running
	m.settings = msg.settings
	m.language = i18n.Resolve(m.settings.Language)
	m.activeProfile = msg.activeProfile
	if msg.err != nil {
		m.err = msg.err.Error()
	}
	if msg.traffic != nil {
		m.traffic = *msg.traffic
		m.appendTrafficSample(*msg.traffic)
	}
	if msg.total != nil {
		m.total = *msg.total
	}
	if msg.memory != nil {
		m.memoryStats = *msg.memory
		m.memory = msg.memory.Rss
	}
	if msg.proxies != nil {
		m.applyProxies(*msg.proxies)
	}
	if msg.snapshot != nil {
		now := time.Now()
		m.connSpeeds, m.connSamples = sampleConnectionSpeeds(m.connSamples, msg.snapshot.Connections, now)
		m.recent.Observe(msg.snapshot.Connections, now)
		m.connections = msg.snapshot.Connections
		m.clampConnIndex()
	}
	if msg.rules != nil {
		m.rules = *msg.rules
		if !m.rulesAddedView && m.ruleIndex >= len(m.rules) {
			m.ruleIndex = max(0, len(m.rules)-1)
		}
	}
	if msg.addedRules != nil {
		m.addedRules = *msg.addedRules
		if m.rulesAddedView && m.ruleIndex >= len(m.visibleAddedRules()) {
			m.ruleIndex = max(0, len(m.visibleAddedRules())-1)
		}
	}
	if msg.ruleProviders != nil {
		m.ruleProviders = *msg.ruleProviders
		if m.ruleProviderIndex >= len(m.ruleProviders) {
			m.ruleProviderIndex = max(0, len(m.ruleProviders)-1)
		}
	}
	if msg.scripts != nil {
		m.scripts = *msg.scripts
		if m.scriptIndex >= len(m.scripts) {
			m.scriptIndex = max(0, len(m.scripts)-1)
		}
	}
}

func (m *Model) applyProxies(data coreclient.ProxiesData) {
	groups := make([]proxyGroup, 0, len(data.All))
	for _, name := range data.All {
		raw, ok := data.Proxies[name]
		if !ok {
			continue
		}
		var view coreclient.ProxyView
		if err := json.Unmarshal(raw, &view); err != nil {
			continue
		}
		if view.Hidden || len(view.All) == 0 {
			continue
		}
		nodes := make([]proxyNode, 0, len(view.All))
		for _, member := range view.All {
			node := proxyNode{Name: member}
			if memberRaw, ok := data.Proxies[member]; ok {
				var memberView coreclient.ProxyView
				if json.Unmarshal(memberRaw, &memberView) == nil {
					node.Type = memberView.Type
					node.Group = len(memberView.All) > 0
				}
			}
			nodes = append(nodes, node)
		}
		testURL := view.TestURL
		if testURL == "" {
			testURL = view.TestURLAlt
		}
		groups = append(groups, proxyGroup{
			Name:    view.Name,
			Type:    view.Type,
			Now:     view.Now,
			TestURL: testURL,
			Fixed:   view.Fixed,
			Nodes:   nodes,
		})
	}
	m.allGroups = groups
	m.rebuildProxyGroups()
}

func (m *Model) rebuildProxyGroups() {
	previousGroup := m.currentGroupName()
	previousNode := m.currentNodeName()
	query := strings.ToLower(strings.TrimSpace(m.proxyQuery))
	match := func(value string) bool {
		if m.proxyFilterMatch != nil {
			return m.proxyFilterMatch(value)
		}
		return strings.Contains(strings.ToLower(value), query)
	}
	groups := make([]proxyGroup, 0, len(m.allGroups))
	for _, raw := range m.allGroups {
		group := raw
		group.Nodes = make([]proxyNode, 0, len(raw.Nodes))
		groupMatched := query != "" && (match(raw.Name) || match(raw.Type))
		for _, node := range raw.Nodes {
			if state, ok := m.delays[node.Name]; ok {
				node.Delay = state.Value
				node.Tested = state.Tested
			}
			if m.hideTimeouts && node.Tested && node.Delay < 0 && node.Name != raw.Now && !node.Group {
				continue
			}
			if query != "" && !groupMatched && !match(node.Name) && !match(node.Type) {
				continue
			}
			group.Nodes = append(group.Nodes, node)
		}
		if len(group.Nodes) == 0 {
			continue
		}
		sortProxyNodes(group.Nodes, m.proxySort)
		groups = append(groups, group)
	}
	m.groups = groups
	m.groupIndex = indexOfGroup(groups, previousGroup)
	if m.groupIndex < 0 {
		m.groupIndex = 0
	}
	m.nodeIndex = indexOfNode(m.currentGroup(), previousNode)
	if m.nodeIndex < 0 {
		m.nodeIndex = 0
	}
	m.clampNodeIndex()
}

func sortProxyNodes(nodes []proxyNode, mode proxySortMode) {
	switch mode {
	case proxySortDelay:
		sort.SliceStable(nodes, func(i, j int) bool {
			left, right := nodes[i], nodes[j]
			leftRank, rightRank := delayRank(left), delayRank(right)
			if leftRank != rightRank {
				return leftRank < rightRank
			}
			if leftRank == 0 && left.Delay != right.Delay {
				return left.Delay < right.Delay
			}
			return strings.ToLower(left.Name) < strings.ToLower(right.Name)
		})
	case proxySortName:
		sort.SliceStable(nodes, func(i, j int) bool {
			return strings.ToLower(nodes[i].Name) < strings.ToLower(nodes[j].Name)
		})
	}
}

func delayRank(node proxyNode) int {
	if node.Tested && node.Delay > 0 {
		return 0
	}
	if !node.Tested {
		return 1
	}
	return 2
}

func isComputedGroupType(proxyType string) bool {
	return strings.EqualFold(proxyType, "URLTest") || strings.EqualFold(proxyType, "Fallback")
}

func sortLabel(mode proxySortMode) string {
	switch mode {
	case proxySortDelay:
		return "delay"
	case proxySortName:
		return "name"
	default:
		return "default"
	}
}

func (m *Model) appendTrafficSample(sample coreclient.Traffic) {
	m.trafficHistory = append(m.trafficHistory, sample)
	if len(m.trafficHistory) > maxTrafficSamples {
		m.trafficHistory = m.trafficHistory[len(m.trafficHistory)-maxTrafficSamples:]
	}
}

func (m *Model) trafficPeak() (up, down int64) {
	for _, sample := range m.trafficHistory {
		if sample.Up > up {
			up = sample.Up
		}
		if sample.Down > down {
			down = sample.Down
		}
	}
	return up, down
}

func (m *Model) mergeService(item core.ServiceCheckItem) {
	for index := range m.ipServices {
		if m.ipServices[index].Name == item.Name {
			m.ipServices[index] = item
			if m.ipIndex >= len(m.ipServices) {
				m.ipIndex = max(0, len(m.ipServices)-1)
			}
			return
		}
	}
	m.ipServices = append(m.ipServices, item)
}

func indexOfGroup(groups []proxyGroup, name string) int {
	for index, group := range groups {
		if group.Name == name {
			return index
		}
	}
	return -1
}

func indexOfNode(group *proxyGroup, name string) int {
	if group == nil {
		return -1
	}
	for index, node := range group.Nodes {
		if node.Name == name {
			return index
		}
	}
	return -1
}

func (m *Model) currentGroup() *proxyGroup {
	if m.groupIndex < 0 || m.groupIndex >= len(m.groups) {
		return nil
	}
	return &m.groups[m.groupIndex]
}

func (m *Model) currentNode() *proxyNode {
	group := m.currentGroup()
	if group == nil || m.nodeIndex < 0 || m.nodeIndex >= len(group.Nodes) {
		return nil
	}
	return &group.Nodes[m.nodeIndex]
}

func (m *Model) currentGroupName() string {
	if group := m.currentGroup(); group != nil {
		return group.Name
	}
	return ""
}

func (m *Model) currentNodeName() string {
	if node := m.currentNode(); node != nil {
		return node.Name
	}
	return ""
}

func (m *Model) clampNodeIndex() {
	group := m.currentGroup()
	if group == nil {
		m.nodeIndex = 0
		return
	}
	if m.nodeIndex >= len(group.Nodes) {
		m.nodeIndex = max(0, len(group.Nodes)-1)
	}
	if m.nodeIndex < 0 {
		m.nodeIndex = 0
	}
}

func (m *Model) clampProfileIndex() {
	if m.profileIndex >= len(m.profiles) {
		m.profileIndex = max(0, len(m.profiles)-1)
	}
	if m.profileIndex < 0 {
		m.profileIndex = 0
	}
}

func (m *Model) tr(text string) string {
	return i18n.T(m.language, text)
}

func (m *Model) setDelay(name string, value int32, tested bool) {
	m.delays[name] = delayState{Value: value, Tested: tested}
	m.rebuildProxyGroups()
}

func (m *Model) appendLog(entry coreclient.LogEvent) {
	level := strings.ToLower(entry.LogLevel)
	parsed := parseLogPayload(entry.Payload)
	m.logs = append(m.logs, logEntry{
		Time:    entry.Time,
		Level:   level,
		Payload: entry.Payload,
		Parsed:  parsed,
	})
	limit := maxLogs
	if !m.logFollow {
		limit = pausedMaxLogs
	}
	if len(m.logs) > limit {
		m.logs = m.logs[len(m.logs)-limit:]
	}
}

func (m *Model) trimLogs() {
	if len(m.logs) > maxLogs {
		m.logs = m.logs[len(m.logs)-maxLogs:]
	}
}

func logLevelIndex(level string) int {
	switch strings.ToLower(level) {
	case "debug":
		return 0
	case "warning", "warn":
		return 2
	case "error":
		return 3
	default:
		return 1
	}
}

func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	if m.filtersManage {
		return m.handleFiltersKey(msg, key)
	}

	if m.editMode {
		switch key {
		case "esc":
			m.editMode = false
			m.editInput.Blur()
			return m, nil
		case "enter":
			value := strings.TrimSpace(m.editInput.Value())
			field := m.editField
			m.editMode = false
			m.editInput.Blur()
			return m.commitEdit(field, value)
		}
		var cmd tea.Cmd
		m.editInput, cmd = m.editInput.Update(msg)
		return m, cmd
	}

	if m.importMode {
		switch key {
		case "esc":
			m.importMode = false
			m.importInput.Blur()
			return m, nil
		case "enter":
			source := strings.TrimSpace(m.importInput.Value())
			if source == "" {
				return m, nil
			}
			m.importMode = false
			m.importInput.Blur()
			m.busy = "importing profile"
			return m, m.importCmd(source)
		}
		var cmd tea.Cmd
		m.importInput, cmd = m.importInput.Update(msg)
		return m, cmd
	}

	if m.createCustom {
		switch key {
		case "esc":
			m.createCustom = false
			m.importInput.Blur()
			return m, nil
		case "enter":
			label := strings.TrimSpace(m.importInput.Value())
			if label == "" {
				return m, nil
			}
			m.createCustom = false
			m.importInput.Blur()
			m.busy = "creating custom profile"
			return m, m.createCustomCmd(label)
		}
		var cmd tea.Cmd
		m.importInput, cmd = m.importInput.Update(msg)
		return m, cmd
	}

	if m.scriptNameMode {
		switch key {
		case "esc":
			m.scriptNameMode = false
			m.scriptInput.Blur()
			return m, nil
		case "enter":
			label := strings.TrimSpace(m.scriptInput.Value())
			if label == "" {
				return m, nil
			}
			m.scriptNameMode = false
			m.scriptInput.Blur()
			m.busy = "creating script"
			return m, m.createScriptCmd(label)
		}
		var cmd tea.Cmd
		m.scriptInput, cmd = m.scriptInput.Update(msg)
		return m, cmd
	}

	if m.ruleEditorMode != 0 {
		return m.handleRuleEditorKey(msg, key)
	}

	if m.rulePresetMode {
		return m.handleRulePresetKey(key)
	}

	if m.ruleConfirmID != "" {
		id := m.ruleConfirmID
		switch key {
		case "y":
			m.ruleConfirmID = ""
			m.busy = "deleting added rule"
			return m, m.deleteAddedRuleCmd(id)
		case "n", "esc":
			m.ruleConfirmID = ""
			return m, nil
		}
		return m, nil
	}

	if m.confirmDelete != "" {
		name := m.confirmDelete
		switch key {
		case "y":
			m.confirmDelete = ""
			m.busy = "deleting profile"
			return m, m.deleteCmd(name)
		case "n", "esc":
			m.confirmDelete = ""
			return m, nil
		}
		return m, nil
	}

	if m.searchMode != "" {
		switch key {
		case "esc":
			m.searchMode = ""
			m.searchInput.Blur()
			return m, nil
		case "enter":
			value := strings.TrimSpace(m.searchInput.Value())
			kind := m.searchMode
			m.searchMode = ""
			m.searchInput.Blur()
			m.commitSearch(kind, value)
			return m, nil
		}
		var cmd tea.Cmd
		m.searchInput, cmd = m.searchInput.Update(msg)
		return m, cmd
	}

	if m.connDetail != nil {
		return m.handleConnectionDetailKey(key)
	}
	if m.dnsDetail != nil {
		switch key {
		case "ctrl+c", "ctrl+d", "q", "Q":
			return m, tea.Quit
		case "esc", "enter":
			m.dnsDetail = nil
		}
		return m, nil
	}
	switch m.page {
	case PageConnections:
		if m.connMenu != 0 {
			return m.handleConnMenuKey(key)
		}
	case PageDNS:
		if m.dnsMenu {
			return m.handleDNSMenuKey(key)
		}
	case PageLogs:
		if m.logMenu {
			return m.handleLogMenuKey(key)
		}
	}

	if m.shareLinkMode {
		switch key {
		case "esc":
			m.shareLinkMode = false
			m.shareLinkTarget = ""
			m.shareInput.Blur()
			return m, nil
		case "enter":
			source := strings.TrimSpace(m.shareInput.Value())
			if source == "" {
				return m, nil
			}
			m.shareLinkMode = false
			m.shareInput.Blur()
			target := m.shareLinkTarget
			m.shareLinkTarget = ""
			m.busy = "importing share link"
			return m, m.importShareLinksCmd(source, target)
		}
		var cmd tea.Cmd
		m.shareInput, cmd = m.shareInput.Update(msg)
		return m, cmd
	}

	if m.previewMode {
		switch key {
		case "esc", "enter", "q":
			m.previewMode = false
		case "up", "k":
			m.previewOffset = max(0, m.previewOffset-1)
		case "down", "j":
			m.previewOffset++
		case "pgup", "b":
			m.previewOffset = max(0, m.previewOffset-m.previewPageSize())
		case "pgdown", "f", " ":
			m.previewOffset += m.previewPageSize()
		case "g":
			m.previewOffset = 0
		case "G":
			m.previewOffset = max(0, len(strings.Split(m.previewText, "\n"))-m.previewPageSize())
		}
		return m, nil
	}

	if m.providersMode {
		return m.handleProvidersOverlayKey(key)
	}

	if m.confirmProvider != "" {
		label := m.confirmProvider
		switch key {
		case "y":
			m.confirmProvider = ""
			m.busy = "removing rule provider"
			return m, m.deleteRuleProviderCmd(label)
		case "n", "esc":
			m.confirmProvider = ""
			return m, nil
		}
		return m, nil
	}

	if m.confirmScript != "" {
		id := m.confirmScript
		switch key {
		case "y":
			m.confirmScript = ""
			m.busy = "deleting script"
			return m, m.deleteScriptCmd(id)
		case "n", "esc":
			m.confirmScript = ""
			return m, nil
		}
		return m, nil
	}

	if m.proxySearch {
		switch key {
		case "esc":
			m.proxySearch = false
			m.proxyQuery = ""
			m.proxyFilterMatch = nil
			m.proxyFilterPreset = ""
			m.proxySearchBox.SetValue("")
			m.proxySearchBox.Blur()
			m.rebuildProxyGroups()
			return m, nil
		case "enter":
			m.proxySearch = false
			m.proxyQuery = strings.TrimSpace(m.proxySearchBox.Value())
			m.proxySearchBox.Blur()
			m.rebuildProxyGroups()
			return m, nil
		case "ctrl+c":
			return m, tea.Quit
		}
		var cmd tea.Cmd
		m.proxySearchBox, cmd = m.proxySearchBox.Update(msg)
		value := m.proxySearchBox.Value()
		if value != m.proxyQuery {
			m.proxyFilterMatch = nil
			m.proxyFilterPreset = ""
		}
		m.proxyQuery = value
		m.rebuildProxyGroups()
		return m, cmd
	}

	if m.memoryMode {
		switch key {
		case "esc", "q", "left", "h":
			m.memoryMode = false
		case "r":
			if !m.memoryReleasing {
				m.memoryReleasing = true
				m.busy = "releasing memory"
				return m, m.releaseMemoryCmd()
			}
		}
		return m, nil
	}

	if m.scriptsMode {
		return m.handleScriptsKey(key)
	}

	if m.serviceManage {
		return m.handleServiceManageKey(key)
	}

	if key == "ctrl+c" || key == "ctrl+d" || key == "q" || key == "Q" {
		return m, tea.Quit
	}
	if key == "?" {
		m.help = !m.help
		return m, nil
	}
	if m.help {
		if key == "esc" {
			m.help = false
		}
		return m, nil
	}

	if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
		m.page = Page(key[0] - '1')
		m.menuFocus = m.page == PageDashboard
		m.err = ""
		return m, m.refreshCmd(true)
	}
	if key == "0" {
		m.page = PageProviders
		m.menuFocus = false
		m.err = ""
		return m, m.refreshCmd(true)
	}

	switch key {
	case "tab":
		m.page = (m.page + 1) % pageCount
		m.menuFocus = m.page == PageDashboard
		return m, m.refreshCmd(true)
	case "shift+tab":
		m.page = (m.page + pageCount - 1) % pageCount
		m.menuFocus = m.page == PageDashboard
		return m, m.refreshCmd(true)
	case "esc":
		m.menuFocus = true
		return m, nil
	case "s":
		m.busy = "changing core state"
		return m, m.toggleCmd()
	case "r":
		m.busy = "reloading profile"
		return m, m.reloadCmd()
	case "p":
		m.busy = "updating system proxy"
		return m, m.toggleSystemProxyCmd()
	case "i":
		m.startImport()
		return m, textinput.Blink
	case "o":
		if !m.running {
			m.err = "start the core to manage external providers"
			return m, nil
		}
		m.providersMode = true
		m.busy = "loading providers"
		return m, m.loadExternalProvidersCmd()
	case "b":
		if !m.backingUp.CompareAndSwap(false, true) {
			m.err = "a webdav backup is already running"
			return m, nil
		}
		m.busy = "uploading webdav backup"
		return m, m.backupCmd()
	}

	if m.menuFocus {
		switch key {
		case "up", "k":
			m.menuFocus = true
			if m.page > 0 {
				m.page--
				m.err = ""
				return m, m.refreshCmd(true)
			}
		case "down", "j":
			m.menuFocus = true
			if m.page < pageCount-1 {
				m.page++
				m.err = ""
				return m, m.refreshCmd(true)
			}
		case "enter", "right", "l":
			m.menuFocus = false
		}
		return m, nil
	}

	switch m.page {
	case PageDashboard:
		return m.handleDashboardKey(key)
	case PageProxies:
		return m.handleProxiesKey(key)
	case PageConnections:
		return m.handleConnectionsKey(key)
	case PageLogs:
		return m.handleLogsKey(key)
	case PageProfiles:
		return m.handleProfilesKey(key)
	case PageSettings:
		return m.handleSettingsKey(key)
	case PageDNS:
		return m.handleDNSKey(key)
	case PageRules:
		return m.handleRulesKey(key)
	case PageIP:
		return m.handleIPKey(key)
	case PageProviders:
		return m.handleRuleProvidersKey(key)
	}
	return m, nil
}

func (m *Model) handleDashboardKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "up", "k":
		if m.dashIndex > 0 {
			m.dashIndex--
		}
	case "down", "j":
		if m.dashIndex < dashRowCount-1 {
			m.dashIndex++
		}
	case "g":
		m.dashIndex = 0
	case "G":
		m.dashIndex = dashRowCount - 1
	case "left", "h":
		m.menuFocus = true
	case "enter":
		switch m.dashIndex {
		case dashStatus:
			m.busy = "changing core state"
			return m, m.toggleCmd()
		case dashProfile:
			if name, ok := m.nextProfile(); ok {
				m.busy = "activating " + name
				return m, m.activateCmd(name)
			}
		case dashMode:
			m.busy = "saving settings"
			return m, m.modifySettingsCmd(func(settings app.Settings) app.Settings {
				settings.Mode = cycleValue([]string{"rule", "global", "direct"}, settings.Mode, 1)
				return settings
			}, "mode updated")
		case dashLog:
			m.busy = "saving settings"
			return m, m.modifySettingsCmd(func(settings app.Settings) app.Settings {
				settings.LogLevel = cycleValue([]string{"debug", "info", "warning", "error"}, settings.LogLevel, 1)
				return settings
			}, "log level updated")
		case dashSystem:
			m.busy = "updating system proxy"
			return m, m.toggleSystemProxyCmd()
		case dashOutbound:
			if !m.running {
				m.err = "start the core to check the outbound address"
				return m, nil
			}
			if !m.outboundPending {
				m.outboundPending = true
				m.busy = "checking outbound IP"
				return m, m.outboundInfoCmd("")
			}
		case dashMemory:
			m.memoryMode = true
		}
	}
	return m, nil
}

func (m *Model) nextProfile() (string, bool) {
	if len(m.profiles) == 0 {
		return "", false
	}
	index := -1
	for candidate, profile := range m.profiles {
		if profile.Name == m.activeProfile {
			index = candidate
			break
		}
	}
	name := m.profiles[(index+1)%len(m.profiles)].Name
	if name == m.activeProfile {
		return "", false
	}
	return name, true
}

func (m *Model) dashboardHint() string {
	switch m.dashIndex {
	case dashStatus, dashProfile, dashMode, dashLog, dashSystem:
		return " ↑↓ select · enter change · p proxy · ? help · q quit"
	case dashOutbound:
		return " ↑↓ select · enter recheck outbound IP · ? help · q quit"
	case dashMemory:
		return " ↑↓ select · enter memory details · ? help · q quit"
	}
	return " ↑↓ select · p proxy · ? help · q quit"
}

func (m *Model) handleProxiesKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "up", "k":
		if m.proxyPane == proxyPaneGroups {
			if m.groupIndex > 0 {
				m.groupIndex--
				m.nodeIndex = 0
			}
		} else if m.nodeIndex > 0 {
			m.nodeIndex--
		}
	case "down", "j":
		if m.proxyPane == proxyPaneGroups {
			if m.groupIndex < len(m.groups)-1 {
				m.groupIndex++
				m.nodeIndex = 0
			}
		} else if group := m.currentGroup(); group != nil && m.nodeIndex < len(group.Nodes)-1 {
			m.nodeIndex++
		}
	case "left", "h":
		if m.proxyPane == proxyPaneGroups {
			m.menuFocus = true
		} else {
			m.proxyPane = proxyPaneGroups
		}
	case "right", "l":
		m.proxyPane = proxyPaneNodes
	case "/":
		m.proxySearch = true
		m.proxySearchBox.SetValue(m.proxyQuery)
		m.proxySearchBox.CursorEnd()
		m.proxySearchBox.Focus()
		return m, textinput.Blink
	case "S":
		m.proxySort = (m.proxySort + 1) % 3
		m.rebuildProxyGroups()
	case "f":
		m.hideTimeouts = !m.hideTimeouts
		m.rebuildProxyGroups()
	case "J":
		m.jumpToSelected()
	case "F":
		m.startFiltersManage()
	case "g":
		if m.proxyPane == proxyPaneGroups {
			m.groupIndex = 0
			m.nodeIndex = 0
		} else {
			m.nodeIndex = 0
		}
	case "G":
		if m.proxyPane == proxyPaneGroups {
			if len(m.groups) > 0 {
				m.groupIndex = len(m.groups) - 1
				m.nodeIndex = 0
			}
		} else if group := m.currentGroup(); group != nil {
			m.nodeIndex = max(0, len(group.Nodes)-1)
		}
	case "enter":
		if m.proxyPane == proxyPaneGroups {
			m.proxyPane = proxyPaneNodes
			return m, nil
		}
		if group := m.currentGroup(); group != nil {
			if node := m.currentNode(); node != nil {
				if strings.EqualFold(group.Type, "LoadBalance") {
					m.err = "load-balance groups cannot be pinned"
					return m, nil
				}
				proxyName := node.Name
				if isComputedGroupType(group.Type) && group.Fixed == node.Name {
					proxyName = ""
				}
				m.busy = "selecting " + node.Name
				return m, m.selectProxyCmd(group.Name, proxyName)
			}
		}
	case "a":
		if node := m.currentNode(); node != nil {
			if node.Group {
				m.err = "group nodes have no local definition"
				return m, nil
			}
			m.busy = "adding " + node.Name + " to local proxies"
			return m, m.addProxyCmd(node.Name)
		}
	case "t":
		if node := m.currentNode(); node != nil {
			testURL := ""
			if group := m.currentGroup(); group != nil {
				testURL = group.TestURL
			}
			m.busy = "testing " + node.Name
			return m, m.delayCmd(node.Name, testURL)
		}
	case "y":
		if node := m.currentNode(); node != nil {
			m.busy = "encoding " + node.Name
			return m, m.proxyLinkCmd(node.Name)
		}
	case "T":
		if group := m.currentGroup(); group != nil && len(group.Nodes) > 0 {
			m.busy = fmt.Sprintf("testing %s", group.Name)
			return m, m.delayGroupCmd(group.Name)
		}
	}
	return m, nil
}

func (m *Model) handleLogsKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "up", "k":
		if m.logOffset < m.filteredLogsLen()-1 {
			m.logOffset++
		}
		m.logFollow = false
	case "down", "j":
		if m.logOffset > 0 {
			m.logOffset--
		}
		if m.logOffset == 0 {
			m.logFollow = true
		}
	case "left", "h":
		m.menuFocus = true
	case "g":
		m.logOffset = max(0, m.filteredLogsLen()-1)
		m.logFollow = false
	case "G":
		m.logOffset = 0
		m.logFollow = true
	case "c":
		m.logs = nil
		m.logOffset = 0
	case "f":
		m.logFollow = !m.logFollow
		if m.logFollow {
			m.logOffset = 0
			m.trimLogs()
		}
	case "l":
		m.logMenu = true
		m.logMenuRow = 0
	case "/":
		m.startSearch("logs", m.logSearch)
		return m, textinput.Blink
	case "E":
		m.busy = "exporting logs"
		return m, m.exportLogsCmd()
	}
	return m, nil
}

func (m *Model) handleProfilesKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "up", "k":
		if m.profileIndex > 0 {
			m.profileIndex--
		}
	case "down", "j":
		if m.profileIndex < len(m.profiles)-1 {
			m.profileIndex++
		}
	case "K", "shift+up":
		if m.profileIndex > 0 {
			from := m.profileIndex
			m.profileIndex--
			m.busy = "moving profile"
			return m, m.moveProfileCmd(from, m.profileIndex)
		}
	case "J", "shift+down":
		if m.profileIndex >= 0 && m.profileIndex < len(m.profiles)-1 {
			from := m.profileIndex
			m.profileIndex++
			m.busy = "moving profile"
			return m, m.moveProfileCmd(from, m.profileIndex)
		}
	case "left", "h":
		m.menuFocus = true
	case "g":
		m.profileIndex = 0
	case "G":
		m.profileIndex = max(0, len(m.profiles)-1)
	case "enter":
		if m.profileIndex >= 0 && m.profileIndex < len(m.profiles) {
			profile := m.profiles[m.profileIndex]
			m.busy = "activating " + profile.Name
			return m, m.activateCmd(profile.Name)
		}
	case "u":
		if m.profileIndex >= 0 && m.profileIndex < len(m.profiles) {
			profile := m.profiles[m.profileIndex]
			if profile.URL == "" {
				m.err = "profile has no subscription URL"
				return m, nil
			}
			if !m.updating.CompareAndSwap(false, true) {
				m.err = "an update is already running"
				return m, nil
			}
			m.busy = "updating " + profile.Name
			return m, m.updateCmd(profile.Name)
		}
	case "U":
		names := make([]string, 0, len(m.profiles))
		for _, profile := range m.profiles {
			if profile.URL != "" {
				names = append(names, profile.Name)
			}
		}
		if len(names) == 0 {
			m.err = "no subscription profiles"
			return m, nil
		}
		command := m.updateProfilesCmd(names, "updated")
		if command == nil {
			m.err = "an update is already running"
			return m, nil
		}
		m.busy = "updating profiles"
		return m, command
	case "e":
		if m.profileIndex >= 0 && m.profileIndex < len(m.profiles) {
			profile := m.profiles[m.profileIndex]
			if profile.Custom {
				return m, m.customEditorCmd(profile)
			}
			return m, m.sourceEditorCmd(profile)
		}
	case "P":
		if m.profileIndex >= 0 && m.profileIndex < len(m.profiles) {
			profile := m.profiles[m.profileIndex]
			m.busy = "building runtime config"
			return m, m.previewRuntimeCmd(profile.Name)
		}
	case "c":
		m.startCreateCustom()
		return m, textinput.Blink
	case "x":
		m.scriptsMode = true
		m.busy = "loading scripts"
		return m, m.loadScriptsCmd("")
	case "l":
		m.shareLinkTarget = ""
		m.shareLinkMode = true
		m.shareInput.SetValue("")
		m.shareInput.Focus()
		return m, textinput.Blink
	case "L":
		if m.profileIndex >= 0 && m.profileIndex < len(m.profiles) {
			profile := m.profiles[m.profileIndex]
			if !profile.Custom {
				m.err = "share links can only be added to a custom profile"
				return m, nil
			}
			m.shareLinkTarget = profile.Name
			m.shareLinkMode = true
			m.shareInput.SetValue("")
			m.shareInput.Focus()
			return m, textinput.Blink
		}
	case "d":
		if m.profileIndex >= 0 && m.profileIndex < len(m.profiles) {
			m.confirmDelete = m.profiles[m.profileIndex].Name
		}
	}
	return m, nil
}

func (m *Model) startImport() {
	m.importMode = true
	m.importInput.SetValue("")
	m.importInput.Placeholder = "https://... or /path/to/config.yaml"
	m.importInput.Focus()
}

func (m *Model) startCreateCustom() {
	m.createCustom = true
	m.importInput.SetValue("")
	m.importInput.Placeholder = "custom profile label"
	m.importInput.Focus()
}

func (m *Model) createCustomCmd(label string) tea.Cmd {
	return func() tea.Msg {
		profile, err := m.app.CreateCustomProfile(label)
		if err != nil {
			return actionMsg{err: err}
		}
		return actionMsg{note: "created custom profile " + profile.Name}
	}
}

func (m *Model) customEditorCmd(profile app.Profile) tea.Cmd {
	document, err := m.app.CustomProfileDocument(profile.Name)
	if err != nil {
		return func() tea.Msg { return actionMsg{err: err} }
	}
	return m.editorForDocument("clash-cli-custom-*.yaml", document, func(path string, err error) tea.Msg {
		return customEditorFinishedMsg{name: profile.Name, path: path, err: err}
	})
}

func (m *Model) sourceEditorCmd(profile app.Profile) tea.Cmd {
	document, err := m.app.ProfileSource(profile.Name)
	if err != nil {
		return func() tea.Msg { return actionMsg{err: err} }
	}
	return m.editorForDocument("clash-cli-profile-*.yaml", document, func(path string, err error) tea.Msg {
		return sourceEditorFinishedMsg{name: profile.Name, path: path, err: err}
	})
}

func (m *Model) editorForDocument(pattern string, document []byte, finished func(string, error) tea.Msg) tea.Cmd {
	temp, err := os.CreateTemp("", pattern)
	if err != nil {
		return func() tea.Msg { return actionMsg{err: err} }
	}
	path := temp.Name()
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		_ = os.Remove(path)
		return func() tea.Msg { return actionMsg{err: err} }
	}
	if _, err := temp.Write(document); err != nil {
		_ = temp.Close()
		_ = os.Remove(path)
		return func() tea.Msg { return actionMsg{err: err} }
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(path)
		return func() tea.Msg { return actionMsg{err: err} }
	}
	command, err := editorCommand(path)
	if err != nil {
		_ = os.Remove(path)
		return func() tea.Msg { return actionMsg{err: err} }
	}
	return tea.ExecProcess(command, func(err error) tea.Msg {
		return finished(path, err)
	})
}

func (m *Model) handleSettingsKey(key string) (tea.Model, tea.Cmd) {
	rows := m.settingRows()
	switch key {
	case "up", "k":
		if m.settingIndex > 0 {
			m.settingIndex--
		}
	case "down", "j":
		if m.settingIndex < len(rows)-1 {
			m.settingIndex++
		}
	case "enter":
		return m.activateSetting(1)
	case "left", "h":
		return m.activateSetting(-1)
	case "right", "l":
		return m.activateSetting(1)
	case "g":
		m.settingIndex = 0
	case "G":
		m.settingIndex = len(rows) - 1
	case "u":
		m.busy = "updating geo databases"
		return m, m.geoUpdateCmd()
	}
	return m, nil
}

func (m *Model) activateSetting(delta int) (tea.Model, tea.Cmd) {
	rows := m.settingRows()
	if m.settingIndex < 0 || m.settingIndex >= len(rows) {
		m.settingIndex = 0
		return m, nil
	}
	row := rows[m.settingIndex]
	if row.key == "services" {
		m.startServiceManage()
		return m, nil
	}
	if row.key == "filters" {
		m.startFiltersManage()
		return m, nil
	}
	switch row.kind {
	case settingToggle:
		value := strconv.FormatBool(!row.enabled(m.settings))
		if err := validateSetting(m.settings, row.key, value); err != nil {
			m.err = err.Error()
			return m, nil
		}
		m.busy = "saving settings"
		return m, m.modifySettingCmd(row.key, value)
	case settingCycle:
		value := cycleValue(m.settingsOptions(row), row.current(m.settings), delta)
		if err := validateSetting(m.settings, row.key, value); err != nil {
			m.err = err.Error()
			return m, nil
		}
		m.busy = "saving settings"
		return m, m.modifySettingCmd(row.key, value)
	case settingText:
		m.startEdit(row.key, row.current(m.settings))
		return m, textinput.Blink
	case settingEditor:
		return m, m.settingsEditorCmd(row.key, row.document(m.settings))
	}
	return m, nil
}

func (m *Model) startEdit(field, value string) {
	m.editMode = true
	m.editField = field
	m.editInput.SetValue(value)
	m.editInput.CursorEnd()
	m.editInput.Focus()
}

func (m *Model) commitEdit(field, value string) (tea.Model, tea.Cmd) {
	switch field {
	case "rule_provider_add_label":
		if value == "" {
			m.err = "rule provider label is empty"
			return m, nil
		}
		m.pendingProvider = catalog.RuleProvider{Label: value}
		m.startEdit("rule_provider_add_url", "")
		return m, textinput.Blink
	case "rule_provider_add_url":
		if value == "" {
			m.err = "rule provider url is empty"
			return m, nil
		}
		m.busy = "adding rule provider"
		return m, m.addRuleProviderCmd(m.pendingProvider.Label, value)
	case "rule_provider_import_label":
		if value == "" {
			m.err = "rule provider label is empty"
			return m, nil
		}
		m.pendingProvider = catalog.RuleProvider{Label: value}
		m.startEdit("rule_provider_import_path", "")
		return m, textinput.Blink
	case "rule_provider_import_path":
		if value == "" {
			m.err = "rule provider path is empty"
			return m, nil
		}
		m.busy = "importing rule provider"
		return m, m.importRuleProviderCmd(m.pendingProvider.Label, value)
	case "rule_provider_edit_label":
		if value == "" {
			m.err = "rule provider label is empty"
			return m, nil
		}
		m.busy = "saving rule provider"
		return m, m.updateRuleProviderCmd(m.pendingProvider, value, m.pendingProvider.URL)
	case "rule_provider_edit_url":
		if value == "" {
			m.err = "rule provider url is empty"
			return m, nil
		}
		m.busy = "saving rule provider"
		return m, m.updateRuleProviderCmd(m.pendingProvider, m.pendingProvider.Label, value)
	case "provider_sideload_path":
		if value == "" {
			m.err = "provider file path is empty"
			return m, nil
		}
		m.busy = "sideloading provider"
		return m, m.sideLoadProviderCmd(m.pendingProvider.Label, value)
	}
	if err := validateSetting(m.settings, field, value); err != nil {
		m.err = err.Error()
		return m, nil
	}
	m.busy = "saving settings"
	return m, m.modifySettingCmd(field, value)
}

func (m *Model) modifySettingsCmd(update func(app.Settings) app.Settings, note string) tea.Cmd {
	return func() tea.Msg {
		return actionMsg{note: note, err: m.app.ModifySettings(update)}
	}
}

func cycleValue(values []string, current string, delta int) string {
	index := 0
	for candidate, value := range values {
		if value == current {
			index = candidate
			break
		}
	}
	next := (index + delta) % len(values)
	if next < 0 {
		next += len(values)
	}
	return values[next]
}

func (m *Model) refreshCmd(full bool) tea.Cmd {
	a := m.app
	page := m.page
	return func() tea.Msg {
		msg := refreshMsg{
			running:  a.Running(),
			settings: a.GetSettings(),
		}
		if profile, ok := a.ActiveProfile(); ok {
			msg.activeProfile = profile.Name
		}
		if msg.running {
			if traffic, err := a.Traffic(); err == nil {
				msg.traffic = &traffic
			} else if msg.err == nil {
				msg.err = err
			}
			if total, err := a.TotalTraffic(); err == nil {
				msg.total = &total
			}
			if memory, err := a.Memory(); err == nil {
				msg.memory = &memory
			}
		}
		if full {
			if data, err := a.Proxies(); err == nil {
				msg.proxies = &data
			} else if msg.err == nil {
				msg.err = err
			}
		}
		if page == PageConnections && msg.running {
			if snapshot, err := a.Connections(); err == nil {
				msg.snapshot = &snapshot
			} else if msg.err == nil {
				msg.err = err
			}
		}
		if page == PageRules {
			if rules, err := a.Rules(); err == nil {
				msg.rules = &rules
			} else if msg.err == nil {
				msg.err = err
			}
			if added, err := a.AddedRules(); err == nil {
				msg.addedRules = &added
			} else if msg.err == nil {
				msg.err = err
			}
		}
		if page == PageProviders {
			if providers, err := a.RuleProviders(); err == nil {
				msg.ruleProviders = &providers
			} else if msg.err == nil {
				msg.err = err
			}
		}
		if full && page == PageProfiles {
			if scripts, err := a.Scripts(); err == nil {
				msg.scripts = &scripts
			} else if msg.err == nil {
				msg.err = err
			}
		}
		return msg
	}
}

func (m *Model) loadProfilesCmd() tea.Cmd {
	return func() tea.Msg {
		profiles, err := m.app.ListProfiles()
		return profilesMsg{profiles: profiles, err: err}
	}
}

func (m *Model) toggleCmd() tea.Cmd {
	running := m.running
	return func() tea.Msg {
		var err error
		note := "core started"
		if running {
			err = m.app.Stop()
			note = "core stopped"
		} else {
			err = m.app.Start()
		}
		return actionMsg{note: note, err: err}
	}
}

func (m *Model) reloadCmd() tea.Cmd {
	return func() tea.Msg {
		return actionMsg{note: "profile reloaded", err: m.app.Reload()}
	}
}

func (m *Model) toggleSystemProxyCmd() tea.Cmd {
	return func() tea.Msg {
		enabled, err := m.app.ToggleSystemProxy()
		note := "system proxy off"
		if enabled {
			note = "system proxy on"
		}
		return actionMsg{note: note, err: err}
	}
}

func (m *Model) importCmd(source string) tea.Cmd {
	return func() tea.Msg {
		profile, err := m.app.ImportProfile(source)
		if err != nil {
			return actionMsg{err: err}
		}
		if err := m.app.Activate(profile.Name); err != nil {
			return actionMsg{note: "imported " + profile.Name, err: err}
		}
		return actionMsg{note: "imported and activated " + profile.Name}
	}
}

func (m *Model) deleteCmd(name string) tea.Cmd {
	return func() tea.Msg {
		return actionMsg{note: "deleted " + name, err: m.app.DeleteProfile(name)}
	}
}

func (m *Model) updateCmd(name string) tea.Cmd {
	return func() tea.Msg {
		defer m.updating.Store(false)
		if _, err := m.app.UpdateProfile(name); err != nil {
			return actionMsg{err: err}
		}
		if m.app.GetSettings().ActiveProfile == name {
			if err := m.app.Reload(); err != nil {
				return actionMsg{note: "updated " + name, err: err}
			}
		}
		return actionMsg{note: "updated " + name}
	}
}

func (m *Model) moveProfileCmd(from, to int) tea.Cmd {
	return func() tea.Msg {
		if err := m.app.MoveProfile(from, to); err != nil {
			return actionMsg{err: err}
		}
		return actionMsg{note: "profile moved"}
	}
}

func (m *Model) updateProfilesCmd(names []string, verb string) tea.Cmd {
	if len(names) == 0 || !m.updating.CompareAndSwap(false, true) {
		return nil
	}
	return func() tea.Msg {
		return m.runProfileUpdates(names, verb)
	}
}

func (m *Model) runProfileUpdates(names []string, verb string) tea.Msg {
	defer m.updating.Store(false)
	outcomes := m.app.UpdateProfiles(names, 4)
	updated := make(map[string]bool, len(outcomes))
	failures := make([]string, 0)
	for _, outcome := range outcomes {
		if outcome.Err != nil {
			failures = append(failures, outcome.Name+": "+outcome.Err.Error())
			continue
		}
		updated[outcome.Name] = true
	}
	active := ""
	if profile, ok := m.app.ActiveProfile(); ok {
		active = profile.Name
	}
	if m.app.Running() && updated[active] {
		if err := m.app.Reload(); err != nil {
			failures = append(failures, "reload: "+err.Error())
		}
	}
	note := fmt.Sprintf("%s %d profiles", verb, len(updated))
	if len(failures) > 0 {
		return actionMsg{note: note, err: fmt.Errorf("%s", strings.Join(failures, "; "))}
	}
	return actionMsg{note: note}
}

func (m *Model) backupCmd() tea.Cmd {
	return func() tea.Msg {
		defer m.backingUp.Store(false)
		summary, err := m.app.BackupToWebDAV(context.Background())
		if err != nil {
			return actionMsg{err: fmt.Errorf("webdav backup: %w", err)}
		}
		return actionMsg{note: fmt.Sprintf("webdav backup uploaded (%d profiles)", summary.Profiles)}
	}
}

func (m *Model) validateProfileCmd(name string) tea.Cmd {
	return func() tea.Msg {
		if err := m.app.ValidateProfile(name); err != nil {
			return actionMsg{err: err}
		}
		if m.app.GetSettings().ActiveProfile == name {
			if err := m.app.Reload(); err != nil {
				return actionMsg{err: err}
			}
		}
		return actionMsg{note: "profile saved"}
	}
}

func editorCommand(path string) (*exec.Cmd, error) {
	editor := strings.TrimSpace(os.Getenv("VISUAL"))
	if editor == "" {
		editor = strings.TrimSpace(os.Getenv("EDITOR"))
	}
	if editor == "" {
		editor = "vi"
	}
	fields := strings.Fields(editor)
	if len(fields) == 0 {
		fields = []string{"vi"}
	}
	if _, err := exec.LookPath(fields[0]); err != nil {
		return nil, fmt.Errorf("editor %q not found", fields[0])
	}
	command := exec.Command(fields[0], append(fields[1:], path)...)
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	return command, nil
}

func (m *Model) activateCmd(name string) tea.Cmd {
	return func() tea.Msg {
		return actionMsg{note: "activated " + name, err: m.app.Activate(name)}
	}
}

func (m *Model) selectProxyCmd(group, proxy string) tea.Cmd {
	return func() tea.Msg {
		result, err := m.app.Select(group, proxy)
		if err != nil {
			return actionMsg{err: err}
		}
		if result.Message != "" {
			return actionMsg{err: fmt.Errorf("%s", result.Message)}
		}
		if proxy == "" {
			return actionMsg{note: fmt.Sprintf("%s unpinned", group)}
		}
		return actionMsg{note: fmt.Sprintf("%s -> %s", group, proxy)}
	}
}

func (m *Model) delayCmd(name, testURL string) tea.Cmd {
	return func() tea.Msg {
		delay, err := m.app.TestDelay(name, testURL)
		if err != nil {
			return delayResultMsg{name: name, err: err}
		}
		if delay == nil {
			return delayResultMsg{name: name, err: fmt.Errorf("no delay test slot available")}
		}
		return delayResultMsg{name: delay.Name, value: delay.Value, tested: true}
	}
}

func (m *Model) delayGroupCmd(groupName string) tea.Cmd {
	group := m.currentGroup()
	if group == nil {
		return nil
	}
	testURL := group.TestURL
	nodes := append([]proxyNode(nil), group.Nodes...)
	return func() tea.Msg {
		results := map[string]int32{}
		var mu sync.Mutex
		var wg sync.WaitGroup
		slots := make(chan struct{}, 8)
		for _, node := range nodes {
			wg.Add(1)
			slots <- struct{}{}
			go func(name string) {
				defer wg.Done()
				defer func() { <-slots }()
				delay, err := m.app.TestDelay(name, testURL)
				if err != nil || delay == nil {
					return
				}
				mu.Lock()
				results[name] = delay.Value
				mu.Unlock()
			}(node.Name)
		}
		wg.Wait()
		return delaysResultMsg{results: results}
	}
}

func (m *Model) addProxyCmd(name string) tea.Cmd {
	return func() tea.Msg {
		result, err := m.app.AddProxyToLocal(name)
		if err != nil {
			return actionMsg{err: err}
		}
		note := fmt.Sprintf("added %s to local proxies", result.Name)
		if !result.Added {
			note = fmt.Sprintf("%s is already in local proxies", result.Name)
		}
		return actionMsg{note: note}
	}
}

func (m *Model) qualityCmd(ip string) tea.Cmd {
	return func() tea.Msg {
		quality, err := m.app.LookupIPQuality(context.Background(), ip)
		return qualityResultMsg{ip: ip, quality: quality, err: err}
	}
}

func (m *Model) outboundInfoCmd(target string) tea.Cmd {
	return func() tea.Msg {
		result, err := m.app.OutboundIP(target, app.DefaultOutboundIPSources, 10000)
		if err != nil {
			return outboundInfoMsg{target: target, err: err}
		}
		return outboundInfoMsg{target: target, info: ipquality.ParseResult(result)}
	}
}

func (m *Model) resolveServiceInfosCmd(items []core.ServiceCheckItem) tea.Cmd {
	nodes := make([]string, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if len(item.Chains) == 0 {
			continue
		}
		node := item.Chains[0]
		if node == "" || seen[node] || len(nodes) >= maxServiceNodes {
			continue
		}
		seen[node] = true
		nodes = append(nodes, node)
	}
	if len(nodes) == 0 {
		return nil
	}
	return func() tea.Msg {
		infos := make(map[string]*ipquality.Info, len(nodes))
		var mu sync.Mutex
		var wg sync.WaitGroup
		slots := make(chan struct{}, 4)
		for _, node := range nodes {
			wg.Add(1)
			slots <- struct{}{}
			go func(node string) {
				defer wg.Done()
				defer func() { <-slots }()
				result, err := m.app.OutboundIP(node, app.DefaultOutboundIPSources, 10000)
				if err != nil {
					return
				}
				info := ipquality.ParseResult(result)
				if info == nil {
					return
				}
				mu.Lock()
				infos[node] = info
				mu.Unlock()
			}(node)
		}
		wg.Wait()
		return serviceInfosMsg{infos: infos}
	}
}

func (m *Model) releaseMemoryCmd() tea.Cmd {
	return func() tea.Msg {
		before, err := m.app.Memory()
		if err != nil {
			return memoryReleaseMsg{err: err}
		}
		if err := m.app.GC(); err != nil {
			return memoryReleaseMsg{err: err}
		}
		after, err := m.app.Memory()
		if err != nil {
			return memoryReleaseMsg{err: err}
		}
		return memoryReleaseMsg{before: before, after: after}
	}
}

func (m *Model) closeConnectionCmd(id string) tea.Cmd {
	return func() tea.Msg {
		return actionMsg{note: "connection closed", err: m.app.CloseConnection(id)}
	}
}

func (m *Model) closeAllConnectionsCmd() tea.Cmd {
	return func() tea.Msg {
		return actionMsg{note: "all connections closed", err: m.app.CloseAllConnections()}
	}
}

func (m *Model) jumpToSelected() {
	group := m.currentGroup()
	if group == nil || group.Now == "" {
		return
	}
	if index := indexOfNode(group, group.Now); index >= 0 {
		m.proxyPane = proxyPaneNodes
		m.nodeIndex = index
	}
}

func (m *Model) outboundDue() bool {
	if !m.running || m.outboundPending || m.page != PageDashboard {
		return false
	}
	return m.outboundInfo == nil || time.Since(m.outboundCheckedAt) >= time.Minute
}

func (m *Model) startServiceManage() {
	order, disabled := app.NormalizeServiceSettings(m.settings.ServiceOrder, m.settings.DisabledServices)
	m.serviceManageOrder = order
	m.serviceManageDisabled = make(map[string]bool, len(disabled))
	for _, id := range disabled {
		m.serviceManageDisabled[id] = true
	}
	m.serviceManageIndex = 0
	m.serviceManage = true
}

func (m *Model) handleServiceManageKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "esc", "q":
		return m.commitServiceManage()
	case "up", "k":
		if m.serviceManageIndex > 0 {
			m.serviceManageIndex--
		}
	case "down", "j":
		if m.serviceManageIndex < len(m.serviceManageOrder)-1 {
			m.serviceManageIndex++
		}
	case "g":
		m.serviceManageIndex = 0
	case "G":
		m.serviceManageIndex = max(0, len(m.serviceManageOrder)-1)
	case "enter", " ":
		if m.serviceManageIndex >= 0 && m.serviceManageIndex < len(m.serviceManageOrder) {
			id := m.serviceManageOrder[m.serviceManageIndex]
			if m.serviceManageDisabled[id] {
				delete(m.serviceManageDisabled, id)
			} else if len(m.serviceManageOrder)-len(m.serviceManageDisabled) > 1 {
				m.serviceManageDisabled[id] = true
			}
		}
	case "K":
		if m.serviceManageIndex > 0 {
			m.moveService(-1)
		}
	case "J":
		if m.serviceManageIndex < len(m.serviceManageOrder)-1 {
			m.moveService(1)
		}
	}
	return m, nil
}

func (m *Model) moveService(delta int) {
	target := m.serviceManageIndex + delta
	if target < 0 || target >= len(m.serviceManageOrder) {
		return
	}
	m.serviceManageOrder[m.serviceManageIndex], m.serviceManageOrder[target] =
		m.serviceManageOrder[target], m.serviceManageOrder[m.serviceManageIndex]
	m.serviceManageIndex = target
}

func (m *Model) commitServiceManage() (tea.Model, tea.Cmd) {
	m.serviceManage = false
	disabled := make([]string, 0, len(m.serviceManageDisabled))
	for _, id := range m.serviceManageOrder {
		if m.serviceManageDisabled[id] {
			disabled = append(disabled, id)
		}
	}
	order := append([]string(nil), m.serviceManageOrder...)
	m.busy = "saving settings"
	return m, m.modifySettingsCmd(func(settings app.Settings) app.Settings {
		settings.ServiceOrder = order
		settings.DisabledServices = disabled
		return settings
	}, "services updated")
}

func (m *Model) handleProvidersOverlayKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "esc", "left", "h":
		m.providersMode = false
	case "up", "k":
		if m.providerIndex > 0 {
			m.providerIndex--
		}
	case "down", "j":
		if m.providerIndex < len(m.externalProviders)-1 {
			m.providerIndex++
		}
	case "g":
		m.providerIndex = 0
	case "G":
		m.providerIndex = max(0, len(m.externalProviders)-1)
	case "r":
		m.busy = "loading providers"
		return m, m.loadExternalProvidersCmd()
	case "u":
		if provider := m.currentExternalProvider(); provider != nil {
			m.busy = "updating " + provider.Name
			return m, m.updateProviderCmd(provider.Name)
		}
	case "s":
		if provider := m.currentExternalProvider(); provider != nil {
			m.pendingProvider = catalog.RuleProvider{Label: provider.Name}
			m.startEdit("provider_sideload_path", "")
			return m, textinput.Blink
		}
	case "enter", "p":
		if provider := m.currentExternalProvider(); provider != nil {
			m.busy = "previewing " + provider.Name
			return m, m.previewProviderCmd(provider.Name)
		}
	}
	return m, nil
}

func (m *Model) currentExternalProvider() *core.ExternalProvider {
	if m.providerIndex < 0 || m.providerIndex >= len(m.externalProviders) {
		return nil
	}
	return &m.externalProviders[m.providerIndex]
}

func (m *Model) currentRuleProvider() *catalog.RuleProvider {
	if m.ruleProviderIndex < 0 || m.ruleProviderIndex >= len(m.ruleProviders) {
		return nil
	}
	return &m.ruleProviders[m.ruleProviderIndex]
}

func (m *Model) currentProfile() *app.Profile {
	if m.profileIndex < 0 || m.profileIndex >= len(m.profiles) {
		return nil
	}
	return &m.profiles[m.profileIndex]
}

func (m *Model) currentScript() *catalog.Script {
	if m.scriptIndex < 0 || m.scriptIndex >= len(m.scripts) {
		return nil
	}
	return &m.scripts[m.scriptIndex]
}

func (m *Model) scriptByID(id string) (catalog.Script, bool) {
	for _, script := range m.scripts {
		if script.ID == id {
			return script, true
		}
	}
	return catalog.Script{}, false
}

func (m *Model) handleScriptsKey(key string) (tea.Model, tea.Cmd) {
	script := m.currentScript()
	switch key {
	case "esc", "left", "h":
		m.scriptsMode = false
	case "up", "k":
		if m.scriptIndex > 0 {
			m.scriptIndex--
		}
	case "down", "j":
		if m.scriptIndex < len(m.scripts)-1 {
			m.scriptIndex++
		}
	case "g":
		m.scriptIndex = 0
	case "G":
		m.scriptIndex = max(0, len(m.scripts)-1)
	case "a":
		m.scriptNameMode = true
		m.scriptInput.Placeholder = m.tr("script label")
		m.scriptInput.SetValue("")
		m.scriptInput.Focus()
		return m, textinput.Blink
	case "e":
		if script != nil {
			return m, m.scriptEditorCmd(*script)
		}
	case "u":
		if script == nil {
			return m, nil
		}
		if script.URL == "" {
			m.err = "script has no URL"
			return m, nil
		}
		m.busy = "updating script " + script.Label
		return m, m.fetchScriptCmd(script.ID)
	case "d":
		if script != nil {
			m.confirmScript = script.ID
		}
	case "enter":
		profile := m.currentProfile()
		if script == nil || profile == nil {
			return m, nil
		}
		m.busy = "selecting script " + script.Label
		return m, m.selectScriptCmd(*profile, *script)
	case "c":
		profile := m.currentProfile()
		if profile == nil {
			return m, nil
		}
		m.busy = "clearing profile script"
		return m, m.clearScriptCmd(*profile)
	}
	return m, nil
}

func (m *Model) loadScriptsCmd(note string) tea.Cmd {
	return func() tea.Msg {
		scripts, err := m.app.Scripts()
		return scriptsMsg{scripts: scripts, note: note, err: err}
	}
}

func (m *Model) createScriptCmd(label string) tea.Cmd {
	return func() tea.Msg {
		script, err := m.app.AddScript(app.ScriptRequest{Label: label, Content: app.ScriptTemplate})
		if err != nil {
			return scriptsMsg{err: err}
		}
		scripts, err := m.app.Scripts()
		return scriptsMsg{scripts: scripts, note: "created script " + script.Label, err: err}
	}
}

func (m *Model) deleteScriptCmd(id string) tea.Cmd {
	return func() tea.Msg {
		if err := m.app.DeleteScript(id); err != nil {
			return scriptsMsg{err: err}
		}
		scripts, err := m.app.Scripts()
		profiles, profileErr := m.app.ListProfiles()
		if err == nil {
			err = profileErr
		}
		return scriptsMsg{scripts: scripts, profiles: profiles, note: "script deleted", err: err}
	}
}

func (m *Model) fetchScriptCmd(id string) tea.Cmd {
	return func() tea.Msg {
		script, err := m.app.FetchScript(id)
		if err != nil {
			return scriptsMsg{err: err}
		}
		scripts, err := m.app.Scripts()
		return scriptsMsg{scripts: scripts, note: "updated script " + script.Label, err: err}
	}
}

func (m *Model) scriptEditorCmd(script catalog.Script) tea.Cmd {
	return m.editorForDocument("clash-cli-script-*.js", []byte(script.Content), func(path string, err error) tea.Msg {
		return scriptEditorFinishedMsg{id: script.ID, path: path, err: err}
	})
}

func (m *Model) selectScriptCmd(profile app.Profile, script catalog.Script) tea.Cmd {
	return func() tea.Msg {
		if err := m.app.SetProfileScript(profile.Name, script.ID); err != nil {
			return scriptsMsg{err: err}
		}
		return m.scriptSelectionResult(profile, "selected script "+script.Label+" for "+profile.Name)
	}
}

func (m *Model) clearScriptCmd(profile app.Profile) tea.Cmd {
	return func() tea.Msg {
		if err := m.app.SetProfileScript(profile.Name, "-"); err != nil {
			return scriptsMsg{err: err}
		}
		return m.scriptSelectionResult(profile, "cleared the script for "+profile.Name)
	}
}

func (m *Model) scriptSelectionResult(profile app.Profile, note string) tea.Msg {
	scripts, err := m.app.Scripts()
	if err != nil {
		return scriptsMsg{err: err}
	}
	profiles, err := m.app.ListProfiles()
	if err != nil {
		return scriptsMsg{scripts: scripts, err: err}
	}
	preview, err := m.app.PreviewProfileRuntime(profile.Name)
	if err != nil {
		return scriptsMsg{scripts: scripts, profiles: profiles, note: note, err: err}
	}
	for _, issue := range preview.Issues {
		if issue.Severity == "warning" {
			note += "; warning: " + issue.Message
			break
		}
	}
	return scriptsMsg{scripts: scripts, profiles: profiles, note: note}
}

func (m *Model) handleRuleProvidersKey(key string) (tea.Model, tea.Cmd) {
	provider := m.currentRuleProvider()
	switch key {
	case "up", "k":
		if m.ruleProviderIndex > 0 {
			m.ruleProviderIndex--
		}
	case "down", "j":
		if m.ruleProviderIndex < len(m.ruleProviders)-1 {
			m.ruleProviderIndex++
		}
	case "left", "h":
		m.menuFocus = true
	case "g":
		m.ruleProviderIndex = 0
	case "G":
		m.ruleProviderIndex = max(0, len(m.ruleProviders)-1)
	case "a":
		m.startEdit("rule_provider_add_label", "")
		return m, textinput.Blink
	case "i":
		m.startEdit("rule_provider_import_label", "")
		return m, textinput.Blink
	case "e":
		if provider != nil {
			m.pendingProvider = *provider
			m.startEdit("rule_provider_edit_label", provider.Label)
			return m, textinput.Blink
		}
	case "u":
		if provider != nil {
			m.pendingProvider = *provider
			m.startEdit("rule_provider_edit_url", provider.URL)
			return m, textinput.Blink
		}
	case "d":
		if provider != nil {
			m.confirmProvider = provider.Label
		}
	case "J":
		if provider != nil {
			m.busy = "moving rule provider"
			return m, m.ruleProviderMoveCmd(provider.Label, 1)
		}
	case "K":
		if provider != nil {
			m.busy = "moving rule provider"
			return m, m.ruleProviderMoveCmd(provider.Label, -1)
		}
	case "s":
		if provider != nil {
			m.busy = "syncing " + provider.Label
			return m, m.ruleProviderSyncCmd(provider.Label)
		}
	case "enter", "p":
		if provider != nil {
			m.busy = "previewing " + provider.Label
			return m, m.previewRuleProviderCmd(provider.Label)
		}
	}
	return m, nil
}

func (m *Model) loadExternalProvidersCmd() tea.Cmd {
	return func() tea.Msg {
		providers, err := m.app.Providers()
		return externalProvidersMsg{providers: providers, err: err}
	}
}

func (m *Model) updateProviderCmd(name string) tea.Cmd {
	return func() tea.Msg {
		return actionMsg{note: "updated provider " + name, err: m.app.UpdateProvider(name)}
	}
}

func (m *Model) sideLoadProviderCmd(name, path string) tea.Cmd {
	return func() tea.Msg {
		return actionMsg{note: "sideloaded provider " + name, err: m.app.SideLoadProviderFile(name, path)}
	}
}

func (m *Model) previewProviderCmd(name string) tea.Cmd {
	return func() tea.Msg {
		text, err := m.app.PreviewProvider(name)
		return previewMsg{title: "Provider: " + name, text: text, err: err}
	}
}

func (m *Model) previewRuntimeCmd(name string) tea.Cmd {
	return func() tea.Msg {
		preview, err := m.app.PreviewProfileRuntime(name)
		if err != nil {
			return previewMsg{err: err}
		}
		var builder strings.Builder
		builder.Write(preview.YAML)
		if len(preview.Issues) > 0 {
			builder.WriteString("\n# issues\n")
			for _, issue := range preview.Issues {
				fmt.Fprintf(&builder, "# %s [%s] %s\n", issue.Severity, issue.Section, issue.Message)
			}
		}
		return previewMsg{title: "Runtime: " + name, text: builder.String()}
	}
}

func (m *Model) addRuleProviderCmd(label, url string) tea.Cmd {
	return func() tea.Msg {
		provider, err := m.app.AddRuleProvider(label, url, "", "")
		if err != nil {
			return actionMsg{err: err}
		}
		return actionMsg{note: "added rule provider " + provider.Label}
	}
}

func (m *Model) importRuleProviderCmd(label, path string) tea.Cmd {
	return func() tea.Msg {
		provider, err := m.app.AddRuleProviderFile(label, path)
		if err != nil {
			return actionMsg{err: err}
		}
		return actionMsg{note: "imported rule provider " + provider.Label}
	}
}

func (m *Model) updateRuleProviderCmd(current catalog.RuleProvider, label, url string) tea.Cmd {
	return func() tea.Msg {
		behavior, format := current.Behavior, current.Format
		if url != current.URL {
			behavior, format = "", ""
		}
		provider, err := m.app.UpdateRuleProvider(current.Label, label, url, behavior, format)
		if err != nil {
			return actionMsg{err: err}
		}
		return actionMsg{note: "saved rule provider " + provider.Label}
	}
}

func (m *Model) deleteRuleProviderCmd(label string) tea.Cmd {
	return func() tea.Msg {
		return actionMsg{note: "removed rule provider " + label, err: m.app.DeleteRuleProvider(label)}
	}
}

func (m *Model) ruleProviderMoveCmd(label string, delta int) tea.Cmd {
	return func() tea.Msg {
		return actionMsg{note: "moved rule provider " + label, err: m.app.MoveRuleProvider(label, delta)}
	}
}

func (m *Model) ruleProviderSyncCmd(label string) tea.Cmd {
	return func() tea.Msg {
		provider, err := m.app.SyncRuleProvider(label)
		if err != nil {
			return actionMsg{err: err}
		}
		return actionMsg{note: "synced rule provider " + provider.Label}
	}
}

func (m *Model) previewRuleProviderCmd(label string) tea.Cmd {
	return func() tea.Msg {
		text, err := m.app.PreviewRuleProvider(label)
		return previewMsg{title: "Rule provider: " + label, text: text, err: err}
	}
}

func (m *Model) importShareLinksCmd(source, target string) tea.Cmd {
	return func() tea.Msg {
		if target != "" {
			profile, err := m.app.AddShareLinksToProfile(target, source)
			if err != nil {
				return actionMsg{err: err}
			}
			return actionMsg{note: "updated " + profile.Name}
		}
		profile, err := m.app.ImportShareLinks(source, "")
		if err != nil {
			return actionMsg{err: err}
		}
		if err := m.app.Activate(profile.Name); err != nil {
			return actionMsg{note: "imported " + profile.Name, err: err}
		}
		return actionMsg{note: "imported and activated " + profile.Name}
	}
}

func (m *Model) proxyLinkCmd(name string) tea.Cmd {
	return func() tea.Msg {
		link, err := m.app.ProxyShareLink(name)
		return shareLinkResultMsg{name: name, link: link, err: err}
	}
}

func (m *Model) geoUpdateCmd() tea.Cmd {
	return func() tea.Msg {
		var firstErr error
		for _, resource := range app.GeoResources {
			if err := m.app.UpdateGeo(resource); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		return actionMsg{note: "geo update requested", err: firstErr}
	}
}

func waitEventCmd(ch <-chan coreclient.Event) tea.Cmd {
	return func() tea.Msg {
		event, ok := <-ch
		if !ok {
			return eventChannelClosedMsg{}
		}
		return eventMsg(event)
	}
}

func tickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}
