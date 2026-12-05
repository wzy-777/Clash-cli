package app

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type Filter struct {
	Label string `json:"label" yaml:"label"`
	Regex string `json:"regex" yaml:"regex"`
}

// The GUI's defaultFilters list, kept in the same order and wording.
var defaultFilterPresets = []Filter{
	{Label: "Hong Kong", Regex: `(?i)🇭🇰|港|(?<![a-z])hk(?![a-z])|hong\s*kong`},
	{Label: "Taiwan", Regex: `(?i)🇹🇼|台湾|台灣|台北|新北|彰化|(?<![a-z])tw(?![a-z])|taiwan`},
	{Label: "Japan", Regex: `(?i)🇯🇵|日本|东京|東京|大阪|埼玉|(?<![a-z])jp(?![a-z])|japan|tokyo|osaka`},
	{Label: "Singapore", Regex: `(?i)🇸🇬|新加坡|狮城|獅城|(?<![a-z])sg(?![a-z])|singapore`},
	{
		Label: "United States",
		Regex: `(?i)🇺🇸|美国|美國|美西|美东|美東|洛杉矶|圣何塞|西雅图|硅谷|纽约` +
			`|(?<![a-z])usa?(?![a-z])|united\s*states`,
	},
	{Label: "South Korea", Regex: `(?i)🇰🇷|韩国|韓國|首尔|首爾|(?<![a-z])kr(?![a-z])|korea|seoul`},
	{
		Label: "United Kingdom",
		Regex: `(?i)🇬🇧|英国|英國|伦敦|倫敦|(?<![a-z])(uk|gb)(?![a-z])` +
			`|united\s*kingdom|britain|london`,
	},
	{Label: "Remaining Traffic", Regex: `(?i)剩余|剩餘|已用|流量\s*[:：]|traffic|remaining`},
	{Label: "Expiry Date", Regex: `(?i)到期|过期|過期|有效期|expir`},
	{Label: "Traffic Reset", Regex: `(?i)重置|reset`},
	{
		Label: "Website & Notices",
		Regex: `(?i)官网|官網|网址|網址|域名|公告|套餐|客服|群组|群組|频道|頻道` +
			`|website|telegram|(?<![a-z])tg(?![a-z])`,
	},
}

func DefaultFilters() []Filter {
	return append([]Filter(nil), defaultFilterPresets...)
}

// ParseFilters reads the YAML/JSON document used by settings set filters.
func ParseFilters(value string) ([]Filter, error) {
	if strings.TrimSpace(value) == "" {
		return []Filter{}, nil
	}
	var filters []Filter
	if err := yaml.Unmarshal([]byte(value), &filters); err != nil {
		return nil, err
	}
	return normalizeFiltersChecked(filters)
}

func EncodeFilters(filters []Filter) (string, error) {
	data, err := yaml.Marshal(filters)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func FilterIndex(filters []Filter, reference string) (int, error) {
	reference = strings.TrimSpace(reference)
	if reference == "" {
		return -1, errors.New("filter reference is empty")
	}
	if position, err := strconv.Atoi(reference); err == nil {
		if position < 1 || position > len(filters) {
			return -1, fmt.Errorf("filter %d does not exist", position)
		}
		return position - 1, nil
	}
	for index, filter := range filters {
		if filter.Label == reference {
			return index, nil
		}
	}
	return -1, fmt.Errorf("filter %q not found", reference)
}

func AddFilter(filters []Filter, label, regex string) ([]Filter, error) {
	updated := append(append([]Filter(nil), filters...), Filter{Label: label, Regex: regex})
	return normalizeFiltersChecked(updated)
}

func ReplaceFilter(filters []Filter, index int, label, regex string) ([]Filter, error) {
	if index < 0 || index >= len(filters) {
		return nil, fmt.Errorf("filter %d does not exist", index+1)
	}
	updated := append([]Filter(nil), filters...)
	updated[index] = Filter{Label: label, Regex: regex}
	return normalizeFiltersChecked(updated)
}

func RemoveFilter(filters []Filter, index int) ([]Filter, error) {
	if index < 0 || index >= len(filters) {
		return nil, fmt.Errorf("filter %d does not exist", index+1)
	}
	updated := append([]Filter(nil), filters[:index]...)
	updated = append(updated, filters[index+1:]...)
	return updated, nil
}

func MoveFilter(filters []Filter, from, to int) ([]Filter, error) {
	if from < 0 || from >= len(filters) || to < 0 || to >= len(filters) {
		return nil, fmt.Errorf("cannot move filter %d to %d", from+1, to+1)
	}
	if from == to {
		return append([]Filter(nil), filters...), nil
	}
	item := filters[from]
	updated := make([]Filter, 0, len(filters))
	for index, filter := range filters {
		if index == from {
			continue
		}
		if index != to {
			updated = append(updated, filter)
			continue
		}
		if from < to {
			updated = append(updated, filter, item)
		} else {
			updated = append(updated, item, filter)
		}
	}
	return updated, nil
}

func normalizeFilters(filters []Filter) []Filter {
	cleaned := make([]Filter, 0, len(filters))
	seen := make(map[string]bool, len(filters))
	for _, filter := range filters {
		filter.Label = strings.TrimSpace(filter.Label)
		filter.Regex = strings.TrimSpace(filter.Regex)
		if filter.Label == "" || filter.Regex == "" || seen[filter.Label] {
			continue
		}
		seen[filter.Label] = true
		cleaned = append(cleaned, filter)
	}
	return cleaned
}

func normalizeFiltersChecked(filters []Filter) ([]Filter, error) {
	cleaned := make([]Filter, 0, len(filters))
	seen := make(map[string]bool, len(filters))
	for _, filter := range filters {
		filter.Label = strings.TrimSpace(filter.Label)
		filter.Regex = strings.TrimSpace(filter.Regex)
		if filter.Label == "" {
			return nil, errors.New("filter label is empty")
		}
		if filter.Regex == "" {
			return nil, fmt.Errorf("filter %q regex is empty", filter.Label)
		}
		if seen[filter.Label] {
			return nil, fmt.Errorf("filter %q already exists", filter.Label)
		}
		seen[filter.Label] = true
		cleaned = append(cleaned, filter)
	}
	return cleaned, nil
}

func (a *App) validateFilterList(filters []Filter) error {
	if len(filters) == 0 {
		return nil
	}
	if a.validateFilters == nil {
		return errors.New("filter validation is unavailable")
	}
	regexes := make([]string, len(filters))
	for index, filter := range filters {
		regexes[index] = filter.Regex
	}
	issues, err := a.validateFilters(regexes)
	if err != nil {
		return fmt.Errorf("validate filters: %w", err)
	}
	for _, issue := range issues {
		label := ""
		if issue.Index >= 0 && issue.Index < len(filters) {
			label = filters[issue.Index].Label
		}
		if label == "" {
			return fmt.Errorf("invalid regex: %s", issue.Message)
		}
		return fmt.Errorf("filter %q: invalid regex: %s", label, issue.Message)
	}
	return nil
}
