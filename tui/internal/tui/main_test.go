package tui

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	_ = os.Setenv("LANG", "C")
	_ = os.Setenv("LC_ALL", "C")
	os.Exit(m.Run())
}
