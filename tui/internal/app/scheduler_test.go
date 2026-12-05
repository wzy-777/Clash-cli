package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/chen08209/flclash-tui/internal/catalog"
)

type fakeScheduleBackend struct {
	mu sync.Mutex

	profile       Profile
	profiles      []Profile
	updateDue     bool
	updateErr     error
	updateCalls   int
	updateStarted chan struct{}
	updateRelease chan struct{}
	running       bool
	settings      Settings
	reloadCalls   int

	backupDue     bool
	backupErr     error
	backupCalls   int
	backupStarted chan struct{}
	backupRelease chan struct{}

	ruleProviders   []catalog.RuleProvider
	resourceErr     error
	resourceCalls   int
	resourceStarted chan struct{}
	resourceRelease chan struct{}
}

func (f *fakeScheduleBackend) RuleProviders() ([]catalog.RuleProvider, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]catalog.RuleProvider(nil), f.ruleProviders...), nil
}

func (f *fakeScheduleBackend) SyncRuleProvider(reference string) (catalog.RuleProvider, error) {
	f.mu.Lock()
	f.resourceCalls++
	started := f.resourceStarted
	release := f.resourceRelease
	err := f.resourceErr
	f.mu.Unlock()
	if started != nil {
		close(started)
	}
	if release != nil {
		<-release
	}
	return catalog.RuleProvider{ID: reference}, err
}

func (f *fakeScheduleBackend) DueProfiles(time.Time) []Profile {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.updateDue {
		return []Profile{}
	}
	if len(f.profiles) > 0 {
		return f.profiles
	}
	return []Profile{f.profile}
}

func (f *fakeScheduleBackend) UpdateProfile(string) (Profile, error) {
	f.mu.Lock()
	f.updateCalls++
	started := f.updateStarted
	release := f.updateRelease
	err := f.updateErr
	profile := f.profile
	f.mu.Unlock()
	if started != nil {
		close(started)
	}
	if release != nil {
		<-release
	}
	return profile, err
}

func (f *fakeScheduleBackend) WebDAVBackupDue(time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.backupDue
}

func (f *fakeScheduleBackend) BackupToWebDAV(context.Context) (BackupSummary, error) {
	f.mu.Lock()
	f.backupCalls++
	started := f.backupStarted
	release := f.backupRelease
	err := f.backupErr
	f.mu.Unlock()
	if started != nil {
		close(started)
	}
	if release != nil {
		<-release
	}
	return BackupSummary{}, err
}

func (f *fakeScheduleBackend) Running() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running
}

func (f *fakeScheduleBackend) GetSettings() Settings {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.settings
}

func (f *fakeScheduleBackend) Reload() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reloadCalls++
	return nil
}

func (f *fakeScheduleBackend) counts() (updates, reloads, backups int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.updateCalls, f.reloadCalls, f.backupCalls
}

func (f *fakeScheduleBackend) resourceCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.resourceCalls
}

func remoteRuleProvider(id, label string) catalog.RuleProvider {
	return catalog.RuleProvider{ID: id, Label: label, URL: "https://example.com/" + id + ".yaml"}
}

func TestSchedulerRefreshesDueRemoteRuleProviders(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	backend := &fakeScheduleBackend{
		settings: Settings{GeoUpdateInterval: 24},
		ruleProviders: []catalog.RuleProvider{
			remoteRuleProvider("remote", "remote"),
			{ID: "local", Label: "local", URL: "/tmp/local.yaml"},
		},
	}
	scheduler := NewScheduler(t.TempDir(), backend)
	scheduler.Tick(now)
	if calls := backend.resourceCount(); calls != 1 {
		t.Fatalf("resource refresh calls = %d", calls)
	}
	state := scheduler.State()
	if !state.LastResourceSuccess["remote"].Equal(now) {
		t.Fatalf("resource success = %v", state.LastResourceSuccess["remote"])
	}
	if !state.LastResourceAttempt["local"].IsZero() {
		t.Fatalf("local rule provider was refreshed")
	}
	scheduler.Tick(now.Add(time.Hour))
	if calls := backend.resourceCount(); calls != 1 {
		t.Fatalf("resource refresh ran before the interval: %d", calls)
	}
	scheduler.Tick(now.Add(25 * time.Hour))
	if calls := backend.resourceCount(); calls != 2 {
		t.Fatalf("resource refresh calls after the interval = %d", calls)
	}
}

