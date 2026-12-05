package tui

import "github.com/charmbracelet/lipgloss"

var (
	colorAccent = lipgloss.Color("6")
	colorGreen  = lipgloss.Color("2")
	colorRed    = lipgloss.Color("1")
	colorYellow = lipgloss.Color("3")
	colorDim    = lipgloss.Color("8")
	colorText   = lipgloss.Color("15")
	colorSelect = lipgloss.Color("236")

	titleStyle     = lipgloss.NewStyle().Bold(true).Foreground(colorAccent)
	selectionStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(colorAccent)
	selectedStyle  = lipgloss.NewStyle().Background(colorSelect).Foreground(colorText)
	dimStyle       = lipgloss.NewStyle().Foreground(colorDim)
	okStyle        = lipgloss.NewStyle().Foreground(colorGreen)
	errorStyle     = lipgloss.NewStyle().Foreground(colorRed)
	warnStyle      = lipgloss.NewStyle().Foreground(colorYellow)
	headerStyle    = lipgloss.NewStyle().Bold(true).Foreground(colorText)
	bodyStyle      = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).Padding(0, 1)
	footerStyle    = lipgloss.NewStyle().Foreground(colorDim)
	overlayStyle   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1)
	sectionTitle   = lipgloss.NewStyle().Bold(true).Foreground(colorAccent)
)
