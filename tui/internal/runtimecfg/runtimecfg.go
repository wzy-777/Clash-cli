// Package runtimecfg builds the runtime YAML document handed to the core.
package runtimecfg

import (
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
)

const (
	DefaultDevice   = "ClashCLI"
	DefaultTunStack = "gvisor"

	dnsHijack = "any:53"

	minPort = 1
	maxPort = 65535
)

type Input struct {
	// Profile takes precedence over ProfilePath when non-empty.
	Profile     []byte
	ProfilePath string
	Custom      bool

	// Transform rewrites the decoded profile before overrides and added rules.
	Transform func(map[string]any) (map[string]any, error)

	MixedPort  int
	HTTPPort   int
	SocksPort  int
	RedirPort  int
	TProxyPort int
	AllowLan   bool
	Mode       string
	LogLevel   string
	IPv6       bool

	Tun      bool
	TunStack string
	Device   string

	FindProcessMode string

	// TestURL, DelayTimeout and SkipCertVerify are core setup options, not YAML.
	TestURL        string
	DelayTimeout   int64
	SkipCertVerify bool

	Authentication            []string
	ExternalController        bool
	ExternalControllerAddress string
	ExternalControllerSecret  string
	// ExternalUIDir is app-owned. It points at the installed dashboard or at
	// an empty fallback directory when the dashboard is disabled.
	ExternalUIDir string

	UnifiedDelay      bool
	TCPConcurrent     bool
	GeodataLoader     string
	Hosts             map[string]string
	GlobalUA          string
	InterfaceNameMode string
	InterfaceName     string

	BypassPrivateRoute bool
	DisableKeepAlive   bool
	KeepAliveIdle      int
	KeepAliveInterval  int
	RoutingMark        int
	AppendSystemDNS    bool

	// AllowProfileInbounds keeps the inbound sections that Build otherwise
	// neutralizes. Host-changing sections stay disabled regardless.
	AllowProfileInbounds bool

	// ProvidersDir is required when the profile declares providers; their
	// file paths are rewritten beneath it.
	ProvidersDir string

	// Overrides are merged over the profile before forced fields are applied.
	Overrides Overrides

	AppDNS      map[string]any
	AppTUN      map[string]any
	AddedRules  []catalog.Rule
	MatchTarget string

	ProxyProviderOptions map[string]catalog.ProxyProviderOptions

	Store       *catalog.Store
	ProfilesDir string
	ProfileID   string

	GeoAutoUpdate     bool
	GeoUpdateInterval int
	GeoXURL           map[string]string
}

type Overrides struct {
	DNS     map[string]any
	NTP     map[string]any
	Sniffer map[string]any
	TUN     map[string]any
}

type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

