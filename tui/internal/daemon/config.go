package daemon

import (
	"time"

	"github.com/chen08209/flclash-tui/internal/control"
)

const (
	SocketName = "daemon.sock"
	LockName   = "daemon.lock"

	// EventTypeDaemonError marks a rejection event sent before a connection closes.
	EventTypeDaemonError = "daemonError"
)

type Config struct {
	DataDir    string
	SocketPath string
	Backend    control.Backend
	Prepare    func() error
}

type DialConfig struct {
	SocketPath  string
	ResponseDir string
	Timeout     time.Duration
}
