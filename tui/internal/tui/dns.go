package tui

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/wzy-777/Clash-cli/tui/internal/coreclient"
)

const maxDNSQueries = 2000

const (
	dnsFacetType = iota
	dnsFacetInitiator
	dnsFacetCache
	dnsFacetRcode
	dnsFacetCount
)

var dnsFacetLabels = []string{"Type", "Initiator", "Cache", "Rcode"}

type dnsFilterState struct {
	Type      string
	Initiator string
	Cache     string
	Rcode     string
}

func (f dnsFilterState) active(facet int) string {
	switch facet {
	case dnsFacetType:
		return f.Type
	case dnsFacetInitiator:
		return f.Initiator
	case dnsFacetCache:
		return f.Cache
	case dnsFacetRcode:
		return f.Rcode
	default:
		return ""
	}
}

func (f *dnsFilterState) set(facet int, value string) {
	switch facet {
	case dnsFacetType:
		f.Type = value
	case dnsFacetInitiator:
		f.Initiator = value
	case dnsFacetCache:
		f.Cache = value
	case dnsFacetRcode:
		f.Rcode = value
	}
}

// dnsRing keeps the newest queries without shifting the slice on every event.
type dnsRing struct {
	entries []coreclient.DNSEvent
	start   int
}

func newDNSRing(capacity int) dnsRing {
	return dnsRing{entries: make([]coreclient.DNSEvent, 0, capacity)}
}

func (r *dnsRing) Push(query coreclient.DNSEvent) {
	capacity := cap(r.entries)
	if capacity == 0 {
		return
	}
	if len(r.entries) < capacity {
		r.entries = append(r.entries, query)
		return
	}
	r.entries[r.start] = query
	r.start = (r.start + 1) % capacity
}

func (r *dnsRing) Len() int {
	return len(r.entries)
}

func (r *dnsRing) At(index int) coreclient.DNSEvent {
	return r.entries[(r.start+index)%cap(r.entries)]
}

func (r *dnsRing) Clear() {
	r.entries = r.entries[:0]
	r.start = 0
}

func (m *Model) appendDNS(query coreclient.DNSEvent) {
	m.queries.Push(query)
	if m.dnsFollow {
		m.dnsOffset = 0
	}
}

func (m *Model) handleDNSKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "up", "k":
		if m.dnsOffset < m.filteredDNSLen()-1 {
			m.dnsOffset++
		}
		m.dnsFollow = false
	case "down", "j":
		if m.dnsOffset > 0 {
			m.dnsOffset--
		}
		if m.dnsOffset == 0 {
			m.dnsFollow = true
		}
	case "left", "h":
		m.menuFocus = true
	case "g":
		m.dnsOffset = max(0, m.filteredDNSLen()-1)
		m.dnsFollow = false
	case "G":
		m.dnsOffset = 0
		m.dnsFollow = true
	case "c":
		m.queries.Clear()
		m.dnsOffset = 0
		m.dnsFollow = true
		return m, m.clearDNSCacheCmd()
	case "f":
		m.dnsFollow = !m.dnsFollow
		if m.dnsFollow {
			m.dnsOffset = 0
		}
	case "/":
		m.startSearch("dns", m.dnsSearch)
		return m, textinput.Blink
	case "F":
		m.dnsMenu = true
		m.dnsFacet = 0
		m.dnsValue = 0
	case "enter":
		if queries := m.filteredDNSIndices(); len(queries) > 0 {
			offset := clamp(m.dnsOffset, 0, len(queries)-1)
			query := m.queries.At(queries[len(queries)-1-offset])
			m.dnsDetail = &query
		}
	case "e":
		profile, ok := m.app.ActiveProfile()
		if !ok {
			m.err = "no active profile"
			return m, nil
		}
		return m, m.overrideEditorCmd(profile.Name, "dns")
	}
	return m, nil
}

func (m *Model) clearDNSCacheCmd() tea.Cmd {
	return func() tea.Msg {
		if err := m.app.ClearDNSCache(); err != nil {
			return actionMsg{err: fmt.Errorf("clear dns cache: %w", err)}
		}
		return actionMsg{note: "dns cache cleared"}
	}
}

