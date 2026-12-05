package coreclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"core"
)

type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

type Client struct {
	homeDir     string
	responseDir string
}

func New(homeDir string) *Client {
	return &Client{
		homeDir:     homeDir,
		responseDir: filepath.Join(homeDir, "responses"),
	}
}

type Options struct {
	TestURL          string `json:"test-url"`
	SkipCertVerify   bool   `json:"skip-cert-verify"`
	DelayTestTimeout int64  `json:"delay-test-timeout"`
	MITMCapture      bool   `json:"mitm-capture"`
}

type SetupParams struct {
	Base        *SetupBase        `json:"base,omitempty"`
	SelectedMap map[string]string `json:"selected-map"`
	Options     Options           `json:"options"`
}

type SetupBase struct {
	Path    string `json:"path"`
	Overlay string `json:"overlay"`
}

type ProxiesData struct {
	All     []string                   `json:"all"`
	Proxies map[string]json.RawMessage `json:"proxies"`
}

type ProxyView struct {
	Name         string   `json:"name"`
	Type         string   `json:"type"`
	Now          string   `json:"now"`
	All          []string `json:"all"`
	Hidden       bool     `json:"hidden"`
	ProviderName string   `json:"provider-name"`
	TestURL      string   `json:"testUrl"`
	TestURLAlt   string   `json:"test-url"`
	Fixed        string   `json:"fixed"`
}

type ChangeProxyResult struct {
	Message string `json:"message"`
	Changed bool   `json:"changed"`
}

type Traffic struct {
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}

type MemoryStats struct {
	Rss          uint64 `json:"rss"`
	HeapInuse    uint64 `json:"heap-inuse"`
	HeapIdle     uint64 `json:"heap-idle"`
	StackInuse   uint64 `json:"stack-inuse"`
	RuntimeOther uint64 `json:"runtime-other"`
}

type Metadata struct {
	Network           string   `json:"network"`
	Type              string   `json:"type"`
	Host              string   `json:"host"`
	DestinationIP     string   `json:"destinationIP"`
	DestinationPort   string   `json:"destinationPort"`
	SourceIP          string   `json:"sourceIP"`
	SourcePort        string   `json:"sourcePort"`
	InboundIP         string   `json:"inboundIP"`
	InboundPort       string   `json:"inboundPort"`
	InboundName       string   `json:"inboundName"`
	InboundUser       string   `json:"inboundUser"`
	UID               uint32   `json:"uid"`
	Process           string   `json:"process"`
	ProcessPath       string   `json:"processPath"`
	DNSMode           string   `json:"dnsMode"`
	SourceGeoIP       []string `json:"sourceGeoIP"`
	DestinationGeoIP  []string `json:"destinationGeoIP"`
	SourceIPASN       string   `json:"sourceIPASN"`
	DestinationIPASN  string   `json:"destinationIPASN"`
	SpecialProxy      string   `json:"specialProxy"`
	SpecialRules      string   `json:"specialRules"`
	RemoteDestination string   `json:"remoteDestination"`
}

type TrackerInfo struct {
	ID             string    `json:"id"`
	Metadata       Metadata  `json:"metadata"`
	Upload         int64     `json:"upload"`
	Download       int64     `json:"download"`
	Start          time.Time `json:"start"`
	Chains         []string  `json:"chains"`
	ProviderChains []string  `json:"providerChains"`
	Rule           string    `json:"rule"`
	RulePayload    string    `json:"rulePayload"`
}

type Snapshot struct {
	DownloadTotal int64         `json:"downloadTotal"`
	UploadTotal   int64         `json:"uploadTotal"`
	Connections   []TrackerInfo `json:"connections"`
	Memory        uint64        `json:"memory"`
}

func (c *Client) Init(version int) error {
	return c.invokeInto("core.init", core.InitParams{HomeDir: c.homeDir, Version: version}, nil)
}

