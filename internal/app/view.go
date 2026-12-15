package app

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/rodrigonza92/LazySquid/internal/ui"
	"github.com/rodrigonza92/LazySquid/internal/ui/panels"

	"charm.land/lipgloss/v2"

	"charm.land/bubbles/v2/key"
)

// View renders the complete TUI as a Bubble Tea view with the alt screen
// and cell-motion mouse mode enabled.
func (m Model) View() tea.View {
	v := tea.NewView(m.renderView())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

// renderView builds the styled string content for View.
func (m Model) renderView() string {
	if !m.ready {
		return "Initializing..."
	}

	// If the server selector is showing, render it instead of the layout.
	if m.showingSelector {
		return m.renderServerSelector()
	}

	// If a modal is active, render the modal view instead of the layout.
	if m.modalState != ModalIdle {
		return m.renderModalView()
	}

	w := m.width
	h := m.height

	if w < 80 || h < 24 {
		return lipgloss.NewStyle().
			Foreground(lipgloss.Color("#FF4444")).
			Bold(true).
			Render(fmt.Sprintf("Terminal too small: %dx%d (minimum 80x24)", w, h))
	}

	// Calculate layout dimensions. gridLayout (layout.go) is the single
	// source of truth for the grid math — contentH reserves 2 rows (top
	// padding REQ-VIS-1 + inter-row gap REQ-VIS-2) so the bottom panel is
	// not cut — and is shared with the update path so the persisted log
	// viewport is sized exactly like this renderer sizes it.
	colW, rowH := gridLayout(w, h)

	// Render all four panels.
	metricsStr := panels.RenderMetrics(m.activePanel == 0, panels.MetricsData{
		Status:             m.squidMetrics.status,
		PID:                m.squidMetrics.pid,
		CPUPercent:         m.squidMetrics.cpuPercent,
		RAMMB:              m.squidMetrics.ramMB,
		HitRatio:           m.squidMetrics.hitRatio,
		ReqPerSec:          m.squidMetrics.reqPerSec,
		CPUAvailable:       m.squidMetrics.cpuAvailable,
		RAMAvailable:       m.squidMetrics.ramAvailable,
		HitRatioAvailable:  m.squidMetrics.hitRatioAvailable,
		ReqPerSecAvailable: m.squidMetrics.reqPerSecAvailable,
		ServerName:         m.formatServerLabel(),
	}, m.formatTailerStatus(), colW, rowH)
	rankingsStr := panels.RenderRankings(m.activePanel == 1, m.rankingsTab, m.topIPs, m.topDomains, colW, rowH)
	logsStr := panels.RenderLogs(&m.logViewport, m.activePanel == 2, m.visibleLogEntries(), m.logFilter, m.filterEditing, len(m.logEntries), colW, rowH)
	blockedStr := panels.RenderBlocked(m.activePanel == 3, m.blockedIPs, m.blockedListCursor, colW, rowH)

	// Compose 2x2 grid. A 1-row blank gap (REQ-VIS-2) separates the two
	// panel rows in both columns so adjacent borders do not touch.
	gapRow := lipgloss.NewStyle().Height(1).Render("")
	leftCol := lipgloss.JoinVertical(lipgloss.Top, metricsStr, gapRow, rankingsStr)
	rightCol := lipgloss.JoinVertical(lipgloss.Top, logsStr, gapRow, blockedStr)

	// Add a 1-char gap between columns.
	gap := lipgloss.NewStyle().Width(1).Render(" ")
	body := lipgloss.JoinHorizontal(lipgloss.Top, leftCol, gap, rightCol)

	// Render footer at the bottom: help text, drop badge (when drops > 0),
	// and server label, truncated to fit w.
	footer := m.renderFooterLine(w)

	// Show tip message between body and footer (e.g., remind about reconfigure).
	var composed string
	if m.tipMessage != "" {
		tipStyle := lipgloss.NewStyle().
			Foreground(ui.AccentYellow).
			Background(ui.FooterBg).
			Width(w)
		tipLine := tipStyle.Render(" " + m.tipMessage)
		composed = lipgloss.JoinVertical(lipgloss.Top, body, tipLine, footer)
	} else {
		composed = lipgloss.JoinVertical(lipgloss.Top, body, footer)
	}

	// REQ-VIS-1: pad the root container by one row so the top panel border
	// is not clipped at terminal row 0.
	return lipgloss.NewStyle().PaddingTop(1).Render(composed)
}

// renderServerSelector renders the server selection UI on startup.
func (m Model) renderServerSelector() string {
	title := ui.TitleStyle().Render(" Select Server ")
	items := []string{title, ""}

	// Localhost option.
	if m.selectorCursor == 0 {
		items = append(items, fmt.Sprintf("  %s",
			lipgloss.NewStyle().Foreground(ui.AccentCyan).Render("> localhost (local)")))
	} else {
		items = append(items, "    localhost (local)")
	}

	for i, s := range m.servers {
		label := fmt.Sprintf("%s (%s@%s)", s.Name, s.User, s.Host)
		if m.selectorCursor == i+1 {
			items = append(items, fmt.Sprintf("  %s",
				lipgloss.NewStyle().Foreground(ui.AccentCyan).Render("> "+label)))
		} else {
			items = append(items, "    "+label)
		}
	}

	items = append(items, "")
	items = append(items, lipgloss.NewStyle().Foreground(ui.White).Render("Use ↑/↓ to navigate, Enter to select, q to quit"))

	if m.selectorErr != "" {
		items = append(items, "")
		items = append(items, lipgloss.NewStyle().Foreground(ui.AccentRed).Bold(true).Render("Error: "+m.selectorErr))
	}

	content := lipgloss.JoinVertical(lipgloss.Left, items...)

	bordered := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ui.AccentCyan).
		Padding(1, 2).
		Render(content)

	// Center the selector within the terminal, matching the modal overlays.
	return lipgloss.Place(m.width, m.height,
		lipgloss.Center, lipgloss.Center,
		bordered,
		lipgloss.WithWhitespaceChars(" "),
	)
}

