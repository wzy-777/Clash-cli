package tui

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"core"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/chen08209/flclash-tui/internal/app"
	"github.com/chen08209/flclash-tui/internal/coreclient"
	"github.com/chen08209/flclash-tui/internal/ipquality"
)

type fakeApp struct {
	*app.App

	mu            sync.Mutex
	selectedGroup string
	selectedProxy string
	delayNames    []string
	delayURLs     []string

	localName  string
	localAdded bool
	localErr   error

	quality    *ipquality.Quality
	qualityErr error
	qualityIP  string

	serviceTarget string
	serviceNames  [][]string
	outboundNodes []string
	outbound      *core.OutboundIpResult
	outboundErr   error

	memoryBefore coreclient.MemoryStats
	memoryAfter  coreclient.MemoryStats
	memoryCalls  int
	gcCalls      int

	running bool
}

func newFakeApp(t *testing.T) *fakeApp {
	t.Helper()
	base, err := app.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(base.Close)
	return &fakeApp{App: base}
}

func (f *fakeApp) Select(group, proxy string) (coreclient.ChangeProxyResult, error) {
	f.selectedGroup, f.selectedProxy = group, proxy
	return coreclient.ChangeProxyResult{Changed: true}, nil
}

func (f *fakeApp) TestDelay(name, url string) (*core.Delay, error) {
	f.mu.Lock()
	f.delayNames = append(f.delayNames, name)
	f.delayURLs = append(f.delayURLs, url)
	f.mu.Unlock()
	return &core.Delay{Name: name, Url: url, Value: 20}, nil
}

func (f *fakeApp) AddProxyToLocal(name string) (app.LocalProxyResult, error) {
	f.localName = name
	return app.LocalProxyResult{Name: name, Added: f.localAdded}, f.localErr
}

func (f *fakeApp) LookupIPQuality(_ context.Context, ip string) (*ipquality.Quality, error) {
	f.mu.Lock()
	f.qualityIP = ip
	f.mu.Unlock()
	return f.quality, f.qualityErr
}

func (f *fakeApp) OutboundIP(proxyName string, _ []string, _ int64) (*core.OutboundIpResult, error) {
	f.mu.Lock()
	f.outboundNodes = append(f.outboundNodes, proxyName)
	f.mu.Unlock()
	return f.outbound, f.outboundErr
}

func (f *fakeApp) ServiceCheck(proxyName string, names []string, _ int64) ([]core.ServiceCheckItem, error) {
	f.mu.Lock()
	f.serviceTarget = proxyName
	f.serviceNames = append(f.serviceNames, append([]string(nil), names...))
	f.mu.Unlock()
	items := make([]core.ServiceCheckItem, 0, len(names))
	for _, name := range names {
		items = append(items, core.ServiceCheckItem{Name: name, Status: "available", Chains: []string{"node"}})
	}
	return items, nil
}

func (f *fakeApp) Memory() (coreclient.MemoryStats, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.memoryCalls++
	if f.memoryCalls == 1 {
		return f.memoryBefore, nil
	}
	return f.memoryAfter, nil
}

func (f *fakeApp) GC() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gcCalls++
	return nil
}

func (f *fakeApp) Running() bool {
	return f.running
}

func fakeModel(t *testing.T) (*Model, *fakeApp) {
	t.Helper()
	application := newFakeApp(t)
	return New(application), application
}

func proxyData(t *testing.T, groups map[string]string, nodes map[string]string) coreclient.ProxiesData {
	t.Helper()
	data := coreclient.ProxiesData{All: make([]string, 0, len(groups)), Proxies: map[string]json.RawMessage{}}
	for name, raw := range groups {
		data.All = append(data.All, name)
		data.Proxies[name] = json.RawMessage(raw)
	}
	for name, raw := range nodes {
		data.Proxies[name] = json.RawMessage(raw)
	}
	return data
}

