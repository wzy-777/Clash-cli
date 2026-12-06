package app

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/wzy-777/Clash-cli/tui/internal/i18n"
)

const (
	DefaultUpdateInterval = 24
	MinUpdateInterval     = 1
	MaxUpdateInterval     = 24 * 365

	DefaultGeoUpdateInterval = 24
	MinGeoUpdateInterval     = 1
	MaxGeoUpdateInterval     = 24 * 365

	DefaultExternalControllerAddress = "127.0.0.1:9090"
	DefaultUserAgent                 = "clash-cli/0.1"

	minInboundPort = 1024
	maxInboundPort = 49151

	defaultKeepAliveIdle     = 15
	defaultKeepAliveInterval = 30
)

var defaultBypassDomains = []string{
	"*zhihu.com",
	"*zhimg.com",
	"*jd.com",
	"100ime-iat-api.xfyun.cn",
	"*360buyimg.com",
	"localhost",
	"*.local",
	"127.*",
	"10.*",
	"172.16.*",
	"172.17.*",
	"172.18.*",
	"172.19.*",
	"172.2*",
	"172.30.*",
	"172.31.*",
	"192.168.*",
	"::1",
}

var defaultUserAgents = []string{
	"clash-verge/v2.4.2",
	"ClashforWindows/0.19.23",
}

func ValidUpdateInterval(hours int) bool {
	return hours >= MinUpdateInterval && hours <= MaxUpdateInterval
}

func ValidGeoUpdateInterval(hours int) bool {
	return hours >= MinGeoUpdateInterval && hours <= MaxGeoUpdateInterval
}

type Settings struct {
	ActiveProfile            string            `json:"active_profile"`
	MixedPort                int               `json:"mixed_port"`
	HTTPPort                 int               `json:"http_port"`
	SocksPort                int               `json:"socks_port"`
	RedirPort                int               `json:"redir_port"`
	TProxyPort               int               `json:"tproxy_port"`
	Mode                     string            `json:"mode"`
	LogLevel                 string            `json:"log_level"`
	AllowLan                 bool              `json:"allow_lan"`
	IPv6                     bool              `json:"ipv6"`
	Tun                      bool              `json:"tun"`
	TunStack                 string            `json:"tun_stack"`
	SystemProxy              bool              `json:"system_proxy"`
	TestURL                  string            `json:"test_url"`
	DelayTestTimeout         int64             `json:"delay_test_timeout"`
	SkipCertVerify           bool              `json:"skip_cert_verify"`
	AutoUpdate               bool              `json:"auto_update"`
	UpdateInterval           int               `json:"update_interval"`
	GeoAutoUpdate            bool              `json:"geo_auto_update"`
	GeoUpdateInterval        int               `json:"geo_update_interval"`
	GeoIPURL                 string            `json:"geoip_url,omitempty"`
	GeoSiteURL               string            `json:"geosite_url,omitempty"`
	MMDBURL                  string            `json:"mmdb_url,omitempty"`
	ASNURL                   string            `json:"asn_url,omitempty"`
	WebDAVBackup             bool              `json:"webdav_backup"`
	WebDAVInterval           int               `json:"webdav_interval"`
	AutoStart                bool              `json:"auto_start,omitempty"`
	Language                 string            `json:"language,omitempty"`
	FindProcessMode          string            `json:"find_process_mode"`
	CloseConnectionsOnChange bool              `json:"close_connections_on_change"`
	OnlyStatisticsProxy      bool              `json:"only_statistics_proxy"`
	HideIP                   bool              `json:"hide_ip"`
	ServiceOrder             []string          `json:"service_order,omitempty"`
	DisabledServices         []string          `json:"disabled_services,omitempty"`
	SelectedMap              map[string]string `json:"selected_map,omitempty"`

	Authentication            bool   `json:"authentication"`
	AuthUsername              string `json:"auth_username"`
	AuthPassword              string `json:"auth_password"`
	ExternalController        bool   `json:"external_controller"`
	ExternalControllerAddress string `json:"external_controller_address"`
	ExternalControllerSecret  string `json:"external_controller_secret"`
	ExternalUI                bool   `json:"external_ui"`

	Hosts           map[string]string `json:"hosts"`
	UnifiedDelay    bool              `json:"unified_delay"`
	TCPConcurrent   bool              `json:"tcp_concurrent"`
	GeodataLoader   string            `json:"geodata_loader"`
	AppendSystemDNS bool              `json:"append_system_dns"`
	AppDNS          map[string]any    `json:"app_dns"`
	AppTUN          map[string]any    `json:"app_tun"`

	InterfaceNameMode  string   `json:"interface_name_mode"`
	InterfaceName      string   `json:"interface_name"`
	BypassPrivateRoute bool     `json:"bypass_private_route"`
	DisableKeepAlive   bool     `json:"disable_keep_alive"`
	KeepAliveIdle      int      `json:"keep_alive_idle"`
	KeepAliveInterval  int      `json:"keep_alive_interval"`
	RoutingMark        int      `json:"routing_mark"`
	BypassDomain       []string `json:"bypass_domain"`

	UserAgents       []string `json:"user_agents"`
	UserAgent        string   `json:"user_agent"`
	CheckCertificate bool     `json:"check_certificate"`
	Filters          []Filter `json:"filters"`

	AcceptedDisclaimerVersion int `json:"accepted_disclaimer_version,omitempty"`
}

