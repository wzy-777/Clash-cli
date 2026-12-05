package app

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/chen08209/flclash-tui/internal/catalog"
	"github.com/chen08209/flclash-tui/internal/customprofile"
)

func (a *App) ProfileDialers(reference string) (map[string]string, error) {
	store, err := a.catalog.Load()
	if err != nil {
		return nil, err
	}
	profile := findCatalogProfile(store, reference)
	if profile == nil {
		return nil, profileNotFound(reference)
	}
	if profile.Type != catalog.ProfileTypeCustom {
		return nil, errors.New("dialers are edited in the custom profile document")
	}
	names := make(map[string]string, len(store.Proxies))
	for _, proxy := range store.Proxies {
		if name, ok := proxy.Definition["name"].(string); ok {
			names[proxy.ID] = name
		}
	}
	dialers := make(map[string]string)
	for proxyID, target := range store.Dialers[profile.ID] {
		if name := names[proxyID]; name != "" {
			dialers[name] = target
		}
	}
	return dialers, nil
}

func (a *App) SetProfileDialer(reference, proxyName, target string) error {
	proxyName = strings.TrimSpace(proxyName)
	target = strings.TrimSpace(target)
	if proxyName == "" {
		return errors.New("dialer proxy name is empty")
	}
	if target == "" {
		return errors.New("dialer target is empty")
	}
	return a.updateCatalogAndReload(func(store *catalog.Store) error {
		profile := findCatalogProfile(store, reference)
		if profile == nil {
			return profileNotFound(reference)
		}
		if profile.Type != catalog.ProfileTypeCustom {
			return errors.New("dialers are edited in the custom profile document")
		}
		proxy := findCustomProxy(store, proxyName)
		if proxy == nil {
			return fmt.Errorf("proxy %q not found", proxyName)
		}
		if !referencedCustomProxies(store, profile.ID, store.Proxies)[proxyName] {
			return fmt.Errorf("proxy %q is not used by profile %q", proxyName, profile.Label)
		}
		store.SetDialer(profile.ID, proxy.ID, target)
		return dialerLoopError(store, profile.ID)
	})
}

func (a *App) UnsetProfileDialer(reference, proxyName string) error {
	proxyName = strings.TrimSpace(proxyName)
	return a.updateCatalogAndReload(func(store *catalog.Store) error {
		profile := findCatalogProfile(store, reference)
		if profile == nil {
			return profileNotFound(reference)
		}
		if profile.Type != catalog.ProfileTypeCustom {
			return errors.New("dialers are edited in the custom profile document")
		}
		proxy := findCustomProxy(store, proxyName)
		if proxy == nil {
			return fmt.Errorf("proxy %q not found", proxyName)
		}
		store.DeleteDialer(profile.ID, proxy.ID)
		return nil
	})
}

func findCustomProxy(store *catalog.Store, name string) *catalog.CustomProxy {
	for index := range store.Proxies {
		if candidate, _ := store.Proxies[index].Definition["name"].(string); candidate == name {
			return &store.Proxies[index]
		}
	}
	return nil
}

func dialerLoopError(store *catalog.Store, profileID string) error {
	looping := customprofile.LoopingDialers(store, profileID)
	if len(looping) == 0 {
		return nil
	}
	names := make([]string, 0, len(looping))
	for name := range looping {
		names = append(names, name)
	}
	sort.Strings(names)
	message := make([]string, 0, len(names))
	for _, name := range names {
		message = append(message, fmt.Sprintf("%s -> %s", name, looping[name]))
	}
	return fmt.Errorf("dialer loop: %s", strings.Join(message, ", "))
}
