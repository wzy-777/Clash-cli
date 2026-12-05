package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chen08209/flclash-tui/internal/webdav"
)

const (
	DefaultWebDAVRemotePath = "FlClashTUI"
	DefaultWebDAVRemoteFile = "flclash-tui-backup.zip"
	RedactedPassword        = "********"

	DefaultWebDAVInterval = 24
	MinWebDAVInterval     = 1
	MaxWebDAVInterval     = 24 * 365

	webDAVSettingsName  = "webdav.json"
	webDAVSyncStateName = "webdav-state.json"
	webDAVTimeout       = 60 * time.Second
	webDAVRetryDelay    = 15 * time.Minute
)

func ValidWebDAVInterval(hours int) bool {
	return hours >= MinWebDAVInterval && hours <= MaxWebDAVInterval
}

type WebDAVSyncState struct {
	LastBackup  time.Time `json:"last_backup,omitzero"`
	LastRestore time.Time `json:"last_restore,omitzero"`
	LastAttempt time.Time `json:"last_attempt,omitzero"`
	LastError   string    `json:"last_error,omitempty"`
}

func LoadWebDAVSyncState(dataDir string) WebDAVSyncState {
	var state WebDAVSyncState
	data, err := os.ReadFile(filepath.Join(dataDir, webDAVSyncStateName))
	if err != nil {
		return state
	}
	_ = json.Unmarshal(data, &state)
	return state
}

func saveWebDAVSyncState(dataDir string, state WebDAVSyncState) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dataDir, webDAVSyncStateName), append(data, '\n'), 0o600)
}

func recordWebDAVSync(dataDir, kind string, syncErr error) error {
	state := LoadWebDAVSyncState(dataDir)
	now := time.Now()
	state.LastAttempt = now
	if syncErr != nil {
		state.LastError = syncErr.Error()
	} else {
		state.LastError = ""
		switch kind {
		case "backup":
			state.LastBackup = now
		case "restore":
			state.LastRestore = now
		}
	}
	return saveWebDAVSyncState(dataDir, state)
}

func WebDAVBackupWithState(ctx context.Context, dataDir, archivePath string, settings WebDAVSettings, remote string) (BackupSummary, error) {
	summary, err := WebDAVBackup(ctx, dataDir, archivePath, settings, remote)
	return summary, errors.Join(err, recordWebDAVSync(dataDir, "backup", err))
}

func WebDAVRestoreWithState(ctx context.Context, dataDir, archivePath string, settings WebDAVSettings, remote string) (RestoreSummary, error) {
	return WebDAVRestoreWithStateOptions(ctx, dataDir, archivePath, settings, remote, RestoreOptions{})
}

func WebDAVRestoreWithStateOptions(
	ctx context.Context,
	dataDir, archivePath string,
	settings WebDAVSettings,
	remote string,
	options RestoreOptions,
) (RestoreSummary, error) {
	summary, err := webDAVRestore(ctx, dataDir, archivePath, settings, remote, options)
	return summary, errors.Join(err, recordWebDAVSync(dataDir, "restore", err))
}

func (a *App) WebDAVBackupDue(now time.Time) bool {
	settings := a.GetSettings()
	if !settings.WebDAVBackup {
		return false
	}
	remoteSettings, err := LoadWebDAVSettings(a.DataDir)
	if err != nil || remoteSettings.Validate() != nil {
		return false
	}
	state := LoadWebDAVSyncState(a.DataDir)
	if state.LastError != "" && !state.LastAttempt.IsZero() && now.Sub(state.LastAttempt) < webDAVRetryDelay {
		return false
	}
	if state.LastBackup.IsZero() {
		return true
	}
	return now.Sub(state.LastBackup) >= time.Duration(settings.WebDAVInterval)*time.Hour
}

func (a *App) BackupToWebDAV(ctx context.Context) (BackupSummary, error) {
	return a.WebDAVBackup(ctx, "", "")
}

