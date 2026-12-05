package catalog

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var ruleActions = map[string]bool{
	"DOMAIN": true, "DOMAIN-SUFFIX": true, "DOMAIN-KEYWORD": true,
	"DOMAIN-REGEX": true, "DOMAIN-WILDCARD": true, "GEOSITE": true,
	"IP-CIDR": true, "IP-CIDR6": true, "IP-SUFFIX": true, "IP-ASN": true,
	"GEOIP": true, "SRC-GEOIP": true, "SRC-IP-ASN": true,
	"SRC-IP-CIDR": true, "SRC-IP-SUFFIX": true, "DST-PORT": true,
	"SRC-PORT": true, "IN-PORT": true, "IN-TYPE": true, "IN-USER": true,
	"IN-NAME": true, "REMATCH-NAME": true, "PROCESS-PATH": true,
	"PROCESS-PATH-REGEX": true, "PROCESS-PATH-WILDCARD": true,
	"PROCESS-NAME": true, "PROCESS-NAME-REGEX": true,
	"PROCESS-NAME-WILDCARD": true, "UID": true, "NETWORK": true,
	"DSCP": true, "RULE-SET": true, "AND": true, "OR": true, "NOT": true,
	"SUB-RULE": true, "MATCH": true,
}

var commaPayloadActions = map[string]bool{
	"AND": true, "OR": true, "NOT": true, "SUB-RULE": true,
	"DOMAIN-REGEX": true, "PROCESS-NAME-REGEX": true,
	"PROCESS-PATH-REGEX": true,
}

var paramsActions = map[string]bool{
	"GEOIP": true, "IP-ASN": true, "IP-CIDR": true, "IP-CIDR6": true,
	"IP-SUFFIX": true, "RULE-SET": true,
}

func ActionKnown(action string) bool {
	return ruleActions[strings.ToUpper(strings.TrimSpace(action))]
}

// ParseRule mirrors the Flutter Rule.parse algorithm; raw stays authoritative.
func ParseRule(raw string) Rule {
	rule := Rule{Raw: raw}
	fields := strings.Split(raw, ",")
	for index := range fields {
		fields[index] = strings.TrimSpace(fields[index])
	}
	action := strings.ToUpper(fields[0])
	if action == "" {
		rule.Action = "DOMAIN"
		rule.Target = "DIRECT"
		return rule
	}
	if !ruleActions[action] {
		action = "DOMAIN"
	}
	rule.Action = action
	rest := fields[1:]
	var content, target string
	var params []string
	switch {
	case action == "MATCH":
		if len(rest) > 0 {
			target = rest[0]
		}
	case commaPayloadActions[action]:
		if len(rest) > 0 {
			target = rest[len(rest)-1]
		}
		if len(rest) > 1 {
			content = strings.Join(rest[:len(rest)-1], ",")
		}
	default:
		if len(rest) > 0 {
			content = rest[0]
		}
		if len(rest) > 1 {
			target = rest[1]
		}
		if len(rest) > 2 {
			params = rest[2:]
		}
	}
	if action == "RULE-SET" {
		rule.RuleProvider = content
	} else if action != "MATCH" {
		rule.Content = content
	}
	if action == "SUB-RULE" {
		rule.SubRule = target
	} else {
		rule.Target = target
	}
	for _, param := range params {
		switch param {
		case "src":
			rule.Src = true
		case "no-resolve":
			rule.NoResolve = true
		}
	}
	return rule
}

func (r *Rule) Refresh() {
	parsed := ParseRule(r.Raw)
	r.Action = parsed.Action
	r.Content = parsed.Content
	r.Target = parsed.Target
	r.RuleProvider = parsed.RuleProvider
	r.SubRule = parsed.SubRule
	r.NoResolve = parsed.NoResolve
	r.Src = parsed.Src
}

func (r Rule) RawValue() string {
	content := r.Content
	switch r.Action {
	case "MATCH":
		content = ""
	case "RULE-SET":
		content = r.RuleProvider
	}
	target := r.Target
	if r.Action == "SUB-RULE" {
		target = r.SubRule
	}
	parts := []string{r.Action}
	if content != "" {
		parts = append(parts, content)
	}
	if target != "" {
		parts = append(parts, target)
	}
	if paramsActions[r.Action] {
		if r.Src {
			parts = append(parts, "src")
		}
		if r.NoResolve {
			parts = append(parts, "no-resolve")
		}
	}
	return strings.Join(parts, ",")
}

func (r Rule) PayloadError() string {
	return r.payloadError()
}

func ValidateAddedRule(raw string, providers map[string]bool) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return errors.New("rule is empty")
	}
	action := ruleActionField(trimmed)
	if !ActionKnown(action) {
		return fmt.Errorf("rule action %q is unknown", action)
	}
	parsed := ParseRule(trimmed)
	if message := parsed.payloadError(); message != "" {
		return errors.New(message)
	}
	target := parsed.Target
	if parsed.Action == "SUB-RULE" {
		target = parsed.SubRule
	}
	if target == "" {
		return errors.New("rule target is empty")
	}
	if parsed.Action == "RULE-SET" {
		if parsed.RuleProvider == "" {
			return errors.New("RULE-SET rule has no rule provider")
		}
		if !providers[parsed.RuleProvider] {
			return fmt.Errorf("RULE-SET rule names unknown provider %q", parsed.RuleProvider)
		}
	}
	return nil
}

func (r Rule) payloadError() string {
	payload := strings.TrimSpace(r.Content)
	if r.Action == "RULE-SET" {
		payload = strings.TrimSpace(r.RuleProvider)
	}
	if payload == "" {
		return ""
	}
	switch r.Action {
	case "NETWORK":
		network := strings.ToLower(payload)
		if network != "tcp" && network != "udp" {
			return "network payload must be tcp or udp"
		}
	case "DST-PORT", "SRC-PORT", "IN-PORT", "UID":
		if _, ok := parseRanges(payload); !ok {
			return "payload is not a valid number range"
		}
	case "DSCP":
		bounds, ok := parseRanges(payload)
		if !ok {
			return "payload is not a valid number range"
		}
		for _, bound := range bounds {
			if bound > 63 {
				return "DSCP payload must be between 0 and 63"
			}
		}
	}
	return ""
}

func parseRanges(payload string) ([]int, bool) {
	if payload == "*" {
		return nil, false
	}
	segments := strings.Split(strings.ReplaceAll(payload, ",", "/"), "/")
	if len(segments) > 28 {
		return nil, false
	}
	bounds := make([]int, 0, len(segments))
	for _, segment := range segments {
		trimmed := strings.TrimSpace(segment)
		if trimmed == "" {
			continue
		}
		parts := strings.Split(trimmed, "-")
		if len(parts) > 2 {
			return nil, false
		}
		for _, part := range parts {
			cleaned := strings.NewReplacer("[", "", "]", "", " ", "").Replace(part)
			bound, err := strconv.Atoi(cleaned)
			if err != nil || bound < 0 {
				return nil, false
			}
			bounds = append(bounds, bound)
		}
	}
	return bounds, len(bounds) > 0
}