func defaultSettings() Settings {
	return Settings{
		MixedPort:                 7890,
		Mode:                      "rule",
		LogLevel:                  "info",
		TunStack:                  "gvisor",
		TestURL:                   "https://www.gstatic.com/generate_204",
		DelayTestTimeout:          5000,
		UpdateInterval:            DefaultUpdateInterval,
		GeoUpdateInterval:         DefaultGeoUpdateInterval,
		WebDAVInterval:            DefaultWebDAVInterval,
		Language:                  "auto",
		FindProcessMode:           "off",
		CloseConnectionsOnChange:  true,
		ExternalControllerAddress: DefaultExternalControllerAddress,
		Hosts:                     map[string]string{},
		UnifiedDelay:              true,
		TCPConcurrent:             true,
		GeodataLoader:             "memconservative",
		AppDNS:                    map[string]any{},
		AppTUN:                    map[string]any{},
		InterfaceNameMode:         "clear",
		BypassPrivateRoute:        true,
		KeepAliveIdle:             defaultKeepAliveIdle,
		KeepAliveInterval:         defaultKeepAliveInterval,
		BypassDomain:              append([]string(nil), defaultBypassDomains...),
		UserAgents:                append([]string(nil), defaultUserAgents...),
		CheckCertificate:          true,
		Filters:                   DefaultFilters(),
	}
}

func LoadSettings(dataDir string) (Settings, error) {
	return loadSettings(filepath.Join(dataDir, "settings.json"))
}

func AcceptDisclaimer(dataDir, language string) (Settings, error) {
	path := filepath.Join(dataDir, "settings.json")
	settings, err := loadSettings(path)
	if err != nil {
		return settings, err
	}
	if language != "" {
		settings.Language = language
	}
	settings.AcceptedDisclaimerVersion = DisclaimerVersion
	if err := settings.save(path); err != nil {
		return settings, err
	}
	return settings, nil
}

func loadSettings(path string) (Settings, error) {
	settings := defaultSettings()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return settings, nil
	}
	if err != nil {
		return settings, err
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return defaultSettings(), err
	}
	return settings.withDefaults(), nil
}

func (s Settings) withDefaults() Settings {
	defaults := defaultSettings()
	if !validInboundPort(s.MixedPort, false) {
		s.MixedPort = defaults.MixedPort
	}
	for _, port := range []*int{&s.HTTPPort, &s.SocksPort, &s.RedirPort, &s.TProxyPort} {
		if !validInboundPort(*port, true) {
			*port = 0
		}
	}
	s = s.withUniquePorts()
	switch s.Mode {
	case "rule", "global", "direct":
	default:
		s.Mode = defaults.Mode
	}
	switch s.LogLevel {
	case "debug", "info", "warning", "error":
	default:
		s.LogLevel = defaults.LogLevel
	}
	if s.TestURL == "" {
		s.TestURL = defaults.TestURL
	}
	switch s.TunStack {
	case "gvisor", "system", "mixed", "mips":
	default:
		s.TunStack = defaults.TunStack
	}
	if s.DelayTestTimeout <= 0 {
		s.DelayTestTimeout = defaults.DelayTestTimeout
	}
	if !ValidUpdateInterval(s.UpdateInterval) {
		s.UpdateInterval = defaults.UpdateInterval
	}
	if !ValidGeoUpdateInterval(s.GeoUpdateInterval) {
		s.GeoUpdateInterval = defaults.GeoUpdateInterval
	}
	if !ValidWebDAVInterval(s.WebDAVInterval) {
		s.WebDAVInterval = defaults.WebDAVInterval
	}
	switch s.Language {
	case "auto":
	default:
		language, ok := i18n.ParseLanguage(s.Language)
		if !ok {
			s.Language = defaults.Language
		} else {
			s.Language = string(language)
		}
	}
	switch s.FindProcessMode {
	case "always", "strict", "off":
	default:
		s.FindProcessMode = defaults.FindProcessMode
	}
	if s.SelectedMap == nil {
		s.SelectedMap = map[string]string{}
	}
	if !s.ExternalController {
		s.ExternalUI = false
	}
	if s.UserAgent != "" && !containsString(s.UserAgents, s.UserAgent) {
		s.UserAgents = append(s.UserAgents, s.UserAgent)
	}
	s.Filters = normalizeFilters(s.Filters)
	s.ServiceOrder, s.DisabledServices = NormalizeServiceSettings(s.ServiceOrder, s.DisabledServices)
	return s
}

func (s Settings) withUniquePorts() Settings {
	seen := make(map[int]bool, 5)
	if s.MixedPort > 0 {
		seen[s.MixedPort] = true
	}
	for _, port := range []*int{&s.HTTPPort, &s.SocksPort, &s.RedirPort, &s.TProxyPort} {
		if *port == 0 {
			continue
		}
		if seen[*port] {
			*port = 0
			continue
		}
		seen[*port] = true
	}
	return s
}

func cleanList(values []string) []string {
	cleaned := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || containsString(cleaned, value) {
			continue
		}
		cleaned = append(cleaned, value)
	}
	return cleaned
}

func (s Settings) save(path string) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(data, '\n'), 0o600)
}

func (s Settings) credentials() []string {
	if !s.Authentication || s.AuthUsername == "" {
		return []string{}
	}
	return []string{s.AuthUsername + ":" + s.AuthPassword}
}

func (s Settings) globalUA() string {
	if s.UserAgent != "" {
		return s.UserAgent
	}
	return DefaultUserAgent
}

func randomSecret(bytes int) string {
	buffer := make([]byte, bytes)
	if _, err := rand.Read(buffer); err != nil {
		return strings.Repeat("0", bytes*2)
	}
	return hex.EncodeToString(buffer)
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	name := file.Name()
	defer os.Remove(name)
	if err := file.Chmod(perm); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
