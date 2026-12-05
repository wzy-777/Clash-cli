//go:build linux || darwin || freebsd

package daemon

func checkPlatform() error {
	return nil
}
