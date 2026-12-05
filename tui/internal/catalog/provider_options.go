package catalog

func ApplyProxyProviderOptions(definition map[string]any, options ProxyProviderOptions) {
	healthCheck := map[string]any{}
	if existing, ok := definition["health-check"].(map[string]any); ok {
		for key, value := range existing {
			healthCheck[key] = value
		}
	}
	check := options.HealthCheck
	changed := false
	if check.URL != "" {
		healthCheck["url"] = check.URL
		changed = true
	}
	if check.Interval != nil {
		healthCheck["interval"] = *check.Interval
		changed = true
	}
	if check.Timeout != nil {
		healthCheck["timeout"] = *check.Timeout
		changed = true
	}
	if check.Lazy != nil {
		healthCheck["lazy"] = *check.Lazy
		changed = true
	}
	if check.ExpectedStatus != "" {
		healthCheck["expected-status"] = check.ExpectedStatus
		changed = true
	}
	if changed {
		healthCheck["enable"] = true
		definition["health-check"] = healthCheck
	}
	if options.Filter != "" {
		definition["filter"] = options.Filter
	}
	if options.ExcludeFilter != "" {
		definition["exclude-filter"] = options.ExcludeFilter
	}
	override := map[string]any{}
	if existing, ok := definition["override"].(map[string]any); ok {
		for key, value := range existing {
			override[key] = value
		}
	}
	if options.Override.AdditionalPrefix != "" {
		override["additional-prefix"] = options.Override.AdditionalPrefix
	}
	if options.Override.AdditionalSuffix != "" {
		override["additional-suffix"] = options.Override.AdditionalSuffix
	}
	if options.Override.UDP != nil {
		override["udp"] = *options.Override.UDP
	}
	if options.Override.SkipCertVerify != nil {
		override["skip-cert-verify"] = *options.Override.SkipCertVerify
	}
	if options.Override.IPVersion != "" {
		override["ip-version"] = options.Override.IPVersion
	}
	if len(override) > 0 {
		definition["override"] = override
	}
}
