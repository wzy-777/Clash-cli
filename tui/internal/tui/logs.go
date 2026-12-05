package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const (
	maxLogs       = 2000
	pausedMaxLogs = maxLogs * 2
)

var logLevelNames = []string{"debug", "info", "warning", "error"}

var (
	logTagPattern   = regexp.MustCompile(`(?s)^\[([^\]]+)\] (.+)$`)
	logRoutePattern = regexp.MustCompile(
		`^((\[[^\]]+\]|[^\s\[\]()]+):\d+|mihomo)(\((.*)\))? --> (\S+) (?:(?:(match (.+?))|(doesn't match any rule)) )?using (.+)$`,
	)
	logDialPattern = regexp.MustCompile(
		`^dial (.+?) (\(match (.+?)\) )?((\[[^\]]+\]|[^\s\[\]()]+):\d+|mihomo)(\((.*)\))? --> (\S+) error: (.+)$`,
	)
)

// logRoute mirrors the routing and dial-failure lines mihomo writes, so the
// viewer can show destination, rule and proxy instead of raw text.
type logRoute struct {
	Source       string
	SourceDetail string
	Destination  string
	Rule         string
	Proxy        string
	Error        string
}

type logPayload struct {
	Tag     string
	Message string
	Route   *logRoute
}

func parseLogPayload(payload string) logPayload {
	tagged := logTagPattern.FindStringSubmatch(payload)
	if tagged == nil {
		return logPayload{Message: payload}
	}
	message := tagged[2]
	return logPayload{Tag: tagged[1], Message: message, Route: parseLogRoute(message)}
}

func parseLogRoute(message string) *logRoute {
	if route := logRoutePattern.FindStringSubmatch(message); route != nil {
		return &logRoute{
			Source:       route[1],
			SourceDetail: route[4],
			Destination:  route[5],
			Rule:         route[7] + route[8],
			Proxy:        route[9],
		}
	}
	if dial := logDialPattern.FindStringSubmatch(message); dial != nil {
		return &logRoute{
			Proxy:        dial[1],
			Rule:         dial[3],
			Source:       dial[4],
			SourceDetail: dial[7],
			Destination:  dial[8],
			Error:        dial[9],
		}
	}
	return nil
}

func (m *Model) logLevelEnabled(level string) bool {
	return m.logLevels[logLevelIndex(level)]
}

func (m *Model) logMatches(entry logEntry) bool {
	if !m.logLevelEnabled(entry.Level) {
		return false
	}
	fields := []string{entry.Payload, entry.Parsed.Tag}
	if route := entry.Parsed.Route; route != nil {
		fields = append(
			fields,
			route.Source,
			route.SourceDetail,
			route.Destination,
			route.Rule,
			route.Proxy,
			route.Error,
		)
	}
	return connMatchesSearch(m.logSearch, fields...)
}

func (m *Model) filteredLogs() []logEntry {
	filtered := make([]logEntry, 0, len(m.logs))
	for _, entry := range m.logs {
		if m.logMatches(entry) {
			filtered = append(filtered, entry)
		}
	}
	return filtered
}

func (m *Model) filteredLogsLen() int {
	count := 0
	for _, entry := range m.logs {
		if m.logMatches(entry) {
			count++
		}
	}
	return count
}

func (m *Model) handleLogMenuKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "ctrl+c", "ctrl+d", "q", "Q":
		return m, tea.Quit
	case "esc", "l":
		m.logMenu = false
	case "up", "k":
		if m.logMenuRow > 0 {
			m.logMenuRow--
		}
	case "down", "j":
		if m.logMenuRow < len(logLevelNames)-1 {
			m.logMenuRow++
		}
	case "enter", " ":
		m.logLevels[m.logMenuRow] = !m.logLevels[m.logMenuRow]
		m.logOffset = 0
	case "a":
		for index := range m.logLevels {
			m.logLevels[index] = true
		}
		m.logOffset = 0
	case "n":
		for index := range m.logLevels {
			m.logLevels[index] = false
		}
		m.logLevels[logLevelIndex("info")] = true
		m.logOffset = 0
	}
	return m, nil
}

func (m *Model) exportLogsCmd() tea.Cmd {
	entries := m.filteredLogs()
	path := filepath.Join(m.app.StorageDir(), "logs-"+time.Now().Format("20060102-150405")+".txt")
	return func() tea.Msg {
		if err := writeLogsExport(path, entries); err != nil {
			return actionMsg{err: fmt.Errorf("export logs: %w", err)}
		}
		return actionMsg{note: "logs exported to " + path}
	}
}

func writeLogsExport(path string, entries []logEntry) error {
	var builder strings.Builder
	for _, entry := range entries {
		fmt.Fprintf(
			&builder,
			"%s %s %s\n",
			entry.Time.Format("2006-01-02 15:04:05"),
			strings.ToUpper(entry.Level),
			entry.Payload,
		)
	}
	return os.WriteFile(path, []byte(builder.String()), 0o600)
}
