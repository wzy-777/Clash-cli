package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/chen08209/flclash-tui/internal/coreclient"
)

func TestStatus(t *testing.T) {
	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.ActiveProfile = "alpha"
		settings.Mode = "direct"
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	application.setNotice("ready")
	application.lifecycleMu.Lock()
	application.running = true
	application.coreInitialized = true
	application.lifecycleMu.Unlock()

	status := application.Status()
	if !status.Running || !status.CoreInitialized {
		t.Fatalf("running = %v, initialized = %v", status.Running, status.CoreInitialized)
	}
	if status.ActiveProfile != "alpha" || status.Settings.ActiveProfile != "alpha" {
		t.Fatalf("active profile = %q, settings = %q", status.ActiveProfile, status.Settings.ActiveProfile)
	}
	if status.Settings.Mode != "direct" {
		t.Fatalf("mode = %q", status.Settings.Mode)
	}
	if status.Notice != "ready" || status.NoticeAt.IsZero() {
		t.Fatalf("notice = %q at %v", status.Notice, status.NoticeAt)
	}
}

func TestEnsureInspectionCaches(t *testing.T) {
	dataDir := t.TempDir()
	profilePath := filepath.Join(dataDir, "profiles", "alpha.yaml")
	if err := os.MkdirAll(filepath.Dir(profilePath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(profilePath, []byte("proxies: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	application, err := New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()

	applies := 0
	application.setup = func(coreclient.Options, map[string]string) error {
		applies++
		return nil
	}
	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.ActiveProfile = "alpha"
		settings.Tun = true
		return settings
	}); err != nil {
		t.Fatal(err)
	}

	if err := application.EnsureInspection(); err != nil {
		t.Fatal(err)
	}
	if applies != 1 {
		t.Fatalf("first inspection applied %d times", applies)
	}
	if err := application.EnsureInspection(); err != nil {
		t.Fatal(err)
	}
	if applies != 1 {
		t.Fatalf("cached inspection applied %d times", applies)
	}

	var generated struct {
		Tun struct {
			Enable bool `yaml:"enable"`
		} `yaml:"tun"`
	}
	data, err := os.ReadFile(application.configPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(data, &generated); err != nil {
		t.Fatal(err)
	}
	if generated.Tun.Enable {
		t.Fatal("inspection config enabled tun")
	}

	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(profilePath, future, future); err != nil {
		t.Fatal(err)
	}
	if err := application.EnsureInspection(); err != nil {
		t.Fatal(err)
	}
	if applies != 2 {
		t.Fatalf("profile change applied %d times", applies)
	}

	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.Mode = "global"
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	if err := application.EnsureInspection(); err != nil {
		t.Fatal(err)
	}
	if applies != 3 {
		t.Fatalf("settings change applied %d times", applies)
	}

	application.running = true
	if err := application.EnsureInspection(); err != nil {
		t.Fatal(err)
	}
	if applies != 3 {
		t.Fatalf("running inspection applied %d times", applies)
	}
	application.running = false

	if err := application.Activate("alpha"); err != nil {
		t.Fatal(err)
	}
	if err := application.EnsureInspection(); err != nil {
		t.Fatal(err)
	}
	if applies != 4 {
		t.Fatalf("activation did not invalidate inspection: %d applies", applies)
	}

	if err := application.Reload(); err != nil {
		t.Fatal(err)
	}
	if err := application.EnsureInspection(); err != nil {
		t.Fatal(err)
	}
	if applies != 5 {
		t.Fatalf("reload did not invalidate inspection: %d applies", applies)
	}
}

func TestEnsureInspectionWithoutProfile(t *testing.T) {
	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	applies := 0
	application.setup = func(coreclient.Options, map[string]string) error {
		applies++
		return nil
	}
	if err := application.EnsureInspection(); err == nil {
		t.Fatal("inspection without an active profile was accepted")
	}
	if applies != 0 {
		t.Fatalf("inspection applied %d times without a profile", applies)
	}
}

func TestEventFanOut(t *testing.T) {
	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()

	events := application.Events()
	first := make(chan coreclient.Event, 8)
	second := make(chan coreclient.Event, 8)
	firstID := application.AddSink(func(event coreclient.Event) { first <- event })
	application.AddSink(func(event coreclient.Event) { second <- event })

	batch := []byte(`{"method":"message","arguments":[` +
		`{"type":"log","data":{"LogLevel":"info","Payload":"one"}},` +
		`{"type":"delay","data":{"name":"node","value":12}}]}`)
	application.dispatchCoreEvents(batch)

	for _, want := range []string{"log", "delay"} {
		for name, channel := range map[string]<-chan coreclient.Event{
			"events": events,
			"first":  first,
			"second": second,
		} {
			select {
			case event := <-channel:
				if event.Type != want {
					t.Fatalf("%s received %q, want %q", name, event.Type, want)
				}
			default:
				t.Fatalf("%s did not receive %q", name, want)
			}
		}
	}

	application.RemoveSink(firstID)
	application.RemoveSink(firstID)
	application.RemoveSink(0)
	application.dispatchCoreEvents([]byte(`{"method":"message","arguments":[{"type":"loaded","data":"ok"}]}`))
	select {
	case event := <-second:
		if event.Type != "loaded" {
			t.Fatalf("second received %q", event.Type)
		}
	default:
		t.Fatal("remaining sink did not receive the event")
	}
	select {
	case event := <-first:
		t.Fatalf("removed sink received %q", event.Type)
	default:
	}
	select {
	case event := <-events:
		if event.Type != "loaded" {
			t.Fatalf("events received %q", event.Type)
		}
	default:
		t.Fatal("events channel did not receive the event")
	}
}

func TestEventChannelFullDoesNotBlockSinks(t *testing.T) {
	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	for index := 0; index < cap(application.events); index++ {
		application.events <- coreclient.Event{Type: "log"}
	}
	received := make(chan coreclient.Event, 1)
	application.AddSink(func(event coreclient.Event) { received <- event })

	done := make(chan struct{})
	go func() {
		application.publishEvent(coreclient.Event{Type: "delay"})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("publishing blocked on a full event channel")
	}
	select {
	case event := <-received:
		if event.Type != "delay" {
			t.Fatalf("sink received %q", event.Type)
		}
	default:
		t.Fatal("sink did not receive the event")
	}
}

func TestGetSettingsCopiesSelectedMap(t *testing.T) {
	application, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.SelectedMap = map[string]string{"group": "node"}
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	settings := application.GetSettings()
	settings.SelectedMap["group"] = "other"
	if got := application.GetSettings().SelectedMap["group"]; got != "node" {
		t.Fatalf("selected map was shared: %q", got)
	}
	status := application.Status()
	status.Settings.SelectedMap["group"] = "third"
	if got := application.GetSettings().SelectedMap["group"]; got != "node" {
		t.Fatalf("status settings were shared: %q", got)
	}
}

func TestInspectionKeyIncludesCoreOptions(t *testing.T) {
	profilePath := filepath.Join(t.TempDir(), "profile.yaml")
	if err := os.WriteFile(profilePath, []byte("proxies: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	profile := Profile{Path: profilePath}
	base := defaultSettings()
	baseKey, err := newInspectionKey(profile, base)
	if err != nil {
		t.Fatal(err)
	}
	changed := base
	changed.SkipCertVerify = true
	skipKey, err := newInspectionKey(profile, changed)
	if err != nil {
		t.Fatal(err)
	}
	if baseKey == skipKey {
		t.Fatal("skip-cert-verify did not change the inspection key")
	}
	changed = base
	changed.TestURL = "https://example.com/probe"
	urlKey, err := newInspectionKey(profile, changed)
	if err != nil {
		t.Fatal(err)
	}
	if baseKey == urlKey {
		t.Fatal("test-url did not change the inspection key")
	}
	changed = base
	changed.DelayTestTimeout = 1234
	timeoutKey, err := newInspectionKey(profile, changed)
	if err != nil {
		t.Fatal(err)
	}
	if baseKey == timeoutKey {
		t.Fatal("delay-timeout did not change the inspection key")
	}
}
