package app

import (
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
)

const maxShareLinks = 200

func (a *App) ImportShareLinks(source, label string) (Profile, error) {
	lines := splitShareLinks(source)
	if len(lines) == 0 {
		return Profile{}, errors.New("share link is empty")
	}
	results, err := a.activeClient().DecodeShareLinks(lines)
	if err != nil {
		return Profile{}, err
	}
	taken := map[string]bool{}
	proxies := make([]map[string]any, 0)
	for index, definitions := range results {
		if len(definitions) == 0 {
			return Profile{}, fmt.Errorf("share link %d is invalid", index+1)
		}
		for _, definition := range definitions {
			name, _ := definition["name"].(string)
			name = uniqueProxyName(strings.TrimSpace(name), taken)
			definition["name"] = name
			proxies = append(proxies, definition)
		}
	}
	if len(proxies) == 0 {
		return Profile{}, errors.New("share link contains no proxies")
	}
	document, err := shareLinkDocument(proxies)
	if err != nil {
		return Profile{}, err
	}
	if strings.TrimSpace(label) == "" {
		label = proxies[0]["name"].(string)
	}
	profile, err := a.CreateCustomProfile(truncateLabel(label, catalog.MaxLabelLength))
	if err != nil {
		return Profile{}, err
	}
	if err := a.ApplyCustomProfileDocument(profile.Name, document); err != nil {
		_ = a.DeleteProfile(profile.Name)
		return Profile{}, err
	}
	return profile, nil
}

func shareLinkDocument(proxies []map[string]any) ([]byte, error) {
	names := make([]string, 0, len(proxies))
	taken := make(map[string]bool, len(proxies))
	for _, proxy := range proxies {
		name, _ := proxy["name"].(string)
		names = append(names, name)
		taken[name] = true
	}
	group := "Proxy"
	for taken[group] {
		group += " Group"
	}
	return yaml.Marshal(customProfileDocument{
		Proxies:     proxies,
		ProxyGroups: []map[string]any{{"name": group, "type": "select", "proxies": names}},
		Rules:       []string{"MATCH," + group},
	})
}

func (a *App) AddShareLinksToProfile(profileName, source string) (Profile, error) {
	profile, ok := a.FindProfile(profileName)
	if !ok {
		return Profile{}, profileNotFound(profileName)
	}
	if !profile.Custom {
		return Profile{}, fmt.Errorf("profile %q is not a custom profile", profileName)
	}
	lines := splitShareLinks(source)
	if len(lines) == 0 {
		return Profile{}, errors.New("share link is empty")
	}
	results, err := a.activeClient().DecodeShareLinks(lines)
	if err != nil {
		return Profile{}, err
	}
	document, err := a.CustomProfileDocument(profile.Name)
	if err != nil {
		return Profile{}, err
	}
	var parsed customProfileDocument
	if err := yaml.Unmarshal(document, &parsed); err != nil {
		return Profile{}, err
	}
	incoming := make([]map[string]any, 0)
	for number, definitions := range results {
		if len(definitions) == 0 {
			return Profile{}, fmt.Errorf("share link %d is invalid", number+1)
		}
		incoming = append(incoming, definitions...)
	}
	mergeShareLinkProxies(&parsed, incoming)
	updated, err := yaml.Marshal(parsed)
	if err != nil {
		return Profile{}, err
	}
	if err := a.ApplyCustomProfileDocument(profile.Name, updated); err != nil {
		return Profile{}, err
	}
	return profile, nil
}

func mergeShareLinkProxies(document *customProfileDocument, definitions []map[string]any) {
	index := make(map[string]int, len(document.Proxies))
	taken := make(map[string]bool, len(document.Proxies))
	for position, proxy := range document.Proxies {
		if name, ok := proxy["name"].(string); ok {
			index[name] = position
			taken[name] = true
		}
	}
	for _, group := range document.ProxyGroups {
		if name, ok := group["name"].(string); ok {
			taken[name] = true
		}
	}
	for _, definition := range definitions {
		name, _ := definition["name"].(string)
		name = strings.TrimSpace(name)
		if position, exists := index[name]; exists && name != "" {
			definition["name"] = name
			document.Proxies[position] = definition
			continue
		}
		name = uniqueProxyName(name, taken)
		definition["name"] = name
		index[name] = len(document.Proxies)
		taken[name] = true
		document.Proxies = append(document.Proxies, definition)
	}
}

func (a *App) ProxyShareLink(name string) (string, error) {
	definition, err := a.activeClient().ProxyDefinition(name)
	if err != nil {
		return "", err
	}
	if len(definition) == 0 {
		return "", fmt.Errorf("proxy %q has no definition", name)
	}
	links, err := a.activeClient().EncodeShareLinks([]map[string]any{definition})
	if err != nil {
		return "", err
	}
	if len(links) == 0 || links[0] == "" {
		return "", fmt.Errorf("proxy %q has no share link", name)
	}
	return links[0], nil
}

func (a *App) ProxyShareLinks(names []string) ([]string, error) {
	links := make([]string, 0, len(names))
	for _, name := range names {
		link, err := a.ProxyShareLink(name)
		if err != nil {
			return nil, err
		}
		links = append(links, link)
	}
	return links, nil
}

func splitShareLinks(source string) []string {
	fields := strings.Fields(source)
	links := make([]string, 0, len(fields))
	for _, field := range fields {
		if strings.TrimSpace(field) != "" {
			links = append(links, field)
		}
		if len(links) >= maxShareLinks {
			break
		}
	}
	return links
}

func uniqueProxyName(name string, taken map[string]bool) string {
	if name == "" {
		name = "proxy"
	}
	candidate := name
	for index := 2; taken[candidate]; index++ {
		candidate = fmt.Sprintf("%s (%d)", name, index)
	}
	taken[candidate] = true
	return candidate
}

func truncateLabel(value string, limit int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit])
}
