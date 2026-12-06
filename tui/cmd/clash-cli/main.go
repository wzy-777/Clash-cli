package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"gopkg.in/yaml.v3"

	"core"

	"github.com/wzy-777/Clash-cli/tui/internal/app"
	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
	"github.com/wzy-777/Clash-cli/tui/internal/control"
	"github.com/wzy-777/Clash-cli/tui/internal/coreclient"
	"github.com/wzy-777/Clash-cli/tui/internal/daemon"
	"github.com/wzy-777/Clash-cli/tui/internal/daemonclient"
	"github.com/wzy-777/Clash-cli/tui/internal/dashboard"
	"github.com/wzy-777/Clash-cli/tui/internal/disclaimer"
	"github.com/wzy-777/Clash-cli/tui/internal/format"
	"github.com/wzy-777/Clash-cli/tui/internal/i18n"
	"github.com/wzy-777/Clash-cli/tui/internal/service"
	"github.com/wzy-777/Clash-cli/tui/internal/tui"
	"github.com/wzy-777/Clash-cli/tui/internal/update"
)

var version = "0.1.0"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "clash-cli:", err)
		os.Exit(exitCode(err))
	}
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	if errors.Is(err, daemon.ErrNotRunning) {
		return control.ExitUnavailable
	}
	return control.ExitCode(err)
}

func run(args []string) error {
	options, rest, err := splitLeadingGlobalFlags(args)
	if err != nil {
		return err
	}
	env := commandEnv{
		dataDir:      options.dataDir,
		attach:       options.attach,
		daemonSocket: options.daemonSocket,
	}
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		switch rest[0] {
		case "version":
			fmt.Println(version)
			return nil
		case "help":
			printUsage()
			return nil
		case "profiles":
			return runProfiles(env, rest[1:])
		case "proxy":
			return runProxy(env, rest[1:])
		case "providers":
			return runProviders(env, rest[1:])
		case "rule-providers":
			return runRuleProviders(env, rest[1:])
		case "geo":
			return runGeo(env, rest[1:])
		case "rules":
			return runRules(env, rest[1:])
		case "scripts":
			return runScripts(env, rest[1:])
		case "settings":
			return runSettings(env, rest[1:])
		case "filters":
			return runFilters(env, rest[1:])
		case "check":
			return runCheckCommand(env, rest[1:])
		case "backup":
			return runBackup(env, rest[1:])
		case "restore":
			return runRestore(env, rest[1:])
		case "webdav":
			return runWebDAV(env, rest[1:])
		case "helper":
			return runHelper(env, rest[1:])
		case "daemon":
			return runDaemon(env, rest[1:])
		case "dashboard":
			return runDashboard(env, rest[1:])
		case "update":
			return runUpdate(rest[1:])
		default:
			return fmt.Errorf("unknown command %q (try: clash-cli help)", rest[0])
		}
	}
	return runTUI(args)
}

func runTUI(args []string) error {
	fs := flag.NewFlagSet("clash-cli", flag.ContinueOnError)
	dataDir := fs.String("data-dir", app.DefaultDataDir(), "data directory")
	configPath := fs.String("config", "", "import and activate a local YAML profile")
	subscription := fs.String("url", "", "import and activate a subscription URL")
	start := fs.Bool("start", false, "start the core before entering the TUI")
	check := fs.Bool("check", false, "initialize, start, print status and exit")
	attach := fs.Bool("attach", false, "attach to a running daemon")
	daemonSocket := fs.String("daemon-socket", "", "daemon socket to attach to (implies -attach)")
	acceptDisclaimer := fs.Bool("accept-disclaimer", false, "accept the disclaimer non-interactively")
	showVersion := fs.Bool("version", false, "print version and exit")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *showVersion {
		fmt.Println(version)
		return nil
	}
	if *configPath != "" && *subscription != "" {
		return errors.New("-config and -url cannot be used together")
	}
	if err := ensureDisclaimer(*dataDir, *acceptDisclaimer, !*check, os.Stdin, os.Stdout); err != nil {
		return err
	}
	source := firstNonEmpty(*configPath, *subscription)
	if *attach || *daemonSocket != "" {
		if *check {
			return errors.New("-check cannot attach to a daemon")
		}
		socket, err := resolveDaemonSocket(*dataDir, *daemonSocket)
		if err != nil {
			return err
		}
		application, err := daemonclient.Dial(socket)
		if err != nil {
			return fmt.Errorf("attach to daemon at %s: %w", socket, err)
		}
		defer application.Close()
		if source != "" {
			profile, err := application.ImportProfile(source)
			if err != nil {
				return err
			}
			if err := application.Activate(profile.Name); err != nil {
				return err
			}
		}
		return runTUIProgram(application, *start)
	}

	return withLocalApp(*dataDir, true, func(application *app.App) error {
		if source != "" {
			profile, err := application.ImportProfile(source)
			if err != nil {
				return err
			}
			if err := application.Activate(profile.Name); err != nil {
				return err
			}
		}
		if *check {
			return runCheck(application)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		application.StartScheduler(ctx)
		application.StartConnectivityWatch(ctx)
		return runTUIProgram(application, *start)
	})
}

func runTUIProgram(application tui.Application, start bool) error {
	if start {
		if err := application.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "warning: %v\n", err)
		}
	}
	program := tea.NewProgram(tui.New(application), tea.WithAltScreen())
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	go func() {
		<-signals
		program.Quit()
	}()
	_, err := program.Run()
	return err
}

func runProviderOption(env commandEnv, dataDir string, args []string) error {
	if len(args) < 2 {
		return errors.New("usage: clash-cli profiles provider-option show|set|unset ...")
	}
	command := args[0]
	name := args[1]
	switch command {
	case "show":
		if len(args) != 2 {
			return errors.New("usage: clash-cli profiles provider-option show <name>")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			options, err := application.ProfileProviderOptions(name)
			if err != nil {
				return err
			}
			data, err := yaml.Marshal(options)
			if err != nil {
				return err
			}
			_, err = os.Stdout.Write(data)
			return err
		})
	case "set":
		if len(args) < 5 {
			return errors.New("usage: clash-cli profiles provider-option set <name> <provider> <field> <value>")
		}
		provider := args[2]
		field := args[3]
		raw := strings.Join(args[4:], " ")
		var value any
		if err := yaml.Unmarshal([]byte(raw), &value); err != nil {
			return fmt.Errorf("option value is not valid YAML: %w", err)
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			if err := application.SetProfileProviderOption(name, provider, field, value); err != nil {
				return err
			}
			fmt.Printf("set %s.%s\n", provider, field)
			return nil
		})
	case "unset":
		if len(args) != 4 {
			return errors.New("usage: clash-cli profiles provider-option unset <name> <provider> <field>")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			if err := application.UnsetProfileProviderOption(name, args[2], args[3]); err != nil {
				return err
			}
			fmt.Printf("unset %s.%s\n", args[2], args[3])
			return nil
		})
	default:
		return fmt.Errorf("unknown profiles provider-option command %q", command)
	}
}

func runProfileOverride(env commandEnv, dataDir string, args []string) error {
	if len(args) < 2 {
		return errors.New("usage: clash-cli profiles override show|set|unset ...")
	}
	command := args[0]
	name := args[1]
	switch command {
	case "show":
		if len(args) > 3 {
			return errors.New("usage: clash-cli profiles override show <name> [section]")
		}
		filter := ""
		if len(args) == 3 {
			filter = args[2]
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			overrides, err := application.ProfileOverrides(name)
			if err != nil {
				return err
			}
			document := overrideSections(overrides, filter)
			data, err := yaml.Marshal(document)
			if err != nil {
				return err
			}
			_, err = os.Stdout.Write(data)
			return err
		})
	case "set":
		if len(args) < 5 {
			return errors.New("usage: clash-cli profiles override set <name> <section> <key> <value>")
		}
		section := args[2]
		key := args[3]
		raw := strings.Join(args[4:], " ")
		var value any
		if err := yaml.Unmarshal([]byte(raw), &value); err != nil {
			return fmt.Errorf("override value is not valid YAML: %w", err)
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			if err := application.SetProfileOverride(name, section, key, value); err != nil {
				return err
			}
			fmt.Printf("set %s.%s\n", strings.ToLower(section), key)
			return nil
		})
	case "unset":
		if len(args) != 4 {
			return errors.New("usage: clash-cli profiles override unset <name> <section> <key>")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			if err := application.UnsetProfileOverride(name, args[2], args[3]); err != nil {
				return err
			}
			fmt.Printf("unset %s.%s\n", strings.ToLower(args[2]), args[3])
			return nil
		})
	default:
		return fmt.Errorf("unknown profiles override command %q", command)
	}
}

func overrideSections(overrides catalog.ProfileOverrides, filter string) map[string]any {
	document := map[string]any{}
	for _, item := range []struct {
		name    string
		section catalog.OverrideSection
	}{
		{"dns", overrides.DNS},
		{"ntp", overrides.NTP},
		{"sniffer", overrides.Sniffer},
		{"tun", overrides.TUN},
	} {
		if filter != "" && !strings.EqualFold(filter, item.name) {
			continue
		}
		values := map[string]any{}
		for _, key := range item.section.Keys {
			if value, ok := item.section.Values[key]; ok {
				values[key] = value
			}
		}
		if len(values) > 0 {
			document[item.name] = values
		}
	}
	return document
}

func runProfileEdit(env commandEnv, dataDir, name string) error {
	return env.withApp(dataDir, true, func(application cliApplication) error {
		profile, ok := application.FindProfile(name)
		if !ok {
			return fmt.Errorf("profile %q not found", name)
		}
		var document []byte
		var err error
		if profile.Custom {
			document, err = application.CustomProfileDocument(profile.Name)
		} else {
			document, err = application.ProfileSource(profile.Name)
		}
		if err != nil {
			return err
		}
		temp, err := os.CreateTemp("", "clash-cli-profile-*.yaml")
		if err != nil {
			return err
		}
		path := temp.Name()
		defer os.Remove(path)
		if err := temp.Chmod(0o600); err != nil {
			_ = temp.Close()
			return err
		}
		if _, err := temp.Write(document); err != nil {
			_ = temp.Close()
			return err
		}
		if err := temp.Close(); err != nil {
			return err
		}
		if err := editFile(path); err != nil {
			return err
		}
		edited, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if profile.Custom {
			err = application.ApplyCustomProfileDocument(profile.Name, edited)
		} else {
			err = application.ApplyProfileSource(profile.Name, edited)
		}
		if err != nil {
			return err
		}
		if err := application.ValidateProfile(profile.Name); err != nil {
			return err
		}
		if application.Running() && application.GetSettings().ActiveProfile == profile.Name {
			if err := application.Reload(); err != nil {
				return err
			}
		}
		fmt.Printf("saved %s\n", profile.Name)
		return nil
	})
}

func editFile(path string) error {
	editor := strings.TrimSpace(os.Getenv("VISUAL"))
	if editor == "" {
		editor = strings.TrimSpace(os.Getenv("EDITOR"))
	}
	if editor == "" {
		editor = "vi"
	}
	fields := strings.Fields(editor)
	if len(fields) == 0 {
		fields = []string{"vi"}
	}
	if _, err := exec.LookPath(fields[0]); err != nil {
		return fmt.Errorf("editor %q not found", fields[0])
	}
	command := exec.Command(fields[0], append(fields[1:], path)...)
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	return command.Run()
}

func runImportCustom(env commandEnv, dataDir string, args []string) error {
	label, _, rest, err := takeStringFlag(args, "label")
	if err != nil {
		return err
	}
	replace, rest := takeBoolFlag(rest, "yes")
	noEdit, rest := takeBoolFlag(rest, "no-edit")
	if len(rest) < 1 || len(rest) > 2 {
		return errors.New("usage: clash-cli profiles import-custom <url|path> [label] [-label name] [-yes] [-no-edit]")
	}
	if len(rest) == 2 {
		if label != "" {
			return errors.New("profile label was given twice")
		}
		label = rest[1]
	}
	var imported app.Profile
	if err := env.withApp(dataDir, true, func(application cliApplication) error {
		result, err := application.ImportCustomProfile(rest[0], label, replace)
		if err != nil {
			return err
		}
		for _, warning := range result.Warnings {
			fmt.Fprintln(os.Stderr, "warning:", warning)
		}
		imported = result.Profile
		action := "imported"
		if replace {
			action = "replaced"
		}
		fmt.Printf("%s custom profile %s\n", action, result.Profile.Name)
		return nil
	}); err != nil {
		return err
	}
	if noEdit {
		return nil
	}
	return runProfileEdit(env, dataDir, imported.Name)
}

