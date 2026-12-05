package coreclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"core"
)

const (
	codeTransportDisconnected = "transport_disconnected"
	codeRequestTimeout        = "request_timeout"
	codeSpillError            = "spill_error"
	remoteEventQueueSize      = 4096
	remoteMessageMethod       = "message"
)

var errRemoteClosed = errors.New("coreclient: remote transport is closed")

type remoteReply struct {
	result json.RawMessage
	file   string
	err    error
}

type remoteFrame struct {
	ID        string            `json:"id"`
	Method    string            `json:"method"`
	Arguments []Event           `json:"arguments"`
	Result    json.RawMessage   `json:"result"`
	Error     *core.MethodError `json:"error"`
	File      string            `json:"file"`
}

func (c *RemoteClient) invoke(method string, args any) (json.RawMessage, error) {
	var rawArgs json.RawMessage
	if args != nil {
		data, err := json.Marshal(args)
		if err != nil {
			return nil, err
		}
		rawArgs = data
	}
	id := strconv.FormatUint(c.nextID.Add(1), 10)
	call, err := json.Marshal(core.MethodCall{
		ID:        id,
		Method:    core.CoreMethod(method),
		Arguments: rawArgs,
	})
	if err != nil {
		return nil, fmt.Errorf("%s: encode call: %w", method, err)
	}

	replyCh := make(chan remoteReply, 1)
	c.mu.Lock()
	if c.closed || c.conn == nil {
		c.mu.Unlock()
		return nil, &Error{Code: codeTransportDisconnected, Message: "core connection is not established"}
	}
	c.pending[id] = replyCh
	c.mu.Unlock()

	if err := c.writeFrame(call); err != nil {
		c.mu.Lock()
		if c.pending != nil {
			delete(c.pending, id)
		}
		c.mu.Unlock()
		if errors.Is(err, errRemoteFrameTooLarge) {
			return nil, fmt.Errorf("%s: %w", method, err)
		}
		c.terminate("core connection failed", err)
		return nil, &Error{Code: codeTransportDisconnected, Message: err.Error()}
	}

	timeout := c.timeoutFor(method)
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case reply := <-replyCh:
		if reply.err != nil {
			return nil, reply.err
		}
		if reply.file != "" {
			spilled, err := c.readSpilled(reply.file)
			if err != nil {
				return nil, &Error{Code: codeSpillError, Message: err.Error()}
			}
			return spilled, nil
		}
		return reply.result, nil
	case <-timer.C:
		c.mu.Lock()
		if c.pending != nil {
			delete(c.pending, id)
		}
		c.mu.Unlock()
		return nil, &Error{
			Code:    codeRequestTimeout,
			Message: fmt.Sprintf("%s: no response from core within %s", method, timeout),
		}
	}
}

func (c *RemoteClient) writeFrame(data []byte) error {
	if len(data) > remoteFrameMax {
		return fmt.Errorf("%w: %d bytes", errRemoteFrameTooLarge, len(data))
	}
	c.mu.Lock()
	conn := c.conn
	closed := c.closed
	c.mu.Unlock()
	if closed || conn == nil {
		return errRemoteClosed
	}
	c.writeOnce.Lock()
	defer c.writeOnce.Unlock()
	if err := conn.SetWriteDeadline(time.Now().Add(c.timeouts.Write)); err != nil {
		return err
	}
	return writeRemoteFrame(conn, data)
}

func (c *RemoteClient) timeoutFor(method string) time.Duration {
	switch method {
	case "config.setup":
		return c.timeouts.SetupConfig
	case "proxy.testDelay":
		return c.timeouts.TestDelay
	case "probe.outboundIp":
		return c.timeouts.Default
	case "probe.services", "provider.update", "ruleSet.compile":
		return c.timeouts.ServiceCheck
	default:
		return c.timeouts.Default
	}
}

