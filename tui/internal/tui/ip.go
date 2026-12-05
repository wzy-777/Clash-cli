package tui

import (
	"fmt"

	"core"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/wzy-777/Clash-cli/tui/internal/app"
	"github.com/wzy-777/Clash-cli/tui/internal/ipquality"
)

func (m *Model) renderIP() string {
	var builder strings.Builder
	builder.WriteString(sectionTitle.Render(" " + m.tr("IP quality")))
	builder.WriteString("\n\n")
	target := m.ipTarget
	if target == "" {
		target = m.tr("current route")
	}
	builder.WriteString("  " + fitPad(m.tr("target"), 9) + target)
	if !m.ipCheckedAt.IsZero() {
		builder.WriteString(dimStyle.Render("   " + m.tr("checked") + " " + m.ipCheckedAt.Format("15:04:05")))
	}
	builder.WriteString("\n\n")
	builder.WriteString(m.renderOutboundIP())
	builder.WriteString("\n\n")
	builder.WriteString(sectionTitle.Render(" " + m.tr("Services")))
	builder.WriteString("\n")
	builder.WriteString(m.renderServices())
	return builder.String()
}

func (m *Model) renderOutboundIP() string {
	if m.ipResult == nil {
		return dimStyle.Render("  " + m.tr("enter checks the outbound IP of the selected proxy"))
	}
	result := m.ipResult
	if result.Error != "" {
		return errorStyle.Render(fit("  "+m.tr("outbound IP")+": "+result.Error, m.pageWidth()))
	}
	info := m.ipInfo
	if info == nil {
		info = ipquality.ParseResult(result)
	}
	if info == nil {
		body := strings.Join(strings.Fields(result.Body), " ")
		if m.settings.HideIP {
			body = "*****"
		}
		return "  " + fitPad(m.tr("source"), 9) + fit(result.Url, max(0, m.pageWidth()-12)) + "\n" +
			"  " + fitPad(m.tr("body"), 9) + fit(body, max(0, m.pageWidth()-12))
	}
	var builder strings.Builder
	country := info.CountryCode
	if country == "" {
		country = "-"
	}
	rows := [][2]string{
		{"IP", m.maskIP(info.IP)},
		{"Country", country},
		{"Type", string(m.ipQualityType())},
		{"Level", string(m.ipQualityLevel())},
		{"Org", m.ipQualityOrganization()},
		{"ASN", m.ipQualityASN()},
		{"Flags", m.ipQualityFlags()},
		{"Source", m.ipQualitySource()},
		{"Delay", fmt.Sprintf("%d ms", result.Delay)},
		{"Chains", chainText(result.Chains)},
	}
	for _, row := range rows {
		builder.WriteString("  " + fitPad(m.tr(row[0]), 9) + fit(row[1], max(0, m.pageWidth()-12)) + "\n")
	}
	if m.ipQualityErr != "" {
		builder.WriteString(dimStyle.Render(fit("  "+m.tr("quality")+": "+m.ipQualityErr, m.pageWidth())))
	}
	return strings.TrimRight(builder.String(), "\n")
}

func (m *Model) ipQualityType() string {
	if m.ipQuality == nil {
		return "-"
	}
	return string(m.ipQuality.Type)
}

func (m *Model) ipQualityLevel() string {
	if m.ipQuality == nil {
		return "-"
	}
	return string(m.ipQuality.Level())
}

func (m *Model) ipQualityOrganization() string {
	if m.ipQuality == nil || m.ipQuality.Organization == "" {
		return "-"
	}
	return m.ipQuality.Organization
}

func (m *Model) ipQualityASN() string {
	if m.ipQuality == nil || m.ipQuality.ASN == 0 {
		return "-"
	}
	return fmt.Sprintf("AS%d", m.ipQuality.ASN)
}

func (m *Model) ipQualityFlags() string {
	if m.ipQuality == nil {
		return "-"
	}
	flags := m.ipQuality.Flags()
	if len(flags) == 0 {
		return m.tr("none")
	}
	return strings.Join(flags, ", ")
}

func (m *Model) ipQualitySource() string {
	if m.ipQuality == nil {
		if m.ipResult != nil {
			return m.ipResult.Url
		}
		return "-"
	}
	return m.ipQuality.Source
}