func runProfilePreview(env commandEnv, dataDir string, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: clash-cli profiles preview <name>")
	}
	return env.withApp(dataDir, false, func(application cliApplication) error {
		preview, err := application.PreviewProfileRuntime(args[0])
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(preview.YAML)
		if err != nil {
			return err
		}
		if !strings.HasSuffix(string(preview.YAML), "\n") {
			fmt.Println()
		}
		for _, issue := range preview.Issues {
			fmt.Fprintf(os.Stderr, "%s: %s: %s\n", issue.Severity, issue.Section, issue.Message)
		}
		return nil
	})
}

func runScripts(env commandEnv, args []string) error {
	dataDir, rest := env.takeDataDir(args)
	if len(rest) == 0 || rest[0] == "list" {
		return env.withApp(dataDir, false, func(application cliApplication) error {
			scripts, err := application.Scripts()
			if err != nil {
				return err
			}
			fmt.Printf("%-18s %-24s %-17s %s\n", "ID", "LABEL", "UPDATED", "URL")
			for _, script := range scripts {
				updated := ""
				if !script.Updated.IsZero() {
					updated = script.Updated.Format("2006-01-02 15:04")
				}
				fmt.Printf("%-18s %-24s %-17s %s\n", script.ID, script.Label, updated, script.URL)
			}
			return nil
		})
	}
	command := rest[0]
	switch command {
	case "add":
		address, _, rest, err := takeStringFlag(rest[1:], "url")
		if err != nil {
			return err
		}
		file, _, rest, err := takeStringFlag(rest, "file")
		if err != nil {
			return err
		}
		if len(rest) != 1 {
			return errors.New("usage: clash-cli scripts add <label> [-url URL] [-file PATH]")
		}
		content := app.ScriptTemplate
		if file != "" {
			if address != "" {
				return errors.New("-url and -file cannot be used together")
			}
			data, err := os.ReadFile(file)
			if err != nil {
				return err
			}
			content = string(data)
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			script, err := application.AddScript(app.ScriptRequest{Label: rest[0], Content: content, URL: address})
			if err != nil {
				return err
			}
			fmt.Printf("added script %s (%s)\n", script.Label, script.ID)
			return nil
		})
	case "show":
		if len(rest) != 2 {
			return errors.New("usage: clash-cli scripts show <name>")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			scripts, err := application.Scripts()
			if err != nil {
				return err
			}
			script, err := findScript(scripts, rest[1])
			if err != nil {
				return err
			}
			_, err = fmt.Print(script.Content)
			if !strings.HasSuffix(script.Content, "\n") {
				fmt.Println()
			}
			return err
		})
	case "edit":
		if len(rest) != 2 {
			return errors.New("usage: clash-cli scripts edit <name>")
		}
		return runScriptEdit(env, dataDir, rest[1])
	case "update":
		if len(rest) != 2 {
			return errors.New("usage: clash-cli scripts update <name>")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			script, err := application.FetchScript(rest[1])
			if err != nil {
				return err
			}
			fmt.Printf("updated script %s (%s)\n", script.Label, script.ID)
			return nil
		})
	case "delete":
		yes, rest := takeBoolFlag(rest[1:], "yes")
		if len(rest) != 1 {
			return errors.New("usage: clash-cli scripts delete <name> -yes")
		}
		if !yes {
			return errors.New("refusing to delete without -yes")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			if err := application.DeleteScript(rest[0]); err != nil {
				return err
			}
			fmt.Printf("deleted script %s\n", rest[0])
			return nil
		})
	default:
		return fmt.Errorf("unknown scripts command %q", command)
	}
}

func runScriptEdit(env commandEnv, dataDir, reference string) error {
	return env.withApp(dataDir, false, func(application cliApplication) error {
		scripts, err := application.Scripts()
		if err != nil {
			return err
		}
		script, err := findScript(scripts, reference)
		if err != nil {
			return err
		}
		temp, err := os.CreateTemp("", "clash-cli-script-*.js")
		if err != nil {
			return err
		}
		path := temp.Name()
		defer os.Remove(path)
		if err := temp.Chmod(0o600); err != nil {
			_ = temp.Close()
			return err
		}
		if _, err := temp.WriteString(script.Content); err != nil {
			_ = temp.Close()
			return err
		}
		if err := temp.Close(); err != nil {
			return err
		}
		if err := editFile(path); err != nil {
			return err
		}
		edited, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		updated, err := application.UpdateScript(script.ID, app.ScriptRequest{
			Label:   script.Label,
			Content: string(edited),
			URL:     script.URL,
		})
		if err != nil {
			return err
		}
		fmt.Printf("saved script %s (%s)\n", updated.Label, updated.ID)
		return nil
	})
}

func findScript(scripts []catalog.Script, reference string) (catalog.Script, error) {
	for _, script := range scripts {
		if script.Label == reference {
			return script, nil
		}
	}
	for _, script := range scripts {
		if script.ID == reference {
			return script, nil
		}
	}
	return catalog.Script{}, fmt.Errorf("script %q not found", reference)
}

func runProfileScript(env commandEnv, dataDir string, args []string) error {
	if len(args) < 2 {
		return errors.New("usage: clash-cli profiles script show|set|clear <name> [script]")
	}
	command, name := args[0], args[1]
	switch command {
	case "show":
		if len(args) != 2 {
			return errors.New("usage: clash-cli profiles script show <name>")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			info, err := application.ProfileExtension(name)
			if err != nil {
				return err
			}
			document := map[string]any{"extend-type": info.ExtendType}
			if info.ScriptID != "" {
				document["script"] = info.ScriptLabel
				document["script-id"] = info.ScriptID
			}
			data, err := yaml.Marshal(document)
			if err != nil {
				return err
			}
			_, err = os.Stdout.Write(data)
			return err
		})
	case "set":
		if len(args) != 3 {
			return errors.New("usage: clash-cli profiles script set <name> <script>")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			if err := application.SetProfileScript(name, args[2]); err != nil {
				return err
			}
			fmt.Printf("selected script %s for %s\n", args[2], name)
			return nil
		})
	case "clear":
		if len(args) != 2 {
			return errors.New("usage: clash-cli profiles script clear <name>")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			if err := application.SetProfileScript(name, "-"); err != nil {
				return err
			}
			fmt.Printf("cleared the script for %s\n", name)
			return nil
		})
	default:
		return fmt.Errorf("unknown profiles script command %q", command)
	}
}

func runProfileExtend(env commandEnv, dataDir string, args []string) error {
	if len(args) == 1 {
		args = append([]string{"show"}, args...)
	}
	if len(args) < 2 {
		return errors.New("usage: clash-cli profiles extend [show] <name> | type <name> <standard|script> | match <name> <target|-> | disable|enable <name> <rule>...")
	}
	command, name := args[0], args[1]
	switch command {
	case "show":
		if len(args) != 2 {
			return errors.New("usage: clash-cli profiles extend show <name>")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			info, err := application.ProfileExtension(name)
			if err != nil {
				return err
			}
			document := map[string]any{"type": info.ExtendType}
			if info.ScriptID != "" {
				document["script"] = info.ScriptLabel
				document["script-id"] = info.ScriptID
			}
			if info.MatchTarget != "" {
				document["match-target"] = info.MatchTarget
			}
			if len(info.DisabledRuleIDs) > 0 {
				document["disabled-rule-ids"] = info.DisabledRuleIDs
			}
			data, err := yaml.Marshal(document)
			if err != nil {
				return err
			}
			_, err = os.Stdout.Write(data)
			return err
		})
	case "type":
		if len(args) != 3 {
			return errors.New("usage: clash-cli profiles extend type <name> <standard|script>")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			if err := application.SetProfileExtend(name, args[2]); err != nil {
				return err
			}
			fmt.Printf("set extension type of %s to %s\n", name, args[2])
			return nil
		})
	case "match":
		if len(args) != 3 {
			return errors.New("usage: clash-cli profiles extend match <name> <target|->")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			if err := application.SetProfileMatchTarget(name, args[2]); err != nil {
				return err
			}
			if args[2] == "-" {
				fmt.Printf("cleared match target of %s\n", name)
			} else {
				fmt.Printf("set match target of %s to %s\n", name, args[2])
			}
			return nil
		})
	case "disable", "enable":
		if len(args) < 3 {
			return fmt.Errorf("usage: clash-cli profiles extend %s <name> <rule>...", command)
		}
		disabled := command == "disable"
		return env.withApp(dataDir, false, func(application cliApplication) error {
			ids, err := resolveAddedRuleIDs(application, args[2:])
			if err != nil {
				return err
			}
			for _, id := range ids {
				if err := application.SetProfileRuleDisabled(name, id, disabled); err != nil {
					return err
				}
			}
			fmt.Printf("%sd %d added rules for %s\n", command, len(ids), name)
			return nil
		})
	default:
		return fmt.Errorf("unknown profiles extend command %q", command)
	}
}

func runProfileDialer(env commandEnv, dataDir string, args []string) error {
	if len(args) < 2 {
		return errors.New("usage: clash-cli profiles dialer show|set|unset ...")
	}
	command, name := args[0], args[1]
	switch command {
	case "show":
		if len(args) != 2 {
			return errors.New("usage: clash-cli profiles dialer show <name>")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			dialers, err := application.ProfileDialers(name)
			if err != nil {
				return err
			}
			data, err := yaml.Marshal(dialers)
			if err != nil {
				return err
			}
			_, err = os.Stdout.Write(data)
			return err
		})
	case "set":
		if len(args) != 4 {
			return errors.New("usage: clash-cli profiles dialer set <name> <proxy> <target>")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			if err := application.SetProfileDialer(name, args[2], args[3]); err != nil {
				return err
			}
			fmt.Printf("set dialer %s -> %s\n", args[2], args[3])
			return nil
		})
	case "unset":
		if len(args) != 3 {
			return errors.New("usage: clash-cli profiles dialer unset <name> <proxy>")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			if err := application.UnsetProfileDialer(name, args[2]); err != nil {
				return err
			}
			fmt.Printf("unset dialer %s\n", args[2])
			return nil
		})
	default:
		return fmt.Errorf("unknown profiles dialer command %q", command)
	}
}

func resolveAddedRuleIDs(application cliApplication, references []string) ([]string, error) {
	rules, err := application.AddedRules()
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(references))
	for _, reference := range references {
		rule, err := resolveAddedRule(rules, reference)
		if err != nil {
			return nil, err
		}
		ids = append(ids, rule.ID)
	}
	return ids, nil
}

func resolveAddedRule(rules []catalog.Rule, reference string) (catalog.Rule, error) {
	for _, rule := range rules {
		if rule.ID == reference {
			return rule, nil
		}
	}
	position, err := strconv.Atoi(reference)
	if err != nil || position < 1 || position > len(rules) {
		return catalog.Rule{}, fmt.Errorf("added rule %q not found", reference)
	}
	return rules[position-1], nil
}

