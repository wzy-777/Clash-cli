package app

const DisclaimerVersion = 1

func (a *App) DisclaimerAccepted() bool {
	return a.GetSettings().AcceptedDisclaimerVersion >= DisclaimerVersion
}

func (a *App) AcceptDisclaimer() error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if a.closed.Load() {
		return ErrClosed
	}
	a.stateMu.Lock()
	a.Settings.AcceptedDisclaimerVersion = DisclaimerVersion
	settings := cloneSettings(a.Settings)
	a.stateMu.Unlock()
	if err := settings.save(a.settingsPath); err != nil {
		return err
	}
	a.publishSettingsChanged(settings)
	return nil
}
