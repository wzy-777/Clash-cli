package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/dlclark/regexp2"

	"github.com/wzy-777/Clash-cli/tui/internal/app"
)

const (
	filterEditorNone = iota
	filterEditorAdd
	filterEditorEdit
)

type filtersSavedMsg struct {
	settings    app.Settings
	note        string
	err         error
	closeEditor bool
	index       int
}

func (m *Model) startFiltersManage() {
	m.filtersManage = true
	m.filterIndex = 0
	m.filterEditor = filterEditorNone
	m.filterEditIndex = 0
	m.filterFocus = 0
	m.filterConfirm = -1
	m.filterError = ""
	m.filterLabelInput.Blur()
	m.filterRegexInput.Blur()
}

func (m *Model) closeFiltersManage() {
	m.filtersManage = false
	m.filterEditor = filterEditorNone
	m.filterConfirm = -1
	m.filterError = ""
	m.filterLabelInput.Blur()
	m.filterRegexInput.Blur()
}

func (m *Model) selectedFilter() (app.Filter, bool) {
	filters := m.settings.Filters
	if m.filterIndex < 0 || m.filterIndex >= len(filters) {
		return app.Filter{}, false
	}
	return filters[m.filterIndex], true
}

func (m *Model) clampFilterIndex() {
	if m.filterIndex >= len(m.settings.Filters) {
		m.filterIndex = max(0, len(m.settings.Filters)-1)
	}
	if m.filterIndex < 0 {
		m.filterIndex = 0
	}
}

func (m *Model) handleFiltersKey(msg tea.KeyMsg, key string) (tea.Model, tea.Cmd) {
	if m.filterEditor != filterEditorNone {
		return m.handleFilterEditorKey(msg, key)
	}
	if m.filterConfirm >= 0 {
		index := m.filterConfirm
		switch key {
		case "y":
			m.filterConfirm = -1
			updated, err := app.RemoveFilter(m.settings.Filters, index)
			if err != nil {
				m.filterError = err.Error()
				return m, nil
			}
			m.busy = "saving filters"
			return m, m.saveFiltersCmd(updated, "deleted filter preset", false, min(index, len(updated)-1))
		case "n", "esc":
			m.filterConfirm = -1
		}
		return m, nil
	}
	switch key {
	case "ctrl+c", "ctrl+d":
		return m, tea.Quit
	case "esc", "q":
		m.closeFiltersManage()
	case "up", "k":
		if m.filterIndex > 0 {
			m.filterIndex--
		}
	case "down", "j":
		if m.filterIndex < len(m.settings.Filters)-1 {
			m.filterIndex++
		}
	case "g":
		m.filterIndex = 0
	case "G":
		m.filterIndex = max(0, len(m.settings.Filters)-1)
	case "a":
		return m, m.startFilterEditor(filterEditorAdd, -1)
	case "e", "enter":
		if _, ok := m.selectedFilter(); ok {
			return m, m.startFilterEditor(filterEditorEdit, m.filterIndex)
		}
	case "d":
		if _, ok := m.selectedFilter(); ok {
			m.filterConfirm = m.filterIndex
		}
	case "K", "shift+up":
		return m.moveSelectedFilter(-1)
	case "J", "shift+down":
		return m.moveSelectedFilter(1)
	case "i":
		if filter, ok := m.selectedFilter(); ok {
			return m.useFilterPreset(filter)
		}
	case "c":
		if filter, ok := m.selectedFilter(); ok {
			m.notice = "copied regex (OSC52): " + filter.Label
			m.noticeAt = time.Now()
			return m, copyToClipboardCmd(filter.Regex)
		}
	}
	return m, nil
}

func (m *Model) moveSelectedFilter(delta int) (tea.Model, tea.Cmd) {
	target := m.filterIndex + delta
	if target < 0 || target >= len(m.settings.Filters) {
		return m, nil
	}
	updated, err := app.MoveFilter(m.settings.Filters, m.filterIndex, target)
	if err != nil {
		m.filterError = err.Error()
		return m, nil
	}
	m.busy = "saving filters"
	return m, m.saveFiltersCmd(updated, "reordered filter presets", false, target)
}

