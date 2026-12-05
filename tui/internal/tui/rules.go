package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
)

const (
	ruleEditorNone = iota
	ruleEditorAdd
	ruleEditorEdit
	ruleEditorSearch
)

type rulePreset struct {
	label string
	rules []string
}

var rulePresets = []rulePreset{
	{"Block QUIC", []string{"AND,((NETWORK,UDP),(DST-PORT,443)),REJECT-DROP"}},
	{"Block STUN", []string{"AND,((NETWORK,UDP),(DST-PORT,3478/19302)),REJECT-DROP"}},
	{"Block DoT", []string{"DST-PORT,853,REJECT"}},
	{"Block loopback", []string{
		"IP-CIDR,127.0.0.0/8,REJECT,no-resolve",
		"IP-CIDR,0.0.0.0/32,REJECT,no-resolve",
		"IP-CIDR6,::1/128,REJECT,no-resolve",
		"IP-CIDR6,::/128,REJECT,no-resolve",
		"AND,((IN-TYPE,TUN),(DST-PORT,853)),REJECT",
	}},
	{"LAN direct", []string{"GEOSITE,private,DIRECT", "GEOIP,LAN,DIRECT,no-resolve"}},
	{"System services direct", []string{"GEOSITE,apple,DIRECT", "GEOSITE,microsoft,DIRECT"}},
	{"BitTorrent direct", []string{
		"GEOSITE,category-public-tracker,DIRECT",
		"GEOSITE,category-pt,DIRECT",
		`PROCESS-NAME-REGEX,(?i)^(qbittorrent|transmission.*|deluge.*|aria2c|motrix|utorrent|bitcomet)(\.exe)?$,DIRECT`,
	}},
}

func (m *Model) visibleAddedRules() []catalog.Rule {
	query := strings.ToLower(strings.TrimSpace(m.ruleSearch))
	if query == "" {
		return m.addedRules
	}
	visible := make([]catalog.Rule, 0, len(m.addedRules))
	for _, rule := range m.addedRules {
		if strings.Contains(strings.ToLower(rule.Raw), query) {
			visible = append(visible, rule)
		}
	}
	return visible
}

func (m *Model) selectedAddedRule() (catalog.Rule, bool) {
	visible := m.visibleAddedRules()
	if m.ruleIndex < 0 || m.ruleIndex >= len(visible) {
		return catalog.Rule{}, false
	}
	return visible[m.ruleIndex], true
}

func (m *Model) startRuleEditor(mode int, raw string) tea.Cmd {
	m.ruleEditorMode = mode
	m.ruleEditorID = ""
	m.ruleInput.SetValue(raw)
	m.ruleInput.Focus()
	switch mode {
	case ruleEditorAdd:
		m.ruleInput.Placeholder = "DOMAIN-SUFFIX,example.com,DIRECT"
	case ruleEditorEdit:
		m.ruleInput.Placeholder = "DOMAIN-SUFFIX,example.com,DIRECT"
	case ruleEditorSearch:
		m.ruleInput.Placeholder = "search added rules"
	}
	return textinput.Blink
}

func (m *Model) handleRuleEditorKey(msg tea.KeyMsg, key string) (tea.Model, tea.Cmd) {
	switch key {
	case "esc":
		m.ruleEditorMode = ruleEditorNone
		m.ruleEditorID = ""
		m.ruleInput.Blur()
		return m, nil
	case "enter":
		value := strings.TrimSpace(m.ruleInput.Value())
		mode := m.ruleEditorMode
		id := m.ruleEditorID
		m.ruleEditorMode = ruleEditorNone
		m.ruleEditorID = ""
		m.ruleInput.Blur()
		switch mode {
		case ruleEditorSearch:
			m.ruleSearch = value
			m.ruleIndex = 0
			return m, nil
		case ruleEditorAdd:
			if value == "" {
				return m, nil
			}
			m.busy = "adding rule"
			return m, m.addAddedRuleCmd(value)
		case ruleEditorEdit:
			if value == "" || id == "" {
				return m, nil
			}
			m.busy = "saving rule"
			return m, m.updateAddedRuleCmd(id, value)
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.ruleInput, cmd = m.ruleInput.Update(msg)
	if m.ruleEditorMode == ruleEditorSearch {
		m.ruleSearch = m.ruleInput.Value()
		m.ruleIndex = 0
	}
	return m, cmd
}

func (m *Model) handleRulePresetKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "esc":
		m.rulePresetMode = false
		return m, nil
	case "up", "k":
		if m.rulePreset > 0 {
			m.rulePreset--
		}
	case "down", "j":
		if m.rulePreset < len(rulePresets)-1 {
			m.rulePreset++
		}
	case " ":
		m.rulePresetSet[m.rulePreset] = !m.rulePresetSet[m.rulePreset]
	case "enter":
		selected := make([]string, 0)
		for index, preset := range rulePresets {
			if m.rulePresetSet[index] {
				selected = append(selected, preset.rules...)
			}
		}
		m.rulePresetMode = false
		m.rulePresetSet = map[int]bool{}
		if len(selected) == 0 {
			return m, nil
		}
		m.busy = "adding preset rules"
		return m, m.addPresetRulesCmd(selected)
	}
	return m, nil
}

