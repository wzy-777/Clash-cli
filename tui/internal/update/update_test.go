package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		left, right string
		want        int
	}{
		{"1.2.3", "1.2.3", 0},
		{"v1.2.3", "1.2.3", 0},
		{"1.2", "1.2.0", 0},
		{"1.10.0", "1.9.9", 1},
		{"2.0.0", "10.0.0", -1},
		{"1.2.3-beta.1", "1.2.3", -1},
		{"1.2.3", "1.2.3-beta.1", 1},
		{"1.2.3-beta.2", "1.2.3-beta.10", -1},
		{"1.2.3-beta", "1.2.3-beta.1", -1},
		{"1.2.3+build.5", "1.2.3", 0},
		{"0.1.0", "0.1.0-rc.1", 1},
		{"not-a-version", "not-a-version", 0},
	}
	for _, test := range cases {
		if got := CompareVersions(test.left, test.right); got != test.want {
			t.Fatalf("CompareVersions(%q, %q) = %d, want %d", test.left, test.right, got, test.want)
		}
	}
	if !HasUpdate("0.1.0", "v0.2.0") {
		t.Fatal("0.2.0 should be newer than 0.1.0")
	}
	if HasUpdate("0.2.0", "v0.2.0") {
		t.Fatal("equal versions report an update")
	}
}

func TestParseChecksum(t *testing.T) {
	sums := strings.Join([]string{
		"0000000000000000000000000000000000000000000000000000000000000000  other.tar.gz",
		"ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789 *dist/flclash-tui-0.2.0-linux-amd64.tar.gz",
	}, "\n")
	got, ok := ParseChecksum([]byte(sums), "flclash-tui-0.2.0-linux-amd64.tar.gz")
	if !ok {
		t.Fatal("checksum was not parsed")
	}
	if got != "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789" {
		t.Fatalf("checksum = %q", got)
	}
	if _, ok := ParseChecksum([]byte(sums), "missing.tar.gz"); ok {
		t.Fatal("missing checksum was accepted")
	}
}

func TestLatestFallsBackToReleaseRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/api":
			http.Error(writer, "rate limited", http.StatusForbidden)
		case "/releases/latest":
			http.Redirect(writer, request, serverURL(request)+"/chen08209/FlClash/releases/tag/v0.3.0", http.StatusFound)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	client := Client{
		APIURL:     server.URL + "/api",
		ReleaseURL: server.URL + "/releases/latest",
	}
	release, err := client.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if release.TagName != "v0.3.0" {
		t.Fatalf("tag = %q", release.TagName)
	}
}

func serverURL(request *http.Request) string {
	return "http://" + request.Host
}

func TestLatestFromAPIAndAssetSelection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte(`{
			"tag_name": "v0.2.0",
			"html_url": "https://github.com/chen08209/FlClash/releases/tag/v0.2.0",
			"assets": [
				{"name": "flclash-tui-0.2.0-linux-amd64.tar.gz", "browser_download_url": "https://example.test/tar"},
				{"name": "flclash-tui-0.2.0-linux-amd64.tar.gz.sha256", "browser_download_url": "https://example.test/tar.sha256"}
			]
		}`))
	}))
	defer server.Close()
	client := Client{APIURL: server.URL}
	release, err := client.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	asset, ok := SelectAsset(release, "linux", "amd64")
	if !ok || asset.Name != "flclash-tui-0.2.0-linux-amd64.tar.gz" {
		t.Fatalf("asset = %+v, ok = %v", asset, ok)
	}
	if DefaultAssetName(release, "darwin", "arm64") != "flclash-tui-0.2.0-darwin-arm64.tar.gz" {
		t.Fatalf("fallback asset = %q", DefaultAssetName(release, "darwin", "arm64"))
	}
	if got := AssetCandidates("linux", "amd64", "v0.2.0"); got[0] != "flclash-tui-0.2.0-linux-amd64.tar.gz" ||
		got[1] != "flclash-tui_0.2.0_amd64.deb" {
		t.Fatalf("candidates = %v", got)
	}
}

func TestDownloadVerifiesChecksum(t *testing.T) {
	payload := []byte("release payload")
	sum := sha256.Sum256(payload)
	checksum := hex.EncodeToString(sum[:])
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/asset":
			_, _ = writer.Write(payload)
		case "/asset.sha256":
			_, _ = writer.Write([]byte(checksum + "  flclash-tui-0.2.0-linux-amd64.tar.gz\n"))
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	release := &Release{
		TagName: "v0.2.0",
		Assets: []Asset{
			{Name: "flclash-tui-0.2.0-linux-amd64.tar.gz", URL: server.URL + "/asset"},
			{Name: "flclash-tui-0.2.0-linux-amd64.tar.gz.sha256", URL: server.URL + "/asset.sha256"},
		},
	}
	destination := filepath.Join(t.TempDir(), "asset.tar.gz")
	client := Client{Repository: "chen08209/FlClash"}
	path, err := client.DownloadWithChecksum(
		context.Background(),
		release,
		"flclash-tui-0.2.0-linux-amd64.tar.gz",
		destination,
		true,
	)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(payload) {
		t.Fatalf("downloaded %q", data)
	}

	release.Assets[1].URL = server.URL + "/bad.sha256"
	server.Config.Handler = http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/asset" {
			_, _ = writer.Write(payload)
			return
		}
		_, _ = writer.Write([]byte(strings.Repeat("0", 64) + "  flclash-tui-0.2.0-linux-amd64.tar.gz\n"))
	})
	if _, err := client.DownloadWithChecksum(
		context.Background(),
		release,
		"flclash-tui-0.2.0-linux-amd64.tar.gz",
		destination,
		true,
	); err == nil {
		t.Fatal("mismatched checksum was accepted")
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatalf("mismatched download survived: %v", err)
	}
}

func TestInstructionsMatchTheAsset(t *testing.T) {
	tarball := Instructions("flclash-tui-0.2.0-linux-amd64.tar.gz", "v0.2.0")
	if !strings.Contains(tarball, "tar -xzf") || strings.Contains(tarball, "apt install") {
		t.Fatalf("tarball instructions = %q", tarball)
	}
	deb := Instructions("flclash-tui_0.2.0_amd64.deb", "v0.2.0")
	if !strings.Contains(deb, "apt install") {
		t.Fatalf("deb instructions = %q", deb)
	}
	binary := Instructions("flclash-tui-darwin-arm64", "v0.2.0")
	if !strings.Contains(binary, "/usr/local/bin/flclash-tui") {
		t.Fatalf("binary instructions = %q", binary)
	}
}

func TestChecksumMissing(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	release := &Release{TagName: "v0.2.0", Assets: []Asset{
		{Name: "flclash-tui-linux-amd64.sha256", URL: server.URL + "/missing-sha"},
		{Name: "SHA256SUMS", URL: server.URL + "/missing-sums"},
	}}
	client := Client{Repository: "chen08209/FlClash"}
	if _, err := client.Checksum(context.Background(), release, "flclash-tui-linux-amd64"); err == nil ||
		!strings.Contains(err.Error(), "no published SHA-256") {
		t.Fatalf("missing checksum error = %v", err)
	}
}
