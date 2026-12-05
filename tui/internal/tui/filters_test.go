package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/chen08209/flclash-tui/internal/app"
)

func filterKey(value string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(value)}
}

func openFiltersManage(t *testing.T, model *Model) *Model {
	t.Helper()
	for index, row := range model.settingRows() {
		if row.key == "filters" {
			model.settingIndex = index
			model.activateSetting(1)
			if !model.filtersManage {
				t.Fatal("filters row did not open the manager")
			}
			return model
		}
	}
	t.Fatal("settings rows have no filters entry")
	return model
}

func TestFiltersManageOpensFromSettingsAndProxies(t *testing.T) {
	model, _ := fakeModel(t)
	model.page = PageSettings
	model.menuFocus = false
	openFiltersManage(t, model)
	if model.page != PageSettings {
		t.Fatalf("page = %v", model.page)
	}
	model.closeFiltersManage()

	model.page = PageProxies
	model.menuFocus = false
	updated, _ := model.Update(filterKey("F"))
	if !updated.(*Model).filtersManage {
		t.Fatal("F on Proxies did not open the filter manager")
	}
}

func TestFiltersEditorAddsPreset(t *testing.T) {
	model, application := fakeModel(t)
	model.settings = application.GetSettings()
	openFiltersManage(t, model)
	before := len(model.settings.Filters)

	updated, cmd := model.Update(filterKey("a"))
	if cmd == nil {
		t.Fatal("add did not request input blink")
	}
	next := updated.(*Model)
	if next.filterEditor != filterEditorAdd || next.filterFocus != 0 {
		t.Fatalf("editor = %d, focus = %d", next.filterEditor, next.filterFocus)
	}
	next.filterLabelInput.SetValue("Test HK")
	next.filterRegexInput.SetValue(`(?i)hk`)

	updated, cmd = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next = updated.(*Model)
	if cmd == nil {
		t.Fatal("save did not return a command")
	}
	saved, ok := cmd().(filtersSavedMsg)
	if !ok {
		t.Fatal("save command returned another message")
	}
	if saved.err != nil {
		t.Fatalf("save error: %v", saved.err)
	}
	updated, _ = next.Update(saved)
	next = updated.(*Model)
	if next.filterEditor != filterEditorNone {
		t.Fatal("editor stayed open after a successful save")
	}
	if len(next.settings.Filters) != before+1 {
		t.Fatalf("filters = %d, want %d", len(next.settings.Filters), before+1)
	}
	if next.settings.Filters[before].Label != "Test HK" || next.settings.Filters[before].Regex != `(?i)hk` {
		t.Fatalf("added filter = %+v", next.settings.Filters[before])
	}
	if persisted := application.GetSettings().Filters; len(persisted) != before+1 {
		t.Fatalf("persisted filters = %d", len(persisted))
	}
}

func TestFiltersEditorKeepsInvalidRegexOpen(t *testing.T) {
	model, application := fakeModel(t)
	model.settings = application.GetSettings()
	openFiltersManage(t, model)
	before := len(model.settings.Filters)

	updated, _ := model.Update(filterKey("a"))
	next := updated.(*Model)
	next.filterLabelInput.SetValue("Broken")
	next.filterRegexInput.SetValue("(abc")
	updated, cmd := next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next = updated.(*Model)
	if cmd == nil {
		t.Fatal("save did not return a command")
	}
	saved := cmd().(filtersSavedMsg)
	if saved.err == nil || !strings.Contains(saved.err.Error(), "invalid regex") {
		t.Fatalf("save error = %v", saved.err)
	}
	updated, _ = next.Update(saved)
	next = updated.(*Model)
	if next.filterEditor != filterEditorAdd {
		t.Fatal("invalid regex closed the editor")
	}
	if !strings.Contains(next.filterError, "invalid regex") || !strings.Contains(next.filterError, "Broken") {
		t.Fatalf("editor error = %q", next.filterError)
	}
	if len(next.settings.Filters) != before || len(application.GetSettings().Filters) != before {
		t.Fatal("invalid regex changed the preset list")
	}
}

func TestFiltersEditorFieldSwitchAndCancel(t *testing.T) {
	model, _ := fakeModel(t)
	openFiltersManage(t, model)
	updated, _ := model.Update(filterKey("a"))
	next := updated.(*Model)
	if next.filterFocus != 0 {
		t.Fatalf("initial focus = %d", next.filterFocus)
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyTab})
	next = updated.(*Model)
	if next.filterFocus != 1 || !next.filterRegexInput.Focused() {
		t.Fatal("tab did not focus the regex field")
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	next = updated.(*Model)
	if next.filterFocus != 0 || !next.filterLabelInput.Focused() {
		t.Fatal("shift+tab did not focus the label field")
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEsc})
	next = updated.(*Model)
	if next.filterEditor != filterEditorNone || next.filterLabelInput.Focused() {
		t.Fatal("esc did not close the editor")
	}
}

