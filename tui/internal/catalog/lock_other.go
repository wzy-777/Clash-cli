//go:build !unix || solaris || aix

package catalog

import (
	"errors"
	"os"
)

func lockFile(*os.File) error {
	return errors.New("catalog: file locking is not supported on this platform")
}

func unlockFile(*os.File) error {
	return nil
}
