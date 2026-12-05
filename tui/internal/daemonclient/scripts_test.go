package daemonclient

import (
	"testing"

	"github.com/wzy-777/Clash-cli/tui/internal/app"
	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
)

func TestDaemonAppScriptOperations(t *testing.T) {
	application, fake := newTestApp(t)
	fake.ScriptsValue = []catalog.Script{{ID: "s1", Label: "one", Content: "main()"}}
	fake.ScriptValue = catalog.Script{ID: "s2", Label: "two", Content: "main(c)"}

	scripts, err := application.Scripts()
	if err != nil || len(scripts) != 1 || scripts[0].ID != "s1" {
		t.Fatalf("Scripts = %+v, %v", scripts, err)
	}
	added, err := application.AddScript(app.ScriptRequest{Label: "two", Content: "main()", URL: "https://example.com/s.js"})
	if err != nil || added.ID != "s2" {
		t.Fatalf("AddScript = %+v, %v", added, err)
	}
	updated, err := application.UpdateScript("two", app.ScriptRequest{Label: "third", Content: "main(c)"})
	if err != nil || updated.ID != "s2" {
		t.Fatalf("UpdateScript = %+v, %v", updated, err)
	}
	if _, err := application.FetchScript("two"); err != nil {
		t.Fatal(err)
	}
	if err := application.SetProfileScript("demo", "s2"); err != nil {
		t.Fatal(err)
	}
	if err := application.DeleteScript("two"); err != nil {
		t.Fatal(err)
	}

	calls := map[string][]string{}
	for _, call := range fake.Calls() {
		calls[call.Method] = call.Args
	}
	if got := calls["AddScript"]; len(got) != 3 || got[0] != "two" || got[2] != "https://example.com/s.js" {
		t.Fatalf("AddScript args = %+v", got)
	}
	if got := calls["UpdateScript"]; len(got) != 4 || got[0] != "two" || got[1] != "third" {
		t.Fatalf("UpdateScript args = %+v", got)
	}
	if got := calls["SetProfileScript"]; len(got) != 2 || got[0] != "demo" || got[1] != "s2" {
		t.Fatalf("SetProfileScript args = %+v", got)
	}
	if got := calls["DeleteScript"]; len(got) != 1 || got[0] != "two" {
		t.Fatalf("DeleteScript args = %+v", got)
	}
}