func (c *Client) Initialized() (bool, error) {
	var initialized bool
	err := c.invokeInto("core.initialized", nil, &initialized)
	return initialized, err
}

func (c *Client) SetupConfig(options Options, selectedMap map[string]string) error {
	if selectedMap == nil {
		selectedMap = map[string]string{}
	}
	return c.invokeInto("config.setup", SetupParams{
		SelectedMap: selectedMap,
		Options:     options,
	}, nil)
}

func (c *Client) StartListener() error {
	return c.invokeInto("listener.start", nil, nil)
}

func (c *Client) StopListener() error {
	return c.invokeInto("listener.stop", nil, nil)
}

func (c *Client) ValidateConfig(path string) error {
	var message *string
	if err := c.invokeInto("config.validate", core.PathParams{Path: path}, &message); err != nil {
		return err
	}
	if message != nil && *message != "" {
		return errors.New(*message)
	}
	return nil
}

func (c *Client) DecryptConfig(path, ageSecretKey string) ([]byte, error) {
	var text string
	err := c.invokeInto("config.decrypt", core.DecryptConfigParams{
		Path:         path,
		AgeSecretKey: ageSecretKey,
	}, &text)
	if err != nil {
		return nil, err
	}
	return []byte(text), nil
}

func (c *Client) StartLog() error {
	return c.invokeInto("log.start", nil, nil)
}

func (c *Client) StopLog() error {
	return c.invokeInto("log.stop", nil, nil)
}

func (c *Client) Proxies() (ProxiesData, error) {
	var data ProxiesData
	err := c.invokeInto("proxy.list", nil, &data)
	return data, err
}

func (c *Client) Select(group, proxy string) (ChangeProxyResult, error) {
	var result ChangeProxyResult
	err := c.invokeInto("proxy.select", core.ChangeProxyParams{
		GroupName: group,
		ProxyName: proxy,
	}, &result)
	return result, err
}

func (c *Client) TestDelay(name, url string, timeoutMs int64) (*core.Delay, error) {
	var result *core.Delay
	err := c.invokeInto("proxy.testDelay", core.TestDelayParams{
		ProxyName: name,
		TestUrl:   url,
		Timeout:   timeoutMs,
	}, &result)
	return result, err
}

func (c *Client) Traffic(onlyStatisticsProxy bool) (Traffic, error) {
	var traffic Traffic
	err := c.invokeInto("traffic.current", core.TrafficParams{OnlyProxy: onlyStatisticsProxy}, &traffic)
	return traffic, err
}

func (c *Client) TotalTraffic(onlyStatisticsProxy bool) (Traffic, error) {
	var traffic Traffic
	err := c.invokeInto("traffic.total", core.TrafficParams{OnlyProxy: onlyStatisticsProxy}, &traffic)
	return traffic, err
}

func (c *Client) ResetTraffic() error {
	return c.invokeInto("traffic.reset", nil, nil)
}

func (c *Client) NetworkChanged() error {
	return c.invokeInto("network.changed", nil, nil)
}

func (c *Client) WatchRoute(watch bool) (*core.RouteState, error) {
	var state *core.RouteState
	err := c.invokeInto("route.watch", core.WatchParams{Watch: watch}, &state)
	return state, err
}

func (c *Client) CheckRoutes(routes [][]core.RouteHit) (*core.RouteCheck, error) {
	if routes == nil {
		routes = [][]core.RouteHit{}
	}
	var check *core.RouteCheck
	err := c.invokeInto("route.check", core.CheckRoutesParams{Routes: routes}, &check)
	return check, err
}

func (c *Client) Connections() (Snapshot, error) {
	var snapshot Snapshot
	err := c.invokeInto("connection.list", nil, &snapshot)
	return snapshot, err
}

func (c *Client) CloseConnection(id string) error {
	return c.invokeInto("connection.close", core.IDParams{ID: id}, nil)
}

func (c *Client) CloseAllConnections() error {
	return c.invokeInto("connection.closeAll", nil, nil)
}