// renderModalView renders the modal overlay centered on screen.
// Each modal is built as content, wrapped in a styled border, then centered
// both horizontally and vertically within the terminal using lipgloss.Place.
func (m Model) renderModalView() string {
	var content string

	switch m.modalState {
	case ModalHelp:
		content = m.renderHelpContent()

	case ModalEnteringIP:
		content = lipgloss.JoinVertical(lipgloss.Left,
			ui.TitleStyle().Render(" Block IP "),
			"",
			"Enter IP address:",
			"",
			"> "+m.modalInput+"_",
			"",
			"[Enter]  Block  [Esc]  Cancel",
			"",
		)
	case ModalChoosingType:
		content = lipgloss.JoinVertical(lipgloss.Left,
			ui.TitleStyle().Render(" Block IP "),
			"",
			"Block "+m.modalIP+"?",
			"",
			"[Enter]  Permanent",
			"[b]      Temporary (30 min)",
			"[Esc]    Cancel",
			"",
		)
	case ModalEnteringDuration:
		content = lipgloss.JoinVertical(lipgloss.Left,
			ui.TitleStyle().Render(" Block IP "),
			"",
			"Block "+m.modalIP+" temporarily",
			"",
			"Duration in minutes:",
			"",
			"> "+m.modalInput+" min_",
			"",
			"[Enter]  Confirm  [Esc]  Back",
			"",
		)
	case ModalExecuting:
		content = lipgloss.JoinVertical(lipgloss.Left,
			ui.TitleStyle().Render(" Block IP "),
			"",
			"Blocking IP...",
		)

	case ModalSearchingIP:
		content = m.renderSearchModal()

	case ModalIPDetail:
		content = m.renderIPDetail()
	}

	if m.modalErr != "" {
		errStyle := lipgloss.NewStyle().Foreground(ui.AccentRed).Bold(true)
		content += "\n\n" + errStyle.Render("Error: "+m.modalErr)
	}

	// Wrap in border.
	bordered := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ui.AccentCyan).
		Padding(1, 2).
		Render(content)

	// Center the modal within the terminal using Place.
	return lipgloss.Place(m.width, m.height,
		lipgloss.Center, lipgloss.Center,
		bordered,
		lipgloss.WithWhitespaceChars(" "),
	)
}

// renderSearchModal renders the IP search modal with input and validation.
func (m Model) renderSearchModal() string {
	inputStyle := ui.SearchAltStyle
	promptStyle := lipgloss.NewStyle().Foreground(ui.AccentCyan)
	hintStyle := lipgloss.NewStyle().Foreground(ui.White)
	content := lipgloss.JoinVertical(lipgloss.Left,
		ui.TitleStyle().Render(" Search IP "),
		"",
		promptStyle.Render("Enter IP address to inspect:"),
		"",
		inputStyle.Render("> "+m.modalInput+"_"),
		"",
		hintStyle.Render("[Enter]  Search  [Esc]  Cancel"),
		"",
	)
	if m.modalErr != "" {
		errStyle := lipgloss.NewStyle().Foreground(ui.AccentRed).Bold(true)
		content += "\n" + errStyle.Render("Error: "+m.modalErr)
	}
	return content
}