func (m *Model) overrideEditorCmd(name, section string) tea.Cmd {
	document, err := m.app.OverrideDocument(name, section)
	if err != nil {
		return func() tea.Msg { return actionMsg{err: err} }
	}
	temp, err := os.CreateTemp("", "clash-cli-"+section+"-*.yaml")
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
		return overrideEditorFinishedMsg{name: name, section: section, path: path, err: err}
	})
}

func (m *Model) dnsMatches(query coreclient.DNSEvent) bool {
	filter := m.dnsFilter
	if filter.Type != "" && !strings.EqualFold(query.Type, filter.Type) {
		return false
	}
	if filter.Initiator != "" && !strings.EqualFold(query.Initiator, filter.Initiator) {
		return false
	}
	if filter.Cache != "" && (filter.Cache == "cached") != query.Cached {
		return false
	}
	if filter.Rcode != "" && !strings.EqualFold(query.Rcode, filter.Rcode) {
		return false
	}
	fields := []string{
		query.Domain,
		query.Type,
		query.Initiator,
		query.Upstream,
		query.Rcode,
		query.Error,
	}
	fields = append(fields, query.Answers...)
	if !connMatchesSearch(m.dnsSearch, fields...) {
		return false
	}
	return true
}

// filteredDNSIndices returns matching ring indices from oldest to newest.
func (m *Model) filteredDNSIndices() []int {
	indices := make([]int, 0, m.queries.Len())
	for index := 0; index < m.queries.Len(); index++ {
		if m.dnsMatches(m.queries.At(index)) {
			indices = append(indices, index)
		}
	}
	return indices
}

func (m *Model) filteredDNSLen() int {
	count := 0
	for index := 0; index < m.queries.Len(); index++ {
		if m.dnsMatches(m.queries.At(index)) {
			count++
		}
	}
	return count
}

func (m *Model) dnsFacetValues(facet int) []string {
	seen := map[string]bool{}
	values := make([]string, 0)
	for index := 0; index < m.queries.Len(); index++ {
		query := m.queries.At(index)
		var value string
		switch facet {
		case dnsFacetType:
			value = query.Type
		case dnsFacetInitiator:
			value = query.Initiator
		case dnsFacetCache:
			if query.Cached {
				value = "cached"
			}
		case dnsFacetRcode:
			if query.Rcode != "" && !strings.EqualFold(query.Rcode, "NOERROR") {
				value = query.Rcode
			}
		}
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		values = append(values, value)
	}
	sort.Strings(values)
	return values
}

func (m *Model) handleDNSMenuKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "ctrl+c", "ctrl+d", "q", "Q":
		return m, tea.Quit
	case "esc", "F":
		m.dnsMenu = false
	case "up", "k":
		if m.dnsValue > 0 {
			m.dnsValue--
		}
	case "down", "j":
		if m.dnsValue < len(m.dnsFacetValues(m.dnsFacet)) {
			m.dnsValue++
		}
	case "left", "h", "tab":
		m.dnsFacet = (m.dnsFacet + dnsFacetCount - 1) % dnsFacetCount
		m.dnsValue = 0
	case "right", "l", "shift+tab":
		m.dnsFacet = (m.dnsFacet + 1) % dnsFacetCount
		m.dnsValue = 0
	case "enter":
		values := m.dnsFacetValues(m.dnsFacet)
		value := ""
		if m.dnsValue > 0 && m.dnsValue <= len(values) {
			value = values[m.dnsValue-1]
		}
		m.dnsFilter.set(m.dnsFacet, value)
		m.dnsOffset = 0
		m.clampDNSOffset()
	case "c":
		m.dnsFilter = dnsFilterState{}
		m.dnsValue = 0
		m.dnsOffset = 0
	}
	return m, nil
}

func (m *Model) clampDNSOffset() {
	if length := m.filteredDNSLen(); m.dnsOffset >= length {
		m.dnsOffset = max(0, length-1)
	}
	if m.dnsOffset < 0 {
		m.dnsOffset = 0
	}
}

