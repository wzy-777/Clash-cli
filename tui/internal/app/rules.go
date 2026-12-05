package app

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

type Rule struct {
	Type    string
	Payload string
	Target  string
	Raw     string
}

func (a *App) Rules() ([]Rule, error) {
	if a.GetSettings().ActiveProfile == "" {
		return []Rule{}, nil
	}
	data, err := os.ReadFile(a.configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []Rule{}, nil
		}
		return nil, err
	}
	var config struct {
		Rules []string `yaml:"rules"`
	}
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("parse runtime config: %w", err)
	}
	rules := make([]Rule, 0, len(config.Rules))
	for _, raw := range config.Rules {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		rules = append(rules, parseRule(raw))
	}
	return rules, nil
}

func parseRule(raw string) Rule {
	rule := Rule{Raw: strings.TrimSpace(raw)}
	fields := splitRuleFields(rule.Raw)
	if len(fields) == 0 || fields[0] == "" {
		return rule
	}
	rule.Type = strings.ToUpper(fields[0])
	switch rule.Type {
	case "MATCH":
		if len(fields) > 1 {
			rule.Target = fields[1]
		}
	case "NOT", "OR", "AND", "SUB-RULE", "DOMAIN-REGEX", "PROCESS-NAME-REGEX", "PROCESS-PATH-REGEX":
		if len(fields) > 1 {
			rule.Target = fields[len(fields)-1]
			rule.Payload = strings.Join(fields[1:len(fields)-1], ",")
		}
	default:
		if len(fields) > 1 {
			rule.Payload = fields[1]
		}
		if len(fields) > 2 {
			rule.Target = fields[2]
		}
	}
	return rule
}

// Mirrors rules/common.ParseRulePayload: every comma separates a field, and
// only the per-type cases above decide which middle fields belong to payload.
func splitRuleFields(raw string) []string {
	fields := strings.Split(raw, ",")
	for index, field := range fields {
		fields[index] = strings.TrimSpace(field)
	}
	return fields
}
