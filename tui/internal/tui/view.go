package tui

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/chen08209/flclash-tui/internal/app"
	"github.com/chen08209/flclash-tui/internal/catalog"
	"github.com/chen08209/flclash-tui/internal/format"
)

func (m *Model) View() string {
	if m.width <= 0 || m.height <= 0 {
		return "loading..."
	}
	header := m.renderHeader()
	menu := m.renderMenu()
	footer := m.renderFooter()
	height := m.bodyHeight()
	bodyLines := strings.Split(m.renderPage(), "\n")
	if len(bodyLines) > height {
		bodyLines = bodyLines[:height]
	}
	for len(bodyLines) < height {
		bodyLines = append(bodyLines, "")
	}
	menuLines := strings.Split(strings.TrimRight(menu, "\n"), "\n")
	if len(menuLines) > height {
		menuLines = menuLines[:height]
	}
	content := lipgloss.JoinHorizontal(
		lipgloss.Top,
		strings.Join(menuLines, "\n"),
		"  ",
		strings.Join(bodyLines, "\n"),
	)
	return strings.Join([]string{header, content, footer}, "\n")
}

func (m *Model) bodyHeight() int {
	return max(4, m.height-2)
}

func (m *Model) menuLabel(index int) string {
	if m.width < 48 {
		return fmt.Sprintf("%d", index+1)
	}
	return fmt.Sprintf("%d %s", index+1, m.tr(pageTitles[index]))
}

func (m *Model) menuWidth() int {
	width := 0
	for index := range pageTitles {
		width = max(width, lipgloss.Width(m.menuLabel(index)))
	}
	return width + 2
}

func (m *Model) pageWidth() int {
	return max(10, m.width-m.menuWidth()-2)
}

func (m *Model) renderHeader() string {
	status := "● " + m.tr("stopped")
	statusStyle := errorStyle
	if m.running {
		status = "● " + m.tr("running")
		statusStyle = okStyle
	}
	profile := m.activeProfile
	if profile == "" {
		profile = m.tr("none")
	}
	left := fmt.Sprintf(
		" FlClash TUI   %s: %s   %s: %s   :%d   ↑ %s/s   ↓ %s/s",
		m.tr("profile"),
		profile,
		m.tr("mode"),
		m.settings.Mode,
		m.settings.MixedPort,
		format.Bytes(m.traffic.Up),
		format.Bytes(m.traffic.Down),
	)
	statusWidth := lipgloss.Width(status)
	left = fit(left, max(0, m.width-statusWidth-2))
	if lipgloss.Width(left)+statusWidth+2 > m.width {
		left = fit(left, max(0, m.width-statusWidth))
	}
	return left + "  " + statusStyle.Render(status)
}