func (c *Client) ResetConnections() error {
	return c.invokeInto("connection.reset", nil, nil)
}

func (c *Client) Memory() (MemoryStats, error) {
	var stats MemoryStats
	err := c.invokeInto("core.memory", nil, &stats)
	return stats, err
}

func (c *Client) GC() error {
	return c.invokeInto("core.gc", nil, nil)
}

func (c *Client) OutboundIP(proxyName string, urls []string, timeoutMs int64) (*core.OutboundIpResult, error) {
	var result *core.OutboundIpResult
	err := c.invokeInto("probe.outboundIp", core.OutboundIpParams{
		ProxyName: proxyName,
		Urls:      urls,
		Timeout:   timeoutMs,
	}, &result)
	return result, err
}

func (c *Client) ServiceCheck(proxyName string, names []string, timeoutMs int64) ([]core.ServiceCheckItem, error) {
	var items []core.ServiceCheckItem
	err := c.invokeInto("probe.services", core.ServiceCheckParams{
		ProxyName: proxyName,
		Names:     names,
		Timeout:   timeoutMs,
	}, &items)
	if items == nil {
		items = []core.ServiceCheckItem{}
	}
	return items, err
}

func (c *Client) ClearDNSCache() error {
	return c.invokeInto("dns.clearCache", nil, nil)
}

func (c *Client) SetEventListener(listener func([]byte)) {
	core.SetEventListener(listener)
}

func (c *Client) Shutdown() {
	core.Shutdown()
}

func (c *Client) invokeInto(method string, args any, result any) error {
	data, err := c.invoke(method, args)
	if err != nil {
		return err
	}
	if result == nil || len(data) == 0 || string(data) == "null" {
		return nil
	}
	if err := json.Unmarshal(data, result); err != nil {
		return fmt.Errorf("%s: decode result: %w", method, err)
	}
	return nil
}

func (c *Client) invoke(method string, args any) (json.RawMessage, error) {
	var rawArgs json.RawMessage
	if args != nil {
		data, err := json.Marshal(args)
		if err != nil {
			return nil, err
		}
		rawArgs = data
	}
	call, err := json.Marshal(core.MethodCall{
		Method:    core.CoreMethod(method),
		Arguments: rawArgs,
	})
	if err != nil {
		return nil, err
	}

	reply := make(chan []byte, 1)
	core.InvokeMethod(string(call), func(data []byte) {
		reply <- data
	})

	var data []byte
	select {
	case data = <-reply:
	case <-time.After(callTimeout(method)):
		return nil, fmt.Errorf("%s: no response from core", method)
	}

	var response struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
		File string `json:"file"`
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, fmt.Errorf("%s: decode response: %w", method, err)
	}
	if response.Error != nil {
		return nil, &Error{Code: response.Error.Code, Message: response.Error.Message}
	}
	if response.File == "" {
		return response.Result, nil
	}
	spilled, err := c.readSpilled(response.File)
	if err != nil {
		return nil, &Error{Code: "spill_error", Message: err.Error()}
	}
	return spilled, nil
}

func (c *Client) readSpilled(path string) (json.RawMessage, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if filepath.Dir(absolute) != c.responseDir {
		return nil, fmt.Errorf("core answered with a file outside its spill directory: %s", path)
	}
	data, err := os.ReadFile(absolute)
	if err != nil {
		return nil, err
	}
	_ = os.Remove(absolute)
	return data, nil
}

func callTimeout(method string) time.Duration {
	switch method {
	case "config.setup":
		return 2 * time.Minute
	case "proxy.testDelay":
		return time.Minute
	case "probe.outboundIp":
		return time.Minute
	case "probe.services", "provider.update", "ruleSet.compile":
		return 2 * time.Minute
	default:
		return 30 * time.Second
	}
}

func IsConfigRejected(err error) bool {
	var coreErr *Error
	return errors.As(err, &coreErr) && coreErr.Code == "config_rejected"
}
