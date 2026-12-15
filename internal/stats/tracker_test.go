package stats

import (
	"testing"

	"github.com/rodrigonza92/LazySquid/internal/parser"
)

func TestIPTrackingAccumulatesCorrectly(t *testing.T) {
	st := New()

	st.Update(parser.LogEntry{ClientIP: "192.168.1.15", Bytes: 3321, Method: "GET", URL: "http://example.com/page"})
	st.Update(parser.LogEntry{ClientIP: "192.168.1.15", Bytes: 1500, Method: "GET", URL: "http://example.com/other"})
	st.Update(parser.LogEntry{ClientIP: "10.0.0.1", Bytes: 500, Method: "GET", URL: "http://other.com/page"})

	top := st.TopIPs(10)
	if len(top) != 2 {
		t.Fatalf("TopIPs returned %d entries, want 2", len(top))
	}

	// 192.168.1.15: 3321+1500 = 4821 bytes, 2 req
	if top[0].Name != "192.168.1.15" {
		t.Errorf("TopIPs[0].Name = %q, want %q", top[0].Name, "192.168.1.15")
	}
	if top[0].Bytes != 4821 {
		t.Errorf("TopIPs[0].Bytes = %d, want 4821", top[0].Bytes)
	}
	if top[0].Count != 2 {
		t.Errorf("TopIPs[0].Count = %d, want 2", top[0].Count)
	}

	// 10.0.0.1: 500 bytes, 1 req
	if top[1].Name != "10.0.0.1" {
		t.Errorf("TopIPs[1].Name = %q, want %q", top[1].Name, "10.0.0.1")
	}
	if top[1].Bytes != 500 {
		t.Errorf("TopIPs[1].Bytes = %d, want 500", top[1].Bytes)
	}
	if top[1].Count != 1 {
		t.Errorf("TopIPs[1].Count = %d, want 1", top[1].Count)
	}
}

func TestDomainExtractionFromCONNECT(t *testing.T) {
	st := New()

	st.Update(parser.LogEntry{
		ClientIP: "192.168.1.1",
		Bytes:    1000,
		Method:   "CONNECT",
		URL:      "cf-assets.cloudflare.com:443",
	})

	top := st.TopDomains(10)
	if len(top) != 1 {
		t.Fatalf("TopDomains returned %d entries, want 1", len(top))
	}
	if top[0].Name != "cf-assets.cloudflare.com" {
		t.Errorf("Domain = %q, want %q", top[0].Name, "cf-assets.cloudflare.com")
	}
}

func TestDomainExtractionFromGET(t *testing.T) {
	st := New()

	st.Update(parser.LogEntry{
		ClientIP: "192.168.1.1",
		Bytes:    2000,
		Method:   "GET",
		URL:      "http://example.com/page.html",
	})

	top := st.TopDomains(10)
	if len(top) != 1 {
		t.Fatalf("TopDomains returned %d entries, want 1", len(top))
	}
	if top[0].Name != "example.com" {
		t.Errorf("Domain = %q, want %q", top[0].Name, "example.com")
	}
}

func TestDomainTrackingSkipsDashURL(t *testing.T) {
	st := New()

	st.Update(parser.LogEntry{
		ClientIP: "192.168.1.1",
		Bytes:    500,
		Method:   "-",
		URL:      "-",
	})

	top := st.TopDomains(10)
	if len(top) != 0 {
		t.Errorf("TopDomains returned %d entries, want 0 (dash URL should be skipped)", len(top))
	}
}

func TestTopIPsReturnsTopNSorted(t *testing.T) {
	st := New()

	for i := 0; i < 15; i++ {
		ip := "10.0.0." + string(rune('0'+i))
		st.Update(parser.LogEntry{
			ClientIP: ip,
			Bytes:    int64(1000 - i*50),
			Method:   "GET",
			URL:      "http://example.com/page",
		})
	}

	top := st.TopIPs(10)
	if len(top) != 10 {
		t.Errorf("TopIPs returned %d entries, want 10", len(top))
	}

	// Verify descending order.
	for i := 1; i < len(top); i++ {
		if top[i].Bytes > top[i-1].Bytes {
			t.Errorf("Not sorted descending at index %d: %d > %d", i, top[i].Bytes, top[i-1].Bytes)
		}
	}

	// Also test with n larger than available entries.
	all := st.TopIPs(50)
	if len(all) != 15 {
		t.Errorf("TopIPs(50) returned %d entries, want 15", len(all))
	}
}

