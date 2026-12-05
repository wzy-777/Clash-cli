package ipquality

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"core"
)

func TestOutboundParsers(t *testing.T) {
	cases := []struct {
		name    string
		url     string
		body    string
		ip      string
		country string
	}{
		{"cloudflare", "https://www.cloudflare.com/cdn-cgi/trace", "fl=1\nip=203.0.113.9\nloc=JP\n", "203.0.113.9", "JP"},
		{"ip.sb", "https://api.ip.sb/geoip", `{"ip":"203.0.113.8","country_code":"SG"}`, "203.0.113.8", "SG"},
		{"ipinfo", "https://ipinfo.io/json", `{"ip":"203.0.113.7","country":"US"}`, "203.0.113.7", "US"},
		{"ipwho", "https://ipwho.is", `{"ip":"203.0.113.6","country_code":"DE"}`, "203.0.113.6", "DE"},
		{"geojs", "https://get.geojs.io/v1/ip/geo.json", `{"ip":"203.0.113.5","country_code":"FR"}`, "203.0.113.5", "FR"},
		{"country.is", "https://api.country.is", `{"ip":"203.0.113.4","country":"NL"}`, "203.0.113.4", "NL"},
		{"ipquery", "https://api.ipquery.io/?format=json", `{"ip":"203.0.113.3","location":{"country_code":"GB"}}`, "203.0.113.3", "GB"},
		{"ident.me", "https://ident.me/json", `{"ip":"203.0.113.2","cc":"CA"}`, "203.0.113.2", "CA"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			info, err := ParseOutbound(test.url, test.body)
			if err != nil {
				t.Fatal(err)
			}
			if info.IP != test.ip || info.CountryCode != test.country {
				t.Fatalf("info = %+v", info)
			}
		})
	}
	if _, err := ParseOutbound("https://example.com", "{}"); err == nil {
		t.Fatal("unknown source parsed")
	}
	if info := ParseResult(&core.OutboundIpResult{Url: "https://ipinfo.io/json", Body: `{"ip":"203.0.113.7","country":"US"}`}); info == nil {
		t.Fatal("result did not parse")
	}
	if info := ParseResult(&core.OutboundIpResult{Url: "https://ipinfo.io/json", Body: "{}", Error: "failed"}); info != nil {
		t.Fatalf("failed result parsed: %+v", info)
	}
}

func TestParsers(t *testing.T) {
	ip := "203.0.113.1"
	cases := []struct {
		name     string
		parse    func(string, map[string]any) (*Quality, bool, error)
		fields   map[string]any
		kind     Type
		org      string
		asn      int
		inferred bool
		flags    []string
	}{
		{
			"ident.me", parseIdentMe,
			map[string]any{"ip": ip, "type": "isp", "aso": "Example ISP", "asn": "AS64500"},
			TypeResidential, "Example ISP", 64500, false, nil,
		},
		{
			"ip-api", parseIpApiCom,
			map[string]any{"status": "success", "hosting": true, "org": "Example Host", "as": "AS64501 Example"},
			TypeHosting, "Example Host", 64501, false, nil,
		},
		{
			"ip-api inferred", parseIpApiCom,
			map[string]any{"status": "success", "isp": "Example ISP", "as": "AS64502"},
			TypeResidential, "Example ISP", 64502, true, nil,
		},
		{
			"ipquery", parseIpQuery,
			map[string]any{"risk": map[string]any{"is_mobile": true, "is_proxy": true}, "isp": map[string]any{"org": "Mobile", "asn": 9808}},
			TypeMobile, "Mobile", 9808, false, []string{"proxy"},
		},
		{
			"iplocate", parseIpLocate,
			map[string]any{
				"privacy": map[string]any{"is_hosting": true, "is_vpn": true, "is_tor": true, "is_abuser": true},
				"company": map[string]any{"name": "Example BV", "type": "business"},
				"asn":     map[string]any{"asn": "AS64503", "name": "Example ASN"},
			},
			TypeHosting, "Example BV", 64503, false, []string{"tor", "abuser", "vpn"},
		},
		{
			"proxycheck", parseProxyCheck,
			map[string]any{
				"status": "ok",
				ip: map[string]any{
					"network":    map[string]any{"type": "Residential", "organisation": "Residential Net", "asn": "AS64504"},
					"detections": map[string]any{"proxy": true},
				},
			},
			TypeResidential, "Residential Net", 64504, false, []string{"proxy"},
		},
		{
			"ipapi.is", parseIpApiIs,
			map[string]any{
				"company":       map[string]any{"name": "Cloud Co", "type": "hosting"},
				"asn":           map[string]any{"asn": "AS64505", "org": "Cloud ASN"},
				"is_datacenter": true,
				"is_abuser":     true,
			},
			TypeHosting, "Cloud Co", 64505, false, []string{"abuser"},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			quality, inferred, err := test.parse(ip, test.fields)
			if err != nil {
				t.Fatal(err)
			}
			if quality == nil {
				t.Fatal("parser returned no quality")
			}
			if quality.Type != test.kind || quality.Organization != test.org || quality.ASN != test.asn || inferred != test.inferred {
				t.Fatalf("quality = %+v inferred=%v", quality, inferred)
			}
			if strings.Join(quality.Flags(), ",") != strings.Join(test.flags, ",") {
				t.Fatalf("flags = %v, want %v", quality.Flags(), test.flags)
			}
		})
	}
}

