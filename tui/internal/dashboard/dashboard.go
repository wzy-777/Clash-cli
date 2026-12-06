// Package dashboard installs and locates the optional web dashboard served by
// the Core under /ui. Only the app owns this directory; profiles cannot point
// the controller at arbitrary files.
package dashboard

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	// DefaultURL matches the archive mihomo uses for external-ui.
	DefaultURL = "https://github.com/MetaCubeX/metacubexd/archive/refs/heads/gh-pages.zip"

	dirName         = "ui"
	disabledDirName = "ui-off"
	placeholderName = ".clash-cli-placeholder"

	downloadTimeout  = 2 * time.Minute
	maxDownloadBytes = 64 << 20
	maxExtractBytes  = 256 << 20
	maxEntryBytes    = 64 << 20
	maxEntries       = 8192
)

const notInstalledPage = `<!doctype html>
<html><head><meta charset="utf-8"><title>Clash CLI dashboard</title></head>
<body style="font-family:sans-serif;max-width:40rem;margin:4rem auto;padding:0 1rem">
<h1>Dashboard not installed</h1>
<p>Run <code>clash-cli dashboard install</code> to install the web dashboard.</p>
</body></html>
`

const disabledPage = `<!doctype html>
<html><head><meta charset="utf-8"><title>Clash CLI dashboard</title></head>
<body style="font-family:sans-serif;max-width:40rem;margin:4rem auto;padding:0 1rem">
<h1>Dashboard disabled</h1>
<p>Enable it with <code>clash-cli settings set external-ui true</code>,
or install it with <code>clash-cli dashboard install</code>.</p>
</body></html>
`

// Dir returns the directory the Core serves when the dashboard is enabled.
func Dir(dataDir string) string {
	return filepath.Join(absDir(dataDir), dirName)
}

// DisabledDir returns an empty placeholder directory used while the dashboard
// is disabled. Serving it keeps the controller's /ui route harmless without
// clearing mihomo's package-global UI path.
func DisabledDir(dataDir string) string {
	return filepath.Join(absDir(dataDir), disabledDirName)
}

func absDir(dataDir string) string {
	dir, err := filepath.Abs(dataDir)
	if err != nil {
		return dataDir
	}
	return dir
}

// Ensure creates both dashboard directories and their fallback pages. The
// pages keep mihomo's automatic UI download from running when no dashboard is
// installed.
func Ensure(dataDir string) error {
	for _, seed := range []struct {
		dir  string
		page string
	}{
		{Dir(dataDir), notInstalledPage},
		{DisabledDir(dataDir), disabledPage},
	} {
		if err := os.MkdirAll(seed.dir, 0o700); err != nil {
			return err
		}
		indexPath := filepath.Join(seed.dir, "index.html")
		if _, err := os.Stat(indexPath); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.WriteFile(indexPath, []byte(seed.page), 0o600); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(seed.dir, placeholderName), nil, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// Installed reports whether Dir holds a dashboard rather than a fallback page.
func Installed(dataDir string) bool {
	dir := Dir(dataDir)
	if _, err := os.Stat(filepath.Join(dir, "index.html")); err != nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, placeholderName)); err == nil {
		return false
	}
	return true
}

// URL returns the browser address of the dashboard for a controller address.
// Wildcard listeners are shown as loopback.
func URL(address string) string {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port == "" {
		return ""
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/ui/"
}

// Install downloads a dashboard archive, extracts it, and replaces Dir. The
// default source is Metacubexd's gh-pages build.
func Install(ctx context.Context, dataDir, sourceURL string) (string, error) {
	dataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return "", err
	}
	if sourceURL == "" {
		sourceURL = DefaultURL
	}
	parsed, err := url.Parse(sourceURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", errors.New("dashboard URL must be an http or https URL")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return "", err
	}
	workDir, err := os.MkdirTemp(dataDir, ".dashboard-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(workDir)

	archivePath := filepath.Join(workDir, "dashboard.zip")
	if err := download(ctx, sourceURL, archivePath); err != nil {
		return "", err
	}
	extractDir := filepath.Join(workDir, "extract")
	if err := extract(archivePath, extractDir); err != nil {
		return "", err
	}
	root, err := staticRoot(extractDir)
	if err != nil {
		return "", err
	}
	_ = os.Remove(filepath.Join(root, placeholderName))
	configureMetacubexd(root)
	dest := Dir(dataDir)
	if err := replaceDir(dest, root, workDir); err != nil {
		return "", err
	}
	return dest, nil
}

func download(ctx context.Context, sourceURL, dest string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, sourceURL, nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", "clash-cli-dashboard")
	client := &http.Client{Timeout: downloadTimeout}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("download dashboard: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download dashboard: %s", response.Status)
	}
	file, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(file, io.LimitReader(response.Body, maxDownloadBytes+1))
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if written > maxDownloadBytes {
		return errors.New("dashboard archive is too large")
	}
	return nil
}

