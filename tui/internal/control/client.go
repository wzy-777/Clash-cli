package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/chen08209/flclash-tui/internal/coreclient"
)

const clientEventQueue = 256

type Client struct {
	conn        io.ReadWriteCloser
	responseDir string

	writeMu sync.Mutex
	nextID  atomic.Uint64

	mu       sync.Mutex
	pending  map[string]chan Response
	closed   bool
	closeErr error

	events    chan coreclient.Event
	done      chan struct{}
	closeOnce sync.Once
}

func NewClient(conn io.ReadWriteCloser, responseDir string) *Client {
	if responseDir != "" {
		if absolute, err := filepath.Abs(responseDir); err == nil {
			responseDir = absolute
		}
	}
	client := &Client{
		conn:        conn,
		responseDir: responseDir,
		pending:     map[string]chan Response{},
		events:      make(chan coreclient.Event, clientEventQueue),
		done:        make(chan struct{}),
	}
	go client.readLoop()
	return client
}

func (c *Client) Events() <-chan coreclient.Event {
	return c.events
}

func (c *Client) Call(method string, args any, result any) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout(method))
	defer cancel()
	return c.CallContext(ctx, method, args, result)
}

func (c *Client) CallContext(ctx context.Context, method string, args any, result any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	rawArgs, err := encodeArguments(args)
	if err != nil {
		return err
	}
	id := strconv.FormatUint(c.nextID.Add(1), 10)
	payload, err := json.Marshal(Request{ID: id, Method: method, Arguments: rawArgs})
	if err != nil {
		return err
	}

	reply := make(chan Response, 1)
	c.mu.Lock()
	if c.closed {
		err := c.closeErr
		c.mu.Unlock()
		return transportError(err)
	}
	c.pending[id] = reply
	c.mu.Unlock()
	defer c.removePending(id)

	c.writeMu.Lock()
	if deadline, ok := c.conn.(interface{ SetWriteDeadline(time.Time) error }); ok {
		if expiry, ok := ctx.Deadline(); ok {
			_ = deadline.SetWriteDeadline(expiry)
		}
	}
	err = WriteFrame(c.conn, payload)
	if deadline, ok := c.conn.(interface{ SetWriteDeadline(time.Time) error }); ok {
		_ = deadline.SetWriteDeadline(time.Time{})
	}
	c.writeMu.Unlock()
	if err != nil {
		c.fail(err)
		return transportError(err)
	}

	select {
	case response := <-reply:
		return c.decodeResponse(method, response, result)
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return &Error{Code: CodeTimeout, Message: fmt.Sprintf("%s: no response from daemon", method)}
		}
		return ctx.Err()
	case <-c.done:
		c.mu.Lock()
		err := c.closeErr
		c.mu.Unlock()
		return transportError(err)
	}
}

func (c *Client) Close() error {
	var closeErr error
	c.closeOnce.Do(func() {
		closeErr = c.conn.Close()
		<-c.done
	})
	return closeErr
}

func (c *Client) decodeResponse(method string, response Response, result any) error {
	if response.Error != nil {
		return response.Error
	}
	data := response.Result
	if response.File != "" {
		spilled, err := c.readSpilled(response.File)
		if err != nil {
			return &Error{Code: CodeRequestFailed, Message: err.Error()}
		}
		data = spilled
	}
	if result == nil || len(data) == 0 || string(data) == "null" {
		return nil
	}
	if err := json.Unmarshal(data, result); err != nil {
		return fmt.Errorf("%s: decode result: %w", method, err)
	}
	return nil
}

func (c *Client) readSpilled(path string) (json.RawMessage, error) {
	if c.responseDir == "" {
		return nil, fmt.Errorf("control answered with a spilled file but no response directory is configured")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if filepath.Dir(absolute) != c.responseDir {
		return nil, fmt.Errorf("control answered with a file outside its spill directory: %s", path)
	}
	data, err := os.ReadFile(absolute)
	if err != nil {
		return nil, err
	}
	_ = os.Remove(absolute)
	return data, nil
}

func (c *Client) readLoop() {
	defer close(c.done)
	defer close(c.events)
	for {
		payload, err := ReadFrame(c.conn)
		if err != nil {
			c.fail(err)
			return
		}
		var batch EventBatch
		if err := json.Unmarshal(payload, &batch); err == nil && batch.Method == EventMethod {
			for _, event := range batch.Arguments {
				select {
				case c.events <- event:
				default:
				}
			}
			continue
		}
		var response Response
		if err := json.Unmarshal(payload, &response); err != nil {
			c.fail(fmt.Errorf("control: decode response: %w", err))
			return
		}
		if response.ID == "" {
			c.fail(errors.New("control: response without id"))
			return
		}
		c.mu.Lock()
		reply := c.pending[response.ID]
		delete(c.pending, response.ID)
		c.mu.Unlock()
		if reply == nil {
			continue
		}
		select {
		case reply <- response:
		default:
		}
	}
}

func (c *Client) removePending(id string) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *Client) fail(err error) {
	c.mu.Lock()
	if c.closeErr == nil {
		c.closeErr = err
	}
	c.closed = true
	c.mu.Unlock()
	_ = c.conn.Close()
}

func encodeArguments(args any) (json.RawMessage, error) {
	if args == nil {
		return json.RawMessage("{}"), nil
	}
	data, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || data[0] != '{' {
		return nil, errors.New("control: arguments must be a JSON object")
	}
	return data, nil
}

func transportError(err error) error {
	var controlErr *Error
	if errors.As(err, &controlErr) {
		return controlErr
	}
	if err == nil || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return &Error{Code: CodeTransportDisconnected, Message: "daemon connection closed"}
	}
	return &Error{Code: CodeTransportDisconnected, Message: err.Error()}
}

func callTimeout(method string) time.Duration {
	switch method {
	case MethodAppStart, MethodAppStop,
		MethodSettingsSet, MethodProfilesActivate, MethodProfilesReload:
		return 2 * time.Minute
	case MethodProxyTestDelay:
		return time.Minute
	case MethodProfilesImport, MethodProfilesUpdate:
		return time.Minute
	case MethodWebDAVBackup, MethodWebDAVCheck:
		return 2 * time.Minute
	case MethodBackupCreate, MethodBackupRestore:
		return 2 * time.Minute
	case MethodProbeOutboundIP:
		return time.Minute
	case MethodProbeServices, MethodProvidersUpdate, MethodRuleProvidersSync,
		MethodRuleProvidersPreview:
		return 2 * time.Minute
	case MethodProfilesImportLink, MethodProfilesAddLink:
		return time.Minute
	default:
		return 30 * time.Second
	}
}
