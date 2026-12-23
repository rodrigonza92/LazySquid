package panels

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/viewport"
	"charm.land/lipgloss/v2"
	"github.com/rodrigonza92/LazySquid/internal/parser"
	"github.com/rodrigonza92/LazySquid/internal/ui"
)

// Squid code color mapping.
var (
	colorGreen  = lipgloss.NewStyle().Foreground(lipgloss.Color("#00FF88")).Render
	colorRed    = lipgloss.NewStyle().Foreground(lipgloss.Color("#FF4444")).Render
	colorYellow = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFDD00")).Render
	colorWhite  = lipgloss.NewStyle().Foreground(ui.White).Render
)

// LogViewportHeight returns the viewport content height RenderLogs uses for
// a Logs panel of the given outer height: the border (2 rows), the title
// line and the blank line under it leave panelHeight-4 rows; a visible
// filter bar replaces the blank line and steals one more. The result never
// drops below 3 rows.
func LogViewportHeight(panelHeight int, filterBarVisible bool) int {
	h := panelHeight - 4
	if filterBarVisible {
		h--
	}
	if h < 3 {
		h = 3
	}
	return h
}

// RenderLogs renders Panel 3: the scrollable log viewport with live entries.
//
// entries are the VISIBLE entries (already filtered by the caller through
// Model.visibleLogEntries — the single source of truth); total is the full
// retained count for the match counter. A non-empty filter (or an open
// editing session) adds a filter bar row under the title and a "x/total"
// counter in the title.
func RenderLogs(vp *viewport.Model, active bool, entries []parser.LogEntry, filter string, filterEditing bool, total int, width, height int) string {
	var borderStyle lipgloss.Style
	if active {
		borderStyle = ui.ActiveBorder(ui.AccentGreen)
	} else {
		borderStyle = ui.InactiveBorder()
	}

	// Update viewport dimensions. LogViewportHeight is the single source of
	// truth for the content height, shared with the app update path so the
	// persisted viewport is sized exactly like this render path sizes it.
	vp.SetWidth(width - 2)
	filterBarVisible := filter != "" || filterEditing
	vp.SetHeight(LogViewportHeight(height, filterBarVisible))

	// The filter bar replaces the blank line under the title, stealing one
	// row from the viewport so the panel keeps its outer height budget.
	var filterBar string
	if filterBarVisible {
		filterBar = renderFilterBar(filter, filterEditing, vp.Width())
	}

	// Title shows a visible/total match counter while a filter is active.
	title := " Logs "
	if filter != "" {
		title = fmt.Sprintf(" Logs (%d/%d) ", len(entries), total)
	}

	// Rebuild viewport content from the ring buffer if there are entries.
	if len(entries) > 0 {
		vp.SetContent(buildLogContent(entries, vp.Width()))
	} else if filter != "" {
		vp.SetContent(noMatchesContent(filter))
	} else if vp.View() == "" {
		vp.SetContent("Waiting for log data...")
	}

	rows := []string{ui.TitleStyle().Render(title)}
	if filterBar != "" {
		rows = append(rows, filterBar)
	} else {
		rows = append(rows, "")
	}
	rows = append(rows, vp.View())
	content := lipgloss.JoinVertical(lipgloss.Left, rows...)

	// Subtract the 2-cell border overhead so the box's OUTER size is width x
	// height (the caller's budget), not width+2 x height+2. See RenderMetrics
	// for the full rationale.
	return borderStyle.Width(max(width, 3)).Height(max(height, 3)).Render(content)
}

// renderFilterBar renders the logs filter bar row. While editing, the query
// is shown with a cursor block; when the filter is active but not being
// edited, the whole bar is dimmed. The plain query is truncated before any
// styling is applied so the bar never exceeds the panel width and ANSI
// sequences stay balanced.
func renderFilterBar(filter string, editing bool, width int) string {
	const prompt = "filter: "
	avail := width - lipgloss.Width(prompt) - 1 // 1 for the editing cursor
	if !editing {
		avail++
	}
	if avail < 1 {
		avail = 1
	}
	query := sanitizeDisplay(filter)
	if lipgloss.Width(query) > avail {
		query = truncateVisible(query, avail)
	}

	if editing {
		promptStyle := lipgloss.NewStyle().Foreground(ui.AccentCyan).Bold(true)
		queryStyle := lipgloss.NewStyle().Foreground(ui.White)
		return promptStyle.Render(prompt) + queryStyle.Render(query) + promptStyle.Render("▏")
	}
	return lipgloss.NewStyle().Foreground(ui.EmptyText).Render(prompt + query)
}