func runProfiles(env commandEnv, args []string) error {
	dataDir, rest := env.takeDataDir(args)
	if len(rest) == 0 || rest[0] == "list" {
		return env.withApp(dataDir, false, func(application cliApplication) error {
			profiles, err := application.ListProfiles()
			if err != nil {
				return err
			}
			active := application.GetSettings().ActiveProfile
			fmt.Printf(
				"%-6s %-24s %-8s %-6s %-32s %-17s %-16s %s\n",
				"ACTIVE",
				"NAME",
				"TYPE",
				"AUTO",
				"URL",
				"UPDATED",
				"USED/TOTAL",
				"EXPIRES",
			)
			for _, profile := range profiles {
				marker := ""
				if profile.Name == active {
					marker = "*"
				}
				updated := ""
				if !profile.Updated.IsZero() {
					updated = profile.Updated.Format("2006-01-02 15:04")
				}
				kind := "file"
				if profile.Custom {
					kind = "custom"
				} else if profile.URL != "" {
					kind = "url"
				}
				auto := ""
				if profile.URL != "" {
					auto = "off"
					if profile.AutoUpdate {
						auto = "on"
						if profile.AutoUpdateInterval > 0 {
							auto = fmt.Sprintf("on/%dh", profile.AutoUpdateInterval)
						}
					}
				}
				fmt.Printf(
					"%-6s %-24s %-8s %-6s %-32s %-17s %-16s %s\n",
					marker,
					profile.Name,
					kind,
					auto,
					profile.URL,
					updated,
					format.Usage(profile.Upload, profile.Download, profile.Total),
					format.Expire(profile.Expire),
				)
			}
			return nil
		})
	}

	switch rest[0] {
	case "create":
		if len(rest) < 2 {
			return errors.New("usage: clash-cli profiles create <label>")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			profile, err := application.CreateCustomProfile(rest[1])
			if err != nil {
				return err
			}
			fmt.Printf("created custom profile %s\n", profile.Name)
			return nil
		})
	case "show":
		if len(rest) < 2 {
			return errors.New("usage: clash-cli profiles show <name>")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			profile, ok := application.FindProfile(rest[1])
			if !ok {
				return fmt.Errorf("profile %q not found", rest[1])
			}
			var data []byte
			var err error
			if profile.Custom {
				data, err = application.CustomProfileDocument(profile.Name)
			} else {
				data, err = application.ProfileSource(profile.Name)
			}
			if err != nil {
				return err
			}
			_, err = os.Stdout.Write(data)
			return err
		})
	case "edit":
		if len(rest) < 2 {
			return errors.New("usage: clash-cli profiles edit <name>")
		}
		return runProfileEdit(env, dataDir, rest[1])
	case "override":
		return runProfileOverride(env, dataDir, rest[1:])
	case "provider-option":
		return runProviderOption(env, dataDir, rest[1:])
	case "extend":
		return runProfileExtend(env, dataDir, rest[1:])
	case "script":
		return runProfileScript(env, dataDir, rest[1:])
	case "dialer":
		return runProfileDialer(env, dataDir, rest[1:])
	case "preview":
		return runProfilePreview(env, dataDir, rest[1:])
	case "import-custom":
		return runImportCustom(env, dataDir, rest[1:])
	case "import":
		if len(rest) < 2 {
			return errors.New("usage: clash-cli profiles import [label=NAME] [age-key=KEY] <url|path> ...")
		}
		requests, err := parseImportRequests(rest[1:])
		if err != nil {
			return err
		}
		// Batch imports carry per-source labels and age keys that the control
		// protocol does not expose; the catalog lock and the daemon's store
		// watcher keep a running daemon coherent.
		return withLocalApp(dataDir, true, func(application *app.App) error {
			outcomes := application.ImportProfiles(requests)
			imported := make([]app.Profile, 0, len(outcomes))
			failures := make([]error, 0)
			for index, outcome := range outcomes {
				if outcome.Err != nil {
					fmt.Fprintf(os.Stderr, "import %s: %v\n", requests[index].Source, outcome.Err)
					failures = append(failures, outcome.Err)
					continue
				}
				imported = append(imported, outcome.Profile)
				fmt.Printf("imported %s\n", outcome.Profile.Name)
			}
			if len(imported) > 0 && (len(requests) == 1 || application.GetSettings().ActiveProfile == "") {
				if err := application.Activate(imported[0].Name); err != nil {
					failures = append(failures, err)
				} else {
					fmt.Printf("activated %s\n", imported[0].Name)
				}
			}
			return errors.Join(failures...)
		})
	case "update-all":
		concurrencyRaw, _, updateArgs, err := takeStringFlag(rest[1:], "concurrency")
		if err != nil {
			return err
		}
		if len(updateArgs) > 0 {
			return errors.New("usage: clash-cli profiles update-all [-concurrency N]")
		}
		concurrency := 4
		if concurrencyRaw != "" {
			parsed, parseErr := strconv.Atoi(concurrencyRaw)
			if parseErr != nil || parsed < 1 || parsed > 32 {
				return errors.New("concurrency must be between 1 and 32")
			}
			concurrency = parsed
		}
		return withLocalApp(dataDir, true, func(application *app.App) error {
			outcomes := application.UpdateAllProfiles(concurrency)
			failures := make([]error, 0)
			reload := false
			active := application.GetSettings().ActiveProfile
			for _, outcome := range outcomes {
				if outcome.Err != nil {
					fmt.Fprintf(os.Stderr, "update %s: %v\n", outcome.Name, outcome.Err)
					failures = append(failures, outcome.Err)
					continue
				}
				fmt.Printf("updated %s\n", outcome.Name)
				if outcome.Name == active {
					reload = true
				}
			}
			if reload && application.Running() {
				if err := application.Reload(); err != nil {
					failures = append(failures, err)
				}
			}
			return errors.Join(failures...)
		})
	case "move":
		if len(rest) != 3 {
			return errors.New("usage: clash-cli profiles move <from> <to>")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			profiles, err := application.ListProfiles()
			if err != nil {
				return err
			}
			from, err := profilePosition(profiles, rest[1])
			if err != nil {
				return err
			}
			to, err := profilePosition(profiles, rest[2])
			if err != nil {
				return err
			}
			if err := application.MoveProfile(from, to); err != nil {
				return err
			}
			fmt.Printf("moved %s to position %d\n", profiles[from].Name, to+1)
			return nil
		})
	case "import-link":
		label, _, sourceArgs, err := takeStringFlag(rest[1:], "label")
		if err != nil {
			return err
		}
		source := strings.Join(sourceArgs, " ")
		if strings.TrimSpace(source) == "" {
			return errors.New("usage: clash-cli profiles import-link <share-link>... [-label name]")
		}
		return env.withApp(dataDir, true, func(application cliApplication) error {
			profile, err := application.ImportShareLinks(source, label)
			if err != nil {
				return err
			}
			if err := application.Activate(profile.Name); err != nil {
				return err
			}
			fmt.Printf("imported and activated %s\n", profile.Name)
			return nil
		})
	case "add-link":
		if len(rest) < 3 {
			return errors.New("usage: clash-cli profiles add-link <profile> <share-link>...")
		}
		profileName := rest[1]
		source := strings.Join(rest[2:], " ")
		return env.withApp(dataDir, true, func(application cliApplication) error {
			if _, err := application.AddShareLinksToProfile(profileName, source); err != nil {
				return err
			}
			if application.GetSettings().ActiveProfile == profileName {
				if err := application.Reload(); err != nil {
					return err
				}
			}
			fmt.Printf("updated %s\n", profileName)
			return nil
		})
	case "rename":
		if len(rest) != 3 {
			return errors.New("usage: clash-cli profiles rename <name> <label>")
		}
		return withLocalApp(dataDir, false, func(application *app.App) error {
			if err := application.RenameProfile(rest[1], rest[2]); err != nil {
				return err
			}
			fmt.Printf("renamed %s to %s\n", rest[1], rest[2])
			return nil
		})
	case "set-url":
		if len(rest) != 3 {
			return errors.New("usage: clash-cli profiles set-url <name> <url | ->")
		}
		return withLocalApp(dataDir, false, func(application *app.App) error {
			if err := application.SetProfileURL(rest[1], rest[2]); err != nil {
				return err
			}
			fmt.Printf("updated subscription URL for %s\n", rest[1])
			return nil
		})
	case "set-age-key":
		if len(rest) != 3 {
			return errors.New("usage: clash-cli profiles set-age-key <name> <key | ->")
		}
		return withLocalApp(dataDir, false, func(application *app.App) error {
			if err := application.SetProfileAgeKey(rest[1], rest[2]); err != nil {
				return err
			}
			fmt.Printf("updated age secret key for %s\n", rest[1])
			return nil
		})
	case "set-auto-update":
		if len(rest) < 3 || len(rest) > 4 {
			return errors.New("usage: clash-cli profiles set-auto-update <name> <on|off> [interval-hours]")
		}
		enabled, err := parseOnOff(rest[2])
		if err != nil {
			return err
		}
		interval := 0
		if len(rest) == 4 {
			interval, err = strconv.Atoi(rest[3])
			if err != nil {
				return errors.New("update interval must be a number of hours")
			}
		}
		return withLocalApp(dataDir, false, func(application *app.App) error {
			if err := application.SetProfileAutoUpdate(rest[1], enabled, interval); err != nil {
				return err
			}
			fmt.Printf("updated auto-update policy for %s\n", rest[1])
			return nil
		})
	case "rename-proxy":
		if len(rest) != 3 {
			return errors.New("usage: clash-cli profiles rename-proxy <name> <new-name>")
		}
		return renameWithReload(dataDir, func(application *app.App) error {
			return application.RenameProxy(rest[1], rest[2])
		}, rest[1], rest[2])
	case "rename-group":
		if len(rest) != 4 {
			return errors.New("usage: clash-cli profiles rename-group <profile> <group> <new-name>")
		}
		return renameWithReload(dataDir, func(application *app.App) error {
			return application.RenameGroup(rest[1], rest[2], rest[3])
		}, rest[2], rest[3])
	case "rename-rule-provider":
		if len(rest) != 3 {
			return errors.New("usage: clash-cli profiles rename-rule-provider <name> <new-name>")
		}
		return renameWithReload(dataDir, func(application *app.App) error {
			return application.RenameRuleProvider(rest[1], rest[2])
		}, rest[1], rest[2])
	case "rename-proxy-provider":
		if len(rest) != 3 {
			return errors.New("usage: clash-cli profiles rename-proxy-provider <name> <new-name>")
		}
		return renameWithReload(dataDir, func(application *app.App) error {
			return application.RenameProxyProvider(rest[1], rest[2])
		}, rest[1], rest[2])
	case "update":
		if len(rest) < 2 {
			return errors.New("usage: clash-cli profiles update <name>")
		}
		return env.withApp(dataDir, true, func(application cliApplication) error {
			updated, err := application.UpdateProfile(rest[1])
			if err != nil {
				return err
			}
			if application.GetSettings().ActiveProfile == updated.Name {
				if err := application.Reload(); err != nil {
					return err
				}
			}
			fmt.Printf("updated %s\n", updated.Name)
			return nil
		})
	case "delete":
		yes, rest := takeBoolFlag(rest[1:], "yes")
		if len(rest) < 1 {
			return errors.New("usage: clash-cli profiles delete <name> -yes")
		}
		if !yes {
			return errors.New("refusing to delete without -yes")
		}
		name := rest[0]
		return env.withApp(dataDir, false, func(application cliApplication) error {
			if err := application.DeleteProfile(name); err != nil {
				return err
			}
			fmt.Printf("deleted %s\n", name)
			return nil
		})
	default:
		return fmt.Errorf("unknown profiles command %q", rest[0])
	}
}

