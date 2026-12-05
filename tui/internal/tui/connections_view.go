package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/chen08209/flclash-tui/internal/format"
)

// The terminal client has no MITM capture yet, so MITM rows stay out of the
// detail view until the core exposes exchanges.
const mitmSupported = false

func (m *Model) renderConnections() string {
	if m.connMenu != connMenuNone {
		return m.renderConnMenu()
	}
	entries := m.connectionEntries()
	feed := m.tr("Live")
	if m.connFeed == connFeedRecent {
		feed = m.tr("Recent")
	}
	title := fmt.Sprintf(
		" %s   %s: %s   %s: %d   %s: %s   %s: %s",
		m.tr("Connections"),
		m.tr("feed"),
		feed,
		m.tr("shown"),
		len(entries),
		m.tr("group"),
		connGroupLabel(m.connGroup),
		m.tr("sort"),
		connSortLabel(m.connSort, m.connSortAsc),
	)
	if m.connSearch != "" {
		title += fmt.Sprintf("   %s: %s", m.tr("search"), m.connSearch)
	}
	if filter := connFilterText(m.connFilter); filter != "" {
		title += "   " + filter
	}
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(fit(title, m.pageWidth())))
	builder.WriteString("\n")
	if len(entries) == 0 {
		message := m.tr("No active connections.")
		if m.connFeed == connFeedRecent {
			message = m.tr("No recent requests.")
		}
		if m.connSearch != "" || m.connFilter != (connFilterState{}) {
			message = m.tr("No connections match the filter.")
		}
		builder.WriteString(dimStyle.Render("  " + message))
		return builder.String()
	}

	hostWidth := clamp(m.pageWidth()/5, 12, 26)
	processWidth := 9
	netWidth := 4
	chainWidth := clamp(m.pageWidth()/8, 8, 16)
	speedWidth := 8
	amountWidth := 7
	durationWidth := 6
	ruleWidth := max(6, m.pageWidth()-
		hostWidth-processWidth-netWidth-chainWidth-speedWidth*2-amountWidth*2-durationWidth-9)
	header := fitPad(m.tr("HOST"), hostWidth) + " " +
		fitPad(m.tr("PROC"), processWidth) + " " +
		fitPad(m.tr("NET"), netWidth) + " " +
		fitPad(m.tr("CHAIN"), chainWidth) + " " +
		fitPad(m.tr("↑/S"), speedWidth) + " " +
		fitPad(m.tr("↓/S"), speedWidth) + " " +
		fitPad(m.tr("UP"), amountWidth) + " " +
		fitPad(m.tr("DOWN"), amountWidth) + " " +
		fitPad(m.tr("DUR"), durationWidth) + " " +
		fitPad(m.tr("RULE"), ruleWidth)
	builder.WriteString(dimStyle.Render(fit(header, m.pageWidth())))
	builder.WriteString("\n")

	now := time.Now()
	lines := make([]string, 0, len(entries)+4)
	selectedLine := 0
	lastGroup := ""
	for index, entry := range entries {
		if m.connGroup != connGroupNone {
			key := connGroupKey(entry.Info, m.connGroup)
			if key != lastGroup {
				lastGroup = key
				lines = append(lines, sectionTitle.Render(fit(" ▸ "+key, m.pageWidth())))
			}
		}
		duration := connDuration(entry, now)
		line := fitPad(connHost(entry.Info), hostWidth) + " " +
			fitPad(connProcess(entry.Info), processWidth) + " " +
			fitPad(entry.Info.Metadata.Network, netWidth) + " " +
			fitPad(chainText(entry.Info.Chains), chainWidth) + " " +
			fitPad(connSpeedText(entry.UpSpeed), speedWidth) + " " +
			fitPad(connSpeedText(entry.DownSpeed), speedWidth) + " " +
			fitPad(format.Bytes(entry.Info.Upload), amountWidth) + " " +
			fitPad(format.Bytes(entry.Info.Download), amountWidth) + " " +
			fitPad(formatDuration(duration), durationWidth) + " " +
			fitPad(ruleText(entry.Info.Rule, entry.Info.RulePayload), ruleWidth)
		if index == m.connIndex {
			selectedLine = len(lines)
		}
		lines = append(lines, fit(line, m.pageWidth()))
	}

	visible := max(1, m.bodyHeight()-3)
	start := 0
	if selectedLine >= visible {
		start = selectedLine - visible + 1
	}
	end := min(len(lines), start+visible)
	for index := start; index < end; index++ {
		line := lines[index]
		if index == selectedLine {
			line = selectionStyle.Render(fitPad(line, m.pageWidth()))
		}
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	builder.WriteString(dimStyle.Render(fmt.Sprintf("  "+m.tr("%d connections"), len(entries))))
	if m.connFeed == connFeedRecent {
		builder.WriteString(dimStyle.Render("  · " + m.tr("closed requests keep their totals")))
	}
	return builder.String()
}

