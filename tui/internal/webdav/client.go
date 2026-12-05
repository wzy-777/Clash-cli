// Package webdav implements the WebDAV subset used by backup transfer:
// OPTIONS, MKCOL, PUT and GET with Basic or Digest authentication.
//
// Requests carry Basic credentials preemptively. A 401 carrying a Digest
// challenge is answered once with an RFC 7616 Digest header (MD5, MD5-sess,
// SHA-256 and SHA-256-sess over qop=auth, or the RFC 2069 legacy response when
// no qop is offered), and a stale challenge earns one final attempt. Servers
// offering only auth-int are rejected with ErrDigestUnsupported. Callers should
// pass a context deadline: a supplied *http.Client keeps its own timeout,
// otherwise the client defaults to DefaultTimeout.
package webdav

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	DefaultTimeout          = 30 * time.Second
	DefaultMaxResponseBytes = 256 << 20
	maxRedirects            = 5
	maxDigestRetries        = 2
	maxAuthChallengeBytes   = 8 << 10
	methodMkcol             = "MKCOL"
)

var (
	ErrUnsafePath        = errors.New("webdav: unsafe path")
	ErrTooManyRedirects  = errors.New("webdav: too many redirects")
	ErrResponseTooLarge  = errors.New("webdav: response too large")
	ErrDigestUnsupported = errors.New("webdav: unsupported digest authentication")
)

type StatusError struct {
	Method     string
	Path       string
	StatusCode int
	Status     string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("webdav %s %s failed: %s", e.Method, displayPath(e.Path), e.Status)
}

type Client struct {
	base       *url.URL
	username   string
	password   string
	httpClient *http.Client

	// MaxResponseBytes bounds Get response bodies; zero uses DefaultMaxResponseBytes.
	MaxResponseBytes int64
}

// New returns a client for the WebDAV collection at baseURL. Redirects are
// followed here so the request method survives 301/302/303; httpClient's
// CheckRedirect is replaced for that reason.
func New(baseURL, username, password string, httpClient *http.Client) (*Client, error) {
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return nil, fmt.Errorf("webdav: parse base URL: %w", err)
	}
	base.Scheme = strings.ToLower(base.Scheme)
	if (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return nil, fmt.Errorf("webdav: base URL must be http(s) with a host: %q", baseURL)
	}
	if base.User != nil {
		return nil, errors.New("webdav: base URL must not contain user info")
	}
	if base.RawQuery != "" || base.Fragment != "" {
		return nil, errors.New("webdav: base URL must not contain a query or fragment")
	}
	if base.Path == "" {
		base.Path = "/"
	} else if !strings.HasSuffix(base.Path, "/") {
		base.Path += "/"
	}
	base.RawPath = ""

	if httpClient == nil {
		httpClient = &http.Client{Timeout: DefaultTimeout}
	}
	redirectClient := *httpClient
	redirectClient.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &Client{
		base:             base,
		username:         username,
		password:         password,
		httpClient:       &redirectClient,
		MaxResponseBytes: DefaultMaxResponseBytes,
	}, nil
}

func (c *Client) Options(ctx context.Context, path string) error {
	response, err := c.send(ctx, http.MethodOptions, path, nil, true,
		http.StatusOK, http.StatusNoContent)
	if err != nil {
		return err
	}
	closeResponseBody(response.Body)
	return nil
}

func (c *Client) Mkcol(ctx context.Context, path string) error {
	response, err := c.send(ctx, methodMkcol, path, nil, true,
		http.StatusOK, http.StatusCreated, http.StatusNoContent, http.StatusMethodNotAllowed)
	if err != nil {
		return err
	}
	closeResponseBody(response.Body)
	return nil
}

func (c *Client) Put(ctx context.Context, path string, data []byte) error {
	response, err := c.send(ctx, http.MethodPut, path, data, false,
		http.StatusOK, http.StatusCreated, http.StatusNoContent)
	if err != nil {
		return err
	}
	closeResponseBody(response.Body)
	return nil
}

