package app

import (
	"reflect"
	"testing"

	"github.com/rodrigonza92/LazySquid/internal/parser"
)

// filterTestEntries returns a fixed 3-entry fixture for filter tests.
//
//	[0] 192.168.1.10 GET     http://example.com/page          TCP_MISS   200
//	[1] 192.168.1.20 CONNECT https://blocked.example.org:443  TCP_DENIED 407
//	[2] 10.0.0.5     POST    http://api.example.com/upload    TCP_HIT    200
func filterTestEntries() []parser.LogEntry {
	return []parser.LogEntry{
		{ClientIP: "192.168.1.10", Method: "GET", URL: "http://example.com/page", Code: "TCP_MISS", Status: 200},
		{ClientIP: "192.168.1.20", Method: "CONNECT", URL: "https://blocked.example.org:443", Code: "TCP_DENIED", Status: 407},
		{ClientIP: "10.0.0.5", Method: "POST", URL: "http://api.example.com/upload", Code: "TCP_HIT", Status: 200},
	}
}

func TestFilterEntries(t *testing.T) {
	entries := filterTestEntries()
	tests := []struct {
		name    string
		query   string
		wantIPs []string
	}{
		{"single term matches URL substring", "upload", []string{"10.0.0.5"}},
		{"single term matches client IP", "192.168.1.20", []string{"192.168.1.20"}},
		{"single term matches method case-insensitively", "connect", []string{"192.168.1.20"}},
		{"single term matches code", "tcp_hit", []string{"10.0.0.5"}},
		{"single term matches numeric status", "407", []string{"192.168.1.20"}},
		{"AND semantics: all tokens must match", "POST upload", []string{"10.0.0.5"}},
		{"AND semantics: one failing token rejects everything", "POST nomatch", nil},
		{"AND semantics: tokens on different entries do not combine", "GET POST", nil},
		{"ip: prefix matches ClientIP only", "ip:192.168.1.10", []string{"192.168.1.10"}},
		{"ip: prefix ignores URL content", "ip:example", nil},
		{"met: prefix matches Method only", "met:connect", []string{"192.168.1.20"}},
		{"met: prefix ignores URL content", "met:example", nil},
		{"dom: prefix matches full URL (domain embedded)", "dom:blocked.example", []string{"192.168.1.20"}},
		{"dom: prefix matches URL path", "dom:/upload", []string{"10.0.0.5"}},
		{"dom: prefix ignores ClientIP", "dom:192.168", nil},
		{"cod: prefix matches Code only", "cod:TCP_DENIED", []string{"192.168.1.20"}},
		{"cod: prefix does not match numeric status", "cod:407", nil},
		{"st: prefix matches numeric status", "st:407", []string{"192.168.1.20"}},
		{"st: prefix matches multiple entries", "st:200", []string{"192.168.1.10", "10.0.0.5"}},
		{"st: prefix uses substring semantics", "st:40", []string{"192.168.1.20"}},
		{"st: prefix does not match code string", "st:TCP", nil},
		{"case-insensitive value matching", "UPLOAD", []string{"10.0.0.5"}},
		{"case-insensitive value matching across fields", "TCP_DENIED", []string{"192.168.1.20"}},
		{"prefix IP: uppercase", "IP:192.168.1.10", []string{"192.168.1.10"}},
		{"prefix MET: uppercase", "MET:POST", []string{"10.0.0.5"}},
		{"prefix DOM: uppercase", "DOM:blocked.example", []string{"192.168.1.20"}},
		{"prefix COD: uppercase", "COD:TCP_MISS", []string{"192.168.1.10"}},
		{"prefix ST: uppercase", "ST:407", []string{"192.168.1.20"}},
		{"mixed prefixed tokens AND together", "ip:10.0.0.5 dom:upload", []string{"10.0.0.5"}},
		{"mixed prefixed tokens AND reject", "ip:10.0.0.5 dom:page", nil},
		{"no match returns empty", "zzzznotfound", nil},
		{"extra whitespace between tokens is collapsed", "  POST   upload  ", []string{"10.0.0.5"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := filterEntries(entries, tt.query)
			gotIPs := make([]string, len(got))
			for i, e := range got {
				gotIPs[i] = e.ClientIP
			}
			if len(gotIPs) != len(tt.wantIPs) {
				t.Errorf("filterEntries(query=%q) = %v, want %v", tt.query, gotIPs, tt.wantIPs)
				return
			}
			for i := range gotIPs {
				if gotIPs[i] != tt.wantIPs[i] {
					t.Errorf("filterEntries(query=%q) = %v, want %v", tt.query, gotIPs, tt.wantIPs)
					break
				}
			}
		})
	}
}

