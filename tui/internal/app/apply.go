package app

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/wzy-777/Clash-cli/tui/internal/i18n"
	"github.com/wzy-777/Clash-cli/tui/internal/runtimecfg"
	"github.com/wzy-777/Clash-cli/tui/internal/service"
)

func (a *App) ModifySetting(key, value string) (Settings, error) {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if key == "auto-start" {
		return a.setAutoStartLocked(value)
	}
	updated, err := ApplySetting(a.GetSettings(), key, value)
	if err != nil {
		return a.GetSettings(), err
	}
	if err := a.modifySettingsLocked(func(Settings) Settings { return updated }); err != nil {
		return a.GetSettings(), err
	}
	return a.GetSettings(), nil
}

func (a *App) setAutoStartLocked(value string) (Settings, error) {
	enable, err := parseBool(value)
	if err != nil {
		return a.GetSettings(), err
	}
	options := service.Options{Executable: serviceExecutable(), DataDir: a.DataDir}
	if enable {
		if _, err := service.Install(options); err != nil {
			return a.GetSettings(), err
		}
	} else if err := service.Uninstall(options); err != nil {
		return a.GetSettings(), err
	}
	a.stateMu.Lock()
	a.Settings.AutoStart = enable
	settings := cloneSettings(a.Settings)
	a.stateMu.Unlock()
	if err := settings.save(a.settingsPath); err != nil {
		return a.GetSettings(), err
	}
	a.publishSettingsChanged(settings)
	return settings, nil
}

func serviceExecutable() string {
	executable, err := os.Executable()
	if err != nil {
		return ""
	}
	return executable
}

