package ui

import (
	"fmt"
	"image/color"

	"charm.land/lipgloss/v2"
)

// Accent colors for panel borders.
var (
	AccentCyan   = lipgloss.Color("#00FFFF")
	AccentYellow = lipgloss.Color("#FFDD00")
	AccentGreen  = lipgloss.Color("#00FF88")
	AccentRed    = lipgloss.Color("#FF4444")
	DimGray      = lipgloss.Color("#3A3A3A")
	White        = lipgloss.Color("#FFFFFF")
	FooterBg     = lipgloss.Color("#1A1A1A")
	StatusGreen  = lipgloss.Color("#00FF00")
	TabActiveBg  = lipgloss.Color("#444444")
	TabInactive  = lipgloss.Color("#888888")
	EmptyText    = lipgloss.Color("#666666")
)

// BorderStyle is the base rounded border.
var BorderStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder())

// ActiveBorder returns a style with a colored border for the active panel.
func ActiveBorder(accent color.Color) lipgloss.Style {
	return BorderStyle.BorderForeground(accent)
}

// InactiveBorder returns a style with a dimmed border for inactive panels.
func InactiveBorder() lipgloss.Style {
	return BorderStyle.BorderForeground(DimGray)
}

// TitleStyle returns a style for panel titles.
// Uses AccentCyan so it's visible on both light and dark terminal backgrounds.
func TitleStyle() lipgloss.Style {
	return lipgloss.NewStyle().Bold(true).Foreground(AccentCyan)
}

// FooterStyle is the base style for the keybinding footer.
var FooterStyle = lipgloss.NewStyle().
	Background(FooterBg).
	Foreground(White)

// SearchAltStyle is a style for the IP search input field (accented).
var SearchAltStyle = lipgloss.NewStyle().
	Foreground(AccentCyan).
	Bold(true)

// FormatBytes converts a byte count to a human-readable string (B, KB, MB, GB).
func FormatBytes(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(b)/float64(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(b)/float64(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(b)/float64(1<<10))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

// FooterHelpText is the keybinding help text rendered in the footer bar.
const FooterHelpText = "[b] Block  [u] Unblock  [s] Search  [/] Filter  [c] Clear  [?] Help  [q] Quit"

// DropBadgeStyle styles the footer drop badge. Reuses the warning color
// (AccentYellow) — red is reserved for errors.
var DropBadgeStyle = lipgloss.NewStyle().
	Foreground(AccentYellow).
	Background(FooterBg).
	Bold(true)

// RenderFooter renders the keybinding help bar.
func RenderFooter(width int) string {
	return FooterStyle.Width(width).Render(FooterHelpText)
}
