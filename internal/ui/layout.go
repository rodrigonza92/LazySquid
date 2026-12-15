package ui

import (
	"charm.land/lipgloss/v2"
)

// Compose builds the full TUI layout from individual panel strings.
// Deprecated: Use view.go's direct composition instead. This function
// is kept for API compatibility and delegates to the same logic.
//
// composePanels arranges the four panel strings into a 2x2 grid with footer.
func composePanels(metricsStr, rankingsStr, logsStr, blockedStr string, totalW int) string {
	leftCol := lipgloss.JoinVertical(lipgloss.Top, metricsStr, rankingsStr)
	rightCol := lipgloss.JoinVertical(lipgloss.Top, logsStr, blockedStr)

	gap := lipgloss.NewStyle().Width(1).Render(" ")
	body := lipgloss.JoinHorizontal(lipgloss.Top, leftCol, gap, rightCol)

	footer := RenderFooter(totalW)

	return lipgloss.JoinVertical(lipgloss.Top, body, footer)
}