func TestParserFailures(t *testing.T) {
	ip := "203.0.113.1"
	if _, _, err := parseIdentMe(ip, map[string]any{"ip": "203.0.113.2", "type": "isp"}); !isStatus(err, StatusIPMismatch) {
		t.Fatalf("mismatch error = %v", err)
	}
	if _, _, err := parseIpApiCom(ip, map[string]any{"status": "fail"}); !isStatus(err, StatusFailed) {
		t.Fatalf("ip-api error = %v", err)
	}
	if _, _, err := parseProxyCheck(ip, map[string]any{"status": "denied"}); !isStatus(err, StatusRateLimited) {
		t.Fatalf("proxycheck error = %v", err)
	}
	if quality, _, err := parseIpLocate(ip, map[string]any{}); err != nil || quality != nil {
		t.Fatalf("silent source = %+v, %v", quality, err)
	}
}

func isStatus(err error, status FailureStatus) bool {
	var failure *sourceFailure
	return errors.As(err, &failure) && failure.status == status
}

func TestLookupRacesAndReportsFailures(t *testing.T) {
	oldHedge := lookupHedge
	lookupHedge = time.Millisecond
	defer func() { lookupHedge = oldHedge }()

	ip := "203.0.113.1"
	get := func(_ context.Context, url string) (int, []byte, error) {
		switch {
		case strings.Contains(url, "ident.me"):
			return 500, nil, nil
		case strings.Contains(url, "ip-api.com"):
			return 429, nil, nil
		case strings.Contains(url, "ipquery.io"):
			return 200, []byte(`{"ip":"` + ip + `","risk":{"is_datacenter":true},"isp":{"org":"Host","asn":7}}`), nil
		default:
			return 500, nil, nil
		}
	}
	quality, err := Lookup(context.Background(), ip, get)
	if err != nil {
		t.Fatal(err)
	}
	if quality.Type != TypeHosting || quality.Organization != "Host" {
		t.Fatalf("quality = %+v", quality)
	}

	_, err = Lookup(context.Background(), ip, func(context.Context, string) (int, []byte, error) {
		return 500, nil, nil
	})
	var failures *FailureError
	if !errors.As(err, &failures) {
		t.Fatalf("error = %v", err)
	}
	if len(failures.Failures) != len(sourceOrder) {
		t.Fatalf("failures = %+v", failures.Failures)
	}
	if failures.Failures[0].Source != SourceIdentMe || failures.Failures[len(failures.Failures)-1].Source != SourceIpApiIs {
		t.Fatalf("failures are not in source order: %+v", failures.Failures)
	}
}

func TestCacheHonorsAgeAndCooldown(t *testing.T) {
	oldHedge := lookupHedge
	lookupHedge = time.Millisecond
	defer func() { lookupHedge = oldHedge }()

	now := time.Unix(1_700_000_000, 0)
	cache := NewCache()
	cache.clock = func() time.Time { return now }
	cache.maxAge = time.Hour
	cache.cooldown = time.Minute
	var calls int32
	fail := false
	cache.get = func(_ context.Context, url string) (int, []byte, error) {
		if !strings.Contains(url, "ident.me") {
			return 500, nil, nil
		}
		atomic.AddInt32(&calls, 1)
		if fail {
			return 500, nil, nil
		}
		return 200, []byte(`{"ip":"203.0.113.1","type":"isp","aso":"ISP","asn":"AS1"}`), nil
	}
	ip := "203.0.113.1"
	quality, err := cache.Lookup(context.Background(), ip)
	if err != nil || quality == nil {
		t.Fatalf("lookup = %+v, %v", quality, err)
	}
	firstCalls := atomic.LoadInt32(&calls)
	if firstCalls == 0 {
		t.Fatal("lookup made no requests")
	}
	if _, err := cache.Lookup(context.Background(), ip); err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&calls) != firstCalls {
		t.Fatal("fresh cache entry was not reused")
	}
	now = now.Add(2 * time.Hour)
	if _, err := cache.Lookup(context.Background(), ip); err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&calls) <= firstCalls {
		t.Fatal("expired cache entry was not refreshed")
	}

	fail = true
	now = now.Add(2 * time.Hour)
	if _, err := cache.Lookup(context.Background(), ip); err == nil {
		t.Fatal("failing lookup succeeded")
	}
	beforeCooldown := atomic.LoadInt32(&calls)
	var cooldown *CooldownError
	if _, err := cache.Lookup(context.Background(), ip); !errors.As(err, &cooldown) {
		t.Fatalf("second failing lookup = %v", err)
	}
	if atomic.LoadInt32(&calls) != beforeCooldown {
		t.Fatal("cooldown still queried the sources")
	}
	now = now.Add(time.Minute + time.Second)
	if _, err := cache.Lookup(context.Background(), ip); err == nil {
		t.Fatal("lookup after cooldown succeeded with a failing fetcher")
	}
	if atomic.LoadInt32(&calls) <= beforeCooldown {
		t.Fatal("lookup after cooldown did not retry")
	}
}