func (m *Model) handleRulesKey(key string) (tea.Model, tea.Cmd) {
	visible := len(m.rules)
	if m.rulesAddedView {
		visible = len(m.visibleAddedRules())
	}
	switch key {
	case "up", "k":
		if m.ruleIndex > 0 {
			m.ruleIndex--
		}
	case "down", "j":
		if m.ruleIndex < visible-1 {
			m.ruleIndex++
		}
	case "left", "h":
		m.menuFocus = true
	case "g":
		m.ruleIndex = 0
	case "G":
		m.ruleIndex = max(0, visible-1)
	case "v":
		m.rulesAddedView = !m.rulesAddedView
		m.ruleIndex = 0
		m.ruleSearch = ""
		m.ruleInput.SetValue("")
	case "a":
		if m.rulesAddedView {
			return m, m.startRuleEditor(ruleEditorAdd, "")
		}
	case "e", "enter":
		if m.rulesAddedView {
			rule, ok := m.selectedAddedRule()
			if !ok {
				return m, nil
			}
			return m, m.startRuleEditor(ruleEditorEdit, rule.Raw)
		}
	case "d":
		if m.rulesAddedView {
			if rule, ok := m.selectedAddedRule(); ok {
				m.ruleConfirmID = rule.ID
			}
		}
	case "P":
		if m.rulesAddedView {
			m.rulePresetMode = true
			m.rulePreset = 0
			m.rulePresetSet = map[int]bool{}
		}
	case "/":
		if m.rulesAddedView {
			return m, m.startRuleEditor(ruleEditorSearch, m.ruleSearch)
		}
	case "c":
		if m.rulesAddedView && m.ruleSearch != "" {
			m.ruleSearch = ""
			m.ruleIndex = 0
			m.ruleInput.SetValue("")
		}
	case "K", "shift+up":
		if m.rulesAddedView {
			return m.moveSelectedRule(-1)
		}
	case "J", "shift+down":
		if m.rulesAddedView {
			return m.moveSelectedRule(1)
		}
	}
	return m, nil
}

func (m *Model) moveSelectedRule(delta int) (tea.Model, tea.Cmd) {
	if m.ruleSearch != "" {
		m.err = "clear the search before reordering"
		return m, nil
	}
	from := m.ruleIndex
	to := from + delta
	if from < 0 || from >= len(m.addedRules) || to < 0 || to >= len(m.addedRules) {
		return m, nil
	}
	m.ruleIndex = to
	m.busy = "moving rule"
	return m, m.moveAddedRuleCmd(from, to)
}

func (m *Model) renderRules() string {
	if m.ruleEditorMode != 0 {
		return m.renderRuleEditor()
	}
	if m.rulePresetMode {
		return m.renderRulePresets()
	}
	if m.rulesAddedView {
		return m.renderAddedRules()
	}
	return m.renderRuntimeRules()
}

func (m *Model) renderRuntimeRules() string {
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr("Rules")))
	builder.WriteString("\n")
	if len(m.rules) == 0 {
		builder.WriteString("\n")
		builder.WriteString(dimStyle.Render("  " + m.tr("No rules loaded. Activate a profile that defines a rules block.")))
		builder.WriteString("\n")
		builder.WriteString(dimStyle.Render("  " + m.tr("Press v to edit added rules.")))
		return builder.String()
	}

	indexWidth := max(2, len(strconv.Itoa(len(m.rules))))
	typeWidth := clamp(m.pageWidth()/5, 12, 20)
	targetWidth := clamp(m.pageWidth()/4, 10, 26)
	payloadWidth := max(8, m.pageWidth()-indexWidth-typeWidth-targetWidth-3)
	header := fitPad("#", indexWidth) + " " +
		fitPad(m.tr("TYPE"), typeWidth) + " " +
		fitPad(m.tr("PAYLOAD"), payloadWidth) + " " +
		fitPad(m.tr("TARGET"), targetWidth)
	builder.WriteString(dimStyle.Render(fit(header, m.pageWidth())))
	builder.WriteString("\n")

	visible := max(1, m.bodyHeight()-3)
	start := 0
	if m.ruleIndex >= visible {
		start = m.ruleIndex - visible + 1
	}
	end := min(len(m.rules), start+visible)
	for index := start; index < end; index++ {
		rule := m.rules[index]
		line := fitPad(strconv.Itoa(index+1), indexWidth) + " " +
			fitPad(rule.Type, typeWidth) + " " +
			fitPad(rule.Payload, payloadWidth) + " " +
			fitPad(rule.Target, targetWidth)
		line = fit(line, m.pageWidth())
		if index == m.ruleIndex {
			line = selectionStyle.Render(fitPad(line, m.pageWidth()))
		}
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	builder.WriteString(dimStyle.Render(fmt.Sprintf("  "+m.tr("%d rules"), len(m.rules))))
	builder.WriteString(dimStyle.Render(" · " + m.tr("v added rules")))
	return builder.String()
}

