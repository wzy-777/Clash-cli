package app

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chen08209/flclash-tui/internal/catalog"
	"github.com/chen08209/flclash-tui/internal/filelock"
)

const (
	backupFormatVersion = 1
	backupManifestName  = "manifest.json"
	backupSettingsName  = "settings.json"
	backupProfilesName  = "profiles.json"
	backupStoreName     = catalog.StoreFileName
	backupProfilesDir   = "profiles"

	maxBackupEntries    = 4096
	maxBackupEntryBytes = maxProfileBytes
	maxBackupTotalBytes = 256 << 20
)

type backupManifest struct {
	FormatVersion int       `json:"format_version"`
	CreatedAt     time.Time `json:"created_at"`
}

type BackupSummary struct {
	Path      string
	Profiles  int
	CreatedAt time.Time
}

type RestoreSummary struct {
	Path      string
	Profiles  int
	CreatedAt time.Time
}

type RestoreStrategy string

const (
	RestoreStrategyCompatible RestoreStrategy = "compatible"
	RestoreStrategyOverride   RestoreStrategy = "override"
)

func ParseRestoreStrategy(value string) (RestoreStrategy, error) {
	switch RestoreStrategy(strings.ToLower(strings.TrimSpace(value))) {
	case RestoreStrategyCompatible:
		return RestoreStrategyCompatible, nil
	case RestoreStrategyOverride:
		return RestoreStrategyOverride, nil
	default:
		return "", errors.New("restore strategy must be compatible or override")
	}
}

type RestoreOptions struct {
	ProfilesOnly bool
	Strategy     RestoreStrategy
}

func (o RestoreOptions) normalized() RestoreOptions {
	if o.Strategy == "" {
		o.Strategy = RestoreStrategyCompatible
	}
	return o
}

func CreateBackup(dataDir, archivePath string) (summary BackupSummary, err error) {
	dataDir, err = filepath.Abs(dataDir)
	if err != nil {
		return summary, err
	}
	info, err := os.Stat(dataDir)
	if err != nil {
		return summary, fmt.Errorf("read data directory: %w", err)
	}
	if !info.IsDir() {
		return summary, fmt.Errorf("data directory %s is not a directory", dataDir)
	}
	archivePath, err = filepath.Abs(archivePath)
	if err != nil {
		return summary, err
	}
	if err := checkBackupPath(dataDir, archivePath); err != nil {
		return summary, err
	}
	if err := os.MkdirAll(filepath.Dir(archivePath), 0o700); err != nil {
		return summary, err
	}
	if info, err := os.Lstat(archivePath); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return summary, fmt.Errorf("backup path %s must not be a symlink", archivePath)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return summary, err
	}
	file, err := os.OpenFile(archivePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return summary, err
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return summary, err
	}
	createdAt := time.Now().UTC()
	summary = BackupSummary{Path: archivePath, CreatedAt: createdAt}
	defer func() {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(archivePath)
		}
	}()
	writer := zip.NewWriter(file)
	if err := writeBackupEntries(writer, dataDir, createdAt, &summary); err != nil {
		_ = writer.Close()
		return summary, err
	}
	if err := writer.Close(); err != nil {
		return summary, err
	}
	return summary, file.Sync()
}

func (a *App) CreateBackup(archivePath string) (summary BackupSummary, err error) {
	summary, err = CreateBackup(a.DataDir, archivePath)
	a.publishAppEvent(EventTypeBackupFinished, AppEvent{Error: errorText(err), Summary: &summary})
	return summary, err
}

func (a *App) RestoreBackup(archivePath string) (RestoreSummary, error) {
	return a.RestoreBackupWithOptions(archivePath, RestoreOptions{})
}

func (a *App) RestoreBackupWithOptions(archivePath string, options RestoreOptions) (summary RestoreSummary, err error) {
	options = options.normalized()
	a.restoreMu.Lock()
	defer a.restoreMu.Unlock()
	resume := a.pauseScheduler()
	defer resume()
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if a.closed.Load() {
		return summary, ErrClosed
	}
	if options.ProfilesOnly {
		summary, err = mergeBackupProfiles(a.DataDir, archivePath, options)
	} else {
		summary, err = RestoreBackup(a.DataDir, archivePath)
	}
	if err != nil {
		return summary, err
	}
	a.afterRestoreLocked()
	return summary, nil
}

