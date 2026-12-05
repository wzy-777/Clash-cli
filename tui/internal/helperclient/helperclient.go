// Package helperclient talks to the FlClash TUI privileged helper over its
// Unix socket HTTP API.
package helperclient

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultSocketPath = "/run/flclash-tui/helper.sock"
	ProtocolVersion   = "7"
)

const (
	corePathEnv       = "FLCLASH_TUI_CORE"
	defaultCorePath   = "/usr/lib/flclash-tui/flclash-tui-core"
	defaultTimeout    = 30 * time.Second
	maxResponseBytes  = 1 << 20
	maxSnippetBytes   = 200
	maxDrainRemainder = 64 << 10
	userAgent         = "flclash-tui/0.1"
	protocolHeader    = "x-flclash-helper-protocol"
	helperBaseURL     = "http://FlClashHelperService"
	jsonContentType   = "application/json"
)

type Config struct {
	SocketPath string
	CorePath   string
	Timeout    time.Duration
	HTTPClient *http.Client
}

type Client struct {
	corePath   string
	timeout    time.Duration
	httpClient *http.Client
}

type Error struct {
	Code    string
	Message string
	Status  int
}

func (e *Error) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("helperclient: %s: %s (HTTP %d)", e.Code, e.Message, e.Status)
	}
	return fmt.Sprintf("helperclient: %s: %s", e.Code, e.Message)
}

type StartResult struct {
	SessionID string `json:"sessionId"`
	PID       int    `json:"pid"`
}

type StopResult struct {
	SessionID string `json:"sessionId"`
	Stopped   bool   `json:"stopped"`
	Reason    string `json:"reason,omitempty"`
}

type startParams struct {
	Address   string `json:"address"`
	SessionID string `json:"sessionId"`
}

type stopParams struct {
	SessionID string `json:"sessionId"`
}

type rawResponse struct {
	status int
	body   []byte
}

func New(config Config) (*Client, error) {
	socketPath := config.SocketPath
	if socketPath == "" {
		socketPath = DefaultSocketPath
	}
	corePath := config.CorePath
	if corePath == "" {
		var err error
		corePath, err = DefaultCorePath()
		if err != nil {
			return nil, err
		}
	}
	timeout := config.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	httpClient := &http.Client{}
	if config.HTTPClient != nil {
		copied := *config.HTTPClient
		httpClient = &copied
	}
	transport := unixTransport(httpClient.Transport, socketPath)
	httpClient.Transport = transport
	return &Client{
		corePath:   corePath,
		timeout:    timeout,
		httpClient: httpClient,
	}, nil
}

func unixTransport(base http.RoundTripper, socketPath string) *http.Transport {
	var transport *http.Transport
	if typed, ok := base.(*http.Transport); ok {
		transport = typed.Clone()
	} else if standard, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = standard.Clone()
	} else {
		transport = &http.Transport{}
	}
	transport.Proxy = nil
	transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		var dialer net.Dialer
		return dialer.DialContext(ctx, "unix", socketPath)
	}
	return transport
}

