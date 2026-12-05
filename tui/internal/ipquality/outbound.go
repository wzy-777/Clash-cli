package ipquality

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"core"
)

type OutboundSource struct {
	URL   string
	Parse func(string) (Info, error)
}

// OutboundSources mirrors ipInfoSources in lib/common/service_probe.dart. Only
// sources that carry a country are listed, so the probe never returns an
// unparsable answer.
var OutboundSources = []OutboundSource{
	{"https://www.cloudflare.com/cdn-cgi/trace", parseCloudflareTrace},
	{"https://api.ip.sb/geoip", jsonInfo(func(fields map[string]any) (Info, error) {
		return infoOf(fields, "ip", "country_code")
	})},
	{"https://ipinfo.io/json", jsonInfo(func(fields map[string]any) (Info, error) {
		return infoOf(fields, "ip", "country")
	})},
	{"https://ipwho.is", jsonInfo(func(fields map[string]any) (Info, error) {
		return infoOf(fields, "ip", "country_code")
	})},
	{"https://get.geojs.io/v1/ip/geo.json", jsonInfo(func(fields map[string]any) (Info, error) {
		return infoOf(fields, "ip", "country_code")
	})},
	{"https://api.country.is", jsonInfo(func(fields map[string]any) (Info, error) {
		return infoOf(fields, "ip", "country")
	})},
	{"https://api.ipquery.io/?format=json", jsonInfo(func(fields map[string]any) (Info, error) {
		location, _ := fields["location"].(map[string]any)
		ip, _ := fields["ip"].(string)
		country, _ := location["country_code"].(string)
		if ip == "" || country == "" {
			return Info{}, errInvalidJSON
		}
		return Info{IP: ip, CountryCode: country}, nil
	})},
	{"https://ident.me/json", jsonInfo(func(fields map[string]any) (Info, error) {
		return infoOf(fields, "ip", "cc")
	})},
}

func OutboundURLs() []string {
	urls := make([]string, 0, len(OutboundSources))
	for _, source := range OutboundSources {
		urls = append(urls, source.URL)
	}
	return urls
}

func ParseOutbound(url, body string) (*Info, error) {
	for _, source := range OutboundSources {
		if source.URL != url {
			continue
		}
		info, err := source.Parse(body)
		if err != nil {
			return nil, err
		}
		return &info, nil
	}
	return nil, fmt.Errorf("no IP info parser for %s", url)
}

func ParseResult(result *core.OutboundIpResult) *Info {
	if result == nil || result.Error != "" || result.Body == "" {
		return nil
	}
	info, err := ParseOutbound(result.Url, result.Body)
	if err != nil || info.IP == "" {
		return nil
	}
	return info
}

var errInvalidJSON = errors.New("invalid json")

func jsonInfo(parse func(map[string]any) (Info, error)) func(string) (Info, error) {
	return func(body string) (Info, error) {
		var fields map[string]any
		if err := json.Unmarshal([]byte(body), &fields); err != nil {
			return Info{}, errInvalidJSON
		}
		return parse(fields)
	}
}

func infoOf(fields map[string]any, ipKey, countryKey string) (Info, error) {
	ip, ok := fields[ipKey].(string)
	if !ok || ip == "" {
		return Info{}, errInvalidJSON
	}
	info := Info{IP: ip}
	if countryKey == "" {
		return info, nil
	}
	country, ok := fields[countryKey].(string)
	if !ok || country == "" {
		return Info{}, errInvalidJSON
	}
	info.CountryCode = country
	return info, nil
}

func parseCloudflareTrace(body string) (Info, error) {
	fields := map[string]string{}
	for _, line := range strings.Split(body, "\n") {
		separator := strings.IndexByte(line, '=')
		if separator > 0 {
			fields[line[:separator]] = line[separator+1:]
		}
	}
	ip, ok := fields["ip"]
	if !ok || ip == "" {
		return Info{}, errors.New("invalid trace")
	}
	country, ok := fields["loc"]
	if !ok || country == "" {
		return Info{}, errors.New("invalid trace")
	}
	return Info{IP: ip, CountryCode: country}, nil
}

func asnOf(value any) int {
	switch typed := value.(type) {
	case float64:
		if typed == 0 {
			return 0
		}
		return int(typed)
	case int:
		return typed
	case int64:
		return int(typed)
	case json.Number:
		number, err := typed.Int64()
		if err != nil {
			return 0
		}
		return int(number)
	case string:
		digits := strings.TrimSpace(typed)
		start := strings.IndexFunc(digits, func(r rune) bool { return r >= '0' && r <= '9' })
		if start < 0 {
			return 0
		}
		digits = digits[start:]
		end := strings.IndexFunc(digits, func(r rune) bool { return r < '0' || r > '9' })
		if end >= 0 {
			digits = digits[:end]
		}
		number, err := strconv.Atoi(digits)
		if err != nil {
			return 0
		}
		return number
	default:
		return 0
	}
}
