package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
)

const (
	SchedulerStateFile     = "scheduler-state.json"
	DefaultSchedulerPeriod = 30 * time.Second
	DefaultSchedulerRetry  = 15 * time.Minute
	schedulerBackupTimeout = 2 * time.Minute
)

var (
	ErrUpdateInProgress = errors.New("a profile update is already running")
	ErrBackupInProgress = errors.New("a backup is already running")
)

type SchedulerState struct {
	LastUpdateAttempt   map[string]time.Time `json:"last_update_attempt,omitempty"`
	LastUpdateError     map[string]string    `json:"last_update_error,omitempty"`
	LastUpdateSuccess   map[string]time.Time `json:"last_update_success,omitempty"`
	LastResourceAttempt map[string]time.Time `json:"last_resource_attempt,omitempty"`
	LastResourceError   map[string]string    `json:"last_resource_error,omitempty"`
	LastResourceSuccess map[string]time.Time `json:"last_resource_success,omitempty"`
	LastBackupAttempt   time.Time            `json:"last_backup_attempt,omitzero"`
	LastBackupError     string               `json:"last_backup_error,omitempty"`
	LastBackupSuccess   time.Time            `json:"last_backup_success,omitzero"`
}

type scheduleBackend interface {
	DueProfiles(now time.Time) []Profile
	UpdateProfile(name string) (Profile, error)
	RuleProviders() ([]catalog.RuleProvider, error)
	SyncRuleProvider(reference string) (catalog.RuleProvider, error)
	WebDAVBackupDue(now time.Time) bool
	BackupToWebDAV(ctx context.Context) (BackupSummary, error)
	Running() bool
	GetSettings() Settings
	Reload() error
}

type Scheduler struct {
	backend   scheduleBackend
	statePath string
	period    time.Duration
	retry     time.Duration
	now       func() time.Time

	mu         sync.Mutex
	state      SchedulerState
	updating   bool
	refreshing bool
	backingUp  bool
	started    bool
	cancel     context.CancelFunc
	done       chan struct{}
}

func NewScheduler(dataDir string, backend scheduleBackend) *Scheduler {
	return &Scheduler{
		backend:   backend,
		statePath: filepath.Join(dataDir, SchedulerStateFile),
		period:    DefaultSchedulerPeriod,
		retry:     DefaultSchedulerRetry,
		now:       time.Now,
		state:     loadSchedulerState(filepath.Join(dataDir, SchedulerStateFile)),
	}
}

func NewAppScheduler(a *App) *Scheduler {
	return NewScheduler(a.DataDir, a)
}

func (a *App) StartScheduler(ctx context.Context) {
	a.schedulerMu.Lock()
	defer a.schedulerMu.Unlock()
	a.schedulerCtx = ctx
	if a.scheduler == nil {
		a.scheduler = NewAppScheduler(a)
	}
	a.scheduler.Start(ctx)
}

func (a *App) pauseScheduler() func() {
	a.schedulerMu.Lock()
	scheduler := a.scheduler
	ctx := a.schedulerCtx
	a.schedulerMu.Unlock()
	if scheduler == nil {
		return func() {}
	}
	scheduler.Stop()
	return func() {
		if ctx != nil && !a.closed.Load() {
			a.StartScheduler(ctx)
		}
	}
}

func (a *App) StopScheduler() {
	a.schedulerMu.Lock()
	scheduler := a.scheduler
	a.schedulerMu.Unlock()
	if scheduler != nil {
		scheduler.Stop()
	}
}

func loadSchedulerState(path string) SchedulerState {
	state := emptySchedulerState()
	data, err := os.ReadFile(path)
	if err != nil {
		return state
	}
	_ = json.Unmarshal(data, &state)
	return state.withMaps()
}

func emptySchedulerState() SchedulerState {
	return SchedulerState{
		LastUpdateAttempt:   map[string]time.Time{},
		LastUpdateError:     map[string]string{},
		LastUpdateSuccess:   map[string]time.Time{},
		LastResourceAttempt: map[string]time.Time{},
		LastResourceError:   map[string]string{},
		LastResourceSuccess: map[string]time.Time{},
	}
}

