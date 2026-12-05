// Package filelock provides an exclusive advisory lock around one file.
package filelock

import (
	"errors"
	"os"
)

var ErrUnsupported = errors.New("filelock: unsupported on this platform")

type Lock struct {
	file *os.File
}

func open(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}
