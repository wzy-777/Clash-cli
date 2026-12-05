//go:build unix && !linux && !darwin && !freebsd

package daemon

func checkPlatform() error {
	return ErrUnsupported
}
