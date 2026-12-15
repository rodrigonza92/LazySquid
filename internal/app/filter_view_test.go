package app

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/rodrigonza92/LazySquid/internal/ui/panels"
)

// TestViewShowsFilterCounterAndBar asserts the View wiring: an active filter
// narrows the Logs panel via visibleLogEntries and renders the counter title
// plus the dimmed filter bar.
func TestViewShowsFilterCounterAndBar(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2
	m.logEntries = filterTestEntries()
	m.logFilter = "upload"

	view := m.View().Content

	if !strings.Contains(view, "Logs (1/3)") {
		t.Errorf("View should show match counter 'Logs (1/3)', got title without counter")
	}
	if !strings.Contains(view, "filter: upload") {
		t.Errorf("View should show the dimmed filter bar 'filter: upload'")
	}
	// The only matching entry is the upload one; the others are filtered out.
	// Client IPs live in the never-truncated line prefix, so they are safe
	// markers at this panel width.
	if !strings.Contains(view, "10.0.0.5") {
		t.Errorf("View should render the matching entry")
	}
	if strings.Contains(view, "192.168.1.20") {
		t.Errorf("View must not render entries excluded by the filter")
	}
}

// TestViewShowsEditingCursor asserts the editing filter bar carries the
// cursor block.
func TestViewShowsEditingCursor(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2
	m.logEntries = filterTestEntries()
	m.logFilter = "up"
	m.filterEditing = true

	view := m.View().Content

	if !strings.Contains(view, "▏") {
		t.Errorf("View should show the filter bar cursor while editing")
	}
}

// TestViewShowsNoMatchesEmptyState asserts the empty state surfaces through
// the full View path.
func TestViewShowsNoMatchesEmptyState(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2
	m.logEntries = filterTestEntries()
	m.logFilter = "zzznotfound"

	view := m.View().Content

	if !strings.Contains(view, `no matches for "zzznotfound"`) {
		t.Errorf("View should show the no-matches empty state")
	}
	if !strings.Contains(view, "Logs (0/3)") {
		t.Errorf("View should show counter 'Logs (0/3)' for zero matches")
	}
}

// TestLogBatchUpdateAppliesFilterToViewportContent asserts the update path
// (updateViewportContent) builds raw viewport content from VISIBLE entries
// only, staying consistent with the render path.
func TestLogBatchUpdateAppliesFilterToViewportContent(t *testing.T) {
	m := minimalModel()
	m.logViewport = viewport.New(viewport.WithWidth(60), viewport.WithHeight(10)) // wide enough to show raw lines untruncated
	m.activePanel = 2
	m.logFilter = "f1" // matches only batch entry 1 (URL .../f1)

	res, _ := m.Update(LogBatchMsg{Entries: makeBatch(3, "f")})
	u := res.(Model)

	vpView := u.logViewport.View()
	if !strings.Contains(vpView, "f raw line 1") {
		t.Errorf("viewport content should contain the matching entry's raw line")
	}
	if strings.Contains(vpView, "f raw line 0") {
		t.Errorf("viewport content must exclude entries filtered out")
	}
}

// TestLogBatchUpdateFilterNoMatchesShowsMessage asserts the update path
// surfaces a no-matches message instead of the waiting message when the
// filter excludes every entry.
func TestLogBatchUpdateFilterNoMatchesShowsMessage(t *testing.T) {
	m := minimalModel()
	m.logViewport = viewport.New(viewport.WithWidth(60), viewport.WithHeight(10))
	m.activePanel = 2
	m.logFilter = "nomatch"

	res, _ := m.Update(LogBatchMsg{Entries: makeBatch(3, "f")})
	u := res.(Model)

	if !strings.Contains(u.logViewport.View(), `no matches for "nomatch"`) {
		t.Errorf("viewport content should show the no-matches message")
	}
}