func (a *App) WebDAVBackup(ctx context.Context, archivePath, remote string) (summary BackupSummary, err error) {
	if !a.backupRunning.CompareAndSwap(false, true) {
		return BackupSummary{}, ErrBackupInProgress
	}
	defer a.backupRunning.Store(false)
	settings, err := a.WebDAVSettings()
	if err != nil {
		a.publishAppEvent(EventTypeBackupFinished, AppEvent{Error: err.Error()})
		return BackupSummary{}, err
	}
	summary, err = WebDAVBackupWithState(ctx, a.DataDir, archivePath, settings, remote)
	a.publishAppEvent(EventTypeBackupFinished, AppEvent{Error: errorText(err), Summary: &summary})
	return summary, err
}

func (a *App) WebDAVSettings() (WebDAVSettings, error) {
	return LoadWebDAVSettings(a.DataDir)
}

func (a *App) SaveWebDAVSettings(settings WebDAVSettings) error {
	return SaveWebDAVSettings(a.DataDir, settings)
}

func (a *App) CheckWebDAV(ctx context.Context) error {
	settings, err := a.WebDAVSettings()
	if err != nil {
		return err
	}
	return CheckWebDAV(ctx, settings)
}

var ErrWebDAVNotConfigured = errors.New(
	"webdav is not configured; run: flclash-tui webdav set -url <url> -user <user>",
)

