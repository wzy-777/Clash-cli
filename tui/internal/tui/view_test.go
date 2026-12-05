package tui

import (
	"encoding/json"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/chen08209/flclash-tui/internal/app"
	"github.com/chen08209/flclash-tui/internal/coreclient"
	"github.com/chen08209/flclash-tui/internal/i18n"
)

func testModel(t *testing.T) *Model {
	t.Helper()
	application, err := app.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return New(application)
}

func TestPageSwitchAndProxyView(t *testing.T) {
	model := testModel(t)
	model.page = PageProxies
	model.applyProxies(coreclient.ProxiesData{
		All: []string{"Smoke"},
		Proxies: map[string]json.RawMessage{
			"Smoke":  json.RawMessage(`{"name":"Smoke","type":"Selector","now":"DIRECT","all":["DIRECT"]}`),
			"DIRECT": json.RawMessage(`{"name":"DIRECT","type":"Direct"}`),
		},
	})
	view := model.View()
	for _, want := range []string{"FlClash TUI", "Groups", "Smoke", "DIRECT"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view does not contain %q:\n%s", want, view)
		}
	}

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3")})
	if updated.(*Model).page != PageConnections {
		t.Fatalf("page = %v, want connections", updated.(*Model).page)
	}
	updated, _ = model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("6")})
	if updated.(*Model).page != PageSettings {
		t.Fatalf("page = %v, want settings", updated.(*Model).page)
	}
}

func TestSettingsViewAndCycle(t *testing.T) {
	model := testModel(t)
	model.page = PageSettings
	view := model.View()
	for _, want := range []string{"Settings", "Mixed port", "HTTP port", "Authentication", "Controller address", "Bypass private route"} {
		if !strings.Contains(view, want) {
			t.Fatalf("settings view missing %q:\n%s", want, view)
		}
	}
	model.settingIndex = len(model.settingRows()) - 1
	view = model.View()
	for _, want := range []string{"Language", "Auto update", "Update interval"} {
		if !strings.Contains(view, want) {
			t.Fatalf("settings view missing %q at the end:\n%s", want, view)
		}
	}
	if got := cycleValue([]string{"rule", "global", "direct"}, "rule", 1); got != "global" {
		t.Fatalf("cycle forward = %q, want global", got)
	}
	if got := cycleValue([]string{"rule", "global", "direct"}, "rule", -1); got != "direct" {
		t.Fatalf("cycle backward = %q, want direct", got)
	}
	model.settingIndex = settingRowIndex(t, model, "only-statistics-proxy")
	view = model.View()
	for _, want := range []string{"Find process", "Close connections", "Only statistics"} {
		if !strings.Contains(view, want) {
			t.Fatalf("settings view missing %q:\n%s", want, view)
		}
	}
}

func settingRowIndex(t *testing.T, model *Model, key string) int {
	t.Helper()
	for index, row := range model.settingRows() {
		if row.key == key {
			return index
		}
	}
	t.Fatalf("setting row %q not found", key)
	return -1
}

func TestSettingConnectionRowsChangeValues(t *testing.T) {
	model := testModel(t)
	model.page = PageSettings
	model.menuFocus = false
	for _, testCase := range []struct {
		key  string
		want func(app.Settings) bool
	}{
		{"find-process-mode", func(settings app.Settings) bool { return settings.FindProcessMode == "strict" }},
		{"close-connections-on-change", func(settings app.Settings) bool { return !settings.CloseConnectionsOnChange }},
		{"only-statistics-proxy", func(settings app.Settings) bool { return settings.OnlyStatisticsProxy }},
	} {
		model.settingIndex = settingRowIndex(t, model, testCase.key)
		updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
		next := updated.(*Model)
		if cmd == nil {
			t.Fatalf("row %q returned no command", testCase.key)
		}
		updated, _ = next.Update(cmd())
		next = updated.(*Model)
		if !testCase.want(next.settings) {
			t.Fatalf("row %q did not change the setting: %+v", testCase.key, next.settings)
		}
		model = next
	}
}

func TestProfilesViewShowsSubscriptionUsage(t *testing.T) {
	model := testModel(t)
	model.profiles = []app.Profile{{
		Name:     "demo",
		URL:      "https://example.com/sub",
		Upload:   1024,
		Download: 1024,
		Total:    4096,
	}}
	model.page = PageProfiles
	view := model.View()
	if !strings.Contains(view, "2.0 KB/4.0 KB") {
		t.Fatalf("profiles view missing usage:\n%s", view)
	}
}

func TestViewsDoNotPanic(t *testing.T) {
	model := testModel(t)
	for _, page := range []Page{PageDashboard, PageProxies, PageConnections, PageLogs, PageProfiles, PageSettings, PageDNS, PageRules} {
		model.page = page
		if view := model.View(); view == "" {
			t.Fatalf("page %v rendered nothing", page)
		}
	}
	model.help = true
	if view := model.View(); !strings.Contains(view, "Navigation") {
		t.Fatalf("help view missing navigation:\n%s", view)
	}
	model.help = false
	model.importMode = true
	if view := model.View(); !strings.Contains(view, "Import profile") {
		t.Fatalf("import view missing title:\n%s", view)
	}
}