func connGroupLabel(group connGroupKind) string {
	if int(group) < 0 || int(group) >= len(connGroupLabels) {
		return connGroupLabels[0]
	}
	return connGroupLabels[group]
}

func connSortLabel(key connSortKey, ascending bool) string {
	label := "Start"
	if int(key) >= 0 && int(key) < len(connSortLabels) {
		label = connSortLabels[key]
	}
	if !ascending {
		label += "↓"
	}
	return label
}

func connFilterText(filter connFilterState) string {
	parts := make([]string, 0, len(connFacets))
	for index, facet := range connFacets {
		if value := facet.value(filter); value != "" {
			parts = append(parts, fmt.Sprintf("%s=%s", connFacets[index].label, value))
		}
	}
	return strings.Join(parts, " ")
}

func connSpeedText(value int64) string {
	if value <= 0 {
		return "-"
	}
	return format.Bytes(value) + "/s"
}

func (m *Model) renderConnMenu() string {
	switch m.connMenu {
	case connMenuFilter:
		return m.renderConnFilterMenu()
	case connMenuSort:
		return m.renderConnSortMenu()
	case connMenuGroup:
		return m.renderConnGroupMenu()
	}
	return ""
}

func (m *Model) renderConnFilterMenu() string {
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(fit(
		fmt.Sprintf(
			" %s   %s",
			m.tr("Filter connections"),
			m.tr("←→ facet · ↑↓ value · enter apply · c clear · esc close"),
		),
		m.pageWidth(),
	)))
	builder.WriteString("\n\n")
	for index, facet := range connFacets {
		value := facet.value(m.connFilter)
		if value == "" {
			value = m.tr("all")
		}
		line := fmt.Sprintf("  %-9s %s", m.tr(facet.label), value)
		line = fit(line, m.pageWidth())
		if index == m.connFacet {
			builder.WriteString(selectionStyle.Render(fitPad(line, m.pageWidth())))
		} else {
			builder.WriteString(line)
		}
		builder.WriteString("\n")
	}
	builder.WriteString("\n")
	values := append([]string{m.tr("all")}, connFacetValues(m.connFacet, m.allConnectionEntries())...)
	for index, value := range values {
		marker := "  "
		if index == m.connValue {
			marker = "> "
		}
		line := fit(marker+value, m.pageWidth())
		if index == m.connValue {
			line = selectionStyle.Render(fitPad(line, m.pageWidth()))
		}
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	return builder.String()
}