func runProxy(env commandEnv, args []string) error {
	dataDir, rest := env.takeDataDir(args)
	if len(rest) == 0 || rest[0] == "list" {
		filter := ""
		if len(rest) > 1 {
			filter = rest[1]
		}
		return env.withApp(dataDir, true, func(application cliApplication) error {
			if err := application.ApplyProfileForInspection(); err != nil {
				return err
			}
			data, err := application.Proxies()
			if err != nil {
				return err
			}
			printProxies(data, filter)
			return nil
		})
	}
	switch rest[0] {
	case "select":
		if len(rest) < 3 {
			return errors.New("usage: clash-cli proxy select <group> <node>")
		}
		group, node := rest[1], rest[2]
		return env.withApp(dataDir, true, func(application cliApplication) error {
			if err := application.ApplyProfileForInspection(); err != nil {
				return err
			}
			result, err := application.Select(group, node)
			if err != nil {
				return err
			}
			if result.Message != "" {
				return errors.New(result.Message)
			}
			fmt.Printf("%s -> %s\n", group, node)
			return nil
		})
	case "ip":
		if len(rest) > 2 {
			return errors.New("usage: clash-cli proxy ip [node]")
		}
		node := ""
		if len(rest) == 2 {
			node = rest[1]
		}
		return env.withApp(dataDir, true, func(application cliApplication) error {
			if err := application.ApplyProfileForInspection(); err != nil {
				return err
			}
			if node == "" {
				node = defaultProxyNode(application)
			}
			_, _ = application.WatchRoute(true)
			result, err := application.OutboundIP(node, app.DefaultOutboundIPSources, 10000)
			if err != nil {
				return err
			}
			if result == nil {
				return errors.New("outbound IP probe returned no result")
			}
			routeHeld := checkRouteHeld(application, [][]core.RouteHit{result.Hits}, result.CoreEpoch)
			fmt.Printf("node: %s\n", node)
			fmt.Printf("source: %s\n", result.Url)
			fmt.Printf("body: %s\n", strings.Join(strings.Fields(result.Body), " "))
			fmt.Printf("delay: %d ms\n", result.Delay)
			if len(result.Chains) > 0 {
				fmt.Printf("chains: %s\n", strings.Join(result.Chains, " > "))
			}
			if !routeHeld {
				fmt.Println("route: changed during the probe")
			}
			if result.Error != "" {
				return errors.New("outbound IP probe: " + result.Error)
			}
			return nil
		})
	case "services":
		if len(rest) > 2 {
			return errors.New("usage: clash-cli proxy services [node]")
		}
		node := ""
		if len(rest) == 2 {
			node = rest[1]
		}
		return env.withApp(dataDir, true, func(application cliApplication) error {
			if err := application.ApplyProfileForInspection(); err != nil {
				return err
			}
			if node == "" {
				node = defaultProxyNode(application)
			}
			_, _ = application.WatchRoute(true)
			items, err := application.ServiceCheck(node, nil, 10000)
			if err != nil {
				return err
			}
			routes := make([][]core.RouteHit, 0, len(items))
			for _, item := range items {
				routes = append(routes, item.Hits)
			}
			routeHeld := checkRouteHeld(application, routes, 0)
			fmt.Printf("node: %s\n", node)
			fmt.Printf("%-16s %-20s %-8s %s\n", "SERVICE", "STATUS", "REGION", "DELAY")
			for _, item := range items {
				region := item.Region
				if region == "" {
					region = "-"
				}
				delay := "-"
				if item.Delay > 0 {
					delay = fmt.Sprintf("%d ms", item.Delay)
				}
				fmt.Printf("%-16s %-20s %-8s %s\n", item.Name, item.Status, region, delay)
			}
			if !routeHeld {
				fmt.Println("route: changed during the service check")
			}
			return nil
		})
	case "links":
		if len(rest) > 2 {
			return errors.New("usage: clash-cli proxy links [name]")
		}
		name := ""
		if len(rest) == 2 {
			name = rest[1]
		}
		return env.withApp(dataDir, true, func(application cliApplication) error {
			if err := application.ApplyProfileForInspection(); err != nil {
				return err
			}
			if name == "" {
				name = defaultProxyNode(application)
			}
			data, err := application.Proxies()
			if err != nil {
				return err
			}
			var members []string
			if raw, ok := data.Proxies[name]; ok {
				var view coreclient.ProxyView
				if json.Unmarshal(raw, &view) == nil && len(view.All) > 0 && !view.Hidden {
					members = view.All
				}
			}
			if len(members) > 0 {
				links, err := application.ProxyShareLinks(members)
				if err != nil {
					return err
				}
				for index, member := range members {
					if index < len(links) && links[index] != "" {
						fmt.Printf("%s\t%s\n", member, links[index])
					}
				}
				return nil
			}
			link, err := application.ProxyShareLink(name)
			if err != nil {
				return err
			}
			fmt.Println(link)
			return nil
		})
	default:
		return fmt.Errorf("unknown proxy command %q", rest[0])
	}
}

func defaultProxyNode(application cliApplication) string {
	data, err := application.Proxies()
	if err != nil {
		return ""
	}
	for _, name := range data.All {
		raw, ok := data.Proxies[name]
		if !ok {
			continue
		}
		var view coreclient.ProxyView
		if err := json.Unmarshal(raw, &view); err == nil && !view.Hidden && len(view.All) > 0 && view.Now != "" {
			return view.Now
		}
	}
	return ""
}

func printProxies(data coreclient.ProxiesData, filter string) {
	found := false
	for _, name := range data.All {
		raw, ok := data.Proxies[name]
		if !ok {
			continue
		}
		var group coreclient.ProxyView
		if err := json.Unmarshal(raw, &group); err != nil || group.Hidden || len(group.All) == 0 {
			continue
		}
		if filter != "" && group.Name != filter {
			continue
		}
		found = true
		fmt.Printf("%s (%s) -> %s\n", group.Name, group.Type, group.Now)
		for _, member := range group.All {
			kind := ""
			if memberRaw, ok := data.Proxies[member]; ok {
				var view coreclient.ProxyView
				if json.Unmarshal(memberRaw, &view) == nil {
					kind = view.Type
				}
			}
			marker := " "
			if member == group.Now {
				marker = "*"
			}
			fmt.Printf("  %s %s (%s)\n", marker, member, kind)
		}
	}
	if !found {
		fmt.Println("no proxy groups")
	}
}

func runRules(env commandEnv, args []string) error {
	dataDir, rest := env.takeDataDir(args)
	if len(rest) == 0 || rest[0] == "list" {
		if len(rest) > 1 {
			return errors.New("usage: clash-cli rules list")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			rules, err := application.Rules()
			if err != nil {
				return err
			}
			fmt.Printf("%-24s %-40s %s\n", "TYPE", "PAYLOAD", "TARGET")
			for _, rule := range rules {
				fmt.Printf("%-24s %-40s %s\n", rule.Type, rule.Payload, rule.Target)
			}
			return nil
		})
	}
	switch rest[0] {
	case "added":
		if len(rest) != 1 {
			return errors.New("usage: clash-cli rules added")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			rules, err := application.AddedRules()
			if err != nil {
				return err
			}
			fmt.Printf("%-3s %-18s %s\n", "#", "ID", "RULE")
			for index, rule := range rules {
				fmt.Printf("%-3d %-18s %s\n", index+1, rule.ID, rule.Raw)
			}
			return nil
		})
	case "add":
		if len(rest) < 2 {
			return errors.New("usage: clash-cli rules add <rule>")
		}
		raw := strings.Join(rest[1:], " ")
		return env.withApp(dataDir, false, func(application cliApplication) error {
			rule, err := application.AddAddedRule(raw)
			if err != nil {
				return err
			}
			fmt.Printf("added rule %s\n", rule.ID)
			return nil
		})
	case "edit":
		if len(rest) < 3 {
			return errors.New("usage: clash-cli rules edit <id|position> <rule>")
		}
		raw := strings.Join(rest[2:], " ")
		return env.withApp(dataDir, false, func(application cliApplication) error {
			rules, err := application.AddedRules()
			if err != nil {
				return err
			}
			rule, err := resolveAddedRule(rules, rest[1])
			if err != nil {
				return err
			}
			if err := application.UpdateAddedRule(rule.ID, raw); err != nil {
				return err
			}
			fmt.Printf("updated rule %s\n", rule.ID)
			return nil
		})
	case "delete":
		yes, deleteArgs := takeBoolFlag(rest[1:], "yes")
		if len(deleteArgs) != 1 {
			return errors.New("usage: clash-cli rules delete <id|position> -yes")
		}
		if !yes {
			return errors.New("refusing to delete an added rule without -yes")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			rules, err := application.AddedRules()
			if err != nil {
				return err
			}
			rule, err := resolveAddedRule(rules, deleteArgs[0])
			if err != nil {
				return err
			}
			if err := application.DeleteAddedRule(rule.ID); err != nil {
				return err
			}
			fmt.Printf("deleted rule %s\n", rule.ID)
			return nil
		})
	case "move":
		if len(rest) != 3 {
			return errors.New("usage: clash-cli rules move <id|position> up|down")
		}
		delta := 0
		switch rest[2] {
		case "up":
			delta = -1
		case "down":
			delta = 1
		default:
			return errors.New("rules move direction must be up or down")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			rules, err := application.AddedRules()
			if err != nil {
				return err
			}
			rule, err := resolveAddedRule(rules, rest[1])
			if err != nil {
				return err
			}
			from := -1
			for index := range rules {
				if rules[index].ID == rule.ID {
					from = index
					break
				}
			}
			to := from + delta
			if to < 0 || to >= len(rules) {
				fmt.Printf("rule %s is already at the edge\n", rule.ID)
				return nil
			}
			if err := application.MoveAddedRule(from, to); err != nil {
				return err
			}
			fmt.Printf("moved rule %s to position %d\n", rule.ID, to+1)
			return nil
		})
	default:
		return fmt.Errorf("unknown rules command %q", rest[0])
	}
}

func runDashboard(env commandEnv, args []string) error {
	dataDir, rest := env.takeDataDir(args)
	if len(rest) == 0 {
		return errors.New("usage: clash-cli dashboard install [-url URL] [-listen host:port] | status")
	}
	switch rest[0] {
	case "install":
		sourceURL, _, installArgs, err := takeStringFlag(rest[1:], "url")
		if err != nil {
			return err
		}
		listen, hasListen, installArgs, err := takeStringFlag(installArgs, "listen")
		if err != nil {
			return err
		}
		if len(installArgs) != 0 {
			return errors.New("usage: clash-cli dashboard install [-url URL] [-listen host:port]")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			if hasListen {
				if _, err := app.ApplySetting(application.GetSettings(), "external-controller-address", listen); err != nil {
					return err
				}
			}
			dir, err := dashboard.Install(context.Background(), application.StorageDir(), sourceURL)
			if err != nil {
				return err
			}
			settings := application.GetSettings()
			if !settings.ExternalController {
				if settings, err = application.ModifySetting("external-controller", "true"); err != nil {
					return err
				}
			}
			if hasListen {
				if settings, err = application.ModifySetting("external-controller-address", listen); err != nil {
					return err
				}
			}
			if settings, err = application.ModifySetting("external-ui", "true"); err != nil {
				return err
			}
			fmt.Printf("dashboard installed in %s\n", dir)
			if url := dashboard.URL(settings.ExternalControllerAddress); url != "" {
				fmt.Printf("dashboard: %s\n", url)
			}
			fmt.Printf("external-controller-secret=%s\n", settings.ExternalControllerSecret)
			return nil
		})
	case "status":
		if len(rest) != 1 {
			return errors.New("usage: clash-cli dashboard status")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			settings := application.GetSettings()
			storageDir := application.StorageDir()
			fmt.Printf("installed=%t\n", dashboard.Installed(storageDir))
			fmt.Printf("directory=%s\n", dashboard.Dir(storageDir))
			fmt.Printf("external-ui=%t\n", settings.ExternalUI)
			fmt.Printf("external-controller=%t\n", settings.ExternalController)
			fmt.Printf("external-controller-address=%s\n", settings.ExternalControllerAddress)
			if settings.ExternalUI && settings.ExternalController {
				fmt.Printf("dashboard=%s\n", dashboard.URL(settings.ExternalControllerAddress))
			}
			return nil
		})
	default:
		return fmt.Errorf("unknown dashboard command %q", rest[0])
	}
}

func runSettings(env commandEnv, args []string) error {
	dataDir, rest := env.takeDataDir(args)
	if len(rest) == 0 || rest[0] == "show" {
		return env.withApp(dataDir, false, func(application cliApplication) error {
			printSettings(application.GetSettings())
			return nil
		})
	}
	if rest[0] == "edit" {
		if len(rest) != 2 {
			return errors.New("usage: clash-cli settings edit <key>")
		}
		key := rest[1]
		return env.withApp(dataDir, false, func(application cliApplication) error {
			document, err := settingDocument(application.GetSettings(), key)
			if err != nil {
				return err
			}
			updated, err := editSettingDocument(key, document)
			if err != nil {
				return err
			}
			if _, err := application.ModifySetting(key, string(updated)); err != nil {
				return err
			}
			printSettings(application.GetSettings())
			return nil
		})
	}
	if rest[0] != "set" {
		return fmt.Errorf("unknown settings command %q", rest[0])
	}
	if len(rest) < 3 {
		return errors.New("usage: clash-cli settings set <key> <value>")
	}
	key, value := rest[1], rest[2]
	return env.withApp(dataDir, false, func(application cliApplication) error {
		if _, err := application.ModifySetting(key, value); err != nil {
			return err
		}
		printSettings(application.GetSettings())
		return nil
	})
}