func ApplySetting(settings Settings, key, value string) (Settings, error) {
	switch key {
	case "mixed-port":
		port, err := parseInboundPort(value, false)
		if err != nil {
			return settings, fmt.Errorf("mixed-port %w", err)
		}
		settings.MixedPort = port
		return settings, checkPortConflicts(settings)
	case "http-port", "port":
		port, err := parseInboundPort(value, true)
		if err != nil {
			return settings, fmt.Errorf("http-port %w", err)
		}
		settings.HTTPPort = port
		return settings, checkPortConflicts(settings)
	case "socks-port":
		port, err := parseInboundPort(value, true)
		if err != nil {
			return settings, fmt.Errorf("socks-port %w", err)
		}
		settings.SocksPort = port
		return settings, checkPortConflicts(settings)
	case "redir-port":
		port, err := parseInboundPort(value, true)
		if err != nil {
			return settings, fmt.Errorf("redir-port %w", err)
		}
		settings.RedirPort = port
		return settings, checkPortConflicts(settings)
	case "tproxy-port":
		port, err := parseInboundPort(value, true)
		if err != nil {
			return settings, fmt.Errorf("tproxy-port %w", err)
		}
		settings.TProxyPort = port
		return settings, checkPortConflicts(settings)
	case "mode":
		if value != "rule" && value != "global" && value != "direct" {
			return settings, errors.New("mode must be rule, global, or direct")
		}
		settings.Mode = value
	case "log-level":
		if value != "debug" && value != "info" && value != "warning" && value != "error" {
			return settings, errors.New("log-level must be debug, info, warning, or error")
		}
		settings.LogLevel = value
	case "allow-lan":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		settings.AllowLan = parsed
	case "ipv6":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		settings.IPv6 = parsed
	case "tun":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		settings.Tun = parsed
	case "tun-stack":
		if value != "gvisor" && value != "system" && value != "mixed" && value != "mips" {
			return settings, errors.New("tun-stack must be gvisor, system, mixed, or mips")
		}
		settings.TunStack = value
	case "system-proxy":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		settings.SystemProxy = parsed
	case "test-url":
		parsed, err := url.Parse(value)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return settings, errors.New("test-url must be an http or https URL")
		}
		settings.TestURL = value
	case "delay-timeout":
		timeout, err := strconv.ParseInt(value, 10, 64)
		if err != nil || timeout <= 0 {
			return settings, errors.New("delay-timeout must be a positive number of milliseconds")
		}
		settings.DelayTestTimeout = timeout
	case "skip-cert-verify":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		settings.SkipCertVerify = parsed
	case "auto-update":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		settings.AutoUpdate = parsed
	case "update-interval":
		hours, err := strconv.Atoi(value)
		if err != nil || !ValidUpdateInterval(hours) {
			return settings, fmt.Errorf(
				"update-interval must be between %d and %d hours",
				MinUpdateInterval,
				MaxUpdateInterval,
			)
		}
		settings.UpdateInterval = hours
	case "geo-auto-update":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		settings.GeoAutoUpdate = parsed
	case "geo-update-interval":
		hours, err := strconv.Atoi(value)
		if err != nil || !ValidGeoUpdateInterval(hours) {
			return settings, fmt.Errorf(
				"geo-update-interval must be between %d and %d hours",
				MinGeoUpdateInterval,
				MaxGeoUpdateInterval,
			)
		}
		settings.GeoUpdateInterval = hours
	case "geoip-url":
		if err := validateGeoURL(value); err != nil {
			return settings, err
		}
		settings.GeoIPURL = value
	case "geosite-url":
		if err := validateGeoURL(value); err != nil {
			return settings, err
		}
		settings.GeoSiteURL = value
	case "mmdb-url":
		if err := validateGeoURL(value); err != nil {
			return settings, err
		}
		settings.MMDBURL = value
	case "asn-url":
		if err := validateGeoURL(value); err != nil {
			return settings, err
		}
		settings.ASNURL = value
	case "webdav-backup":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		settings.WebDAVBackup = parsed
	case "webdav-interval":
		hours, err := strconv.Atoi(value)
		if err != nil || !ValidWebDAVInterval(hours) {
			return settings, fmt.Errorf(
				"webdav-interval must be between %d and %d hours",
				MinWebDAVInterval,
				MaxWebDAVInterval,
			)
		}
		settings.WebDAVInterval = hours
	case "hide-ip":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		settings.HideIP = parsed
	case "find-process-mode":
		mode := strings.ToLower(strings.TrimSpace(value))
		switch mode {
		case "always", "strict", "off":
			settings.FindProcessMode = mode
		default:
			return settings, errors.New("find-process-mode must be always, strict, or off")
		}
	case "close-connections-on-change":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		settings.CloseConnectionsOnChange = parsed
	case "only-statistics-proxy":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		settings.OnlyStatisticsProxy = parsed
	case "auto-start":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		settings.AutoStart = parsed
	case "service-order":
		settings.ServiceOrder, settings.DisabledServices = NormalizeServiceSettings(
			ParseServiceNames(value),
			settings.DisabledServices,
		)
	case "service-disabled":
		settings.ServiceOrder, settings.DisabledServices = NormalizeServiceSettings(
			settings.ServiceOrder,
			ParseServiceNames(value),
		)
	case "language":
		language := strings.ToLower(strings.TrimSpace(value))
		if language != "auto" {
			parsed, ok := i18n.ParseLanguage(language)
			if !ok {
				return settings, errors.New("language must be auto, en, zh, ja, ru, fr, es, or ko")
			}
			language = string(parsed)
		}
		settings.Language = language
	case "authentication":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		settings.Authentication = parsed
		if parsed {
			if settings.AuthUsername == "" {
				settings.AuthUsername = randomSecret(4)
			}
			if settings.AuthPassword == "" {
				settings.AuthPassword = randomSecret(8)
			}
		}
	case "auth-username":
		username := strings.TrimSpace(strings.ReplaceAll(value, ":", ""))
		if settings.Authentication && username == "" {
			return settings, errors.New("auth-username must not be empty while authentication is enabled")
		}
		settings.AuthUsername = username
	case "auth-password":
		password := strings.TrimSpace(value)
		if settings.Authentication && password == "" {
			return settings, errors.New("auth-password must not be empty while authentication is enabled")
		}
		settings.AuthPassword = password
	case "external-controller":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		if !parsed && settings.ExternalUI {
			return settings, errors.New("external-ui is enabled; disable it before the external controller")
		}
		settings.ExternalController = parsed
		if parsed {
			if settings.ExternalControllerAddress == "" {
				settings.ExternalControllerAddress = DefaultExternalControllerAddress
			}
			if settings.ExternalControllerSecret == "" {
				settings.ExternalControllerSecret = randomSecret(16)
			}
		}
	case "external-controller-address":
		address, err := validateControllerAddress(value)
		if err != nil {
			return settings, err
		}
		settings.ExternalControllerAddress = address
	case "external-controller-secret", "secret":
		secret := strings.TrimSpace(value)
		if settings.ExternalController && secret == "" {
			return settings, errors.New("external-controller-secret must not be empty while the controller is enabled")
		}
		settings.ExternalControllerSecret = secret
	case "external-ui":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		if parsed && !settings.ExternalController {
			return settings, errors.New("external-ui requires the external controller; set external-controller true first")
		}
		settings.ExternalUI = parsed
	case "hosts":
		hosts, err := parseHosts(value)
		if err != nil {
			return settings, err
		}
		settings.Hosts = hosts
	case "unified-delay":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		settings.UnifiedDelay = parsed
	case "tcp-concurrent":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		settings.TCPConcurrent = parsed
	case "geodata-loader":
		loader := strings.ToLower(strings.TrimSpace(value))
		switch loader {
		case "standard", "memconservative":
		case "mem-conservative":
			loader = "memconservative"
		default:
			return settings, errors.New("geodata-loader must be standard or memconservative")
		}
		settings.GeodataLoader = loader
	case "append-system-dns":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		settings.AppendSystemDNS = parsed
	case "app-dns":
		document, err := parseSection(value)
		if err != nil {
			return settings, fmt.Errorf("app-dns: %w", err)
		}
		for section := range document {
			if !runtimecfg.NormalDNSKeyAllowed(section) {
				return settings, fmt.Errorf("app-dns: %q is not a normal-profile DNS key", section)
			}
		}
		settings.AppDNS = document
	case "app-tun":
		document, err := parseSection(value)
		if err != nil {
			return settings, fmt.Errorf("app-tun: %w", err)
		}
		for _, reserved := range []string{"enable", "device", "stack", "auto-route", "auto-detect-interface", "dns-hijack"} {
			if _, ok := document[reserved]; ok {
				return settings, fmt.Errorf("app-tun: %q is owned by the TUI", reserved)
			}
		}
		settings.AppTUN = document
	case "interface-name-mode":
		switch value {
		case "clear", "follow", "custom":
		default:
			return settings, errors.New("interface-name-mode must be clear, follow, or custom")
		}
		settings.InterfaceNameMode = value
		if value == "custom" && settings.InterfaceName == "" {
			return settings, errors.New("set interface-name before selecting custom mode")
		}
	case "interface-name":
		name := strings.TrimSpace(value)
		if settings.InterfaceNameMode == "custom" && name == "" {
			return settings, errors.New("interface-name must not be empty while the mode is custom")
		}
		settings.InterfaceName = name
	case "bypass-private-route":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		settings.BypassPrivateRoute = parsed
	case "disable-keep-alive":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		settings.DisableKeepAlive = parsed
	case "keep-alive-idle":
		seconds, err := parseSeconds(value)
		if err != nil {
			return settings, fmt.Errorf("keep-alive-idle %w", err)
		}
		settings.KeepAliveIdle = seconds
	case "keep-alive-interval":
		seconds, err := parseSeconds(value)
		if err != nil {
			return settings, fmt.Errorf("keep-alive-interval %w", err)
		}
		settings.KeepAliveInterval = seconds
	case "routing-mark":
		mark, err := strconv.ParseInt(value, 10, 64)
		if err != nil || mark < 0 || mark > 0xFFFFFFFF {
			return settings, errors.New("routing-mark must be between 0 and 4294967295")
		}
		settings.RoutingMark = int(mark)
	case "bypass-domain":
		domains, err := parseStringList(value)
		if err != nil {
			return settings, fmt.Errorf("bypass-domain: %w", err)
		}
		settings.BypassDomain = cleanList(domains)
	case "user-agents":
		agents, err := parseStringList(value)
		if err != nil {
			return settings, fmt.Errorf("user-agents: %w", err)
		}
		settings.UserAgents = cleanList(agents)
		if len(settings.UserAgents) == 0 {
			return settings, errors.New("user-agents must contain at least one entry")
		}
		if settings.UserAgent != "" && !containsString(settings.UserAgents, settings.UserAgent) {
			settings.UserAgent = ""
		}
	case "user-agent":
		agent := strings.TrimSpace(value)
		if agent == "default" {
			agent = ""
		}
		if agent != "" && !containsString(settings.UserAgents, agent) {
			return settings, errors.New("user-agent must be one of the configured user-agents")
		}
		settings.UserAgent = agent
	case "check-certificate":
		parsed, err := parseBool(value)
		if err != nil {
			return settings, err
		}
		settings.CheckCertificate = parsed
	case "filters":
		filters, err := ParseFilters(value)
		if err != nil {
			return settings, fmt.Errorf("filters: %w", err)
		}
		settings.Filters = filters
	default:
		return settings, fmt.Errorf("unknown setting %q", key)
	}
	return settings, nil
}

