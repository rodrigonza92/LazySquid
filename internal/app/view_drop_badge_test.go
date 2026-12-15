package app

import (
	"context"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/rodrigonza92/LazySquid/internal/parser"
)

// sampleBadgeLine is a parseable Squid access.log line for drop tests.
const sampleBadgeLine = "1784894217.123    100 10.0.0.1 TCP_MISS/404 1234 - - - HIER_DIRECT/1.2.3.4 -"

// tailerWithDrops builds a real remote tailer that dropped exactly n
// entries: fill past capacity, close, drain — synchronous and cap-relative.
func tailerWithDrops(t *testing.T, n int) *parser.Tailer {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	inCh := make(chan []byte)
	tr := parser.NewRemoteTailer(ctx, inCh)
	for i := 0; i < cap(tr.Entries())+n; i++ {
		inCh <- []byte(sampleBadgeLine)
	}
	// Unparseable fence: proves all prior drop decisions are made before the
	// drain can free entries slots (see parser/tailer_drop_test.go).
	inCh <- []byte("fence: not a log line")
	close(inCh)
	for range tr.Entries() {
	}
	return tr
}

// TestTotalDroppedSumsSources asserts the total is tailer plus executor drops.
func TestTotalDroppedSumsSources(t *testing.T) {
	m := minimalModel()
	m.logTailer = tailerWithDrops(t, 3)
	m.executor = &fakeExecutor{dropped: 4}

	if got := m.totalDropped(); got != 7 {
		t.Errorf("totalDropped() = %d, want 7", got)
	}
}

// TestTotalDroppedNilTailer asserts a missing tailer contributes 0, no panic.
func TestTotalDroppedNilTailer(t *testing.T) {
	m := minimalModel()
	m.executor = &fakeExecutor{dropped: 4}

	if got := m.totalDropped(); got != 4 {
		t.Errorf("totalDropped() = %d, want 4", got)
	}
}

// TestTotalDroppedNilExecutor asserts a missing executor contributes 0, no
// panic (drop-observability: missing executor scenario).
func TestTotalDroppedNilExecutor(t *testing.T) {
	m := minimalModel()
	m.logTailer = tailerWithDrops(t, 2)

	if got := m.totalDropped(); got != 2 {
		t.Errorf("totalDropped() = %d, want 2", got)
	}
}

// TestTotalDroppedNilBoth asserts no tailer and no executor read 0, no panic.
func TestTotalDroppedNilBoth(t *testing.T) {
	m := minimalModel()

	if got := m.totalDropped(); got != 0 {
		t.Errorf("totalDropped() = %d, want 0", got)
	}
}

// TestViewBadgeHiddenAtZeroDrops asserts no "dropped" text at zero drops.
func TestViewBadgeHiddenAtZeroDrops(t *testing.T) {
	m := minimalModel()

	if out := m.View().Content; strings.Contains(out, "dropped") {
		t.Errorf("footer must not render a drop badge at zero drops")
	}
}

// TestViewBadgeShowsDrops asserts the footer renders "⚠ N dropped" with
// compact K formatting for large counts.
func TestViewBadgeShowsDrops(t *testing.T) {
	for _, tc := range []struct {
		name    string
		dropped int64
		want    string
	}{
		{"small", 3, "⚠ 3 dropped"},
		{"thousands", 1537, "1.5K dropped"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := minimalModel()
			m.executor = &fakeExecutor{dropped: tc.dropped}

			if out := m.View().Content; !strings.Contains(out, tc.want) {
				t.Errorf("footer missing %q for %d drops", tc.want, tc.dropped)
			}
		})
	}
}

// TestFooterLineNarrowWidthBadgeWins asserts the badge renders intact and the
// line fits when width is too small for badge + label + help. Full-layout
// overflow is covered by the view_render_test fit suite.
func TestFooterLineNarrowWidthBadgeWins(t *testing.T) {
	m := minimalModel()
	m.serverName = "a-very-long-production-server-name"
	m.serverUser = "someuser"
	m.serverHost = "host.example.com"
	m.executor = &fakeExecutor{dropped: 3}

	line := m.renderFooterLine(80)

	if !strings.Contains(line, "⚠ 3 dropped") {
		t.Errorf("badge must render intact at narrow width, got %q", line)
	}
	if got := lipgloss.Width(line); got > 80 {
		t.Errorf("footer line width %d exceeds 80", got)
	}
}
