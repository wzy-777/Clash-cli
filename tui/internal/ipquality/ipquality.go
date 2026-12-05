// Package ipquality parses outbound-IP answers and classifies exit addresses;
// the parsers mirror lib/common/ip_quality.dart and service_probe.dart.
package ipquality

import (
	"fmt"
	"strings"
)

type Info struct {
	IP          string `json:"ip"`
	CountryCode string `json:"country_code,omitempty"`
}

type Type string

const (
	TypeResidential Type = "residential"
	TypeMobile      Type = "mobile"
	TypeBusiness    Type = "business"
	TypeHosting     Type = "hosting"
)

type Level string

const (
	LevelGood   Level = "good"
	LevelNormal Level = "normal"
	LevelRisky  Level = "risky"
)

const (
	SourceIdentMe    = "ident.me"
	SourceIpApiCom   = "ip-api.com"
	SourceIpQuery    = "ipquery.io"
	SourceIpLocate   = "iplocate.io"
	SourceProxyCheck = "proxycheck.io"
	SourceIpApiIs    = "ipapi.is"
)

type FailureStatus string

const (
	StatusNoType      FailureStatus = "no-type"
	StatusTimeout     FailureStatus = "timeout"
	StatusRateLimited FailureStatus = "rate-limited"
	StatusFailed      FailureStatus = "failed"
	StatusIPMismatch  FailureStatus = "ip-mismatch"
)

type Quality struct {
	IP           string `json:"ip"`
	Source       string `json:"source"`
	Type         Type   `json:"type"`
	Organization string `json:"organization,omitempty"`
	ASN          int    `json:"asn,omitempty"`
	IsProxy      bool   `json:"is_proxy,omitempty"`
	IsVPN        bool   `json:"is_vpn,omitempty"`
	IsTor        bool   `json:"is_tor,omitempty"`
	IsAbuser     bool   `json:"is_abuser,omitempty"`
	// Inferred marks a residential fallback that a source with a real answer overrides.
	Inferred bool `json:"inferred,omitempty"`
}

func (q Quality) Level() Level {
	if q.IsTor || q.IsAbuser {
		return LevelRisky
	}
	switch q.Type {
	case TypeResidential, TypeMobile, TypeBusiness:
		return LevelGood
	case TypeHosting:
		return LevelNormal
	default:
		return LevelNormal
	}
}

func (q Quality) Flags() []string {
	flags := make([]string, 0, 4)
	if q.IsTor {
		flags = append(flags, "tor")
	}
	if q.IsAbuser {
		flags = append(flags, "abuser")
	}
	if q.IsVPN {
		flags = append(flags, "vpn")
	}
	if q.IsProxy {
		flags = append(flags, "proxy")
	}
	return flags
}

type Failure struct {
	Source string        `json:"source"`
	Status FailureStatus `json:"status"`
}

type FailureError struct {
	Failures []Failure `json:"failures"`
}

func (e *FailureError) Error() string {
	parts := make([]string, 0, len(e.Failures))
	for _, failure := range e.Failures {
		parts = append(parts, failure.Source+" "+string(failure.Status))
	}
	if len(parts) == 0 {
		return "IP quality lookup failed"
	}
	return "IP quality lookup failed: " + strings.Join(parts, ", ")
}

type CooldownError struct {
	RetryAt  string
	Failures []Failure
}

func (e *CooldownError) Error() string {
	return fmt.Sprintf("IP quality lookup cooling down until %s", e.RetryAt)
}

var sourceOrder = []string{
	SourceIdentMe,
	SourceIpApiCom,
	SourceIpQuery,
	SourceIpLocate,
	SourceProxyCheck,
	SourceIpApiIs,
}

func sourceIndex(source string) int {
	for index, candidate := range sourceOrder {
		if candidate == source {
			return index
		}
	}
	return len(sourceOrder) + 1
}