func runFilters(env commandEnv, args []string) error {
	dataDir, rest := env.takeDataDir(args)
	if len(rest) == 0 || rest[0] == "list" {
		return env.withApp(dataDir, false, func(application cliApplication) error {
			printFilters(application.GetSettings().Filters)
			return nil
		})
	}
	switch rest[0] {
	case "add":
		if len(rest) < 3 {
			return errors.New("usage: clash-cli filters add <label> <regex>")
		}
		label := rest[1]
		pattern := strings.Join(rest[2:], " ")
		return env.withApp(dataDir, false, func(application cliApplication) error {
			filters, err := app.AddFilter(application.GetSettings().Filters, label, pattern)
			if err != nil {
				return err
			}
			return saveFilterPresets(application, filters)
		})
	case "edit":
		label, labelSet, remaining, err := takeStringFlag(rest[1:], "label")
		if err != nil {
			return err
		}
		pattern, patternSet, remaining, err := takeStringFlag(remaining, "regex")
		if err != nil {
			return err
		}
		if len(remaining) != 1 || (!labelSet && !patternSet) {
			return errors.New("usage: clash-cli filters edit <label|index> [-label new] [-regex regex]")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			filters := application.GetSettings().Filters
			index, err := app.FilterIndex(filters, remaining[0])
			if err != nil {
				return err
			}
			if !labelSet {
				label = filters[index].Label
			}
			if !patternSet {
				pattern = filters[index].Regex
			}
			updated, err := app.ReplaceFilter(filters, index, label, pattern)
			if err != nil {
				return err
			}
			return saveFilterPresets(application, updated)
		})
	case "delete":
		yes, remaining := takeBoolFlag(rest[1:], "yes")
		if len(remaining) != 1 {
			return errors.New("usage: clash-cli filters delete <label|index> -yes")
		}
		if !yes {
			return errors.New("refusing to delete a filter preset without -yes")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			filters := application.GetSettings().Filters
			index, err := app.FilterIndex(filters, remaining[0])
			if err != nil {
				return err
			}
			updated, err := app.RemoveFilter(filters, index)
			if err != nil {
				return err
			}
			return saveFilterPresets(application, updated)
		})
	case "move":
		if len(rest) != 3 || (rest[2] != "up" && rest[2] != "down") {
			return errors.New("usage: clash-cli filters move <label|index> up|down")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			filters := application.GetSettings().Filters
			index, err := app.FilterIndex(filters, rest[1])
			if err != nil {
				return err
			}
			target := index + 1
			if rest[2] == "up" {
				target = index - 1
			}
			if target < 0 || target >= len(filters) {
				return fmt.Errorf("filter %q is already at the %s", filters[index].Label, rest[2])
			}
			updated, err := app.MoveFilter(filters, index, target)
			if err != nil {
				return err
			}
			return saveFilterPresets(application, updated)
		})
	default:
		return fmt.Errorf("unknown filters command %q", rest[0])
	}
}

func saveFilterPresets(application cliApplication, filters []app.Filter) error {
	document, err := app.EncodeFilters(filters)
	if err != nil {
		return err
	}
	updated, err := application.ModifySetting("filters", document)
	if err != nil {
		return err
	}
	printFilters(updated.Filters)
	return nil
}

func printFilters(filters []app.Filter) {
	if len(filters) == 0 {
		fmt.Println("no filter presets")
		return
	}
	fmt.Printf("%-4s %-24s %s\n", "#", "LABEL", "REGEX")
	for index, filter := range filters {
		fmt.Printf("%-4d %-24s %s\n", index+1, filter.Label, filter.Regex)
	}
}

func settingDocument(settings app.Settings, key string) ([]byte, error) {
	var value any
	switch key {
	case "hosts":
		value = settings.Hosts
	case "app-dns":
		value = settings.AppDNS
	case "app-tun":
		value = settings.AppTUN
	case "user-agents":
		value = settings.UserAgents
	case "bypass-domain":
		value = settings.BypassDomain
	case "filters":
		value = settings.Filters
	default:
		return nil, fmt.Errorf(
			"settings edit supports hosts, app-dns, app-tun, user-agents, bypass-domain, and filters, not %q",
			key,
		)
	}
	return yaml.Marshal(value)
}

func editSettingDocument(key string, document []byte) ([]byte, error) {
	temp, err := os.CreateTemp("", "clash-cli-"+key+"-*.yaml")
	if err != nil {
		return nil, err
	}
	path := temp.Name()
	defer os.Remove(path)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return nil, err
	}
	if _, err := temp.Write(document); err != nil {
		_ = temp.Close()
		return nil, err
	}
	if err := temp.Close(); err != nil {
		return nil, err
	}
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	fields := strings.Fields(editor)
	if len(fields) == 0 {
		return nil, errors.New("editor is empty")
	}
	command := exec.Command(fields[0], append(fields[1:], path)...)
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := command.Run(); err != nil {
		return nil, fmt.Errorf("editor %q: %w", fields[0], err)
	}
	return os.ReadFile(path)
}

func runProviders(env commandEnv, args []string) error {
	dataDir, rest := env.takeDataDir(args)
	if len(rest) == 0 || rest[0] == "list" {
		return env.withApp(dataDir, true, func(application cliApplication) error {
			if err := application.ApplyProfileForInspection(); err != nil {
				return err
			}
			providers, err := application.Providers()
			if err != nil {
				return err
			}
			fmt.Printf("%-24s %-8s %-8s %-6s %-17s %s\n", "NAME", "TYPE", "VEHICLE", "COUNT", "UPDATED", "PATH")
			for _, provider := range providers {
				updated := ""
				if !provider.UpdateAt.IsZero() {
					updated = provider.UpdateAt.Format("2006-01-02 15:04")
				}
				fmt.Printf(
					"%-24s %-8s %-8s %-6d %-17s %s\n",
					provider.Name,
					provider.Type,
					provider.VehicleType,
					provider.Count,
					updated,
					provider.Path,
				)
			}
			return nil
		})
	}
	switch rest[0] {
	case "update":
		if len(rest) != 2 {
			return errors.New("usage: clash-cli providers update <name>")
		}
		return env.withApp(dataDir, true, func(application cliApplication) error {
			if err := application.ApplyProfileForInspection(); err != nil {
				return err
			}
			if err := application.UpdateProvider(rest[1]); err != nil {
				return err
			}
			fmt.Printf("updated %s\n", rest[1])
			return nil
		})
	case "sideload":
		if len(rest) != 3 {
			return errors.New("usage: clash-cli providers sideload <name> <file|->")
		}
		var data []byte
		var err error
		if rest[2] == "-" {
			data, err = io.ReadAll(io.LimitReader(os.Stdin, 16<<20))
		} else {
			data, err = os.ReadFile(rest[2])
		}
		if err != nil {
			return err
		}
		return env.withApp(dataDir, true, func(application cliApplication) error {
			if err := application.ApplyProfileForInspection(); err != nil {
				return err
			}
			if err := application.SideLoadProvider(rest[1], data); err != nil {
				return err
			}
			fmt.Printf("sideloaded %s\n", rest[1])
			return nil
		})
	case "preview":
		if len(rest) != 2 {
			return errors.New("usage: clash-cli providers preview <name>")
		}
		return env.withApp(dataDir, true, func(application cliApplication) error {
			if err := application.ApplyProfileForInspection(); err != nil {
				return err
			}
			text, err := application.PreviewProvider(rest[1])
			if err != nil {
				return err
			}
			fmt.Print(text)
			if text != "" && !strings.HasSuffix(text, "\n") {
				fmt.Println()
			}
			return nil
		})
	default:
		return fmt.Errorf("unknown providers command %q", rest[0])
	}
}

func runRuleProviders(env commandEnv, args []string) error {
	dataDir, rest := env.takeDataDir(args)
	if len(rest) == 0 || rest[0] == "list" {
		return env.withApp(dataDir, false, func(application cliApplication) error {
			providers, err := application.RuleProviders()
			if err != nil {
				return err
			}
			fmt.Printf("%-24s %-10s %-8s %s\n", "LABEL", "BEHAVIOR", "FORMAT", "URL")
			for _, provider := range providers {
				fmt.Printf("%-24s %-10s %-8s %s\n", provider.Label, provider.Behavior, provider.Format, provider.URL)
			}
			return nil
		})
	}
	switch rest[0] {
	case "add":
		behavior, _, rest, err := takeStringFlag(rest[1:], "behavior")
		if err != nil {
			return err
		}
		format, _, rest, err := takeStringFlag(rest, "format")
		if err != nil {
			return err
		}
		if len(rest) != 2 {
			return errors.New("usage: clash-cli rule-providers add <label> <url> [-behavior domain|ipcidr|classical] [-format yaml|text|mrs]")
		}
		return env.withApp(dataDir, true, func(application cliApplication) error {
			provider, err := application.AddRuleProvider(rest[0], rest[1], behavior, format)
			if err != nil {
				return err
			}
			fmt.Printf("added %s (%s/%s)\n", provider.Label, provider.Behavior, provider.Format)
			return nil
		})
	case "import":
		if len(rest) != 3 {
			return errors.New("usage: clash-cli rule-providers import <label> <path>")
		}
		return env.withApp(dataDir, true, func(application cliApplication) error {
			provider, err := application.AddRuleProviderFile(rest[1], rest[2])
			if err != nil {
				return err
			}
			fmt.Printf("imported %s (%s/%s)\n", provider.Label, provider.Behavior, provider.Format)
			return nil
		})
	case "edit":
		label, labelSet, rest, err := takeStringFlag(rest[1:], "label")
		if err != nil {
			return err
		}
		address, urlSet, rest, err := takeStringFlag(rest, "url")
		if err != nil {
			return err
		}
		behavior, behaviorSet, rest, err := takeStringFlag(rest, "behavior")
		if err != nil {
			return err
		}
		format, formatSet, rest, err := takeStringFlag(rest, "format")
		if err != nil {
			return err
		}
		if len(rest) != 1 || (!labelSet && !urlSet && !behaviorSet && !formatSet) {
			return errors.New("usage: clash-cli rule-providers edit <label> [-label new] [-url url] [-behavior b] [-format f]")
		}
		return env.withApp(dataDir, true, func(application cliApplication) error {
			providers, err := application.RuleProviders()
			if err != nil {
				return err
			}
			current, ok := findRuleProvider(providers, rest[0])
			if !ok {
				return fmt.Errorf("rule provider %q not found", rest[0])
			}
			if !labelSet {
				label = current.Label
			}
			if !urlSet {
				address = current.URL
			}
			if !behaviorSet {
				behavior = current.Behavior
			}
			if !formatSet {
				format = current.Format
			}
			if urlSet && !behaviorSet && !formatSet {
				behavior, format = "", ""
			}
			provider, err := application.UpdateRuleProvider(current.Label, label, address, behavior, format)
			if err != nil {
				return err
			}
			fmt.Printf("updated %s\n", provider.Label)
			return nil
		})
	case "remove":
		yes, rest := takeBoolFlag(rest[1:], "yes")
		if len(rest) != 1 {
			return errors.New("usage: clash-cli rule-providers remove <label> -yes")
		}
		if !yes {
			return errors.New("refusing to remove a rule provider without -yes")
		}
		return env.withApp(dataDir, true, func(application cliApplication) error {
			if err := application.DeleteRuleProvider(rest[0]); err != nil {
				return err
			}
			fmt.Printf("removed %s\n", rest[0])
			return nil
		})
	case "move":
		if len(rest) != 3 || (rest[2] != "up" && rest[2] != "down") {
			return errors.New("usage: clash-cli rule-providers move <label> up|down")
		}
		delta := 1
		if rest[2] == "up" {
			delta = -1
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			if err := application.MoveRuleProvider(rest[1], delta); err != nil {
				return err
			}
			fmt.Printf("moved %s %s\n", rest[1], rest[2])
			return nil
		})
	case "sync":
		if len(rest) != 2 {
			return errors.New("usage: clash-cli rule-providers sync <label>")
		}
		return env.withApp(dataDir, true, func(application cliApplication) error {
			provider, err := application.SyncRuleProvider(rest[1])
			if err != nil {
				return err
			}
			fmt.Printf("synced %s (%s/%s)\n", provider.Label, provider.Behavior, provider.Format)
			return nil
		})
	case "preview":
		if len(rest) != 2 {
			return errors.New("usage: clash-cli rule-providers preview <label>")
		}
		return env.withApp(dataDir, true, func(application cliApplication) error {
			text, err := application.PreviewRuleProvider(rest[1])
			if err != nil {
				return err
			}
			fmt.Print(text)
			if text != "" && !strings.HasSuffix(text, "\n") {
				fmt.Println()
			}
			return nil
		})
	default:
		return fmt.Errorf("unknown rule-providers command %q", rest[0])
	}
}

func runGeo(env commandEnv, args []string) error {
	dataDir, rest := env.takeDataDir(args)
	if len(rest) == 0 || rest[0] != "update" {
		return errors.New("usage: clash-cli geo update [MMDB|ASN|GEOIP|GEOSITE]")
	}
	resources := app.GeoResources
	if len(rest) == 2 {
		resource, ok := app.ValidGeoResource(rest[1])
		if !ok {
			return fmt.Errorf("unknown geo resource %q", rest[1])
		}
		resources = []string{resource}
	} else if len(rest) > 2 {
		return errors.New("usage: clash-cli geo update [MMDB|ASN|GEOIP|GEOSITE]")
	}
	return withLocalApp(dataDir, true, func(application *app.App) error {
		for _, resource := range resources {
			if err := application.UpdateGeo(resource); err != nil {
				return err
			}
			if err := waitGeoUpdate(application, resource, 3*time.Minute); err != nil {
				return err
			}
		}
		return nil
	})
}

