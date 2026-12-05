package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/chen08209/flclash-tui/internal/coreclient"
	"github.com/chen08209/flclash-tui/internal/helperclient"
)

const (
	helperOperationTimeout = 30 * time.Second
	remoteAcceptTimeout    = 30 * time.Second
)

func newSessionID() (string, error) {
	var buffer [16]byte
	if _, err := rand.Read(buffer[:]); err != nil {
		return "", fmt.Errorf("generate core session id: %w", err)
	}
	return hex.EncodeToString(buffer[:]), nil
}

func helperConfig() helperclient.Config {
	return helperclient.Config{
		SocketPath: os.Getenv("FLCLASH_TUI_HELPER_SOCKET"),
		CorePath:   os.Getenv("FLCLASH_TUI_CORE"),
		Timeout:    helperOperationTimeout,
	}
}

func remoteRuntimeDir() (string, error) {
	wanted := filepath.Join("/run/user", strconv.Itoa(os.Getuid()))
	if candidate := os.Getenv("XDG_RUNTIME_DIR"); candidate != "" && filepath.Clean(candidate) == wanted {
		return wanted, nil
	}
	info, err := os.Stat(wanted)
	if err != nil {
		return "", fmt.Errorf("TUN mode needs the helper-owned runtime directory %s: %w", wanted, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("TUN mode runtime path %s is not a directory", wanted)
	}
	return wanted, nil
}

func (a *App) startRemoteLocked(profile Profile, settings Settings) error {
	if err := a.writeProfileConfig(profile, a.configPath, settings); err != nil {
		return err
	}
	helper, err := helperclient.New(helperConfig())
	if err != nil {
		return fmt.Errorf("TUN helper: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, err := helper.Ping(ctx); err != nil {
		return fmt.Errorf("TUN helper is not available: %w (run: flclash-tui helper status)", err)
	}
	runtimeDir, err := remoteRuntimeDir()
	if err != nil {
		return err
	}
	sessionID, err := newSessionID()
	if err != nil {
		return err
	}
	remote, err := coreclient.NewRemote(coreclient.RemoteConfig{
		DataDir:    a.DataDir,
		RuntimeDir: runtimeDir,
		SessionID:  sessionID,
		Timeouts:   coreclient.RemoteTimeouts{Accept: remoteAcceptTimeout},
	})
	if err != nil {
		return err
	}
	if err := remote.Listen(); err != nil {
		return err
	}
	fail := func(primary error) error {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), helperOperationTimeout)
		_, stopErr := helper.Stop(stopCtx, sessionID)
		stopCancel()
		remote.Close()
		restoreErr := a.ensureLocalLocked()
		return errors.Join(primary, stopErr, restoreErr)
	}
	if err := a.shutdownLocalLocked(); err != nil {
		return fail(err)
	}
	start, err := helper.Start(ctx, sessionID, remote.SocketPath())
	if err != nil {
		return fail(err)
	}
	if err := remote.SetCorePID(start.PID); err != nil {
		return fail(err)
	}
	if err := remote.Accept(); err != nil {
		return fail(err)
	}
	if err := remote.Init(0); err != nil {
		return fail(err)
	}
	if err := remote.StartLog(); err != nil {
		return fail(err)
	}
	if err := remote.SetupConfig(a.options(settings), a.selectedMap(profile)); err != nil {
		return fail(err)
	}
	if err := remote.StartListener(); err != nil {
		return fail(err)
	}
	a.remote = remote
	a.helper = helper
	a.sessionID = sessionID
	a.setClient(remote)
	go a.consumeRemoteEvents(remote)
	return nil
}

func (a *App) startLocalLocked(profile Profile, settings Settings) error {
	if err := a.ensureLocalLocked(); err != nil {
		return err
	}
	if err := a.writeProfileConfig(profile, a.configPath, settings); err != nil {
		return err
	}
	if err := a.activeClient().SetupConfig(a.options(settings), a.selectedMap(profile)); err != nil {
		if coreclient.IsConfigRejected(err) {
			_ = a.local.StopListener()
		}
		return err
	}
	if err := a.activeClient().StartListener(); err != nil {
		_ = a.local.StopListener()
		return err
	}
	return nil
}

func (a *App) ensureLocalLocked() error {
	if a.remote != nil || a.running || a.coreInitialized {
		return nil
	}
	initialized, err := a.local.Initialized()
	if err != nil {
		return err
	}
	if !initialized {
		if err := a.local.Init(0); err != nil {
			return err
		}
	}
	a.coreInitialized = true
	a.inspectionValid = false
	return a.local.StartLog()
}

func (a *App) shutdownLocalLocked() error {
	if !a.coreInitialized {
		return nil
	}
	_ = a.local.StopListener()
	logErr := a.local.StopLog()
	a.local.Shutdown()
	a.coreInitialized = false
	a.inspectionValid = false
	return logErr
}

func (a *App) stopRemoteLocked() error {
	if a.remote == nil {
		return nil
	}
	remote := a.remote
	helper := a.helper
	sessionID := a.sessionID
	a.remote = nil
	a.helper = nil
	a.sessionID = ""
	a.setClient(a.local)

	var errs []error
	if helper != nil && sessionID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), helperOperationTimeout)
		result, err := helper.Stop(ctx, sessionID)
		cancel()
		if err != nil {
			var helperErr *helperclient.Error
			if !errors.As(err, &helperErr) || helperErr.Code != "sessionMismatch" {
				errs = append(errs, fmt.Errorf("stop privileged core: %w", err))
			}
		} else if !result.Stopped && result.Reason != "notRunning" {
			errs = append(errs, fmt.Errorf("helper did not stop the core: %s", result.Reason))
		}
	}
	remote.Close()
	return errors.Join(errs...)
}

func (a *App) consumeRemoteEvents(remote *coreclient.RemoteClient) {
	for batch := range remote.Events() {
		for _, event := range batch {
			a.publishEvent(event)
		}
	}
	a.remoteEnded(remote)
}

func (a *App) remoteEnded(remote *coreclient.RemoteClient) {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if a.remote != remote {
		return
	}
	a.running = false
	stopErr := a.stopRemoteLocked()
	proxyErr := a.clearSystemProxyLocked()
	restoreErr := a.ensureLocalLocked()
	a.inspectionValid = false
	if err := errors.Join(stopErr, proxyErr, restoreErr); err != nil {
		a.setNotice("privileged core exited: " + err.Error())
		a.publishCoreState()
		return
	}
	a.setNotice("privileged core exited")
	a.publishCoreState()
}
