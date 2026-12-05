package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"core"

	"github.com/sirupsen/logrus"

	"github.com/wzy-777/Clash-cli/tui/internal/app"
	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
	"github.com/wzy-777/Clash-cli/tui/internal/coreclient"
	"github.com/wzy-777/Clash-cli/tui/internal/daemon"
	"github.com/wzy-777/Clash-cli/tui/internal/daemonclient"
)

type globalOptions struct {
	dataDir      string
	attach       bool
	daemonSocket string
}

func defaultGlobalOptions() globalOptions {
	return globalOptions{dataDir: app.DefaultDataDir()}
}

func splitLeadingGlobalFlags(args []string) (globalOptions, []string, error) {
	options := defaultGlobalOptions()
	index := 0
	for index < len(args) {
		arg := args[index]
		switch {
		case arg == "-data-dir" || arg == "--data-dir":
			if index+1 >= len(args) {
				return options, nil, errors.New("missing value for -data-dir")
			}
			options.dataDir = args[index+1]
			index += 2
		case strings.HasPrefix(arg, "-data-dir="):
			options.dataDir = strings.TrimPrefix(arg, "-data-dir=")
			index++
		case strings.HasPrefix(arg, "--data-dir="):
			options.dataDir = strings.TrimPrefix(arg, "--data-dir=")
			index++
		case arg == "-attach" || arg == "--attach":
			options.attach = true
			index++
		case arg == "-daemon-socket" || arg == "--daemon-socket":
			if index+1 >= len(args) {
				return options, nil, errors.New("missing value for -daemon-socket")
			}
			options.daemonSocket = args[index+1]
			options.attach = true
			index += 2
		case strings.HasPrefix(arg, "-daemon-socket="):
			options.daemonSocket = strings.TrimPrefix(arg, "-daemon-socket=")
			options.attach = true
			index++
		case strings.HasPrefix(arg, "--daemon-socket="):
			options.daemonSocket = strings.TrimPrefix(arg, "--daemon-socket=")
			options.attach = true
			index++
		default:
			return options, args[index:], nil
		}
	}
	return options, args[index:], nil
}

type cliApplication interface {
	StorageDir() string
	Running() bool
	Reload() error
	Activate(name string) error

	GetSettings() app.Settings
	ModifySetting(key, value string) (app.Settings, error)

	ListProfiles() ([]app.Profile, error)
	FindProfile(name string) (app.Profile, bool)
	ImportProfile(source string) (app.Profile, error)
	UpdateProfile(name string) (app.Profile, error)
	MoveProfile(from, to int) error
	DeleteProfile(name string) error
	CreateCustomProfile(label string) (app.Profile, error)
	ValidateProfile(name string) error
	CustomProfileDocument(name string) ([]byte, error)
	ApplyCustomProfileDocument(name string, data []byte) error
	ProfileSource(name string) ([]byte, error)
	ApplyProfileSource(name string, data []byte) error
	ProfileOverrides(name string) (catalog.ProfileOverrides, error)
	SetProfileOverride(name, section, key string, value any) error
	UnsetProfileOverride(name, section, key string) error
	ProfileProviderOptions(name string) (map[string]catalog.ProxyProviderOptions, error)
	SetProfileProviderOption(name, provider, field string, value any) error
	UnsetProfileProviderOption(name, provider, field string) error
	ImportCustomProfile(source, label string, replace bool) (app.CustomImportResult, error)
	ProfileExtension(name string) (app.ProfileExtendInfo, error)
	SetProfileExtend(name, extendType string) error
	SetProfileScript(name, script string) error
	SetProfileMatchTarget(name, target string) error
	SetProfileRuleDisabled(name, ruleID string, disabled bool) error
	PreviewProfileRuntime(name string) (app.RuntimePreview, error)
	ProfileDialers(name string) (map[string]string, error)
	SetProfileDialer(name, proxy, target string) error
	UnsetProfileDialer(name, proxy string) error

	AddedRules() ([]catalog.Rule, error)
	AddAddedRule(raw string) (catalog.Rule, error)
	UpdateAddedRule(id, raw string) error
	DeleteAddedRule(id string) error
	MoveAddedRule(from, to int) error

	ApplyProfileForInspection() error
	Providers() ([]core.ExternalProvider, error)
	UpdateProvider(name string) error
	SideLoadProvider(name string, data []byte) error
	PreviewProvider(name string) (string, error)
	RuleProviders() ([]catalog.RuleProvider, error)
	AddRuleProvider(label, url, behavior, format string) (catalog.RuleProvider, error)
	AddRuleProviderFile(label, path string) (catalog.RuleProvider, error)
	UpdateRuleProvider(reference, label, url, behavior, format string) (catalog.RuleProvider, error)
	DeleteRuleProvider(reference string) error
	MoveRuleProvider(reference string, delta int) error
	SyncRuleProvider(reference string) (catalog.RuleProvider, error)
	PreviewRuleProvider(reference string) (string, error)
	UpdateGeo(resource string) error
	Scripts() ([]catalog.Script, error)
	AddScript(request app.ScriptRequest) (catalog.Script, error)
	UpdateScript(reference string, request app.ScriptRequest) (catalog.Script, error)
	FetchScript(reference string) (catalog.Script, error)
	DeleteScript(reference string) error
	ImportShareLinks(source, label string) (app.Profile, error)
	AddShareLinksToProfile(profileName, source string) (app.Profile, error)
	ProxyShareLink(name string) (string, error)
	ProxyShareLinks(names []string) ([]string, error)

	Proxies() (coreclient.ProxiesData, error)
	Select(group, proxy string) (coreclient.ChangeProxyResult, error)
	OutboundIP(proxyName string, urls []string, timeoutMs int64) (*core.OutboundIpResult, error)
	ServiceCheck(proxyName string, names []string, timeoutMs int64) ([]core.ServiceCheckItem, error)
	WatchRoute(watch bool) (*core.RouteState, error)
	CheckRoutes(routes [][]core.RouteHit) (*core.RouteCheck, error)
	ResetTraffic() error
	NetworkChanged() error
	Rules() ([]app.Rule, error)

	WebDAVSettings() (app.WebDAVSettings, error)
	SaveWebDAVSettings(settings app.WebDAVSettings) error
	CheckWebDAV(ctx context.Context) error
	BackupToWebDAV(ctx context.Context) (app.BackupSummary, error)
	WebDAVBackup(ctx context.Context, archivePath, remote string) (app.BackupSummary, error)
	CreateBackup(archivePath string) (app.BackupSummary, error)
	RestoreBackupWithOptions(archivePath string, options app.RestoreOptions) (app.RestoreSummary, error)
}