func TestProxyFilterSortAndMarkers(t *testing.T) {
	model, _ := fakeModel(t)
	model.page = PageProxies
	model.menuFocus = false
	model.applyProxies(proxyData(t, map[string]string{
		"Auto":   `{"name":"Auto","type":"URLTest","now":"hk","fixed":"jp","test-url":"https://group/204","all":["hk","jp","us","tmo"]}`,
		"Manual": `{"name":"Manual","type":"Selector","now":"hk","all":["hk","tmo"]}`,
	}, map[string]string{
		"hk":  `{"name":"hk","type":"Shadowsocks"}`,
		"jp":  `{"name":"jp","type":"Vmess"}`,
		"us":  `{"name":"us","type":"Trojan"}`,
		"tmo": `{"name":"tmo","type":"Shadowsocks"}`,
	}))
	model.setDelay("hk", 50, true)
	model.setDelay("jp", 10, true)
	model.setDelay("tmo", -1, true)

	model.hideTimeouts = true
	model.rebuildProxyGroups()
	auto := &model.groups[indexOfGroup(model.groups, "Auto")]
	if indexOfNode(auto, "tmo") >= 0 {
		t.Fatalf("timeout node survived the filter: %+v", auto.Nodes)
	}
	if indexOfNode(auto, "hk") < 0 || indexOfNode(auto, "jp") < 0 {
		t.Fatalf("selected or pinned nodes were hidden: %+v", auto.Nodes)
	}

	model.proxySort = proxySortDelay
	model.rebuildProxyGroups()
	auto = &model.groups[indexOfGroup(model.groups, "Auto")]
	if auto.Nodes[0].Name != "jp" || auto.Nodes[1].Name != "hk" {
		t.Fatalf("delay sort = %+v", auto.Nodes)
	}
	model.proxySort = proxySortName
	model.rebuildProxyGroups()
	auto = &model.groups[indexOfGroup(model.groups, "Auto")]
	if auto.Nodes[0].Name != "hk" || auto.Nodes[1].Name != "jp" || auto.Nodes[2].Name != "us" {
		t.Fatalf("name sort = %+v", auto.Nodes)
	}

	model.proxySort = proxySortDefault
	model.proxyQuery = "jp"
	model.rebuildProxyGroups()
	if len(model.groups) != 1 || model.groups[0].Name != "Auto" || len(model.groups[0].Nodes) != 1 || model.groups[0].Nodes[0].Name != "jp" {
		t.Fatalf("query filtered = %+v", model.groups)
	}
	model.proxyQuery = "auto"
	model.rebuildProxyGroups()
	if len(model.groups) != 1 || len(model.groups[0].Nodes) < 2 {
		t.Fatalf("group-name query = %+v", model.groups)
	}

	model.proxyQuery = ""
	model.hideTimeouts = false
	model.rebuildProxyGroups()
	model.groupIndex = indexOfGroup(model.groups, "Auto")
	model.nodeIndex = 0
	model.jumpToSelected()
	if model.currentNode() == nil || model.currentNode().Name != "hk" {
		t.Fatalf("locate chose %+v", model.currentNode())
	}

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")})
	model = updated.(*Model)
	if !model.proxySearch {
		t.Fatal("search mode did not open")
	}
	updated, _ = model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("jp")})
	model = updated.(*Model)
	if model.proxyQuery != "jp" {
		t.Fatalf("search query = %q", model.proxyQuery)
	}
	updated, _ = model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model = updated.(*Model)
	if model.proxySearch || len(model.groups) != 1 || len(model.groups[0].Nodes) != 1 || model.groups[0].Nodes[0].Name != "jp" {
		t.Fatalf("search result = query %q groups %+v", model.proxyQuery, model.groups)
	}

	model.proxyQuery = ""
	model.rebuildProxyGroups()
	view := model.View()
	for _, want := range []string{"[urltest]", "[shadowsocks]", "pin"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view missing %q:\n%s", want, view)
		}
	}
}