func (c *Client) Get(ctx context.Context, path string) ([]byte, error) {
	response, err := c.send(ctx, http.MethodGet, path, nil, false, http.StatusOK)
	if err != nil {
		return nil, err
	}
	defer closeResponseBody(response.Body)

	limit := c.MaxResponseBytes
	if limit <= 0 {
		limit = DefaultMaxResponseBytes
	}
	if response.ContentLength > limit {
		return nil, fmt.Errorf("%w: %d bytes", ErrResponseTooLarge, response.ContentLength)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("webdav: read GET %s: %w", displayPath(path), err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: more than %d bytes", ErrResponseTooLarge, limit)
	}
	return data, nil
}

func (c *Client) send(ctx context.Context, method, path string, body []byte, collection bool, accept ...int) (*http.Response, error) {
	target, err := c.resolve(path, collection)
	if err != nil {
		return nil, err
	}
	origin := originKey(target)
	for redirects := 0; ; redirects++ {
		response, err := c.do(ctx, method, path, target, body, origin)
		if err != nil {
			return nil, err
		}

		location := response.Header.Get("Location")
		if !isRedirect(response.StatusCode) || location == "" {
			if statusIn(response.StatusCode, accept...) {
				return response, nil
			}
			statusErr := &StatusError{
				Method:     method,
				Path:       path,
				StatusCode: response.StatusCode,
				Status:     response.Status,
			}
			closeResponseBody(response.Body)
			return nil, statusErr
		}
		if redirects >= maxRedirects {
			closeResponseBody(response.Body)
			return nil, fmt.Errorf("%w: %s %s", ErrTooManyRedirects, method, displayPath(path))
		}
		reference, err := url.Parse(location)
		closeResponseBody(response.Body)
		if err != nil {
			return nil, fmt.Errorf("webdav: invalid redirect location %q: %w", location, err)
		}
		next := target.ResolveReference(reference)
		next.Scheme = strings.ToLower(next.Scheme)
		if (next.Scheme != "http" && next.Scheme != "https") || next.Host == "" {
			return nil, fmt.Errorf("webdav: unsupported redirect target %q", next.String())
		}
		target = next
	}
}

func (c *Client) do(ctx context.Context, method, path string, target *url.URL, body []byte, origin string) (*http.Response, error) {
	authorized := (c.username != "" || c.password != "") && originKey(target) == origin
	var challenge *digestChallenge
	retries := 0
	for {
		request, err := newRequest(ctx, method, target, body)
		if err != nil {
			return nil, err
		}
		if authorized {
			if challenge == nil {
				request.SetBasicAuth(c.username, c.password)
			} else {
				authorization, err := c.digestAuthorization(*challenge, method, request.URL.RequestURI())
				if err != nil {
					return nil, err
				}
				request.Header.Set("Authorization", authorization)
			}
		}
		response, err := c.httpClient.Do(request)
		if err != nil {
			return nil, fmt.Errorf("webdav %s %s: %w", method, displayPath(path), err)
		}
		if !authorized || response.StatusCode != http.StatusUnauthorized || retries >= maxDigestRetries {
			return response, nil
		}
		next, ok := findDigestChallenge(response.Header.Values("WWW-Authenticate"))
		if !ok || (challenge != nil && !next.stale) {
			return response, nil
		}
		if err := validateDigestChallenge(next); err != nil {
			closeResponseBody(response.Body)
			return nil, err
		}
		closeResponseBody(response.Body)
		challenge = &next
		retries++
	}
}

type digestChallenge struct {
	realm        string
	nonce        string
	opaque       string
	algorithm    string
	qop          string
	stale        bool
	userhash     bool
	hasAlgorithm bool
}

type authChallengeParser struct {
	input string
	pos   int
}

func findDigestChallenge(headers []string) (digestChallenge, bool) {
	for _, header := range headers {
		if len(header) > maxAuthChallengeBytes {
			continue
		}
		if challenge, ok := parseDigestChallenge(header); ok {
			return challenge, true
		}
	}
	return digestChallenge{}, false
}

func parseDigestChallenge(header string) (digestChallenge, bool) {
	parser := &authChallengeParser{input: header}
	for parser.pos < len(header) {
		parser.skipSpace()
		if parser.pos < len(header) && header[parser.pos] == ',' {
			parser.pos++
			continue
		}
		if parser.pos >= len(header) {
			break
		}
		scheme, ok := parser.token()
		if !ok {
			return digestChallenge{}, false
		}
		params, ok := parser.params()
		if !ok {
			return digestChallenge{}, false
		}
		if !strings.EqualFold(scheme, "digest") {
			continue
		}
		challenge := digestChallenge{
			realm:     params["realm"],
			nonce:     params["nonce"],
			opaque:    params["opaque"],
			algorithm: params["algorithm"],
			qop:       params["qop"],
			stale:     strings.EqualFold(params["stale"], "true"),
			userhash:  strings.EqualFold(params["userhash"], "true"),
		}
		_, challenge.hasAlgorithm = params["algorithm"]
		if challenge.nonce == "" {
			return digestChallenge{}, false
		}
		return challenge, true
	}
	return digestChallenge{}, false
}

func (p *authChallengeParser) skipSpace() {
	for p.pos < len(p.input) && (p.input[p.pos] == ' ' || p.input[p.pos] == '\t') {
		p.pos++
	}
}

func (p *authChallengeParser) token() (string, bool) {
	start := p.pos
	for p.pos < len(p.input) && isTokenChar(p.input[p.pos]) {
		p.pos++
	}
	return p.input[start:p.pos], p.pos > start
}

func (p *authChallengeParser) params() (map[string]string, bool) {
	params := make(map[string]string)
	for {
		p.skipSpace()
		if p.pos >= len(p.input) {
			return params, true
		}
		if p.input[p.pos] == ',' {
			p.pos++
			continue
		}
		start := p.pos
		name, ok := p.token()
		if !ok {
			return nil, false
		}
		p.skipSpace()
		if p.pos >= len(p.input) || p.input[p.pos] != '=' {
			p.pos = start
			return params, true
		}
		p.pos++
		p.skipSpace()
		value, ok := p.value()
		if !ok {
			return nil, false
		}
		params[strings.ToLower(name)] = value
	}
}

func (p *authChallengeParser) value() (string, bool) {
	if p.pos < len(p.input) && p.input[p.pos] == '"' {
		p.pos++
		var value strings.Builder
		for p.pos < len(p.input) {
			character := p.input[p.pos]
			p.pos++
			switch character {
			case '\\':
				if p.pos >= len(p.input) {
					return "", false
				}
				value.WriteByte(p.input[p.pos])
				p.pos++
			case '"':
				return value.String(), true
			default:
				value.WriteByte(character)
			}
		}
		return "", false
	}
	start := p.pos
	for p.pos < len(p.input) && isTokenChar(p.input[p.pos]) {
		p.pos++
	}
	if p.pos == start {
		return "", false
	}
	return p.input[start:p.pos], true
}

func isTokenChar(character byte) bool {
	switch character {
	case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
		return true
	}
	return character >= '0' && character <= '9' ||
		character >= 'a' && character <= 'z' ||
		character >= 'A' && character <= 'Z'
}

func validateDigestChallenge(challenge digestChallenge) error {
	if _, _, _, err := digestAlgorithm(challenge.algorithm); err != nil {
		return err
	}
	_, err := selectDigestQop(challenge.qop)
	return err
}

func digestAlgorithm(name string) (func() hash.Hash, bool, string, error) {
	switch strings.ToUpper(strings.TrimSpace(name)) {
	case "", "MD5":
		return md5.New, false, "MD5", nil
	case "MD5-SESS":
		return md5.New, true, "MD5-sess", nil
	case "SHA-256":
		return sha256.New, false, "SHA-256", nil
	case "SHA-256-SESS":
		return sha256.New, true, "SHA-256-sess", nil
	default:
		return nil, false, "", fmt.Errorf("%w: algorithm %q", ErrDigestUnsupported, name)
	}
}

func selectDigestQop(offered string) (string, error) {
	if strings.TrimSpace(offered) == "" {
		return "", nil
	}
	for _, candidate := range strings.Split(offered, ",") {
		if strings.EqualFold(strings.TrimSpace(candidate), "auth") {
			return "auth", nil
		}
	}
	return "", fmt.Errorf("%w: qop %q", ErrDigestUnsupported, offered)
}

func (c *Client) digestAuthorization(challenge digestChallenge, method, uri string) (string, error) {
	newHash, session, algorithm, err := digestAlgorithm(challenge.algorithm)
	if err != nil {
		return "", err
	}
	qop, err := selectDigestQop(challenge.qop)
	if err != nil {
		return "", err
	}
	cnonce, err := randomCNonce()
	if err != nil {
		return "", fmt.Errorf("webdav: generate digest cnonce: %w", err)
	}
	const nonceCount = "00000001"
	ha1 := digestHex(newHash, c.username+":"+challenge.realm+":"+c.password)
	if session {
		ha1 = digestHex(newHash, ha1+":"+challenge.nonce+":"+cnonce)
	}
	ha2 := digestHex(newHash, method+":"+uri)
	var response string
	if qop != "" {
		response = digestHex(newHash, ha1+":"+challenge.nonce+":"+nonceCount+":"+cnonce+":"+qop+":"+ha2)
	} else {
		response = digestHex(newHash, ha1+":"+challenge.nonce+":"+ha2)
	}
	username := c.username
	if challenge.userhash {
		username = digestHex(newHash, c.username+":"+challenge.realm)
	}

	var header strings.Builder
	header.WriteString("Digest ")
	fmt.Fprintf(&header, "username=%s, realm=%s, nonce=%s, uri=%s, response=%s",
		quoteDigestValue(username), quoteDigestValue(challenge.realm), quoteDigestValue(challenge.nonce),
		quoteDigestValue(uri), quoteDigestValue(response))
	if challenge.hasAlgorithm {
		fmt.Fprintf(&header, ", algorithm=%s", algorithm)
	}
	if qop != "" {
		fmt.Fprintf(&header, ", qop=%s, nc=%s, cnonce=%s", qop, nonceCount, quoteDigestValue(cnonce))
	} else if session {
		fmt.Fprintf(&header, ", cnonce=%s", quoteDigestValue(cnonce))
	}
	if challenge.opaque != "" {
		fmt.Fprintf(&header, ", opaque=%s", quoteDigestValue(challenge.opaque))
	}
	if challenge.userhash {
		header.WriteString(", userhash=true")
	}
	return header.String(), nil
}

func randomCNonce() (string, error) {
	var buffer [16]byte
	if _, err := rand.Read(buffer[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buffer[:]), nil
}

func digestHex(newHash func() hash.Hash, value string) string {
	digest := newHash()
	_, _ = io.WriteString(digest, value)
	return hex.EncodeToString(digest.Sum(nil))
}

func quoteDigestValue(value string) string {
	var quoted strings.Builder
	quoted.WriteByte('"')
	for i := 0; i < len(value); i++ {
		if value[i] == '"' || value[i] == '\\' {
			quoted.WriteByte('\\')
		}
		quoted.WriteByte(value[i])
	}
	quoted.WriteByte('"')
	return quoted.String()
}

func closeResponseBody(body io.ReadCloser) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, 64<<10))
	_ = body.Close()
}

