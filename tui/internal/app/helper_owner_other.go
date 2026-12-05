//go:build !linux

package app

import "runtime"

func verifyInstallableHelper(string) error {
	return &installUnsupportedError{goos: runtime.GOOS}
}

type installUnsupportedError struct {
	goos string
}

func (e *installUnsupportedError) Error() string {
	return "helper installation is not supported on " + e.goos
}