func TestProxyPinUnpinAndAddToLocal(t *testing.T) {
	model, application := fakeModel(t)
	model.page = PageProxies
	model.menuFocus = false
	model.applyProxies(proxyData(t, map[string]string{
		"Auto":    `{"name":"Auto","type":"URLTest","now":"hk","fixed":"jp","all":["hk","jp"]}`,
		"Balance": `{"name":"Balance","type":"LoadBalance","now":"hk","all":["hk"]}`,
		"Manual":  `{"name":"Manual","type":"Selector","now":"hk","all":["hk"]}`,
	}, map[string]string{
		"hk": `{"name":"hk","type":"Shadowsocks"}`,
		"jp": `{"name":"jp","type":"Vmess"}`,
	}))
	model.groupIndex = indexOfGroup(model.groups, "Auto")
	model.nodeIndex = indexOfNode(model.currentGroup(), "jp")
	updated, cmd := model.handleProxiesKey("enter")
	model = updated.(*Model)
	if cmd == nil {
		t.Fatal("pin toggle returned no command")
	}
	cmd()
	if application.selectedGroup != "Auto" || application.selectedProxy != "" {
		t.Fatalf("unpin selection = %q/%q", application.selectedGroup, application.selectedProxy)
	}

	model.nodeIndex = indexOfNode(model.currentGroup(), "hk")
	_, cmd = model.handleProxiesKey("enter")
	cmd()
	if application.selectedProxy != "hk" {
		t.Fatalf("pin selection = %q", application.selectedProxy)
	}

	model.groupIndex = indexOfGroup(model.groups, "Balance")
	model.nodeIndex = 0
	model.err = ""
	_, cmd = model.handleProxiesKey("enter")
	if cmd != nil || model.err == "" {
		t.Fatalf("load-balance pin: cmd=%v err=%q", cmd, model.err)
	}

	model.groupIndex = indexOfGroup(model.groups, "Manual")
	model.nodeIndex = 0
	_, cmd = model.handleProxiesKey("enter")
	cmd()
	if application.selectedGroup != "Manual" || application.selectedProxy != "hk" {
		t.Fatalf("manual selection = %q/%q", application.selectedGroup, application.selectedProxy)
	}

	model.groupIndex = indexOfGroup(model.groups, "Auto")
	model.nodeIndex = indexOfNode(model.currentGroup(), "hk")
	application.localAdded = true
	_, cmd = model.handleProxiesKey("a")
	_ = cmd().(actionMsg)
	if application.localName != "hk" {
		t.Fatalf("add-local name = %q", application.localName)
	}

	model.groupIndex = indexOfGroup(model.groups, "Manual")
	model.applyProxies(proxyData(t, map[string]string{
		"Manual": `{"name":"Manual","type":"Selector","now":"Nested","all":["Nested"]}`,
		"Nested": `{"name":"Nested","type":"Selector","now":"hk","all":["hk"]}`,
	}, map[string]string{"hk": `{"name":"hk","type":"Shadowsocks"}`}))
	model.groupIndex = indexOfGroup(model.groups, "Manual")
	model.nodeIndex = indexOfNode(model.currentGroup(), "Nested")
	model.err = ""
	if _, cmd := model.handleProxiesKey("a"); cmd != nil || model.err == "" {
		t.Fatalf("group add-local: cmd=%v err=%q", cmd, model.err)
	}
}

func TestPerGroupTestURL(t *testing.T) {
	model, application := fakeModel(t)
	model.page = PageProxies
	model.menuFocus = false
	model.applyProxies(proxyData(t, map[string]string{
		"Auto": `{"name":"Auto","type":"URLTest","now":"hk","test-url":"https://group.example/204","all":["hk","jp"]}`,
	}, map[string]string{
		"hk": `{"name":"hk","type":"Shadowsocks"}`,
		"jp": `{"name":"jp","type":"Vmess"}`,
	}))
	model.groupIndex = 0
	model.nodeIndex = 0
	updated, cmd := model.handleProxiesKey("t")
	model = updated.(*Model)
	cmd()
	if len(application.delayURLs) != 1 || application.delayURLs[0] != "https://group.example/204" {
		t.Fatalf("single delay URLs = %v", application.delayURLs)
	}
	updated, cmd = model.handleProxiesKey("T")
	model = updated.(*Model)
	cmd()
	if len(application.delayURLs) != 3 {
		t.Fatalf("group delay URLs = %v", application.delayURLs)
	}
	for _, url := range application.delayURLs[1:] {
		if url != "https://group.example/204" {
			t.Fatalf("group delay URL = %q", url)
		}
	}

	model.applyProxies(proxyData(t, map[string]string{
		"Auto": `{"name":"Auto","type":"URLTest","now":"hk","all":["hk"]}`,
	}, map[string]string{"hk": `{"name":"hk","type":"Shadowsocks"}`}))
	model.groupIndex = 0
	model.nodeIndex = 0
	_, cmd = model.handleProxiesKey("t")
	cmd()
	if last := application.delayURLs[len(application.delayURLs)-1]; last != "" {
		t.Fatalf("missing group URL was replaced in the TUI: %q", last)
	}
}