func TestResetClearsAllData(t *testing.T) {
	st := New()

	st.Update(parser.LogEntry{ClientIP: "192.168.1.1", Bytes: 1000, Method: "GET", URL: "http://example.com"})
	st.Update(parser.LogEntry{ClientIP: "10.0.0.1", Bytes: 500, Method: "CONNECT", URL: "other.com:443"})

	if len(st.TopIPs(10)) != 2 {
		t.Fatal("expected 2 IPs before reset")
	}
	if len(st.TopDomains(10)) != 2 {
		t.Fatal("expected 2 domains before reset")
	}

	st.Reset()

	if len(st.TopIPs(10)) != 0 {
		t.Errorf("expected 0 IPs after reset, got %d", len(st.TopIPs(10)))
	}
	if len(st.TopDomains(10)) != 0 {
		t.Errorf("expected 0 domains after reset, got %d", len(st.TopDomains(10)))
	}

	// Verify that new data accumulates after reset.
	st.Update(parser.LogEntry{ClientIP: "10.0.0.2", Bytes: 200, Method: "GET", URL: "http://new.com"})
	top := st.TopIPs(10)
	if len(top) != 1 {
		t.Errorf("expected 1 IP after post-reset update, got %d", len(top))
	}
	if top[0].Name != "10.0.0.2" {
		t.Errorf("post-reset IP = %q, want %q", top[0].Name, "10.0.0.2")
	}
}

func TestGetIPStatsReturnsCorrectData(t *testing.T) {
	st := New()

	// Insert entries for multiple IPs.
	st.Update(parser.LogEntry{ClientIP: "192.168.1.50", Bytes: 5000, Method: "GET", URL: "http://example.com/page"})
	st.Update(parser.LogEntry{ClientIP: "192.168.1.50", Bytes: 3000, Method: "CONNECT", URL: "cdn.net:443"})
	st.Update(parser.LogEntry{ClientIP: "192.168.1.50", Bytes: 2000, Method: "GET", URL: "http://example.com/other"})
	st.Update(parser.LogEntry{ClientIP: "10.0.0.1", Bytes: 9000, Method: "GET", URL: "http://other.com/page"})

	entries := []parser.LogEntry{
		{ClientIP: "192.168.1.50", Bytes: 5000, Method: "GET", URL: "http://example.com/page"},
		{ClientIP: "192.168.1.50", Bytes: 3000, Method: "CONNECT", URL: "cdn.net:443"},
		{ClientIP: "192.168.1.50", Bytes: 2000, Method: "GET", URL: "http://example.com/other"},
		{ClientIP: "10.0.0.1", Bytes: 9000, Method: "GET", URL: "http://other.com/page"},
	}

	stats := st.GetIPStats("192.168.1.50", entries)

	if stats.IP != "192.168.1.50" {
		t.Errorf("IP = %q, want %q", stats.IP, "192.168.1.50")
	}
	if stats.TotalBytes != 10000 {
		t.Errorf("TotalBytes = %d, want 10000", stats.TotalBytes)
	}
	if stats.TotalCount != 3 {
		t.Errorf("TotalCount = %d, want 3", stats.TotalCount)
	}
	if stats.RecentCount != 3 {
		t.Errorf("RecentCount = %d, want 3", stats.RecentCount)
	}

	// TopDomains should be sorted by bytes descending: example.com (7000), cdn.net (3000).
	if len(stats.TopDomains) != 2 {
		t.Fatalf("TopDomains = %d entries, want 2", len(stats.TopDomains))
	}
	if stats.TopDomains[0].Name != "example.com" {
		t.Errorf("TopDomains[0].Name = %q, want %q", stats.TopDomains[0].Name, "example.com")
	}
	if stats.TopDomains[0].Bytes != 7000 {
		t.Errorf("TopDomains[0].Bytes = %d, want 7000", stats.TopDomains[0].Bytes)
	}
	if stats.TopDomains[1].Name != "cdn.net" {
		t.Errorf("TopDomains[1].Name = %q, want %q", stats.TopDomains[1].Name, "cdn.net")
	}
	if stats.TopDomains[1].Bytes != 3000 {
		t.Errorf("TopDomains[1].Bytes = %d, want 3000", stats.TopDomains[1].Bytes)
	}
}