func DefaultCorePath() (string, error) {
	if configured := os.Getenv(corePathEnv); configured != "" {
		return configured, nil
	}
	for _, candidate := range corePathCandidates() {
		info, err := os.Stat(candidate)
		if err == nil && info.Mode().IsRegular() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("helperclient: core executable not found; install the package or set %s", corePathEnv)
}

func corePathCandidates() []string {
	candidates := []string{
		defaultCorePath,
		"/usr/local/lib/flclash-tui/flclash-tui-core",
	}
	if executable, err := os.Executable(); err == nil {
		directory := filepath.Dir(executable)
		candidates = append(candidates,
			filepath.Join(directory, "flclash-tui-core"),
			filepath.Join(directory, "lib", "flclash-tui", "flclash-tui-core"),
			filepath.Join(directory, "..", "lib", "flclash-tui", "flclash-tui-core"),
		)
	}
	return candidates
}

func CoreSHA256(corePath string) (string, error) {
	if corePath == "" {
		return "", fmt.Errorf("helperclient: core executable path is empty")
	}
	file, err := os.Open(corePath)
	if err != nil {
		return "", fmt.Errorf("helperclient: open core executable: %w", err)
	}
	defer file.Close()

	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", fmt.Errorf("helperclient: hash core executable: %w", err)
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func (c *Client) Ping(ctx context.Context) (string, error) {
	digest, err := CoreSHA256(c.corePath)
	if err != nil {
		return "", err
	}
	query := url.Values{"coreSha256": []string{digest}}
	response, err := c.roundTrip(ctx, http.MethodGet, "/ping?"+query.Encode(), nil)
	if err != nil {
		return "", err
	}
	if response.status != http.StatusOK {
		return "", errorFromResponse(response.status, response.body)
	}
	helperPath := strings.TrimSpace(string(response.body))
	if helperPath == "" {
		return "", &Error{
			Code:    "invalidResponse",
			Message: "helper ping returned an empty executable path",
			Status:  response.status,
		}
	}
	return helperPath, nil
}

func (c *Client) Start(ctx context.Context, sessionID, address string) (StartResult, error) {
	if !validSessionID(sessionID) {
		return StartResult{}, invalidSessionError(sessionID)
	}
	if !validSocketAddress(address) {
		return StartResult{}, invalidAddressError(address)
	}
	response, err := c.roundTrip(ctx, http.MethodPost, "/start", startParams{
		Address:   address,
		SessionID: sessionID,
	})
	if err != nil {
		return StartResult{}, err
	}
	if response.status != http.StatusOK {
		return StartResult{}, errorFromResponse(response.status, response.body)
	}
	return decodeStartResponse(response, sessionID)
}

func (c *Client) Stop(ctx context.Context, sessionID string) (StopResult, error) {
	if !validSessionID(sessionID) {
		return StopResult{}, invalidSessionError(sessionID)
	}
	response, err := c.roundTrip(ctx, http.MethodPost, "/stop", stopParams{SessionID: sessionID})
	if err != nil {
		return StopResult{}, err
	}
	switch response.status {
	case http.StatusOK:
		return decodeStopResponse(response, sessionID)
	case http.StatusConflict:
		result, decodeErr := decodeStopResponse(response, sessionID)
		if decodeErr == nil {
			return result, &Error{
				Code:    result.Reason,
				Message: fmt.Sprintf("helper did not stop session %s: %s", sessionID, result.Reason),
				Status:  response.status,
			}
		}
	}
	return StopResult{}, errorFromResponse(response.status, response.body)
}

func (c *Client) Logs(ctx context.Context) (string, error) {
	response, err := c.roundTrip(ctx, http.MethodGet, "/logs", nil)
	if err != nil {
		return "", err
	}
	if response.status != http.StatusOK {
		return "", errorFromResponse(response.status, response.body)
	}
	return string(response.body), nil
}

func (c *Client) roundTrip(ctx context.Context, method, endpoint string, payload any) (rawResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return rawResponse{}, fmt.Errorf("helperclient: encode %s request: %w", endpoint, err)
		}
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, helperBaseURL+endpoint, body)
	if err != nil {
		return rawResponse{}, fmt.Errorf("helperclient: build %s request: %w", endpoint, err)
	}
	request.Header.Set("User-Agent", userAgent)
	if payload != nil {
		request.Header.Set("Content-Type", jsonContentType)
	}

	response, err := c.httpClient.Do(request)
	if err != nil {
		return rawResponse{}, fmt.Errorf("helperclient: %s %s: %w", method, endpoint, err)
	}
	data, err := readBoundedBody(response.Body)
	if err != nil {
		return rawResponse{}, err
	}
	if err := checkProtocol(response.StatusCode, response.Header); err != nil {
		return rawResponse{}, err
	}
	return rawResponse{
		status: response.StatusCode,
		body:   data,
	}, nil
}

func readBoundedBody(body io.ReadCloser) ([]byte, error) {
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(body, maxDrainRemainder))
		_ = body.Close()
	}()
	data, err := io.ReadAll(io.LimitReader(body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("helperclient: read response body: %w", err)
	}
	if len(data) > maxResponseBytes {
		return nil, fmt.Errorf("helperclient: response body exceeds %d bytes", maxResponseBytes)
	}
	return data, nil
}