func (m *Model) renderMenu() string {
	width := m.menuWidth()
	var builder strings.Builder
	for index := range pageTitles {
		line := fitPad(" "+m.menuLabel(index), width)
		switch {
		case Page(index) != m.page:
			line = dimStyle.Render(line)
		case m.menuFocus:
			line = selectionStyle.Render(line)
		default:
			line = selectedStyle.Render(line)
		}
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	return builder.String()
}

func (m *Model) renderFooter() string {
	if m.busy != "" {
		return warnStyle.Render(fit(" "+m.busy+"...", m.width))
	}
	if m.confirmDelete != "" {
		return warnStyle.Render(fit(
			fmt.Sprintf(" delete %q? y/n", m.confirmDelete),
			m.width,
		))
	}
	if m.confirmProvider != "" {
		return warnStyle.Render(fit(
			fmt.Sprintf(" remove rule provider %q? y/n", m.confirmProvider),
			m.width,
		))
	}
	if m.confirmScript != "" {
		return warnStyle.Render(fit(" delete script? y/n", m.width))
	}
	if m.scriptNameMode {
		return m.tr("  enter create · esc cancel")
	}
	if m.err != "" {
		return errorStyle.Render(fit(" "+m.err, m.width))
	}
	if m.notice != "" && time.Since(m.noticeAt) < 5*time.Second {
		return okStyle.Render(fit(" "+m.notice, m.width))
	}
	if m.filtersManage {
		return footerStyle.Render(fit(" "+m.tr(m.filtersHint()), m.width))
	}
	var hints string
	if m.menuFocus {
		hints = m.tr(" ↑↓ page · enter open · s start/stop · p proxy · i import · ? help · q quit")
	} else {
		hints = " 1-9/0 pages · tab next · s start/stop · p proxy · r reload · i import · o providers · ? help · q quit"
		switch m.page {
		case PageDashboard:
			hints = m.dashboardHint()
		case PageProxies:
			hints = " ←→ level · ↑↓ item · enter pin/select · t delay · T group · / search · F filters · S sort · f filter · J locate · a add · ? help"
		case PageConnections:
			hints = " ↑↓ select · enter details · / search · f filter · S sort · v group · R feed · x close · ? help"
		case PageLogs:
			hints = " ↑↓ scroll · / search · l levels · E export · f follow · c clear · ? help"
		case PageProfiles:
			hints = " enter activate · e edit · P preview · i import · l/L share link · u update · d delete · x scripts · ? help · q quit"
		case PageSettings:
			hints = " ↑↓ select · ←→/enter change · u update geo · ? help · q quit"
		case PageDNS:
			hints = " ↑↓ scroll · enter details · / search · F filter · c clear · f follow · e edit overrides"
		case PageRules:
			hints = m.rulesHint()
		case PageIP:
			hints = " enter outbound IP · c all services · t retry service · v manage · ↑↓ scroll · ? help · q quit"
		case PageProviders:
			hints = " a add · i import · e label · u url · s sync · p preview · J/K move · d remove · ? help · q quit"
		}
		back := " esc menu ·"
		switch m.page {
		case PageProxies, PageSettings:
		default:
			back = " ←/esc menu ·"
		}
		hints = m.tr(back) + m.tr(hints)
	}
	if m.scriptsMode {
		hints = m.tr(" ↑↓ select · enter use · a add · e edit · u update · d delete · c clear · esc close")
	}
	return footerStyle.Render(fit(hints, m.width))
}

func (m *Model) renderPage() string {
	if m.filtersManage {
		return m.renderFilters()
	}
	if m.editMode {
		return m.renderEdit()
	}
	if m.proxySearch {
		return m.renderProxySearch()
	}
	if m.memoryMode {
		return m.renderMemory()
	}
	if m.serviceManage {
		return m.renderServiceManage()
	}
	if m.createCustom {
		return m.renderCreateCustom()
	}
	if m.importMode {
		return m.renderImport()
	}
	if m.searchMode != "" {
		return m.renderSearch()
	}
	if m.shareLinkMode {
		return m.renderShareLink()
	}
	if m.scriptNameMode {
		return m.renderScriptName()
	}
	if m.scriptsMode {
		return m.renderScriptsOverlay()
	}
	if m.previewMode {
		return m.renderPreview()
	}
	if m.providersMode {
		return m.renderProvidersOverlay()
	}
	if m.help {
		return m.renderHelp()
	}
	if m.connDetail != nil {
		return m.renderConnectionDetail()
	}
	if m.dnsDetail != nil {
		return m.renderDNSDetail()
	}
	switch m.page {
	case PageDashboard:
		return m.renderDashboard()
	case PageProxies:
		return m.renderProxies()
	case PageConnections:
		return m.renderConnections()
	case PageLogs:
		return m.renderLogs()
	case PageProfiles:
		return m.renderProfiles()
	case PageSettings:
		return m.renderSettings()
	case PageDNS:
		return m.renderDNS()
	case PageRules:
		return m.renderRules()
	case PageIP:
		return m.renderIP()
	case PageProviders:
		return m.renderProviders()
	}
	return ""
}

func (m *Model) renderDashboard() string {
	status := m.tr("stopped")
	if m.running {
		status = m.tr("running")
	}
	profile := m.activeProfile
	if profile == "" {
		profile = m.tr("none")
	}
	listen := fmt.Sprintf("127.0.0.1:%d", m.settings.MixedPort)
	if m.settings.AllowLan {
		listen = fmt.Sprintf("0.0.0.0:%d", m.settings.MixedPort)
	}
	rows := [][2]string{
		{"STATUS", status},
		{"PROFILE", profile},
		{"LISTEN", listen},
		{"MODE", m.settings.Mode},
		{"LOG", m.settings.LogLevel},
		{"SYSTEM", m.onOff(m.settings.SystemProxy)},
		{"OUTBOUND", m.outboundSummary()},
		{"TRAFFIC", fmt.Sprintf("↑ %s/s   ↓ %s/s", format.Bytes(m.traffic.Up), format.Bytes(m.traffic.Down))},
		{"TOTAL", fmt.Sprintf("↑ %s   ↓ %s", format.Bytes(m.total.Up), format.Bytes(m.total.Down))},
		{"MEMORY", format.Bytes(int64(m.memory))},
		{"DATA", m.app.StorageDir()},
	}
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr("Overview")))
	builder.WriteString("\n\n")
	for index, row := range rows {
		label := fitPad(m.tr(row[0]), 10)
		value := fit(row[1], max(0, m.pageWidth()-14))
		if !m.menuFocus && index == m.dashIndex {
			builder.WriteString(selectionStyle.Render(fitPad("  "+label+"  "+value, m.pageWidth())))
		} else {
			builder.WriteString("  ")
			builder.WriteString(dimStyle.Render(label))
			builder.WriteString("  ")
			builder.WriteString(value)
		}
		builder.WriteString("\n")
	}
	builder.WriteString("\n")
	if len(m.trafficHistory) > 0 {
		upPeak, downPeak := m.trafficPeak()
		sparkWidth := max(6, (m.pageWidth()-24)/2)
		builder.WriteString("  " + dimStyle.Render(fitPad(m.tr("PEAK"), 4)) + "  " +
			fmt.Sprintf("↑ %s/s   ↓ %s/s", format.Bytes(upPeak), format.Bytes(downPeak)))
		builder.WriteString("\n")
		builder.WriteString("  " + dimStyle.Render(fitPad(m.tr("UP"), 4)) + "  " +
			fit(sparkline(m.trafficSeries(true), sparkWidth), sparkWidth) + "\n")
		builder.WriteString("  " + dimStyle.Render(fitPad(m.tr("DOWN"), 4)) + "  " +
			fit(sparkline(m.trafficSeries(false), sparkWidth), sparkWidth))
		builder.WriteString("\n")
	}
	if m.running {
		builder.WriteString(dimStyle.Render("  " + m.tr("s stop · r reload · i import · 2 proxies · 3 connections · 4 logs")))
	} else {
		builder.WriteString(okStyle.Render("  " + m.tr("Press s to start the core")))
		builder.WriteString(dimStyle.Render("  · " + m.tr("i import a profile")))
	}
	return builder.String()
}