func TestGetIPStatsForUnknownIP(t *testing.T) {
	st := New()
	st.Update(parser.LogEntry{ClientIP: "10.0.0.1", Bytes: 1000, Method: "GET", URL: "http://example.com"})

	entries := []parser.LogEntry{
		{ClientIP: "10.0.0.1", Bytes: 1000, Method: "GET", URL: "http://example.com"},
	}

	stats := st.GetIPStats("192.168.1.99", entries)

	if stats.IP != "192.168.1.99" {
		t.Errorf("IP = %q, want %q", stats.IP, "192.168.1.99")
	}
	if stats.TotalBytes != 0 {
		t.Errorf("TotalBytes = %d, want 0", stats.TotalBytes)
	}
	if stats.TotalCount != 0 {
		t.Errorf("TotalCount = %d, want 0", stats.TotalCount)
	}
	if stats.RecentCount != 0 {
		t.Errorf("RecentCount = %d, want 0", stats.RecentCount)
	}
	if len(stats.TopDomains) != 0 {
		t.Errorf("TopDomains = %d entries, want 0", len(stats.TopDomains))
	}
}

func TestGetIPStatsDomainFiltering(t *testing.T) {
	st := New()

	// Same domain used by two different IPs.
	st.Update(parser.LogEntry{ClientIP: "10.0.0.1", Bytes: 2000, Method: "GET", URL: "http://shared.com/page"})
	st.Update(parser.LogEntry{ClientIP: "10.0.0.2", Bytes: 4000, Method: "GET", URL: "http://shared.com/other"})

	entries := []parser.LogEntry{
		{ClientIP: "10.0.0.1", Bytes: 2000, Method: "GET", URL: "http://shared.com/page"},
		{ClientIP: "10.0.0.2", Bytes: 4000, Method: "GET", URL: "http://shared.com/other"},
	}

	// IP 10.0.0.1 should only see shared.com with 2000 bytes — NOT the bytes from 10.0.0.2.
	stats1 := st.GetIPStats("10.0.0.1", entries)
	if len(stats1.TopDomains) != 1 {
		t.Fatalf("IP1 TopDomains = %d entries, want 1", len(stats1.TopDomains))
	}
	if stats1.TopDomains[0].Name != "shared.com" {
		t.Errorf("IP1 TopDomains[0].Name = %q, want %q", stats1.TopDomains[0].Name, "shared.com")
	}
	if stats1.TopDomains[0].Bytes != 2000 {
		t.Errorf("IP1 TopDomains[0].Bytes = %d, want 2000", stats1.TopDomains[0].Bytes)
	}

	// IP 10.0.0.2 should see shared.com with 4000 bytes.
	stats2 := st.GetIPStats("10.0.0.2", entries)
	if len(stats2.TopDomains) != 1 {
		t.Fatalf("IP2 TopDomains = %d entries, want 1", len(stats2.TopDomains))
	}
	if stats2.TopDomains[0].Bytes != 4000 {
		t.Errorf("IP2 TopDomains[0].Bytes = %d, want 4000", stats2.TopDomains[0].Bytes)
	}
}

func TestExtractDomainSkipsErrorMarkers(t *testing.T) {
	cases := []struct {
		name string
		url  string
	}{
		{"error transaction-end-before-headers", "error:transaction-end-before-headers"},
		{"method-less dot-less host:port", "localhost:8080"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := extractDomain(parser.LogEntry{Method: "", URL: tc.url})
			if got != "" {
				t.Errorf("extractDomain(%q) = %q, want empty (error-class line must not produce a domain)", tc.url, got)
			}
		})
	}
}

func TestExtractDomainPreservesBareHostsAndOddURLs(t *testing.T) {
	cases := []struct {
		name   string
		method string
		url    string
		want   string
	}{
		{"bare host", "", "example.com", "example.com"},
		{"scheme+host", "", "http://localhost", "localhost"},
		{"CONNECT host:port", "CONNECT", "cf-assets.cloudflare.com:443", "cf-assets.cloudflare.com"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := extractDomain(parser.LogEntry{Method: tc.method, URL: tc.url})
			if got != tc.want {
				t.Errorf("extractDomain(method=%q, url=%q) = %q, want %q", tc.method, tc.url, got, tc.want)
			}
		})
	}
}

