package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/viewport"
	"github.com/rodrigonza92/LazySquid/internal/parser"
	"github.com/rodrigonza92/LazySquid/internal/ui/panels"
)

// makeBatch returns n parsed log entries with unique per-entry ClientIP keys
// ("<prefix>-<i>") so ring-trim and stats membership are unambiguous. Each
// entry carries the same domain (example.com) and a raw line; tests that need
// a recognizable rendered marker override URL on the last entry.
func makeBatch(n int, prefix string) []parser.LogEntry {
	entries := make([]parser.LogEntry, n)
	ts := time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC)
	for i := 0; i < n; i++ {
		entries[i] = parser.LogEntry{
			ClientIP:  fmt.Sprintf("%s-%d", prefix, i),
			Bytes:     100,
			Method:    "GET",
			URL:       fmt.Sprintf("http://example.com/%s%d", prefix, i),
			Code:      "TCP_MISS",
			Status:    200,
			Timestamp: ts,
			Raw:       fmt.Sprintf("%s raw line %d", prefix, i),
		}
	}
	return entries
}

// --- R1: block-then-drain batch command ---

// TestLogTailerCmdDrainsAll asserts the Cmd blocks on the first receive then
// non-blocking drains every ready entry into a single LogBatchMsg (R1: drains
// all available).
func TestLogTailerCmdDrainsAll(t *testing.T) {
	m := minimalModel()
	ch := make(chan parser.LogEntry, 300) // bidirectional local; field is <-chan
	m.logEntriesCh = ch
	for _, e := range makeBatch(7, "ip") {
		ch <- e
	}

	cmd := m.logTailerCmd()
	msg := cmd()
	batch, ok := msg.(LogBatchMsg)
	if !ok {
		t.Fatalf("cmd() returned %T (%v), want LogBatchMsg", msg, msg)
	}
	if len(batch.Entries) != 7 {
		t.Fatalf("LogBatchMsg.Entries len = %d, want 7 (drain all ready)", len(batch.Entries))
	}
}

// TestLogTailerCmdReturnsNilOnClosedChannel asserts a closed channel with no
// pending entry yields nil from the Cmd — stopping the re-queue loop (R1:
// closed channel stops re-queue).
func TestLogTailerCmdReturnsNilOnClosedChannel(t *testing.T) {
	m := minimalModel()
	ch := make(chan parser.LogEntry, 8)
	m.logEntriesCh = ch
	close(ch)

	cmd := m.logTailerCmd()
	msg := cmd()
	if msg != nil {
		t.Fatalf("cmd() on closed-empty channel returned %T (%v), want nil", msg, msg)
	}
}

// TestLogTailerCmdCapsAtMaxBatch asserts a batch is capped at maxBatch even
// when the channel holds more (R1: batch capped at maxBatch).
func TestLogTailerCmdCapsAtMaxBatch(t *testing.T) {
	m := minimalModel()
	ch := make(chan parser.LogEntry, 400)
	m.logEntriesCh = ch
	for _, e := range makeBatch(300, "ip") {
		ch <- e
	}

	cmd := m.logTailerCmd()
	msg := cmd()
	batch, ok := msg.(LogBatchMsg)
	if !ok {
		t.Fatalf("cmd() returned %T (%v), want LogBatchMsg", msg, msg)
	}
	if len(batch.Entries) != maxBatch {
		t.Fatalf("LogBatchMsg.Entries len = %d, want maxBatch=%d", len(batch.Entries), maxBatch)
	}
}

// --- R2: single-Update batch amortization ---

// TestLogBatchUpdateRingAbsorbsAndTrims asserts a single Update of a large
// batch appends+trims the ring ONCE to 500 keeping the last 500, while stats
// remain all-time (ring-trimmed entries still count), matching the pre-existing
// single-entry semantics (R2: ring absorbs batch and trims).
func TestLogBatchUpdateRingAbsorbsAndTrims(t *testing.T) {
	m := minimalModel()
	// Seed the ring directly (stats empty), mirroring the spec pre-state of a
	// 450-entry ring receiving a 550-entry batch. Combined = 1000 entries.
	m.logEntries = makeBatch(450, "pre")
	batch := makeBatch(550, "batch")
	for i := range batch {
		batch[i].URL = "http://example.com/batch" // uniform domain, membership via ClientIP instead
	}

	res, _ := m.Update(LogBatchMsg{Entries: batch})
	u := res.(Model)

	// Ring trimmed to maxLogEntries (500): last 500 of (450 pre + 550 batch).
	if len(u.logEntries) != 500 {
		t.Fatalf("len(logEntries) = %d, want 500 (ring trimmed once)", len(u.logEntries))
	}
	// Last 500 = combined[500..999] = batch[50..549].
	if got := u.logEntries[0].ClientIP; got != "batch-50" {
		t.Errorf("logEntries[0].ClientIP = %q, want %q (last 500 win)", got, "batch-50")
	}
	if got := u.logEntries[499].ClientIP; got != "batch-549" {
		t.Errorf("logEntries[499].ClientIP = %q, want %q (last kept entry)", got, "batch-549")
	}

	// Stats stay all-time: ALL 550 batch entries contribute (ring-trimmed
	// entries still count, mirroring the prior single-entry handler which
	// called Update after the trim). The pre-state ring seed did not touch
	// stats, so TopIPs reflects exactly the 550 batch IPs.
	st := u.statsTracker
	top := st.TopIPs(1000)
	if len(top) != 550 {
		t.Fatalf("TopIPs len = %d, want 550 (all-time stats include ring-trimmed batch entries)", len(top))
	}
	names := make(map[string]bool, len(top))
	for _, e := range top {
		names[e.Name] = true
	}
	// batch-0 and batch-49 were trimmed out of the ring yet MUST remain in stats.
	if !names["batch-0"] {
		t.Errorf("stats missing batch-0 (all-time stats must keep ring-trimmed entries)")
	}
	if !names["batch-49"] {
		t.Errorf("stats missing batch-49 (all-time stats must keep ring-trimmed entries)")
	}
	if !names["batch-549"] {
		t.Errorf("stats missing batch-549 (kept entry must be in stats)")
	}
}