func newRequest(ctx context.Context, method string, target *url.URL, body []byte) (*http.Request, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, target.String(), reader)
	if err != nil {
		return nil, fmt.Errorf("webdav: build %s request: %w", method, err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/octet-stream")
	}
	return request, nil
}

func (c *Client) resolve(path string, collection bool) (*url.URL, error) {
	if path != "" {
		if strings.HasPrefix(path, "/") || strings.ContainsAny(path, "\\?#") {
			return nil, unsafePath(path)
		}
		path = strings.TrimSuffix(path, "/")
	}
	var segments []string
	if path != "" {
		for _, raw := range strings.Split(path, "/") {
			segment, err := url.PathUnescape(raw)
			if err != nil || unsafeSegment(segment) {
				return nil, unsafePath(path)
			}
			segments = append(segments, segment)
		}
	}
	target := *c.base
	target.Path = c.base.Path + strings.Join(segments, "/")
	if collection && !strings.HasSuffix(target.Path, "/") {
		target.Path += "/"
	}
	target.RawPath = ""
	return &target, nil
}

func unsafePath(path string) error {
	return fmt.Errorf("%w: %q", ErrUnsafePath, path)
}

func unsafeSegment(segment string) bool {
	if segment == "" || segment == "." || segment == ".." || strings.ContainsAny(segment, "/\\") {
		return true
	}
	for _, r := range segment {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func displayPath(path string) string {
	if path == "" {
		return "/"
	}
	return path
}

func originKey(target *url.URL) string {
	port := target.Port()
	if port == "" {
		switch strings.ToLower(target.Scheme) {
		case "https":
			port = "443"
		default:
			port = "80"
		}
	}
	return strings.ToLower(target.Scheme) + "://" + strings.ToLower(target.Hostname()) + ":" + port
}

func isRedirect(status int) bool {
	switch status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	default:
		return false
	}
}

func statusIn(status int, allowed ...int) bool {
	for _, candidate := range allowed {
		if status == candidate {
			return true
		}
	}
	return false
}
