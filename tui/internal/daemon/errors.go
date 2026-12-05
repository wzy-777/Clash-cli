package daemon

import (
	"errors"
	"fmt"
)

var (
	ErrAlreadyRunning = errors.New("daemon: another instance is already running")
	ErrNotRunning     = errors.New("daemon: no instance is running")
	ErrUnsupported    = errors.New("daemon: unsupported on this platform")
)

type AlreadyRunningError struct {
	PID int
}

func (e *AlreadyRunningError) Error() string {
	if e.PID > 0 {
		return fmt.Sprintf("daemon: another instance is already running (pid %d)", e.PID)
	}
	return ErrAlreadyRunning.Error()
}

func (e *AlreadyRunningError) Unwrap() error {
	return ErrAlreadyRunning
}