func (m *Model) renderProxies() string {
	if len(m.allGroups) == 0 {
		return dimStyle.Render("  " + m.tr("No proxy groups loaded. Start the core with a profile that defines proxy groups."))
	}
	groupWidth := clamp(m.pageWidth()/3, 20, 40)
	nodeWidth := max(10, m.pageWidth()-groupWidth-4)
	height := max(4, m.bodyHeight()-2)

	groupMarker := "  "
	if m.proxyPane == proxyPaneGroups {
		groupMarker = "▸ "
	}
	title := m.tr("Groups")
	if m.proxyQuery != "" {
		title += " /" + m.proxyQuery
	}
	if m.proxyFilterPreset != "" {
		title += " · " + m.proxyFilterPreset
	}
	if m.proxySort != proxySortDefault {
		title += " · " + sortLabel(m.proxySort)
	}
	if m.hideTimeouts {
		title += " · hide timeouts"
	}
	var groups strings.Builder
	groups.WriteString(sectionTitle.Render(fit(groupMarker+title, groupWidth)))
	groups.WriteString("\n")
	visibleGroups := max(1, height-1)
	startGroup := 0
	if m.groupIndex >= visibleGroups {
		startGroup = m.groupIndex - visibleGroups + 1
	}
	endGroup := min(len(m.groups), startGroup+visibleGroups)
	for index := startGroup; index < endGroup; index++ {
		group := m.groups[index]
		typeTag := ""
		if group.Type != "" {
			typeTag = "[" + strings.ToLower(group.Type) + "]"
		}
		nameWidth := max(4, groupWidth-len(typeTag)-3)
		line := " " + fitPad(group.Name, nameWidth) + " " + dimStyle.Render(typeTag)
		if index == m.groupIndex {
			line = fitPad("> "+group.Name, groupWidth)
			if group.Type != "" {
				line = fitPad("> "+group.Name+" "+typeTag, groupWidth)
			}
			if m.proxyPane == proxyPaneGroups {
				line = selectionStyle.Render(line)
			} else {
				line = selectedStyle.Render(line)
			}
		}
		groups.WriteString(line)
		groups.WriteString("\n")
	}

	group := m.currentGroup()
	nodeMarker := "  "
	if m.proxyPane == proxyPaneNodes {
		nodeMarker = "▸ "
	}
	var nodes strings.Builder
	nodeTitle := nodeMarker + m.tr("Nodes")
	if group != nil {
		nodeTitle = nodeMarker + group.Name
		if group.Type != "" {
			nodeTitle += " [" + strings.ToLower(group.Type) + "]"
		}
		if group.Now != "" {
			nodeTitle += " → " + group.Now
		}
	}
	nodes.WriteString(sectionTitle.Render(fit(nodeTitle, nodeWidth)))
	nodes.WriteString("\n")
	nodes.WriteString(dimStyle.Render(fitPad("   "+m.tr("NAME"), nodeWidth-10) + m.tr("DELAY")))
	nodes.WriteString("\n")

	if group == nil || len(group.Nodes) == 0 {
		nodes.WriteString(dimStyle.Render("  " + m.tr("no nodes")))
		return lipgloss.JoinHorizontal(lipgloss.Top, groups.String(), "  ", nodes.String())
	}

	visible := max(1, height-2)
	start := 0
	if m.nodeIndex >= visible {
		start = m.nodeIndex - visible + 1
	}
	end := min(len(group.Nodes), start+visible)
	for index := start; index < end; index++ {
		item := group.Nodes[index]
		marker := "  "
		if index == m.nodeIndex {
			marker = "> "
		} else if item.Name == group.Now {
			marker = "● "
		} else if group.Fixed != "" && item.Name == group.Fixed {
			marker = "* "
		}
		delay := formatDelay(item.Delay, item.Tested)
		typeTag := ""
		if item.Type != "" {
			typeTag = "[" + strings.ToLower(item.Type) + "] "
		}
		name := item.Name
		if group.Fixed != "" && item.Name == group.Fixed {
			name += " pin"
		}
		nameWidth := max(8, nodeWidth-len(delay)-len(typeTag)-4)
		line := marker + fitPad(typeTag+name, nameWidth) + delay
		if item.Group {
			line = marker + fitPad("[group] "+name, nameWidth) + delay
		}
		if index == m.nodeIndex {
			line = fitPad(line, nodeWidth)
			if m.proxyPane == proxyPaneNodes {
				line = selectionStyle.Render(line)
			} else {
				line = selectedStyle.Render(line)
			}
		} else if item.Name == group.Now {
			line = okStyle.Render(line)
		}
		nodes.WriteString("  ")
		nodes.WriteString(line)
		nodes.WriteString("\n")
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, groups.String(), "  ", nodes.String())
}

func (m *Model) renderProxySearch() string {
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr("Filter proxies")))
	builder.WriteString("\n\n")
	builder.WriteString("  ")
	builder.WriteString(m.proxySearchBox.View())
	builder.WriteString("\n\n")
	builder.WriteString(dimStyle.Render(m.tr("  enter apply · esc clear · matches names and types")))
	return builder.String()
}

