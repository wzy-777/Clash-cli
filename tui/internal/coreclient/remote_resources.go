package coreclient

import "core"

func (c *RemoteClient) Providers() ([]core.ExternalProvider, error) {
	var providers []core.ExternalProvider
	err := c.invokeInto("provider.list", nil, &providers)
	if providers == nil {
		providers = []core.ExternalProvider{}
	}
	return providers, err
}

func (c *RemoteClient) Provider(name string) (*core.ExternalProvider, error) {
	var provider *core.ExternalProvider
	err := c.invokeInto("provider.get", core.NameParams{Name: name}, &provider)
	return provider, err
}

func (c *RemoteClient) UpdateProvider(name string) error {
	return c.invokeInto("provider.update", core.NameParams{Name: name}, nil)
}

func (c *RemoteClient) SideLoadProvider(name, data string) error {
	return c.invokeInto("provider.sideLoad", core.SideLoadParams{Name: name, Data: data}, nil)
}

func (c *RemoteClient) RuleSetDump(path string) (string, error) {
	var text string
	err := c.invokeInto("ruleSet.dump", core.PathParams{Path: path}, &text)
	return text, err
}

func (c *RemoteClient) RuleSetCompile(name, url string) (*core.RuleSetInfo, error) {
	var info *core.RuleSetInfo
	err := c.invokeInto("ruleSet.compile", core.CompileRuleSetParams{Name: name, URL: url}, &info)
	return info, err
}

func (c *RemoteClient) GeoUpdate(geoType string) error {
	return c.invokeInto("geo.update", core.GeoUpdateParams{Type: geoType}, nil)
}

func (c *RemoteClient) ConvertProxies(path string) ([]map[string]any, error) {
	var proxies []map[string]any
	err := c.invokeInto("proxy.convert", core.PathParams{Path: path}, &proxies)
	if proxies == nil {
		proxies = []map[string]any{}
	}
	return proxies, err
}

func (c *RemoteClient) ValidateProxies(proxies []map[string]any) ([]core.ValidationIssue, error) {
	var issues []core.ValidationIssue
	err := c.invokeInto("proxy.validate", core.ProxiesParams{Proxies: proxies}, &issues)
	if issues == nil {
		issues = []core.ValidationIssue{}
	}
	return issues, err
}

func (c *RemoteClient) ValidateFilters(filters []string) ([]core.ValidationIssue, error) {
	var issues []core.ValidationIssue
	err := c.invokeInto("filter.validate", core.FiltersParams{Filters: filters}, &issues)
	if issues == nil {
		issues = []core.ValidationIssue{}
	}
	return issues, err
}

func (c *RemoteClient) ProxyDefinition(name string) (map[string]any, error) {
	var definition map[string]any
	err := c.invokeInto("proxy.definition", core.NameParams{Name: name}, &definition)
	return definition, err
}

func (c *RemoteClient) EncodeShareLinks(proxies []map[string]any) ([]string, error) {
	var links []string
	err := c.invokeInto("shareLink.encode", core.ProxiesParams{Proxies: proxies}, &links)
	if links == nil {
		links = []string{}
	}
	return links, err
}

func (c *RemoteClient) DecodeShareLinks(lines []string) ([][]map[string]any, error) {
	var results [][]map[string]any
	err := c.invokeInto("shareLink.decode", core.LinesParams{Lines: lines}, &results)
	if results == nil {
		results = [][]map[string]any{}
	}
	return results, err
}