func (a *App) afterRestoreLocked() {
	settings, err := loadSettings(a.settingsPath)
	if err == nil {
		a.stateMu.Lock()
		a.Settings = settings
		a.stateMu.Unlock()
		a.publishSettingsChanged(settings)
	}
	a.stateMu.Lock()
	a.profileIndex = loadProfileIndex(a.profileIndexPath)
	a.stateMu.Unlock()
	a.inspectionValid = false
	a.recordInitialStamps()
	if !a.running {
		return
	}
	if _, ok := a.ActiveProfile(); !ok {
		a.setNotice("restored data; no active profile")
		return
	}
	if err := a.reloadLocked(); err != nil {
		a.setNotice("reload after restore: " + err.Error())
	}
}

func checkBackupPath(dataDir, archivePath string) error {
	rel, err := filepath.Rel(dataDir, archivePath)
	if err != nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		return nil
	}
	if rel == backupSettingsName || rel == backupProfilesName || rel == backupStoreName {
		return fmt.Errorf("backup path must not overwrite %s", rel)
	}
	if strings.HasPrefix(rel, backupProfilesDir+"/") {
		return fmt.Errorf("backup path must not be inside %s/", backupProfilesDir)
	}
	return nil
}

func writeBackupEntries(writer *zip.Writer, dataDir string, createdAt time.Time, summary *BackupSummary) error {
	manifest, err := json.MarshalIndent(backupManifest{FormatVersion: backupFormatVersion, CreatedAt: createdAt}, "", "  ")
	if err != nil {
		return err
	}
	if err := writeZipEntry(writer, backupManifestName, append(manifest, '\n'), createdAt); err != nil {
		return err
	}

	settings, err := readBackupSource(filepath.Join(dataDir, backupSettingsName))
	switch {
	case errors.Is(err, os.ErrNotExist):
		settings, err = json.MarshalIndent(defaultSettings(), "", "  ")
		if err != nil {
			return err
		}
		settings = append(settings, '\n')
	case err != nil:
		return err
	}
	if err := writeZipEntry(writer, backupSettingsName, settings, createdAt); err != nil {
		return err
	}

	index, err := readBackupSource(filepath.Join(dataDir, backupProfilesName))
	switch {
	case errors.Is(err, os.ErrNotExist):
		index, err = json.MarshalIndent(profileIndex{Entries: map[string]profileEntry{}}, "", "  ")
		if err != nil {
			return err
		}
		index = append(index, '\n')
	case err != nil:
		return err
	}
	if err := writeZipEntry(writer, backupProfilesName, index, createdAt); err != nil {
		return err
	}

	storeProfiles := -1
	storeData, err := readBackupSource(filepath.Join(dataDir, backupStoreName))
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	default:
		var stored catalog.Store
		if err := json.Unmarshal(storeData, &stored); err != nil {
			return fmt.Errorf("invalid %s: %w", backupStoreName, err)
		}
		storeProfiles = len(stored.Profiles)
		if err := writeZipEntry(writer, backupStoreName, storeData, createdAt); err != nil {
			return err
		}
	}

	entries, err := os.ReadDir(filepath.Join(dataDir, backupProfilesDir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !isProfileFilename(entry.Name()) {
			continue
		}
		data, err := readBackupSource(filepath.Join(dataDir, backupProfilesDir, entry.Name()))
		if err != nil {
			return err
		}
		if err := writeZipEntry(writer, backupProfilesDir+"/"+entry.Name(), data, createdAt); err != nil {
			return err
		}
		if storeProfiles < 0 {
			summary.Profiles++
		}
	}
	if storeProfiles >= 0 {
		summary.Profiles = storeProfiles
	}
	return nil
}

func readBackupSource(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	return os.ReadFile(path)
}

func writeZipEntry(writer *zip.Writer, name string, data []byte, modified time.Time) error {
	header := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: modified}
	header.SetMode(0o600)
	entry, err := writer.CreateHeader(header)
	if err != nil {
		return err
	}
	_, err = entry.Write(data)
	return err
}

