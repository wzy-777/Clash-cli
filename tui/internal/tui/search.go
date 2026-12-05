package tui

import "strings"

func (m *Model) startSearch(kind, current string) {
	m.searchMode = kind
	m.searchInput.SetValue(current)
	m.searchInput.Placeholder = "search"
	m.searchInput.CursorEnd()
	m.searchInput.Focus()
}

func (m *Model) commitSearch(kind, value string) {
	m.err = ""
	switch kind {
	case "connections":
		m.connSearch = strings.TrimSpace(value)
		m.connIndex = 0
		m.clampConnIndex()
	case "dns":
		m.dnsSearch = strings.TrimSpace(value)
		m.dnsOffset = 0
	case "logs":
		m.logSearch = strings.TrimSpace(value)
		m.logOffset = 0
	}
}