func waitGeoUpdate(application *app.App, resource string, timeout time.Duration) error {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case event := <-application.Events():
			update, ok := event.GeoUpdate()
			if !ok || !strings.EqualFold(update.Type, resource) || update.Updating {
				continue
			}
			if update.Error != "" {
				return fmt.Errorf("%s update: %s", resource, update.Error)
			}
			if update.Skipped {
				fmt.Printf("%s update skipped\n", resource)
			} else {
				fmt.Printf("%s updated\n", resource)
			}
			return nil
		case <-timer.C:
			return fmt.Errorf("timed out waiting for the %s update", resource)
		}
	}
}

func findRuleProvider(providers []catalog.RuleProvider, reference string) (catalog.RuleProvider, bool) {
	for _, provider := range providers {
		if provider.Label == reference || provider.ID == reference {
			return provider, true
		}
	}
	return catalog.RuleProvider{}, false
}

func runBackup(env commandEnv, args []string) error {
	dataDir, rest := env.takeDataDir(args)
	remote, remoteSet, rest, err := takeStringFlag(rest, "remote")
	if err != nil {
		return err
	}
	webdavMode, rest := takeBoolFlag(rest, "webdav")
	if webdavMode {
		if len(rest) > 1 {
			return errors.New("usage: clash-cli backup --webdav [-remote <file>] [archive-path]")
		}
		archivePath := ""
		if len(rest) == 1 {
			archivePath, err = filepath.Abs(rest[0])
			if err != nil {
				return err
			}
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			summary, err := application.WebDAVBackup(context.Background(), archivePath, remote)
			if err != nil {
				return err
			}
			fmt.Printf("backup uploaded to %s (%d profiles)\n", summary.Path, summary.Profiles)
			return nil
		})
	}
	if remoteSet {
		return errors.New("-remote requires --webdav")
	}
	if len(rest) != 1 {
		return errors.New("usage: clash-cli backup [--webdav [-remote <file>]] [archive-path]")
	}
	archivePath, err := filepath.Abs(rest[0])
	if err != nil {
		return err
	}
	return env.withApp(dataDir, false, func(application cliApplication) error {
		summary, err := application.CreateBackup(archivePath)
		if err != nil {
			return err
		}
		fmt.Printf("backup written to %s (%d profiles)\n", summary.Path, summary.Profiles)
		return nil
	})
}
func runRestore(env commandEnv, args []string) error {
	dataDir, rest := env.takeDataDir(args)
	remote, remoteSet, rest, err := takeStringFlag(rest, "remote")
	if err != nil {
		return err
	}
	webdavMode, rest := takeBoolFlag(rest, "webdav")
	profilesOnly, rest := takeBoolFlag(rest, "profiles-only")
	strategyValue, strategySet, rest, err := takeStringFlag(rest, "strategy")
	if err != nil {
		return err
	}
	yes, rest := takeBoolFlag(rest, "yes")
	if !yes {
		return errors.New("refusing to restore without -yes")
	}
	options := app.RestoreOptions{ProfilesOnly: profilesOnly}
	if strategySet {
		strategy, err := app.ParseRestoreStrategy(strategyValue)
		if err != nil {
			return err
		}
		options.Strategy = strategy
	}
	if webdavMode {
		if len(rest) > 1 {
			return errors.New("usage: clash-cli restore --webdav [-remote <file>] [-profiles-only] [-strategy compatible|override] -yes [archive-path]")
		}
		archivePath := ""
		if len(rest) == 1 {
			archivePath = rest[0]
		}
		settings, err := app.LoadWebDAVSettings(dataDir)
		if err != nil {
			return err
		}
		summary, err := app.WebDAVRestoreWithStateOptions(context.Background(), dataDir, archivePath, settings, remote, options)
		if err != nil {
			return err
		}
		fmt.Printf("restored %d profiles from %s\n", summary.Profiles, summary.Path)
		return nil
	}
	if remoteSet {
		return errors.New("-remote requires --webdav")
	}
	if len(rest) != 1 {
		return errors.New("usage: clash-cli restore [-profiles-only] [-strategy compatible|override] <path> -yes")
	}
	archivePath, err := filepath.Abs(rest[0])
	if err != nil {
		return err
	}
	return env.withApp(dataDir, false, func(application cliApplication) error {
		summary, err := application.RestoreBackupWithOptions(archivePath, options)
		if err != nil {
			return err
		}
		fmt.Printf("restored %d profiles from %s\n", summary.Profiles, summary.Path)
		return nil
	})
}

func runUpdate(args []string) error {
	command := "check"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command = args[0]
		args = args[1:]
	}
	switch command {
	case "check":
		return runUpdateCheck(args)
	case "download":
		return runUpdateDownload(args)
	default:
		return fmt.Errorf("unknown update command %q", command)
	}
}

func runUpdateCheck(args []string) error {
	fs := flag.NewFlagSet("update check", flag.ContinueOnError)
	repo := fs.String("repo", update.DefaultRepository, "GitHub repository")
	current := fs.String("current", version, "current version")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	client := update.Client{Repository: *repo, UserAgent: "clash-cli/" + *current}
	release, err := client.Latest(context.Background())
	if err != nil {
		return fmt.Errorf("check for updates: %w", err)
	}
	hasUpdate := update.HasUpdate(*current, release.TagName)
	fmt.Printf("current: %s\n", *current)
	fmt.Printf("latest: %s\n", release.TagName)
	if hasUpdate {
		fmt.Println("status: update available")
	} else {
		fmt.Println("status: current")
	}
	if release.HTMLURL != "" {
		fmt.Printf("release: %s\n", release.HTMLURL)
	}
	assetName := update.DefaultAssetName(release, runtime.GOOS, runtime.GOARCH)
	if assetName != "" {
		fmt.Printf("asset: %s\n", assetName)
	}
	if hasUpdate {
		fmt.Print(update.Instructions(assetName, release.TagName))
	}
	return nil
}

func runUpdateDownload(args []string) error {
	fs := flag.NewFlagSet("update download", flag.ContinueOnError)
	repo := fs.String("repo", update.DefaultRepository, "GitHub repository")
	current := fs.String("current", version, "current version")
	assetName := fs.String("asset", "", "release asset to download")
	output := fs.String("o", "", "destination file or directory")
	noVerify := fs.Bool("no-verify", false, "skip checksum verification")
	force := fs.Bool("force", false, "download even when the build is current")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	client := update.Client{Repository: *repo, UserAgent: "clash-cli/" + *current}
	release, err := client.Latest(context.Background())
	if err != nil {
		return fmt.Errorf("check for updates: %w", err)
	}
	if !*force && !update.HasUpdate(*current, release.TagName) {
		fmt.Printf("clash-cli %s is current (latest %s)\n", *current, release.TagName)
		return nil
	}
	name := strings.TrimSpace(*assetName)
	if name == "" {
		name = update.DefaultAssetName(release, runtime.GOOS, runtime.GOARCH)
	}
	if name == "" {
		return errors.New("the release publishes no asset for this platform; use -asset")
	}
	if len(release.Assets) > 0 {
		if _, ok := update.SelectAsset(release, runtime.GOOS, runtime.GOARCH); !ok && *assetName == "" {
			return fmt.Errorf("release %s has no asset for %s/%s; list assets with -asset", release.TagName, runtime.GOOS, runtime.GOARCH)
		}
	}
	path, err := client.DownloadWithChecksum(context.Background(), release, name, *output, !*noVerify)
	if err != nil {
		if !*noVerify && (strings.Contains(err.Error(), "checksum") || strings.Contains(err.Error(), "SHA-256")) {
			return fmt.Errorf("%w (use -no-verify only for assets without a published checksum)", err)
		}
		return err
	}
	fmt.Printf("downloaded: %s\n", path)
	if *noVerify {
		fmt.Println("checksum: not verified")
	} else {
		fmt.Println("checksum: verified")
	}
	fmt.Print(update.Instructions(name, release.TagName))
	return nil
}

func runDaemon(env commandEnv, args []string) error {
	dataDir, rest := env.takeDataDir(args)
	socketPath, _, rest, err := takeStringFlag(rest, "socket")
	if err != nil {
		return err
	}
	if socketPath == "" {
		socketPath = env.daemonSocket
	}
	startCore, rest := takeBoolFlag(rest, "start")
	acceptDisclaimer, rest := takeBoolFlag(rest, "accept-disclaimer")
	if len(rest) == 0 {
		return errors.New("usage: clash-cli daemon run|status|stop|install-service|uninstall-service|service-status [-socket path] [-start]")
	}
	switch rest[0] {
	case "install-service", "uninstall-service", "service-status":
		if startCore || (acceptDisclaimer && rest[0] != "install-service") {
			return fmt.Errorf("-start and -accept-disclaimer are not valid with daemon %s", rest[0])
		}
		unitName, _, serviceArgs, err := takeStringFlag(rest[1:], "unit")
		if err != nil {
			return err
		}
		if len(serviceArgs) != 0 {
			return fmt.Errorf("unknown daemon %s argument %q", rest[0], serviceArgs[0])
		}
		absoluteDataDir, err := filepath.Abs(dataDir)
		if err != nil {
			return err
		}
		options := service.Options{UnitName: unitName, DataDir: absoluteDataDir}
		switch rest[0] {
		case "install-service":
			if err := ensureDisclaimer(dataDir, acceptDisclaimer, false, os.Stdin, os.Stdout); err != nil {
				return err
			}
			status, err := service.Install(options)
			if err != nil {
				return err
			}
			fmt.Printf("unit=%s\n", status.UnitPath)
			fmt.Printf("enabled=%t\n", status.Enabled)
			fmt.Printf("active=%t\n", status.Active)
			fmt.Println("the unit runs as your user; no root is required")
			return nil
		case "uninstall-service":
			if err := service.Uninstall(options); err != nil {
				return err
			}
			fmt.Println("daemon user service removed")
			return nil
		default:
			status, err := service.Query(options)
			if err != nil {
				return err
			}
			fmt.Printf("unit=%s\n", status.UnitPath)
			fmt.Printf("installed=%t\n", status.Installed)
			fmt.Printf("enabled=%t\n", status.Enabled)
			fmt.Printf("active=%t\n", status.Active)
			return nil
		}
	case "run":
		if len(rest) != 1 {
			return errors.New("usage: clash-cli daemon run [-socket path] [-start] [-accept-disclaimer]")
		}
		if err := ensureDisclaimer(dataDir, acceptDisclaimer, false, os.Stdin, os.Stdout); err != nil {
			return err
		}
		return withLocalApp(dataDir, false, func(application *app.App) error {
			if startCore {
				if err := application.Start(); err != nil {
					fmt.Fprintf(os.Stderr, "warning: cannot start the core: %v\n", err)
				} else {
					fmt.Fprintln(os.Stderr, "core started")
				}
			}
			path, err := resolveDaemonSocket(application.DataDir, socketPath)
			if err != nil {
				return err
			}
			server, err := daemon.New(daemon.Config{
				DataDir:    application.DataDir,
				SocketPath: path,
				Backend:    application,
				Prepare:    application.InitCore,
			})
			if err != nil {
				return err
			}
			sink := application.AddSink(server.Broadcast)
			defer application.RemoveSink(sink)
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			runErr := make(chan error, 1)
			go func() { runErr <- server.Run(ctx) }()
			select {
			case <-server.Ready():
				fmt.Printf("daemon listening on %s\n", server.SocketPath())
				application.StartScheduler(ctx)
				application.StartConnectivityWatch(ctx)
				return <-runErr
			case err := <-runErr:
				return err
			}
		})
	case "status", "stop":
		if startCore || acceptDisclaimer {
			return fmt.Errorf("-start and -accept-disclaimer are not valid with daemon %s", rest[0])
		}
		if len(rest) != 1 {
			return fmt.Errorf("usage: clash-cli daemon %s [-socket path]", rest[0])
		}
		path, err := resolveDaemonSocket(dataDir, socketPath)
		if err != nil {
			return err
		}
		if rest[0] == "stop" {
			err := daemon.StopDataDir(dataDir, path)
			if errors.Is(err, daemon.ErrNotRunning) {
				fmt.Println("daemon is not running")
				return nil
			}
			if err != nil {
				return err
			}
			fmt.Println("daemon stopped")
			return nil
		}
		client, err := daemon.DialConfig{
			SocketPath:  path,
			ResponseDir: filepath.Join(dataDir, "responses"),
			Timeout:     5 * time.Second,
		}.Dial()
		if err != nil {
			if errors.Is(err, daemon.ErrNotRunning) {
				return daemon.ErrNotRunning
			}
			return err
		}
		defer client.Close()
		var pong struct {
			Pong bool `json:"pong"`
		}
		if err := client.Call(control.MethodDaemonPing, nil, &pong); err != nil {
			return err
		}
		var status app.Status
		if err := client.Call(control.MethodDaemonStatus, nil, &status); err != nil {
			return err
		}
		fmt.Printf("socket=%s\n", path)
		fmt.Printf("running=%t\n", status.Running)
		fmt.Printf("active-profile=%s\n", status.ActiveProfile)
		fmt.Printf("core-initialized=%t\n", status.CoreInitialized)
		return nil
	default:
		return fmt.Errorf("unknown daemon command %q", rest[0])
	}
}