// TestLogBatchFilteredKeepsNewestVisible asserts auto-follow (the
// SetContent -> GotoBottom ordering) tracks the FILTERED bottom: with an
// active filter the newest matching entry stays on screen.
//
// Fixture calibration: at minimalModel's 100x30 the render path computes
// rowH = 13 and draws the viewport at panels.LogViewportHeight(13, true) = 8
// rows (rowH-4 for border/title/blank, -1 for the filter bar). The persisted
// viewport is now synced to exactly that height, so the fixture uses the
// same helper; a taller fixture would re-introduce the clipped-newest-entry
// mismatch this test guards against.
func TestLogBatchFilteredKeepsNewestVisible(t *testing.T) {
	m := minimalModel()
	m.logViewport = viewport.New(viewport.WithWidth(60), viewport.WithHeight(panels.LogViewportHeight(13, true)))
	m.activePanel = 2
	m.logFilter = "f" // excludes all "seed" entries, keeps "f" batch

	// Fill the ring with non-matching entries first.
	res, _ := m.Update(LogBatchMsg{Entries: makeBatch(100, "seed")})
	m = res.(Model)

	// A matching batch arrives; the newest entry must be visible. The marker
	// is kept short so it survives the render path's ANSI-aware URL
	// truncation at this panel width.
	batch := makeBatch(50, "f")
	batch[len(batch)-1].URL = "http://FNEWEST"
	res, _ = m.Update(LogBatchMsg{Entries: batch})
	u := res.(Model)

	if !strings.Contains(u.View().Content, "FNEWEST") {
		t.Errorf("newest matching entry not visible after auto-follow with filter active; YOffset=%d", u.logViewport.YOffset())
	}
}

// TestViewFilterEditingFullFlow asserts the live end-to-end flow: open the
// filter, type a query, confirm, and see the panel narrowed — all through
// Update/View like a real session.
func TestViewFilterEditingFullFlow(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2
	m.logEntries = filterTestEntries()

	// Open filter bar.
	res, _ := m.Update(keyRune("/"))
	m = res.(Model)
	if !m.filterEditing {
		t.Fatal("filter bar should be open")
	}

	// Type "dom:upload".
	for _, r := range "dom:upload" {
		var msg tea.KeyPressMsg
		if r == ' ' {
			msg = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
		} else {
			msg = keyRune(string(r))
		}
		res, _ = m.Update(msg)
		m = res.(Model)
	}

	// Live filtering while typing.
	visible := m.visibleLogEntries()
	if len(visible) != 1 || visible[0].ClientIP != "10.0.0.5" {
		t.Fatalf("visibleLogEntries() len = %d, want 1 (the dom:upload match)", len(visible))
	}
	if !strings.Contains(m.View().Content, "▏") {
		t.Errorf("cursor should show while editing")
	}

	// Enter confirms; the filter stays active.
	res, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = res.(Model)
	if m.filterEditing {
		t.Fatal("Enter should confirm the filter")
	}
	view := m.View().Content
	if !strings.Contains(view, "Logs (1/3)") {
		t.Errorf("confirmed filter should narrow the panel to 'Logs (1/3)'")
	}
	if strings.Contains(view, "▏") {
		t.Errorf("cursor must not show after confirming")
	}
	if !strings.Contains(view, "filter: dom:upload") {
		t.Errorf("filter bar should show the active query")
	}
}

// TestHelpModalListsFilterBinding asserts the help modal documents the "/"
// filter binding.
func TestHelpModalListsFilterBinding(t *testing.T) {
	m := minimalModel()
	m.modalState = ModalHelp

	view := m.View().Content

	if !strings.Contains(view, "filter logs") {
		t.Errorf("help modal should document the filter logs binding")
	}
	if !strings.Contains(view, "/") {
		t.Errorf("help modal should show the '/' key for the filter binding")
	}
}

// TestFooterListsFilterHint asserts the footer key hint line includes the
// filter binding at a comfortable terminal width.
func TestFooterListsFilterHint(t *testing.T) {
	m := minimalModel()

	view := m.View().Content

	if !strings.Contains(view, "[/] Filter") {
		t.Errorf("footer should include '[/] Filter' key hint")
	}
}
