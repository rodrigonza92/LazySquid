package panels

import (
	"fmt"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/rodrigonza92/LazySquid/internal/squid"
	"github.com/rodrigonza92/LazySquid/internal/ui"
)

// RenderBlocked renders Panel 4: blocked IPs list.
func RenderBlocked(active bool, blockedIPs []squid.BlockedIP, cursor int, width, height int) string {
	var borderStyle lipgloss.Style
	if active {
		borderStyle = ui.ActiveBorder(ui.AccentRed)
	} else {
		borderStyle = ui.InactiveBorder()
	}

	headerStyle := lipgloss.NewStyle().Bold(true).Underline(true).Width(10)

	header := lipgloss.JoinHorizontal(lipgloss.Left,
		headerStyle.Render("IP"),
		headerStyle.Render("Type"),
		headerStyle.Render("Time Left"),
	)

	var rows []string
	if len(blockedIPs) == 0 {
		emptyLine := lipgloss.NewStyle().
			Foreground(ui.EmptyText).
			Italic(true).
			Render("No blocked IPs")
		rows = []string{emptyLine}
	} else {
		for i, bip := range blockedIPs {
			cursorChar := "  "
			if i == cursor {
				cursorChar = "▶ "
			}

			remaining := ""
			if bip.BlockType == "Temporary" && !bip.ExpiresAt.IsZero() {
				d := time.Until(bip.ExpiresAt)
				remaining = formatDuration(d)
			}

			row := fmt.Sprintf("%s%-15s %-10s %s", cursorChar, bip.IP, bip.BlockType, remaining)
			if i == cursor {
				row = lipgloss.NewStyle().Bold(true).Render(row)
			}
			rows = append(rows, row)
		}
	}

	content := lipgloss.JoinVertical(lipgloss.Left,
		ui.TitleStyle().Render(" Blocked IPs "),
		"",
		header,
		"",
		lipgloss.JoinVertical(lipgloss.Left, rows...),
	)

	// Subtract the 2-cell border overhead so the box's OUTER size is width x
	// height. See RenderMetrics for the rationale.
	return borderStyle.Width(max(width, 3)).Height(max(height, 3)).Render(content)
}

// formatDuration formats a time.Duration into a human-readable string.
func formatDuration(d time.Duration) string {
	if d <= 0 {
		return "Expired"
	}
	totalMin := int(d.Minutes())
	if totalMin >= 60 {
		hours := totalMin / 60
		mins := totalMin % 60
		return fmt.Sprintf("%dh %dm", hours, mins)
	}
	return fmt.Sprintf("%dm", totalMin)
}