func TestMenuFocusNavigation(t *testing.T) {
	model := testModel(t)
	if !model.menuFocus || model.page != PageProfiles {
		t.Fatalf("fresh model = page %v, menu focus %v", model.page, model.menuFocus)
	}
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyDown})
	next := updated.(*Model)
	if next.page != PageSettings || !next.menuFocus {
		t.Fatalf("down = page %v, menu focus %v", next.page, next.menuFocus)
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyUp})
	next = updated.(*Model)
	if next.page != PageProfiles {
		t.Fatalf("up = page %v", next.page)
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next = updated.(*Model)
	if next.menuFocus {
		t.Fatal("enter did not focus the page")
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyUp})
	next = updated.(*Model)
	if next.page != PageProfiles {
		t.Fatalf("content up changed page to %v", next.page)
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if next = updated.(*Model); !next.menuFocus {
		t.Fatal("esc did not return to the menu")
	}
	view := next.View()
	for _, want := range []string{"Dash", "Proxies", "Settings"} {
		if !strings.Contains(view, want) {
			t.Fatalf("menu is missing %q:\n%s", want, view)
		}
	}
}

func TestEditorCommand(t *testing.T) {
	t.Setenv("VISUAL", "true")
	command, err := editorCommand("/tmp/profile.yaml")
	if err != nil || command == nil {
		t.Fatalf("editorCommand returned %v, %v", command, err)
	}
	t.Setenv("VISUAL", "definitely-not-an-editor")
	if _, err := editorCommand("/tmp/profile.yaml"); err == nil {
		t.Fatal("missing editor accepted")
	}
}

func TestDashboardRowActions(t *testing.T) {
	model := testModel(t)
	model.page = PageDashboard
	model.menuFocus = true
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyRight})
	next := updated.(*Model)
	if next.menuFocus || next.page != PageDashboard {
		t.Fatalf("right = page %v menu focus %v, want the overview rows", next.page, next.menuFocus)
	}
	if next.dashIndex != dashStatus {
		t.Fatalf("dash index = %d, want %d", next.dashIndex, dashStatus)
	}

	updated, cmd := next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next = updated.(*Model)
	if cmd == nil {
		t.Fatal("enter on STATUS returned no command")
	}
	updated, _ = next.Update(cmd())
	next = updated.(*Model)
	if next.err == "" {
		t.Fatal("starting without a profile did not report an error")
	}

	next.dashIndex = dashMode
	updated, cmd = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next = updated.(*Model)
	if cmd == nil {
		t.Fatal("enter on MODE returned no command")
	}
	updated, _ = next.Update(cmd())
	next = updated.(*Model)
	if next.settings.Mode != "global" {
		t.Fatalf("mode = %q, want global", next.settings.Mode)
	}

	next.dashIndex = dashLog
	updated, cmd = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next = updated.(*Model)
	if cmd == nil {
		t.Fatal("enter on LOG returned no command")
	}
	updated, _ = next.Update(cmd())
	next = updated.(*Model)
	if next.settings.LogLevel != "warning" {
		t.Fatalf("log level = %q, want warning", next.settings.LogLevel)
	}

	next.dashIndex = dashSystem
	updated, cmd = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next = updated.(*Model)
	if cmd == nil {
		t.Fatal("enter on SYSTEM returned no command")
	}
	updated, _ = next.Update(cmd())
	next = updated.(*Model)
	if !next.settings.SystemProxy {
		t.Fatal("enter on SYSTEM did not enable the system proxy")
	}

	next.dashIndex = dashTraffic
	updated, cmd = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		t.Fatal("enter on an informational row returned a command")
	}
	next = updated.(*Model)

	next.dashIndex = dashProfile
	updated, cmd = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		t.Fatal("enter on PROFILE without profiles returned a command")
	}
	next = updated.(*Model)

	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyLeft})
	next = updated.(*Model)
	if !next.menuFocus {
		t.Fatal("left did not return to the menu")
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyDown})
	next = updated.(*Model)
	if next.page != PageProxies || !next.menuFocus {
		t.Fatalf("down on the menu = page %v menu focus %v", next.page, next.menuFocus)
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("1")})
	next = updated.(*Model)
	if next.page != PageDashboard || !next.menuFocus {
		t.Fatalf("1 = page %v menu focus %v", next.page, next.menuFocus)
	}
}

