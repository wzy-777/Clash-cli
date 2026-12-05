package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/chen08209/flclash-tui/internal/app"
	"github.com/chen08209/flclash-tui/internal/catalog"
)

func TestRulesViewRendersTable(t *testing.T) {
	model := testModel(t)
	model.page = PageRules
	model.rules = []app.Rule{
		{Type: "DOMAIN-SUFFIX", Payload: "example.com", Target: "DIRECT", Raw: "DOMAIN-SUFFIX,example.com,DIRECT"},
		{Type: "MATCH", Target: "REJECT", Raw: "MATCH,REJECT"},
	}
	view := model.View()
	for _, want := range []string{
		"Rules", "#", "TYPE", "PAYLOAD", "TARGET",
		"DOMAIN-SUFFIX", "example.com", "DIRECT", "MATCH", "REJECT", "2 rules",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("rules view does not contain %q:\n%s", want, view)
		}
	}
}

func TestRulesViewEmptyState(t *testing.T) {
	model := testModel(t)
	model.page = PageRules
	view := model.View()
	if !strings.Contains(view, "No rules loaded") {
		t.Fatalf("rules view missing empty state:\n%s", view)
	}
}

func TestRulesSelectionAndScroll(t *testing.T) {
	model := testModel(t)
	model.page = PageRules
	model.menuFocus = false
	for index := 0; index < 40; index++ {
		model.rules = append(model.rules, app.Rule{
			Type:    "DOMAIN-SUFFIX",
			Payload: fmt.Sprintf("host%d.test", index),
			Target:  "DIRECT",
			Raw:     fmt.Sprintf("DOMAIN-SUFFIX,host%d.test,DIRECT", index),
		})
	}

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	next := updated.(*Model)
	if next.ruleIndex != 1 {
		t.Fatalf("down moved to %d, want 1", next.ruleIndex)
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("G")})
	next = updated.(*Model)
	if next.ruleIndex != 39 {
		t.Fatalf("G moved to %d, want 39", next.ruleIndex)
	}
	view := next.View()
	if !strings.Contains(view, "host39.test") {
		t.Fatalf("scrolled view missing last rule:\n%s", view)
	}
	if strings.Contains(view, "host0.test") {
		t.Fatalf("scrolled view still shows the first rule:\n%s", view)
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyUp})
	next = updated.(*Model)
	if next.ruleIndex != 38 {
		t.Fatalf("up moved to %d, want 38", next.ruleIndex)
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("g")})
	if next = updated.(*Model); next.ruleIndex != 0 {
		t.Fatalf("g moved to %d, want 0", next.ruleIndex)
	}
}

func TestRulesPageSwitch(t *testing.T) {
	model := testModel(t)
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("8")})
	if updated.(*Model).page != PageRules {
		t.Fatalf("page = %v, want rules", updated.(*Model).page)
	}

	model.page = PageDNS
	updated, _ = model.Update(tea.KeyMsg{Type: tea.KeyTab})
	if updated.(*Model).page != PageRules {
		t.Fatalf("tab from DNS = %v, want rules", updated.(*Model).page)
	}

	model.page = PageRules
	updated, _ = model.Update(tea.KeyMsg{Type: tea.KeyTab})
	if updated.(*Model).page != PageIP {
		t.Fatalf("tab from rules = %v, want IP", updated.(*Model).page)
	}

	model.page = PageRules
	updated, _ = model.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if updated.(*Model).page != PageDNS {
		t.Fatalf("shift+tab from rules = %v, want DNS", updated.(*Model).page)
	}
}

func TestRulesAddedViewAndEditor(t *testing.T) {
	model := testModel(t)
	model.page = PageRules
	model.menuFocus = false
	model.rulesAddedView = true
	model.addedRules = []catalog.Rule{
		{ID: "abcdef123456", Order: 0, Raw: "DOMAIN-SUFFIX,ads.test,REJECT"},
		{ID: "fedcba654321", Order: 1, Raw: "DST-PORT,853,REJECT"},
	}
	model.applyRefresh(refreshMsg{addedRules: &model.addedRules})
	view := model.View()
	for _, want := range []string{"Added rules", "DOMAIN-SUFFIX,ads.test,REJECT", "2 added rules"} {
		if !strings.Contains(view, want) {
			t.Fatalf("added rules view missing %q:\n%s", want, view)
		}
	}

	updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	next := updated.(*Model)
	if next.ruleEditorMode != ruleEditorAdd || cmd == nil {
		t.Fatalf("editor mode = %d, cmd = %v", next.ruleEditorMode, cmd)
	}
	next.ruleInput.SetValue("DOMAIN-SUFFIX,add.test,DIRECT")
	updated, cmd = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter did not add the rule")
	}
	message := cmd()
	if result, ok := message.(actionMsg); !ok || result.err != nil {
		t.Fatalf("add result = %#v", message)
	}
	rules, err := next.app.AddedRules()
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 1 || rules[0].Raw != "DOMAIN-SUFFIX,add.test,DIRECT" {
		t.Fatalf("stored rules = %+v", rules)
	}
}

func TestRulesPresetsAndSearch(t *testing.T) {
	model := testModel(t)
	model.page = PageRules
	model.menuFocus = false
	model.rulesAddedView = true
	updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("P")})
	next := updated.(*Model)
	if !next.rulePresetMode || cmd != nil {
		t.Fatalf("preset mode = %v", next.rulePresetMode)
	}
	next.Update(tea.KeyMsg{Type: tea.KeySpace})
	updated, cmd = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("preset confirm did nothing")
	}
	message := cmd()
	if result, ok := message.(actionMsg); !ok || result.err != nil {
		t.Fatalf("preset result = %#v", message)
	}
	rules, err := next.app.AddedRules()
	if err != nil || len(rules) == 0 {
		t.Fatalf("preset rules = %+v, %v", rules, err)
	}
	next.addedRules = rules
	next.startRuleEditor(ruleEditorSearch, "")
	next.ruleInput.SetValue("DST-PORT")
	next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if next.ruleSearch != "DST-PORT" || len(next.visibleAddedRules()) != 1 {
		t.Fatalf("search = %q, visible = %+v", next.ruleSearch, next.visibleAddedRules())
	}
}

func TestRulesPageRefreshLoadsConfig(t *testing.T) {
	model := testModel(t)
	if err := model.app.ModifySettings(func(settings app.Settings) app.Settings {
		settings.ActiveProfile = "demo"
		return settings
	}); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(model.app.StorageDir(), "config.yaml")
	source := "rules:\n  - DOMAIN-SUFFIX,example.com,DIRECT\n  - MATCH,REJECT\n"
	if err := os.WriteFile(config, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}

	updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("8")})
	next := updated.(*Model)
	if next.page != PageRules || cmd == nil {
		t.Fatalf("page = %v, cmd = %v", next.page, cmd)
	}
	message := cmd()
	refresh, ok := message.(refreshMsg)
	if !ok || refresh.rules == nil {
		t.Fatalf("refresh message = %#v", message)
	}
	next.applyRefresh(refresh)
	if len(next.rules) != 2 || next.rules[0].Type != "DOMAIN-SUFFIX" || next.rules[1].Target != "REJECT" {
		t.Fatalf("rules after refresh = %+v", next.rules)
	}

	updated, cmd = next.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	if cmd != nil {
		t.Fatal("rules navigation fetched data")
	}
	if next = updated.(*Model); next.ruleIndex != 1 {
		t.Fatalf("rule index = %d, want 1", next.ruleIndex)
	}
}
