package app

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"sync"
	"time"
)

const externalWatchInterval = time.Second

type fileStamp struct {
	modTime time.Time
	size    int64
	exists  bool
}

func stampFile(path string) fileStamp {
	info, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{modTime: info.ModTime(), size: info.Size(), exists: true}
}

type coherenceState struct {
	mu              sync.Mutex
	settings        fileStamp
	store           fileStamp
	config          fileStamp
	catalogRevision int64
}

func (a *App) startExternalWatch() {
	ctx, cancel := context.WithCancel(context.Background())
	a.watchCancel = cancel
	a.watchWG.Add(1)
	go func() {
		defer a.watchWG.Done()
		ticker := time.NewTicker(externalWatchInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.reconcileExternalState()
			}
		}
	}()
}

func (a *App) stopExternalWatch() {
	if a.watchCancel != nil {
		a.watchCancel()
	}
}

func (a *App) reconcileExternalState() {
	if a.closed.Load() {
		return
	}
	a.reconcileExternalSettings()
	a.reconcileExternalCatalog()
	a.reconcileExternalConfig()
}

func (a *App) reconcileExternalSettings() {
	stamp := stampFile(a.settingsPath)
	if !a.takeStamp(&a.coherence.settings, stamp) {
		return
	}
	a.applyExternalSettings()
}

func (a *App) applyExternalSettings() {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if a.closed.Load() {
		return
	}
	loaded, err := loadSettings(a.settingsPath)
	if err != nil {
		return
	}
	current := a.GetSettings()
	if reflect.DeepEqual(loaded, current) {
		return
	}
	a.stateMu.Lock()
	a.Settings = loaded
	a.stateMu.Unlock()
	a.publishSettingsChanged(loaded)
	if !a.running {
		if !loaded.SystemProxy {
			_ = a.clearSystemProxyLocked()
		}
		return
	}
	var errs []error
	if loaded.Tun != current.Tun {
		errs = append(errs, a.restartLocked())
	} else {
		errs = append(errs, a.reloadLocked())
	}
	errs = append(errs, a.applySystemProxyLocked(loaded.SystemProxy))
	for _, applyErr := range errs {
		if applyErr != nil {
			a.setNotice("external settings: " + applyErr.Error())
			return
		}
	}
}

func (a *App) reconcileExternalCatalog() {
	stamp := stampFile(a.catalog.StorePath())
	a.coherence.mu.Lock()
	previous := a.coherence.store
	a.coherence.store = stamp
	a.coherence.mu.Unlock()
	if stamp == previous {
		return
	}
	data, err := os.ReadFile(a.catalog.StorePath())
	if err != nil {
		return
	}
	var store struct {
		Revision int64 `json:"revision"`
	}
	if err := json.Unmarshal(data, &store); err != nil {
		return
	}
	a.coherence.mu.Lock()
	a.coherence.catalogRevision = store.Revision
	a.coherence.mu.Unlock()
	a.publishAppEvent(EventTypeProfilesChanged, AppEvent{Revision: store.Revision})
}

func (a *App) reconcileExternalConfig() {
	stamp := stampFile(a.configPath)
	if a.takeStamp(&a.coherence.config, stamp) {
		a.publishAppEvent(EventTypeRulesChanged, AppEvent{})
	}
}

func (a *App) takeStamp(target *fileStamp, stamp fileStamp) bool {
	a.coherence.mu.Lock()
	defer a.coherence.mu.Unlock()
	if *target == stamp {
		return false
	}
	*target = stamp
	return true
}

func (a *App) recordCatalogRevision(revision int64) {
	a.coherence.mu.Lock()
	a.coherence.store = stampFile(a.catalog.StorePath())
	a.coherence.catalogRevision = revision
	a.coherence.mu.Unlock()
}

func (a *App) recordConfigStamp() {
	a.coherence.mu.Lock()
	a.coherence.config = stampFile(a.configPath)
	a.coherence.mu.Unlock()
}

func (a *App) CatalogRevision() int64 {
	a.coherence.mu.Lock()
	defer a.coherence.mu.Unlock()
	return a.coherence.catalogRevision
}

func (a *App) recordInitialStamps() {
	if data, err := os.ReadFile(a.catalog.StorePath()); err == nil {
		var store struct {
			Revision int64 `json:"revision"`
		}
		if json.Unmarshal(data, &store) == nil {
			a.coherence.mu.Lock()
			a.coherence.catalogRevision = store.Revision
			a.coherence.mu.Unlock()
		}
	}
	a.coherence.mu.Lock()
	a.coherence.settings = stampFile(a.settingsPath)
	a.coherence.store = stampFile(a.catalog.StorePath())
	a.coherence.config = stampFile(a.configPath)
	a.coherence.mu.Unlock()
}