func (c *RemoteClient) readLoop(conn net.Conn) {
	for {
		data, err := readRemoteFrame(conn)
		if err != nil {
			c.terminate("core connection lost", err)
			return
		}
		c.dispatchFrame(data)
	}
}

func (c *RemoteClient) dispatchFrame(data []byte) {
	var frame remoteFrame
	if err := json.Unmarshal(data, &frame); err != nil {
		return
	}
	if frame.ID == "" {
		if frame.Method == remoteMessageMethod {
			c.deliverEvents(frame.Arguments)
		}
		return
	}
	c.mu.Lock()
	replyCh, ok := c.pending[frame.ID]
	if ok {
		delete(c.pending, frame.ID)
	}
	c.mu.Unlock()
	if !ok {
		return
	}
	if frame.Error != nil {
		replyCh <- remoteReply{err: &Error{Code: frame.Error.Code, Message: frame.Error.Message}}
		return
	}
	replyCh <- remoteReply{result: frame.Result, file: frame.File}
}

// A stalled event consumer drops batches rather than blocking the reader, as
// the in-process core's event channel does.
func (c *RemoteClient) deliverEvents(events []Event) {
	if len(events) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	select {
	case c.events <- events:
	default:
	}
}

func (c *RemoteClient) readSpilled(path string) (json.RawMessage, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	absolute = filepath.Clean(absolute)
	if filepath.Dir(absolute) != c.responseDir {
		return nil, fmt.Errorf("core answered with a file outside its spill directory: %s", path)
	}
	dirInfo, err := os.Lstat(c.responseDir)
	if err != nil {
		return nil, err
	}
	if !dirInfo.IsDir() {
		return nil, fmt.Errorf("core spill directory is not a directory: %s", c.responseDir)
	}
	if err := checkRuntimeOwner(dirInfo); err != nil {
		return nil, err
	}
	file, err := openSpillFile(absolute)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, fmt.Errorf("core answered with a non-regular spill file: %s", path)
	}
	if info.Size() > remoteSpillMax {
		_ = file.Close()
		return nil, fmt.Errorf("core spill file is too large: %s", path)
	}
	data, err := io.ReadAll(io.LimitReader(file, remoteSpillMax+1))
	closeErr := file.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if len(data) > remoteSpillMax {
		return nil, fmt.Errorf("core spill file is too large: %s", path)
	}
	if err := os.Remove(absolute); err != nil {
		return nil, err
	}
	return data, nil
}

