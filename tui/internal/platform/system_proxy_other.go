//go:build !linux && !darwin

package platform

import "errors"

func SetSystemProxy(int, bool, []string) error {
	return errors.New("system proxy is not implemented on this platform")
}

func CheckTunPrivilege() error {
	return errors.New("TUN is not implemented on this platform")
}