func (m *Model) useFilterPreset(filter app.Filter) (tea.Model, tea.Cmd) {
	matcher, err := regexp2.Compile(filter.Regex, regexp2.None)
	if err != nil {
		m.filterError = "invalid regex: " + err.Error()
		return m, nil
	}
	m.closeFiltersManage()
	m.page = PageProxies
	m.menuFocus = false
	m.proxyPane = proxyPaneNodes
	m.proxySearch = false
	m.proxyQuery = filter.Regex
	m.proxyFilterPreset = filter.Label
	m.proxyFilterMatch = func(value string) bool {
		matched, _ := matcher.MatchString(value)
		return matched
	}
	m.proxySearchBox.SetValue(filter.Regex)
	m.proxySearchBox.CursorEnd()
	m.proxySearchBox.Blur()
	m.rebuildProxyGroups()
	m.notice = "inserted preset " + filter.Label + " into the proxy filter"
	m.noticeAt = time.Now()
	return m, nil
}

func (m *Model) startFilterEditor(mode, index int) tea.Cmd {
	if mode == filterEditorEdit && (index < 0 || index >= len(m.settings.Filters)) {
		return nil
	}
	m.filterEditor = mode
	m.filterEditIndex = index
	m.filterError = ""
	m.filterConfirm = -1
	switch mode {
	case filterEditorAdd:
		m.filterLabelInput.SetValue("")
		m.filterRegexInput.SetValue("")
	case filterEditorEdit:
		filter := m.settings.Filters[index]
		m.filterLabelInput.SetValue(filter.Label)
		m.filterRegexInput.SetValue(filter.Regex)
	}
	m.filterFocus = 0
	m.filterLabelInput.CursorEnd()
	m.filterRegexInput.CursorEnd()
	m.filterLabelInput.Focus()
	m.filterRegexInput.Blur()
	return textinput.Blink
}

func (m *Model) handleFilterEditorKey(msg tea.KeyMsg, key string) (tea.Model, tea.Cmd) {
	switch key {
	case "esc":
		m.filterEditor = filterEditorNone
		m.filterError = ""
		m.filterLabelInput.Blur()
		m.filterRegexInput.Blur()
		return m, nil
	case "tab":
		if m.filterFocus == 0 {
			m.filterFocus = 1
			m.filterLabelInput.Blur()
			m.filterRegexInput.Focus()
		} else {
			m.filterFocus = 0
			m.filterRegexInput.Blur()
			m.filterLabelInput.Focus()
		}
		return m, textinput.Blink
	case "shift+tab":
		if m.filterFocus == 0 {
			m.filterFocus = 1
			m.filterLabelInput.Blur()
			m.filterRegexInput.Focus()
		} else {
			m.filterFocus = 0
			m.filterRegexInput.Blur()
			m.filterLabelInput.Focus()
		}
		return m, textinput.Blink
	case "enter":
		label := strings.TrimSpace(m.filterLabelInput.Value())
		pattern := strings.TrimSpace(m.filterRegexInput.Value())
		if label == "" {
			m.filterFocus = 0
			m.filterLabelInput.Focus()
			m.filterRegexInput.Blur()
			m.filterError = m.tr("filter label is empty")
			return m, nil
		}
		if pattern == "" {
			m.filterFocus = 1
			m.filterLabelInput.Blur()
			m.filterRegexInput.Focus()
			m.filterError = m.tr("filter regex is empty")
			return m, nil
		}
		var updated []app.Filter
		var err error
		note := "added filter preset " + label
		index := len(m.settings.Filters)
		switch m.filterEditor {
		case filterEditorAdd:
			updated, err = app.AddFilter(m.settings.Filters, label, pattern)
		case filterEditorEdit:
			index = m.filterEditIndex
			updated, err = app.ReplaceFilter(m.settings.Filters, index, label, pattern)
			note = "updated filter preset " + label
		}
		if err != nil {
			m.filterError = err.Error()
			return m, nil
		}
		m.busy = "saving filters"
		return m, m.saveFiltersCmd(updated, note, true, index)
	}
	var cmd tea.Cmd
	if m.filterFocus == 0 {
		m.filterLabelInput, cmd = m.filterLabelInput.Update(msg)
	} else {
		m.filterRegexInput, cmd = m.filterRegexInput.Update(msg)
	}
	m.filterError = ""
	return m, cmd
}

