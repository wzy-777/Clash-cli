package app

import (
	"encoding/json"

	"core"

	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
	"github.com/wzy-777/Clash-cli/tui/internal/coreclient"
)

const (
	EventTypeSettingsChanged = "app.settingsChanged"
	EventTypeProfilesChanged = "app.profilesChanged"
	EventTypeCoreState       = "app.coreState"
	EventTypeBackupFinished  = "app.backupFinished"
	EventTypeUpdateFinished  = "app.updateFinished"
	EventTypeRulesChanged    = "app.rulesChanged"
	EventTypeRouteChanged    = "app.routeChanged"
)

const maxRecentLogs = 500

func (a *App) updateCatalog(update func(*catalog.Store) error) (*catalog.Store, error) {
	store, err := a.catalog.Update(update)
	if err != nil {
		return nil, err
	}
	revision := store.Revision
	a.recordCatalogRevision(revision)
	a.publishAppEvent(EventTypeProfilesChanged, AppEvent{Revision: revision})
	return store, nil
}

func (a *App) updateCatalogAndReload(update func(*catalog.Store) error) error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if a.closed.Load() {
		return ErrClosed
	}
	if _, err := a.catalog.Update(update); err != nil {
		return err
	}
	if !a.running {
		return nil
	}
	return a.reloadLocked()
}

type AppEvent struct {
	Settings      *Settings        `json:"settings,omitempty"`
	Running       *bool            `json:"running,omitempty"`
	ActiveProfile string           `json:"active_profile,omitempty"`
	Revision      int64            `json:"revision,omitempty"`
	Profile       string           `json:"profile,omitempty"`
	Error         string           `json:"error,omitempty"`
	Summary       *BackupSummary   `json:"summary,omitempty"`
	Notice        string           `json:"notice,omitempty"`
	Route         *core.RouteState `json:"route,omitempty"`
	HostEpoch     uint64           `json:"host_epoch,omitempty"`
}

func AppEventOf(event coreclient.Event) (AppEvent, bool) {
	switch event.Type {
	case EventTypeSettingsChanged, EventTypeProfilesChanged, EventTypeCoreState,
		EventTypeBackupFinished, EventTypeUpdateFinished, EventTypeRulesChanged,
		EventTypeRouteChanged:
	default:
		return AppEvent{}, false
	}
	var payload AppEvent
	if err := json.Unmarshal(event.Data, &payload); err != nil {
		return AppEvent{}, false
	}
	return payload, true
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (a *App) publishAppEvent(eventType string, payload AppEvent) {
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	a.publishEvent(coreclient.Event{Type: eventType, Data: data})
}

func (a *App) publishSettingsChanged(settings Settings) {
	settings = cloneSettings(settings)
	a.publishAppEvent(EventTypeSettingsChanged, AppEvent{
		Settings:      &settings,
		ActiveProfile: settings.ActiveProfile,
	})
}

func (a *App) publishCoreState() {
	running := a.running
	settings := a.GetSettings()
	a.publishAppEvent(EventTypeCoreState, AppEvent{
		Running:       &running,
		Settings:      &settings,
		ActiveProfile: settings.ActiveProfile,
	})
}

type SinkID uint64

func (a *App) AddSink(sink func(coreclient.Event)) SinkID {
	if sink == nil {
		return 0
	}
	a.sinksMu.Lock()
	defer a.sinksMu.Unlock()
	a.nextSink++
	id := a.nextSink
	if a.sinks == nil {
		a.sinks = map[SinkID]func(coreclient.Event){}
	}
	a.sinks[id] = sink
	return id
}

func (a *App) RemoveSink(id SinkID) {
	a.sinksMu.Lock()
	defer a.sinksMu.Unlock()
	delete(a.sinks, id)
}

func (a *App) dispatchCoreEvents(data []byte) {
	for _, event := range coreclient.ParseEvents(data) {
		a.publishEvent(event)
	}
}

// Sinks run on the core event callback goroutine and must not block. A sink
// must not call an App method that takes lifecycleMu while Close is detaching.
func (a *App) publishEvent(event coreclient.Event) {
	if event.Type == "routeChanged" {
		a.handleRouteEvent(event)
	}
	if event.Type == coreclient.EventTypeLog {
		a.logMu.Lock()
		if len(a.recentLogs) == maxRecentLogs {
			copy(a.recentLogs, a.recentLogs[1:])
			a.recentLogs[len(a.recentLogs)-1] = event
		} else {
			a.recentLogs = append(a.recentLogs, event)
		}
		a.logMu.Unlock()
	}
	select {
	case a.events <- event:
	default:
	}
	a.sinksMu.RLock()
	sinks := make([]func(coreclient.Event), 0, len(a.sinks))
	for _, sink := range a.sinks {
		sinks = append(sinks, sink)
	}
	a.sinksMu.RUnlock()
	for _, sink := range sinks {
		sink(event)
	}
}

func (a *App) RecentLogs() []coreclient.Event {
	a.logMu.Lock()
	defer a.logMu.Unlock()
	return append([]coreclient.Event(nil), a.recentLogs...)
}
