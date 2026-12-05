//go:build !android

package core

import (
	"encoding/json"
	"fmt"
	"sync"
)

var (
	hostListenerMu sync.RWMutex
	hostListener   func([]byte)
)

func InvokeMethod(data string, reply func([]byte)) {
	defer func() {
		if r := recover(); r != nil {
			logError("panic in invokeMethod: %v\n%s", r, stackTrace())
			reply(encodeResponse(MethodResponse{Error: &MethodError{
				Code:    "internal_error",
				Message: fmt.Sprintf("internal panic: %v", r),
			}}))
		}
	}()
	call := &MethodCall{}
	if err := json.Unmarshal([]byte(data), call); err != nil {
		reply(encodeResponse(MethodResponse{Error: &MethodError{
			Code:    "invalid_method_call",
			Message: err.Error(),
		}}))
		return
	}
	dispatchMethodCall(call, reply)
}

func SetEventListener(listener func([]byte)) { // nil restores the desktop IPC path
	hostListenerMu.Lock()
	hostListener = listener
	hostListenerMu.Unlock()
}

func Shutdown() {
	defer func() {
		if r := recover(); r != nil {
			logError("panic in shutdown: %v\n%s", r, stackTrace())
		}
	}()
	handleShutdown()
}