func (s SchedulerState) withMaps() SchedulerState {
	if s.LastUpdateAttempt == nil {
		s.LastUpdateAttempt = map[string]time.Time{}
	}
	if s.LastUpdateError == nil {
		s.LastUpdateError = map[string]string{}
	}
	if s.LastUpdateSuccess == nil {
		s.LastUpdateSuccess = map[string]time.Time{}
	}
	if s.LastResourceAttempt == nil {
		s.LastResourceAttempt = map[string]time.Time{}
	}
	if s.LastResourceError == nil {
		s.LastResourceError = map[string]string{}
	}
	if s.LastResourceSuccess == nil {
		s.LastResourceSuccess = map[string]time.Time{}
	}
	return s
}

func (s *Scheduler) saveLocked() error {
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.statePath, append(data, '\n'), 0o600)
}

func (s *Scheduler) Start(ctx context.Context) {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	runCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.done = make(chan struct{})
	s.mu.Unlock()
	go func() {
		defer close(s.done)
		ticker := time.NewTicker(s.period)
		defer ticker.Stop()
		select {
		case <-runCtx.Done():
			return
		default:
		}
		s.Tick(s.now())
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				s.Tick(s.now())
			}
		}
	}()
}

func (s *Scheduler) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	done := s.done
	s.started = false
	s.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

func (s *Scheduler) Tick(now time.Time) {
	s.runUpdate(now)
	s.runResources(now)
	s.runBackup(now)
}

func (s *Scheduler) runResources(now time.Time) bool {
	s.mu.Lock()
	if s.refreshing {
		s.mu.Unlock()
		return false
	}
	providers, err := s.backend.RuleProviders()
	if err != nil {
		s.mu.Unlock()
		return false
	}
	settings := s.backend.GetSettings()
	hours := settings.GeoUpdateInterval
	if !ValidGeoUpdateInterval(hours) {
		hours = DefaultGeoUpdateInterval
	}
	interval := time.Duration(hours) * time.Hour
	pending := make([]catalog.RuleProvider, 0, len(providers))
	for _, provider := range providers {
		if !isRemoteRuleProvider(provider.URL) {
			continue
		}
		if s.resourceDueLocked(provider.ID, now, interval) {
			pending = append(pending, provider)
		}
	}
	if len(pending) == 0 {
		s.mu.Unlock()
		return false
	}
	s.refreshing = true
	for _, provider := range pending {
		s.state.LastResourceAttempt[provider.ID] = now
		s.state.LastResourceSuccess[provider.ID] = time.Time{}
	}
	_ = s.saveLocked()
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.refreshing = false
		s.mu.Unlock()
	}()
	for _, provider := range pending {
		_, err := s.backend.SyncRuleProvider(provider.ID)
		s.recordResourceResultLocked(provider.ID, now, err)
	}
	return true
}

func isRemoteRuleProvider(address string) bool {
	address = strings.ToLower(strings.TrimSpace(address))
	return strings.HasPrefix(address, "http://") || strings.HasPrefix(address, "https://")
}

func (s *Scheduler) resourceDueLocked(id string, now time.Time, interval time.Duration) bool {
	if s.state.LastResourceError[id] != "" {
		attempt := s.state.LastResourceAttempt[id]
		if !attempt.IsZero() && now.Sub(attempt) < s.retry {
			return false
		}
	}
	success := s.state.LastResourceSuccess[id]
	if success.IsZero() {
		return true
	}
	return now.Sub(success) >= interval
}

func (s *Scheduler) recordResourceResultLocked(id string, now time.Time, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.state.LastResourceError[id] = err.Error()
		s.state.LastResourceSuccess[id] = time.Time{}
	} else {
		delete(s.state.LastResourceError, id)
		s.state.LastResourceSuccess[id] = now
	}
	_ = s.saveLocked()
}