func TestSchedulerRetriesFailedResourceRefresh(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	backend := &fakeScheduleBackend{
		settings:      Settings{GeoUpdateInterval: 24},
		ruleProviders: []catalog.RuleProvider{remoteRuleProvider("remote", "remote")},
		resourceErr:   errors.New("download failed"),
	}
	scheduler := NewScheduler(t.TempDir(), backend)
	scheduler.Tick(now)
	if calls := backend.resourceCount(); calls != 1 {
		t.Fatalf("resource refresh calls = %d", calls)
	}
	state := scheduler.State()
	if state.LastResourceError["remote"] == "" || !state.LastResourceSuccess["remote"].IsZero() {
		t.Fatalf("failure state = %+v", state)
	}
	scheduler.Tick(now.Add(time.Minute))
	if calls := backend.resourceCount(); calls != 1 {
		t.Fatalf("failed refresh was retried before the delay: %d", calls)
	}
	backend.resourceErr = nil
	scheduler.Tick(now.Add(16 * time.Minute))
	if calls := backend.resourceCount(); calls != 2 {
		t.Fatalf("resource refresh calls after retry delay = %d", calls)
	}
	state = scheduler.State()
	if state.LastResourceError["remote"] != "" || state.LastResourceSuccess["remote"].IsZero() {
		t.Fatalf("success state = %+v", state)
	}
}

func TestSchedulerSerializesResourceRefreshes(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	started := make(chan struct{})
	release := make(chan struct{})
	backend := &fakeScheduleBackend{
		settings:        Settings{GeoUpdateInterval: 24},
		ruleProviders:   []catalog.RuleProvider{remoteRuleProvider("remote", "remote")},
		resourceStarted: started,
		resourceRelease: release,
	}
	scheduler := NewScheduler(t.TempDir(), backend)
	done := make(chan struct{})
	go func() {
		defer close(done)
		scheduler.Tick(now)
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("resource refresh did not start")
	}
	secondDone := make(chan struct{})
	go func() {
		defer close(secondDone)
		scheduler.Tick(now)
	}()
	select {
	case <-secondDone:
	case <-time.After(time.Second):
		t.Fatal("concurrent resource refresh was not rejected")
	}
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("resource refresh did not finish")
	}
	if calls := backend.resourceCount(); calls != 1 {
		t.Fatalf("resource refresh calls = %d", calls)
	}
}

func TestSchedulerResourceStatePersists(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	dir := t.TempDir()
	backend := &fakeScheduleBackend{
		settings:      Settings{GeoUpdateInterval: 24},
		ruleProviders: []catalog.RuleProvider{remoteRuleProvider("remote", "remote")},
	}
	NewScheduler(dir, backend).Tick(now)
	reopened := NewScheduler(dir, backend)
	if got := reopened.State().LastResourceSuccess["remote"]; !got.Equal(now) {
		t.Fatalf("persisted resource success = %v", got)
	}
}

func TestSchedulerRunsDueUpdateAndPersistsState(t *testing.T) {
	dir := t.TempDir()
	backend := &fakeScheduleBackend{
		profile:   Profile{Name: "demo"},
		updateDue: true,
		running:   true,
		settings:  Settings{ActiveProfile: "demo"},
	}
	scheduler := NewScheduler(dir, backend)
	now := time.Unix(1_700_000_000, 0)
	scheduler.Tick(now)
	updates, reloads, _ := backend.counts()
	if updates != 1 || reloads != 1 {
		t.Fatalf("updates = %d, reloads = %d", updates, reloads)
	}
	state := scheduler.State()
	if !state.LastUpdateSuccess["demo"].Equal(now) {
		t.Fatalf("state = %+v", state)
	}
	if _, err := os.Stat(filepath.Join(dir, SchedulerStateFile)); err != nil {
		t.Fatalf("state file: %v", err)
	}
}

