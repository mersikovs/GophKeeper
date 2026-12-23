package ui

import "charm.land/lipgloss/v2"

var (
	titleStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12"))
	footerStyle = lipgloss.NewStyle().Faint(true)
	colTitle    = lipgloss.NewStyle().Width(28).Align(lipgloss.Left)
	colType     = lipgloss.NewStyle().Width(12).Align(lipgloss.Left)
	colValue    = lipgloss.NewStyle().Width(30).Align(lipgloss.Left)
)
