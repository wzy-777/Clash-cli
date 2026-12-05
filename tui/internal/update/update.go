package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultRepository = "chen08209/FlClash"
	downloadTimeout   = 10 * time.Minute
	maxReleaseBytes   = 4 << 20
	maxChecksumBytes  = 4 << 20
	maxDownloadBytes  = 512 << 20
)

type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

type Release struct {
	TagName string  `json:"tag_name"`
	Name    string  `json:"name"`
	HTMLURL string  `json:"html_url"`
	Body    string  `json:"body"`
	Assets  []Asset `json:"assets"`
}

type Client struct {
	HTTP       *http.Client
	Repository string
	APIURL     string
	ReleaseURL string
	UserAgent  string
}

func (c Client) withDefaults() Client {
	if c.HTTP == nil {
		c.HTTP = &http.Client{Timeout: 30 * time.Second}
	}
	if c.Repository == "" {
		c.Repository = DefaultRepository
	}
	if c.APIURL == "" {
		c.APIURL = "https://api.github.com/repos/" + c.Repository + "/releases/latest"
	}
	if c.ReleaseURL == "" {
		c.ReleaseURL = "https://github.com/" + c.Repository + "/releases/latest"
	}
	if c.UserAgent == "" {
		c.UserAgent = "flclash-tui"
	}
	return c
}

func (c Client) Latest(ctx context.Context) (*Release, error) {
	c = c.withDefaults()
	release, apiErr := c.latestFromAPI(ctx)
	if apiErr == nil {
		return release, nil
	}
	release, fallbackErr := c.latestFromRedirect(ctx)
	if fallbackErr != nil {
		return nil, fmt.Errorf("release API: %v; release page: %w", apiErr, fallbackErr)
	}
	return release, nil
}

func (c Client) latestFromAPI(ctx context.Context) (*Release, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.APIURL, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", c.UserAgent)
	response, err := c.HTTP.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxReleaseBytes))
		return nil, fmt.Errorf("GitHub answered %s", response.Status)
	}
	var release Release
	if err := json.NewDecoder(io.LimitReader(response.Body, maxReleaseBytes)).Decode(&release); err != nil {
		return nil, err
	}
	if strings.TrimSpace(release.TagName) == "" {
		return nil, errors.New("release has no tag")
	}
	return &release, nil
}

func (c Client) latestFromRedirect(ctx context.Context) (*Release, error) {
	client := *c.HTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.ReleaseURL, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", c.UserAgent)
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxReleaseBytes))
	location := response.Header.Get("Location")
	parsed, err := url.Parse(location)
	if err != nil {
		return nil, fmt.Errorf("release page returned no usable redirect: %w", err)
	}
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	for index, segment := range segments {
		if segment == "tag" && index+1 < len(segments) {
			return &Release{TagName: segments[index+1], HTMLURL: c.ReleaseURL}, nil
		}
	}
	return nil, fmt.Errorf("release page redirected to %q without a tag", location)
}

func (c Client) AssetURL(release *Release, name string) string {
	for _, asset := range release.Assets {
		if asset.Name == name && asset.URL != "" {
			return asset.URL
		}
	}
	c = c.withDefaults()
	tag := strings.TrimSpace(release.TagName)
	if tag == "" {
		return ""
	}
	return "https://github.com/" + c.Repository + "/releases/download/" + url.PathEscape(tag) + "/" + url.PathEscape(name)
}

var checksumLine = regexp.MustCompile(`^([0-9a-fA-F]{64}) [ *](?:\./)?(.+)$`)

