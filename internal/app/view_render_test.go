package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/rodrigonza92/LazySquid/internal/parser"
	"github.com/rodrigonza92/LazySquid/internal/squid"
	"github.com/rodrigonza92/LazySquid/internal/stats"
)

// sampleModelForRender builds a Model with metrics + logs + blocked + topIPs
// populated so the panels render non-empty content.
func sampleModelForRender(w, h int) Model {
	m := Model{
		ready:           true,
		width:           w,
		height:          h,
		serverName:      "localhost",
		showingSelector: false,
		modalState:      ModalIdle,
		statsTracker:    stats.New(),
		aclManager:      squid.NewACLManager("/tmp/test-blocked-ip.acl"),
		activePanel:     0,
		tailerStatus:    TailerOnline,
	}
	m.squidMetrics.status = "Running"
	m.squidMetrics.pid = 1234
	m.squidMetrics.cpuPercent = 5.5
	m.squidMetrics.ramMB = 256
	m.squidMetrics.hitRatio = 42.0
	m.squidMetrics.reqPerSec = 7.3
	m.squidMetrics.cpuAvailable = true
	m.squidMetrics.ramAvailable = true
	m.squidMetrics.hitRatioAvailable = true
	m.squidMetrics.reqPerSecAvailable = true
	m.blockedIPs = []squid.BlockedIP{
		{IP: "10.0.0.1", BlockType: squid.BlockPermanent},
		{IP: "10.0.0.2", BlockType: squid.BlockPermanent},
	}
	m.topIPs = []stats.TrafficEntry{
		{Name: "10.0.0.1", Bytes: 5000, Count: 10},
	}
	m.logEntries = make([]parser.LogEntry, 0, 8)
	return m
}

// renderWith drives a Model through Update(WindowSizeMsg) and returns the
// rendered View plus its measured dimensions — exactly as the real program.
func renderWith(t *testing.T, w, h int) (m Model, out string, lines []string) {
	t.Helper()
	m = sampleModelForRender(w, h)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m = updated.(Model)
	out = m.View().Content
	lines = strings.Split(out, "\n")
	return
}

// sampleModelFullRankings builds a Model whose rankings panel carries 10
// long-name entries in both tabs — the worst case for the panel slot. This
// helper is separate from sampleModelForRender (which feeds only 1 short
// entry and is shared by other tests).
func sampleModelFullRankings(w, h int) Model {
	m := Model{
		ready:           true,
		width:           w,
		height:          h,
		serverName:      "localhost",
		showingSelector: false,
		modalState:      ModalIdle,
		statsTracker:    stats.New(),
		aclManager:      squid.NewACLManager("/tmp/test-blocked-ip.acl"),
		activePanel:     0,
		tailerStatus:    TailerOnline,
	}
	m.squidMetrics.status = "Running"
	m.squidMetrics.pid = 1234
	m.squidMetrics.cpuPercent = 5.5
	m.squidMetrics.ramMB = 256
	m.squidMetrics.hitRatio = 42.0
	m.squidMetrics.reqPerSec = 7.3
	m.squidMetrics.cpuAvailable = true
	m.squidMetrics.ramAvailable = true
	m.squidMetrics.hitRatioAvailable = true
	m.squidMetrics.reqPerSecAvailable = true
	m.blockedIPs = []squid.BlockedIP{
		{IP: "10.0.0.1", BlockType: squid.BlockPermanent},
		{IP: "10.0.0.2", BlockType: squid.BlockPermanent},
	}

	longName := strings.Repeat("abcdefghij", 6) // 60 runes
	m.topIPs = make([]stats.TrafficEntry, 10)
	m.topDomains = make([]stats.TrafficEntry, 10)
	for i := 0; i < 10; i++ {
		name := fmt.Sprintf("host%d.example.com", i)
		if i == 0 {
			name = longName
		}
		m.topIPs[i] = stats.TrafficEntry{Name: name, Bytes: int64(5000 + i*100), Count: int64(10 + i)}
		m.topDomains[i] = stats.TrafficEntry{Name: name, Bytes: int64(5000 + i*100), Count: int64(10 + i)}
	}
	m.logEntries = make([]parser.LogEntry, 0, 8)
	return m
}