func (m *Model) renderMemory() string {
	stats := m.memoryStats
	rows := [][2]string{
		{"RSS", format.Bytes(int64(stats.Rss))},
		{"Heap in use", format.Bytes(int64(stats.HeapInuse))},
		{"Heap idle", format.Bytes(int64(stats.HeapIdle))},
		{"Stack in use", format.Bytes(int64(stats.StackInuse))},
		{"Runtime other", format.Bytes(int64(stats.RuntimeOther))},
	}
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr("Memory details")))
	builder.WriteString("\n\n")
	for _, row := range rows {
		builder.WriteString("  " + fitPad(m.tr(row[0]), 16) + "  " + row[1] + "\n")
	}
	if !m.memoryFreedAt.IsZero() {
		builder.WriteString("\n")
		if m.memoryFreed > 0 {
			builder.WriteString(okStyle.Render("  " + fmt.Sprintf("released %s at %s", format.Bytes(int64(m.memoryFreed)), m.memoryFreedAt.Format("15:04:05"))))
		} else {
			builder.WriteString(okStyle.Render("  " + m.tr("memory released")))
		}
	}
	builder.WriteString("\n\n")
	builder.WriteString(dimStyle.Render(m.tr("  r release memory · esc close")))
	return builder.String()
}

func (m *Model) renderServiceManage() string {
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr("Manage services")))
	builder.WriteString("\n\n")
	visible := max(1, m.bodyHeight()-4)
	start := 0
	if m.serviceManageIndex >= visible {
		start = m.serviceManageIndex - visible + 1
	}
	end := min(len(m.serviceManageOrder), start+visible)
	for index := start; index < end; index++ {
		id := m.serviceManageOrder[index]
		check := "[ ]"
		if !m.serviceManageDisabled[id] {
			check = "[x]"
		}
		line := "  " + check + " " + app.ServiceLabel(id)
		line = fit(line, m.pageWidth())
		if index == m.serviceManageIndex {
			line = selectionStyle.Render(fitPad(line, m.pageWidth()))
		}
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	builder.WriteString("\n")
	builder.WriteString(dimStyle.Render(m.tr("  space toggle · J/K move · esc save")))
	return builder.String()
}

func (m *Model) outboundSummary() string {
	if m.outboundInfo != nil {
		value := m.maskIP(m.outboundInfo.IP)
		if m.outboundInfo.CountryCode != "" {
			value += " (" + m.outboundInfo.CountryCode + ")"
		}
		return value
	}
	if m.outboundPending {
		return m.tr("checking...")
	}
	return "-"
}

func (m *Model) maskIP(ip string) string {
	if ip == "" {
		return "-"
	}
	if m.settings.HideIP {
		return "*****"
	}
	return ip
}

func (m *Model) trafficSeries(up bool) []int64 {
	values := make([]int64, 0, len(m.trafficHistory))
	for _, sample := range m.trafficHistory {
		if up {
			values = append(values, sample.Up)
		} else {
			values = append(values, sample.Down)
		}
	}
	return values
}

const sparkLevels = " .:-=+*#%@"

func sparkline(values []int64, width int) string {
	if width <= 0 {
		return ""
	}
	if len(values) > width {
		values = values[len(values)-width:]
	}
	var peak int64
	for _, value := range values {
		if value > peak {
			peak = value
		}
	}
	var builder strings.Builder
	for padding := width - len(values); padding > 0; padding-- {
		builder.WriteByte(' ')
	}
	for _, value := range values {
		level := 0
		if peak > 0 && value > 0 {
			level = int(float64(value)/float64(peak)*float64(len(sparkLevels)-1) + 0.5)
			if level == 0 {
				level = 1
			}
		}
		builder.WriteByte(sparkLevels[level])
	}
	return builder.String()
}
func (m *Model) renderLogs() string {
	if m.logMenu {
		return m.renderLogMenu()
	}
	title := fmt.Sprintf(
		" %s   %s: %s   %s: %s   %s: %d",
		m.tr("Logs"),
		m.tr("levels"),
		m.logLevelText(),
		m.tr("follow"),
		m.onOff(m.logFollow),
		m.tr("shown"),
		m.filteredLogsLen(),
	)
	if m.logSearch != "" {
		title += fmt.Sprintf("   %s: %s", m.tr("search"), m.logSearch)
	}
	if m.logOffset > 0 {
		title += fmt.Sprintf("   -%d", m.logOffset)
	}
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(fit(title, m.pageWidth())))
	builder.WriteString("\n")
	logs := m.filteredLogs()
	if len(logs) == 0 {
		message := m.tr("No logs yet.")
		if len(m.logs) > 0 {
			message = m.tr("No logs match the filter.")
		}
		builder.WriteString(dimStyle.Render("  " + message))
		return builder.String()
	}
	visible := max(1, m.bodyHeight()-2)
	end := len(logs) - m.logOffset
	if end > len(logs) {
		end = len(logs)
	}
	if end < 0 {
		end = 0
	}
	start := max(0, end-visible)
	for _, entry := range logs[start:end] {
		prefix := fmt.Sprintf("%s %-7s ", entry.Time.Format("15:04:05"), strings.ToUpper(entry.Level))
		line := fit(prefix+logText(entry), m.pageWidth())
		switch entry.Level {
		case "error":
			builder.WriteString(errorStyle.Render(line))
		case "warning", "warn":
			builder.WriteString(warnStyle.Render(line))
		case "debug":
			builder.WriteString(dimStyle.Render(line))
		default:
			builder.WriteString(line)
		}
		builder.WriteString("\n")
	}
	return builder.String()
}