func TestSchedulerUpdatesEveryDueProfile(t *testing.T) {
	backend := &fakeScheduleBackend{
		profiles:  []Profile{{Name: "one"}, {Name: "two"}},
		updateDue: true,
		running:   true,
		settings:  Settings{ActiveProfile: "two"},
	}
	scheduler := NewScheduler(t.TempDir(), backend)
	now := time.Unix(1_700_000_000, 0)
	scheduler.Tick(now)
	updates, reloads, _ := backend.counts()
	if updates != 2 || reloads != 1 {
		t.Fatalf("updates = %d, reloads = %d", updates, reloads)
	}
	state := scheduler.State()
	if !state.LastUpdateSuccess["one"].Equal(now) || !state.LastUpdateSuccess["two"].Equal(now) {
		t.Fatalf("state = %+v", state)
	}
}

func TestSchedulerSkipsWhenNotDue(t *testing.T) {
	backend := &fakeScheduleBackend{profile: Profile{Name: "demo"}}
	scheduler := NewScheduler(t.TempDir(), backend)
	scheduler.Tick(time.Unix(1, 0))
	if updates, _, backups := backend.counts(); updates != 0 || backups != 0 {
		t.Fatalf("updates = %d, backups = %d", updates, backups)
	}
}

func TestSchedulerRetriesFailedUpdateAfterDelay(t *testing.T) {
	dir := t.TempDir()
	backend := &fakeScheduleBackend{
		profile:   Profile{Name: "demo"},
		updateDue: true,
		updateErr: errors.New("network down"),
	}
	scheduler := NewScheduler(dir, backend)
	now := time.Unix(1_700_000_000, 0)
	scheduler.Tick(now)
	if updates, _, _ := backend.counts(); updates != 1 {
		t.Fatalf("updates = %d", updates)
	}

	reopened := NewScheduler(dir, backend)
	reopened.retry = DefaultSchedulerRetry
	reopened.Tick(now.Add(time.Minute))
	if updates, _, _ := backend.counts(); updates != 1 {
		t.Fatalf("failed update retried before the delay: %d", updates)
	}
	reopened.Tick(now.Add(DefaultSchedulerRetry + time.Second))
	if updates, _, _ := backend.counts(); updates != 2 {
		t.Fatalf("updates after the retry delay = %d", updates)
	}
}

func TestSchedulerUpdateOverlapGuard(t *testing.T) {
	backend := &fakeScheduleBackend{
		profile:       Profile{Name: "demo"},
		updateDue:     true,
		updateStarted: make(chan struct{}),
		updateRelease: make(chan struct{}),
	}
	scheduler := NewScheduler(t.TempDir(), backend)
	done := make(chan struct{})
	go func() {
		defer close(done)
		scheduler.Tick(time.Unix(1_700_000_000, 0))
	}()
	<-backend.updateStarted
	scheduler.Tick(time.Unix(1_700_000_001, 0))
	close(backend.updateRelease)
	<-done
	if updates, _, _ := backend.counts(); updates != 1 {
		t.Fatalf("overlapping updates = %d", updates)
	}
}

func TestSchedulerRunsDueBackupAndPersistsState(t *testing.T) {
	dir := t.TempDir()
	backend := &fakeScheduleBackend{backupDue: true}
	scheduler := NewScheduler(dir, backend)
	now := time.Unix(1_700_000_000, 0)
	scheduler.Tick(now)
	if _, _, backups := backend.counts(); backups != 1 {
		t.Fatalf("backups = %d", backups)
	}
	state := scheduler.State()
	if !state.LastBackupSuccess.Equal(now) {
		t.Fatalf("state = %+v", state)
	}
}

func TestSchedulerBackupOverlapGuard(t *testing.T) {
	backend := &fakeScheduleBackend{
		backupDue:     true,
		backupStarted: make(chan struct{}),
		backupRelease: make(chan struct{}),
	}
	scheduler := NewScheduler(t.TempDir(), backend)
	done := make(chan struct{})
	go func() {
		defer close(done)
		scheduler.Tick(time.Unix(1_700_000_000, 0))
	}()
	<-backend.backupStarted
	scheduler.Tick(time.Unix(1_700_000_001, 0))
	close(backend.backupRelease)
	<-done
	if _, _, backups := backend.counts(); backups != 1 {
		t.Fatalf("overlapping backups = %d", backups)
	}
}

func TestSchedulerStartAndStop(t *testing.T) {
	backend := &fakeScheduleBackend{}
	scheduler := NewScheduler(t.TempDir(), backend)
	scheduler.period = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	scheduler.Start(ctx)
	scheduler.Start(ctx)
	cancel()
	scheduler.Stop()
}
