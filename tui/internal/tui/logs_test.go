package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/wzy-777/Clash-cli/tui/internal/coreclient"
)

func TestParseLogPayload(t *testing.T) {
	routed := parseLogPayload("[TCP] 127.0.0.1:1234(chrome) --> example.com:443 match GEOIP(CN) using Proxy")
	if routed.Tag != "TCP" || routed.Route == nil {
		t.Fatalf("routed payload = %+v", routed)
	}
	route := routed.Route
	if route.Source != "127.0.0.1:1234" || route.SourceDetail != "chrome" {
		t.Fatalf("route source = %+v", route)
	}
	if route.Destination != "example.com:443" || route.Rule != "GEOIP(CN)" || route.Proxy != "Proxy" {
		t.Fatalf("route = %+v", route)
	}

	noRule := parseLogPayload("[TCP] 127.0.0.1:1234 --> example.com:443 doesn't match any rule using DIRECT")
	if noRule.Route == nil || noRule.Route.Rule != "doesn't match any rule" || noRule.Route.Proxy != "DIRECT" {
		t.Fatalf("no-rule payload = %+v", noRule.Route)
	}

	dial := parseLogPayload("[TCP] dial Proxy (match DOMAIN) 127.0.0.1:1234(chrome) --> example.com:443 error: refused")
	if dial.Route == nil {
		t.Fatal("dial line was not parsed")
	}
	if dial.Route.Proxy != "Proxy" || dial.Route.Rule != "DOMAIN" || dial.Route.Error != "refused" {
		t.Fatalf("dial route = %+v", dial.Route)
	}
	if dial.Route.Source != "127.0.0.1:1234" || dial.Route.SourceDetail != "chrome" ||
		dial.Route.Destination != "example.com:443" {
		t.Fatalf("dial endpoints = %+v", dial.Route)
	}

	plain := parseLogPayload("just a message")
	if plain.Tag != "" || plain.Route != nil || plain.Message != "just a message" {
		t.Fatalf("plain payload = %+v", plain)
	}
}

func TestLogExactLevelsAndSearch(t *testing.T) {
	model := testModel(t)
	now := time.Now()
	for _, entry := range []coreclient.LogEvent{
		{LogLevel: "debug", Payload: "debug line", Time: now},
		{LogLevel: "info", Payload: "info example.com", Time: now},
		{LogLevel: "warning", Payload: "warning line", Time: now},
		{LogLevel: "error", Payload: "error line", Time: now},
	} {
		model.appendLog(entry)
	}
	if got := model.filteredLogsLen(); got != 4 {
		t.Fatalf("all levels = %d, want 4", got)
	}
	model.logLevels[logLevelIndex("info")] = false
	if got := model.filteredLogsLen(); got != 3 {
		t.Fatalf("without info = %d, want 3", got)
	}
	model.logLevels[logLevelIndex("info")] = true
	model.logSearch = "example.com"
	if got := model.filteredLogsLen(); got != 1 {
		t.Fatalf("search = %d, want 1", got)
	}

	model.logSearch = ""
	model.page = PageLogs
	model.menuFocus = false
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("l")})
	next := updated.(*Model)
	if !next.logMenu {
		t.Fatal("l did not open the level menu")
	}
	next.logMenuRow = logLevelIndex("debug")
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next = updated.(*Model)
	if next.logLevels[logLevelIndex("debug")] {
		t.Fatal("enter did not disable debug")
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	next = updated.(*Model)
	if !next.logLevels[logLevelIndex("debug")] {
		t.Fatal("a did not re-enable debug")
	}
}

func TestLogSearchInput(t *testing.T) {
	model := testModel(t)
	model.page = PageLogs
	model.menuFocus = false
	model.appendLog(coreclient.LogEvent{LogLevel: "info", Payload: "find me", Time: time.Now()})

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")})
	next := updated.(*Model)
	if next.searchMode != "logs" {
		t.Fatalf("search mode = %q, want logs", next.searchMode)
	}
	for _, char := range "find me" {
		updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{char}})
		next = updated.(*Model)
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next = updated.(*Model)
	if next.searchMode != "" || next.logSearch != "find me" {
		t.Fatalf("search = %q mode = %q", next.logSearch, next.searchMode)
	}
	if got := next.filteredLogsLen(); got != 1 {
		t.Fatalf("filtered = %d, want 1", got)
	}
}

func TestLogPausedBufferIsDoubled(t *testing.T) {
	model := testModel(t)
	for index := 0; index < maxLogs+10; index++ {
		model.appendLog(coreclient.LogEvent{LogLevel: "info", Payload: fmt.Sprintf("line %d", index)})
	}
	if len(model.logs) != maxLogs {
		t.Fatalf("following buffer = %d, want %d", len(model.logs), maxLogs)
	}
	model.logFollow = false
	for index := 0; index < maxLogs+10; index++ {
		model.appendLog(coreclient.LogEvent{LogLevel: "info", Payload: fmt.Sprintf("paused %d", index)})
	}
	if len(model.logs) != pausedMaxLogs {
		t.Fatalf("paused buffer = %d, want %d", len(model.logs), pausedMaxLogs)
	}
	model.logFollow = true
	model.trimLogs()
	if len(model.logs) != maxLogs {
		t.Fatalf("resumed buffer = %d, want %d", len(model.logs), maxLogs)
	}
}

func TestLogRouteRendering(t *testing.T) {
	model := testModel(t)
	model.page = PageLogs
	model.menuFocus = false
	model.appendLog(coreclient.LogEvent{
		LogLevel: "info",
		Payload:  "[TCP] 127.0.0.1:1234(chrome) --> example.com:443 match GEOIP(CN) using Proxy",
		Time:     time.Now(),
	})
	view := model.View()
	for _, want := range []string{"example.com:443", "Proxy", "rule GEOIP(CN)", "src 127.0.0.1:1234", "TCP"} {
		if !strings.Contains(view, want) {
			t.Fatalf("route log view missing %q:\n%s", want, view)
		}
	}
}

func TestLogExport(t *testing.T) {
	model := testModel(t)
	model.page = PageLogs
	model.menuFocus = false
	model.appendLog(coreclient.LogEvent{LogLevel: "error", Payload: "export me", Time: time.Unix(1, 0)})

	updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("E")})
	next := updated.(*Model)
	if cmd == nil {
		t.Fatal("E returned no export command")
	}
	message, ok := cmd().(actionMsg)
	if !ok || message.err != nil {
		t.Fatalf("export message = %+v", message)
	}
	entries, err := os.ReadDir(next.app.StorageDir())
	if err != nil {
		t.Fatal(err)
	}
	exported := ""
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "logs-") && strings.HasSuffix(entry.Name(), ".txt") {
			exported = filepath.Join(next.app.StorageDir(), entry.Name())
		}
	}
	if exported == "" {
		t.Fatal("export file was not written")
	}
	data, err := os.ReadFile(exported)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "ERROR export me") {
		t.Fatalf("export file = %q", data)
	}
}