// TestFilterEntriesEmptyQueryReturnsSameSlice asserts the empty and
// whitespace-only queries return the input slice unchanged (same backing
// array), so callers avoid a copy when no filtering is needed.
func TestFilterEntriesEmptyQueryReturnsSameSlice(t *testing.T) {
	entries := filterTestEntries()

	for _, query := range []string{"", "   ", " \t "} {
		got := filterEntries(entries, query)
		if len(got) != len(entries) {
			t.Errorf("filterEntries(query=%q) len = %d, want %d", query, len(got), len(entries))
			continue
		}
		if &got[0] != &entries[0] {
			t.Errorf("filterEntries(query=%q) should return the same slice, got a copy", query)
		}
	}
}

// TestFilterEntriesPreservesOrder asserts matching entries keep their
// original relative order.
func TestFilterEntriesPreservesOrder(t *testing.T) {
	entries := filterTestEntries()
	got := filterEntries(entries, "st:200")
	want := []string{"192.168.1.10", "10.0.0.5"}
	gotIPs := make([]string, len(got))
	for i, e := range got {
		gotIPs[i] = e.ClientIP
	}
	if !reflect.DeepEqual(gotIPs, want) {
		t.Errorf("order not preserved: got %v, want %v", gotIPs, want)
	}
}

// TestVisibleLogEntriesNoFilterReturnsAll asserts that with an empty filter
// the full ring buffer is returned as the same slice (no copy).
func TestVisibleLogEntriesNoFilterReturnsAll(t *testing.T) {
	m := minimalModel()
	m.logEntries = filterTestEntries()

	got := m.visibleLogEntries()

	if len(got) != len(m.logEntries) {
		t.Fatalf("visibleLogEntries() len = %d, want %d", len(got), len(m.logEntries))
	}
	if &got[0] != &m.logEntries[0] {
		t.Errorf("visibleLogEntries() should return the same slice when logFilter is empty")
	}
}

// TestVisibleLogEntriesAppliesFilter asserts an active filter narrows the
// visible entries through filterEntries.
func TestVisibleLogEntriesAppliesFilter(t *testing.T) {
	m := minimalModel()
	m.logEntries = filterTestEntries()
	m.logFilter = "ip:192.168.1.10"

	got := m.visibleLogEntries()

	if len(got) != 1 {
		t.Fatalf("visibleLogEntries() len = %d, want 1", len(got))
	}
	if got[0].ClientIP != "192.168.1.10" {
		t.Errorf("visibleLogEntries()[0].ClientIP = %q, want %q", got[0].ClientIP, "192.168.1.10")
	}
}

// TestVisibleLogEntriesWhitespaceFilterReturnsAll asserts a whitespace-only
// filter behaves like no filter (filterEntries treats it as empty).
func TestVisibleLogEntriesWhitespaceFilterReturnsAll(t *testing.T) {
	m := minimalModel()
	m.logEntries = filterTestEntries()
	m.logFilter = "   "

	got := m.visibleLogEntries()

	if len(got) != len(m.logEntries) {
		t.Errorf("visibleLogEntries() len = %d, want %d (whitespace filter is a no-op)", len(got), len(m.logEntries))
	}
}
