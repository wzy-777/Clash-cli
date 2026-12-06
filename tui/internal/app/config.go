package app

import (
	"os"
	"path/filepath"

	"github.com/sirupsen/logrus"
	"gopkg.in/yaml.v3"

	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
	"github.com/wzy-777/Clash-cli/tui/internal/customprofile"
	"github.com/wzy-777/Clash-cli/tui/internal/dashboard"
	"github.com/wzy-777/Clash-cli/tui/internal/runtimecfg"
)

func runtimeInput(configPath string, settings Settings, store *catalog.Store) (runtimecfg.Input, error) {
	providersDir := filepath.Join(filepath.Dir(configPath), "providers")
	if err := os.MkdirAll(filepath.Join(providersDir, "proxies"), 0o700); err != nil {
		return runtimecfg.Input{}, err
	}
	if err := os.MkdirAll(filepath.Join(providersDir, "rules"), 0o700); err != nil {
		return runtimecfg.Input{}, err
	}
	return runtimecfg.Input{
		MixedPort:                 settings.MixedPort,
		HTTPPort:                  settings.HTTPPort,
		SocksPort:                 settings.SocksPort,
		RedirPort:                 settings.RedirPort,
		TProxyPort:                settings.TProxyPort,
		AllowLan:                  settings.AllowLan,
		Mode:                      settings.Mode,
		LogLevel:                  settings.LogLevel,
		IPv6:                      settings.IPv6,
		Tun:                       settings.Tun,
		TunStack:                  settings.TunStack,
		FindProcessMode:           settings.FindProcessMode,
		Authentication:            settings.credentials(),
		ExternalController:        settings.ExternalController,
		ExternalControllerAddress: settings.ExternalControllerAddress,
		ExternalControllerSecret:  settings.ExternalControllerSecret,
		ExternalUIDir:             runtimeDashboardDir(configPath, settings.ExternalUI),
		UnifiedDelay:              settings.UnifiedDelay,
		TCPConcurrent:             settings.TCPConcurrent,
		GeodataLoader:             settings.GeodataLoader,
		Hosts:                     settings.Hosts,
		GlobalUA:                  settings.globalUA(),
		InterfaceNameMode:         settings.InterfaceNameMode,
		InterfaceName:             settings.InterfaceName,
		BypassPrivateRoute:        settings.BypassPrivateRoute,
		DisableKeepAlive:          settings.DisableKeepAlive,
		KeepAliveIdle:             settings.KeepAliveIdle,
		KeepAliveInterval:         settings.KeepAliveInterval,
		RoutingMark:               settings.RoutingMark,
		AppendSystemDNS:           settings.AppendSystemDNS,
		AppDNS:                    settings.AppDNS,
		AppTUN:                    settings.AppTUN,
		ProvidersDir:              providersDir,
		Store:                     store,
		ProfilesDir:               filepath.Dir(configPath),
		GeoAutoUpdate:             settings.GeoAutoUpdate,
		GeoUpdateInterval:         settings.GeoUpdateInterval,
		GeoXURL: map[string]string{
			"geoip":   settings.GeoIPURL,
			"geosite": settings.GeoSiteURL,
			"mmdb":    settings.MMDBURL,
			"asn":     settings.ASNURL,
		},
	}, nil
}

func runtimeDashboardDir(configPath string, enabled bool) string {
	dataDir := filepath.Dir(configPath)
	if enabled {
		return dashboard.Dir(dataDir)
	}
	return dashboard.DisabledDir(dataDir)
}

func writeRuntimeConfig(profilePath, configPath string, settings Settings) error {
	input, err := runtimeInput(configPath, settings, nil)
	if err != nil {
		return err
	}
	input.ProfilePath = profilePath
	result, err := runtimecfg.Build(input)
	if err != nil {
		return err
	}
	return writeFileAtomic(configPath, result.YAML, 0o600)
}

func (a *App) writeProfileConfig(profile Profile, configPath string, settings Settings) error {
	result, err := a.profileRuntimeResult(profile, configPath, settings)
	if err != nil {
		return err
	}
	a.recordConfigIssues(result.Issues)
	if err := writeFileAtomic(configPath, result.YAML, 0o600); err != nil {
		return err
	}
	a.recordConfigStamp()
	a.publishAppEvent(EventTypeRulesChanged, AppEvent{})
	return nil
}

func (a *App) recordConfigIssues(issues []runtimecfg.Issue) {
	warnings := make([]string, 0, len(issues))
	for _, issue := range issues {
		if issue.Severity != runtimecfg.SeverityWarning {
			continue
		}
		warning := issue.Section + ": " + issue.Message
		warnings = append(warnings, warning)
		logrus.Warn(warning)
	}
	a.stateMu.Lock()
	a.configIssues = warnings
	a.stateMu.Unlock()
}

type RuntimePreview struct {
	YAML   []byte             `json:"yaml"`
	Issues []runtimecfg.Issue `json:"issues"`
	Counts runtimecfg.Counts  `json:"counts"`
}

