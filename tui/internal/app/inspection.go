package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"time"
)

type inspectionKey struct {
	profileID        string
	profilePath      string
	profileMod       time.Time
	profileSize      int64
	custom           bool
	storeRevision    int64
	mixedPort        int
	allowLan         bool
	mode             string
	logLevel         string
	ipv6             bool
	tunStack         string
	testURL          string
	delayTestTimeout int64
	skipCertVerify   bool
	configDigest     string
}

func inspectionSettingsKey(profile Profile, settings Settings) inspectionKey {
	return inspectionKey{
		profileID:        profile.ID,
		profilePath:      profile.Path,
		custom:           profile.Custom,
		mixedPort:        settings.MixedPort,
		allowLan:         settings.AllowLan,
		mode:             settings.Mode,
		logLevel:         settings.LogLevel,
		ipv6:             settings.IPv6,
		tunStack:         settings.TunStack,
		testURL:          settings.TestURL,
		delayTestTimeout: settings.DelayTestTimeout,
		skipCertVerify:   settings.SkipCertVerify,
		configDigest:     settingsDigest(settings),
	}
}

func settingsDigest(settings Settings) string {
	data, err := json.Marshal(settings)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func newInspectionKey(profile Profile, settings Settings) (inspectionKey, error) {
	key := inspectionSettingsKey(profile, settings)
	info, err := os.Stat(profile.Path)
	if err != nil {
		return inspectionKey{}, err
	}
	key.profileMod = info.ModTime()
	key.profileSize = info.Size()
	return key, nil
}

func (a *App) newInspectionKey(profile Profile, settings Settings) (inspectionKey, error) {
	if !profile.Custom {
		return newInspectionKey(profile, settings)
	}
	key := inspectionSettingsKey(profile, settings)
	store, err := a.catalog.Load()
	if err != nil {
		return inspectionKey{}, err
	}
	key.storeRevision = store.Revision
	return key, nil
}

func (a *App) EnsureInspection() error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if a.running {
		return nil
	}
	profile, ok := a.ActiveProfile()
	if !ok {
		return errors.New("no active profile; import one first")
	}
	settings := a.GetSettings()
	key, err := a.newInspectionKey(profile, settings)
	if err != nil {
		return err
	}
	if a.inspectionValid && a.inspectionKey == key {
		return nil
	}
	if err := a.applyInspectionLocked(profile, settings); err != nil {
		return err
	}
	a.inspectionKey = key
	a.inspectionValid = true
	return nil
}

func (a *App) ApplyProfileForInspection() error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	profile, ok := a.ActiveProfile()
	if !ok {
		return errors.New("no active profile; import one first")
	}
	return a.applyInspectionLocked(profile, a.GetSettings())
}

func (a *App) applyInspectionLocked(profile Profile, settings Settings) error {
	if err := a.ensureLocalLocked(); err != nil {
		return err
	}
	settings.Tun = false
	if err := a.writeProfileConfig(profile, a.configPath, settings); err != nil {
		return err
	}
	return a.setup(a.options(settings), a.selectedMap(profile))
}
