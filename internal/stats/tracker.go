package stats

import (
	"sort"
	"strings"
	"sync"

	"github.com/rodrigonza92/LazySquid/internal/parser"
)

// TrafficEntry represents aggregated traffic data for a single IP or domain.
type TrafficEntry struct {
	Name  string // IP or domain
	Bytes int64
	Count int64
}

// trafficCounter holds bytes and request count for a single tracked entity.
type trafficCounter struct {
	bytes int64
	count int64
}

// StatsTracker aggregates traffic statistics by IP and by domain.
// It is safe for concurrent use via sync.RWMutex.
type StatsTracker struct {
	mu       sync.RWMutex
	ipStats  map[string]*trafficCounter
	domStats map[string]*trafficCounter
}

// New creates a new StatsTracker with empty stats maps.
func New() *StatsTracker {
	return &StatsTracker{
		ipStats:  make(map[string]*trafficCounter),
		domStats: make(map[string]*trafficCounter),
	}
}

// Update processes a parsed log entry, updating IP and domain counters.
func (st *StatsTracker) Update(entry parser.LogEntry) {
	st.mu.Lock()
	defer st.mu.Unlock()

	// Track by client IP.
	ipc, ok := st.ipStats[entry.ClientIP]
	if !ok {
		ipc = &trafficCounter{}
		st.ipStats[entry.ClientIP] = ipc
	}
	ipc.bytes += entry.Bytes
	ipc.count++

	// Track by domain.
	domain := extractDomain(entry)
	if domain != "" {
		dc, ok := st.domStats[domain]
		if !ok {
			dc = &trafficCounter{}
			st.domStats[domain] = dc
		}
		dc.bytes += entry.Bytes
		dc.count++
	}
}

// UpdateBatch processes a slice of parsed log entries under a single write
// lock, amortizing lock churn across the whole batch. It is observationally
// equivalent to calling Update once per entry. An empty or nil batch is a
// no-op (the loop runs zero times). TopIPs/TopDomains (RLock) run after this
// returns in the same handler goroutine, so there is no lock-ordering issue.
func (st *StatsTracker) UpdateBatch(entries []parser.LogEntry) {
	st.mu.Lock()
	defer st.mu.Unlock()

	for _, entry := range entries {
		// Track by client IP.
		ipc, ok := st.ipStats[entry.ClientIP]
		if !ok {
			ipc = &trafficCounter{}
			st.ipStats[entry.ClientIP] = ipc
		}
		ipc.bytes += entry.Bytes
		ipc.count++

		// Track by domain.
		domain := extractDomain(entry)
		if domain != "" {
			dc, ok := st.domStats[domain]
			if !ok {
				dc = &trafficCounter{}
				st.domStats[domain] = dc
			}
			dc.bytes += entry.Bytes
			dc.count++
		}
	}
}

// TopIPs returns the top n IPs sorted by bytes descending.
func (st *StatsTracker) TopIPs(n int) []TrafficEntry {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return topN(st.ipStats, n)
}

// TopDomains returns the top n domains sorted by bytes descending.
func (st *StatsTracker) TopDomains(n int) []TrafficEntry {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return topN(st.domStats, n)
}

// IPStats represents per-IP traffic statistics including domain breakdown.
type IPStats struct {
	IP          string
	TotalBytes  int64
	TotalCount  int64
	TopDomains  []TrafficEntry
	RecentCount int
}

// GetIPStats returns traffic stats for a specific IP.
// It reads from the ipStats map and filters the provided log entries for
// per-IP domain breakdown and recent activity count.
func (st *StatsTracker) GetIPStats(ip string, entries []parser.LogEntry) IPStats {
	st.mu.RLock()
	tc, exists := st.ipStats[ip]
	st.mu.RUnlock()

	var totalBytes, totalCount int64
	if exists {
		totalBytes = tc.bytes
		totalCount = tc.count
	}

	// Build per-IP domain stats from entries.
	domCounts := make(map[string]*trafficCounter)
	var recentCount int
	for _, entry := range entries {
		if entry.ClientIP == ip {
			recentCount++
			domain := extractDomain(entry)
			if domain != "" {
				if _, ok := domCounts[domain]; !ok {
					domCounts[domain] = &trafficCounter{}
				}
				domCounts[domain].bytes += entry.Bytes
				domCounts[domain].count++
			}
		}
	}

	topDomains := topN(domCounts, 10)

	return IPStats{
		IP:          ip,
		TotalBytes:  totalBytes,
		TotalCount:  totalCount,
		TopDomains:  topDomains,
		RecentCount: recentCount,
	}
}

// Reset clears all accumulated statistics.
func (st *StatsTracker) Reset() {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.ipStats = make(map[string]*trafficCounter)
	st.domStats = make(map[string]*trafficCounter)
}

// topN extracts the top n entries from a map, sorted by bytes descending.
// A negative n returns nil (never panics). Equal-byte entries are ordered by
// name ascending so repeated renders are deterministic regardless of Go's
// randomized map iteration order.
func topN(m map[string]*trafficCounter, n int) []TrafficEntry {
	if n < 0 {
		return nil
	}
	entries := make([]TrafficEntry, 0, len(m))
	for name, tc := range m {
		entries = append(entries, TrafficEntry{
			Name:  name,
			Bytes: tc.bytes,
			Count: tc.count,
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Bytes != entries[j].Bytes {
			return entries[i].Bytes > entries[j].Bytes
		}
		return entries[i].Name < entries[j].Name
	})
	if len(entries) > n {
		entries = entries[:n]
	}
	return entries
}

// extractDomain extracts the domain from a LogEntry's URL field.
func extractDomain(entry parser.LogEntry) string {
	url := entry.URL
	if url == "" || url == "-" {
		return ""
	}

	// Method-less error-class lines (e.g. NONE_NONE/000 with an "error:"
	// URL) must not produce a domain entry. Guard here — the shared choke
	// point used by both Update and GetIPStats.
	if entry.Method == "" && isBogusErrorURL(url) {
		return ""
	}

	if entry.Method == "CONNECT" {
		// CONNECT uses host:port format — strip port.
		if idx := strings.LastIndex(url, ":"); idx > 0 {
			return url[:idx]
		}
		return url
	}

	// For GET/POST, extract host from full URL.
	domain := url
	if idx := strings.Index(domain, "://"); idx >= 0 {
		domain = domain[idx+3:]
	}
	// Remove port if present.
	if idx := strings.Index(domain, ":"); idx >= 0 {
		domain = domain[:idx]
	}
	// Remove path.
	if idx := strings.Index(domain, "/"); idx >= 0 {
		domain = domain[:idx]
	}

	return domain
}

// isBogusErrorURL reports whether a method-less URL is an error-class marker
// rather than a real destination. Squid error lines carry strings like
// "error:transaction-end-before-headers" in the URL field. Heuristic:
//   - "error:" prefix → bogus
//   - any "://" scheme → legit (host extraction handles it)
//   - otherwise drop if the first colon-segment has no "." (method-less
//     bare hosts are preserved; method-less dot-less hosts are error-class)
func isBogusErrorURL(url string) bool {
	if strings.HasPrefix(url, "error:") {
		return true
	}
	if strings.Contains(url, "://") {
		return false
	}
	seg := url
	if i := strings.Index(seg, ":"); i >= 0 {
		seg = seg[:i]
	}
	return !strings.Contains(seg, ".")
}