func (m *Model) logLevelText() string {
	enabled := make([]string, 0, len(logLevelNames))
	for index, name := range logLevelNames {
		if m.logLevels[index] {
			enabled = append(enabled, name)
		}
	}
	if len(enabled) == 0 {
		return m.tr("none")
	}
	return strings.Join(enabled, ",")
}

func logText(entry logEntry) string {
	route := entry.Parsed.Route
	if route == nil {
		return entry.Payload
	}
	var builder strings.Builder
	if entry.Parsed.Tag != "" {
		builder.WriteString("[")
		builder.WriteString(entry.Parsed.Tag)
		builder.WriteString("] ")
	}
	builder.WriteString(route.Destination)
	if route.Error != "" {
		builder.WriteString(" error: ")
		builder.WriteString(route.Error)
		return builder.String()
	}
	builder.WriteString(" → ")
	builder.WriteString(route.Proxy)
	if route.Rule != "" {
		builder.WriteString(" rule ")
		builder.WriteString(route.Rule)
	}
	if route.Source != "" {
		builder.WriteString(" src ")
		builder.WriteString(route.Source)
		if route.SourceDetail != "" {
			builder.WriteString("(")
			builder.WriteString(route.SourceDetail)
			builder.WriteString(")")
		}
	}
	return builder.String()
}

func (m *Model) renderLogMenu() string {
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(fit(
		" "+m.tr("Log levels")+"   "+m.tr("↑↓ level · enter toggle · a all · n default · esc close"),
		m.pageWidth(),
	)))
	builder.WriteString("\n\n")
	for index, name := range logLevelNames {
		mark := "[ ]"
		if m.logLevels[index] {
			mark = "[x]"
		}
		line := fmt.Sprintf("  %s %-8s", mark, name)
		line = fit(line, m.pageWidth())
		if index == m.logMenuRow {
			line = selectionStyle.Render(fitPad(line, m.pageWidth()))
		}
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	return builder.String()
}

func (m *Model) renderProfiles() string {
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr("Profiles")))
	builder.WriteString("\n")
	if len(m.profiles) == 0 {
		builder.WriteString(dimStyle.Render("  " + m.tr("No profiles yet. Press i to import a subscription, or c to create a custom profile.")))
		return builder.String()
	}
	visible := max(1, m.bodyHeight()-3)
	start := 0
	if m.profileIndex >= visible {
		start = m.profileIndex - visible + 1
	}
	end := min(len(m.profiles), start+visible)
	for index := start; index < end; index++ {
		profile := m.profiles[index]
		marker := "  "
		if profile.Name == m.activeProfile {
			marker = "* "
		}
		origin := profile.URL
		if profile.Custom {
			origin = m.tr("custom")
		} else if origin == "" {
			origin = m.tr("local")
		} else if parsed, err := url.Parse(origin); err == nil {
			origin = parsed.Host
		}
		updated := ""
		if !profile.Updated.IsZero() {
			updated = profile.Updated.Format("2006-01-02 15:04")
		}
		nameWidth := clamp(m.pageWidth()/5, 10, 24)
		originWidth := clamp(m.pageWidth()/5, 8, 20)
		usage := format.Usage(profile.Upload, profile.Download, profile.Total)
		usageWidth := max(8, m.pageWidth()-(2+nameWidth+1+originWidth+1+16+2+1+10))
		line := marker + fitPad(profile.Name, nameWidth) + " " +
			fitPad(origin, originWidth) + " " + fitPad(updated, 16) + "  " +
			fitPad(usage, usageWidth) + " " + format.Expire(profile.Expire)
		line = fit(line, m.pageWidth())
		if index == m.profileIndex {
			line = selectionStyle.Render(fitPad(line, m.pageWidth()))
		} else if profile.Name == m.activeProfile {
			line = okStyle.Render(line)
		}
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	if profile := m.currentProfile(); profile != nil && !profile.Custom {
		extend := profile.ExtendType
		if extend == "" {
			extend = m.tr("standard")
		}
		line := "  " + m.tr("extend") + ": " + extend
		switch {
		case profile.ScriptID == "" && profile.ExtendType == catalog.ExtendTypeScript:
			line += " · " + m.tr("no script selected")
		case profile.ScriptID != "":
			label := profile.ScriptLabel
			if label == "" {
				label = profile.ScriptID
			}
			line += " · " + m.tr("script") + ": " + label
		}
		builder.WriteString(dimStyle.Render(fit(line, m.pageWidth())))
	}
	return builder.String()
}

func (m *Model) renderScriptName() string {
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr("Script label:")))
	builder.WriteString("\n\n")
	builder.WriteString("  " + m.scriptInput.View())
	builder.WriteString("\n\n")
	builder.WriteString(dimStyle.Render(m.tr("  enter create · esc cancel")))
	return builder.String()
}