type WebDAVSettings struct {
	URL        string `json:"url"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	RemotePath string `json:"remote_path"`
}

func (s WebDAVSettings) Redacted() WebDAVSettings {
	if s.Password != "" {
		s.Password = RedactedPassword
	}
	return s
}

func (s WebDAVSettings) Validate() error {
	if err := validateWebDAVURL(s.URL); err != nil {
		return err
	}
	if _, err := normalizeWebDAVRemoteDir(s.RemotePath); err != nil {
		return err
	}
	if strings.TrimSpace(s.Username) == "" {
		return errors.New("webdav username is required; run: flclash-tui webdav set -url <url> -user <user>")
	}
	if s.Password == "" {
		return errors.New("webdav password is missing; run: flclash-tui webdav set -url <url> -user <user> -password <pass>, or set FLCLASH_WEBDAV_PASSWORD")
	}
	return nil
}

func (s WebDAVSettings) client() (*webdav.Client, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	client, err := webdav.New(s.URL, s.Username, s.Password, &http.Client{Timeout: webDAVTimeout})
	if err != nil {
		return nil, ExplainWebDAVError(err)
	}
	return client, nil
}

func LoadWebDAVSettings(dataDir string) (WebDAVSettings, error) {
	data, err := os.ReadFile(filepath.Join(dataDir, webDAVSettingsName))
	if errors.Is(err, os.ErrNotExist) {
		return WebDAVSettings{}, ErrWebDAVNotConfigured
	}
	if err != nil {
		return WebDAVSettings{}, fmt.Errorf("read webdav settings: %w", err)
	}
	var settings WebDAVSettings
	if err := json.Unmarshal(data, &settings); err != nil {
		return WebDAVSettings{}, fmt.Errorf("invalid %s: %w", webDAVSettingsName, err)
	}
	settings.URL = strings.TrimSpace(settings.URL)
	settings.RemotePath = strings.TrimSpace(settings.RemotePath)
	if settings.RemotePath == "" {
		settings.RemotePath = DefaultWebDAVRemotePath
	}
	return settings, nil
}

func SaveWebDAVSettings(dataDir string, settings WebDAVSettings) error {
	settings.URL = strings.TrimSpace(settings.URL)
	settings.RemotePath = strings.TrimSpace(settings.RemotePath)
	if err := settings.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dataDir, webDAVSettingsName), append(data, '\n'), 0o600)
}

func CheckWebDAV(ctx context.Context, settings WebDAVSettings) error {
	client, err := settings.client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, webDAVTimeout)
	defer cancel()
	if err := client.Options(ctx, ""); err != nil {
		return ExplainWebDAVError(err)
	}
	return nil
}

func WebDAVBackup(ctx context.Context, dataDir, archivePath string, settings WebDAVSettings, remote string) (summary BackupSummary, err error) {
	client, err := settings.client()
	if err != nil {
		return summary, err
	}
	remote = strings.TrimSpace(remote)
	if remote == "" {
		remote = DefaultWebDAVRemoteFile
	}
	if archivePath == "" {
		file, err := os.CreateTemp("", "flclash-tui-backup-*.zip")
		if err != nil {
			return summary, fmt.Errorf("create temporary backup: %w", err)
		}
		archivePath = file.Name()
		if err := file.Close(); err != nil {
			_ = os.Remove(archivePath)
			return summary, err
		}
		defer os.Remove(archivePath)
	}
	summary, err = CreateBackup(dataDir, archivePath)
	if err != nil {
		return summary, err
	}
	archive, err := os.ReadFile(archivePath)
	if err != nil {
		return summary, fmt.Errorf("read backup archive: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, webDAVTimeout)
	defer cancel()
	if err := client.Mkcol(ctx, settings.RemotePath); err != nil {
		return summary, ExplainWebDAVError(err)
	}
	target := strings.TrimSuffix(strings.TrimSpace(settings.RemotePath), "/") + "/" + remote
	if err := client.Put(ctx, target, archive); err != nil {
		return summary, ExplainWebDAVError(err)
	}
	summary.Path = webDAVRemoteURL(settings.URL, target)
	return summary, nil
}

func WebDAVRestore(ctx context.Context, dataDir, archivePath string, settings WebDAVSettings, remote string) (RestoreSummary, error) {
	return webDAVRestore(ctx, dataDir, archivePath, settings, remote, RestoreOptions{})
}

func webDAVRestore(
	ctx context.Context,
	dataDir, archivePath string,
	settings WebDAVSettings,
	remote string,
	options RestoreOptions,
) (summary RestoreSummary, err error) {
	client, err := settings.client()
	if err != nil {
		return summary, err
	}
	remote = strings.TrimSpace(remote)
	if remote == "" {
		remote = DefaultWebDAVRemoteFile
	}
	target := strings.TrimSuffix(strings.TrimSpace(settings.RemotePath), "/") + "/" + remote
	ctx, cancel := context.WithTimeout(ctx, webDAVTimeout)
	defer cancel()
	archive, err := client.Get(ctx, target)
	if err != nil {
		return summary, ExplainWebDAVError(err)
	}
	if archivePath == "" {
		file, err := os.CreateTemp("", "flclash-tui-restore-*.zip")
		if err != nil {
			return summary, fmt.Errorf("create temporary restore archive: %w", err)
		}
		archivePath = file.Name()
		if _, err := file.Write(archive); err != nil {
			_ = file.Close()
			_ = os.Remove(archivePath)
			return summary, fmt.Errorf("write restore archive: %w", err)
		}
		if err := file.Close(); err != nil {
			_ = os.Remove(archivePath)
			return summary, fmt.Errorf("write restore archive: %w", err)
		}
		defer os.Remove(archivePath)
	} else {
		if err := os.MkdirAll(filepath.Dir(archivePath), 0o700); err != nil {
			return summary, err
		}
		if err := os.WriteFile(archivePath, archive, 0o600); err != nil {
			return summary, fmt.Errorf("write restore archive: %w", err)
		}
		if err := os.Chmod(archivePath, 0o600); err != nil {
			return summary, fmt.Errorf("write restore archive: %w", err)
		}
	}
	options = options.normalized()
	if options.ProfilesOnly {
		summary, err = mergeBackupProfiles(dataDir, archivePath, options)
	} else {
		summary, err = RestoreBackup(dataDir, archivePath)
	}
	if err != nil {
		return summary, err
	}
	summary.Path = webDAVRemoteURL(settings.URL, target)
	return summary, nil
}

func ExplainWebDAVError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, webdav.ErrUnsafePath):
		return fmt.Errorf("webdav rejected an unsafe remote path; use a relative path without '.' or '..' segments, as in 'flclash-tui webdav set -path <remote-dir>': %w", err)
	case errors.Is(err, webdav.ErrTooManyRedirects):
		return fmt.Errorf("webdav server redirected too many times; check the URL with 'flclash-tui webdav show': %w", err)
	case errors.Is(err, webdav.ErrResponseTooLarge):
		return fmt.Errorf("webdav transfer exceeded the size limit; use a smaller backup archive: %w", err)
	}
	var status *webdav.StatusError
	if errors.As(err, &status) {
		switch status.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return fmt.Errorf("webdav authentication failed or access was denied (HTTP %d); check the username and password with 'flclash-tui webdav show': %w", status.StatusCode, err)
		case http.StatusNotFound:
			return fmt.Errorf("webdav path was not found (HTTP %d); check the URL and remote path with 'flclash-tui webdav show': %w", status.StatusCode, err)
		case http.StatusMethodNotAllowed:
			return fmt.Errorf("webdav operation was not allowed (HTTP %d); check that the URL points at a WebDAV collection: %w", status.StatusCode, err)
		default:
			return fmt.Errorf("webdav request failed (HTTP %d); check the server, URL, and remote path: %w", status.StatusCode, err)
		}
	}
	return err
}

func validateWebDAVURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return errors.New("webdav url is required; run: flclash-tui webdav set -url <url> -user <user>")
	}
	display := displayWebDAVURL(raw)
	parsed, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid webdav url %q", display)
	}
	if !strings.EqualFold(parsed.Scheme, "http") && !strings.EqualFold(parsed.Scheme, "https") {
		return fmt.Errorf("webdav url must use http or https: %q", display)
	}
	if parsed.Hostname() == "" {
		return fmt.Errorf("webdav url must include a host: %q", display)
	}
	if parsed.User != nil {
		return fmt.Errorf("webdav url must not contain user info; use -user and -password instead: %q", display)
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("webdav url must not contain a query or fragment: %q", display)
	}
	return nil
}

func displayWebDAVURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return redactRawUserInfo(raw)
	}
	if parsed.User != nil {
		parsed.User = nil
	}
	return parsed.String()
}

func redactRawUserInfo(raw string) string {
	scheme := strings.Index(raw, "://")
	if scheme < 0 {
		return raw
	}
	start := scheme + 3
	end := len(raw)
	for index := start; index < len(raw); index++ {
		switch raw[index] {
		case '/', '?', '#':
			end = index
			index = len(raw)
		}
	}
	authority := raw[start:end]
	at := strings.LastIndex(authority, "@")
	if at < 0 {
		return raw
	}
	return raw[:start] + "***@" + authority[at+1:] + raw[end:]
}

func normalizeWebDAVRemoteDir(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("webdav remote path is required; run: flclash-tui webdav set -path <remote-dir>")
	}
	return validateWebDAVRelativePath("remote path", strings.TrimSuffix(path, "/"))
}

func validateWebDAVRelativePath(kind, path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("webdav %s is required", kind)
	}
	if strings.HasPrefix(path, "/") || strings.ContainsAny(path, `\?#`) {
		return "", fmt.Errorf("webdav %s must be relative and must not contain '\\', '?' or '#': %q", kind, path)
	}
	for _, raw := range strings.Split(path, "/") {
		segment, err := url.PathUnescape(raw)
		if err != nil || segment == "" || segment == "." || segment == ".." ||
			strings.ContainsAny(segment, `/\`) || containsControlRune(segment) {
			return "", fmt.Errorf("webdav %s contains an unsafe segment: %q", kind, path)
		}
	}
	return path, nil
}

func containsControlRune(value string) bool {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func webDAVRemoteURL(base, target string) string {
	return strings.TrimSuffix(strings.TrimSpace(base), "/") + "/" + strings.TrimPrefix(target, "/")
}
