package panels

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/viewport"
	"charm.land/lipgloss/v2"
	"github.com/rodrigonza92/LazySquid/internal/parser"
)

// logsTestEntries returns a fixed 3-entry fixture for RenderLogs tests.
func logsTestEntries() []parser.LogEntry {
	return []parser.LogEntry{
		{ClientIP: "192.168.1.10", Method: "GET", URL: "http://example.com/page", Code: "TCP_MISS", Status: 200},
		{ClientIP: "192.168.1.20", Method: "CONNECT", URL: "https://blocked.example.org:443", Code: "TCP_DENIED", Status: 407},
		{ClientIP: "10.0.0.5", Method: "POST", URL: "http://api.example.com/upload", Code: "TCP_HIT", Status: 200},
	}
}

func TestRenderLogsShowsMatchCounterWhenFilterActive(t *testing.T) {
	vp := viewport.New(viewport.WithWidth(40), viewport.WithHeight(10))

	result := RenderLogs(&vp, true, logsTestEntries()[:1], "upload", false, 3, 60, 20)

	if !contains(result, "Logs (1/3)") {
		t.Errorf("title should show match counter 'Logs (1/3)' when filter is active")
	}
}

func TestRenderLogsNoCounterWithoutFilter(t *testing.T) {
	vp := viewport.New(viewport.WithWidth(40), viewport.WithHeight(10))

	result := RenderLogs(&vp, true, logsTestEntries(), "", false, 3, 60, 20)

	if !contains(result, "Logs") {
		t.Errorf("title should contain 'Logs'")
	}
	if contains(result, "Logs (") {
		t.Errorf("title should not show a counter when no filter is active")
	}
}

func TestRenderLogsShowsFilterBarWithCursorWhileEditing(t *testing.T) {
	vp := viewport.New(viewport.WithWidth(40), viewport.WithHeight(10))

	result := RenderLogs(&vp, true, logsTestEntries(), "up", true, 3, 60, 20)

	if !contains(result, "filter:") {
		t.Errorf("filter bar prompt missing while editing")
	}
	if !contains(result, "up") {
		t.Errorf("filter query missing in filter bar")
	}
	if !contains(result, "▏") {
		t.Errorf("cursor block missing in filter bar while editing")
	}
}

func TestRenderLogsShowsFilterBarWhenEditingEmptyQuery(t *testing.T) {
	vp := viewport.New(viewport.WithWidth(40), viewport.WithHeight(10))

	result := RenderLogs(&vp, true, logsTestEntries(), "", true, 3, 60, 20)

	if !contains(result, "filter:") {
		t.Errorf("filter bar prompt missing when editing an empty query")
	}
	if !contains(result, "▏") {
		t.Errorf("cursor block missing when editing an empty query")
	}
	if contains(result, "Logs (") {
		t.Errorf("counter should not show for an empty query")
	}
}

func TestRenderLogsShowsDimmedFilterBarWithoutCursorWhenActive(t *testing.T) {
	vp := viewport.New(viewport.WithWidth(40), viewport.WithHeight(10))

	result := RenderLogs(&vp, true, logsTestEntries(), "GET", false, 3, 60, 20)

	if !contains(result, "filter: GET") {
		t.Errorf("active (non-editing) filter bar should show 'filter: GET'")
	}
	if contains(result, "▏") {
		t.Errorf("cursor block must not show when the filter is not being edited")
	}
}

func TestRenderLogsShowsNoMatchesEmptyState(t *testing.T) {
	vp := viewport.New(viewport.WithWidth(40), viewport.WithHeight(10))

	result := RenderLogs(&vp, true, nil, "zzz", false, 3, 60, 20)

	if !contains(result, `no matches for "zzz"`) {
		t.Errorf("empty state should show 'no matches for \"zzz\"'")
	}
}

func TestRenderLogsRendersOnlyProvidedEntries(t *testing.T) {
	vp := viewport.New(viewport.WithWidth(80), viewport.WithHeight(10))

	result := RenderLogs(&vp, true, logsTestEntries()[:1], "192.168.1.10", false, 3, 80, 20)

	if !contains(result, "example.com/page") {
		t.Errorf("provided entry should be rendered")
	}
	if contains(result, "blocked.example.org") {
		t.Errorf("non-provided entry must not be rendered")
	}
	if contains(result, "upload") {
		t.Errorf("non-provided entry must not be rendered")
	}
}