// TestRenderLayoutFitsTerminalWithFullRankings asserts the complete View()
// output fits the terminal even when the rankings panel is at its worst:
// 10 long-name entries in both tabs. Before the B11 fix the rankings box
// GROWED past its grid slot (content is never clipped by lipgloss), pushing
// the 2x2 grid + footer past the terminal height at 80x24.
func TestRenderLayoutFitsTerminalWithFullRankings(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h int
	}{
		{"min_80x24", 80, 24},
		{"typical_120x40", 120, 40},
		{"large_200x50", 200, 50},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := sampleModelFullRankings(tc.w, tc.h)
			updated, _ := m.Update(tea.WindowSizeMsg{Width: tc.w, Height: tc.h})
			m = updated.(Model)
			out := m.View().Content

			rW := lipgloss.Width(out)
			rH := lipgloss.Height(out)
			if rW > tc.w {
				t.Errorf("rendered width %d exceeds terminal width %d (horizontal overflow)", rW, tc.w)
			}
			if rH > tc.h {
				t.Errorf("rendered height %d exceeds terminal height %d (vertical overflow scrolls/clips)", rH, tc.h)
			}
			if !strings.Contains(out, "Rankings") {
				t.Errorf("Rankings title missing from View() output")
			}
			if !strings.Contains(out, "Top Domains") {
				t.Errorf("Top Domains tab missing from View() output")
			}
		})
	}
}

// TestRenderLayoutFitsTerminal asserts the rendered View() output dimensions
// never exceed the terminal. Lipgloss .Width(n)/.Height(n) set the INNER
// content area; rounded borders add 2 rows and 2 cols ON TOP of that. If the
// panel renderers pass the per-row budget straight to .Height(), each bordered
// box becomes budget+2 tall/wide, so the 2x2 grid overflows the terminal by
// three rows and three cols. Bubbletea then scrolls the alt-screen, clipping
// the top-left edges — the user-visible symptom of "top panels cut off".
func TestRenderLayoutFitsTerminal(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h int
	}{
		{"min_80x24", 80, 24},
		{"odd_120x24", 120, 24},
		{"even_120x25", 120, 25},
		{"typical_120x40", 120, 40},
		{"large_200x50", 200, 50},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, out, _ := renderWith(t, tc.w, tc.h)

			// Hard contract: rendered output MUST fit within the terminal.
			// Overflow forces the terminal to scroll/clip — the top-left
			// panel borders and titles scroll out of view.
			rW := lipgloss.Width(out)
			rH := lipgloss.Height(out)
			if rW > tc.w {
				t.Errorf("rendered width %d exceeds terminal width %d (horizontal overflow clips right edge)", rW, tc.w)
			}
			if rH > tc.h {
				t.Errorf("rendered height %d exceeds terminal height %d (vertical overflow scrolls/clip the top)", rH, tc.h)
			}

			// All Metrics content rows must be visible on a line of their own.
			for _, want := range []string{
				"Server:", "Status:", "CPU:", "RAM:",
				"Hit Ratio:", "Req/s:", "Log Status:", "Online ✓",
			} {
				if !strings.Contains(out, want) {
					t.Errorf("Metrics content %q missing from View() output", want)
				}
			}
			// Logs panel title must be visible.
			if !strings.Contains(out, "Logs") {
				t.Errorf("Logs panel title 'Logs' missing from View() output")
			}
			// Footer must be visible at the bottom.
			if !strings.Contains(out, "[b] Block") {
				t.Errorf("footer missing from View() output — likely scrolled off the bottom")
			}
			_ = m
		})
	}
}

// TestServerSelectorIsCentered asserts the startup server selector is placed
// in the center of the terminal rather than pinned to the top-left corner.
func TestServerSelectorIsCentered(t *testing.T) {
	m := minimalModel()
	m.showingSelector = true
	m.selectorCursor = 0

	out := m.View().Content
	lines := strings.Split(out, "\n")
	if len(lines) != m.height {
		t.Fatalf("selector view has %d lines, want %d", len(lines), m.height)
	}

	topRow := -1
	leftPad := -1
	for i, line := range lines {
		if idx := strings.Index(line, "╭"); idx >= 0 {
			topRow = i
			leftPad = lipgloss.Width(line[:idx])
			break
		}
	}
	if topRow < 0 {
		t.Fatal("selector border not found in View() output")
	}
	if topRow == 0 {
		t.Errorf("selector starts at row 0; want vertically centered")
	}
	if leftPad <= 0 {
		t.Errorf("selector starts at column %d; want horizontally centered", leftPad)
	}
	if !strings.Contains(out, "Select Server") {
		t.Errorf("selector title missing from View() output")
	}
}
