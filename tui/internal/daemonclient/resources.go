package daemonclient

import (
	"errors"
	"os"

	"core"

	"github.com/chen08209/flclash-tui/internal/app"
	"github.com/chen08209/flclash-tui/internal/catalog"
	"github.com/chen08209/flclash-tui/internal/control"
)

func (a *App) Providers() ([]core.ExternalProvider, error) {
	var providers []core.ExternalProvider
	err := a.client.Call(control.MethodProvidersList, nil, &providers)
	if providers == nil {
		providers = []core.ExternalProvider{}
	}
	return providers, err
}

func (a *App) UpdateProvider(name string) error {
	return a.client.Call(control.MethodProvidersUpdate, map[string]string{"name": name}, nil)
}

func (a *App) SideLoadProvider(name string, data []byte) error {
	return a.client.Call(control.MethodProvidersSideload, map[string]string{
		"name": name,
		"data": string(data),
	}, nil)
}

func (a *App) SideLoadProviderFile(name, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return a.SideLoadProvider(name, data)
}

func (a *App) PreviewProvider(name string) (string, error) {
	var result struct {
		Document string `json:"document"`
	}
	if err := a.client.Call(control.MethodProvidersPreview, map[string]string{"name": name}, &result); err != nil {
		return "", err
	}
	return result.Document, nil
}

func (a *App) RuleProviders() ([]catalog.RuleProvider, error) {
	var providers []catalog.RuleProvider
	err := a.client.Call(control.MethodRuleProvidersList, nil, &providers)
	if providers == nil {
		providers = []catalog.RuleProvider{}
	}
	return providers, err
}

func (a *App) AddRuleProvider(label, url, behavior, format string) (catalog.RuleProvider, error) {
	return a.ruleProviderCall(control.MethodRuleProvidersAdd, map[string]string{
		"label": label, "url": url, "behavior": behavior, "format": format,
	})
}

func (a *App) AddRuleProviderFile(label, path string) (catalog.RuleProvider, error) {
	if _, err := os.Stat(path); err != nil {
		return catalog.RuleProvider{}, err
	}
	return a.AddRuleProvider(label, path, "", "")
}

func (a *App) UpdateRuleProvider(reference, label, url, behavior, format string) (catalog.RuleProvider, error) {
	return a.ruleProviderCall(control.MethodRuleProvidersUpdate, map[string]string{
		"reference": reference,
		"label":     label,
		"url":       url,
		"behavior":  behavior,
		"format":    format,
	})
}

func (a *App) DeleteRuleProvider(reference string) error {
	return a.client.Call(control.MethodRuleProvidersDelete, map[string]string{"name": reference}, nil)
}

func (a *App) MoveRuleProvider(reference string, delta int) error {
	return a.client.Call(control.MethodRuleProvidersMove, map[string]any{
		"name":  reference,
		"delta": delta,
	}, nil)
}

func (a *App) SyncRuleProvider(reference string) (catalog.RuleProvider, error) {
	return a.ruleProviderCall(control.MethodRuleProvidersSync, map[string]string{"name": reference})
}

func (a *App) PreviewRuleProvider(reference string) (string, error) {
	var result struct {
		Document string `json:"document"`
	}
	if err := a.client.Call(control.MethodRuleProvidersPreview, map[string]string{"name": reference}, &result); err != nil {
		return "", err
	}
	return result.Document, nil
}

func (a *App) ruleProviderCall(method string, args map[string]string) (catalog.RuleProvider, error) {
	var result struct {
		Provider catalog.RuleProvider `json:"provider"`
	}
	err := a.client.Call(method, args, &result)
	return result.Provider, err
}

func (a *App) UpdateGeo(resource string) error {
	return a.client.Call(control.MethodGeoUpdate, map[string]string{"type": resource}, nil)
}

func (a *App) ImportShareLinks(source, label string) (app.Profile, error) {
	var result struct {
		Profile app.Profile `json:"profile"`
	}
	err := a.client.Call(control.MethodProfilesImportLink, map[string]string{
		"source": source,
		"label":  label,
	}, &result)
	if err == nil {
		_, _ = a.ListProfiles()
	}
	return result.Profile, err
}

func (a *App) AddShareLinksToProfile(profileName, source string) (app.Profile, error) {
	var result struct {
		Profile app.Profile `json:"profile"`
	}
	err := a.client.Call(control.MethodProfilesAddLink, map[string]string{
		"name":   profileName,
		"source": source,
	}, &result)
	if err == nil {
		_, _ = a.ListProfiles()
	}
	return result.Profile, err
}

func (a *App) ProxyShareLink(name string) (string, error) {
	links, err := a.ProxyShareLinks([]string{name})
	if err != nil {
		return "", err
	}
	if len(links) == 0 {
		return "", errors.New("proxy has no share link")
	}
	return links[0], nil
}

func (a *App) ProxyShareLinks(names []string) ([]string, error) {
	var links []string
	err := a.client.Call(control.MethodProxyLinks, map[string]any{"names": names}, &links)
	if links == nil {
		links = []string{}
	}
	return links, err
}
