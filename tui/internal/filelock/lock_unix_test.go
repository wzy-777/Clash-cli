//go:build unix && !solaris && !aix

package filelock

import (
	"path/filepath"
	"testing"
	"time"
)

func TestLockIsExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	first, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	acquired := make(chan *Lock, 1)
	go func() {
		second, err := Acquire(path)
		if err != nil {
			acquired <- nil
			return
		}
		acquired <- second
	}()
	select {
	case <-acquired:
		t.Fatal("second lock was acquired while the first was held")
	case <-time.After(100 * time.Millisecond):
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case second := <-acquired:
		if second == nil {
			t.Fatal("second lock failed")
		}
		_ = second.Close()
	case <-time.After(2 * time.Second):
		t.Fatal("second lock did not acquire after release")
	}
}