// TestLogViewportHeight pins the shared viewport-height helper: border
// (2 rows) + title + blank line leave panelHeight-4 rows, the filter bar
// steals one more, and the result never drops below 3. RenderLogs and the
// app update path both consume this, so the cases pin the contract.
func TestLogViewportHeight(t *testing.T) {
	cases := []struct {
		name             string
		panelHeight      int
		filterBarVisible bool
		want             int
	}{
		{"plain border overhead", 13, false, 9},
		{"filter bar steals one row", 13, true, 8},
		{"larger panel no filter", 18, false, 14},
		{"larger panel with filter", 18, true, 13},
		{"exact boundary no clamp", 7, false, 3},
		{"exact boundary with filter", 8, true, 3},
		{"clamp below minimum no filter", 6, false, 3},
		{"clamp below minimum with filter", 7, true, 3},
		{"tiny panel clamps to minimum", 3, true, 3},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := LogViewportHeight(tc.panelHeight, tc.filterBarVisible); got != tc.want {
				t.Errorf("LogViewportHeight(%d, %t) = %d, want %d",
					tc.panelHeight, tc.filterBarVisible, got, tc.want)
			}
		})
	}
}

// TestRenderLogsStillTruncatesLongURLs pins the ANSI-aware truncation
// behavior while a filter is active: long URLs must still collapse to an
// ellipsis and never widen the panel. Width 60 leaves ~20 columns for the
// URL after the line prefix, so truncation (not the "-" fallback) kicks in.
func TestRenderLogsStillTruncatesLongURLs(t *testing.T) {
	vp := viewport.New(viewport.WithWidth(80), viewport.WithHeight(10))
	entries := []parser.LogEntry{
		{ClientIP: "1.2.3.4", Method: "GET", URL: "http://example.com/" + strings.Repeat("x", 200), Code: "TCP_MISS", Status: 200},
	}

	result := RenderLogs(&vp, true, entries, "example.com", false, 1, 60, 20)

	if !contains(result, "…") {
		t.Errorf("long URL should be truncated with an ellipsis")
	}
}

// clientIPColumn returns the visible 0-based column at which ip starts in
// a styled log line. ANSI styling never reaches the raw IP bytes before
// this point except as escape codes, which lipgloss.Width ignores.
func clientIPColumn(line, ip string) int {
	return lipgloss.Width(line[:strings.Index(line, ip)])
}

// TestFormatLogLineAlignsClientIPColumn pins the column-alignment rule:
// rows whose method and code have different lengths (GET/TCP_MISS vs
// CONNECT/TCP_TUNNEL_ABORTED) must start ClientIP at the same visible
// column, on both the narrow (100-col terminal, panel width 47) and the
// wide code-column tiers.
func TestFormatLogLineAlignsClientIPColumn(t *testing.T) {
	entries := []parser.LogEntry{
		{ClientIP: "9.9.9.9", Method: "GET", URL: "http://example.com/a", Code: "TCP_MISS", Status: 200},
		{ClientIP: "8.8.8.8", Method: "CONNECT", URL: "http://example.com/b", Code: "TCP_TUNNEL_ABORTED", Status: 200},
	}

	for _, maxWidth := range []int{47, 78} {
		cols := make([]int, len(entries))
		for i, e := range entries {
			cols[i] = clientIPColumn(formatLogLine(e, maxWidth), e.ClientIP)
		}
		if cols[0] != cols[1] {
			t.Errorf("maxWidth %d: ClientIP columns differ: GET/TCP_MISS starts at %d, CONNECT/TCP_TUNNEL_ABORTED at %d",
				maxWidth, cols[0], cols[1])
		}
	}
}

// TestFormatLogLinePadsColumnsToFixedWidths pins the exact padded layout
// the alignment builds on: method 7 columns, code 10 on wide panels and 7
// on narrow ones (longer codes truncate with a trailing "…"), status 3.
// On width 78 the ClientIP starts at column 32, on width 47 at column 29.
func TestFormatLogLinePadsColumnsToFixedWidths(t *testing.T) {
	short := parser.LogEntry{ClientIP: "9.9.9.9", Method: "GET", URL: "http://example.com/a", Code: "TCP_MISS", Status: 200}
	long := parser.LogEntry{ClientIP: "8.8.8.8", Method: "CONNECT", URL: "http://example.com/b", Code: "TCP_TUNNEL_ABORTED", Status: 200}

	cases := []struct {
		name     string
		maxWidth int
		ipAt     int    // visible column where ClientIP starts
		longHead string // stripped prefix up to (and incl.) the space before ClientIP
	}{
		{"wide panel 78", 78, 32, "00:00:00 CONNECT TCP_TUNNE…/200 "},
		{"narrow panel 47", 47, 29, "00:00:00 CONNECT TCP_TU…/200 "},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, e := range []parser.LogEntry{short, long} {
				if got := clientIPColumn(formatLogLine(e, tc.maxWidth), e.ClientIP); got != tc.ipAt {
					t.Errorf("%s %s: ClientIP starts at column %d, want %d", e.Method, e.Code, got, tc.ipAt)
				}
			}
			if head := stripANSI(formatLogLine(long, tc.maxWidth)); !strings.HasPrefix(head, tc.longHead) {
				t.Errorf("long-code row head = %q, want prefix %q", head, tc.longHead)
			}
		})
	}
}

