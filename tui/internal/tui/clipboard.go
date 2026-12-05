package tui

import (
	"encoding/base64"
	"os"

	tea "github.com/charmbracelet/bubbletea"
)

type copiedMsg struct {
	text string
}

func osc52Sequence(text string) string {
	return "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(text)) + "\x07"
}

// The alternative-screen renderer drops tea.Println output, so write directly.
func copyToClipboardCmd(text string) tea.Cmd {
	return func() tea.Msg {
		_, _ = os.Stdout.WriteString(osc52Sequence(text))
		return copiedMsg{text: text}
	}
}
