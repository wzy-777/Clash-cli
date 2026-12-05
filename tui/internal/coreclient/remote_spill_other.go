//go:build !linux

package coreclient

import (
	"os"
)

const remoteSpillMax = 64 << 20

func openSpillFile(string) (*os.File, error) {
	return nil, errPeerCredentialsUnavailable
}
