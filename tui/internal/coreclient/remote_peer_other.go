//go:build !linux

package coreclient

import (
	"net"
	"os"
)

const peerCredentialsAvailable = false

func peerCredentials(*net.UnixConn) (uint32, uint32, error) {
	return 0, 0, errPeerCredentialsUnavailable
}

func checkRuntimeOwner(os.FileInfo) error {
	return errPeerCredentialsUnavailable
}
