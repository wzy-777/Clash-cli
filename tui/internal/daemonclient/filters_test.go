package daemonclient

import (
	"strings"
	"testing"
)

func TestModifySettingSendsFiltersToDaemon(t *testing.T) {
	application, fake := newTestApp(t)
	if _, err := application.ModifySetting("filters", "- label: HK\n  regex: hk\n"); err != nil {
		t.Fatal(err)
	}
	for _, call := range fake.Calls() {
		if call.Method == "ModifySetting" && len(call.Args) == 2 &&
			call.Args[0] == "filters" && strings.Contains(call.Args[1], "HK") {
			return
		}
	}
	t.Fatalf("filters were not sent to the daemon: %+v", fake.Calls())
}
