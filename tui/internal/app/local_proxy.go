package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/chen08209/flclash-tui/internal/catalog"
)

var ErrNoProxyDefinition = errors.New("proxy has no definition to copy")

type LocalProxyResult struct {
	Name  string `json:"name"`
	Added bool   `json:"added"`
}

// AddProxyToLocal copies a plain or provider-backed node definition into the
// app-wide custom proxy list. Group nodes and built-ins have no definition.
func (a *App) AddProxyToLocal(name string) (LocalProxyResult, error) {
	definition, err := a.activeClient().ProxyDefinition(name)
	if err != nil {
		return LocalProxyResult{}, err
	}
	if len(definition) == 0 {
		return LocalProxyResult{}, fmt.Errorf("%w: %s", ErrNoProxyDefinition, name)
	}
	definition = cloneDefinition(definition)
	proxyName := strings.TrimSpace(definitionString(definition, "name"))
	if proxyName == "" {
		proxyName = strings.TrimSpace(name)
	}
	definition["name"] = proxyName
	result := LocalProxyResult{Name: proxyName}
	_, err = a.updateCatalog(func(store *catalog.Store) error {
		taken := make(map[string]bool)
		for _, proxy := range store.Proxies {
			taken[definitionString(proxy.Definition, "name")] = true
		}
		for _, groups := range store.Groups {
			for _, group := range groups {
				taken[definitionString(group.Definition, "name")] = true
			}
		}
		for _, proxy := range store.Proxies {
			if definitionString(proxy.Definition, "name") != proxyName {
				continue
			}
			if sameDefinition(proxy.Definition, definition) {
				result.Name = proxyName
				result.Added = false
				return nil
			}
			proxyName = catalog.UniqueLabel(proxyName, "proxy", func(candidate string) bool {
				return taken[candidate]
			})
			result.Name = proxyName
			definition["name"] = proxyName
			break
		}
		store.Proxies = append(store.Proxies, catalog.CustomProxy{
			ID:         catalog.NewID(),
			Order:      catalog.NextOrder(store.Proxies, func(item catalog.CustomProxy) int { return item.Order }),
			Definition: definition,
		})
		if err := catalogValidationError(store); err != nil {
			return err
		}
		result.Added = true
		return nil
	})
	if err != nil {
		return LocalProxyResult{}, err
	}
	if result.Added && a.Running() {
		_ = a.Reload()
	}
	return result, nil
}

func definitionString(definition map[string]any, key string) string {
	value, _ := definition[key].(string)
	return value
}

func sameDefinition(left, right map[string]any) bool {
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftJSON, rightJSON)
}