// renderIPDetail renders the IP detail modal showing traffic and actions.
// Data is computed LIVE from statsTracker, logEntries, and blockedIPs
// so the view always shows the latest information.
func (m Model) renderIPDetail() string {
	// Color helpers for sections and values.
	sectionStyle := lipgloss.NewStyle().Foreground(ui.AccentYellow).Bold(true).Underline(true)
	labelStyle := lipgloss.NewStyle().Foreground(ui.AccentCyan)
	valueStyle := lipgloss.NewStyle().Foreground(ui.White)
	dimStyle := lipgloss.NewStyle().Foreground(ui.White).Faint(true)
	bytesStyle := lipgloss.NewStyle().Foreground(ui.AccentCyan)

	// Compute live stats from the tracker and ring buffer.
	st := m.statsTracker.GetIPStats(m.searchIP, m.logEntries)
	entries := filterEntriesByIP(m.logEntries, m.searchIP)

	// Blocked status — color-coded.
	blockedStyle := lipgloss.NewStyle().Foreground(ui.StatusGreen).Bold(true)
	blockedStr := blockedStyle.Render("No")
	for _, bip := range m.blockedIPs {
		if bip.IP == m.searchIP {
			blockedStyle = lipgloss.NewStyle().Foreground(ui.AccentRed).Bold(true)
			blockedStr = blockedStyle.Render("Yes")
			break
		}
	}

	// Traffic summary
	lines := []string{
		ui.TitleStyle().Render(" IP Detail: " + m.searchIP + " "),
		"",
		sectionStyle.Render("Traffic"),
		labelStyle.Render("  Total:    ") + valueStyle.Render(ui.FormatBytes(st.TotalBytes)),
		labelStyle.Render("  Requests: ") + valueStyle.Render(fmt.Sprintf("%d", st.TotalCount)),
		labelStyle.Render("  Blocked:  ") + blockedStr,
		"",
	}

	// Top domains with ranking numbers
	lines = append(lines, sectionStyle.Render("Top Domains"))
	if len(st.TopDomains) > 0 {
		for i, d := range st.TopDomains {
			rank := dimStyle.Render(fmt.Sprintf("%2d.", i+1))
			lines = append(lines,
				fmt.Sprintf("  %s %-25s %s",
					rank,
					valueStyle.Render(d.Name),
					bytesStyle.Render(ui.FormatBytes(d.Bytes))))
		}
	} else {
		lines = append(lines, "  "+valueStyle.Render("No traffic data for this IP"))
	}
	lines = append(lines, "")

	// Recent log entries (show up to 8)
	lines = append(lines, sectionStyle.Render("Recent Log Entries"))
	if len(entries) > 8 {
		entries = entries[:8]
	}
	if len(entries) > 0 {
		for _, e := range entries {
			ts := e.Timestamp.Format("15:04:05")
			method := colorizeMethod(e.Method)
			codeStr := colorizeCode(e.Code, e.Code)
			statusStr := fmt.Sprintf("%d", e.Status)
			codeStatus := fmt.Sprintf("%s/%s", codeStr, statusStr)
			shortURL := shortenURL(e.URL, 25)
			lines = append(lines,
				fmt.Sprintf("  %s %s %s %s",
					dimStyle.Render(ts),
					method,
					valueStyle.Render(e.ClientIP),
					codeStatus+" "+valueStyle.Render(shortURL)))
		}
	} else {
		lines = append(lines, "  "+valueStyle.Render("No log entries for this IP"))
	}
	lines = append(lines, "")

	// Actions
	actionsStyle := lipgloss.NewStyle().Foreground(ui.White).Bold(true)
	lines = append(lines, actionsStyle.Render("[b] Block  [u] Unblock  [Esc] Back"))

	content := lipgloss.JoinVertical(lipgloss.Left, lines...)

	if m.modalErr != "" {
		errStyle := lipgloss.NewStyle().Foreground(ui.AccentRed).Bold(true)
		content += "\n" + errStyle.Render("Error: "+m.modalErr)
	}

	return content
}

// formatServerLabel returns the display string for the current server.
// For localhost: "localhost". For remote: "name (user@host)".
func (m Model) formatServerLabel() string {
	if m.serverUser != "" {
		return fmt.Sprintf("%s (%s@%s)", m.serverName, m.serverUser, m.serverHost)
	}
	return m.serverName
}

// totalDropped sums tailer and executor drops; nil components contribute 0.
func (m Model) totalDropped() int64 {
	var total int64
	if m.logTailer != nil {
		total += m.logTailer.Dropped()
	}
	if m.executor != nil {
		total += m.executor.DroppedLines()
	}
	return total
}