func resolveDaemonSocket(dataDir, override string) (string, error) {
	if override == "" {
		return daemon.DefaultSocketPath(dataDir)
	}
	path, err := filepath.Abs(override)
	if err != nil {
		return "", err
	}
	return path, nil
}

func runHelper(env commandEnv, args []string) error {
	dataDir, rest := env.takeDataDir(args)
	if len(rest) == 0 {
		return errors.New("usage: clash-cli helper status|logs|install|uninstall")
	}
	switch rest[0] {
	case "status":
		if len(rest) != 1 {
			return errors.New("usage: clash-cli helper status")
		}
		return withLocalApp(dataDir, false, func(application *app.App) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			status, err := application.HelperStatus(ctx)
			if err != nil {
				return err
			}
			fmt.Printf("socket=%s\n", status.SocketPath)
			fmt.Printf("protocol=%s\n", status.Protocol)
			fmt.Printf("helper=%s\n", status.HelperPath)
			fmt.Printf("core=%s\n", status.CorePath)
			fmt.Printf("core-sha256=%s\n", status.CoreSHA256)
			return nil
		})
	case "logs":
		if len(rest) != 1 {
			return errors.New("usage: clash-cli helper logs")
		}
		return withLocalApp(dataDir, false, func(application *app.App) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			logs, err := application.HelperLogs(ctx)
			if err != nil {
				return err
			}
			fmt.Print(logs)
			if logs != "" && !strings.HasSuffix(logs, "\n") {
				fmt.Println()
			}
			return nil
		})
	case "install", "uninstall":
		if len(rest) != 1 {
			return fmt.Errorf("usage: clash-cli helper %s", rest[0])
		}
		helperPath, err := app.HelperExecutable()
		if err != nil {
			return err
		}
		return app.RunHelperInstall(helperPath, rest[0])
	default:
		return fmt.Errorf("unknown helper command %q", rest[0])
	}
}

func runWebDAV(env commandEnv, args []string) error {
	dataDir, rest := env.takeDataDir(args)
	if len(rest) == 0 {
		return errors.New("usage: clash-cli webdav show|set|test")
	}
	switch rest[0] {
	case "show":
		if len(rest) != 1 {
			return errors.New("usage: clash-cli webdav show")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			settings, err := application.WebDAVSettings()
			if err != nil {
				return err
			}
			printWebDAVSettings(os.Stdout, settings.Redacted())
			return nil
		})
	case "set":
		return runWebDAVSet(env, dataDir, rest[1:])
	case "test":
		if len(rest) != 1 {
			return errors.New("usage: clash-cli webdav test")
		}
		return env.withApp(dataDir, false, func(application cliApplication) error {
			settings, err := application.WebDAVSettings()
			if err != nil {
				return err
			}
			if err := application.CheckWebDAV(context.Background()); err != nil {
				return err
			}
			fmt.Printf("webdav connection ok: %s\n", settings.URL)
			return nil
		})
	default:
		return fmt.Errorf("unknown webdav command %q", rest[0])
	}
}
func runWebDAVSet(env commandEnv, dataDir string, args []string) error {
	urlValue, urlSet, rest, err := takeStringFlag(args, "url")
	if err != nil {
		return err
	}
	userValue, userSet, rest, err := takeStringFlag(rest, "user")
	if err != nil {
		return err
	}
	passwordValue, passwordSet, rest, err := takeStringFlag(rest, "password")
	if err != nil {
		return err
	}
	pathValue, pathSet, rest, err := takeStringFlag(rest, "path")
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return fmt.Errorf("unexpected webdav set argument %q", rest[0])
	}
	if !urlSet || strings.TrimSpace(urlValue) == "" || !userSet || strings.TrimSpace(userValue) == "" {
		return errors.New("usage: clash-cli webdav set -url <url> -user <user> [-password <pass>] [-path <remote-dir>]")
	}
	if !passwordSet {
		passwordValue = os.Getenv("CLASH_CLI_WEBDAV_PASSWORD")
	}
	if passwordValue == "" {
		return errors.New("missing webdav password: pass -password or set CLASH_CLI_WEBDAV_PASSWORD")
	}
	return env.withApp(dataDir, false, func(application cliApplication) error {
		remotePath := app.DefaultWebDAVRemotePath
		if pathSet {
			remotePath = pathValue
		} else if existing, loadErr := application.WebDAVSettings(); loadErr == nil {
			remotePath = existing.RemotePath
		}
		settings := app.WebDAVSettings{
			URL:        strings.TrimSpace(urlValue),
			Username:   userValue,
			Password:   passwordValue,
			RemotePath: strings.TrimSpace(remotePath),
		}
		if err := application.SaveWebDAVSettings(settings); err != nil {
			return err
		}
		fmt.Println("webdav settings saved")
		printWebDAVSettings(os.Stdout, settings.Redacted())
		return nil
	})
}
func printWebDAVSettings(w io.Writer, settings app.WebDAVSettings) {
	fmt.Fprintf(w, "url=%s\n", settings.URL)
	fmt.Fprintf(w, "username=%s\n", settings.Username)
	if settings.Password == "" {
		fmt.Fprintln(w, "password=(not set)")
	} else {
		fmt.Fprintf(w, "password=%s\n", app.RedactedPassword)
	}
	fmt.Fprintf(w, "remote-path=%s\n", settings.RemotePath)
}

func runCheckCommand(env commandEnv, args []string) error {
	dataDir, rest := env.takeDataDir(args)
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	configPath := fs.String("config", "", "import and activate a local YAML profile")
	subscription := fs.String("url", "", "import and activate a subscription URL")
	acceptDisclaimer := fs.Bool("accept-disclaimer", false, "accept the disclaimer non-interactively")
	if err := fs.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *configPath != "" && *subscription != "" {
		return errors.New("-config and -url cannot be used together")
	}
	if err := ensureDisclaimer(dataDir, *acceptDisclaimer, false, os.Stdin, os.Stdout); err != nil {
		return err
	}
	return withLocalApp(dataDir, true, func(application *app.App) error {
		if source := firstNonEmpty(*configPath, *subscription); source != "" {
			profile, err := application.ImportProfile(source)
			if err != nil {
				return err
			}
			if err := application.Activate(profile.Name); err != nil {
				return err
			}
		}
		return runCheck(application)
	})
}

func runCheck(application *app.App) error {
	profile, ok := application.ActiveProfile()
	if !ok {
		return errors.New("no active profile; pass -config or -url")
	}
	if err := application.Start(); err != nil {
		return err
	}
	time.Sleep(500 * time.Millisecond)

	proxies, proxyErr := application.Proxies()
	traffic, trafficErr := application.Traffic()
	total, totalErr := application.TotalTraffic()
	connections, connectionErr := application.Connections()

	fmt.Printf("profile: %s\n", profile.Name)
	fmt.Printf("core: running\n")
	fmt.Printf("events: %d\n", drainEvents(application.Events()))
	if proxyErr != nil {
		fmt.Printf("proxies: %v\n", proxyErr)
	} else {
		fmt.Printf("outbounds: %d\n", len(proxies.All))
		fmt.Printf("proxies: %d\n", len(proxies.Proxies))
	}
	if trafficErr == nil {
		fmt.Printf("traffic: up=%d down=%d\n", traffic.Up, traffic.Down)
	}
	if totalErr == nil {
		fmt.Printf("total: up=%d down=%d\n", total.Up, total.Down)
	}
	if connectionErr == nil {
		fmt.Printf("connections: %d\n", len(connections.Connections))
	}
	if err := application.Stop(); err != nil {
		fmt.Fprintf(os.Stderr, "warning: %v\n", err)
	}
	return nil
}

func parseImportRequests(args []string) ([]app.ImportRequest, error) {
	requests := make([]app.ImportRequest, 0, len(args))
	label := ""
	ageKey := ""
	for _, arg := range args {
		switch {
		case strings.HasPrefix(arg, "label="):
			label = strings.TrimSpace(strings.TrimPrefix(arg, "label="))
			if label == "" {
				return nil, errors.New("import label is empty")
			}
		case strings.HasPrefix(arg, "age-key="):
			ageKey = strings.TrimSpace(strings.TrimPrefix(arg, "age-key="))
			if ageKey == "" {
				return nil, errors.New("import age secret key is empty")
			}
		default:
			requests = append(requests, app.ImportRequest{
				Source:       arg,
				Label:        label,
				AgeSecretKey: ageKey,
			})
			label = ""
			ageKey = ""
		}
	}
	if len(requests) == 0 {
		return nil, errors.New("no profile source was given")
	}
	return requests, nil
}

func profilePosition(profiles []app.Profile, value string) (int, error) {
	for index, profile := range profiles {
		if profile.Name == value || profile.ID == value {
			return index, nil
		}
	}
	position, err := strconv.Atoi(value)
	if err != nil || position < 1 || position > len(profiles) {
		return 0, fmt.Errorf("profile %q not found", value)
	}
	return position - 1, nil
}

func parseOnOff(value string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "on", "true", "yes", "1":
		return true, nil
	case "off", "false", "no", "0":
		return false, nil
	default:
		return false, errors.New("value must be on or off")
	}
}

func renameWithReload(dataDir string, rename func(*app.App) error, from, to string) error {
	return withLocalApp(dataDir, false, func(application *app.App) error {
		if err := rename(application); err != nil {
			return err
		}
		if application.Running() {
			if err := application.Reload(); err != nil {
				return err
			}
		}
		fmt.Printf("renamed %s to %s\n", from, to)
		return nil
	})
}

func printSettings(settings app.Settings) {
	fmt.Printf("active-profile=%s\n", settings.ActiveProfile)
	fmt.Printf("mixed-port=%d\n", settings.MixedPort)
	fmt.Printf("http-port=%d\n", settings.HTTPPort)
	fmt.Printf("socks-port=%d\n", settings.SocksPort)
	fmt.Printf("redir-port=%d\n", settings.RedirPort)
	fmt.Printf("tproxy-port=%d\n", settings.TProxyPort)
	fmt.Printf("mode=%s\n", settings.Mode)
	fmt.Printf("log-level=%s\n", settings.LogLevel)
	fmt.Printf("allow-lan=%t\n", settings.AllowLan)
	fmt.Printf("ipv6=%t\n", settings.IPv6)
	fmt.Printf("tun=%t\n", settings.Tun)
	fmt.Printf("tun-stack=%s\n", settings.TunStack)
	fmt.Printf("system-proxy=%t\n", settings.SystemProxy)
	fmt.Printf("test-url=%s\n", settings.TestURL)
	fmt.Printf("delay-timeout=%d\n", settings.DelayTestTimeout)
	fmt.Printf("skip-cert-verify=%t\n", settings.SkipCertVerify)
	fmt.Printf("auto-update=%t\n", settings.AutoUpdate)
	fmt.Printf("update-interval=%d\n", settings.UpdateInterval)
	fmt.Printf("geo-auto-update=%t\n", settings.GeoAutoUpdate)
	fmt.Printf("geo-update-interval=%d\n", settings.GeoUpdateInterval)
	fmt.Printf("geoip-url=%s\n", settings.GeoIPURL)
	fmt.Printf("geosite-url=%s\n", settings.GeoSiteURL)
	fmt.Printf("mmdb-url=%s\n", settings.MMDBURL)
	fmt.Printf("asn-url=%s\n", settings.ASNURL)
	fmt.Printf("webdav-backup=%t\n", settings.WebDAVBackup)
	fmt.Printf("webdav-interval=%d\n", settings.WebDAVInterval)
	fmt.Printf("auto-start=%t\n", settings.AutoStart)
	fmt.Printf("language=%s\n", settings.Language)
	fmt.Printf("authentication=%t\n", settings.Authentication)
	fmt.Printf("auth-username=%s\n", settings.AuthUsername)
	fmt.Printf("auth-password=%s\n", settings.AuthPassword)
	fmt.Printf("external-controller=%t\n", settings.ExternalController)
	fmt.Printf("external-controller-address=%s\n", settings.ExternalControllerAddress)
	fmt.Printf("external-controller-secret=%s\n", settings.ExternalControllerSecret)
	fmt.Printf("external-ui=%t\n", settings.ExternalUI)
	fmt.Printf("hosts=%s\n", jsonText(settings.Hosts))
	fmt.Printf("unified-delay=%t\n", settings.UnifiedDelay)
	fmt.Printf("tcp-concurrent=%t\n", settings.TCPConcurrent)
	fmt.Printf("geodata-loader=%s\n", settings.GeodataLoader)
	fmt.Printf("append-system-dns=%t\n", settings.AppendSystemDNS)
	fmt.Printf("app-dns=%s\n", jsonText(settings.AppDNS))
	fmt.Printf("app-tun=%s\n", jsonText(settings.AppTUN))
	fmt.Printf("interface-name-mode=%s\n", settings.InterfaceNameMode)
	fmt.Printf("interface-name=%s\n", settings.InterfaceName)
	fmt.Printf("bypass-private-route=%t\n", settings.BypassPrivateRoute)
	fmt.Printf("disable-keep-alive=%t\n", settings.DisableKeepAlive)
	fmt.Printf("keep-alive-idle=%d\n", settings.KeepAliveIdle)
	fmt.Printf("keep-alive-interval=%d\n", settings.KeepAliveInterval)
	fmt.Printf("routing-mark=%d\n", settings.RoutingMark)
	fmt.Printf("bypass-domain=%s\n", jsonText(settings.BypassDomain))
	fmt.Printf("user-agents=%s\n", jsonText(settings.UserAgents))
	fmt.Printf("user-agent=%s\n", settings.UserAgent)
	fmt.Printf("filters=%s\n", jsonText(settings.Filters))
	fmt.Printf("check-certificate=%t\n", settings.CheckCertificate)
	fmt.Printf("hide-ip=%t\n", settings.HideIP)
	fmt.Printf("service-order=%s\n", strings.Join(settings.ServiceOrder, ","))
	fmt.Printf("service-disabled=%s\n", strings.Join(settings.DisabledServices, ","))
	fmt.Printf("find-process-mode=%s\n", settings.FindProcessMode)
	fmt.Printf("close-connections-on-change=%t\n", settings.CloseConnectionsOnChange)
	fmt.Printf("only-statistics-proxy=%t\n", settings.OnlyStatisticsProxy)
}