var (
	_ cliApplication = (*app.App)(nil)
	_ cliApplication = (*daemonclient.App)(nil)
)

type commandEnv struct {
	dataDir      string
	attach       bool
	daemonSocket string
}

func (e commandEnv) takeDataDir(args []string) (string, []string) {
	dataDir, rest := takeDataDir(args)
	if dataDir == app.DefaultDataDir() {
		dataDir = e.dataDir
	}
	return dataDir, rest
}

func (e commandEnv) daemonPath(dataDir string) (string, error) {
	if e.daemonSocket == "" {
		return daemon.DefaultSocketPath(dataDir)
	}
	return filepath.Abs(e.daemonSocket)
}

func (e commandEnv) withApp(dataDir string, initCore bool, fn func(cliApplication) error) error {
	explicit := e.attach || e.daemonSocket != ""
	socket, err := e.daemonPath(dataDir)
	if err == nil {
		routed, dialErr := dialDataDir(socket, dataDir)
		if dialErr == nil {
			if !explicit && !routed.CapabilitiesKnown() {
				_ = routed.Close()
			} else {
				defer routed.Close()
				return fn(routed)
			}
		} else if explicit {
			return fmt.Errorf("attach to daemon at %s: %w", socket, dialErr)
		}
	} else if explicit {
		return err
	}
	return withLocalApp(dataDir, initCore, func(application *app.App) error {
		return fn(application)
	})
}

func dialDataDir(socket, dataDir string) (*daemonclient.App, error) {
	routed, err := daemonclient.Dial(socket)
	if err != nil {
		return nil, err
	}
	if got := routed.StorageDir(); got != "" && !sameDir(got, dataDir) {
		_ = routed.Close()
		return nil, fmt.Errorf("daemon at %s serves %s, not %s", socket, got, dataDir)
	}
	return routed, nil
}

func sameDir(left, right string) bool {
	leftAbs, leftErr := filepath.Abs(left)
	rightAbs, rightErr := filepath.Abs(right)
	if leftErr != nil || rightErr != nil {
		return filepath.Clean(left) == filepath.Clean(right)
	}
	return filepath.Clean(leftAbs) == filepath.Clean(rightAbs)
}

func withLocalApp(dataDir string, initCore bool, fn func(*app.App) error) error {
	application, err := app.New(dataDir)
	if err != nil {
		return err
	}
	logFile, logErr := openCoreLog(dataDir)
	if logErr != nil {
		fmt.Fprintf(os.Stderr, "warning: cannot open core log: %v\n", logErr)
	} else {
		logrus.SetOutput(logFile)
	}
	defer func() {
		application.Close()
		if logFile != nil {
			_ = logFile.Close()
		}
	}()
	if initCore {
		if err := application.InitCore(); err != nil {
			return err
		}
	}
	return fn(application)
}
