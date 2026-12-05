//go:build !unix || solaris || aix

package filelock

func Acquire(string) (*Lock, error) {
	return nil, ErrUnsupported
}

func (*Lock) Close() error {
	return ErrUnsupported
}
