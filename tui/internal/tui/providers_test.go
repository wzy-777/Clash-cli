package tui

import (
	"strings"
	"testing"
	"time"

	"core"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/chen08209/flclash-tui/internal/catalog"
)

func TestProvidersPageSwitchAndRender(t *testing.T) {
	model := testModel(t)
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("0")})
	if updated.(*Model).page != PageProviders {
		t.Fatalf("page = %v, want providers", updated.(*Model).page)
	}
	next := updated.(*Model)
	next.ruleProviders = []catalog.RuleProvider{{
		ID: "rp1", Label: "ads", URL: "https://example.com/ads.yaml", Behavior: "domain", Format: "yaml",
	}}
	view := next.View()
	for _, want := range []string{"Rule providers", "ads", "domain", "yaml", "https://example.com/ads.yaml"} {
		if !strings.Contains(view, want) {
			t.Fatalf("providers view missing %q:\n%s", want, view)
		}
	}
}

func TestRuleProviderAddFormSequence(t *testing.T) {
	model := testModel(t)
	model.page = PageProviders
	model.menuFocus = false
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	next := updated.(*Model)
	if !next.editMode || next.editField != "rule_provider_add_label" {
		t.Fatalf("add did not open the label field: %v %q", next.editMode, next.editField)
	}
	next.editInput.SetValue("ads")
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next = updated.(*Model)
	if !next.editMode || next.editField != "rule_provider_add_url" || next.pendingProvider.Label != "ads" {
		t.Fatalf("label was not kept: %v %q %q", next.editMode, next.editField, next.pendingProvider.Label)
	}
}

func TestExternalProvidersOverlay(t *testing.T) {
	model := testModel(t)
	model.running = true
	model.externalProviders = []core.ExternalProvider{{
		Name: "subscription", Type: "Proxy", VehicleType: "HTTP", Count: 3, UpdateAt: time.Now(),
	}}
	model.providersMode = true
	view := model.View()
	for _, want := range []string{"External providers", "subscription", "HTTP"} {
		if !strings.Contains(view, want) {
			t.Fatalf("overlay missing %q:\n%s", want, view)
		}
	}
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if updated.(*Model).providersMode {
		t.Fatal("esc did not close the providers overlay")
	}
}

func TestShareLinkDialogAndPreview(t *testing.T) {
	model := testModel(t)
	model.page = PageProfiles
	model.menuFocus = false
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("l")})
	next := updated.(*Model)
	if !next.shareLinkMode {
		t.Fatal("l did not open the share link dialog")
	}
	if !strings.Contains(next.View(), "Import share link") {
		t.Fatalf("dialog is not rendered:\n%s", next.View())
	}
	next.shareLinkMode = false
	next.previewMode = true
	next.previewTitle = "Share link: node"
	next.previewText = "vmess://example"
	if view := next.View(); !strings.Contains(view, "vmess://example") {
		t.Fatalf("preview is not rendered:\n%s", view)
	}
}
