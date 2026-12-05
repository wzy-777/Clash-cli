package core

import (
	"fmt"
	"os"
	"sync"
	"sync/atomic"

	"github.com/metacubex/mihomo/common/observable"
	"github.com/metacubex/mihomo/log"
)

var debugStderr = os.Getenv("CLASH_CLI_CORE_DEBUG") != ""

func logError(format string, args ...any) {
	log.Errorln(format, args...)
	if debugStderr {
		fmt.Fprintf(os.Stderr, "[ERROR] "+format+"\n", args...)
	}
}

// mihomo emits to a subscriber under its own lock and blocks once the buffer
// is full, so the pump reads until the subscription is closed; one that stopped
// early would wedge every logger, the unsubscribe included.
type logPump struct {
	subscription observable.Subscription[log.Event]
	stopped      atomic.Bool
}

var eventLogLevel atomic.Int32

func init() {
	eventLogLevel.Store(int32(log.INFO))
}

func setEventLogLevel(level log.LogLevel) {
	eventLogLevel.Store(int32(level))
}

func (pump *logPump) run() {
	for event := range pump.subscription {
		if pump.stopped.Load() || event.LogLevel < log.LogLevel(eventLogLevel.Load()) {
			continue
		}
		sendMessage(LogMessage, event)
	}
}

func (pump *logPump) stop() {
	pump.stopped.Store(true)
	log.UnSubscribe(pump.subscription)
}

var (
	logMu     sync.Mutex
	activeLog *logPump
)

func handleStartLog() {
	logMu.Lock()
	defer logMu.Unlock()
	if activeLog != nil {
		activeLog.stop()
	}
	activeLog = &logPump{subscription: log.Subscribe()}
	go activeLog.run()
}

func handleStopLog() {
	logMu.Lock()
	defer logMu.Unlock()
	if activeLog != nil {
		activeLog.stop()
		activeLog = nil
	}
}