func (m *Model) renderScriptsOverlay() string {
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr("Scripts")))
	builder.WriteString("\n\n")
	if len(m.scripts) == 0 {
		builder.WriteString(dimStyle.Render("  " + m.tr("No scripts yet. Press a to create a script.")))
		return builder.String()
	}
	visible := max(1, m.bodyHeight()-5)
	start := 0
	if m.scriptIndex >= visible {
		start = m.scriptIndex - visible + 1
	}
	end := min(len(m.scripts), start+visible)
	selectedID := ""
	if profile := m.currentProfile(); profile != nil {
		selectedID = profile.ScriptID
	}
	labelWidth := clamp(m.pageWidth()/4, 12, 28)
	updatedWidth := 16
	urlWidth := max(8, m.pageWidth()-labelWidth-updatedWidth-5)
	for index := start; index < end; index++ {
		script := m.scripts[index]
		marker := "  "
		if script.ID == selectedID {
			marker = "* "
		}
		updated := ""
		if !script.Updated.IsZero() {
			updated = script.Updated.Format("01-02 15:04")
		}
		line := marker + fitPad(script.Label, labelWidth) + " " +
			fitPad(updated, updatedWidth) + " " + fitPad(script.URL, urlWidth)
		line = fit(line, m.pageWidth())
		if index == m.scriptIndex {
			line = selectionStyle.Render(fitPad(line, m.pageWidth()))
		}
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	builder.WriteString(dimStyle.Render(fmt.Sprintf("  "+m.tr("%d scripts"), len(m.scripts))))
	return builder.String()
}

func (m *Model) renderProviders() string {
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr("Rule providers")))
	builder.WriteString("\n")
	if len(m.ruleProviders) == 0 {
		builder.WriteString(dimStyle.Render("  " + m.tr("No rule providers yet. Press a to add a URL, i to import a file, o for runtime providers.")))
		if labels := m.profileProviderLabels(); len(labels) > 0 {
			builder.WriteString("\n")
			builder.WriteString(dimStyle.Render(fit("  subscription providers: "+strings.Join(labels, ", "), m.pageWidth())))
		}
		return builder.String()
	}
	visible := max(1, m.bodyHeight()-3)
	start := 0
	if m.ruleProviderIndex >= visible {
		start = m.ruleProviderIndex - visible + 1
	}
	end := min(len(m.ruleProviders), start+visible)
	labelWidth := clamp(m.pageWidth()/5, 12, 26)
	behaviorWidth := 10
	formatWidth := 8
	urlWidth := max(10, m.pageWidth()-labelWidth-behaviorWidth-formatWidth-5)
	for index := start; index < end; index++ {
		provider := m.ruleProviders[index]
		line := "  " + fitPad(provider.Label, labelWidth) + " " +
			fitPad(provider.Behavior, behaviorWidth) + " " +
			fitPad(provider.Format, formatWidth) + " " +
			fitPad(provider.URL, urlWidth)
		line = fit(line, m.pageWidth())
		if index == m.ruleProviderIndex {
			line = selectionStyle.Render(fitPad(line, m.pageWidth()))
		}
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	builder.WriteString(dimStyle.Render(fmt.Sprintf("  %d rule providers", len(m.ruleProviders))))
	if labels := m.profileProviderLabels(); len(labels) > 0 {
		builder.WriteString("\n")
		builder.WriteString(dimStyle.Render(fit("  subscription providers: "+strings.Join(labels, ", "), m.pageWidth())))
	}
	return builder.String()
}

func (m *Model) profileProviderLabels() []string {
	labels := make([]string, 0, len(m.profiles))
	for _, profile := range m.profiles {
		if !profile.Custom {
			labels = append(labels, profile.Name)
		}
	}
	return labels
}

func (m *Model) renderProvidersOverlay() string {
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr("External providers")))
	builder.WriteString("\n\n")
	if len(m.externalProviders) == 0 {
		builder.WriteString(dimStyle.Render("  " + m.tr("No runtime providers. Start the core with a profile that declares providers.")))
		return builder.String()
	}
	visible := max(1, m.bodyHeight()-5)
	start := 0
	if m.providerIndex >= visible {
		start = m.providerIndex - visible + 1
	}
	end := min(len(m.externalProviders), start+visible)
	nameWidth := clamp(m.pageWidth()/4, 14, 32)
	for index := start; index < end; index++ {
		provider := m.externalProviders[index]
		updated := ""
		if !provider.UpdateAt.IsZero() {
			updated = provider.UpdateAt.Format("01-02 15:04")
		}
		line := "  " + fitPad(provider.Name, nameWidth) + " " +
			fitPad(provider.Type, 8) + " " + fitPad(provider.VehicleType, 8) +
			fmt.Sprintf(" %-5d %s", provider.Count, updated)
		line = fit(line, m.pageWidth())
		if index == m.providerIndex {
			line = selectionStyle.Render(fitPad(line, m.pageWidth()))
		}
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	builder.WriteString("\n")
	builder.WriteString(dimStyle.Render(m.tr("  ↑↓ select · u update · s sideload · p preview · r reload · esc close")))
	return builder.String()
}

func (m *Model) previewPageSize() int {
	return max(1, m.bodyHeight()-4)
}

