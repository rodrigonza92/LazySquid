package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// TestLogViewportResizePreservesScrolledPosition drives the real Update path:
// when the user has scrolled away from the tail and the viewport height
// changes while Logs is focused, the reading position must be preserved
// instead of jumping to the bottom.
func TestLogViewportResizePreservesScrolledPosition(t *testing.T) {
	m := minimalModel()
	res, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = res.(Model)
	m.activePanel = 2

	// Seed enough entries to overflow the viewport.
	res, _ = m.Update(LogBatchMsg{Entries: makeBatch(150, "seed")})
	m = res.(Model)
	batch := makeBatch(20, "new")
	batch[len(batch)-1].URL = "http://ZNEWEST"
	res, _ = m.Update(LogBatchMsg{Entries: batch})
	m = res.(Model)

	// Scroll up away from the bottom (the Up key scrolls the focused log panel).
	for i := 0; i < 30; i++ {
		res, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
		m = res.(Model)
	}
	if m.logViewport.AtBottom() {
		t.Fatalf("precondition failed: viewport still at bottom after scrolling up (YOffset=%d)", m.logViewport.YOffset())
	}
	beforeYOffset := m.logViewport.YOffset()

	// Resize to change the viewport height while Logs stays focused.
	res, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = res.(Model)

	if got := m.logViewport.YOffset(); got != beforeYOffset {
		t.Errorf("YOffset = %d after height change, want %d (reading position preserved)", got, beforeYOffset)
	}
	if view := m.View().Content; strings.Contains(view, "ZNEWEST") {
		t.Errorf("newest entry became visible after height change; viewport jumped to bottom (YOffset=%d)", m.logViewport.YOffset())
	}
}

// TestLogViewportAnchorsOnFocus asserts that moving focus into Logs re-anchors
// the viewport to the bottom so entries that arrived while the panel was
// unfocused become visible, for both Tab and Shift+Tab.
func TestLogViewportAnchorsOnFocus(t *testing.T) {
	cases := []struct {
		name string
		key  tea.KeyMsg
	}{
		{"Tab", tea.KeyPressMsg{Code: tea.KeyTab}},
		{"ShiftTab", tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := minimalModel()
			res, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
			m = res.(Model)
			m.activePanel = 0

			batch := makeBatch(80, "new")
			batch[len(batch)-1].URL = "http://ZNEWEST"
			res, _ = m.Update(LogBatchMsg{Entries: batch})
			m = res.(Model)

			// Two presses reach Logs (panel 2) from panel 0 either direction.
			for i := 0; i < 2; i++ {
				res, _ = m.Update(tc.key)
				m = res.(Model)
			}
			if m.activePanel != 2 {
				t.Fatalf("activePanel = %d after two %s presses, want 2", m.activePanel, tc.name)
			}
			if view := m.View().Content; !strings.Contains(view, "ZNEWEST") {
				t.Errorf("newest entry not visible after focusing Logs with %s (YOffset=%d, atBottom=%v)",
					tc.name, m.logViewport.YOffset(), m.logViewport.AtBottom())
			}
		})
	}
}
