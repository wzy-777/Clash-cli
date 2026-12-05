package app

import (
	"fmt"
	"strings"
)

func (a *App) validateCustomProxies(proxies []map[string]any) error {
	if a.validateProxies == nil || len(proxies) == 0 {
		return nil
	}
	issues, err := a.validateProxies(proxies)
	if err != nil {
		return fmt.Errorf("validate custom proxies: %w", err)
	}
	messages := make([]string, 0, len(issues))
	for _, issue := range issues {
		name := ""
		if issue.Index >= 0 && issue.Index < len(proxies) {
			name, _ = proxies[issue.Index]["name"].(string)
		}
		if name != "" {
			messages = append(messages, fmt.Sprintf("%s: %s", name, issue.Message))
		} else {
			messages = append(messages, issue.Message)
		}
	}
	if len(messages) == 0 {
		return nil
	}
	return fmt.Errorf("custom proxies are invalid: %s", strings.Join(messages, "; "))
}