func dnsStatus(query coreclient.DNSEvent) (text string, failed, cached bool) {
	if query.Error != "" {
		return query.Error, true, false
	}
	if rcode := strings.ToUpper(query.Rcode); rcode != "" && rcode != "NOERROR" {
		return rcode, true, false
	}
	if query.Cached {
		return "cached", false, true
	}
	return fmt.Sprintf("%dms", query.Delay), false, false
}

func (m *Model) renderDNS() string {
	if m.dnsMenu {
		return m.renderDNSMenu()
	}
	total := m.queries.Len()
	indices := m.filteredDNSIndices()
	cached, failed := 0, 0
	for _, index := range indices {
		_, isFailed, isCached := dnsStatus(m.queries.At(index))
		if isFailed {
			failed++
		}
		if isCached {
			cached++
		}
	}
	title := fmt.Sprintf(
		" %s   %s: %d   %s: %d   %s: %d   %s: %d   %s: %s",
		m.tr("DNS Queries"),
		m.tr("total"),
		total,
		m.tr("shown"),
		len(indices),
		m.tr("cached"),
		cached,
		m.tr("failed"),
		failed,
		m.tr("follow"),
		m.onOff(m.dnsFollow),
	)
	if m.dnsSearch != "" {
		title += fmt.Sprintf("   %s: %s", m.tr("search"), m.dnsSearch)
	}
	if filter := m.dnsFilterText(); filter != "" {
		title += "   " + filter
	}
	if m.dnsOffset > 0 {
		title += fmt.Sprintf("   -%d", m.dnsOffset)
	}
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(fit(title, m.pageWidth())))
	builder.WriteString("\n")
	if len(indices) == 0 {
		message := m.tr("No DNS queries yet.")
		if total > 0 {
			message = m.tr("No DNS queries match the filter.")
		}
		builder.WriteString(dimStyle.Render("  " + message))
		return builder.String()
	}

	timeWidth := 8
	typeWidth := 6
	initiatorWidth := clamp(m.pageWidth()/12, 9, 12)
	upstreamWidth := clamp(m.pageWidth()/8, 8, 20)
	delayWidth := 12
	resultWidth := clamp(m.pageWidth()/6, 8, 20)
	used := timeWidth + typeWidth + initiatorWidth + upstreamWidth + delayWidth + resultWidth + 6
	domainWidth := max(8, m.pageWidth()-used)

	header := fitPad(m.tr("TIME"), timeWidth) + " " +
		fitPad(m.tr("DOMAIN"), domainWidth) + " " +
		fitPad(m.tr("TYPE"), typeWidth) + " " +
		fitPad(m.tr("INITIATOR"), initiatorWidth) + " " +
		fitPad(m.tr("UPSTREAM"), upstreamWidth) + " " +
		fitPad(m.tr("RESULT"), resultWidth) + " " +
		fitPad(m.tr("DELAY/STATUS"), delayWidth)
	builder.WriteString(dimStyle.Render(fit(header, m.pageWidth())))
	builder.WriteString("\n")

	visible := max(1, m.bodyHeight()-3)
	offset := clamp(m.dnsOffset, 0, len(indices)-1)
	end := len(indices) - offset
	start := max(0, end-visible)
	for _, index := range indices[start:end] {
		query := m.queries.At(index)
		status, isFailed, isCached := dnsStatus(query)
		if isCached {
			status = m.tr("cached")
		}
		upstream := query.Upstream
		if upstream == "" {
			upstream = "-"
		}
		line := fitPad(query.Time.Format("15:04:05"), timeWidth) + " " +
			fitPad(query.Domain, domainWidth) + " " +
			fitPad(query.Type, typeWidth) + " " +
			fitPad(query.Initiator, initiatorWidth) + " " +
			fitPad(upstream, upstreamWidth) + " " +
			fitPad(dnsResult(query), resultWidth) + " " +
			fitPad(status, delayWidth)
		line = fit(line, m.pageWidth())
		switch {
		case isFailed:
			line = errorStyle.Render(line)
		case isCached:
			line = dimStyle.Render(line)
		}
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	builder.WriteString(dimStyle.Render(fmt.Sprintf("  "+m.tr("%d queries"), len(indices))))
	return builder.String()
}

