package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var (
	ErrUnsupportedSchema = errors.New("unsupported catalog schema")
	errMalformedStore    = errors.New("malformed catalog store")
)

type Repository struct {
	dir string

	warnMu   sync.Mutex
	warnings []string
}

func Open(dir string) (*Repository, error) {
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absolute, 0o700); err != nil {
		return nil, err
	}
	if err := tightenDir(absolute); err != nil {
		return nil, err
	}
	profilesDir := filepath.Join(absolute, ProfilesDirName)
	if err := os.MkdirAll(profilesDir, 0o700); err != nil {
		return nil, err
	}
	if err := tightenDir(profilesDir); err != nil {
		return nil, err
	}
	return &Repository{dir: absolute}, nil
}

func (r *Repository) Dir() string {
	return r.dir
}

func (r *Repository) StorePath() string {
	return filepath.Join(r.dir, StoreFileName)
}

func (r *Repository) lockPath() string {
	return filepath.Join(r.dir, LockFileName)
}

func (r *Repository) LockPath() string {
	return r.lockPath()
}

func (r *Repository) AcquireLock() (func(), error) {
	lock, err := acquireLock(r.lockPath())
	if err != nil {
		return nil, err
	}
	return lock.release, nil
}

func (r *Repository) Warnings() []string {
	r.warnMu.Lock()
	defer r.warnMu.Unlock()
	return append([]string(nil), r.warnings...)
}

func (r *Repository) setWarnings(warnings []string) {
	r.warnMu.Lock()
	r.warnings = append([]string(nil), warnings...)
	r.warnMu.Unlock()
}

// Load reads the latest store. A missing store is migrated from legacy data
// and written; an unreadable store is quarantined instead of failing startup.
func (r *Repository) Load() (*Store, error) {
	lock, err := acquireLock(r.lockPath())
	if err != nil {
		return nil, err
	}
	defer lock.release()
	return r.loadLocked()
}

// Update applies a mutation under the advisory lock and writes a new
// revision, so a concurrent TUI or CLI write cannot be lost.
func (r *Repository) Update(update func(*Store) error) (*Store, error) {
	if update == nil {
		return nil, errors.New("catalog: update function is nil")
	}
	lock, err := acquireLock(r.lockPath())
	if err != nil {
		return nil, err
	}
	defer lock.release()
	store, err := r.loadLocked()
	if err != nil {
		return nil, err
	}
	if err := update(store); err != nil {
		return nil, err
	}
	if err := r.writeLocked(store); err != nil {
		return nil, err
	}
	return store, nil
}

// Validate loads the store and checks both its structure and that file and url
// profile sources exist on disk.
func (r *Repository) Validate() ([]Issue, error) {
	store, err := r.Load()
	if err != nil {
		return nil, err
	}
	issues := Validate(store)
	for index := range store.Profiles {
		profile := &store.Profiles[index]
		if profile.Type == ProfileTypeCustom || profile.Path == "" || !validProfilePath(profile.Path) {
			continue
		}
		sourcePath := filepath.Join(r.dir, filepath.FromSlash(profile.Path))
		info, statErr := os.Stat(sourcePath)
		switch {
		case errors.Is(statErr, os.ErrNotExist):
			issues = append(issues, Issue{
				Scope:    ScopeProfile,
				ItemID:   profile.ID,
				Severity: SeverityError,
				Message:  fmt.Sprintf("profile source %s is missing", profile.Path),
			})
		case statErr != nil:
			issues = append(issues, Issue{
				Scope:    ScopeProfile,
				ItemID:   profile.ID,
				Severity: SeverityError,
				Message:  fmt.Sprintf("cannot read profile source %s: %v", profile.Path, statErr),
			})
		case !info.Mode().IsRegular():
			issues = append(issues, Issue{
				Scope:    ScopeProfile,
				ItemID:   profile.ID,
				Severity: SeverityError,
				Message:  fmt.Sprintf("profile source %s is not a regular file", profile.Path),
			})
		}
	}
	sortIssues(issues)
	return issues, nil
}

func (r *Repository) loadLocked() (*Store, error) {
	warnings := make([]string, 0, 2)
	path := r.StorePath()
	data, readErr := os.ReadFile(path)
	switch {
	case readErr == nil:
		store, previous, decodeErr := decodeStore(data)
		if decodeErr == nil {
			changed, reconcileWarnings := r.reconcileProfiles(store)
			warnings = append(warnings, reconcileWarnings...)
			if previous < SchemaVersion {
				applySchemaMigration(store, previous, r.dir)
			}
			normalize(store)
			if changed || previous < SchemaVersion {
				if err := r.writeLocked(store); err != nil {
					return nil, err
				}
			}
			r.setWarnings(warnings)
			return store, nil
		}
		if !errors.Is(decodeErr, errMalformedStore) {
			return nil, decodeErr
		}
		quarantined, err := quarantineStore(path)
		if err != nil {
			return nil, err
		}
		warnings = append(warnings, fmt.Sprintf(
			"quarantined corrupt %s as %s",
			StoreFileName,
			filepath.Base(quarantined),
		))
	case errors.Is(readErr, os.ErrNotExist):
	default:
		quarantined, err := quarantineStore(path)
		if err != nil {
			return nil, err
		}
		warnings = append(warnings, fmt.Sprintf(
			"quarantined unreadable %s as %s",
			StoreFileName,
			filepath.Base(quarantined),
		))
	}

	store, migrateWarnings, err := migrate(r.dir)
	if err != nil {
		return nil, err
	}
	warnings = append(warnings, migrateWarnings...)
	normalize(store)
	if err := r.writeLocked(store); err != nil {
		return nil, err
	}
	r.setWarnings(warnings)
	return store, nil
}

func (r *Repository) writeLocked(store *Store) error {
	store.Schema = SchemaVersion
	normalize(store)
	next := *store
	next.Revision = store.Revision + 1
	data, err := json.MarshalIndent(&next, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := writeFileAtomic(r.StorePath(), data, 0o600); err != nil {
		return err
	}
	store.Revision = next.Revision
	return nil
}

func decodeStore(data []byte) (*Store, int, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var store Store
	if err := decoder.Decode(&store); err != nil {
		return nil, 0, fmt.Errorf("%w: %v", errMalformedStore, err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, 0, fmt.Errorf("%w: trailing data", errMalformedStore)
	}
	if store.Schema <= 0 {
		return nil, 0, fmt.Errorf("%w: missing schema", errMalformedStore)
	}
	if store.Schema < 2 || store.Schema > SchemaVersion {
		return nil, 0, fmt.Errorf("%w: %d", ErrUnsupportedSchema, store.Schema)
	}
	previous := store.Schema
	store.Schema = SchemaVersion
	if store.ProxyProviders == nil {
		store.ProxyProviders = []ProxyProvider{}
	}
	return &store, previous, nil
}

func quarantineStore(path string) (string, error) {
	timestamp := time.Now().UTC().Format("20060102T150405Z")
	candidate := path + ".corrupt-" + timestamp
	for index := 1; ; index++ {
		_, err := os.Stat(candidate)
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return "", err
		}
		candidate = fmt.Sprintf("%s.corrupt-%s-%d", path, timestamp, index)
	}
	if err := os.Rename(path, candidate); err != nil {
		return "", err
	}
	return candidate, nil
}

func tightenDir(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return os.Chmod(dir, 0o700)
	}
	return nil
}