func (a *App) PreviewProfileRuntime(name string) (RuntimePreview, error) {
	profile, ok := a.FindProfile(name)
	if !ok {
		return RuntimePreview{}, profileNotFound(name)
	}
	result, err := a.profileRuntimeResult(profile, a.configPath, a.GetSettings())
	if err != nil {
		return RuntimePreview{}, err
	}
	return RuntimePreview{YAML: result.YAML, Issues: result.Issues, Counts: result.Counts}, nil
}

func (a *App) profileRuntimeResult(profile Profile, configPath string, settings Settings) (runtimecfg.Result, error) {
	store, err := a.catalog.Load()
	if err != nil {
		return runtimecfg.Result{}, err
	}
	input, err := runtimeInput(configPath, settings, store)
	if err != nil {
		return runtimecfg.Result{}, err
	}
	input.ProfileID = profile.ID
	var customIssues []catalog.Issue
	var extensionIssues []runtimecfg.Issue
	if !profile.Custom {
		input.ProfilePath = profile.Path
		if entry := store.ProfileByID(profile.ID); entry != nil {
			input.Overrides = runtimecfg.Overrides{
				DNS:     overrideValues(entry.Overrides.DNS),
				NTP:     overrideValues(entry.Overrides.NTP),
				Sniffer: overrideValues(entry.Overrides.Sniffer),
				TUN:     overrideValues(entry.Overrides.TUN),
			}
			input.ProxyProviderOptions = entry.Overrides.ProxyProviders
			extensionIssues, err = applyProfileExtension(&input, store, entry)
			if err != nil {
				return runtimecfg.Result{}, err
			}
		}
	} else {
		input.Custom = true
		document, issues, err := a.customProfileYAML(profile)
		if err != nil {
			return runtimecfg.Result{}, err
		}
		for _, issue := range issues {
			if issue.Severity == catalog.SeverityError {
				return runtimecfg.Result{}, profileIssuesError(profile.Name, issues)
			}
		}
		input.Profile = document
		customIssues = issues
		if entry := store.ProfileByID(profile.ID); entry != nil {
			input.Overrides = runtimecfg.Overrides{DNS: overrideValues(entry.Overrides.DNS)}
		}
	}
	result, err := runtimecfg.Build(input)
	if err != nil {
		return runtimecfg.Result{}, err
	}
	for _, issue := range customIssues {
		if issue.Severity != catalog.SeverityWarning {
			continue
		}
		result.Issues = append(result.Issues, runtimecfg.Issue{
			Section:  string(issue.Scope),
			Severity: runtimecfg.SeverityWarning,
			Message:  issue.Message,
		})
	}
	result.Issues = append(result.Issues, extensionIssues...)
	return result, nil
}

func applyProfileExtension(input *runtimecfg.Input, store *catalog.Store, entry *catalog.Profile) ([]runtimecfg.Issue, error) {
	var issues []runtimecfg.Issue
	if entry.EffectiveExtendType() == catalog.ExtendTypeScript {
		scriptIssues, err := applyScriptExtension(input, entry, store)
		if err != nil {
			return nil, err
		}
		issues = append(issues, scriptIssues...)
	}
	disabled := make(map[string]bool, len(entry.DisabledRuleIDs))
	for _, id := range entry.DisabledRuleIDs {
		disabled[id] = true
	}
	for _, rule := range store.GlobalRules {
		if !disabled[rule.ID] {
			input.AddedRules = append(input.AddedRules, rule)
		}
	}
	input.MatchTarget = entry.MatchTarget
	return issues, nil
}

func overrideValues(section catalog.OverrideSection) map[string]any {
	values := make(map[string]any, len(section.Keys))
	for _, key := range section.Keys {
		if value, ok := section.Values[key]; ok {
			values[key] = value
		}
	}
	return values
}

func (a *App) validateProfileConfig(profile Profile) error {
	if !profile.Custom {
		return a.validate(profile.Path)
	}
	result, err := a.profileRuntimeResult(profile, filepath.Join(a.DataDir, "config.yaml"), a.GetSettings())
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(a.DataDir, ".validate-*.yaml")
	if err != nil {
		return err
	}
	path := temp.Name()
	defer os.Remove(path)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(result.YAML); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return a.validate(path)
}

func (a *App) customProfileYAML(profile Profile) ([]byte, []catalog.Issue, error) {
	store, err := a.catalog.Load()
	if err != nil {
		return nil, nil, err
	}
	entry := store.ProfileByID(profile.ID)
	if entry == nil {
		return nil, nil, profileNotFound(profile.Name)
	}
	providersDir := filepath.Join(a.DataDir, "providers")
	return customprofile.Build(customprofile.Input{
		Store:        store,
		ProfileID:    entry.ID,
		ProvidersDir: providersDir,
	})
}

func rootMapping(document *yaml.Node) *yaml.Node {
	if document.Kind == yaml.DocumentNode && len(document.Content) > 0 {
		if document.Content[0].Kind == yaml.MappingNode {
			return document.Content[0]
		}
	}
	root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	document.Kind = yaml.DocumentNode
	document.Content = []*yaml.Node{root}
	return root
}
