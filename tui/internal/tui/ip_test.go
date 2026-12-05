package tui

import (
	"strings"
	"testing"

	"core"
)

func TestIPPageRendersResultAndServices(t *testing.T) {
	model := testModel(t)
	model.page = PageIP
	model.width = 100
	model.height = 30
	model.ipTarget = "node"
	model.ipResult = &core.OutboundIpResult{
		Url:    "https://ipinfo.io/json",
		Body:   `{"ip":"203.0.113.1","country":"US"}`,
		Delay:  42,
		Chains: []string{"node"},
	}
	model.ipServices = []core.ServiceCheckItem{
		{Name: "netflix", Status: "available", Region: "US", Delay: 120},
		{Name: "openai", Status: "blocked"},
	}
	view := model.View()
	for _, want := range []string{"IP quality", "node", "203.0.113.1", "42 ms", "Services", "Netflix", "available", "openai", "blocked"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view is missing %q:\n%s", want, view)
		}
	}
	if model.ipIndex != 0 {
		t.Fatalf("ip index = %d", model.ipIndex)
	}
}
