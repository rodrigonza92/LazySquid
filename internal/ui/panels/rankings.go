package panels

import (
	"fmt"
	"strconv"

	"charm.land/lipgloss/v2"
	"github.com/rodrigonza92/LazySquid/internal/stats"
	"github.com/rodrigonza92/LazySquid/internal/ui"
)

// RenderRankings renders Panel 2: tab bar (Top IPs / Top Domains) with traffic data.
func RenderRankings(active bool, activeTab int, topIPs, topDomains []stats.TrafficEntry, width, height int) string {
	var borderStyle lipgloss.Style
	if active {
		borderStyle = ui.ActiveBorder(ui.AccentYellow)
	} else {
		borderStyle = ui.InactiveBorder()
	}

	// Tab styles.
	activeTabStyle := lipgloss.NewStyle().
		Background(ui.TabActiveBg).
		Foreground(ui.White).
		Padding(0, 1).
		Bold(true)

	inactiveTabStyle := lipgloss.NewStyle().
		Foreground(ui.TabInactive).
		Padding(0, 1)

	tab1 := inactiveTabStyle.Render(" Top IPs ")
	tab2 := inactiveTabStyle.Render(" Top Domains ")
	if activeTab == 0 {
		tab1 = activeTabStyle.Render(" Top IPs ")
	} else {
		tab2 = activeTabStyle.Render(" Top Domains ")
	}

	tabBar := lipgloss.JoinHorizontal(lipgloss.Left, tab1, tab2)

	// Determine which list to display based on active tab.
	var entries []stats.TrafficEntry
	if activeTab == 0 {
		entries = topIPs
	} else {
		entries = topDomains
	}

	// Subtract the 2-cell border overhead so the box's OUTER size is width x
	// height. See RenderMetrics for the rationale. Computed early so the row
	// cap and per-row name budget derive from the actual slot.
	innerW := max(width-2, 1)
	innerH := max(height-2, 1)

	// Build the list content.
	var listContent string
	if len(entries) == 0 {
		listContent = lipgloss.NewStyle().
			Foreground(ui.EmptyText).
			Italic(true).
			Render("No data yet")
	} else {
		entryStyle := lipgloss.NewStyle().Foreground(ui.White)
		bytesStyle := lipgloss.NewStyle().Foreground(ui.AccentCyan)

		// Fixed overhead above the list: title, blank, tab bar, blank = 4
		// rows. Lipgloss .Height() pads but NEVER clips, so the rows shown
		// must be capped to what the box height can contain.
		maxRows := max(innerH-4, 1)
		if len(entries) > maxRows {
			entries = entries[:maxRows]
		}

		var lines []string
		for i, e := range entries {
			rank := fmt.Sprintf("%2d.", i+1)
			bytesStr := ui.FormatBytes(e.Bytes)
			countDigits := len(strconv.FormatInt(e.Count, 10))
			// Fixed budget: rank(3) + separators(3) + " ("(2) + " req)"(5) = 12,
			// plus the rendered bytes and count digits. The name gets whatever
			// remains so every row is exactly innerW cells.
			nameW := max(innerW-12-len(bytesStr)-countDigits, 1)
			line := fmt.Sprintf("%s %s %s (%d req)",
				rank,
				truncateName(e.Name, nameW),
				bytesStyle.Render(bytesStr),
				e.Count,
			)
			lines = append(lines, entryStyle.Render(line))
		}
		listContent = lipgloss.JoinVertical(lipgloss.Left, lines...)
	}

	content := lipgloss.JoinVertical(lipgloss.Left,
		ui.TitleStyle().Render(" Rankings "),
		"",
		tabBar,
		"",
		listContent,
	)

	return borderStyle.Width(max(width, 3)).Height(max(height, 3)).Render(content)
}

// truncateName truncates name to at most nameW cells, rune-safe. Names longer
// than the budget get a trailing ellipsis so the result is exactly nameW cells
// and never splits a multi-byte rune.
func truncateName(name string, nameW int) string {
	r := []rune(name)
	if len(r) <= nameW {
		return name
	}
	return string(r[:nameW-1]) + "…"
}
