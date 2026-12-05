package app

import (
	"errors"
	"reflect"
	"testing"

	"core"

	"github.com/chen08209/flclash-tui/internal/coreclient"
)

type featureBackend struct {
	coreclient.Backend
	definition   map[string]any
	delayName    string
	delayURL     string
	delayTimeout int64
	group        string
	proxy        string
}

func (b *featureBackend) ProxyDefinition(string) (map[string]any, error) {
	return b.definition, nil
}

func (b *featureBackend) TestDelay(name, url string, timeoutMs int64) (*core.Delay, error) {
	b.delayName, b.delayURL, b.delayTimeout = name, url, timeoutMs
	return &core.Delay{Name: name, Url: url, Value: 12}, nil
}

func (b *featureBackend) Select(group, proxy string) (coreclient.ChangeProxyResult, error) {
	b.group, b.proxy = group, proxy
	return coreclient.ChangeProxyResult{Changed: true}, nil
}

func (b *featureBackend) CloseAllConnections() error { return nil }

func (b *featureBackend) ResetConnections() error { return nil }

func TestAddProxyToLocal(t *testing.T) {
	application := newTestApplication(t)
	backend := &featureBackend{definition: map[string]any{
		"name": "node", "type": "ss", "server": "example.com", "port": 443,
	}}
	application.setClient(backend)

	result, err := application.AddProxyToLocal("node")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Added || result.Name != "node" {
		t.Fatalf("result = %+v", result)
	}
	store, err := application.catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(store.Proxies) != 1 || store.Proxies[0].Definition["server"] != "example.com" {
		t.Fatalf("proxies = %+v", store.Proxies)
	}

	again, err := application.AddProxyToLocal("node")
	if err != nil {
		t.Fatal(err)
	}
	if again.Added {
		t.Fatalf("duplicate add = %+v", again)
	}
	store, _ = application.catalog.Load()
	if len(store.Proxies) != 1 {
		t.Fatalf("duplicate added a proxy: %+v", store.Proxies)
	}

	backend.definition = map[string]any{
		"name": "node", "type": "ss", "server": "other.example", "port": 443,
	}
	renamed, err := application.AddProxyToLocal("node")
	if err != nil {
		t.Fatal(err)
	}
	if !renamed.Added || renamed.Name == "node" {
		t.Fatalf("collision result = %+v", renamed)
	}
	store, _ = application.catalog.Load()
	if len(store.Proxies) != 2 {
		t.Fatalf("collision proxies = %+v", store.Proxies)
	}
	if store.Proxies[1].Definition["name"] != renamed.Name {
		t.Fatalf("stored name = %v, want %s", store.Proxies[1].Definition["name"], renamed.Name)
	}

	backend.definition = nil
	if _, err := application.AddProxyToLocal("group"); !errors.Is(err, ErrNoProxyDefinition) {
		t.Fatalf("missing definition error = %v", err)
	}
}

func TestTestDelayUsesGroupURLWithGlobalFallback(t *testing.T) {
	application := newTestApplication(t)
	backend := &featureBackend{}
	application.setClient(backend)
	settings := application.GetSettings()
	if _, err := application.TestDelay("node", ""); err != nil {
		t.Fatal(err)
	}
	if backend.delayURL != settings.TestURL {
		t.Fatalf("fallback URL = %q, want %q", backend.delayURL, settings.TestURL)
	}
	if _, err := application.TestDelay("node", "https://group.example/generate_204"); err != nil {
		t.Fatal(err)
	}
	if backend.delayURL != "https://group.example/generate_204" {
		t.Fatalf("group URL = %q", backend.delayURL)
	}
	if backend.delayName != "node" || backend.delayTimeout != settings.DelayTestTimeout {
		t.Fatalf("delay args = %+v", backend)
	}
}

func TestSelectUnpinClearsStoredSelection(t *testing.T) {
	application := newTestApplication(t)
	profile, err := application.CreateCustomProfile("custom")
	if err != nil {
		t.Fatal(err)
	}
	if err := application.ModifySettings(func(settings Settings) Settings {
		settings.ActiveProfile = profile.Name
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	backend := &featureBackend{}
	application.setClient(backend)
	if _, err := application.Select("Auto", "node"); err != nil {
		t.Fatal(err)
	}
	store, _ := application.catalog.Load()
	if got := store.ProfileByID(profile.ID).Selected["Auto"]; got != "node" {
		t.Fatalf("selection = %q", got)
	}
	if _, err := application.Select("Auto", ""); err != nil {
		t.Fatal(err)
	}
	store, _ = application.catalog.Load()
	if _, ok := store.ProfileByID(profile.ID).Selected["Auto"]; ok {
		t.Fatalf("unpin left a selection: %+v", store.ProfileByID(profile.ID).Selected)
	}
	if backend.group != "Auto" || backend.proxy != "" {
		t.Fatalf("core selection = %q/%q", backend.group, backend.proxy)
	}
}

func TestServiceOrderingAndSettings(t *testing.T) {
	order := OrderedServiceIDs([]string{"netflix", "google", "bogus", "netflix"})
	if !reflect.DeepEqual(order[:2], []string{"netflix", "google"}) {
		t.Fatalf("order = %v", order)
	}
	if len(order) != len(ServiceTargets) {
		t.Fatalf("order length = %d", len(order))
	}
	enabled := EnabledServiceIDs([]string{"netflix", "google"}, []string{"google"})
	if !reflect.DeepEqual(enabled, []string{"netflix", "github", "youtube", "chatgpt", "claude", "gemini", "disney-plus", "prime-video", "spotify", "tiktok", "discord", "bilibili"}) {
		t.Fatalf("enabled = %v", enabled)
	}
	normalizedOrder, disabled := NormalizeServiceSettings(nil, []string{"google", "github"})
	if normalizedOrder[0] != "google" || !reflect.DeepEqual(disabled, []string{"google", "github"}) {
		t.Fatalf("normalize = %v %v", normalizedOrder, disabled)
	}
	all := make([]string, 0, len(ServiceTargets))
	for _, target := range ServiceTargets {
		all = append(all, target.ID)
	}
	_, disabled = NormalizeServiceSettings(nil, all)
	if len(disabled) != len(ServiceTargets)-1 {
		t.Fatalf("all-disabled kept %d disabled", len(disabled))
	}
	if names := ParseServiceNames(" google, netflix "); !reflect.DeepEqual(names, []string{"google", "netflix"}) {
		t.Fatalf("parsed names = %v", names)
	}
	if names := ParseServiceNames(""); names != nil {
		t.Fatalf("empty names = %v", names)
	}

	settings, err := ApplySetting(Settings{}, "hide-ip", "on")
	if err != nil || !settings.HideIP {
		t.Fatalf("hide-ip = %v, %v", settings.HideIP, err)
	}
	settings, err = ApplySetting(settings, "service-order", "netflix,google")
	if err != nil || settings.ServiceOrder[0] != "netflix" || settings.ServiceOrder[1] != "google" {
		t.Fatalf("service order = %v, %v", settings.ServiceOrder, err)
	}
	settings, err = ApplySetting(settings, "service-disabled", "google")
	if err != nil || !reflect.DeepEqual(settings.DisabledServices, []string{"google"}) {
		t.Fatalf("disabled = %v, %v", settings.DisabledServices, err)
	}
	if _, err := ApplySetting(settings, "hide-ip", "maybe"); err == nil {
		t.Fatal("invalid hide-ip accepted")
	}
}