func TestFiltersReorderAndDelete(t *testing.T) {
	model, application := fakeModel(t)
	model.settings.Filters = []app.Filter{
		{Label: "A", Regex: "a"},
		{Label: "B", Regex: "b"},
		{Label: "C", Regex: "c"},
	}
	openFiltersManage(t, model)
	model.filterIndex = 0

	updated, cmd := model.Update(filterKey("J"))
	next := updated.(*Model)
	if cmd == nil {
		t.Fatal("move did not return a command")
	}
	saved := cmd().(filtersSavedMsg)
	if saved.err != nil {
		t.Fatalf("move error: %v", saved.err)
	}
	updated, _ = next.Update(saved)
	next = updated.(*Model)
	if got := filterLabels(next.settings.Filters); got != "B,A,C" {
		t.Fatalf("order after J = %s", got)
	}
	if next.filterIndex != 1 {
		t.Fatalf("index after move = %d", next.filterIndex)
	}
	if got := filterLabels(application.GetSettings().Filters); got != "B,A,C" {
		t.Fatalf("persisted order = %s", got)
	}

	next.filterIndex = 0
	updated, _ = next.Update(filterKey("d"))
	next = updated.(*Model)
	if next.filterConfirm != 0 {
		t.Fatalf("confirm = %d", next.filterConfirm)
	}
	updated, cmd = next.Update(filterKey("y"))
	next = updated.(*Model)
	if cmd == nil {
		t.Fatal("delete did not return a command")
	}
	saved = cmd().(filtersSavedMsg)
	if saved.err != nil {
		t.Fatalf("delete error: %v", saved.err)
	}
	updated, _ = next.Update(saved)
	next = updated.(*Model)
	if got := filterLabels(next.settings.Filters); got != "A,C" {
		t.Fatalf("order after delete = %s", got)
	}
	if next.filterConfirm != -1 {
		t.Fatal("confirmation stayed open")
	}
}

func TestFilterPresetInsertsIntoProxyFilter(t *testing.T) {
	model, application := fakeModel(t)
	model.settings = application.GetSettings()
	model.settings.Filters = []app.Filter{{Label: "Hong Kong", Regex: `(?i)^hk`}}
	model.applyProxies(proxyData(t, map[string]string{
		"HK": `{"name":"HK","type":"Selector","now":"hk","all":["hk"]}`,
		"JP": `{"name":"JP","type":"Selector","now":"jp","all":["jp"]}`,
	}, map[string]string{
		"hk": `{"name":"hk","type":"Shadowsocks"}`,
		"jp": `{"name":"jp","type":"Shadowsocks"}`,
	}))
	openFiltersManage(t, model)

	updated, cmd := model.Update(filterKey("i"))
	next := updated.(*Model)
	if cmd != nil {
		t.Fatal("insert unexpectedly requested input blink")
	}
	if next.filtersManage {
		t.Fatal("insert left the filter manager open")
	}
	if next.page != PageProxies || next.proxySearch {
		t.Fatalf("page = %v, search = %v", next.page, next.proxySearch)
	}
	if next.proxySearchBox.Value() != `(?i)^hk` || next.proxyQuery != `(?i)^hk` {
		t.Fatalf("proxy filter = %q / %q", next.proxySearchBox.Value(), next.proxyQuery)
	}
	if next.proxyFilterMatch == nil || next.proxyFilterPreset != "Hong Kong" {
		t.Fatalf("preset matcher = %v / %q", next.proxyFilterMatch != nil, next.proxyFilterPreset)
	}
	if len(next.groups) != 1 || next.groups[0].Name != "HK" {
		t.Fatalf("groups = %+v", next.groups)
	}
}

func TestProxySearchEditingClearsPreset(t *testing.T) {
	model, application := fakeModel(t)
	model.settings = application.GetSettings()
	model.settings.Filters = []app.Filter{{Label: "Hong Kong", Regex: `(?i)^hk`}}
	openFiltersManage(t, model)
	updated, _ := model.Update(filterKey("i"))
	next := updated.(*Model)
	if next.proxyFilterMatch == nil {
		t.Fatal("preset matcher was not installed")
	}

	updated, _ = next.Update(filterKey("/"))
	next = updated.(*Model)
	if !next.proxySearch || next.proxyFilterMatch == nil {
		t.Fatal("opening the search before editing dropped the preset")
	}
	updated, _ = next.Update(filterKey("x"))
	next = updated.(*Model)
	if next.proxyFilterMatch != nil || next.proxyFilterPreset != "" {
		t.Fatal("editing the search kept the preset matcher")
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEsc})
	next = updated.(*Model)
	if next.proxyQuery != "" || next.proxyFilterMatch != nil {
		t.Fatal("esc did not clear the proxy filter")
	}
}

func filterLabels(filters []app.Filter) string {
	labels := make([]string, len(filters))
	for index, filter := range filters {
		labels[index] = filter.Label
	}
	return strings.Join(labels, ",")
}