func (m *Model) saveFiltersCmd(filters []app.Filter, note string, closeEditor bool, index int) tea.Cmd {
	document, err := app.EncodeFilters(filters)
	if err != nil {
		return func() tea.Msg { return filtersSavedMsg{err: err} }
	}
	return func() tea.Msg {
		settings, err := m.app.ModifySetting("filters", document)
		return filtersSavedMsg{settings: settings, note: note, err: err, closeEditor: closeEditor, index: index}
	}
}

func (m *Model) handleFiltersSaved(msg filtersSavedMsg) (tea.Model, tea.Cmd) {
	m.busy = ""
	if msg.err != nil {
		m.filterError = msg.err.Error()
		return m, nil
	}
	m.settings = msg.settings
	m.filterError = ""
	if msg.closeEditor {
		m.filterEditor = filterEditorNone
		m.filterLabelInput.Blur()
		m.filterRegexInput.Blur()
	}
	if msg.index >= 0 {
		m.filterIndex = msg.index
	}
	m.clampFilterIndex()
	m.notice = msg.note
	m.noticeAt = time.Now()
	return m, nil
}

func (m *Model) filtersHint() string {
	if m.filterEditor != filterEditorNone {
		return "tab switch field · enter save · esc cancel"
	}
	return "esc close · a add · e edit · d delete · J/K move · i use in proxy filter · c copy"
}

func (m *Model) renderFilters() string {
	if m.filterEditor != filterEditorNone {
		return m.renderFilterEditor()
	}
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr("Filters")))
	builder.WriteString("\n\n")
	filters := m.settings.Filters
	if len(filters) == 0 {
		builder.WriteString(dimStyle.Render("  " + m.tr("No filter presets. Press a to add one.")))
		builder.WriteString("\n")
	} else {
		indexWidth := max(2, len(fmt.Sprint(len(filters))))
		labelWidth := clamp(m.pageWidth()/3, 16, 30)
		regexWidth := max(8, m.pageWidth()-labelWidth-indexWidth-5)
		header := "  " + fitPad("#", indexWidth) + " " + fitPad(m.tr("Label"), labelWidth) + " " + m.tr("Regex")
		builder.WriteString(dimStyle.Render(fit(header, m.pageWidth())))
		builder.WriteString("\n")
		visible := max(1, m.bodyHeight()-5)
		start := 0
		if m.filterIndex >= visible {
			start = m.filterIndex - visible + 1
		}
		end := min(len(filters), start+visible)
		for index := start; index < end; index++ {
			filter := filters[index]
			line := "  " + fitPad(fmt.Sprint(index+1), indexWidth) + " " +
				fitPad(filter.Label, labelWidth) + " " + fitPad(filter.Regex, regexWidth)
			line = fit(line, m.pageWidth())
			if index == m.filterIndex {
				line = selectionStyle.Render(fitPad(line, m.pageWidth()))
			}
			builder.WriteString(line)
			builder.WriteString("\n")
		}
	}
	builder.WriteString("\n")
	builder.WriteString(dimStyle.Render(fmt.Sprintf("  %d %s", len(filters), m.tr("presets"))))
	if m.filterConfirm >= 0 && m.filterConfirm < len(filters) {
		builder.WriteString("\n")
		builder.WriteString(warnStyle.Render(fmt.Sprintf("  delete %q? y/n", filters[m.filterConfirm].Label)))
	}
	if m.filterError != "" {
		builder.WriteString("\n")
		builder.WriteString(errorStyle.Render("  " + m.filterError))
	}
	return builder.String()
}

func (m *Model) renderFilterEditor() string {
	title := "Add filter preset"
	if m.filterEditor == filterEditorEdit {
		title = "Edit filter preset"
	}
	labelMarker, regexMarker := "  ", "  "
	if m.filterFocus == 0 {
		labelMarker = "▸ "
	} else {
		regexMarker = "▸ "
	}
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr(title)))
	builder.WriteString("\n\n")
	builder.WriteString(labelMarker + m.tr("Label") + "\n")
	builder.WriteString("  " + m.filterLabelInput.View() + "\n\n")
	builder.WriteString(regexMarker + m.tr("Regex") + "\n")
	builder.WriteString("  " + m.filterRegexInput.View() + "\n\n")
	if m.filterError != "" {
		builder.WriteString(errorStyle.Render("  " + m.filterError))
		builder.WriteString("\n\n")
	}
	builder.WriteString(dimStyle.Render("  " + m.tr("tab switch field · enter save · esc cancel")))
	return builder.String()
}
