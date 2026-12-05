package coreclient

type UpdateParams struct {
	Tun                *TunUpdateParams  `json:"tun,omitempty"`
	AllowLan           *bool             `json:"allow-lan,omitempty"`
	MixedPort          *int              `json:"mixed-port,omitempty"`
	Port               *int              `json:"port,omitempty"`
	SocksPort          *int              `json:"socks-port,omitempty"`
	RedirPort          *int              `json:"redir-port,omitempty"`
	TProxyPort         *int              `json:"tproxy-port,omitempty"`
	FindProcessMode    *string           `json:"find-process-mode,omitempty"`
	Mode               *string           `json:"mode,omitempty"`
	LogLevel           *string           `json:"log-level,omitempty"`
	IPv6               *bool             `json:"ipv6,omitempty"`
	TCPConcurrent      *bool             `json:"tcp-concurrent,omitempty"`
	ExternalController *string           `json:"external-controller,omitempty"`
	Secret             *string           `json:"secret,omitempty"`
	UnifiedDelay       *bool             `json:"unified-delay,omitempty"`
	Authentication     *[]string         `json:"authentication,omitempty"`
	GeoAutoUpdate      *bool             `json:"geo-auto-update,omitempty"`
	GeoUpdateInterval  *int              `json:"geo-update-interval,omitempty"`
	GeoXURL            map[string]string `json:"geox-url,omitempty"`
	Options            *Options          `json:"options,omitempty"`
}

type TunUpdateParams struct {
	Enable    bool    `json:"enable"`
	Device    *string `json:"device,omitempty"`
	Stack     *string `json:"stack,omitempty"`
	AutoRoute *bool   `json:"auto-route,omitempty"`
}

func (c *Client) UpdateConfig(params UpdateParams) error {
	return c.invokeInto("config.update", params, nil)
}