func parseInboundPort(value string, allowDisabled bool) (int, error) {
	port, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0, errors.New("must be a number")
	}
	if allowDisabled && port == 0 {
		return 0, nil
	}
	if port < minInboundPort || port > maxInboundPort {
		return 0, fmt.Errorf("must be between %d and %d, or 0 to disable", minInboundPort, maxInboundPort)
	}
	return port, nil
}

func validInboundPort(port int, allowDisabled bool) bool {
	if allowDisabled && port == 0 {
		return true
	}
	return port >= minInboundPort && port <= maxInboundPort
}

func checkPortConflicts(settings Settings) error {
	ports := []struct {
		name string
		port int
	}{
		{"mixed-port", settings.MixedPort},
		{"http-port", settings.HTTPPort},
		{"socks-port", settings.SocksPort},
		{"redir-port", settings.RedirPort},
		{"tproxy-port", settings.TProxyPort},
	}
	seen := map[int]string{}
	for _, entry := range ports {
		if entry.port == 0 {
			continue
		}
		if other, ok := seen[entry.port]; ok {
			return fmt.Errorf("%s and %s cannot both use port %d", other, entry.name, entry.port)
		}
		seen[entry.port] = entry.name
	}
	return nil
}

func validateControllerAddress(value string) (string, error) {
	address := strings.TrimSpace(value)
	host, portText, err := net.SplitHostPort(address)
	if err != nil || host == "" {
		return "", errors.New("external-controller-address must be host:port")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return "", errors.New("external-controller-address must use a port between 1 and 65535")
	}
	return address, nil
}