type Issue struct {
	Section  string   `json:"section"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
}

type Counts struct {
	Proxies     int `json:"proxies"`
	ProxyGroups int `json:"proxy_groups"`
	Rules       int `json:"rules"`
}

type Result struct {
	YAML   []byte
	MD5    string
	Counts Counts
	Issues []Issue
}

func Build(input Input) (Result, error) {
	input, err := input.validated()
	if err != nil {
		return Result{}, err
	}
	source, err := input.source()
	if err != nil {
		return Result{}, err
	}
	document, err := decode(source)
	if err != nil {
		return Result{}, err
	}
	if input.Transform != nil {
		document, err = input.Transform(document)
		if err != nil {
			return Result{}, err
		}
		if document == nil {
			return Result{}, errors.New("profile transform returned no document")
		}
	}
	applyBaselineDNS(document)
	applyOverrides(document, input)
	issues := make([]Issue, 0)
	issues = append(issues, injectAddedRules(document, input)...)
	issues = append(issues, applyProxyProviderOptions(document, input.ProxyProviderOptions)...)
	if !input.AllowProfileInbounds {
		issues = append(issues, denyInbounds(document)...)
	}
	issues = append(issues, denyHostChanges(document)...)
	applyForced(document, input)
	if err := confineProviders(document, input.ProvidersDir); err != nil {
		return Result{}, err
	}
	issues = append(issues, injectStoreProviders(document, input)...)
	output, err := yaml.Marshal(document)
	if err != nil {
		return Result{}, fmt.Errorf("encode runtime config: %w", err)
	}
	sum := md5.Sum(output)
	return Result{
		YAML:   output,
		MD5:    hex.EncodeToString(sum[:]),
		Counts: count(document),
		Issues: issues,
	}, nil
}

func (input Input) validated() (Input, error) {
	if len(input.Profile) == 0 && input.ProfilePath == "" {
		return Input{}, errors.New("profile source is empty")
	}
	if input.MixedPort < minPort || input.MixedPort > maxPort {
		return Input{}, fmt.Errorf("mixed-port %d is outside %d-%d", input.MixedPort, minPort, maxPort)
	}
	for _, port := range []struct {
		name string
		port int
	}{
		{"port", input.HTTPPort},
		{"socks-port", input.SocksPort},
		{"redir-port", input.RedirPort},
		{"tproxy-port", input.TProxyPort},
	} {
		if port.port < 0 || port.port > maxPort {
			return Input{}, fmt.Errorf("%s %d is outside 0-%d", port.name, port.port, maxPort)
		}
	}
	switch input.Mode {
	case "rule", "global", "direct":
	default:
		return Input{}, fmt.Errorf("mode %q is not rule, global, or direct", input.Mode)
	}
	switch input.LogLevel {
	case "debug", "info", "warning", "error":
	default:
		return Input{}, fmt.Errorf("log-level %q is not debug, info, warning, or error", input.LogLevel)
	}
	if input.TunStack == "" {
		input.TunStack = DefaultTunStack
	}
	switch input.TunStack {
	case "gvisor", "system", "mixed", "mips":
	default:
		return Input{}, fmt.Errorf("tun-stack %q is not gvisor, system, mixed, or mips", input.TunStack)
	}
	if input.Device == "" {
		input.Device = DefaultDevice
	}
	switch input.FindProcessMode {
	case "", "always", "strict", "off":
	default:
		return Input{}, fmt.Errorf("find-process-mode %q is not always, strict, or off", input.FindProcessMode)
	}
	if input.TestURL != "" {
		parsed, err := url.Parse(input.TestURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return Input{}, errors.New("test-url must be an http or https URL")
		}
	}
	if input.DelayTimeout < 0 {
		return Input{}, errors.New("delay-timeout must not be negative")
	}
	if input.ProvidersDir != "" && !filepath.IsAbs(input.ProvidersDir) {
		return Input{}, errors.New("providers-dir must be an absolute path")
	}
	if input.ProfilesDir != "" && !filepath.IsAbs(input.ProfilesDir) {
		return Input{}, errors.New("profiles-dir must be an absolute path")
	}
	if input.GeoUpdateInterval < 0 {
		return Input{}, errors.New("geo-update-interval must not be negative")
	}
	switch input.InterfaceNameMode {
	case "", "clear", "follow", "custom":
	default:
		return Input{}, fmt.Errorf("interface-name-mode %q is not clear, follow, or custom", input.InterfaceNameMode)
	}
	if input.ExternalController {
		if _, _, err := net.SplitHostPort(input.ExternalControllerAddress); err != nil {
			return Input{}, fmt.Errorf("external-controller-address %q is not host:port", input.ExternalControllerAddress)
		}
		if input.ExternalControllerSecret == "" {
			return Input{}, errors.New("external-controller-secret is required when the controller is enabled")
		}
	}
	switch input.GeodataLoader {
	case "", "standard", "memconservative":
	default:
		return Input{}, fmt.Errorf("geodata-loader %q is not standard or memconservative", input.GeodataLoader)
	}
	if input.KeepAliveIdle < 0 || input.KeepAliveInterval < 0 {
		return Input{}, errors.New("keep-alive values must not be negative")
	}
	if input.RoutingMark < 0 {
		return Input{}, errors.New("routing-mark must not be negative")
	}
	return input, nil
}

func (input Input) source() ([]byte, error) {
	if len(input.Profile) > 0 {
		return input.Profile, nil
	}
	data, err := os.ReadFile(input.ProfilePath)
	if err != nil {
		return nil, fmt.Errorf("read profile: %w", err)
	}
	return data, nil
}

func decode(data []byte) (map[string]any, error) {
	var document map[string]any
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, fmt.Errorf("parse profile: %w", err)
	}
	if document == nil {
		document = map[string]any{}
	}
	if err := normalize(document); err != nil {
		return nil, err
	}
	return document, nil
}

func normalize(document map[string]any) error {
	for key, value := range document {
		normalized, err := normalizeValue(key, value)
		if err != nil {
			return err
		}
		document[key] = normalized
	}
	return nil
}

func normalizeValue(path string, value any) (any, error) {
	switch typed := value.(type) {
	case map[string]any:
		if err := normalize(typed); err != nil {
			return nil, err
		}
		return typed, nil
	case map[any]any:
		return nil, fmt.Errorf("parse profile: %q is not a string-keyed mapping", path)
	case []any:
		for index, item := range typed {
			normalized, err := normalizeValue(fmt.Sprintf("%s[%d]", path, index), item)
			if err != nil {
				return nil, err
			}
			typed[index] = normalized
		}
		return typed, nil
	default:
		return value, nil
	}
}

func applyForced(document map[string]any, input Input) {
	document["mixed-port"] = input.MixedPort
	document["port"] = input.HTTPPort
	document["socks-port"] = input.SocksPort
	document["redir-port"] = input.RedirPort
	document["tproxy-port"] = input.TProxyPort
	document["allow-lan"] = input.AllowLan
	document["mode"] = input.Mode
	document["log-level"] = input.LogLevel
	document["ipv6"] = input.IPv6
	document["unified-delay"] = input.UnifiedDelay
	document["tcp-concurrent"] = input.TCPConcurrent
	if input.GeodataLoader != "" {
		document["geodata-loader"] = input.GeodataLoader
	}
	if input.GlobalUA != "" {
		document["global-ua"] = input.GlobalUA
	}
	document["authentication"] = stringSlice(input.Authentication)
	document["skip-auth-prefixes"] = []any{}
	if input.ExternalController {
		document["external-controller"] = input.ExternalControllerAddress
		document["secret"] = input.ExternalControllerSecret
	} else {
		document["external-controller"] = ""
		document["secret"] = ""
	}
	document["external-ui"] = input.ExternalUIDir
	document["external-ui-url"] = ""
	document["external-ui-name"] = ""
	switch input.InterfaceNameMode {
	case "clear":
		document["interface-name"] = ""
	case "custom":
		document["interface-name"] = input.InterfaceName
	}
	document["keep-alive-interval"] = input.KeepAliveInterval
	document["keep-alive-idle"] = input.KeepAliveIdle
	document["disable-keep-alive"] = input.DisableKeepAlive
	document["routing-mark"] = input.RoutingMark
	applyHosts(document, input.Hosts)
	if input.FindProcessMode != "" {
		document["find-process-mode"] = input.FindProcessMode
	}
	document["tun"] = forcedTun(document["tun"], input)
	if input.AppendSystemDNS {
		appendSystemDNS(document)
	}
	if input.GeoUpdateInterval > 0 {
		document["geo-auto-update"] = input.GeoAutoUpdate
		document["geo-update-interval"] = input.GeoUpdateInterval
		geoXURL := make(map[string]any, len(input.GeoXURL))
		for key, value := range input.GeoXURL {
			if value != "" {
				geoXURL[strings.ToLower(key)] = value
			}
		}
		if len(geoXURL) > 0 {
			document["geox-url"] = geoXURL
		} else {
			delete(document, "geox-url")
		}
	}
}

func stringSlice(values []string) []any {
	result := make([]any, len(values))
	for index, value := range values {
		result[index] = value
	}
	return result
}

func applyHosts(document map[string]any, hosts map[string]string) {
	if len(hosts) == 0 {
		return
	}
	target, ok := document["hosts"].(map[string]any)
	if !ok {
		target = map[string]any{}
	}
	for host, value := range hosts {
		host = strings.TrimSpace(host)
		if host == "" {
			continue
		}
		addresses := make([]any, 0)
		for _, address := range strings.FieldsFunc(value, func(r rune) bool {
			return r == ',' || r == ' ' || r == '\t' || r == '\n'
		}) {
			addresses = append(addresses, address)
		}
		if len(addresses) == 0 {
			continue
		}
		target[host] = addresses
	}
	document["hosts"] = target
}

func forcedTun(current any, input Input) map[string]any {
	tun, ok := current.(map[string]any)
	if !ok {
		tun = map[string]any{}
	}
	tun["enable"] = input.Tun
	tun["device"] = input.Device
	tun["stack"] = input.TunStack
	tun["auto-route"] = true
	tun["auto-detect-interface"] = true
	// A profile's own dns-hijack can leave queries to other resolvers unhijacked.
	tun["dns-hijack"] = []any{dnsHijack}
	if input.BypassPrivateRoute {
		excluded := make([]any, 0)
		if existing, ok := tun["route-exclude-address"].([]any); ok {
			excluded = append(excluded, existing...)
		}
		for _, route := range privateRouteAddresses {
			if !containsAny(excluded, route) {
				excluded = append(excluded, route)
			}
		}
		tun["route-exclude-address"] = excluded
	}
	return tun
}

func containsAny(values []any, want string) bool {
	for _, value := range values {
		if text, ok := value.(string); ok && text == want {
			return true
		}
	}
	return false
}

func injectAddedRules(document map[string]any, input Input) []Issue {
	if len(input.AddedRules) == 0 {
		return nil
	}
	existing := textList(document["rules"])
	replacement := strings.TrimSpace(input.MatchTarget)
	hasPlaceholder := false
	for _, rule := range input.AddedRules {
		if strings.EqualFold(strings.TrimSpace(rule.Target), "MATCH") {
			hasPlaceholder = true
			break
		}
	}
	if hasPlaceholder && replacement == "" {
		replacement = lastMatchTarget(existing)
	}
	added := make([]string, 0, len(input.AddedRules))
	for _, rule := range input.AddedRules {
		raw := rule.Raw
		if replacement != "" && strings.EqualFold(strings.TrimSpace(rule.Target), "MATCH") {
			targeted := rule
			targeted.Target = replacement
			raw = targeted.RawValue()
		}
		added = append(added, raw)
	}
	document["rules"] = append(added, existing...)
	if hasPlaceholder && replacement == "" {
		return []Issue{{
			Section:  "rules",
			Severity: SeverityWarning,
			Message:  "an added rule targets MATCH but the profile and its match target are empty",
		}}
	}
	return nil
}

func lastMatchTarget(rules []string) string {
	for index := len(rules) - 1; index >= 0; index-- {
		parsed := catalog.ParseRule(rules[index])
		if parsed.Action == "MATCH" && parsed.Target != "" {
			return parsed.Target
		}
	}
	return ""
}

func count(document map[string]any) Counts {
	return Counts{
		Proxies:     listLength(document["proxies"]),
		ProxyGroups: listLength(document["proxy-groups"]),
		Rules:       listLength(document["rules"]),
	}
}

func listLength(value any) int {
	list, ok := value.([]any)
	if !ok {
		return 0
	}
	return len(list)
}
