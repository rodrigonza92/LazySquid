package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/rodrigonza92/LazySquid/internal/ui/panels"
)

// TestSyncLogViewportSizeTinyTerminalClampsWidth asserts the persisted
// viewport width never drops below 1 on terminals far below the 80x24
// render minimum: gridLayout gives colW = (w-1)/2, so colW-2 would go
// negative at w < 5. View() refuses to render at these sizes, but the
// persisted size must stay sane regardless (and sizing must not panic).
func TestSyncLogViewportSizeTinyTerminalClampsWidth(t *testing.T) {
	for _, size := range []struct{ w, h int }{{2, 2}, {4, 2}, {1, 1}} {
		m := minimalModel()
		res, _ := m.Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})
		m = res.(Model)

		if got := m.logViewport.Width(); got < 1 {
			t.Errorf("logViewport.Width = %d at %dx%d, want >= 1", got, size.w, size.h)
		}
	}
}

// TestLogViewportHeightMatchesRenderPath is the real-path regression test
// for the Logs viewport height mismatch: the persisted viewport must be
// sized with exactly the math the render path uses, so GotoBottom
// auto-follow keeps the newest entry visible when the Logs panel is
// focused.
//
// gridLayout (shared with view.go) computes contentH = h-2,
// rowH = (contentH-1)/2; RenderLogs draws the viewport at
// panels.LogViewportHeight(rowH, filterBarVisible) = rowH-4 rows, minus 1
// more when the filter bar is visible:
//
//	100x30 -> rowH 13 -> 9 rows (8 with the filter bar)
//	120x40 -> rowH 18 -> 14 rows (13 with the filter bar)
func TestLogViewportHeightMatchesRenderPath(t *testing.T) {
	cases := []struct {
		name        string
		w, h        int
		filter      string // non-empty: drive the "/" filter flow before the batches
		batchPrefix string // prefix of the final batch ("f" matches the filter)
		marker      string // unique host marker on the newest visible entry
		wantRowH    int    // gridLayout row height at this size
		wantHeight  int    // panels.LogViewportHeight(rowH, filterBarVisible)
	}{
		{"100x30 no filter", 100, 30, "", "new", "ZNEWEST", 13, 9},
		{"100x30 filter bar", 100, 30, "f", "f", "FNEWEST", 13, 8},
		{"120x40 no filter", 120, 40, "", "new", "ZNEWEST", 18, 14},
		{"120x40 filter bar", 120, 40, "f", "f", "FNEWEST", 18, 13},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := minimalModel()
			res, _ := m.Update(tea.WindowSizeMsg{Width: tc.w, Height: tc.h})
			m = res.(Model)
			m.activePanel = 2

			if tc.filter != "" {
				// Open the filter bar, type the query, confirm with Enter —
				// the real key flow a user follows.
				res, _ = m.Update(keyRune("/"))
				m = res.(Model)
				for _, r := range tc.filter {
					res, _ = m.Update(keyRune(string(r)))
					m = res.(Model)
				}
				res, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
				m = res.(Model)
			}

			// Fill the ring; "seed" entries are excluded by filter "f".
			res, _ = m.Update(LogBatchMsg{Entries: makeBatch(150, "seed")})
			m = res.(Model)

			// A small batch arrives; the newest entry carries a short unique
			// URL marker that survives ANSI-aware URL truncation.
			batch := makeBatch(20, tc.batchPrefix)
			batch[len(batch)-1].URL = "http://" + tc.marker
			res, _ = m.Update(LogBatchMsg{Entries: batch})
			m = res.(Model)

			// The persisted viewport height must equal the exact height the
			// render path draws for this grid row and filter-bar state.
			_, rowH := gridLayout(tc.w, tc.h)
			if rowH != tc.wantRowH {
				t.Fatalf("gridLayout(%d, %d) rowH = %d, want %d", tc.w, tc.h, rowH, tc.wantRowH)
			}
			wantHeight := panels.LogViewportHeight(rowH, tc.filter != "")
			if wantHeight != tc.wantHeight {
				t.Fatalf("panels.LogViewportHeight(%d, %t) = %d, want %d",
					rowH, tc.filter != "", wantHeight, tc.wantHeight)
			}
			if got := m.logViewport.Height(); got != wantHeight {
				t.Errorf("logViewport.Height = %d, want %d (render-path height at %dx%d)",
					got, wantHeight, tc.w, tc.h)
			}
			if view := m.View().Content; !strings.Contains(view, tc.marker) {
				t.Errorf("newest entry marker %q not visible in View(); YOffset=%d, viewport height=%d",
					tc.marker, m.logViewport.YOffset(), m.logViewport.Height())
			}
		})
	}
}