// renderFooterLine renders help text, drop badge (when drops > 0), and
// server label in one footer line of exactly width w. Truncation priority:
// badge never truncates, server label next ("..." ellipsis), help last.
func (m Model) renderFooterLine(w int) string {
	var badge string
	if n := m.totalDropped(); n > 0 {
		badge = ui.DropBadgeStyle.Render(" ⚠ " + formatDropped(n) + " dropped ")
	}
	seps := 1 // between help and label; +1 when the badge is present
	if badge != "" {
		seps++
	}
	avail := max(w-lipgloss.Width(badge)-seps, 0)

	help := ui.FooterHelpText
	helpBudget, labelBudget := lipgloss.Width(help), avail-lipgloss.Width(help)
	if labelBudget < 5 { // below the " ... " label minimum
		helpBudget, labelBudget = avail-5, 5
		if helpBudget < 0 {
			helpBudget, labelBudget = avail, 0
		}
	}

	parts := []string{truncateRunes(help, helpBudget)}
	if badge != "" {
		parts = append(parts, badge)
	}
	if labelBudget > 0 {
		parts = append(parts, m.renderFooterLabel(labelBudget))
	}
	return ui.FooterStyle.Width(w).Render(strings.Join(parts, " "))
}

// renderFooterLabel renders the server label padded to budget columns,
// truncated with "..." when it does not fit.
func (m Model) renderFooterLabel(budget int) string {
	label := m.formatServerLabel()
	if maxW := budget - 2; lipgloss.Width(label) > maxW {
		if maxW < 4 {
			label = "..."
		} else {
			label = truncateRunes(label, maxW-3) + "..."
		}
	}
	style := lipgloss.NewStyle().Foreground(ui.AccentCyan).Background(ui.FooterBg)
	return style.Render(" " + label + " ")
}

// formatDropped renders a drop count: exact below 1000, one-decimal K/M above.
func formatDropped(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// truncateRunes truncates s to at most n runes.
func truncateRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// renderHelpContent builds the keybinding reference table for the help modal.
func (m Model) renderHelpContent() string {
	keyStyle := lipgloss.NewStyle().Foreground(ui.AccentCyan).Bold(true)
	descStyle := lipgloss.NewStyle().Foreground(ui.White)
	sectionStyle := lipgloss.NewStyle().Foreground(ui.AccentYellow).Bold(true).Underline(true)
	dismissStyle := lipgloss.NewStyle().Foreground(ui.White)

	helpKey := func(b key.Binding) string {
		return fmt.Sprintf("  %-14s %s", keyStyle.Render(b.Help().Key), descStyle.Render(b.Help().Desc))
	}

	var lines []string
	lines = append(lines, ui.TitleStyle().Render(" LazySquid Keybindings "))
	lines = append(lines, "")
	lines = append(lines, sectionStyle.Render("Navigation"))
	lines = append(lines, helpKey(Keys.Tab))
	lines = append(lines, helpKey(Keys.ShiftTab))
	lines = append(lines, helpKey(Keys.Up))
	lines = append(lines, helpKey(Keys.Down))
	lines = append(lines, helpKey(Keys.Left))
	lines = append(lines, helpKey(Keys.Right))
	lines = append(lines, "")
	lines = append(lines, sectionStyle.Render("Actions"))
	lines = append(lines, helpKey(Keys.Block))
	lines = append(lines, helpKey(Keys.Unblock))
	lines = append(lines, helpKey(Keys.Search))
	lines = append(lines, helpKey(Keys.Filter))
	lines = append(lines, helpKey(Keys.Clear))
	lines = append(lines, "")
	lines = append(lines, sectionStyle.Render("General"))
	lines = append(lines, helpKey(Keys.Help))
	lines = append(lines, helpKey(Keys.Quit))
	lines = append(lines, helpKey(Keys.Enter))
	lines = append(lines, helpKey(Keys.Esc))
	lines = append(lines, "")
	lines = append(lines, dismissStyle.Render("[?] [Esc] [q] [Enter]  close"))

	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

// ── Color helpers for log entries in the IP detail view ──

// colorizeMethod returns a styled HTTP method string.
func colorizeMethod(method string) string {
	switch method {
	case "CONNECT":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#FF8800")).Bold(true).Render(method)
	case "POST":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#00FF88")).Bold(true).Render(method)
	case "GET":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#88CCFF")).Bold(true).Render(method)
	default:
		return lipgloss.NewStyle().Foreground(ui.White).Render(method)
	}
}

// colorizeCode applies color styling based on the Squid result code.
func colorizeCode(code string, text string) string {
	switch code {
	case "TCP_HIT":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#00FF88")).Render(text)
	case "TCP_DENIED":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#FF4444")).Render(text)
	case "TCP_MISS":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#FFDD00")).Render(text)
	default:
		return lipgloss.NewStyle().Foreground(ui.White).Render(text)
	}
}

// shortenURL strips the protocol prefix and truncates the URL to maxLen chars.
func shortenURL(url string, maxLen int) string {
	if url == "" || url == "-" {
		return "-"
	}
	short := url
	if idx := strings.Index(short, "://"); idx >= 0 {
		short = short[idx+3:]
	}
	if len(short) > maxLen {
		short = short[:maxLen] + "…"
	}
	return short
}