func (m *Model) renderPreview() string {
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr(m.previewTitle)))
	builder.WriteString("\n\n")
	lines := strings.Split(m.previewText, "\n")
	limit := m.previewPageSize()
	start := min(max(0, m.previewOffset), max(0, len(lines)-1))
	end := min(len(lines), start+limit)
	for _, line := range lines[start:end] {
		builder.WriteString(fit(line, m.pageWidth()))
		builder.WriteString("\n")
	}
	builder.WriteString(dimStyle.Render(fmt.Sprintf(
		m.tr("  ↑↓ scroll · g/G top/bottom · esc close · %d/%d"),
		min(end, len(lines)),
		len(lines),
	)))
	return builder.String()
}

func (m *Model) renderShareLink() string {
	title := "Import share link"
	help := "  Paste one or more vmess/vless/ss/trojan links:"
	if m.shareLinkTarget != "" {
		title = "Add share link to " + m.shareLinkTarget
		help = "  Paste a vmess/vless/ss/trojan link to add or replace a proxy:"
	}
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr(title)))
	builder.WriteString("\n\n")
	builder.WriteString(m.tr(help) + "\n\n")
	builder.WriteString("  ")
	builder.WriteString(m.shareInput.View())
	builder.WriteString("\n\n")
	builder.WriteString(dimStyle.Render(m.tr("  enter import · esc cancel")))
	return builder.String()
}

func (m *Model) renderCreateCustom() string {
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr("New custom profile")))
	builder.WriteString("\n\n")
	builder.WriteString("  " + m.tr("Name for the structured profile:") + "\n\n")
	builder.WriteString("  ")
	builder.WriteString(m.importInput.View())
	builder.WriteString("\n\n")
	builder.WriteString(dimStyle.Render(m.tr("  enter create · esc cancel")))
	return builder.String()
}

func (m *Model) renderImport() string {
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr("Import profile")))
	builder.WriteString("\n\n")
	builder.WriteString(m.tr("  Enter a subscription URL or a local YAML path:") + "\n\n")
	builder.WriteString("  ")
	builder.WriteString(m.importInput.View())
	builder.WriteString("\n\n")
	builder.WriteString(dimStyle.Render(m.tr("  enter import · esc cancel")))
	return builder.String()
}

func (m *Model) renderSearch() string {
	title := "conn_search"
	switch m.searchMode {
	case "dns":
		title = "dns_search"
	case "logs":
		title = "log_search"
	}
	title = m.tr(title)
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + title))
	builder.WriteString("\n\n")
	builder.WriteString("  ")
	builder.WriteString(m.searchInput.View())
	builder.WriteString("\n\n")
	builder.WriteString(dimStyle.Render(m.tr("  enter search · esc cancel")))
	return builder.String()
}

func (m *Model) renderSettings() string {
	rows := m.settingRows()
	if len(rows) == 0 {
		return ""
	}
	if m.settingIndex >= len(rows) {
		m.settingIndex = len(rows) - 1
	}
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr("Settings")))
	builder.WriteString("\n\n")
	visible := max(1, m.bodyHeight()-4)
	start := 0
	if m.settingIndex >= visible {
		start = m.settingIndex - visible + 1
	}
	end := min(len(rows), start+visible)
	for index := start; index < end; index++ {
		row := rows[index]
		line := "  " + fitPad(m.tr(row.label), 24) + "  " + row.display(m, m.settings)
		line = fit(line, m.pageWidth())
		if index == m.settingIndex {
			line = selectionStyle.Render(fitPad(line, m.pageWidth()))
		}
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	builder.WriteString("\n")
	builder.WriteString(dimStyle.Render(fmt.Sprintf(
		"  %d/%d  ← → adjust · enter edit · yaml rows open $EDITOR",
		m.settingIndex+1,
		len(rows),
	)))
	if m.settings.Tun {
		builder.WriteString("\n")
		builder.WriteString(warnStyle.Render("  " + m.tr("TUN uses the privileged helper; check it with: flclash-tui helper status")))
	}
	return builder.String()
}

func (m *Model) renderEdit() string {
	labels := map[string]string{
		"mixed-port":                  "Mixed port",
		"http-port":                   "HTTP port",
		"socks-port":                  "SOCKS port",
		"redir-port":                  "Redir port",
		"tproxy-port":                 "Tproxy port",
		"auth-username":               "Account",
		"auth-password":               "Password",
		"external-controller-address": "Controller address",
		"external-controller-secret":  "Controller secret",
		"interface-name":              "Interface name",
		"keep-alive-idle":             "Keep-alive idle (seconds)",
		"keep-alive-interval":         "Keep-alive interval (seconds)",
		"routing-mark":                "Routing mark",
		"test-url":                    "Test URL",
		"delay-timeout":               "Delay timeout (ms)",
		"update-interval":             "Update interval (hours)",
		"geo-update-interval":         "Geo update interval (hours)",
		"geoip-url":                   "GeoIP URL",
		"geosite-url":                 "GeoSite URL",
		"mmdb-url":                    "MMDB URL",
		"asn-url":                     "ASN URL",
		"webdav-interval":             "WebDAV interval (hours)",
		"rule_provider_add_label":     "Rule provider label",
		"rule_provider_add_url":       "Rule provider URL",
		"rule_provider_import_label":  "Rule provider label",
		"rule_provider_import_path":   "Rule provider file path",
		"rule_provider_edit_label":    "Rule provider label",
		"rule_provider_edit_url":      "Rule provider URL",
		"provider_sideload_path":      "Provider payload file",
	}
	label := labels[m.editField]
	if label == "" {
		label = m.editField
	}
	label = m.tr(label)
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr("Edit") + " " + label))
	builder.WriteString("\n\n")
	builder.WriteString("  ")
	builder.WriteString(m.editInput.View())
	builder.WriteString("\n\n")
	builder.WriteString(dimStyle.Render(m.tr("  enter save · esc cancel")))
	return builder.String()
}

