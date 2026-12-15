package app

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/rodrigonza92/LazySquid/internal/squid"
	"github.com/rodrigonza92/LazySquid/internal/stats"
)

// withSize returns a minimal Model driven through Update with a WindowSizeMsg
// so the layout path is exercised exactly as in the real program.
func withSize(w, h int) Model {
	m := Model{
		ready:           true,
		width:           w,
		height:          h,
		serverName:      "localhost",
		showingSelector: false,
		modalState:      ModalIdle,
		statsTracker:    stats.New(),
		aclManager:      squid.NewACLManager("/tmp/test-blocked-ip.acl"),
		logViewport:     viewport.New(viewport.WithWidth(10), viewport.WithHeight(10)),
	}
	updated, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return updated.(Model)
}

// isBlank reports whether a rendered line is empty or whitespace-only.
func isBlank(line string) bool {
	return strings.TrimSpace(line) == ""
}

// footerLineIndex returns the index of the first line containing the footer
// keybinding hint, or -1 if not found.
func footerLineIndex(lines []string) int {
	for i, l := range lines {
		if strings.Contains(l, "[b] Block") {
			return i
		}
	}
	return -1
}

// TestRootTopPadding renders a blank leading line (REQ-VIS-1).
func TestRootTopPadding(t *testing.T) {
	m := withSize(80, 24)
	out := m.View().Content
	lines := strings.Split(out, "\n")

	if len(lines) == 0 {
		t.Fatal("View() returned no lines")
	}
	if !isBlank(lines[0]) {
		t.Errorf("REQ-VIS-1: expected row 0 to be a blank padding line, got %q", lines[0])
	}
	// No border glyph should occupy row 0, column 0.
	if strings.ContainsAny(lines[0], "╭╮╰╯─│├┤") {
		t.Errorf("REQ-VIS-1: row 0 must not contain border glyphs, got %q", lines[0])
	}
}

// TestSingleGapRowBetweenPanelRows asserts exactly one blank line separates
// the two panel rows (REQ-VIS-2).
func TestSingleGapRowBetweenPanelRows(t *testing.T) {
	m := withSize(80, 24)
	out := m.View().Content
	lines := strings.Split(out, "\n")

	footerIdx := footerLineIndex(lines)
	if footerIdx < 0 {
		t.Fatal("could not locate footer line in View() output")
	}

	// Count blank lines strictly between the top padding row (index 0) and
	// the footer. There must be exactly one: the inter-row gap.
	blanks := 0
	for i := 1; i < footerIdx; i++ {
		if isBlank(lines[i]) {
			blanks++
		}
	}
	if blanks != 1 {
		t.Errorf("REQ-VIS-2: expected exactly 1 blank gap row between panel rows, got %d", blanks)
	}
}

// TestShortTerminalDoesNotPanic asserts that a tiny terminal renders a
// non-empty string without panicking (REQ-VIS-3). This is a characterization
// test of the safe small-terminal path; it locks in the no-panic guarantee
// while the content height math changes from h-1 to h-2.
func TestShortTerminalDoesNotPanic(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("REQ-VIS-3: View() panicked at 80x4: %v", r)
		}
	}()

	m := withSize(80, 4)
	out := m.View().Content

	if out == "" {
		t.Errorf("REQ-VIS-3: View() returned empty string at 80x4")
	}
}