func TestProxiesLevelsUseLeftRight(t *testing.T) {
	model := testModel(t)
	model.page = PageProxies
	model.menuFocus = false
	model.applyProxies(coreclient.ProxiesData{
		All: []string{"Auto", "Manual"},
		Proxies: map[string]json.RawMessage{
			"Auto":   json.RawMessage(`{"name":"Auto","type":"URLTest","now":"DIRECT","all":["DIRECT","R1"]}`),
			"Manual": json.RawMessage(`{"name":"Manual","type":"Selector","now":"DIRECT","all":["DIRECT"]}`),
			"DIRECT": json.RawMessage(`{"name":"DIRECT","type":"Direct"}`),
			"R1":     json.RawMessage(`{"name":"R1","type":"Shadowsocks"}`),
		},
	})
	if model.proxyPane != proxyPaneNodes {
		t.Fatalf("default pane = %v, want nodes", model.proxyPane)
	}
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyDown})
	next := updated.(*Model)
	if next.nodeIndex != 1 {
		t.Fatalf("down in nodes = %d, want 1", next.nodeIndex)
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyLeft})
	next = updated.(*Model)
	if next.proxyPane != proxyPaneGroups {
		t.Fatalf("left pane = %v, want groups", next.proxyPane)
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyDown})
	next = updated.(*Model)
	if next.groupIndex != 1 || next.nodeIndex != 0 {
		t.Fatalf("down in groups = group %d node %d, want 1/0", next.groupIndex, next.nodeIndex)
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyUp})
	next = updated.(*Model)
	if next.groupIndex != 0 {
		t.Fatalf("up in groups = %d, want 0", next.groupIndex)
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyRight})
	next = updated.(*Model)
	if next.proxyPane != proxyPaneNodes {
		t.Fatalf("right pane = %v, want nodes", next.proxyPane)
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyLeft})
	next = updated.(*Model)
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next = updated.(*Model)
	if next.proxyPane != proxyPaneNodes {
		t.Fatalf("enter on groups pane = %v, want nodes", next.proxyPane)
	}
	if view := next.View(); !strings.Contains(view, "Groups") || !strings.Contains(view, "Auto") {
		t.Fatalf("proxies view missing level content:\n%s", view)
	}
}

func TestProxiesLeftReturnsToMenu(t *testing.T) {
	model := testModel(t)
	model.page = PageProxies
	model.menuFocus = false
	model.proxyPane = proxyPaneNodes
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyLeft})
	next := updated.(*Model)
	if next.proxyPane != proxyPaneGroups || next.menuFocus {
		t.Fatalf("left = pane %v, menu focus %v", next.proxyPane, next.menuFocus)
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyLeft})
	next = updated.(*Model)
	if !next.menuFocus {
		t.Fatal("left on the groups level did not focus the menu")
	}
}

func TestLeftReturnsToMenuOnListPages(t *testing.T) {
	for _, page := range []Page{PageDashboard, PageConnections, PageLogs, PageProfiles, PageDNS, PageRules, PageIP} {
		model := testModel(t)
		model.page = page
		model.menuFocus = false
		updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyLeft})
		if !updated.(*Model).menuFocus {
			t.Fatalf("left on page %v did not focus the menu", page)
		}
	}
	model := testModel(t)
	model.page = PageSettings
	model.menuFocus = false
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyLeft})
	if updated.(*Model).menuFocus {
		t.Fatal("left on Settings left the page; it should adjust the value")
	}
}

func TestListFirstLastKeys(t *testing.T) {
	model := testModel(t)
	model.page = PageProfiles
	model.menuFocus = false
	model.profiles = []app.Profile{{Name: "a"}, {Name: "b"}, {Name: "c"}}
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("G")})
	if got := updated.(*Model).profileIndex; got != 2 {
		t.Fatalf("G on profiles = %d, want 2", got)
	}
	updated, _ = updated.(*Model).Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("g")})
	if got := updated.(*Model).profileIndex; got != 0 {
		t.Fatalf("g on profiles = %d, want 0", got)
	}
	model.page = PageSettings
	model.menuFocus = false
	updated, _ = model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("G")})
	wantLast := len(updated.(*Model).settingRows()) - 1
	if got := updated.(*Model).settingIndex; got != wantLast {
		t.Fatalf("G on settings = %d, want %d", got, wantLast)
	}
	updated, _ = updated.(*Model).Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("g")})
	if got := updated.(*Model).settingIndex; got != 0 {
		t.Fatalf("g on settings = %d, want 0", got)
	}
}

func TestQuitKeys(t *testing.T) {
	for _, msg := range []tea.KeyMsg{
		{Type: tea.KeyRunes, Runes: []rune("q")},
		{Type: tea.KeyRunes, Runes: []rune("Q")},
		{Type: tea.KeyCtrlC},
		{Type: tea.KeyCtrlD},
	} {
		_, cmd := testModel(t).Update(msg)
		if cmd == nil {
			t.Fatalf("%q did not return a command", msg)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatalf("%q did not quit", msg)
		}
	}
}

func TestChineseRendering(t *testing.T) {
	model := testModel(t)
	model.language = i18n.Chinese
	model.page = PageSettings
	view := model.View()
	for _, want := range []string{"设置", "混合端口", "日志级别", "允许局域网", "TUN 栈"} {
		if !strings.Contains(view, want) {
			t.Fatalf("Chinese view is missing %q:\n%s", want, view)
		}
	}
	model.settingIndex = len(model.settingRows()) - 1
	if view := model.View(); !strings.Contains(view, "语言") {
		t.Fatalf("Chinese view is missing %q:\n%s", "语言", view)
	}
}
