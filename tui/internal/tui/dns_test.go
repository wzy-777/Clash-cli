package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/wzy-777/Clash-cli/tui/internal/coreclient"
)

func TestDNSRingBufferIsBounded(t *testing.T) {
	ring := newDNSRing(maxDNSQueries)
	for index := 0; index < maxDNSQueries+25; index++ {
		ring.Push(coreclient.DNSEvent{Domain: fmt.Sprintf("host%d.test", index)})
	}
	if ring.Len() != maxDNSQueries {
		t.Fatalf("len = %d, want %d", ring.Len(), maxDNSQueries)
	}
	if got := ring.At(0).Domain; got != "host25.test" {
		t.Fatalf("oldest retained = %q, want host25.test", got)
	}
	last := fmt.Sprintf("host%d.test", maxDNSQueries+24)
	if got := ring.At(ring.Len() - 1).Domain; got != last {
		t.Fatalf("newest = %q, want %q", got, last)
	}
	ring.Clear()
	if ring.Len() != 0 {
		t.Fatalf("len after clear = %d, want 0", ring.Len())
	}
	ring.Push(coreclient.DNSEvent{Domain: "after-clear.test"})
	if ring.Len() != 1 || ring.At(0).Domain != "after-clear.test" {
		t.Fatal("ring does not accept entries after clear")
	}
}

func TestModelDNSBufferIsBounded(t *testing.T) {
	model := testModel(t)
	for index := 0; index < maxDNSQueries+10; index++ {
		model.appendDNS(coreclient.DNSEvent{Domain: fmt.Sprintf("host%d.test", index)})
	}
	if model.queries.Len() != maxDNSQueries {
		t.Fatalf("model buffer len = %d, want %d", model.queries.Len(), maxDNSQueries)
	}
	if got := model.queries.At(0).Domain; got != "host10.test" {
		t.Fatalf("oldest retained = %q, want host10.test", got)
	}
}

func TestDNSView(t *testing.T) {
	model := testModel(t)
	model.page = PageDNS
	model.appendDNS(coreclient.DNSEvent{
		Domain:    "example.com",
		Type:      "A",
		Initiator: "tcp",
		Upstream:  "1.1.1.1",
		Delay:     12,
		Time:      time.Now(),
	})
	model.appendDNS(coreclient.DNSEvent{
		Domain:    "cached.test",
		Type:      "AAAA",
		Initiator: "udp",
		Cached:    true,
		Time:      time.Now(),
	})
	model.appendDNS(coreclient.DNSEvent{
		Domain:    "missing.test",
		Type:      "A",
		Initiator: "tcp",
		Rcode:     "NXDOMAIN",
		Time:      time.Now(),
	})
	model.appendDNS(coreclient.DNSEvent{
		Domain:    "broken.test",
		Type:      "AAAA",
		Initiator: "udp",
		Error:     "i/o timeout",
		Time:      time.Now(),
	})
	view := model.View()
	for _, want := range []string{
		"DNS Queries", "DOMAIN", "INITIATOR", "UPSTREAM", "DELAY/STATUS",
		"example.com", "12ms", "cached.test", "missing.test", "NXDOMAIN",
		"broken.test", "i/o timeout", "follow: on",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("dns view does not contain %q:\n%s", want, view)
		}
	}
}

func TestDNSModelHandlesEventAndClear(t *testing.T) {
	model := testModel(t)
	model.page = PageDNS
	model.menuFocus = false
	updated, _ := model.Update(eventMsg(coreclient.Event{
		Type: "dns",
		Data: []byte(`{"domain":"event.test","type":"A","initiator":"tcp","delay":7,"time":"2026-01-02T03:04:05Z"}`),
	}))
	next := updated.(*Model)
	if next.queries.Len() != 1 {
		t.Fatalf("query count = %d, want 1", next.queries.Len())
	}
	if got := next.queries.At(0).Domain; got != "event.test" {
		t.Fatalf("domain = %q, want event.test", got)
	}
	if !strings.Contains(next.View(), "event.test") {
		t.Fatalf("dns view missing event row:\n%s", next.View())
	}

	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	if updated.(*Model).queries.Len() != 0 {
		t.Fatal("c did not clear dns queries")
	}
}