func jsonText(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(data)
}

func takeDataDir(args []string) (string, []string) {
	dataDir := app.DefaultDataDir()
	rest := make([]string, 0, len(args))
	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch {
		case arg == "-data-dir" || arg == "--data-dir":
			if index+1 < len(args) {
				dataDir = args[index+1]
				index++
			}
		case strings.HasPrefix(arg, "-data-dir="):
			dataDir = strings.TrimPrefix(arg, "-data-dir=")
		case strings.HasPrefix(arg, "--data-dir="):
			dataDir = strings.TrimPrefix(arg, "--data-dir=")
		default:
			rest = append(rest, arg)
		}
	}
	return dataDir, rest
}

func takeBoolFlag(args []string, name string) (bool, []string) {
	found := false
	rest := make([]string, 0, len(args))
	for _, arg := range args {
		if arg == "-"+name || arg == "--"+name {
			found = true
			continue
		}
		rest = append(rest, arg)
	}
	return found, rest
}

func takeStringFlag(args []string, name string) (string, bool, []string, error) {
	value := ""
	found := false
	rest := make([]string, 0, len(args))
	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch {
		case arg == "-"+name || arg == "--"+name:
			if index+1 >= len(args) {
				return "", true, rest, fmt.Errorf("missing value for -%s", name)
			}
			value = args[index+1]
			found = true
			index++
		case strings.HasPrefix(arg, "-"+name+"="):
			value = strings.TrimPrefix(arg, "-"+name+"=")
			found = true
		case strings.HasPrefix(arg, "--"+name+"="):
			value = strings.TrimPrefix(arg, "--"+name+"=")
			found = true
		default:
			rest = append(rest, arg)
		}
	}
	return value, found, rest, nil
}

func printUsage() {
	fmt.Println(`Usage:
  clash-cli [flags]                         start the TUI
  clash-cli profiles list
  clash-cli profiles import [label=NAME] [age-key=KEY] <url|path> ...
  clash-cli profiles import-link <share-link>... [-label name]
  clash-cli profiles add-link <profile> <share-link>...
  clash-cli profiles create <label>
  clash-cli profiles show <name>
  clash-cli profiles edit <name>
  clash-cli profiles move <from> <to>
  clash-cli profiles rename <name> <label>
  clash-cli profiles set-url <name> <url | ->
  clash-cli profiles set-age-key <name> <key | ->
  clash-cli profiles set-auto-update <name> <on|off> [interval-hours]
  clash-cli profiles rename-proxy <name> <new-name>
  clash-cli profiles rename-group <profile> <group> <new-name>
  clash-cli profiles rename-rule-provider <name> <new-name>
  clash-cli profiles rename-proxy-provider <name> <new-name>
  clash-cli profiles override show <name> [section]
  clash-cli profiles override set <name> <section> <key> <value>
  clash-cli profiles override unset <name> <section> <key>
  clash-cli profiles provider-option show <name>
  clash-cli profiles provider-option set <name> <provider> <field> <value>
  clash-cli profiles provider-option unset <name> <provider> <field>
  clash-cli profiles import-custom <url|path> [label] [-label name] [-yes] [-no-edit]
  clash-cli profiles preview <name>
  clash-cli profiles extend show <name>
  clash-cli profiles extend type <name> <standard|script>
  clash-cli profiles extend match <name> <target|->
  clash-cli profiles extend disable|enable <name> <rule>...
  clash-cli profiles script show <name>
  clash-cli profiles script set <name> <script>
  clash-cli profiles script clear <name>
  clash-cli profiles dialer show <name>
  clash-cli profiles dialer set <name> <proxy> <target>
  clash-cli profiles dialer unset <name> <proxy>
  clash-cli profiles use <name>
  clash-cli profiles update <name>
  clash-cli profiles update-all [-concurrency N]
  clash-cli profiles delete <name> -yes
  clash-cli proxy list [group]
  clash-cli proxy select <group> <node>
  clash-cli proxy ip [node]
  clash-cli proxy services [node]
  clash-cli proxy links [name]
  clash-cli providers list
  clash-cli providers update <name>
  clash-cli providers sideload <name> <file|->
  clash-cli providers preview <name>
  clash-cli rule-providers list
  clash-cli rule-providers add <label> <url> [-behavior b] [-format f]
  clash-cli rule-providers import <label> <path>
  clash-cli rule-providers edit <label> [-label new] [-url url] [-behavior b] [-format f]
  clash-cli rule-providers move <label> up|down
  clash-cli rule-providers remove <label> -yes
  clash-cli rule-providers sync <label>
  clash-cli rule-providers preview <label>
  clash-cli geo update [MMDB|ASN|GEOIP|GEOSITE]
  clash-cli rules list
  clash-cli rules added
  clash-cli rules add <rule>
  clash-cli rules edit <id|position> <rule>
  clash-cli rules delete <id|position> -yes
  clash-cli rules move <id|position> up|down
  clash-cli scripts list
  clash-cli scripts add <label> [-url URL] [-file PATH]
  clash-cli scripts show <name>
  clash-cli scripts edit <name>
  clash-cli scripts update <name>
  clash-cli scripts delete <name> -yes
  clash-cli settings show
  clash-cli settings set <key> <value>
  clash-cli filters list
  clash-cli filters add <label> <regex>
  clash-cli filters edit <label|index> [-label new] [-regex regex]
  clash-cli filters delete <label|index> -yes
  clash-cli filters move <label|index> up|down
  clash-cli webdav show
  clash-cli webdav set -url <url> -user <user> [-password <pass>] [-path <remote-dir>]
  clash-cli webdav test
  clash-cli helper status|logs|install|uninstall
  clash-cli daemon run [-socket path] [-start] [-accept-disclaimer]
  clash-cli daemon status|stop [-socket path]
  clash-cli daemon install-service|uninstall-service|service-status [-unit name] [-accept-disclaimer]
  clash-cli dashboard install [-url URL] [-listen host:port]
  clash-cli dashboard status
  clash-cli backup [--webdav [-remote <file>]] [archive-path]
  clash-cli restore [--webdav [-remote <file>]] [-profiles-only] [-strategy compatible|override] <archive-path> -yes
  clash-cli check [-config file|-url url] [-accept-disclaimer]
  clash-cli update check [-current version] [-repo owner/name]
  clash-cli update download [-asset name] [-o path] [-no-verify] [-force]
  clash-cli version

Global flags before a data command:
  clash-cli [--attach|--daemon-socket path] profiles list
  clash-cli [--attach|--daemon-socket path] settings show

Flags:
  -data-dir path    data directory (default ` + app.DefaultDataDir() + `)
  -config file      import and activate a local YAML profile
  -url url          import and activate a subscription URL
  -start            start the core before entering the TUI
  -attach           attach the TUI to a running daemon
  -daemon-socket    daemon socket to attach to (implies -attach)
  -check            initialize, start, print status and exit
  -accept-disclaimer accept the disclaimer non-interactively
  -version          print version and exit

Environment:
  CLASH_CLI_WEBDAV_PASSWORD   password for 'webdav set' when -password is omitted
  CLASH_CLI_ACCEPT_DISCLAIMER set to 1 to accept the disclaimer non-interactively
  CLASH_CLI_CORE          privileged core binary (default /usr/lib/clash-cli/clash-cli-core)
  CLASH_CLI_HELPER        helper binary for 'helper install'
  CLASH_CLI_HELPER_SOCKET helper socket (default /run/clash-cli/helper.sock)

Settings keys:
  mixed-port, http-port, socks-port, redir-port, tproxy-port,
  authentication, auth-username, auth-password, external-controller,
  external-controller-address, external-controller-secret, external-ui,
  mode, log-level,
  find-process-mode (always, strict, off), close-connections-on-change,
  only-statistics-proxy, allow-lan, ipv6, tun, tun-stack,
  interface-name-mode, interface-name, bypass-private-route,
  disable-keep-alive, keep-alive-idle, keep-alive-interval, routing-mark,
  bypass-domain, system-proxy, test-url, delay-timeout, skip-cert-verify,
  unified-delay, tcp-concurrent, geodata-loader, hosts, append-system-dns,
  app-dns, app-tun, user-agents, user-agent, check-certificate, auto-update,
  update-interval, webdav-backup, webdav-interval, auto-start,
  geo-auto-update, geo-update-interval, geoip-url, geosite-url, mmdb-url,
  asn-url, hide-ip, service-order, service-disabled, filters,
  language (auto, en, zh, ja, ru, fr, es, ko)`)
}

func drainEvents(events <-chan coreclient.Event) int {
	count := 0
	for {
		select {
		case <-events:
			count++
		default:
			return count
		}
	}
}

func openCoreLog(dataDir string) (*os.File, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(filepath.Join(dataDir, "core.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}

var errDisclaimerDeclined = errors.New("disclaimer declined")

func ensureDisclaimer(dataDir string, acceptedByFlag, interactive bool, in io.Reader, out io.Writer) error {
	settings, err := app.LoadSettings(dataDir)
	if err != nil {
		return fmt.Errorf("read settings: %w", err)
	}
	if settings.AcceptedDisclaimerVersion >= app.DisclaimerVersion {
		return nil
	}
	if acceptedByFlag || os.Getenv("CLASH_CLI_ACCEPT_DISCLAIMER") == "1" {
		_, err := app.AcceptDisclaimer(dataDir, "")
		return err
	}
	if !interactive {
		return errors.New("disclaimer not accepted; run clash-cli once interactively, pass -accept-disclaimer, or set CLASH_CLI_ACCEPT_DISCLAIMER=1")
	}
	prompter := disclaimer.Prompter{In: in, Out: out, Language: i18n.Resolve(settings.Language)}
	if !prompter.Ask() {
		return errDisclaimerDeclined
	}
	_, err = app.AcceptDisclaimer(dataDir, "")
	return err
}

func checkRouteHeld(application cliApplication, routes [][]core.RouteHit, coreEpoch uint64) bool {
	if len(routes) == 0 {
		return true
	}
	check, err := application.CheckRoutes(routes)
	if err != nil || check == nil {
		return true
	}
	if coreEpoch != 0 && check.CoreEpoch != coreEpoch {
		return false
	}
	for _, held := range check.Held {
		if !held {
			return false
		}
	}
	return true
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