// noMatchesContent renders the empty-state message shown when a filter is
// active but matches nothing.
func noMatchesContent(filter string) string {
	return lipgloss.NewStyle().Foreground(ui.EmptyText).Render(fmt.Sprintf("no matches for %q", filter))
}

// buildLogContent renders all log entries with color-coded Squid result codes.
// Uses lipgloss.Width for ANSI-safe truncation instead of raw len().
func buildLogContent(entries []parser.LogEntry, maxWidth int) string {
	var result string

	for _, entry := range entries {
		line := formatLogLine(entry, maxWidth)
		result += line + "\n"
	}

	return result
}

// maxDomainLen is the maximum visible characters to show from a domain/URL.
const maxDomainLen = 25

// Fixed visible column widths for the log-line prefix. The PLAIN text is
// padded to these widths before any styling, so ClientIP starts at the
// same visible column on every row no matter how long the method or code
// are. Methods wider than their column (rare, e.g. PROPFIND) and codes
// wider than theirs (TCP_TUNNEL_ABORTED) truncate with a trailing "…".
const (
	// methodWidth covers the longest common methods (CONNECT, OPTIONS).
	methodWidth = 7
	// statusWidth fits the 3-digit HTTP status.
	statusWidth = 3
	// codeWidth covers common Squid codes (TCP_TUNNEL, ERR_*).
	codeWidth = 10
	// narrowCodeWidth is the fallback for narrow panels; see logCodeWidth.
	narrowCodeWidth = 7
)

// logCodeWidth picks the Squid result code column width for a panel of
// maxWidth columns. Codes get the full codeWidth when the panel can still
// afford a usable URL after the padded prefix: timestamp (8) + separators
// (5) + method (7) + status (3) + a typical 8-char client IP + a 9-char URL
// host plus the 10-wide code totals 50 columns. A 100-col terminal gives
// this panel only 47 (colW-2), so narrower panels trade three code columns
// back to the URL (long codes truncate with "…" instead of the host).
func logCodeWidth(maxWidth int) int {
	if maxWidth >= 13+methodWidth+codeWidth+statusWidth+8+9 {
		return codeWidth
	}
	return narrowCodeWidth
}

// padTruncate right-pads plain (unstyled) text to exactly width visible
// columns, truncating longer text to width-1 runes plus a trailing "…".
// It runs BEFORE any styling so ANSI escape codes never disturb the
// padding math.
func padTruncate(text string, width int) string {
	r := []rune(text)
	if len(r) > width {
		r = append(r[:width-1], '…')
	}
	return string(r) + strings.Repeat(" ", max(width-len(r), 0))
}