func (m *Model) renderAddedRules() string {
	visibleRules := m.visibleAddedRules()
	title := " " + m.tr("Added rules")
	if m.ruleSearch != "" {
		title += " / " + m.ruleSearch
	}
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(title))
	builder.WriteString("\n")
	if len(visibleRules) == 0 {
		builder.WriteString("\n")
		builder.WriteString(dimStyle.Render("  " + m.tr("No added rules yet. Press a to add one or p for presets.")))
		return builder.String()
	}
	indexWidth := max(2, len(strconv.Itoa(len(visibleRules))))
	idWidth := 9
	rawWidth := max(10, m.pageWidth()-indexWidth-idWidth-3)
	header := fitPad("#", indexWidth) + " " + fitPad("ID", idWidth) + " " + fitPad("RULE", rawWidth)
	builder.WriteString(dimStyle.Render(fit(header, m.pageWidth())))
	builder.WriteString("\n")
	visible := max(1, m.bodyHeight()-3)
	start := 0
	if m.ruleIndex >= visible {
		start = m.ruleIndex - visible + 1
	}
	end := min(len(visibleRules), start+visible)
	for index := start; index < end; index++ {
		rule := visibleRules[index]
		id := rule.ID
		if len(id) > idWidth-1 {
			id = id[:idWidth-1]
		}
		line := fitPad(strconv.Itoa(index+1), indexWidth) + " " +
			fitPad(id, idWidth) + " " + fitPad(rule.Raw, rawWidth)
		line = fit(line, m.pageWidth())
		if index == m.ruleIndex {
			line = selectionStyle.Render(fitPad(line, m.pageWidth()))
		}
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	builder.WriteString(dimStyle.Render(fmt.Sprintf("  "+m.tr("%d added rules"), len(visibleRules))))
	return builder.String()
}

func (m *Model) renderRuleEditor() string {
	title := "Add added rule"
	switch m.ruleEditorMode {
	case ruleEditorEdit:
		title = "Edit added rule"
	case ruleEditorSearch:
		title = "Search added rules"
	}
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr(title)))
	builder.WriteString("\n\n")
	builder.WriteString("  " + m.ruleInput.View())
	builder.WriteString("\n\n")
	builder.WriteString(dimStyle.Render("  " + m.tr("enter confirm · esc cancel")))
	return builder.String()
}

func (m *Model) renderRulePresets() string {
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr("Rule presets")))
	builder.WriteString("\n\n")
	visible := max(1, m.bodyHeight()-4)
	start := 0
	if m.rulePreset >= visible {
		start = m.rulePreset - visible + 1
	}
	end := min(len(rulePresets), start+visible)
	for index := start; index < end; index++ {
		preset := rulePresets[index]
		marker := "[ ]"
		if m.rulePresetSet[index] {
			marker = "[x]"
		}
		line := fit("  "+marker+" "+preset.label+"  "+strings.Join(preset.rules, "; "), m.pageWidth())
		if index == m.rulePreset {
			line = selectionStyle.Render(fitPad(line, m.pageWidth()))
		}
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	builder.WriteString(dimStyle.Render("  " + m.tr("space toggle · enter add · esc cancel")))
	return builder.String()
}

func (m *Model) rulesHint() string {
	if m.rulesAddedView {
		return " v runtime · a add · e edit · d delete · P presets · / search · J/K move · ? help · q quit"
	}
	return " ↑↓ select · g/G first/last · v added rules · ? help · q quit"
}

func (m *Model) addAddedRuleCmd(raw string) tea.Cmd {
	return func() tea.Msg {
		rule, err := m.app.AddAddedRule(raw)
		if err != nil {
			return actionMsg{err: err}
		}
		return actionMsg{note: "added rule " + rule.ID}
	}
}

func (m *Model) addPresetRulesCmd(rules []string) tea.Cmd {
	return func() tea.Msg {
		added := 0
		for _, raw := range rules {
			if _, err := m.app.AddAddedRule(raw); err != nil {
				return actionMsg{err: err}
			}
			added++
		}
		return actionMsg{note: fmt.Sprintf("added %d preset rules", added)}
	}
}

func (m *Model) updateAddedRuleCmd(id, raw string) tea.Cmd {
	return func() tea.Msg {
		if err := m.app.UpdateAddedRule(id, raw); err != nil {
			return actionMsg{err: err}
		}
		return actionMsg{note: "updated rule " + id}
	}
}

func (m *Model) deleteAddedRuleCmd(id string) tea.Cmd {
	return func() tea.Msg {
		if err := m.app.DeleteAddedRule(id); err != nil {
			return actionMsg{err: err}
		}
		return actionMsg{note: "deleted rule " + id}
	}
}

func (m *Model) moveAddedRuleCmd(from, to int) tea.Cmd {
	return func() tea.Msg {
		if err := m.app.MoveAddedRule(from, to); err != nil {
			return actionMsg{err: err}
		}
		return actionMsg{note: fmt.Sprintf("moved rule to position %d", to+1)}
	}
}