func parseSeconds(value string) (int, error) {
	seconds, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || seconds < 0 || seconds > 86400 {
		return 0, errors.New("must be between 0 and 86400 seconds")
	}
	return seconds, nil
}

func parseStringList(value string) ([]string, error) {
	if strings.TrimSpace(value) == "" {
		return []string{}, nil
	}
	var raw any
	if err := yaml.Unmarshal([]byte(value), &raw); err != nil {
		return nil, err
	}
	switch typed := raw.(type) {
	case nil:
		return []string{}, nil
	case string:
		parts := strings.Split(typed, ",")
		return cleanList(parts), nil
	case []any:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			text, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("list entry %v is not a string", item)
			}
			values = append(values, text)
		}
		return cleanList(values), nil
	default:
		return nil, errors.New("must be a YAML list or a comma-separated string")
	}
}

func parseHosts(value string) (map[string]string, error) {
	document, err := parseSection(value)
	if err != nil {
		return nil, fmt.Errorf("hosts: %w", err)
	}
	hosts := make(map[string]string, len(document))
	for host, item := range document {
		host = strings.TrimSpace(host)
		if host == "" {
			return nil, errors.New("hosts: host name is empty")
		}
		text, err := hostValue(item)
		if err != nil {
			return nil, fmt.Errorf("hosts: %s: %w", host, err)
		}
		hosts[host] = text
	}
	return hosts, nil
}

func hostValue(value any) (string, error) {
	switch typed := value.(type) {
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return "", errors.New("value is empty")
		}
		return text, nil
	case int, int64, uint64, float64, bool:
		return fmt.Sprint(typed), nil
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			text := strings.TrimSpace(fmt.Sprint(item))
			if text != "" {
				parts = append(parts, text)
			}
		}
		if len(parts) == 0 {
			return "", errors.New("value is empty")
		}
		return strings.Join(parts, ","), nil
	default:
		return "", errors.New("value must be a string or a list of addresses")
	}
}

func parseSection(value string) (map[string]any, error) {
	if strings.TrimSpace(value) == "" {
		return map[string]any{}, nil
	}
	var document map[string]any
	if err := yaml.Unmarshal([]byte(value), &document); err != nil {
		return nil, err
	}
	if document == nil {
		document = map[string]any{}
	}
	return document, nil
}

func parseBool(value string) (bool, error) {
	switch strings.ToLower(value) {
	case "true", "1", "on", "yes":
		return true, nil
	case "false", "0", "off", "no":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean %q", value)
	}
}

func validateGeoURL(value string) error {
	if value == "" {
		return nil
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return errors.New("geo url must be an http or https URL")
	}
	return nil
}
