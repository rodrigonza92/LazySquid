package parser

import (
	"testing"
	"time"
)

func TestParseLine_Tunnel(t *testing.T) {
	raw := "1784894216.959     94 192.168.0.101 TCP_TUNNEL/200 3321 CONNECT cf-assets.www.cloudflare.com:443 - HIER_DIRECT/104.16.123.96 -"
	entry, err := ParseLine(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Timestamp: 1784894216.959 → 2026-07-24 11:56:56 UTC
	// Use a 1ms tolerance due to float64 precision when parsing the epoch.
	expected := time.Date(2026, 7, 24, 11, 56, 56, 959000000, time.UTC)
	diff := entry.Timestamp.Sub(expected)
	if diff < -time.Millisecond || diff > time.Millisecond {
		t.Errorf("Timestamp = %v (diff from expected: %v), want ~%v", entry.Timestamp, diff, expected)
	}

	if entry.Elapsed != 94 {
		t.Errorf("Elapsed = %d, want 94", entry.Elapsed)
	}
	if entry.ClientIP != "192.168.0.101" {
		t.Errorf("ClientIP = %q, want %q", entry.ClientIP, "192.168.0.101")
	}
	if entry.Code != "TCP_TUNNEL" {
		t.Errorf("Code = %q, want %q", entry.Code, "TCP_TUNNEL")
	}
	if entry.Status != 200 {
		t.Errorf("Status = %d, want 200", entry.Status)
	}
	if entry.Bytes != 3321 {
		t.Errorf("Bytes = %d, want 3321", entry.Bytes)
	}
	if entry.Method != "CONNECT" {
		t.Errorf("Method = %q, want %q", entry.Method, "CONNECT")
	}
	if entry.URL != "cf-assets.www.cloudflare.com:443" {
		t.Errorf("URL = %q, want %q", entry.URL, "cf-assets.www.cloudflare.com:443")
	}
	if entry.PeerStatus != "HIER_DIRECT" {
		t.Errorf("PeerStatus = %q, want %q", entry.PeerStatus, "HIER_DIRECT")
	}
	if entry.PeerHost != "104.16.123.96" {
		t.Errorf("PeerHost = %q, want %q", entry.PeerHost, "104.16.123.96")
	}
	if entry.RequestMime != "" {
		t.Errorf("RequestMime = %q, want empty", entry.RequestMime)
	}
	if entry.Raw != raw {
		t.Errorf("Raw = %q, want the original line", entry.Raw)
	}
}

func TestParseLine_NONE_NONE_Error(t *testing.T) {
	raw := "1784894216.964      0 192.168.0.101 NONE_NONE/000 0 - error:transaction-end-before-headers - HIER_NONE/- -"
	entry, err := ParseLine(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if entry.Code != "NONE_NONE" {
		t.Errorf("Code = %q, want %q", entry.Code, "NONE_NONE")
	}
	if entry.Status != 0 {
		t.Errorf("Status = %d, want 0", entry.Status)
	}
	if entry.Elapsed != 0 {
		t.Errorf("Elapsed = %d, want 0", entry.Elapsed)
	}
	if entry.Bytes != 0 {
		t.Errorf("Bytes = %d, want 0", entry.Bytes)
	}
	// Method is "-" → should be empty.
	if entry.Method != "" {
		t.Errorf("Method = %q, want empty (was '-')", entry.Method)
	}
	// URL is the error string.
	if entry.URL != "error:transaction-end-before-headers" {
		t.Errorf("URL = %q, want %q", entry.URL, "error:transaction-end-before-headers")
	}
	if entry.PeerStatus != "HIER_NONE" {
		t.Errorf("PeerStatus = %q, want %q", entry.PeerStatus, "HIER_NONE")
	}
	if entry.PeerHost != "-" {
		t.Errorf("PeerHost = %q, want '-'", entry.PeerHost)
	}
}

func TestParseLine_IPv6_PeerHost(t *testing.T) {
	raw := "1784894218.717     61 192.168.0.101 NONE_NONE/503 0 CONNECT ipv6-check.radar.cloudflare.com:443 - HIER_DIRECT/2606:4700::6812:1f4e -"
	entry, err := ParseLine(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if entry.Code != "NONE_NONE" {
		t.Errorf("Code = %q, want %q", entry.Code, "NONE_NONE")
	}
	if entry.Status != 503 {
		t.Errorf("Status = %d, want 503", entry.Status)
	}
	if entry.Method != "CONNECT" {
		t.Errorf("Method = %q, want %q", entry.Method, "CONNECT")
	}
	if entry.URL != "ipv6-check.radar.cloudflare.com:443" {
		t.Errorf("URL = %q, want %q", entry.URL, "ipv6-check.radar.cloudflare.com:443")
	}
	if entry.PeerStatus != "HIER_DIRECT" {
		t.Errorf("PeerStatus = %q, want %q", entry.PeerStatus, "HIER_DIRECT")
	}
	// The IPv6 address should be intact (not split on colons).
	if entry.PeerHost != "2606:4700::6812:1f4e" {
		t.Errorf("PeerHost = %q, want %q", entry.PeerHost, "2606:4700::6812:1f4e")
	}
}

func TestParseLine_DashMethodAndURL(t *testing.T) {
	raw := "1784894217.123    100 10.0.0.1 TCP_MISS/404 1234 - - - HIER_DIRECT/1.2.3.4 -"
	entry, err := ParseLine(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if entry.Method != "" {
		t.Errorf("Method = %q, want empty", entry.Method)
	}
	if entry.URL != "" {
		t.Errorf("URL = %q, want empty", entry.URL)
	}
	if entry.Code != "TCP_MISS" {
		t.Errorf("Code = %q, want %q", entry.Code, "TCP_MISS")
	}
	if entry.Status != 404 {
		t.Errorf("Status = %d, want 404", entry.Status)
	}
}

func TestParseLine_TooFewFields(t *testing.T) {
	_, err := ParseLine("too few fields")
	if err == nil {
		t.Fatal("expected error for too few fields")
	}
}

func TestParseLine_InvalidTimestamp(t *testing.T) {
	_, err := ParseLine("notanumber 0 1.2.3.4 TCP_HIT/200 0 GET http://example.com - HIER_DIRECT/- -")
	if err == nil {
		t.Fatal("expected error for invalid timestamp")
	}
}

func TestParseLine_InvalidElapsed(t *testing.T) {
	_, err := ParseLine("1000.0 notanumber 1.2.3.4 TCP_HIT/200 0 GET http://example.com - HIER_DIRECT/- -")
	if err == nil {
		t.Fatal("expected error for invalid elapsed")
	}
}