func TestDNSFilterSearchAndDetail(t *testing.T) {
	model := testModel(t)
	model.page = PageDNS
	model.menuFocus = false
	now := time.Now()
	model.appendDNS(coreclient.DNSEvent{
		Domain: "example.com", Type: "A", Initiator: "tcp", Upstream: "1.1.1.1",
		Answers: []string{"93.184.216.34"}, Delay: 12, Time: now,
	})
	model.appendDNS(coreclient.DNSEvent{
		Domain: "cached.test", Type: "AAAA", Initiator: "udp", Cached: true, Time: now,
	})
	model.appendDNS(coreclient.DNSEvent{
		Domain: "missing.test", Type: "A", Initiator: "tcp", Rcode: "NXDOMAIN", Time: now,
	})
	model.appendDNS(coreclient.DNSEvent{
		Domain: "broken.test", Type: "AAAA", Initiator: "udp", Error: "i/o timeout", Time: now,
	})

	model.dnsFilter.Type = "A"
	indices := model.filteredDNSIndices()
	if len(indices) != 2 || model.queries.At(indices[0]).Domain != "example.com" {
		t.Fatalf("type filter = %v", indices)
	}
	model.dnsFilter = dnsFilterState{Cache: "cached"}
	if got := model.filteredDNSLen(); got != 1 {
		t.Fatalf("cache filter len = %d, want 1", got)
	}
	model.dnsFilter = dnsFilterState{Rcode: "NXDOMAIN"}
	indices = model.filteredDNSIndices()
	if len(indices) != 1 || model.queries.At(indices[0]).Domain != "missing.test" {
		t.Fatalf("rcode filter = %v", indices)
	}
	model.dnsFilter = dnsFilterState{}
	model.dnsSearch = "timeout"
	if got := model.filteredDNSLen(); got != 1 {
		t.Fatalf("error search len = %d, want 1", got)
	}
	model.dnsSearch = "93.184"
	if got := model.filteredDNSLen(); got != 1 {
		t.Fatalf("answer search len = %d, want 1", got)
	}

	model.dnsSearch = ""
	model.dnsFilter = dnsFilterState{Rcode: "NXDOMAIN"}
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next := updated.(*Model)
	if next.dnsDetail == nil || next.dnsDetail.Domain != "missing.test" {
		t.Fatalf("detail = %+v", next.dnsDetail)
	}
	view := next.View()
	for _, want := range []string{"DNS query details", "missing.test", "NXDOMAIN"} {
		if !strings.Contains(view, want) {
			t.Fatalf("detail view missing %q:\n%s", want, view)
		}
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if updated.(*Model).dnsDetail != nil {
		t.Fatal("esc did not close the DNS detail")
	}

	model.dnsSearch = ""
	model.dnsFilter = dnsFilterState{}
	view = model.View()
	for _, want := range []string{"RESULT", "93.184.216.34", "timeout"} {
		if !strings.Contains(view, want) {
			t.Fatalf("dns view missing %q:\n%s", want, view)
		}
	}
}

func TestDNSFilterMenu(t *testing.T) {
	model := testModel(t)
	model.page = PageDNS
	model.menuFocus = false
	model.appendDNS(coreclient.DNSEvent{Domain: "one.test", Type: "A", Time: time.Now()})
	model.appendDNS(coreclient.DNSEvent{Domain: "two.test", Type: "AAAA", Time: time.Now()})

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("F")})
	next := updated.(*Model)
	if !next.dnsMenu {
		t.Fatal("F did not open the DNS filter menu")
	}
	next.dnsFacet = dnsFacetType
	next.dnsValue = 1
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next = updated.(*Model)
	if next.dnsFilter.Type != "A" {
		t.Fatalf("type filter = %q, want A", next.dnsFilter.Type)
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEsc})
	next = updated.(*Model)
	if next.dnsMenu {
		t.Fatal("esc did not close the filter menu")
	}
	if got := next.filteredDNSLen(); got != 1 {
		t.Fatalf("filtered len = %d, want 1", got)
	}
}

func TestDNSPageSwitch(t *testing.T) {
	model := testModel(t)
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("7")})
	if updated.(*Model).page != PageDNS {
		t.Fatalf("page = %v, want DNS", updated.(*Model).page)
	}

	model.page = PageSettings
	updated, _ = model.Update(tea.KeyMsg{Type: tea.KeyTab})
	if updated.(*Model).page != PageDNS {
		t.Fatalf("tab from settings = %v, want DNS", updated.(*Model).page)
	}

	model.page = PageDashboard
	updated, _ = model.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if updated.(*Model).page != PageProviders {
		t.Fatalf("shift+tab from dashboard = %v, want providers", updated.(*Model).page)
	}

	model.page = PageDNS
	updated, _ = model.Update(tea.KeyMsg{Type: tea.KeyTab})
	if updated.(*Model).page != PageRules {
		t.Fatalf("tab from DNS = %v, want rules", updated.(*Model).page)
	}
}