func TestTrafficHistoryAndSparkline(t *testing.T) {
	model, _ := fakeModel(t)
	for index := 0; index < 40; index++ {
		model.appendTrafficSample(coreclient.Traffic{Up: int64(index * 10), Down: int64(index * 20)})
	}
	if len(model.trafficHistory) != maxTrafficSamples {
		t.Fatalf("history length = %d", len(model.trafficHistory))
	}
	upPeak, downPeak := model.trafficPeak()
	if upPeak != 390 || downPeak != 780 {
		t.Fatalf("peak = %d/%d", upPeak, downPeak)
	}
	line := sparkline(model.trafficSeries(true), 10)
	if len([]rune(line)) != 10 {
		t.Fatalf("sparkline = %q", line)
	}
	for _, char := range line {
		if !strings.ContainsRune(sparkLevels, char) {
			t.Fatalf("sparkline character %q is not in the level set", char)
		}
	}
	if sparkline([]int64{0, 0}, 4) != "    " {
		t.Fatalf("zero sparkline = %q", sparkline([]int64{0, 0}, 4))
	}
	model.page = PageDashboard
	model.traffic = coreclient.Traffic{Up: 100, Down: 200}
	view := model.View()
	for _, want := range []string{"PEAK", "UP", "DOWN"} {
		if !strings.Contains(view, want) {
			t.Fatalf("dashboard missing %q:\n%s", want, view)
		}
	}
}

func TestMemoryDetailsAndRelease(t *testing.T) {
	model, application := fakeModel(t)
	application.memoryBefore = coreclient.MemoryStats{Rss: 1000, HeapInuse: 600, HeapIdle: 200, StackInuse: 100, RuntimeOther: 100}
	application.memoryAfter = coreclient.MemoryStats{Rss: 400, HeapInuse: 300, HeapIdle: 50, StackInuse: 25, RuntimeOther: 25}
	model.page = PageDashboard
	model.menuFocus = false
	model.dashIndex = dashMemory
	model.memoryStats = application.memoryBefore
	updated, _ := model.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	model = updated.(*Model)
	if !model.memoryMode {
		t.Fatal("memory details did not open")
	}
	view := model.View()
	for _, want := range []string{"Memory details", "Heap in use", "600 B", "Runtime other"} {
		if !strings.Contains(view, want) {
			t.Fatalf("memory view missing %q:\n%s", want, view)
		}
	}
	updated, cmd := model.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	model = updated.(*Model)
	if cmd == nil {
		t.Fatal("release returned no command")
	}
	updated, _ = model.Update(cmd())
	model = updated.(*Model)
	if application.gcCalls != 1 {
		t.Fatalf("GC calls = %d", application.gcCalls)
	}
	if model.memoryFreed != 600 || model.memoryStats.Rss != 400 {
		t.Fatalf("freed=%d stats=%+v", model.memoryFreed, model.memoryStats)
	}
	if !strings.Contains(model.View(), "released 600 B") {
		t.Fatalf("release feedback missing:\n%s", model.View())
	}
}

