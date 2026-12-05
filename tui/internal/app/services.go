package app

import "strings"

type ServiceTarget struct {
	ID    string
	Label string
}

// ServiceTargets matches the checker names registered in core/service_check.go.
var ServiceTargets = []ServiceTarget{
	{"google", "Google"},
	{"github", "GitHub"},
	{"youtube", "YouTube"},
	{"chatgpt", "ChatGPT"},
	{"claude", "Claude"},
	{"gemini", "Gemini"},
	{"netflix", "Netflix"},
	{"disney-plus", "Disney+"},
	{"prime-video", "Prime Video"},
	{"spotify", "Spotify"},
	{"tiktok", "TikTok"},
	{"discord", "Discord"},
	{"bilibili", "Bilibili"},
}

func ServiceLabel(id string) string {
	for _, target := range ServiceTargets {
		if target.ID == id {
			return target.Label
		}
	}
	return id
}

func ValidServiceID(id string) bool {
	for _, target := range ServiceTargets {
		if target.ID == id {
			return true
		}
	}
	return false
}

// OrderedServiceIDs puts the saved order first and every remaining service
// after it, dropping duplicates and unknown names.
func OrderedServiceIDs(order []string) []string {
	seen := make(map[string]bool, len(ServiceTargets))
	result := make([]string, 0, len(ServiceTargets))
	for _, id := range order {
		id = strings.TrimSpace(id)
		if seen[id] || !ValidServiceID(id) {
			continue
		}
		seen[id] = true
		result = append(result, id)
	}
	for _, target := range ServiceTargets {
		if !seen[target.ID] {
			seen[target.ID] = true
			result = append(result, target.ID)
		}
	}
	return result
}

func EnabledServiceIDs(order, disabled []string) []string {
	disabledSet := make(map[string]bool, len(disabled))
	for _, id := range disabled {
		disabledSet[strings.TrimSpace(id)] = true
	}
	ordered := OrderedServiceIDs(order)
	enabled := make([]string, 0, len(ordered))
	for _, id := range ordered {
		if !disabledSet[id] {
			enabled = append(enabled, id)
		}
	}
	return enabled
}

// NormalizeServiceSettings returns a full order and a known disabled set in
// order, keeping at least one service enabled.
func NormalizeServiceSettings(order, disabled []string) ([]string, []string) {
	ordered := OrderedServiceIDs(order)
	disabledSet := make(map[string]bool, len(disabled))
	for _, id := range disabled {
		disabledSet[strings.TrimSpace(id)] = true
	}
	normalized := make([]string, 0, len(disabledSet))
	for _, id := range ordered {
		if disabledSet[id] {
			normalized = append(normalized, id)
		}
	}
	if len(normalized) >= len(ordered) && len(ordered) > 0 {
		normalized = normalized[:len(ordered)-1]
	}
	return ordered, normalized
}

func ParseServiceNames(value string) []string {
	parts := strings.FieldsFunc(strings.TrimSpace(value), func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t'
	})
	if len(parts) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(parts))
	names := make([]string, 0, len(parts))
	for _, id := range parts {
		if seen[id] || !ValidServiceID(id) {
			continue
		}
		seen[id] = true
		names = append(names, id)
	}
	return names
}
