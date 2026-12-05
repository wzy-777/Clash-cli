package control

import (
	"errors"
	"fmt"
)

const (
	CodeBusy                  = "busy"
	CodeConfirmationRequired  = "confirmation_required"
	CodeInternal              = "internal_error"
	CodeInvalidRequest        = "invalid_request"
	CodeNotImplemented        = "not_implemented"
	CodeRequestFailed         = "request_failed"
	CodeTimeout               = "timeout"
	CodeTransportDisconnected = "transport_disconnected"
)

const (
	ExitSuccess     = 0
	ExitFailure     = 1
	ExitUsage       = 2
	ExitUnavailable = 3
	ExitConflict    = 4
)

func ExitCode(err error) int {
	if err == nil {
		return ExitSuccess
	}
	var controlErr *Error
	if !errors.As(err, &controlErr) {
		return ExitFailure
	}
	switch controlErr.Code {
	case CodeInvalidRequest, CodeConfirmationRequired:
		return ExitUsage
	case CodeTransportDisconnected, CodeTimeout, CodeNotImplemented:
		return ExitUnavailable
	case CodeBusy:
		return ExitConflict
	default:
		return ExitFailure
	}
}

func IsNotImplemented(err error) bool {
	var controlErr *Error
	return errors.As(err, &controlErr) && controlErr.Code == CodeNotImplemented
}

type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details"`
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func Errorf(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

func asError(err error) *Error {
	var controlErr *Error
	if errors.As(err, &controlErr) {
		return controlErr
	}
	return &Error{Code: CodeRequestFailed, Message: err.Error()}
}