func (m *Model) dnsFilterText() string {
	parts := make([]string, 0, dnsFacetCount)
	for facet := 0; facet < dnsFacetCount; facet++ {
		if value := m.dnsFilter.active(facet); value != "" {
			parts = append(parts, dnsFacetLabels[facet]+"="+value)
		}
	}
	return strings.Join(parts, " ")
}

func dnsResult(query coreclient.DNSEvent) string {
	if query.Error != "" {
		return query.Error
	}
	if len(query.Answers) > 0 {
		return strings.Join(query.Answers, ", ")
	}
	if query.Rcode != "" && !strings.EqualFold(query.Rcode, "NOERROR") {
		return query.Rcode
	}
	return "-"
}

func (m *Model) renderDNSMenu() string {
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(fit(
		fmt.Sprintf(" %s   %s", m.tr("Filter DNS"), m.tr("←→ facet · ↑↓ value · enter apply · c clear · esc close")),
		m.pageWidth(),
	)))
	builder.WriteString("\n\n")
	for facet := 0; facet < dnsFacetCount; facet++ {
		value := m.dnsFilter.active(facet)
		if value == "" {
			value = m.tr("all")
		}
		line := fmt.Sprintf("  %-9s %s", m.tr(dnsFacetLabels[facet]), value)
		line = fit(line, m.pageWidth())
		if facet == m.dnsFacet {
			builder.WriteString(selectionStyle.Render(fitPad(line, m.pageWidth())))
		} else {
			builder.WriteString(line)
		}
		builder.WriteString("\n")
	}
	builder.WriteString("\n")
	values := append([]string{m.tr("all")}, m.dnsFacetValues(m.dnsFacet)...)
	for index, value := range values {
		marker := "  "
		if index == m.dnsValue {
			marker = "> "
		}
		line := fit(marker+value, m.pageWidth())
		if index == m.dnsValue {
			line = selectionStyle.Render(fitPad(line, m.pageWidth()))
		}
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	return builder.String()
}

func (m *Model) renderDNSDetail() string {
	query := m.dnsDetail
	if query == nil {
		return ""
	}
	rows := [][2]string{
		{"TIME", query.Time.Format("2006-01-02 15:04:05")},
		{"DOMAIN", query.Domain},
		{"TYPE", query.Type},
		{"INITIATOR", query.Initiator},
		{"UPSTREAM", query.Upstream},
		{"CACHE", m.tr(m.onOff(query.Cached))},
		{"RCODE", query.Rcode},
		{"DELAY", fmt.Sprintf("%d ms", query.Delay)},
	}
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr("DNS query details")))
	builder.WriteString("\n\n")
	for _, row := range rows {
		if row[1] == "" || row[1] == "0 ms" && row[0] == "DELAY" {
			continue
		}
		builder.WriteString("  ")
		builder.WriteString(dimStyle.Render(fitPad(m.tr(row[0]), 12)))
		builder.WriteString(fit(row[1], max(0, m.pageWidth()-14)))
		builder.WriteString("\n")
	}
	if query.Error != "" {
		builder.WriteString("\n")
		builder.WriteString(errorStyle.Render("  " + m.tr("ERROR") + ": " + query.Error))
		builder.WriteString("\n")
	}
	builder.WriteString("\n")
	builder.WriteString(sectionTitle.Render(" " + m.tr("Answers")))
	builder.WriteString("\n")
	if len(query.Answers) == 0 {
		builder.WriteString(dimStyle.Render("  -"))
	} else {
		for _, answer := range query.Answers {
			builder.WriteString("  ")
			builder.WriteString(fit(answer, max(0, m.pageWidth()-2)))
			builder.WriteString("\n")
		}
	}
	builder.WriteString("\n")
	builder.WriteString(dimStyle.Render("  " + m.tr("esc close")))
	return builder.String()
}
