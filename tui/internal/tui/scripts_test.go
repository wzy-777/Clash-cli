package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/chen08209/flclash-tui/internal/app"
	"github.com/chen08209/flclash-tui/internal/catalog"
)

func seedScriptProfile(t *testing.T, model *Model) {
	t.Helper()
	repo, err := catalog.Open(model.app.StorageDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Update(func(store *catalog.Store) error {
		store.Profiles = append(store.Profiles, catalog.Profile{
			ID:        "p1",
			Label:     "demo",
			Type:      catalog.ProfileTypeFile,
			Path:      "profiles/p1.yaml",
			Overrides: catalog.EmptyOverrides(),
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(model.app.StorageDir(), "profiles"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(model.app.StorageDir(), "profiles", "p1.yaml"), []byte("proxies: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	model.profiles = []app.Profile{{ID: "p1", Name: "demo", ExtendType: catalog.ExtendTypeStandard}}
	model.profileIndex = 0
	model.page = PageProfiles
	model.menuFocus = false
}

func TestScriptsOverlayOpensAndRenders(t *testing.T) {
	model := testModel(t)
	seedScriptProfile(t, model)
	script, err := model.app.AddScript(app.ScriptRequest{Label: "marker", Content: "function main(c) { return c }"})
	if err != nil {
		t.Fatal(err)
	}
	updated, command := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	next := updated.(*Model)
	if !next.scriptsMode || command == nil {
		t.Fatalf("x did not open the scripts overlay: %+v", next.scriptsMode)
	}
	updated, _ = next.Update(command())
	next = updated.(*Model)
	if len(next.scripts) != 1 || next.scripts[0].ID != script.ID {
		t.Fatalf("scripts = %+v", next.scripts)
	}
	next.scripts[0].URL = "https://example.com/s.js"
	view := next.View()
	for _, want := range []string{"Scripts", "marker", "https://example.com/s.js", "esc close"} {
		if !strings.Contains(view, want) {
			t.Fatalf("overlay missing %q:\n%s", want, view)
		}
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEsc})
	next = updated.(*Model)
	if next.scriptsMode {
		t.Fatal("esc did not close the scripts overlay")
	}
	if view := next.View(); !strings.Contains(view, "extend: standard") {
		t.Fatalf("profile extend line is missing:\n%s", view)
	}
}

func TestScriptCreateLabelFlow(t *testing.T) {
	model := testModel(t)
	model.page = PageProfiles
	model.menuFocus = false
	model.scriptsMode = true
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	next := updated.(*Model)
	if !next.scriptNameMode {
		t.Fatal("a did not open the script label input")
	}
	next.scriptInput.SetValue("fresh")
	updated, command := next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next = updated.(*Model)
	if next.scriptNameMode || command == nil {
		t.Fatalf("label was not submitted: %v", next.scriptNameMode)
	}
	updated, _ = next.Update(command())
	next = updated.(*Model)
	if len(next.scripts) != 1 || next.scripts[0].Label != "fresh" {
		t.Fatalf("scripts = %+v", next.scripts)
	}
	if !strings.Contains(next.View(), "fresh") {
		t.Fatalf("created script is not rendered:\n%s", next.View())
	}
}

func TestScriptSelectionAndClear(t *testing.T) {
	model := testModel(t)
	seedScriptProfile(t, model)
	script, err := model.app.AddScript(app.ScriptRequest{Label: "marker", Content: "function main(c) { return c }"})
	if err != nil {
		t.Fatal(err)
	}
	model.scripts = []catalog.Script{script}
	model.scriptsMode = true
	updated, command := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next := updated.(*Model)
	if command == nil {
		t.Fatal("enter did not select the script")
	}
	updated, _ = next.Update(command())
	next = updated.(*Model)
	if next.err != "" {
		t.Fatalf("selection error = %s", next.err)
	}
	info, err := next.app.ProfileExtension("demo")
	if err != nil {
		t.Fatal(err)
	}
	if info.ScriptID != script.ID || info.ExtendType != catalog.ExtendTypeScript || info.ScriptLabel != "marker" {
		t.Fatalf("extension info = %+v", info)
	}
	next.scriptsMode = false
	if !strings.Contains(next.View(), "extend: script") || !strings.Contains(next.View(), "script: marker") {
		t.Fatalf("selection is not rendered:\n%s", next.View())
	}
	next.scriptsMode = true

	updated, command = next.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	next = updated.(*Model)
	if command == nil {
		t.Fatal("c did not clear the script")
	}
	updated, _ = next.Update(command())
	next = updated.(*Model)
	info, err = next.app.ProfileExtension("demo")
	if err != nil {
		t.Fatal(err)
	}
	if info.ScriptID != "" {
		t.Fatalf("script was not cleared: %+v", info)
	}
}

func TestScriptDeleteConfirmation(t *testing.T) {
	model := testModel(t)
	seedScriptProfile(t, model)
	script, err := model.app.AddScript(app.ScriptRequest{Label: "marker", Content: "function main(c) { return c }"})
	if err != nil {
		t.Fatal(err)
	}
	model.scripts = []catalog.Script{script}
	model.scriptsMode = true
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("d")})
	next := updated.(*Model)
	if next.confirmScript != script.ID {
		t.Fatalf("delete confirmation = %q", next.confirmScript)
	}
	updated, command := next.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	next = updated.(*Model)
	if command == nil {
		t.Fatal("confirmed delete produced no command")
	}
	updated, _ = next.Update(command())
	next = updated.(*Model)
	if next.err != "" {
		t.Fatalf("delete error = %s", next.err)
	}
	if len(next.scripts) != 0 {
		t.Fatalf("scripts = %+v", next.scripts)
	}
}