func extract(archivePath, dest string) error {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open dashboard archive: %w", err)
	}
	defer reader.Close()
	if len(reader.File) > maxEntries {
		return errors.New("dashboard archive has too many entries")
	}
	if err := os.MkdirAll(dest, 0o700); err != nil {
		return err
	}
	var total int64
	for _, entry := range reader.File {
		target, err := entryPath(dest, entry.Name)
		if err != nil {
			return err
		}
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if entry.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("dashboard entry %q is a symlink", entry.Name)
		}
		if entry.Mode()&os.ModeType != 0 && !entry.Mode().IsRegular() {
			return fmt.Errorf("dashboard entry %q is not a regular file", entry.Name)
		}
		if entry.UncompressedSize64 > maxEntryBytes {
			return errors.New("dashboard archive is too large")
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		written, err := writeEntry(entry, target)
		if err != nil {
			return err
		}
		total += written
		if total > maxExtractBytes {
			return errors.New("dashboard archive is too large")
		}
	}
	return nil
}

func entryPath(dest, name string) (string, error) {
	if name == "" {
		return "", errors.New("dashboard archive has an entry with an empty name")
	}
	if strings.Contains(name, `\`) || strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("dashboard entry %q has an unsafe path", name)
	}
	cleaned := path.Clean(name)
	if cleaned == "." {
		return dest, nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("dashboard entry %q has an unsafe path", name)
	}
	target := filepath.Join(dest, filepath.FromSlash(cleaned))
	relative, err := filepath.Rel(dest, target)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("dashboard entry %q escapes the install directory", name)
	}
	return target, nil
}

func writeEntry(entry *zip.File, target string) (int64, error) {
	reader, err := entry.Open()
	if err != nil {
		return 0, err
	}
	defer reader.Close()
	file, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	written, copyErr := io.Copy(file, io.LimitReader(reader, maxEntryBytes+1))
	closeErr := file.Close()
	if copyErr != nil {
		return 0, copyErr
	}
	if closeErr != nil {
		return 0, closeErr
	}
	if written > maxEntryBytes {
		return 0, fmt.Errorf("dashboard entry %q is too large", entry.Name)
	}
	return written, nil
}

// configureMetacubexd points its default backend at the controller origin so
// the dashboard only asks for the secret. Other dashboards are left untouched.
func configureMetacubexd(root string) {
	configPath := filepath.Join(root, "config.js")
	file, err := os.Open(configPath)
	if err != nil {
		return
	}
	header, readErr := io.ReadAll(io.LimitReader(file, 4096))
	_ = file.Close()
	if readErr != nil || !strings.Contains(string(header), "__METACUBEXD_CONFIG__") {
		return
	}
	const config = `window.__METACUBEXD_CONFIG__ = {
  defaultBackendURL: window.location.origin,
  githubToken: '',
}
`
	_ = os.WriteFile(configPath, []byte(config), 0o644)
}

func staticRoot(dest string) (string, error) {
	if info, err := os.Stat(filepath.Join(dest, "index.html")); err == nil && !info.IsDir() {
		return dest, nil
	}
	entries, err := os.ReadDir(dest)
	if err != nil {
		return "", err
	}
	candidates := make([]os.DirEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.Name() == "__MACOSX" || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		candidates = append(candidates, entry)
	}
	if len(candidates) == 1 && candidates[0].IsDir() {
		root := filepath.Join(dest, candidates[0].Name())
		if info, err := os.Stat(filepath.Join(root, "index.html")); err == nil && !info.IsDir() {
			return root, nil
		}
	}
	return "", errors.New("dashboard archive does not contain index.html")
}

func replaceDir(dest, source, workDir string) error {
	backup := filepath.Join(workDir, "previous")
	existed := false
	if _, err := os.Lstat(dest); err == nil {
		if err := os.Rename(dest, backup); err != nil {
			return fmt.Errorf("replace dashboard: %w", err)
		}
		existed = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(source, dest); err != nil {
		if existed {
			_ = os.Rename(backup, dest)
		}
		return fmt.Errorf("install dashboard: %w", err)
	}
	return nil
}