// TestLogBatchUpdateRecomputesRankingsOnce asserts the cached topIPs after a
// batch equal applying exactly those entries — the behavioral proxy for a
// single sort run per batch (R2: rankings recomputed once per batch).
func TestLogBatchUpdateRecomputesRankingsOnce(t *testing.T) {
	m := minimalModel()
	// 5 entries, 2 distinct IPs: ipA 3x (300 bytes), ipB 2x (200 bytes).
	entries := []parser.LogEntry{
		{ClientIP: "ipA", Bytes: 100, Method: "GET", URL: "http://example.com/a"},
		{ClientIP: "ipA", Bytes: 100, Method: "GET", URL: "http://example.com/b"},
		{ClientIP: "ipA", Bytes: 100, Method: "GET", URL: "http://example.com/c"},
		{ClientIP: "ipB", Bytes: 100, Method: "GET", URL: "http://example.com/d"},
		{ClientIP: "ipB", Bytes: 100, Method: "GET", URL: "http://example.com/e"},
	}

	res, _ := m.Update(LogBatchMsg{Entries: entries})
	u := res.(Model)

	if len(u.topIPs) != 2 {
		t.Fatalf("topIPs len = %d, want 2 (2 distinct IPs)", len(u.topIPs))
	}
	// Sorted by bytes desc: ipA (300, 3) then ipB (200, 2). No tie.
	if u.topIPs[0].Name != "ipA" || u.topIPs[0].Bytes != 300 || u.topIPs[0].Count != 3 {
		t.Errorf("topIPs[0] = %+v, want {ipA 300 3}", u.topIPs[0])
	}
	if u.topIPs[1].Name != "ipB" || u.topIPs[1].Bytes != 200 || u.topIPs[1].Count != 2 {
		t.Errorf("topIPs[1] = %+v, want {ipB 200 2}", u.topIPs[1])
	}
}

// --- R4: auto-scroll correctness preserved (updateViewportContent retained) ---

// TestLogBatchUpdateKeepsNewestVisibleDuringFilling asserts that while the
// ring is filling, a focused log panel auto-scrolls so the newest batch entry
// is visible. This pins the load-bearing once-per-batch updateViewportContent
// call (retained per spec decision #4 / discovery #220): bubbles SetContent
// only auto-bottoms on shrink, so GotoBottom must run on the post-batch line
// count, not a stale frame (R4: newest line visible during filling).
func TestLogBatchUpdateKeepsNewestVisibleDuringFilling(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2 // focus logs panel so GotoBottom fires
	// Size the fixture viewport exactly like the render path at
	// minimalModel's 100x30: rowH = 13, so LogViewportHeight(13, false) = 9.
	// This mirrors the synced persisted height the update path maintains
	// (the previous 10-row fixture encoded the update/render mismatch).
	m.logViewport = viewport.New(viewport.WithWidth(10), viewport.WithHeight(panels.LogViewportHeight(13, false)))

	// Pre-fill the ring to 100 and land the viewport at the bottom via the
	// real batch handler (updateViewportContent + GotoBottom once).
	res, _ := m.Update(LogBatchMsg{Entries: makeBatch(100, "seed")})
	m = res.(Model)

	// A 50-entry batch arrives; mark the newest entry with a render-visible
	// URL host so we can assert it ends up on-screen.
	batch := makeBatch(50, "batch")
	batch[len(batch)-1].URL = "http://ZZZNEWEST"

	res, _ = m.Update(LogBatchMsg{Entries: batch})
	u := res.(Model)

	view := u.View().Content
	if !strings.Contains(view, "ZZZNEWEST") {
		t.Errorf("newest batch entry not visible after auto-follow (updateViewportContent+GotoBottom); YOffset=%d", u.logViewport.YOffset())
	}
}

// TestLogBatchFillViewportShowsNewestNoOffByOne asserts a batch whose length
// equals the viewport height keeps the newest entry visible with no off-by-one
// (R4: batch that exactly fills viewport).
func TestLogBatchFillViewportShowsNewestNoOffByOne(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2
	// The fixture viewport is sized exactly like the render path at
	// minimalModel's 100x30 (rowH = 13 -> 9 rows), matching the synced
	// persisted height the update path now maintains. The previous 10-row
	// fixture encoded the update/render height mismatch and only passed
	// thanks to the content's trailing empty line.
	viewportHeight := panels.LogViewportHeight(13, false)
	m.logViewport = viewport.New(viewport.WithWidth(10), viewport.WithHeight(viewportHeight))

	batch := makeBatch(viewportHeight, "fill")
	batch[len(batch)-1].URL = "http://FILLLAST"

	res, _ := m.Update(LogBatchMsg{Entries: batch})
	u := res.(Model)

	view := u.View().Content
	if !strings.Contains(view, "FILLLAST") {
		t.Errorf("newest entry not visible when batch fills viewport (off-by-one?); YOffset=%d", u.logViewport.YOffset())
	}
}