func (s *Scheduler) runUpdate(now time.Time) bool {
	s.mu.Lock()
	if s.updating {
		s.mu.Unlock()
		return false
	}
	due := s.backend.DueProfiles(now)
	pending := make([]Profile, 0, len(due))
	for _, profile := range due {
		if !s.updateRetryPendingLocked(profile.Name, now) {
			pending = append(pending, profile)
		}
	}
	if len(pending) == 0 {
		s.mu.Unlock()
		return false
	}
	s.updating = true
	for _, profile := range pending {
		s.state.LastUpdateAttempt[profile.Name] = now
		s.state.LastUpdateSuccess[profile.Name] = time.Time{}
	}
	_ = s.saveLocked()
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.updating = false
		s.mu.Unlock()
	}()

	active := s.backend.GetSettings().ActiveProfile
	reload := false
	for _, profile := range pending {
		_, err := s.backend.UpdateProfile(profile.Name)
		if err == nil && profile.Name == active {
			reload = true
		}
		s.recordUpdateResultLocked(profile.Name, now, err)
	}
	if reload && s.backend.Running() {
		if err := s.backend.Reload(); err != nil {
			s.recordUpdateResultLocked(active, now, err)
		}
	}
	return true
}

func (s *Scheduler) recordUpdateResultLocked(name string, now time.Time, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.state.LastUpdateError[name] = err.Error()
		s.state.LastUpdateSuccess[name] = time.Time{}
	} else {
		delete(s.state.LastUpdateError, name)
		s.state.LastUpdateSuccess[name] = now
	}
	_ = s.saveLocked()
}

func (s *Scheduler) updateRetryPendingLocked(name string, now time.Time) bool {
	if s.state.LastUpdateError[name] == "" {
		return false
	}
	attempt := s.state.LastUpdateAttempt[name]
	if attempt.IsZero() {
		return false
	}
	return now.Sub(attempt) < s.retry
}

func (s *Scheduler) runBackup(now time.Time) bool {
	s.mu.Lock()
	if s.backingUp || !s.backend.WebDAVBackupDue(now) {
		s.mu.Unlock()
		return false
	}
	if s.state.LastBackupError != "" && !s.state.LastBackupAttempt.IsZero() &&
		now.Sub(s.state.LastBackupAttempt) < s.retry {
		s.mu.Unlock()
		return false
	}
	s.backingUp = true
	s.state.LastBackupAttempt = now
	_ = s.saveLocked()
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.backingUp = false
		s.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), schedulerBackupTimeout)
	defer cancel()
	_, err := s.backend.BackupToWebDAV(ctx)

	s.mu.Lock()
	if err != nil {
		s.state.LastBackupError = err.Error()
	} else {
		s.state.LastBackupError = ""
		s.state.LastBackupSuccess = now
	}
	_ = s.saveLocked()
	s.mu.Unlock()
	return true
}

func (s *Scheduler) State() SchedulerState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return SchedulerState{
		LastUpdateAttempt:   cloneTimeMap(s.state.LastUpdateAttempt),
		LastUpdateError:     cloneStringMap(s.state.LastUpdateError),
		LastUpdateSuccess:   cloneTimeMap(s.state.LastUpdateSuccess),
		LastResourceAttempt: cloneTimeMap(s.state.LastResourceAttempt),
		LastResourceError:   cloneStringMap(s.state.LastResourceError),
		LastResourceSuccess: cloneTimeMap(s.state.LastResourceSuccess),
		LastBackupAttempt:   s.state.LastBackupAttempt,
		LastBackupError:     s.state.LastBackupError,
		LastBackupSuccess:   s.state.LastBackupSuccess,
	}
}

func cloneTimeMap(source map[string]time.Time) map[string]time.Time {
	clone := make(map[string]time.Time, len(source))
	for key, value := range source {
		clone[key] = value
	}
	return clone
}

func cloneStringMap(source map[string]string) map[string]string {
	clone := make(map[string]string, len(source))
	for key, value := range source {
		clone[key] = value
	}
	return clone
}