func TestTopDomainsExcludesErrorDomain(t *testing.T) {
	st := New()

	st.Update(parser.LogEntry{ClientIP: "192.168.1.1", Bytes: 1024, Method: "", URL: "error:transaction-end-before-headers"})
	st.Update(parser.LogEntry{ClientIP: "192.168.1.1", Bytes: 2048, Method: "GET", URL: "http://example.com/page"})

	top := st.TopDomains(10)
	for _, e := range top {
		if e.Name == "error" {
			t.Errorf("TopDomains contains bogus %q entry derived from error-class URL", e.Name)
		}
	}
	if len(top) != 1 || top[0].Name != "example.com" {
		t.Errorf("TopDomains = %+v, want exactly one entry: example.com", top)
	}
}

func TestGetIPStatsExcludesErrorDomain(t *testing.T) {
	st := New()
	st.Update(parser.LogEntry{ClientIP: "10.0.0.1", Bytes: 1024, Method: "", URL: "error:request-body-timeout"})

	entries := []parser.LogEntry{
		{ClientIP: "10.0.0.1", Bytes: 1024, Method: "", URL: "error:request-body-timeout"},
		{ClientIP: "10.0.0.1", Bytes: 512, Method: "GET", URL: "http://good.com/page"},
	}

	stats := st.GetIPStats("10.0.0.1", entries)
	for _, d := range stats.TopDomains {
		if d.Name == "error" {
			t.Errorf("GetIPStats TopDomains contains bogus %q entry (IP-detail modal must share the guard)", d.Name)
		}
	}
	if len(stats.TopDomains) != 1 || stats.TopDomains[0].Name != "good.com" {
		t.Errorf("GetIPStats TopDomains = %+v, want exactly one entry: good.com", stats.TopDomains)
	}
}

func TestTopNDeterministicTieBreak(t *testing.T) {
	st := New()
	st.Update(parser.LogEntry{ClientIP: "10.0.0.1", Bytes: 1000, Method: "GET", URL: "http://zzz.com/page"})
	st.Update(parser.LogEntry{ClientIP: "10.0.0.2", Bytes: 1000, Method: "GET", URL: "http://aaa.com/page"})

	// Equal-byte domains: name ascending must win every single call, even
	// though map iteration order is randomized per call.
	for i := 0; i < 100; i++ {
		top := st.TopDomains(10)
		if len(top) != 2 {
			t.Fatalf("TopDomains returned %d entries, want 2", len(top))
		}
		if top[0].Name != "aaa.com" {
			t.Fatalf("call %d: TopDomains[0].Name = %q, want %q (byte tie must order by name asc)", i, top[0].Name, "aaa.com")
		}
		if top[1].Name != "zzz.com" {
			t.Fatalf("call %d: TopDomains[1].Name = %q, want %q", i, top[1].Name, "zzz.com")
		}
	}

	// Equal-byte IPs: stable across repeated calls too (name ascending).
	st.Reset()
	st.Update(parser.LogEntry{ClientIP: "10.0.0.2", Bytes: 500, Method: "GET", URL: "http://example.com"})
	st.Update(parser.LogEntry{ClientIP: "10.0.0.1", Bytes: 500, Method: "GET", URL: "http://example.com"})

	for i := 0; i < 100; i++ {
		top := st.TopIPs(10)
		if len(top) != 2 {
			t.Fatalf("TopIPs returned %d entries, want 2", len(top))
		}
		if top[0].Name != "10.0.0.1" {
			t.Fatalf("call %d: TopIPs[0].Name = %q, want %q (byte tie must order by name asc)", i, top[0].Name, "10.0.0.1")
		}
		if top[1].Name != "10.0.0.2" {
			t.Fatalf("call %d: TopIPs[1].Name = %q, want %q", i, top[1].Name, "10.0.0.2")
		}
	}
}

