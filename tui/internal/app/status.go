package app

import "time"

type Status struct {
	Running         bool      `json:"running"`
	Settings        Settings  `json:"settings"`
	ActiveProfile   string    `json:"active_profile"`
	DataDir         string    `json:"data_dir,omitempty"`
	Notice          string    `json:"notice"`
	NoticeAt        time.Time `json:"notice_at"`
	CoreInitialized bool      `json:"core_initialized"`
}

func (a *App) Status() Status {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	a.stateMu.RLock()
	defer a.stateMu.RUnlock()
	settings := cloneSettings(a.Settings)
	return Status{
		Running:         a.running,
		Settings:        settings,
		ActiveProfile:   settings.ActiveProfile,
		DataDir:         a.DataDir,
		Notice:          a.notice,
		NoticeAt:        a.noticeAt,
		CoreInitialized: a.coreInitialized,
	}
}