// formatLogLine formats a single LogEntry into a compact, colorized display line.
// Format: HH:MM:SS METHOD CODE/STATUS CLIENTIP URL
// METHOD, CODE and STATUS occupy fixed visible widths (padded before
// styling; see the constants above) so every row's ClientIP starts at the
// same column. The URL is shortened so the full line stays within maxWidth
// VISIBLE characters (using lipgloss.Width, which ignores ANSI escape
// codes) and ends with "…" when truncated.
func formatLogLine(entry parser.LogEntry, maxWidth int) string {
	cw := logCodeWidth(maxWidth)

	// Every field below comes from an untrusted access.log line (client-
	// controlled request data), so strip terminal control characters and
	// ANSI escape sequences before any width math or lipgloss styling.
	method := sanitizeDisplay(entry.Method)
	if method == "" {
		method = "-"
	}
	code := sanitizeDisplay(entry.Code)
	clientIP := sanitizeDisplay(entry.ClientIP)

	statusStr := fmt.Sprintf("%d", entry.Status)
	ts := entry.Timestamp.Format("15:04:05")

	// Pad the plain text FIRST so every row shares identical column
	// boundaries, then style the already-padded fields. The color switch
	// stays keyed on the sanitized method/code.
	methodCol := padTruncate(method, methodWidth)
	codeCol := padTruncate(code, cw)
	statusCol := padTruncate(statusStr, statusWidth)

	// Build the non-URL prefix (timestamp, method, code/status, client IP).
	prefix := fmt.Sprintf("%s %s %s/%s %s ",
		colorWhite(ts),
		colorizeHTTPMethod(method, methodCol),
		colorizeCode(code, codeCol),
		colorWhite(statusCol),
		colorWhite(clientIP),
	)

	// The padded prefix is deterministic, so the URL gets every remaining
	// column; the truncation below clamps it to fit exactly.
	prefixVisible := lipgloss.Width(prefix)
	avail := maxWidth - prefixVisible

	// Build and truncate the URL portion.
	url := sanitizeDisplay(entry.URL)
	if url == "" || url == "-" || avail < 3 {
		url = "-"
	} else {
		short := url
		if idx := strings.Index(short, "://"); idx >= 0 {
			short = short[idx+3:]
		}
		if lipgloss.Width(short) > avail {
			if avail > 3 {
				short = truncateVisible(short, avail-1) + "…"
			} else {
				short = "…"
			}
		}
		url = colorWhite(short)
	}

	return prefix + url
}

// sanitizeDisplay removes terminal control characters and ANSI escape
// sequences from untrusted text (access.log fields, filter text) before it
// is styled or rendered. ESC-introduced sequences (CSI, OSC/DCS/SOS/PM/APC
// strings, and two-byte escapes) are dropped whole so no fragment leaks;
// other C0 controls and DEL are dropped byte by byte.
func sanitizeDisplay(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		c := s[i]
		if c == 0x1b {
			i++
			if i >= len(s) {
				break
			}
			switch s[i] {
			case '[': // CSI: ESC [ params/intermediates, final byte 0x40-0x7e
				i++
				for i < len(s) && !(s[i] >= 0x40 && s[i] <= 0x7e) {
					i++
				}
				if i < len(s) {
					i++
				}
			case ']', 'P', 'X', '^', '_': // string sequences end with BEL or ST
				i++
				for i < len(s) {
					if s[i] == 0x07 {
						i++
						break
					}
					if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
						i += 2
						break
					}
					i++
				}
			default: // two-byte escape: drop the ESC and its final byte
				i++
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			// Drop invalid UTF-8 bytes instead of forwarding them raw.
			i++
			continue
		}
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			// Drop C0 controls, DEL and C1 controls (including 8-bit CSI/OSC).
			i += size
			continue
		}
		b.WriteRune(r)
		i += size
	}
	return b.String()
}

// truncateVisible truncates a string to at most maxLen VISIBLE characters,
// preserving ANSI escape codes (which lipgloss.Width ignores).
func truncateVisible(s string, maxLen int) string {
	var result []byte
	var visLen int
	for i := 0; i < len(s); i++ {
		if s[i] == '\x1b' {
			// Pass through ANSI escape sequences without counting them.
			result = append(result, s[i])
			for i+1 < len(s) && !(s[i] == 'm' && s[i-1] >= '0' && s[i-1] <= '9') {
				i++
				result = append(result, s[i])
			}
		} else {
			if visLen >= maxLen {
				break
			}
			result = append(result, s[i])
			visLen++
		}
	}
	return string(result)
}

// colorizeHTTPMethod applies color styling based on the raw HTTP method;
// text is the already-padded method column to render.
func colorizeHTTPMethod(method string, text string) string {
	switch method {
	case "CONNECT":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#FF8800")).Render(text)
	case "POST":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#00FF88")).Render(text)
	case "GET":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#88CCFF")).Render(text)
	default:
		return colorWhite(text)
	}
}

// colorizeCode applies color styling based on the Squid result code.
func colorizeCode(code string, text string) string {
	switch code {
	case "TCP_HIT":
		return colorGreen(text)
	case "TCP_DENIED":
		return colorRed(text)
	case "TCP_MISS":
		return colorYellow(text)
	default:
		return colorWhite(text)
	}
}
