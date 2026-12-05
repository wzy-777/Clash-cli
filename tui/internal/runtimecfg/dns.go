package runtimecfg

const systemDNS = "system://"

var baselineDNS = map[string]any{
	"enable":        true,
	"enhanced-mode": "fake-ip",
	"nameserver": []any{
		"https://doh.pub/dns-query",
		"https://dns.alidns.com/dns-query",
	},
}

var privateRouteAddresses = []string{
	"0.0.0.0/8",
	"10.0.0.0/8",
	"127.0.0.0/8",
	"169.254.0.0/16",
	"172.16.0.0/12",
	"192.168.0.0/16",
	"224.0.0.0/4",
	"255.255.255.255/32",
	"fc00::/7",
	"fe80::/10",
	"ff00::/8",
}

var normalDNSKeys = map[string]bool{
	"listen":                  true,
	"ipv6":                    true,
	"prefer-h3":               true,
	"enhanced-mode":           true,
	"fake-ip-filter":          true,
	"fake-ip-filter-mode":     true,
	"default-nameserver":      true,
	"nameserver":              true,
	"fallback":                true,
	"proxy-server-nameserver": true,
	"direct-nameserver":       true,
}

func NormalDNSKeyAllowed(key string) bool {
	return normalDNSKeys[key]
}

func filterNormalDNS(values map[string]any) map[string]any {
	filtered := make(map[string]any, len(values))
	for key, value := range values {
		if normalDNSKeys[key] {
			filtered[key] = value
		}
	}
	return filtered
}

func applyBaselineDNS(document map[string]any) {
	dns, ok := document["dns"].(map[string]any)
	if !ok {
		dns = map[string]any{}
	}
	if enabled, _ := dns["enable"].(bool); enabled {
		return
	}
	deepMerge(dns, baselineDNS)
	document["dns"] = dns
}

func appendSystemDNS(document map[string]any) {
	dns, ok := document["dns"].(map[string]any)
	if !ok {
		return
	}
	nameservers := make([]any, 0)
	switch raw := dns["nameserver"].(type) {
	case []any:
		nameservers = append(nameservers, raw...)
	case string:
		if raw != "" {
			nameservers = append(nameservers, raw)
		}
	}
	for _, value := range nameservers {
		if text, ok := value.(string); ok && text == systemDNS {
			return
		}
	}
	dns["nameserver"] = append(nameservers, systemDNS)
}