func isProfileFilename(name string) bool {
	if name == "" || strings.ContainsAny(name, `/\`) {
		return false
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".yaml", ".yml":
		return true
	default:
		return false
	}
}

func RestoreBackup(dataDir, archivePath string) (summary RestoreSummary, err error) {
	dataDir, err = filepath.Abs(dataDir)
	if err != nil {
		return summary, err
	}
	archivePath, err = filepath.Abs(archivePath)
	if err != nil {
		return summary, err
	}
	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		return summary, fmt.Errorf("open backup %s: %w", archivePath, err)
	}
	defer func() {
		if archive != nil {
			_ = archive.Close()
		}
	}()
	if len(archive.File) > maxBackupEntries {
		return summary, fmt.Errorf("backup contains more than %d entries", maxBackupEntries)
	}
	repository, err := catalog.Open(dataDir)
	if err != nil {
		return summary, err
	}
	release, err := repository.AcquireLock()
	if err != nil {
		return summary, fmt.Errorf("restore needs exclusive access to %s: %w", dataDir, err)
	}
	defer release()

	parent := filepath.Dir(dataDir)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return summary, err
	}
	stageDir, err := os.MkdirTemp(parent, ".flclash-tui-restore-")
	if err != nil {
		return summary, err
	}
	defer os.RemoveAll(stageDir)
	if err := os.Chmod(stageDir, 0o700); err != nil {
		return summary, err
	}
	profilesDir := filepath.Join(stageDir, backupProfilesDir)
	if err := os.Mkdir(profilesDir, 0o700); err != nil {
		return summary, err
	}

	manifest, profiles, err := extractBackup(archive.File, stageDir)
	if err != nil {
		return summary, err
	}
	if stored := storedProfileCount(filepath.Join(stageDir, backupStoreName)); stored >= 0 {
		profiles = stored
	}
	if err := validateRestoredSettings(filepath.Join(stageDir, backupSettingsName)); err != nil {
		return summary, err
	}
	if err := validateRestoredProfileIndex(filepath.Join(stageDir, backupProfilesName)); err != nil {
		return summary, err
	}
	if err := validateRestoredStore(filepath.Join(stageDir, backupStoreName), stageDir); err != nil {
		return summary, err
	}
	if err := validateRestoredProfiles(profilesDir); err != nil {
		return summary, err
	}
	if err := os.Link(repository.LockPath(), filepath.Join(stageDir, catalog.LockFileName)); err != nil {
		return summary, fmt.Errorf("hold the catalog lock across the restore: %w", err)
	}
	if err := archive.Close(); err != nil {
		return summary, err
	}
	archive = nil
	if err := replaceDataDir(dataDir, stageDir); err != nil {
		return summary, err
	}
	return RestoreSummary{Path: archivePath, Profiles: profiles, CreatedAt: manifest.CreatedAt}, nil
}

func extractBackup(files []*zip.File, stageDir string) (backupManifest, int, error) {
	var manifest backupManifest
	seen := make(map[string]struct{}, len(files))
	profiles := 0
	var total uint64
	for _, file := range files {
		name, err := backupEntryName(file.Name)
		if err != nil {
			return manifest, 0, err
		}
		if _, ok := seen[name]; ok {
			return manifest, 0, fmt.Errorf("backup contains duplicate entry %q", name)
		}
		seen[name] = struct{}{}
		if name == backupProfilesDir+"/" {
			continue
		}
		if !file.Mode().IsRegular() {
			return manifest, 0, fmt.Errorf("backup entry %q is not a regular file", name)
		}
		if file.UncompressedSize64 > maxBackupEntryBytes {
			return manifest, 0, fmt.Errorf("backup entry %q is too large", name)
		}
		data, err := readZipEntry(file)
		if err != nil {
			return manifest, 0, fmt.Errorf("read backup entry %q: %w", name, err)
		}
		total += uint64(len(data))
		if total > maxBackupTotalBytes {
			return manifest, 0, errors.New("backup is too large")
		}
		if name == backupManifestName {
			if err := json.Unmarshal(data, &manifest); err != nil {
				return manifest, 0, fmt.Errorf("invalid backup manifest: %w", err)
			}
			continue
		}
		path := filepath.Join(stageDir, filepath.FromSlash(name))
		if err := writeFileAtomic(path, data, 0o600); err != nil {
			return manifest, 0, err
		}
		if strings.HasPrefix(name, backupProfilesDir+"/") {
			profiles++
		}
	}
	if _, ok := seen[backupManifestName]; !ok {
		return manifest, 0, errors.New("backup has no manifest.json")
	}
	if manifest.FormatVersion != backupFormatVersion {
		return manifest, 0, fmt.Errorf("unsupported backup format version %d", manifest.FormatVersion)
	}
	if manifest.CreatedAt.IsZero() {
		return manifest, 0, errors.New("backup manifest has no creation time")
	}
	if _, ok := seen[backupSettingsName]; !ok {
		return manifest, 0, errors.New("backup has no settings.json")
	}
	if _, ok := seen[backupProfilesName]; !ok {
		return manifest, 0, errors.New("backup has no profiles.json")
	}
	return manifest, profiles, nil
}

func backupEntryName(name string) (string, error) {
	if name == "" {
		return "", errors.New("backup contains an entry with an empty name")
	}
	if strings.HasPrefix(name, "/") || strings.ContainsAny(name, `\:`) {
		return "", fmt.Errorf("backup entry %q has an absolute or unsafe path", name)
	}
	if strings.HasSuffix(name, "/") {
		if name != backupProfilesDir+"/" {
			return "", fmt.Errorf("backup entry %q has an unexpected directory", name)
		}
		return name, nil
	}
	segments := strings.Split(name, "/")
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			return "", fmt.Errorf("backup entry %q has an unsafe path", name)
		}
	}
	switch name {
	case backupManifestName, backupSettingsName, backupProfilesName, backupStoreName:
		return name, nil
	}
	if len(segments) == 2 && segments[0] == backupProfilesDir && isProfileFilename(segments[1]) {
		return name, nil
	}
	return "", fmt.Errorf("backup entry %q is not expected", name)
}

func readZipEntry(file *zip.File) ([]byte, error) {
	reader, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, maxBackupEntryBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBackupEntryBytes {
		return nil, errors.New("entry is too large")
	}
	return data, nil
}

func validateRestoredSettings(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read settings: %w", err)
	}
	var settings Settings
	if err := json.Unmarshal(data, &settings); err != nil {
		return fmt.Errorf("invalid settings.json: %w", err)
	}
	return nil
}

func storedProfileCount(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return -1
	}
	var store catalog.Store
	if err := json.Unmarshal(data, &store); err != nil {
		return -1
	}
	return len(store.Profiles)
}

func validateRestoredProfileIndex(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read profile index: %w", err)
	}
	var index profileIndex
	if err := json.Unmarshal(data, &index); err != nil {
		return fmt.Errorf("invalid profiles.json: %w", err)
	}
	return nil
}

func validateRestoredStore(path, stageDir string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read catalog store: %w", err)
	}
	var store catalog.Store
	if err := json.Unmarshal(data, &store); err != nil {
		return fmt.Errorf("invalid store.json: %w", err)
	}
	if store.Schema < 2 || store.Schema > catalog.SchemaVersion {
		return fmt.Errorf("unsupported store.json schema %d", store.Schema)
	}
	store.Schema = catalog.SchemaVersion
	for _, issue := range catalog.Validate(&store) {
		if issue.Severity == catalog.SeverityError {
			return fmt.Errorf("invalid store.json: %s", issue.Message)
		}
	}
	profilesDir := filepath.Join(stageDir, catalog.ProfilesDirName)
	for _, profile := range store.Profiles {
		if profile.Type == catalog.ProfileTypeCustom {
			continue
		}
		source := filepath.Join(stageDir, filepath.FromSlash(profile.Path))
		rel, err := filepath.Rel(profilesDir, source)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("invalid store.json: profile %q has an unsafe source path", profile.Label)
		}
		info, err := os.Lstat(source)
		if err != nil {
			return fmt.Errorf("invalid store.json: profile %q source is missing: %w", profile.Label, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("invalid store.json: profile %q source is not a regular file", profile.Label)
		}
	}
	return nil
}

func validateRestoredProfiles(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !isProfileFilename(entry.Name()) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return err
		}
		if err := validateProfileData(data); err != nil {
			return fmt.Errorf("invalid profile %q: %w", entry.Name(), err)
		}
	}
	return nil
}

func replaceDataDir(dataDir, stageDir string) error {
	info, err := os.Lstat(dataDir)
	exists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if exists && !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dataDir)
	}
	oldDir := ""
	if exists {
		oldDir = stageDir + ".old"
		if err := os.Rename(dataDir, oldDir); err != nil {
			return fmt.Errorf("replace data directory: %w", err)
		}
	}
	if err := os.Rename(stageDir, dataDir); err != nil {
		if oldDir != "" {
			_ = os.Rename(oldDir, dataDir)
		}
		return fmt.Errorf("replace data directory: %w", err)
	}
	if oldDir == "" {
		return nil
	}
	if err := preserveUnmanagedEntries(oldDir, dataDir); err != nil {
		return err
	}
	_ = os.RemoveAll(oldDir)
	return nil
}

func mergeBackupProfiles(dataDir, archivePath string, options RestoreOptions) (summary RestoreSummary, err error) {
	dataDir, err = filepath.Abs(dataDir)
	if err != nil {
		return summary, err
	}
	archivePath, err = filepath.Abs(archivePath)
	if err != nil {
		return summary, err
	}
	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		return summary, fmt.Errorf("open backup %s: %w", archivePath, err)
	}
	defer func() {
		if archive != nil {
			_ = archive.Close()
		}
	}()
	if len(archive.File) > maxBackupEntries {
		return summary, fmt.Errorf("backup contains more than %d entries", maxBackupEntries)
	}
	stageDir, err := os.MkdirTemp(filepath.Dir(dataDir), ".flclash-tui-merge-")
	if err != nil {
		return summary, err
	}
	defer os.RemoveAll(stageDir)
	if err := os.Chmod(stageDir, 0o700); err != nil {
		return summary, err
	}
	profilesDir := filepath.Join(stageDir, backupProfilesDir)
	if err := os.Mkdir(profilesDir, 0o700); err != nil {
		return summary, err
	}
	manifest, profiles, err := extractBackup(archive.File, stageDir)
	if err != nil {
		return summary, err
	}
	if stored := storedProfileCount(filepath.Join(stageDir, backupStoreName)); stored >= 0 {
		profiles = stored
	}
	if err := validateRestoredSettings(filepath.Join(stageDir, backupSettingsName)); err != nil {
		return summary, err
	}
	if err := validateRestoredProfileIndex(filepath.Join(stageDir, backupProfilesName)); err != nil {
		return summary, err
	}
	if err := validateRestoredStore(filepath.Join(stageDir, backupStoreName), stageDir); err != nil {
		return summary, err
	}
	if err := validateRestoredProfiles(profilesDir); err != nil {
		return summary, err
	}
	storeData, err := os.ReadFile(filepath.Join(stageDir, backupStoreName))
	if errors.Is(err, os.ErrNotExist) {
		return summary, errors.New("profiles-only restore needs a backup with store.json; use a full restore")
	}
	if err != nil {
		return summary, err
	}
	var backupStore catalog.Store
	if err := json.Unmarshal(storeData, &backupStore); err != nil {
		return summary, fmt.Errorf("invalid %s: %w", backupStoreName, err)
	}
	if err := archive.Close(); err != nil {
		return summary, err
	}
	archive = nil
	repository, err := catalog.Open(dataDir)
	if err != nil {
		return summary, err
	}
	files, err := collectRestoredProfileFiles(stageDir, dataDir, backupStore.Profiles)
	if err != nil {
		return summary, err
	}
	mergedStore, err := repository.Update(func(store *catalog.Store) error {
		if err := mergeCatalogStore(store, &backupStore, options.Strategy); err != nil {
			return err
		}
		normalizeRestoredProfilePaths(store)
		if err := catalogValidationError(store); err != nil {
			return err
		}
		return commitRestoredProfileFiles(files)
	})
	if err != nil {
		return summary, err
	}
	if err := removeUnreferencedProfileFiles(dataDir, mergedStore); err != nil {
		return summary, err
	}
	if err := mergeBackupProfileIndex(dataDir, stageDir, options.Strategy); err != nil {
		return summary, err
	}
	if err := reconcileActiveProfile(dataDir); err != nil {
		return summary, err
	}
	return RestoreSummary{Path: archivePath, Profiles: profiles, CreatedAt: manifest.CreatedAt}, nil
}

type restoredProfileFile struct {
	source      string
	destination string
}

func collectRestoredProfileFiles(stageDir, dataDir string, profiles []catalog.Profile) ([]restoredProfileFile, error) {
	profilesDir := filepath.Join(stageDir, backupProfilesDir)
	files := make([]restoredProfileFile, 0, len(profiles))
	for _, profile := range profiles {
		if profile.Type == catalog.ProfileTypeCustom {
			continue
		}
		if profile.Path == "" {
			return nil, fmt.Errorf("profile %q has no source path", profile.Label)
		}
		source := filepath.Join(stageDir, filepath.FromSlash(profile.Path))
		rel, err := filepath.Rel(profilesDir, source)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("profile %q has an unsafe source path", profile.Label)
		}
		if info, err := os.Stat(source); err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("profile %q source is not a regular file", profile.Label)
		}
		destination := filepath.Join(dataDir, filepath.FromSlash(catalog.ProfileSourcePath(profile.ID)))
		files = append(files, restoredProfileFile{source: source, destination: destination})
	}
	return files, nil
}

func commitRestoredProfileFiles(files []restoredProfileFile) error {
	for _, file := range files {
		if err := os.MkdirAll(filepath.Dir(file.destination), 0o700); err != nil {
			return err
		}
		if err := os.Rename(file.source, file.destination); err != nil {
			return err
		}
		if err := os.Chmod(file.destination, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func removeUnreferencedProfileFiles(dataDir string, store *catalog.Store) error {
	referenced := make(map[string]bool, len(store.Profiles))
	for _, profile := range store.Profiles {
		if profile.Path == "" {
			continue
		}
		referenced[filepath.Clean(filepath.Join(dataDir, filepath.FromSlash(profile.Path)))] = true
	}
	profilesDir := filepath.Join(dataDir, backupProfilesDir)
	entries, err := os.ReadDir(profilesDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !isProfileFilename(entry.Name()) {
			continue
		}
		path := filepath.Join(profilesDir, entry.Name())
		if referenced[filepath.Clean(path)] {
			continue
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}

func normalizeRestoredProfilePaths(store *catalog.Store) {
	for index := range store.Profiles {
		profile := &store.Profiles[index]
		if profile.Type == catalog.ProfileTypeCustom {
			profile.Path = ""
			continue
		}
		profile.Path = catalog.ProfileSourcePath(profile.ID)
	}
}

func mergeCatalogStore(store, backup *catalog.Store, strategy RestoreStrategy) error {
	if strategy == RestoreStrategyOverride {
		store.Profiles = append([]catalog.Profile(nil), backup.Profiles...)
		store.Groups = cloneGroups(backup.Groups)
		store.Rules = cloneRules(backup.Rules)
		store.Proxies = append([]catalog.CustomProxy(nil), backup.Proxies...)
		store.ProxyProviders = append([]catalog.ProxyProvider(nil), backup.ProxyProviders...)
		store.Dialers = cloneDialers(backup.Dialers)
		store.RuleProviders = append([]catalog.RuleProvider(nil), backup.RuleProviders...)
		store.Scripts = append([]catalog.Script(nil), backup.Scripts...)
		return nil
	}
	store.Profiles = upsertProfiles(store.Profiles, backup.Profiles)
	for profileID, groups := range backup.Groups {
		store.Groups[profileID] = append([]catalog.Group(nil), groups...)
	}
	for profileID, rules := range backup.Rules {
		store.Rules[profileID] = append([]catalog.Rule(nil), rules...)
	}
	for profileID, dialers := range backup.Dialers {
		targets := make(map[string]string, len(dialers))
		for proxyID, target := range dialers {
			targets[proxyID] = target
		}
		store.Dialers[profileID] = targets
	}
	var err error
	store.Proxies, err = upsertProxies(store.Proxies, backup.Proxies)
	if err != nil {
		return err
	}
	store.ProxyProviders, err = upsertProxyProviders(store.ProxyProviders, backup.ProxyProviders)
	if err != nil {
		return err
	}
	store.RuleProviders, err = upsertRuleProviders(store.RuleProviders, backup.RuleProviders)
	if err != nil {
		return err
	}
	store.Scripts, err = upsertScripts(store.Scripts, backup.Scripts)
	return err
}

func upsertScripts(existing, incoming []catalog.Script) ([]catalog.Script, error) {
	index := make(map[string]int, len(existing))
	labels := make(map[string]string, len(existing))
	nextOrder := 0
	for position, script := range existing {
		index[script.ID] = position
		labels[script.Label] = script.ID
		if script.Order >= nextOrder {
			nextOrder = script.Order + 1
		}
	}
	for _, script := range incoming {
		if owner, ok := labels[script.Label]; ok && owner != script.ID {
			return nil, fmt.Errorf(
				"script label %q already belongs to another entry; use --strategy override",
				script.Label,
			)
		}
		if position, ok := index[script.ID]; ok {
			existing[position] = script
			continue
		}
		script.Order = nextOrder
		nextOrder++
		index[script.ID] = len(existing)
		labels[script.Label] = script.ID
		existing = append(existing, script)
	}
	return existing, nil
}

func upsertProfiles(existing, incoming []catalog.Profile) []catalog.Profile {
	index := make(map[string]int, len(existing))
	nextOrder := 0
	for position, profile := range existing {
		index[profile.ID] = position
		if profile.Order >= nextOrder {
			nextOrder = profile.Order + 1
		}
	}
	for _, profile := range incoming {
		if position, ok := index[profile.ID]; ok {
			label := profile.Label
			for profileLabelTaken(existing, label, profile.ID) {
				label += " (restored)"
			}
			profile.Label = label
			existing[position] = profile
			continue
		}
		label := profile.Label
		for profileLabelTaken(existing, label, profile.ID) {
			label += " (restored)"
		}
		profile.Label = label
		profile.Order = nextOrder
		nextOrder++
		index[profile.ID] = len(existing)
		existing = append(existing, profile)
	}
	return existing
}

func profileLabelTaken(profiles []catalog.Profile, label, id string) bool {
	for _, profile := range profiles {
		if profile.Label == label && profile.ID != id {
			return true
		}
	}
	return false
}

func upsertProxies(existing, incoming []catalog.CustomProxy) ([]catalog.CustomProxy, error) {
	index := make(map[string]int, len(existing))
	nextOrder := 0
	for position, proxy := range existing {
		index[proxy.ID] = position
		if proxy.Order >= nextOrder {
			nextOrder = proxy.Order + 1
		}
	}
	for _, proxy := range incoming {
		if position, ok := index[proxy.ID]; ok {
			existing[position] = proxy
			continue
		}
		proxy.Order = nextOrder
		nextOrder++
		index[proxy.ID] = len(existing)
		existing = append(existing, proxy)
	}
	return existing, nil
}

func upsertProxyProviders(existing, incoming []catalog.ProxyProvider) ([]catalog.ProxyProvider, error) {
	index := make(map[string]int, len(existing))
	labels := make(map[string]string, len(existing))
	nextOrder := 0
	for position, provider := range existing {
		index[provider.ID] = position
		labels[provider.Label] = provider.ID
		if provider.Order >= nextOrder {
			nextOrder = provider.Order + 1
		}
	}
	for _, provider := range incoming {
		if owner, ok := labels[provider.Label]; ok && owner != provider.ID {
			return nil, fmt.Errorf(
				"proxy provider label %q already belongs to another entry; use --strategy override",
				provider.Label,
			)
		}
		if position, ok := index[provider.ID]; ok {
			if previous := existing[position].Label; previous != provider.Label {
				delete(labels, previous)
			}
			existing[position] = provider
			labels[provider.Label] = provider.ID
			continue
		}
		provider.Order = nextOrder
		nextOrder++
		index[provider.ID] = len(existing)
		labels[provider.Label] = provider.ID
		existing = append(existing, provider)
	}
	return existing, nil
}

func upsertRuleProviders(existing, incoming []catalog.RuleProvider) ([]catalog.RuleProvider, error) {
	index := make(map[string]int, len(existing))
	labels := make(map[string]string, len(existing))
	nextOrder := 0
	for position, provider := range existing {
		index[provider.ID] = position
		labels[provider.Label] = provider.ID
		if provider.Order >= nextOrder {
			nextOrder = provider.Order + 1
		}
	}
	for _, provider := range incoming {
		if owner, ok := labels[provider.Label]; ok && owner != provider.ID {
			return nil, fmt.Errorf(
				"rule provider label %q already belongs to another entry; use --strategy override",
				provider.Label,
			)
		}
		if position, ok := index[provider.ID]; ok {
			if previous := existing[position].Label; previous != provider.Label {
				delete(labels, previous)
			}
			existing[position] = provider
			labels[provider.Label] = provider.ID
			continue
		}
		provider.Order = nextOrder
		nextOrder++
		index[provider.ID] = len(existing)
		labels[provider.Label] = provider.ID
		existing = append(existing, provider)
	}
	return existing, nil
}

func cloneGroups(source map[string][]catalog.Group) map[string][]catalog.Group {
	clone := make(map[string][]catalog.Group, len(source))
	for profileID, groups := range source {
		clone[profileID] = append([]catalog.Group(nil), groups...)
	}
	return clone
}

func cloneRules(source map[string][]catalog.Rule) map[string][]catalog.Rule {
	clone := make(map[string][]catalog.Rule, len(source))
	for profileID, rules := range source {
		clone[profileID] = append([]catalog.Rule(nil), rules...)
	}
	return clone
}

func cloneDialers(source map[string]map[string]string) map[string]map[string]string {
	clone := make(map[string]map[string]string, len(source))
	for profileID, dialers := range source {
		targets := make(map[string]string, len(dialers))
		for proxyID, target := range dialers {
			targets[proxyID] = target
		}
		clone[profileID] = targets
	}
	return clone
}

func mergeBackupProfileIndex(dataDir, stageDir string, strategy RestoreStrategy) error {
	backupData, err := os.ReadFile(filepath.Join(stageDir, backupProfilesName))
	if err != nil {
		return err
	}
	var backup profileIndex
	if err := json.Unmarshal(backupData, &backup); err != nil {
		return fmt.Errorf("invalid %s: %w", backupProfilesName, err)
	}
	if backup.Entries == nil {
		backup.Entries = map[string]profileEntry{}
	}
	lock, err := filelock.Acquire(filepath.Join(dataDir, "profiles.lock"))
	if err != nil {
		return err
	}
	defer lock.Close()
	index := profileIndex{Entries: map[string]profileEntry{}}
	if strategy != RestoreStrategyOverride {
		index = loadProfileIndex(filepath.Join(dataDir, backupProfilesName))
	}
	for name, entry := range backup.Entries {
		index.Entries[name] = entry
	}
	data, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dataDir, backupProfilesName), append(data, '\n'), 0o600)
}

func reconcileActiveProfile(dataDir string) error {
	settings, err := loadSettings(filepath.Join(dataDir, backupSettingsName))
	if err != nil {
		return err
	}
	if settings.ActiveProfile == "" {
		return nil
	}
	repository, err := catalog.Open(dataDir)
	if err != nil {
		return err
	}
	store, err := repository.Load()
	if err != nil {
		return err
	}
	if store.FindProfile(settings.ActiveProfile) != nil {
		return nil
	}
	settings.ActiveProfile = ""
	return settings.save(filepath.Join(dataDir, backupSettingsName))
}

func preserveUnmanagedEntries(oldDir, dataDir string) error {
	entries, err := os.ReadDir(oldDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		switch entry.Name() {
		case backupSettingsName, backupProfilesName, backupStoreName, backupProfilesDir, catalog.LockFileName:
			continue
		}
		source := filepath.Join(oldDir, entry.Name())
		target := filepath.Join(dataDir, entry.Name())
		if err := os.Rename(source, target); err != nil {
			return fmt.Errorf("preserve %s: %w", entry.Name(), err)
		}
	}
	return nil
}