func TestIPPageQualityMaskAndServices(t *testing.T) {
	model, application := fakeModel(t)
	application.quality = &ipquality.Quality{
		IP: "203.0.113.1", Source: "ident.me", Type: ipquality.TypeHosting,
		Organization: "Example Host", ASN: 64500, IsProxy: true,
	}
	model.page = PageIP
	model.menuFocus = false
	model.ipResult = &core.OutboundIpResult{
		Url: "https://ipinfo.io/json", Body: `{"ip":"203.0.113.1","country":"US"}`,
		Delay: 42, Chains: []string{"node"},
	}
	updated, cmd := model.Update(ipResultMsg{result: model.ipResult})
	model = updated.(*Model)
	if cmd == nil {
		t.Fatal("quality lookup was not started")
	}
	updated, _ = model.Update(cmd())
	model = updated.(*Model)
	view := model.View()
	for _, want := range []string{"203.0.113.1", "US", "hosting", "normal", "Example Host", "AS64500", "42 ms", "ident.me"} {
		if !strings.Contains(view, want) {
			t.Fatalf("IP view missing %q:\n%s", want, view)
		}
	}
	if application.qualityIP != "203.0.113.1" {
		t.Fatalf("quality ip = %q", application.qualityIP)
	}

	if err := application.ModifySettings(func(settings app.Settings) app.Settings {
		settings.HideIP = true
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	updated, _ = model.Update(refreshMsg{settings: application.GetSettings(), running: false})
	model = updated.(*Model)
	if strings.Contains(model.View(), "203.0.113.1") || !strings.Contains(model.View(), "*****") {
		t.Fatalf("hide IP failed:\n%s", model.View())
	}
	model.ipInfo = nil
	model.ipResult = &core.OutboundIpResult{Url: "raw", Body: "203.0.113.9 not-json"}
	if strings.Contains(model.View(), "203.0.113.9") {
		t.Fatalf("hide IP leaked the raw body:\n%s", model.View())
	}

	model.settings.HideIP = false
	model.settings.ServiceOrder = []string{"netflix", "google"}
	model.settings.DisabledServices = nil
	for _, target := range app.ServiceTargets {
		if target.ID != "netflix" && target.ID != "google" {
			model.settings.DisabledServices = append(model.settings.DisabledServices, target.ID)
		}
	}
	updated, cmd = model.handleIPKey("c")
	model = updated.(*Model)
	if cmd == nil {
		t.Fatal("service check returned no command")
	}
	updated, cmd = model.Update(cmd())
	model = updated.(*Model)
	if got := application.serviceNames; len(got) != 1 || strings.Join(got[0], ",") != "netflix,google" {
		t.Fatalf("service names = %v", got)
	}
	if cmd == nil {
		t.Fatal("service node resolution was not started")
	}
	application.outbound = &core.OutboundIpResult{
		Url: "https://ipinfo.io/json", Body: `{"ip":"198.51.100.7","country":"JP"}`, Chains: []string{"node"},
	}
	updated, _ = model.Update(cmd())
	model = updated.(*Model)
	if len(model.ipServices) != 2 || model.ipServices[0].Name != "netflix" {
		t.Fatalf("services = %+v", model.ipServices)
	}
	if info := model.serviceInfos["node"]; info == nil || info.IP != "198.51.100.7" {
		t.Fatalf("service info = %+v", info)
	}
	view = model.View()
	if !strings.Contains(view, "198.51.100.7") || !strings.Contains(view, "chain") {
		t.Fatalf("service route missing:\n%s", view)
	}

	model.ipIndex = 1
	updated, cmd = model.handleIPKey("t")
	model = updated.(*Model)
	if cmd == nil {
		t.Fatal("retry returned no command")
	}
	updated, _ = model.Update(cmd())
	model = updated.(*Model)
	if got := application.serviceNames[len(application.serviceNames)-1]; len(got) != 1 || got[0] != "google" {
		t.Fatalf("retry names = %v", got)
	}
}

func TestServiceManageOrderAndDisable(t *testing.T) {
	model, _ := fakeModel(t)
	model.settings.ServiceOrder = []string{"google", "netflix"}
	model.settings.DisabledServices = nil
	model.startServiceManage()
	if model.serviceManageOrder[0] != "google" || model.serviceManageOrder[1] != "netflix" {
		t.Fatalf("manage order = %v", model.serviceManageOrder)
	}
	model.serviceManageIndex = 0
	model.handleServiceManageKey(" ")
	if !model.serviceManageDisabled["google"] {
		t.Fatal("space did not disable google")
	}
	model.handleServiceManageKey("J")
	if model.serviceManageOrder[1] != "google" || model.serviceManageIndex != 1 {
		t.Fatalf("move = %v index=%d", model.serviceManageOrder, model.serviceManageIndex)
	}
	updated, cmd := model.handleServiceManageKey("esc")
	model = updated.(*Model)
	if model.serviceManage || cmd == nil {
		t.Fatalf("esc did not save: mode=%v cmd=%v", model.serviceManage, cmd)
	}
	cmd()
	settings := model.app.GetSettings()
	if settings.ServiceOrder[0] != "netflix" || settings.ServiceOrder[1] != "google" {
		t.Fatalf("saved order = %v", settings.ServiceOrder)
	}
	if len(settings.DisabledServices) != 1 || settings.DisabledServices[0] != "google" {
		t.Fatalf("saved disabled = %v", settings.DisabledServices)
	}
}

func TestDashboardOutboundRow(t *testing.T) {
	model, _ := fakeModel(t)
	model.page = PageDashboard
	model.outboundInfo = &ipquality.Info{IP: "203.0.113.1", CountryCode: "US"}
	view := model.View()
	if !strings.Contains(view, "OUTBOUND") || !strings.Contains(view, "203.0.113.1 (US)") {
		t.Fatalf("dashboard outbound missing:\n%s", view)
	}
	model.settings.HideIP = true
	if strings.Contains(model.View(), "203.0.113.1") || !strings.Contains(model.View(), "***** (US)") {
		t.Fatalf("dashboard hide IP failed:\n%s", model.View())
	}
}