func (m *Model) renderConnSortMenu() string {
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(fit(
		" "+m.tr("Sort connections")+"   "+m.tr("↑↓ column · enter apply · esc close"),
		m.pageWidth(),
	)))
	builder.WriteString("\n\n")
	for index := 0; index < int(connSortCount); index++ {
		key := connSortKey(index)
		marker := "  "
		if key == m.connSort {
			marker = "* "
		}
		line := fitPad(marker+m.tr(connSortLabels[index]), m.pageWidth())
		if index == m.connValue {
			line = selectionStyle.Render(line)
		} else if key == m.connSort {
			line = okStyle.Render(line)
		}
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	builder.WriteString("\n")
	builder.WriteString(dimStyle.Render("  " + m.tr("enter on the current column flips the direction")))
	return builder.String()
}

func (m *Model) renderConnGroupMenu() string {
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(fit(
		" "+m.tr("Group connections")+"   "+m.tr("↑↓ choice · enter apply · esc close"),
		m.pageWidth(),
	)))
	builder.WriteString("\n\n")
	for index := 0; index < int(connGroupCount); index++ {
		marker := "  "
		if connGroupKind(index) == m.connGroup {
			marker = "* "
		}
		line := fitPad(marker+m.tr(connGroupLabels[index]), m.pageWidth())
		if index == m.connValue {
			line = selectionStyle.Render(line)
		} else if connGroupKind(index) == m.connGroup {
			line = okStyle.Render(line)
		}
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	return builder.String()
}

func (m *Model) renderConnectionDetail() string {
	if m.connDetail == nil {
		return ""
	}
	info := *m.connDetail
	metadata := info.Metadata
	source, destination := connEndpoints(info)
	progress := connProcess(info)
	duration := time.Since(info.Start)
	if info.Start.IsZero() || duration < 0 {
		duration = 0
	}
	basic := [][2]string{
		{"TIME", formatLogTime(info.Start)},
		{"NETWORK", metadata.Network},
		{"PROCESS", progress},
		{"UID", fmt.Sprintf("%d", metadata.UID)},
		{"RULE", ruleText(info.Rule, info.RulePayload)},
		{"UPLOAD", format.Bytes(info.Upload)},
		{"DOWNLOAD", format.Bytes(info.Download)},
		{"DURATION", formatDuration(duration)},
	}
	address := [][2]string{
		{"HOST", metadata.Host},
		{"SOURCE", source},
		{"DESTINATION", destination},
		{"DEST GEOIP", strings.Join(metadata.DestinationGeoIP, " ")},
		{"DEST ASN", metadata.DestinationIPASN},
		{"SOURCE GEOIP", strings.Join(metadata.SourceGeoIP, " ")},
		{"SOURCE ASN", metadata.SourceIPASN},
		{"REMOTE DEST", metadata.RemoteDestination},
	}
	proxy := [][2]string{
		{"SPECIAL PROXY", metadata.SpecialProxy},
		{"SPECIAL RULES", metadata.SpecialRules},
		{"DNS MODE", metadata.DNSMode},
	}
	rows := make([][2]string, 0, len(basic)+len(address)+len(proxy))
	rows = append(rows, basic...)
	rows = append(rows, address...)
	rows = append(rows, proxy...)
	if mitmSupported {
		rows = append(rows, [2]string{"MITM", "-"})
	}
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr("Connection details")))
	builder.WriteString("\n\n")
	for _, row := range rows {
		value := row[1]
		if value == "" {
			value = "-"
		}
		line := "  " + dimStyle.Render(fitPad(m.tr(row[0]), 14)) + fit(value, max(0, m.pageWidth()-16))
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	if metadata.ProcessPath != "" {
		builder.WriteString("\n")
		builder.WriteString(dimStyle.Render("  " + m.tr("PATH") + ": " + fit(metadata.ProcessPath, max(0, m.pageWidth()-8))))
		builder.WriteString("\n")
	}
	builder.WriteString("\n")
	builder.WriteString(dimStyle.Render("  " + m.tr("h copy host · d copy destination · esc close")))
	return builder.String()
}

func formatLogTime(value time.Time) string {
	if value.IsZero() {
		return "-"
	}
	return value.Format("2006-01-02 15:04:05")
}