// TestFormatLogLineTruncatedURLFitsPanelAndEndsWithEllipsis pins the
// recomputed URL budget on the padded prefix: an over-long URL still
// truncates, the visible line never exceeds the panel width, and the
// truncated URL still ends with "…" on both width tiers.
func TestFormatLogLineTruncatedURLFitsPanelAndEndsWithEllipsis(t *testing.T) {
	for _, maxWidth := range []int{47, 78} {
		// ClientIP "1.1.1" keeps a URL budget wide enough for the host even
		// on the narrow tier: 47 - (13+17+5) = 12 columns.
		entry := parser.LogEntry{
			ClientIP: "1.1.1",
			Method:   "GET",
			URL:      "http://example.com/" + strings.Repeat("x", 200),
			Code:     "TCP_MISS",
			Status:   200,
		}

		visible := stripANSI(formatLogLine(entry, maxWidth))
		if !strings.HasSuffix(visible, "…") {
			t.Errorf("maxWidth %d: truncated URL should end with '…', got %q", maxWidth, visible)
		}
		if w := lipgloss.Width(visible); w > maxWidth {
			t.Errorf("maxWidth %d: visible line width %d exceeds the panel width", maxWidth, w)
		}
		if !strings.Contains(visible, "example.com") {
			t.Errorf("maxWidth %d: truncated URL should still show the host, got %q", maxWidth, visible)
		}
	}
}

// TestFormatLogLineSanitizesUntrustedFields is the LS-02 regression: a
// malicious access.log line carrying OSC title, CSI clear-screen and raw
// control bytes must never emit those sequences into the rendered line.
func TestFormatLogLineSanitizesUntrustedFields(t *testing.T) {
	entry := parser.LogEntry{
		ClientIP: "1.2.3.4\x1b[2J",
		Method:   "GET\x1b]0;pwned\x07",
		Code:     "TCP_MISS\x07\n",
		Status:   200,
		URL:      "http://example.com/\x1b]0;title\x07\x1b[2J\n\x01page\x7f",
	}

	out := formatLogLine(entry, 80)

	for _, bad := range []string{"\x1b]0;", "\x1b[2J", "\x07", "\n", "\x01", "\x7f"} {
		if strings.Contains(out, bad) {
			t.Errorf("rendered log line leaked %q: %q", bad, out)
		}
	}

	stripped := stripANSI(out)
	if strings.Contains(stripped, "pwned") || strings.Contains(stripped, "title") {
		t.Errorf("OSC payload should be stripped whole, got %q", stripped)
	}
	for _, r := range stripped {
		if r < 0x20 || r == 0x7f {
			t.Errorf("visible text still contains control rune %U: %q", r, stripped)
		}
	}
	if !strings.Contains(stripped, "example.com") || !strings.Contains(stripped, "page") {
		t.Errorf("legitimate URL text should survive sanitization, got %q", stripped)
	}
}

// TestFormatLogLineSanitizesC1AndInvalidUTF8 is the second-pass regression:
// C1 controls (raw 0x9b/0x9d and UTF-8 encoded U+009B/U+009D) and invalid UTF-8
// must not reach the rendered log line.
func TestFormatLogLineSanitizesC1AndInvalidUTF8(t *testing.T) {
	entry := parser.LogEntry{
		ClientIP: "1.2.3.4",
		Method:   "GET",
		Code:     "TCP_MISS",
		Status:   200,
		URL:      "http://example.com/\x9b2J\x9d0;title\x07\xc2\x9b2J\xffend",
	}

	out := formatLogLine(entry, 120)
	stripped := stripANSI(out)
	if strings.Contains(stripped, "\x9b") || strings.Contains(stripped, "\u009b") ||
		strings.Contains(stripped, "\x9d") || strings.Contains(stripped, "\u009d") {
		t.Errorf("rendered log line leaked C1 control: %q", stripped)
	}
	for _, r := range stripped {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			t.Errorf("visible text still contains control rune %U: %q", r, stripped)
		}
	}
	if !strings.Contains(stripped, "example.com") || !strings.Contains(stripped, "end") {
		t.Errorf("legitimate URL text should survive, got %q", stripped)
	}
}