func ParseChecksum(sums []byte, name string) (string, bool) {
	wanted := path.Base(strings.ReplaceAll(name, `\`, "/"))
	for _, line := range strings.Split(string(sums), "\n") {
		match := checksumLine.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			continue
		}
		found := path.Base(strings.ReplaceAll(match[2], `\`, "/"))
		if found == wanted {
			return strings.ToLower(match[1]), true
		}
	}
	return "", false
}

func (c Client) Checksum(ctx context.Context, release *Release, assetName string) (string, error) {
	for _, candidate := range []string{assetName + ".sha256", "SHA256SUMS"} {
		address := c.AssetURL(release, candidate)
		if address == "" {
			continue
		}
		data, err := c.fetch(ctx, address, maxChecksumBytes)
		if err != nil {
			continue
		}
		if checksum, ok := ParseChecksum(data, assetName); ok {
			return checksum, nil
		}
	}
	return "", fmt.Errorf("no published SHA-256 checksum for %s", assetName)
}

func (c Client) fetch(ctx context.Context, address string, limit int64) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", c.withDefaults().UserAgent)
	response, err := c.withDefaults().HTTP.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", address, response.Status)
	}
	return io.ReadAll(io.LimitReader(response.Body, limit+1))
}

func (c Client) Download(ctx context.Context, release *Release, assetName, destination string) (string, error) {
	c = c.withDefaults()
	if strings.TrimSpace(assetName) == "" || filepath.Base(assetName) != assetName {
		return "", fmt.Errorf("invalid release asset %q", assetName)
	}
	address := c.AssetURL(release, assetName)
	if address == "" {
		return "", errors.New("release has no assets")
	}
	if destination == "" {
		destination = assetName
	}
	if info, err := os.Stat(destination); err == nil && info.IsDir() {
		destination = filepath.Join(destination, assetName)
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("User-Agent", c.UserAgent)
	response, err := c.HTTP.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download %s: %s", address, response.Status)
	}
	temp, err := os.CreateTemp(filepath.Dir(destination), ".flclash-download-*")
	if err != nil {
		return "", err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return "", err
	}
	if _, err := io.Copy(temp, io.LimitReader(response.Body, maxDownloadBytes+1)); err != nil {
		_ = temp.Close()
		return "", err
	}
	if err := temp.Close(); err != nil {
		return "", err
	}
	if info, err := os.Stat(tempName); err == nil && info.Size() > maxDownloadBytes {
		return "", errors.New("release asset is larger than the download limit")
	}
	if err := os.Rename(tempName, destination); err != nil {
		return "", err
	}
	return destination, nil
}

func FileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func VerifySHA256(path, expected string) error {
	expected = strings.ToLower(strings.TrimSpace(expected))
	if len(expected) != 64 {
		return errors.New("checksum is not 64 hexadecimal characters")
	}
	actual, err := FileSHA256(path)
	if err != nil {
		return err
	}
	if actual != expected {
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s", filepath.Base(path), actual, expected)
	}
	return nil
}

type version struct {
	numbers []int
	pre     string
	valid   bool
}

func parseVersion(text string) version {
	text = strings.TrimSpace(text)
	text = strings.TrimPrefix(strings.TrimPrefix(text, "v"), "V")
	if index := strings.IndexByte(text, '+'); index >= 0 {
		text = text[:index]
	}
	pre := ""
	if index := strings.IndexByte(text, '-'); index >= 0 {
		pre = text[index+1:]
		text = text[:index]
	}
	parts := strings.Split(text, ".")
	numbers := make([]int, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			return version{}
		}
		number, err := strconv.Atoi(part)
		if err != nil {
			return version{}
		}
		numbers = append(numbers, number)
	}
	return version{numbers: numbers, pre: pre, valid: true}
}

func CompareVersions(left, right string) int {
	first := parseVersion(left)
	second := parseVersion(right)
	if !first.valid || !second.valid {
		return strings.Compare(strings.TrimSpace(left), strings.TrimSpace(right))
	}
	for index := 0; index < len(first.numbers) || index < len(second.numbers); index++ {
		firstNumber := 0
		if index < len(first.numbers) {
			firstNumber = first.numbers[index]
		}
		secondNumber := 0
		if index < len(second.numbers) {
			secondNumber = second.numbers[index]
		}
		if firstNumber != secondNumber {
			if firstNumber < secondNumber {
				return -1
			}
			return 1
		}
	}
	return comparePrerelease(first.pre, second.pre)
}

func comparePrerelease(left, right string) int {
	if left == right {
		return 0
	}
	if left == "" {
		return 1
	}
	if right == "" {
		return -1
	}
	leftParts := strings.Split(left, ".")
	rightParts := strings.Split(right, ".")
	for index := 0; index < len(leftParts) || index < len(rightParts); index++ {
		if index >= len(leftParts) {
			return -1
		}
		if index >= len(rightParts) {
			return 1
		}
		leftNumber, leftErr := strconv.Atoi(leftParts[index])
		rightNumber, rightErr := strconv.Atoi(rightParts[index])
		switch {
		case leftErr == nil && rightErr == nil:
			if leftNumber != rightNumber {
				if leftNumber < rightNumber {
					return -1
				}
				return 1
			}
		case leftErr == nil:
			return -1
		case rightErr == nil:
			return 1
		default:
			if compared := strings.Compare(leftParts[index], rightParts[index]); compared != 0 {
				return compared
			}
		}
	}
	return 0
}

func HasUpdate(current, latest string) bool {
	return CompareVersions(latest, current) > 0
}

func AssetCandidates(goos, goarch, tag string) []string {
	tagVersion := strings.TrimPrefix(strings.TrimSpace(tag), "v")
	candidates := []string{
		fmt.Sprintf("flclash-tui-%s-%s-%s.tar.gz", tagVersion, goos, goarch),
	}
	if goos == "linux" {
		candidates = append(candidates, fmt.Sprintf("flclash-tui_%s_%s.deb", tagVersion, goarch))
	}
	candidates = append(candidates, fmt.Sprintf("flclash-tui-%s-%s", goos, goarch))
	return candidates
}

func SelectAsset(release *Release, goos, goarch string) (Asset, bool) {
	candidates := AssetCandidates(goos, goarch, release.TagName)
	for _, candidate := range candidates {
		for _, asset := range release.Assets {
			if strings.EqualFold(asset.Name, candidate) {
				return asset, true
			}
		}
	}
	return Asset{}, false
}

func DefaultAssetName(release *Release, goos, goarch string) string {
	candidates := AssetCandidates(goos, goarch, release.TagName)
	if asset, ok := SelectAsset(release, goos, goarch); ok {
		return asset.Name
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return ""
}

func Instructions(assetName, tag string) string {
	version := strings.TrimPrefix(strings.TrimSpace(tag), "v")
	var builder strings.Builder
	builder.WriteString("install options:\n")
	if strings.HasSuffix(assetName, ".deb") {
		fmt.Fprintf(&builder, "  Debian/Ubuntu: sudo apt install ./flclash-tui_%s_<arch>.deb\n", version)
	}
	switch {
	case strings.HasSuffix(assetName, ".tar.gz"):
		fmt.Fprintf(&builder, "  Linux tarball: tar -xzf %s && sudo install -m 0755 flclash-tui-%s-linux-*/flclash-tui /usr/local/bin/\n", assetName, version)
	case strings.Contains(assetName, "darwin"):
		fmt.Fprintf(&builder, "  macOS: install -m 0755 %s /usr/local/bin/flclash-tui\n", assetName)
	case assetName != "":
		fmt.Fprintf(&builder, "  Binary: sudo install -m 0755 %s /usr/local/bin/flclash-tui\n", assetName)
	}
	builder.WriteString("  From source: git clone https://github.com/" + DefaultRepository + " && make -C tui install\n")
	return builder.String()
}

func (c Client) DownloadWithChecksum(
	ctx context.Context,
	release *Release,
	assetName, destination string,
	verify bool,
) (string, error) {
	checksum := ""
	if verify {
		var err error
		checksum, err = c.Checksum(ctx, release, assetName)
		if err != nil {
			return "", err
		}
	}
	path, err := c.Download(ctx, release, assetName, destination)
	if err != nil {
		return "", err
	}
	if checksum != "" {
		if err := VerifySHA256(path, checksum); err != nil {
			_ = os.Remove(path)
			return "", err
		}
	}
	return path, nil
}