func (c *RemoteClient) invokeInto(method string, args any, result any) error {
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

func (c *RemoteClient) Init(version int) error {
	return c.invokeInto("core.init", core.InitParams{HomeDir: c.dataDir, Version: version}, nil)
}

func (c *RemoteClient) Initialized() (bool, error) {
	var initialized bool
	err := c.invokeInto("core.initialized", nil, &initialized)
	return initialized, err
}

func (c *RemoteClient) SetupConfig(options Options, selectedMap map[string]string) error {
	if selectedMap == nil {
		selectedMap = map[string]string{}
	}
	return c.invokeInto("config.setup", SetupParams{
		SelectedMap: selectedMap,
		Options:     options,
	}, nil)
}

func (c *RemoteClient) UpdateConfig(params UpdateParams) error {
	return c.invokeInto("config.update", params, nil)
}

func (c *RemoteClient) StartListener() error {
	return c.invokeInto("listener.start", nil, nil)
}

func (c *RemoteClient) StopListener() error {
	return c.invokeInto("listener.stop", nil, nil)
}

func (c *RemoteClient) StartLog() error {
	return c.invokeInto("log.start", nil, nil)
}

func (c *RemoteClient) StopLog() error {
	return c.invokeInto("log.stop", nil, nil)
}

func (c *RemoteClient) Proxies() (ProxiesData, error) {
	var data ProxiesData
	err := c.invokeInto("proxy.list", nil, &data)
	return data, err
}

func (c *RemoteClient) Select(group, proxy string) (ChangeProxyResult, error) {
	var result ChangeProxyResult
	err := c.invokeInto("proxy.select", core.ChangeProxyParams{
		GroupName: group,
		ProxyName: proxy,
	}, &result)
	return result, err
}

func (c *RemoteClient) TestDelay(name, url string, timeoutMs int64) (*core.Delay, error) {
	var result *core.Delay
	err := c.invokeInto("proxy.testDelay", core.TestDelayParams{
		ProxyName: name,
		TestUrl:   url,
		Timeout:   timeoutMs,
	}, &result)
	return result, err
}

func (c *RemoteClient) Traffic(onlyStatisticsProxy bool) (Traffic, error) {
	var traffic Traffic
	err := c.invokeInto("traffic.current", core.TrafficParams{OnlyProxy: onlyStatisticsProxy}, &traffic)
	return traffic, err
}

func (c *RemoteClient) TotalTraffic(onlyStatisticsProxy bool) (Traffic, error) {
	var traffic Traffic
	err := c.invokeInto("traffic.total", core.TrafficParams{OnlyProxy: onlyStatisticsProxy}, &traffic)
	return traffic, err
}

func (c *RemoteClient) ResetTraffic() error {
	return c.invokeInto("traffic.reset", nil, nil)
}

func (c *RemoteClient) NetworkChanged() error {
	return c.invokeInto("network.changed", nil, nil)
}

func (c *RemoteClient) WatchRoute(watch bool) (*core.RouteState, error) {
	var state *core.RouteState
	err := c.invokeInto("route.watch", core.WatchParams{Watch: watch}, &state)
	return state, err
}

func (c *RemoteClient) CheckRoutes(routes [][]core.RouteHit) (*core.RouteCheck, error) {
	if routes == nil {
		routes = [][]core.RouteHit{}
	}
	var check *core.RouteCheck
	err := c.invokeInto("route.check", core.CheckRoutesParams{Routes: routes}, &check)
	return check, err
}

func (c *RemoteClient) Connections() (Snapshot, error) {
	var snapshot Snapshot
	err := c.invokeInto("connection.list", nil, &snapshot)
	return snapshot, err
}

func (c *RemoteClient) CloseConnection(id string) error {
	return c.invokeInto("connection.close", core.IDParams{ID: id}, nil)
}

func (c *RemoteClient) CloseAllConnections() error {
	return c.invokeInto("connection.closeAll", nil, nil)
}

func (c *RemoteClient) ResetConnections() error {
	return c.invokeInto("connection.reset", nil, nil)
}

func (c *RemoteClient) Memory() (MemoryStats, error) {
	var stats MemoryStats
	err := c.invokeInto("core.memory", nil, &stats)
	return stats, err
}

func (c *RemoteClient) GC() error {
	return c.invokeInto("core.gc", nil, nil)
}

func (c *RemoteClient) OutboundIP(proxyName string, urls []string, timeoutMs int64) (*core.OutboundIpResult, error) {
	var result *core.OutboundIpResult
	err := c.invokeInto("probe.outboundIp", core.OutboundIpParams{
		ProxyName: proxyName,
		Urls:      urls,
		Timeout:   timeoutMs,
	}, &result)
	return result, err
}

func (c *RemoteClient) ServiceCheck(proxyName string, names []string, timeoutMs int64) ([]core.ServiceCheckItem, error) {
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

func (c *RemoteClient) DecryptConfig(path, ageSecretKey string) ([]byte, error) {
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

func (c *RemoteClient) ClearDNSCache() error {
	return c.invokeInto("dns.clearCache", nil, nil)
}

func (c *RemoteClient) ValidateConfig(path string) error {
	var message *string
	if err := c.invokeInto("config.validate", core.PathParams{Path: path}, &message); err != nil {
		return err
	}
	if message != nil && *message != "" {
		return errors.New(*message)
	}
	return nil
}
