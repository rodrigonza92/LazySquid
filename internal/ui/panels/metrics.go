package panels

import (
	"fmt"

	"charm.land/lipgloss/v2"
	"github.com/rodrigonza92/LazySquid/internal/ui"
)

// MetricsData carries the real-time Squid metrics to render in Panel 1.
type MetricsData struct {
	Status     string
	PID        int32
	CPUPercent float64
	RAMMB      float64
	HitRatio   float64
	ReqPerSec  float64
	// Availability flags distinguish a real zero sample from unknown data.
	CPUAvailable       bool
	RAMAvailable       bool
	HitRatioAvailable  bool
	ReqPerSecAvailable bool
	ServerName         string // "localhost" or "name (user@host)"
}

// RenderMetrics renders Panel 1: status, CPU, RAM, hit ratio, req/s, log status.
// tailerStatusStr is a pre-formatted string from the model ("Online", "Waiting for log...", "Offline").
func RenderMetrics(active bool, data MetricsData, tailerStatusStr string, width, height int) string {
	var borderStyle lipgloss.Style
	if active {
		borderStyle = ui.ActiveBorder(ui.AccentCyan)
	} else {
		borderStyle = ui.InactiveBorder()
	}

	labelStyle := lipgloss.NewStyle().Width(12).Bold(true)
	valueStyle := lipgloss.NewStyle().Foreground(ui.White)

	logStatusStr := formatTailerStatus(tailerStatusStr)

	content := lipgloss.JoinVertical(lipgloss.Left,
		ui.TitleStyle().Render(" Metrics "),
		renderServerRow(labelStyle, valueStyle, data),
		renderStatusRow(labelStyle, valueStyle, data),
		renderCPURow(labelStyle, valueStyle, data),
		renderRAMRow(labelStyle, valueStyle, data),
		renderHitRatioRow(labelStyle, valueStyle, data),
		renderReqPerSecRow(labelStyle, valueStyle, data),
		lipgloss.JoinHorizontal(lipgloss.Left,
			labelStyle.Render("Log Status:"),
			logStatusStr,
		),
	)

	// lipgloss .Width(n)/.Height(n) set the INNER content area; the rounded
	// border adds 2 cells per axis on top of that. The caller passes width/
	// height as the OUTER box budget (the per-row/per-col share of the
	// terminal), so subtract the 2-cell border overhead so the rendered box
	// is exactly width x height — otherwise every panel grows by 2 rows and
	// 2 cols and the 2x2 grid overflows the terminal, scrolling the top and
	// left edges out of view.
	return borderStyle.Width(max(width, 3)).Height(max(height, 3)).Render(content)
}

// renderServerRow shows the server name (localhost or remote server).
func renderServerRow(label, value lipgloss.Style, data MetricsData) string {
	return lipgloss.JoinHorizontal(lipgloss.Left,
		label.Render("Server:"),
		value.Render(data.ServerName),
	)
}

// renderStatusRow shows "● Running" (green) when PID > 0, else "● Stopped" (red).
func renderStatusRow(label, value lipgloss.Style, data MetricsData) string {
	var statusStr string
	if data.PID > 0 {
		statusStr = lipgloss.NewStyle().
			Foreground(ui.StatusGreen).
			Bold(true).
			Render(fmt.Sprintf("● Running (PID %d)", data.PID))
	} else {
		statusStr = lipgloss.NewStyle().
			Foreground(ui.AccentRed).
			Bold(true).
			Render("● Stopped")
	}
	return lipgloss.JoinHorizontal(lipgloss.Left,
		label.Render("Status:"),
		value.Render(statusStr),
	)
}

// renderCPURow renders CPU percentage or [N/A].
func renderCPURow(label, value lipgloss.Style, data MetricsData) string {
	var cpuStr string
	if data.CPUAvailable {
		cpuStr = fmt.Sprintf("%.1f%%", data.CPUPercent)
	} else {
		cpuStr = "[N/A]"
	}
	return lipgloss.JoinHorizontal(lipgloss.Left,
		label.Render("CPU:"),
		value.Render(cpuStr),
	)
}

// renderRAMRow renders RAM in MB or [N/A].
func renderRAMRow(label, value lipgloss.Style, data MetricsData) string {
	var ramStr string
	if data.RAMAvailable {
		ramStr = fmt.Sprintf("%.0f MB", data.RAMMB)
	} else {
		ramStr = "[N/A]"
	}
	return lipgloss.JoinHorizontal(lipgloss.Left,
		label.Render("RAM:"),
		value.Render(ramStr),
	)
}

// renderHitRatioRow renders hit ratio percentage or [N/A].
func renderHitRatioRow(label, value lipgloss.Style, data MetricsData) string {
	var hrStr string
	if data.HitRatioAvailable {
		hrStr = fmt.Sprintf("%.1f%%", data.HitRatio)
	} else {
		hrStr = "[N/A]"
	}
	return lipgloss.JoinHorizontal(lipgloss.Left,
		label.Render("Hit Ratio:"),
		value.Render(hrStr),
	)
}

// renderReqPerSecRow renders requests per second or [N/A].
func renderReqPerSecRow(label, value lipgloss.Style, data MetricsData) string {
	var rpsStr string
	if data.ReqPerSecAvailable {
		rpsStr = fmt.Sprintf("%.1f", data.ReqPerSec)
	} else {
		rpsStr = "[N/A]"
	}
	return lipgloss.JoinHorizontal(lipgloss.Left,
		label.Render("Req/s:"),
		value.Render(rpsStr),
	)
}

// formatTailerStatus returns a styled string for the current tailer state.
func formatTailerStatus(status string) string {
	switch status {
	case "Online":
		return lipgloss.NewStyle().
			Foreground(ui.StatusGreen).
			Bold(true).
			Render("Online ✓")
	case "Waiting for log...":
		return lipgloss.NewStyle().
			Foreground(ui.AccentYellow).
			Bold(true).
			Render("Waiting for log...")
	default:
		return lipgloss.NewStyle().
			Foreground(ui.AccentRed).
			Bold(true).
			Render("Offline ✗")
	}
}
