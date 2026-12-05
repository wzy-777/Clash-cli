//go:build linux

package coreclient

import (
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

const peerCredentialsAvailable = true

func peerCredentials(conn *net.UnixConn) (uint32, uint32, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0, 0, err
	}
	var (
		cred    *unix.Ucred
		credErr error
	)
	if err := raw.Control(func(fd uintptr) {
		cred, credErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil {
		return 0, 0, err
	}
	if credErr != nil {
		return 0, 0, credErr
	}
	return cred.Uid, uint32(cred.Pid), nil
}

func checkRuntimeOwner(info os.FileInfo) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("coreclient: runtime directory owner is unavailable")
	}
	if euid := uint32(os.Geteuid()); stat.Uid != euid {
		return fmt.Errorf("coreclient: runtime directory is owned by uid %d, want %d", stat.Uid, euid)
	}
	return nil
}