func checkProtocol(status int, header http.Header) error {
	version := header.Get(protocolHeader)
	if version == "" || version == ProtocolVersion {
		return nil
	}
	return &Error{
		Code:    "protocolMismatch",
		Message: fmt.Sprintf("helper protocol %q does not match required protocol %q", version, ProtocolVersion),
		Status:  status,
	}
}

func decodeStartResponse(response rawResponse, sessionID string) (StartResult, error) {
	var result StartResult
	if err := json.Unmarshal(response.body, &result); err != nil {
		return StartResult{}, invalidResponseError(response.status, "start", err)
	}
	if result.SessionID != sessionID {
		return StartResult{}, &Error{
			Code:    "invalidResponse",
			Message: fmt.Sprintf("helper start response names session %q, want %q", result.SessionID, sessionID),
			Status:  response.status,
		}
	}
	if result.PID <= 0 {
		return StartResult{}, &Error{
			Code:    "invalidResponse",
			Message: fmt.Sprintf("helper start response has invalid pid %d", result.PID),
			Status:  response.status,
		}
	}
	return result, nil
}

func decodeStopResponse(response rawResponse, sessionID string) (StopResult, error) {
	var result StopResult
	if err := json.Unmarshal(response.body, &result); err != nil {
		return StopResult{}, invalidResponseError(response.status, "stop", err)
	}
	if result.SessionID != sessionID {
		return StopResult{}, &Error{
			Code:    "invalidResponse",
			Message: fmt.Sprintf("helper stop response names session %q, want %q", result.SessionID, sessionID),
			Status:  response.status,
		}
	}
	if result.Stopped && result.Reason != "" {
		return StopResult{}, &Error{
			Code:    "invalidResponse",
			Message: "helper stop response has a reason for a stopped core",
			Status:  response.status,
		}
	}
	if !result.Stopped && result.Reason == "" {
		return StopResult{}, &Error{
			Code:    "invalidResponse",
			Message: "helper stop response has no reason for a running core",
			Status:  response.status,
		}
	}
	return result, nil
}

func invalidResponseError(status int, operation string, cause error) *Error {
	return &Error{
		Code:    "invalidResponse",
		Message: fmt.Sprintf("helper returned an invalid %s response: %v", operation, cause),
		Status:  status,
	}
}

func errorFromResponse(status int, body []byte) *Error {
	var payload struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	decoded := len(body) > 0 && json.Unmarshal(body, &payload) == nil
	if decoded && payload.Code != "" {
		message := payload.Message
		if message == "" {
			message = http.StatusText(status)
		}
		return &Error{Code: payload.Code, Message: message, Status: status}
	}

	message := fmt.Sprintf("helper returned HTTP %d", status)
	if text := http.StatusText(status); text != "" {
		message += " " + text
	}
	if decoded && payload.Message != "" {
		message += ": " + payload.Message
	} else if snippet := responseSnippet(body); snippet != "" {
		message += ": " + snippet
	}
	return &Error{
		Code:    fmt.Sprintf("httpStatus%d", status),
		Message: message,
		Status:  status,
	}
}

func responseSnippet(body []byte) string {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return ""
	}
	truncated := len(trimmed) > maxSnippetBytes
	if truncated {
		trimmed = trimmed[:maxSnippetBytes]
	}
	snippet := strconv.Quote(string(trimmed))
	if truncated {
		snippet += "..."
	}
	return snippet
}

func validSessionID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for i := 0; i < len(id); i++ {
		char := id[i]
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}

func validSocketAddress(address string) bool {
	if address == "" || address == "/" || !path.IsAbs(address) {
		return false
	}
	if strings.ContainsRune(address, 0) {
		return false
	}
	return path.Clean(address) == address
}

func invalidSessionError(id string) *Error {
	return &Error{
		Code:    "invalidSessionId",
		Message: fmt.Sprintf("core session ID %q must be 32 lowercase hexadecimal characters", id),
	}
}

func invalidAddressError(address string) *Error {
	return &Error{
		Code:    "invalidAddress",
		Message: fmt.Sprintf("core address %q must be an absolute Unix socket path", address),
	}
}
