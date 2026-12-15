package panels

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/rodrigonza92/LazySquid/internal/stats"
)

// ansiRe strips lipgloss SGR escape sequences so per-line width checks can
// measure visible content. Lipgloss emits only SGR sequences (colors, bold,
// italic, reset), all of the form ESC [ digits ; ... m.
var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// stripANSI removes lipgloss style escapes from rendered output.
func stripANSI(s string) string {
	return ansiRe.ReplaceAllString(s, "")
}

// isBorderLine reports whether a rendered line is part of the lipgloss
// rounded border (corners or horizontal rule) rather than content.
func isBorderLine(s string) bool {
	return strings.Contains(s, "─") || strings.ContainsAny(s, "╭╮╰╯")
}

// hasRank reports whether the rendered output contains a list row starting
// with the given rank token (e.g. " 5."). Rank tokens are matched at the
// start of each content line only — a plain substring match would false-
// positive on bytes strings like "5.0 KB".
func hasRank(s string, rank int) bool {
	want := fmt.Sprintf("%2d.", rank)
	for _, ln := range strings.Split(stripANSI(s), "\n") {
		if isBorderLine(ln) {
			continue
		}
		inner := strings.TrimPrefix(strings.TrimSuffix(ln, "│"), "│")
		if strings.HasPrefix(inner, want) {
			return true
		}
	}
	return false
}

// longEntries builds 10 rankings entries where the first entry carries a
// 60-rune domain name — the worst case for the panel's name column.
func longEntries(n int) []stats.TrafficEntry {
	entries := make([]stats.TrafficEntry, n)
	for i := range entries {
		name := fmt.Sprintf("host%d.example.com", i)
		if i == 0 {
			name = strings.Repeat("abcdefghij", 6) // 60 runes
		}
		entries[i] = stats.TrafficEntry{
			Name:  name,
			Bytes: int64(5000 + i*100),
			Count: int64(10 + i),
		}
	}
	return entries
}

func TestRenderRankingsBoxFitsSlot(t *testing.T) {
	entries := longEntries(10)
	for _, tc := range []struct {
		name string
		w, h int
	}{
		{"min_80x24_slot_39x10", 39, 10},
		{"at_120x40_slot_59x18", 59, 18},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := RenderRankings(false, 0, entries, nil, tc.w, tc.h)
			if got := lipgloss.Height(out); got != tc.h {
				t.Errorf("lipgloss.Height(out) = %d, want %d (box must fit its slot exactly)", got, tc.h)
			}
			if got := lipgloss.Width(out); got != tc.w {
				t.Errorf("lipgloss.Width(out) = %d, want %d (box must fit its slot exactly)", got, tc.w)
			}
		})
	}
}

func TestRenderRankingsTruncatesLongNames(t *testing.T) {
	entries := longEntries(10)
	out := RenderRankings(false, 0, entries, nil, 39, 10)
	stripped := stripANSI(out)

	// The 60-rune name must never appear in full — the panel truncates it.
	full := strings.Repeat("abcdefghij", 6)
	if strings.Contains(stripped, full) {
		t.Errorf("full 60-rune name %q leaked into output; expected truncation", full)
	}
	if !strings.Contains(stripped, "…") {
		t.Errorf("output missing ellipsis '…' — long names must be truncated with one")
	}

	// innerW at slot 39x10 is 37. No CONTENT line may exceed it; border
	// lines are exactly the box width (39) and are excluded, and the two
	// "│" border cells framing each content line are stripped.
	for _, ln := range strings.Split(stripped, "\n") {
		if isBorderLine(ln) {
			continue
		}
		inner := strings.TrimPrefix(strings.TrimSuffix(ln, "│"), "│")
		if w := len([]rune(inner)); w > 37 {
			t.Errorf("content line width %d exceeds inner width 37: %q", w, ln)
		}
	}
}

func TestRenderRankingsCapsRowsByHeight(t *testing.T) {
	entries := longEntries(10)

	out := RenderRankings(false, 0, entries, nil, 39, 10)
	for rank := 1; rank <= 4; rank++ {
		if !hasRank(out, rank) {
			t.Errorf("rank %d missing at 39x10 (rows must be capped to fit the box)", rank)
		}
	}
	if hasRank(out, 5) {
		t.Errorf("rank 5 rendered at 39x10 — only the rows that fit may be shown")
	}

	outBig := RenderRankings(false, 0, entries, nil, 59, 18)
	for rank := 1; rank <= 10; rank++ {
		if !hasRank(outBig, rank) {
			t.Errorf("rank %d missing at 59x18 (full list must be visible)", rank)
		}
	}
}

func TestRenderRankingsEmptyState(t *testing.T) {
	out := RenderRankings(false, 0, nil, nil, 39, 10)
	if !strings.Contains(stripANSI(out), "No data yet") {
		t.Errorf("empty state must render 'No data yet'")
	}
	if got := lipgloss.Height(out); got != 10 {
		t.Errorf("empty box Height = %d, want 10", got)
	}
	if got := lipgloss.Width(out); got != 39 {
		t.Errorf("empty box Width = %d, want 39", got)
	}
}
