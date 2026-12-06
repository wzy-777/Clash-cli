package tui

import (
	"fmt"
	"os"
	"strconv"

	tea "github.com/charmbracelet/bubbletea"
	"gopkg.in/yaml.v3"

	"github.com/wzy-777/Clash-cli/tui/internal/app"
)

type settingKind int

const (
	settingToggle settingKind = iota
	settingCycle
	settingText
	settingEditor
)

type settingRow struct {
	label    string
	key      string
	kind     settingKind
	options  []string
	display  func(*Model, app.Settings) string
	current  func(app.Settings) string
	enabled  func(app.Settings) bool
	document func(app.Settings) []byte
}

func toggleRow(label, key string, enabled func(app.Settings) bool) settingRow {
	return settingRow{
		label:   label,
		key:     key,
		kind:    settingToggle,
		enabled: enabled,
		display: func(m *Model, settings app.Settings) string {
			return m.onOff(enabled(settings))
		},
	}
}

func cycleRow(label, key string, options []string, current func(app.Settings) string) settingRow {
	return settingRow{
		label:   label,
		key:     key,
		kind:    settingCycle,
		options: options,
		display: func(_ *Model, settings app.Settings) string {
			return current(settings)
		},
		current: current,
	}
}

func textRow(label, key string, current func(app.Settings) string, display func(app.Settings) string) settingRow {
	if display == nil {
		display = current
	}
	return settingRow{
		label:   label,
		key:     key,
		kind:    settingText,
		display: func(_ *Model, settings app.Settings) string { return display(settings) },
		current: current,
	}
}

func editorRow(label, key string, value func(app.Settings) any) settingRow {
	return settingRow{
		label: label,
		key:   key,
		kind:  settingEditor,
		display: func(_ *Model, _ app.Settings) string {
			return "edit"
		},
		document: func(settings app.Settings) []byte {
			data, err := yaml.Marshal(value(settings))
			if err != nil {
				return nil
			}
			return data
		},
	}
}

