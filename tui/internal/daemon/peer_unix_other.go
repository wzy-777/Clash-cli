//go:build unix && !linux && !darwin && !freebsd

package daemon

import (
	"errors"
	"net"
)

func peerUID(*net.UnixConn) (uint32, error) {
	return 0, errors.New("daemon: peer credentials are unavailable on this platform")
}