func (m *Model) renderHelp() string {
	lines := []string{
		"Navigation",
		"  1-9 / tab / shift+tab   jump to a page",
		"  ↑ ↓ / j k               menu: switch page",
		"  enter / →               open the page / next level",
		"  ←                       back one level (menu from a list page)",
		"  esc                     back to the menu",
		"  ↑ ↓ / j k               move selection inside a page",
		"  ← → / h l               adjust a setting (Settings page)",
		"  ? / esc                 close this help",
		"",
		"Core",
		"  s                       start / stop",
		"  p                       system proxy on / off",
		"  r                       reload active profile",
		"  i                       import profile (URL or file)",
		"  b                       upload a WebDAV backup",
		"",
		"Dashboard",
		"  enter / →               focus the overview rows",
		"  ↑ ↓ / j k               select a row",
		"  enter                   change the selected row",
		"",
		"Proxies",
		"  ← → / h l               menu / groups / nodes level",
		"  ↑ ↓ / j k               select group or node",
		"  enter                   open nodes / select node",
		"  t / T                   test node / group",
		"  y                       show the node's share link",
		"",
		"Connections",
		"  /                       search",
		"  f / S / v               filter / sort / group menus",
		"  R                       switch live / recent requests",
		"  enter                   open connection details",
		"  x / X                   close selected / all",
		"",
		"Logs",
		"  /                       search",
		"  l                       toggle exact levels",
		"  E                       export the visible logs",
		"  c / f                   clear / follow",
		"",
		"DNS",
		"  ↑ ↓ / j k               scroll",
		"  enter                   open details",
		"  / / F                   search / filter menu",
		"  c / f                   clear / follow",
		"  e                       edit the active profile's DNS overrides",
		"",
		"Rules",
		"  ↑ ↓ / j k               scroll",
		"  g / G                   first / last",
		"",
		"IP quality",
		"  enter                   check outbound IP",
		"  c                       check streaming services",
		"  ↑ ↓ / j k               scroll services",
		"",
		"Profiles",
		"  enter / e / u / U / d   activate / edit / update / update all / delete",
		"  K / J                   move the selected profile up / down",
		"  c                       create a custom profile",
		"  l                       import a share link",
		"  L                       add or replace a proxy in the selected custom profile",
		"",
		"Providers",
		"  a / i / e / u           add / import / edit label / edit URL",
		"  s / p / J / K / d       sync / preview / move / remove",
		"  o                       runtime external providers overlay",
		"",
		"Settings",
		"  ↑ ↓ / j k               select setting",
		"  ← → / enter             change / edit",
		"  u                       update geo databases",
		"",
		"Filter presets",
		"  F (Proxies)             open the filter preset manager",
		"  ↑ ↓ / j k               select a preset",
		"  enter / e / a / d       edit / add / delete",
		"  J / K                   move the preset down / up",
		"  i / c                   insert into proxy filter / copy regex",
		"",
		"  q / ctrl+c / ctrl+d     quit",
	}
	return sectionTitle.Render(" "+m.tr("Help")) + "\n\n" + strings.Join(m.translateLines(lines), "\n")
}

func (m *Model) translateLines(lines []string) []string {
	translated := make([]string, len(lines))
	for index, line := range lines {
		translated[index] = m.tr(line)
	}
	return translated
}

func (m *Model) onOff(value bool) string {
	if value {
		return m.tr("on")
	}
	return m.tr("off")
}

func formatDelay(value int32, tested bool) string {
	if !tested {
		return "-"
	}
	switch value {
	case -1:
		return "timeout"
	case -2, 0:
		return "failed"
	default:
		return fmt.Sprintf("%dms", value)
	}
}

func chainText(chains []string) string {
	if len(chains) == 0 {
		return "-"
	}
	return strings.Join(chains, " > ")
}

func ruleText(rule, payload string) string {
	if payload != "" {
		return rule + "(" + payload + ")"
	}
	if rule == "" {
		return "-"
	}
	return rule
}

func fit(value string, width int) string {
	return padRight(truncate(value, width), width)
}

func fitPad(value string, width int) string {
	return padRight(truncate(value, width), width)
}

func truncate(value string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(value) <= width {
		return value
	}
	var builder strings.Builder
	for _, char := range value {
		if lipgloss.Width(builder.String()+string(char)) > width-1 {
			break
		}
		builder.WriteRune(char)
	}
	return builder.String() + "…"
}

func padRight(value string, width int) string {
	padding := width - lipgloss.Width(value)
	if padding <= 0 {
		return value
	}
	return value + strings.Repeat(" ", padding)
}

func clamp(value, minimum, maximum int) int {
	if value < minimum {
		return minimum
	}
	if value > maximum {
		return maximum
	}
	return value
}