func (m *Model) settingRows() []settingRow {
	secretDisplay := func(settings app.Settings) string {
		if settings.ExternalControllerSecret == "" {
			return "empty"
		}
		return "set"
	}
	passwordDisplay := func(settings app.Settings) string {
		if settings.AuthPassword == "" {
			return "empty"
		}
		return "set"
	}
	return []settingRow{
		textRow("Mixed port", "mixed-port", func(s app.Settings) string { return strconv.Itoa(s.MixedPort) }, nil),
		textRow("HTTP port", "http-port", func(s app.Settings) string { return strconv.Itoa(s.HTTPPort) }, nil),
		textRow("SOCKS port", "socks-port", func(s app.Settings) string { return strconv.Itoa(s.SocksPort) }, nil),
		textRow("Redir port", "redir-port", func(s app.Settings) string { return strconv.Itoa(s.RedirPort) }, nil),
		textRow("Tproxy port", "tproxy-port", func(s app.Settings) string { return strconv.Itoa(s.TProxyPort) }, nil),
		toggleRow("Authentication", "authentication", func(s app.Settings) bool { return s.Authentication }),
		textRow("Account", "auth-username", func(s app.Settings) string { return s.AuthUsername }, nil),
		textRow("Password", "auth-password", func(s app.Settings) string { return s.AuthPassword }, passwordDisplay),
		toggleRow("External controller", "external-controller", func(s app.Settings) bool { return s.ExternalController }),
		textRow("Controller address", "external-controller-address", func(s app.Settings) string { return s.ExternalControllerAddress }, nil),
		textRow("Controller secret", "external-controller-secret", func(s app.Settings) string { return s.ExternalControllerSecret }, secretDisplay),
		toggleRow("Serve dashboard", "external-ui", func(s app.Settings) bool { return s.ExternalUI }),
		cycleRow("Mode", "mode", []string{"rule", "global", "direct"}, func(s app.Settings) string { return s.Mode }),
		cycleRow("Log level", "log-level", []string{"debug", "info", "warning", "error"}, func(s app.Settings) string { return s.LogLevel }),
		cycleRow("Find process mode", "find-process-mode", []string{"off", "strict", "always"}, func(s app.Settings) string { return s.FindProcessMode }),
		toggleRow("Close connections on change", "close-connections-on-change", func(s app.Settings) bool { return s.CloseConnectionsOnChange }),
		toggleRow("Only statistics proxy", "only-statistics-proxy", func(s app.Settings) bool { return s.OnlyStatisticsProxy }),
		toggleRow("Allow LAN", "allow-lan", func(s app.Settings) bool { return s.AllowLan }),
		toggleRow("IPv6", "ipv6", func(s app.Settings) bool { return s.IPv6 }),
		toggleRow("TUN", "tun", func(s app.Settings) bool { return s.Tun }),
		cycleRow("TUN stack", "tun-stack", []string{"gvisor", "system", "mixed", "mips"}, func(s app.Settings) string { return s.TunStack }),
		cycleRow("Interface mode", "interface-name-mode", []string{"clear", "follow", "custom"}, func(s app.Settings) string { return s.InterfaceNameMode }),
		textRow("Interface name", "interface-name", func(s app.Settings) string { return s.InterfaceName }, nil),
		toggleRow("Bypass private route", "bypass-private-route", func(s app.Settings) bool { return s.BypassPrivateRoute }),
		toggleRow("Disable keep-alive", "disable-keep-alive", func(s app.Settings) bool { return s.DisableKeepAlive }),
		textRow("Keep-alive idle", "keep-alive-idle", func(s app.Settings) string { return strconv.Itoa(s.KeepAliveIdle) }, nil),
		textRow("Keep-alive interval", "keep-alive-interval", func(s app.Settings) string { return strconv.Itoa(s.KeepAliveInterval) }, nil),
		textRow("Routing mark", "routing-mark", func(s app.Settings) string { return strconv.Itoa(s.RoutingMark) }, nil),
		editorRow("Bypass domains", "bypass-domain", func(s app.Settings) any { return s.BypassDomain }),
		toggleRow("System proxy", "system-proxy", func(s app.Settings) bool { return s.SystemProxy }),
		toggleRow("Hide IP", "hide-ip", func(s app.Settings) bool { return s.HideIP }),
		{
			label: "Filters",
			key:   "filters",
			kind:  settingToggle,
			display: func(m *Model, settings app.Settings) string {
				return fmt.Sprintf("%d %s", len(settings.Filters), m.tr("presets"))
			},
		},
		{
			label: "Services",
			key:   "services",
			kind:  settingToggle,
			display: func(_ *Model, settings app.Settings) string {
				enabled := len(app.EnabledServiceIDs(settings.ServiceOrder, settings.DisabledServices))
				return fmt.Sprintf("%d/%d enabled", enabled, len(app.ServiceTargets))
			},
		},
		textRow("Test URL", "test-url", func(s app.Settings) string { return s.TestURL }, nil),
		textRow("Delay timeout", "delay-timeout", func(s app.Settings) string { return strconv.FormatInt(s.DelayTestTimeout, 10) }, nil),
		toggleRow("Skip cert verify", "skip-cert-verify", func(s app.Settings) bool { return s.SkipCertVerify }),
		toggleRow("Unified delay", "unified-delay", func(s app.Settings) bool { return s.UnifiedDelay }),
		toggleRow("TCP concurrent", "tcp-concurrent", func(s app.Settings) bool { return s.TCPConcurrent }),
		cycleRow("Geodata loader", "geodata-loader", []string{"standard", "memconservative"}, func(s app.Settings) string { return s.GeodataLoader }),
		editorRow("Hosts", "hosts", func(s app.Settings) any { return s.Hosts }),
		toggleRow("Append system DNS", "append-system-dns", func(s app.Settings) bool { return s.AppendSystemDNS }),
		editorRow("App DNS overrides", "app-dns", func(s app.Settings) any { return s.AppDNS }),
		editorRow("App TUN overrides", "app-tun", func(s app.Settings) any { return s.AppTUN }),
		editorRow("User agents", "user-agents", func(s app.Settings) any { return s.UserAgents }),
		userAgentRow(),
		toggleRow("Check certificate", "check-certificate", func(s app.Settings) bool { return s.CheckCertificate }),
		toggleRow("Auto update", "auto-update", func(s app.Settings) bool { return s.AutoUpdate }),
		textRow("Update interval", "update-interval", func(s app.Settings) string { return strconv.Itoa(s.UpdateInterval) }, nil),
		toggleRow("Auto start", "auto-start", func(s app.Settings) bool { return s.AutoStart }),
		toggleRow("Geo auto update", "geo-auto-update", func(s app.Settings) bool { return s.GeoAutoUpdate }),
		textRow("Geo update interval", "geo-update-interval", func(s app.Settings) string { return strconv.Itoa(s.GeoUpdateInterval) }, nil),
		textRow("GeoIP URL", "geoip-url", func(s app.Settings) string { return s.GeoIPURL }, nil),
		textRow("GeoSite URL", "geosite-url", func(s app.Settings) string { return s.GeoSiteURL }, nil),
		textRow("MMDB URL", "mmdb-url", func(s app.Settings) string { return s.MMDBURL }, nil),
		textRow("ASN URL", "asn-url", func(s app.Settings) string { return s.ASNURL }, nil),
		toggleRow("WebDAV backup", "webdav-backup", func(s app.Settings) bool { return s.WebDAVBackup }),
		textRow("WebDAV interval", "webdav-interval", func(s app.Settings) string { return strconv.Itoa(s.WebDAVInterval) }, nil),
		cycleRow("Language", "language", []string{"auto", "en", "zh", "ja", "ru", "fr", "es", "ko"}, func(s app.Settings) string { return s.Language }),
	}
}

func userAgentRow() settingRow {
	row := cycleRow("User agent", "user-agent", []string{""}, func(s app.Settings) string { return s.UserAgent })
	row.display = func(_ *Model, settings app.Settings) string {
		if settings.UserAgent == "" {
			return "default"
		}
		return settings.UserAgent
	}
	return row
}

func (m *Model) settingsOptions(row settingRow) []string {
	if row.key != "user-agent" {
		return row.options
	}
	return append([]string{""}, m.settings.UserAgents...)
}

func (m *Model) settingsEditorCmd(key string, document []byte) tea.Cmd {
	temp, err := os.CreateTemp("", "clash-cli-setting-*.yaml")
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
		return settingEditorFinishedMsg{key: key, path: path, err: err}
	})
}

func (m *Model) modifySettingCmd(key, value string) tea.Cmd {
	note := key + " updated"
	return func() tea.Msg {
		_, err := m.app.ModifySetting(key, value)
		return actionMsg{note: note, err: err}
	}
}

func validateSetting(settings app.Settings, key, value string) error {
	_, err := app.ApplySetting(settings, key, value)
	return err
}