func TestTopNNoPanicOnNegativeN(t *testing.T) {
	st := New()
	st.Update(parser.LogEntry{ClientIP: "10.0.0.1", Bytes: 1000, Method: "GET", URL: "http://example.com/page"})

	if got := st.TopDomains(-1); len(got) != 0 {
		t.Errorf("TopDomains(-1) returned %d entries, want empty slice", len(got))
	}
	if got := st.TopIPs(-1); len(got) != 0 {
		t.Errorf("TopIPs(-1) returned %d entries, want empty slice", len(got))
	}
	// Zero n must also stay safe and empty.
	if got := st.TopIPs(0); len(got) != 0 {
		t.Errorf("TopIPs(0) returned %d entries, want empty slice", len(got))
	}
}

// assertTrafficEqual compares two []TrafficEntry by value, element-wise. Used
// to prove UpdateBatch is observationally equivalent to N×Update.
func assertTrafficEqual(t *testing.T, name string, got, want []TrafficEntry) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: len = %d, want %d\ngot=%v\nwant=%v", name, len(got), len(want), got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("%s[%d] = %+v, want %+v", name, i, got[i], want[i])
		}
	}
}

// TestUpdateBatchEquivalsRepeatedUpdates proves UpdateBatch processes a slice
// under a single write lock and is observationally equivalent to applying the
// same entries one-by-one via Update (R3: batch equals repeated single
// updates). The behavioral proxy — identical TopIPs/TopDomains — stands in for
// "lock taken once" since no mock is used (per design decision #4).
func TestUpdateBatchEquivalsRepeatedUpdates(t *testing.T) {
	entries := []parser.LogEntry{
		{ClientIP: "10.0.0.1", Bytes: 1000, Method: "GET", URL: "http://example.com/a"},
		{ClientIP: "10.0.0.2", Bytes: 500, Method: "GET", URL: "http://example.com/b"},
		{ClientIP: "10.0.0.1", Bytes: 800, Method: "CONNECT", URL: "cdn.net:443"},
		{ClientIP: "10.0.0.3", Bytes: 300, Method: "GET", URL: "http://other.com/page"},
		{ClientIP: "10.0.0.2", Bytes: 200, Method: "GET", URL: "http://example.com/c"},
	}

	st := New()
	st.UpdateBatch(entries)

	ref := New()
	for _, e := range entries {
		ref.Update(e)
	}

	assertTrafficEqual(t, "TopIPs", st.TopIPs(10), ref.TopIPs(10))
	assertTrafficEqual(t, "TopDomains", st.TopDomains(10), ref.TopDomains(10))
}

// TestUpdateBatchEmptyIsNoOp proves an empty batch mutates nothing (R3: empty
// batch is a no-op). Both nil and zero-length slices must leave TopIPs/
// TopDomains unchanged on a fresh tracker.
func TestUpdateBatchEmptyIsNoOp(t *testing.T) {
	st := New()

	st.UpdateBatch(nil)
	if got := st.TopIPs(10); len(got) != 0 {
		t.Errorf("TopIPs after nil batch = %d entries, want 0", len(got))
	}
	if got := st.TopDomains(10); len(got) != 0 {
		t.Errorf("TopDomains after nil batch = %d entries, want 0", len(got))
	}

	st.UpdateBatch([]parser.LogEntry{})
	if got := st.TopIPs(10); len(got) != 0 {
		t.Errorf("TopIPs after empty batch = %d entries, want 0", len(got))
	}
	if got := st.TopDomains(10); len(got) != 0 {
		t.Errorf("TopDomains after empty batch = %d entries, want 0", len(got))
	}
}

func TestConcurrentSafe(t *testing.T) {
	st := New()
	done := make(chan bool)

	// Writer goroutine.
	go func() {
		for i := 0; i < 100; i++ {
			st.Update(parser.LogEntry{
				ClientIP: "192.168.1.1",
				Bytes:    100,
				Method:   "GET",
				URL:      "http://example.com/page",
			})
		}
		done <- true
	}()

	// Reader goroutine.
	go func() {
		for i := 0; i < 100; i++ {
			st.TopIPs(10)
			st.TopDomains(10)
		}
		done <- true
	}()

	// Reset goroutine.
	go func() {
		for i := 0; i < 10; i++ {
			st.Reset()
		}
		done <- true
	}()

	for i := 0; i < 3; i++ {
		<-done
	}

	// No panic = concurrent safe.
}