func (m *Model) renderServices() string {
	if len(m.ipServices) == 0 {
		return dimStyle.Render("  " + m.tr("press c to check streaming and AI services through the selected proxy"))
	}
	serviceWidth := 15
	statusWidth := 17
	regionWidth := 7
	delayWidth := 9
	routeWidth := max(8, m.pageWidth()-serviceWidth-statusWidth-regionWidth-delayWidth-6)
	header := fitPad(m.tr("SERVICE"), serviceWidth) + " " +
		fitPad(m.tr("STATUS"), statusWidth) + " " +
		fitPad(m.tr("REGION"), regionWidth) + " " +
		fitPad(m.tr("DELAY"), delayWidth) + " " +
		fitPad(m.tr("ROUTE"), routeWidth)
	var builder strings.Builder
	builder.WriteString(dimStyle.Render(fit(header, m.pageWidth())))
	builder.WriteString("\n")
	visible := max(3, m.bodyHeight()-15)
	start := 0
	if m.ipIndex >= visible {
		start = m.ipIndex - visible + 1
	}
	end := min(len(m.ipServices), start+visible)
	for index := start; index < end; index++ {
		item := m.ipServices[index]
		region := item.Region
		if region == "" {
			region = "-"
		}
		delay := "-"
		if item.Delay > 0 {
			delay = fmt.Sprintf("%d ms", item.Delay)
		}
		route := m.serviceRoute(item)
		line := "  " + fitPad(app.ServiceLabel(item.Name), serviceWidth) + " " +
			fitPad(m.serviceStatusText(item.Status), statusWidth) + " " +
			fitPad(region, regionWidth) + " " +
			fitPad(delay, delayWidth) + " " +
			fitPad(route, routeWidth)
		line = fit(line, m.pageWidth())
		if index == m.ipIndex {
			line = selectionStyle.Render(fitPad(line, m.pageWidth()))
		}
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	if m.ipIndex >= 0 && m.ipIndex < len(m.ipServices) {
		item := m.ipServices[m.ipIndex]
		builder.WriteString("\n")
		builder.WriteString(dimStyle.Render("  " + m.tr("chain") + ": " + chainText(item.Chains)))
		if info := m.serviceInfo(item); info != nil {
			builder.WriteString(dimStyle.Render("   " + m.tr("ip") + ": " + m.maskIP(info.IP)))
			if info.CountryCode != "" {
				builder.WriteString(dimStyle.Render(" (" + info.CountryCode + ")"))
			}
		}
		builder.WriteString("\n")
		builder.WriteString(dimStyle.Render(fit("  "+m.tr("hits")+": "+hitsText(item), m.pageWidth())))
	}
	return builder.String()
}

func (m *Model) serviceRoute(item core.ServiceCheckItem) string {
	node := ""
	if len(item.Chains) > 0 {
		node = item.Chains[0]
	}
	if info := m.serviceInfo(item); info != nil {
		if node == "" {
			node = info.IP
		}
		return node + " " + m.maskIP(info.IP)
	}
	if node != "" {
		return node
	}
	return "-"
}

func (m *Model) serviceInfo(item core.ServiceCheckItem) *ipquality.Info {
	if len(item.Chains) == 0 {
		return nil
	}
	return m.serviceInfos[item.Chains[0]]
}

func hitsText(item core.ServiceCheckItem) string {
	if len(item.Hits) == 0 {
		return "-"
	}
	parts := make([]string, 0, len(item.Hits))
	for _, hit := range item.Hits {
		text := hit.Host
		if hit.Exit != "" {
			text += " > " + hit.Exit
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, "; ")
}

func (m *Model) serviceStatusText(status string) string {
	switch status {
	case "available", "originals-only":
		return okStyle.Render(m.tr(status))
	case "restricted", "unsupported-region", "coming-soon", "disallowed-isp":
		return warnStyle.Render(m.tr(status))
	case "unavailable", "blocked", "timeout", "failed":
		return errorStyle.Render(m.tr(status))
	default:
		return dimStyle.Render(m.tr(status))
	}
}

func (m *Model) handleIPKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "up", "k":
		if m.ipIndex > 0 {
			m.ipIndex--
		}
	case "down", "j":
		if m.ipIndex < len(m.ipServices)-1 {
			m.ipIndex++
		}
	case "left", "h":
		m.menuFocus = true
	case "g":
		m.ipIndex = 0
	case "G":
		m.ipIndex = max(0, len(m.ipServices)-1)
	case "enter":
		m.ipTarget = m.currentNodeName()
		m.busy = "checking outbound IP"
		return m, m.outboundIPCmd(m.ipTarget)
	case "c":
		names := app.EnabledServiceIDs(m.settings.ServiceOrder, m.settings.DisabledServices)
		if len(names) == 0 {
			m.err = "no services are enabled"
			return m, nil
		}
		m.ipTarget = m.currentNodeName()
		m.busy = "checking services"
		return m, m.serviceCheckCmd(m.ipTarget, names)
	case "t":
		if m.ipIndex >= 0 && m.ipIndex < len(m.ipServices) {
			item := m.ipServices[m.ipIndex]
			m.ipTarget = m.currentNodeName()
			m.busy = "checking " + app.ServiceLabel(item.Name)
			return m, m.serviceCheckCmd(m.ipTarget, []string{item.Name})
		}
	case "v":
		m.startServiceManage()
	}
	return m, nil
}

func (m *Model) outboundIPCmd(target string) tea.Cmd {
	return func() tea.Msg {
		result, err := m.app.OutboundIP(target, app.DefaultOutboundIPSources, 10000)
		return ipResultMsg{result: result, err: err}
	}
}

func (m *Model) serviceCheckCmd(target string, names []string) tea.Cmd {
	return func() tea.Msg {
		items, err := m.app.ServiceCheck(target, names, 10000)
		return servicesResultMsg{items: items, err: err}
	}
}
