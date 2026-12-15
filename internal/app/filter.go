package app

import (
	"strconv"
	"strings"

	"github.com/rodrigonza92/LazySquid/internal/parser"
)

// filterEntries returns the entries matching the given query, preserving
// order. The query is tokenized on whitespace and ALL tokens must match
// (AND semantics). Matching is case-insensitive substring matching.
//
// A token may carry an optional field prefix (case-insensitive) restricting
// which LogEntry field it matches:
//
//	ip:  -> ClientIP only
//	met: -> Method only
//	dom: -> URL only (the domain is embedded in the full URL in squid logs,
//	       so dom: matches anywhere in the URL, including the domain)
//	cod: -> Code only (string result code, e.g. TCP_DENIED)
//	st:  -> Status only (HTTP status compared as a string via strconv.Itoa)
//
// An unprefixed token matches if it appears in ANY of: ClientIP, Method,
// URL, Code, or the string form of Status.
//
// An empty or whitespace-only query returns the input slice unchanged.
func filterEntries(entries []parser.LogEntry, query string) []parser.LogEntry {
	if strings.TrimSpace(query) == "" {
		return entries
	}

	var result []parser.LogEntry
	for _, e := range entries {
		if entryMatchesQuery(e, query) {
			result = append(result, e)
		}
	}
	return result
}

// entryMatchesQuery reports whether the entry matches every whitespace-
// separated token of the query (AND semantics).
func entryMatchesQuery(e parser.LogEntry, query string) bool {
	for _, token := range strings.Fields(query) {
		if !entryMatchesToken(e, token) {
			return false
		}
	}
	return true
}

// entryMatchesToken reports whether the entry matches a single token,
// honoring an optional field prefix.
func entryMatchesToken(e parser.LogEntry, token string) bool {
	lower := strings.ToLower(token)

	// Field prefixes are case-insensitive: "IP:", "dom:", "ST:" all work.
	switch {
	case strings.HasPrefix(lower, "ip:"):
		return containsFold(e.ClientIP, token[len("ip:"):])
	case strings.HasPrefix(lower, "met:"):
		return containsFold(e.Method, token[len("met:"):])
	case strings.HasPrefix(lower, "dom:"):
		// Match against the full URL: in squid access logs the domain is
		// embedded in the URL (e.g. https://example.org:443), so searching
		// the URL covers domain, path, port and scheme at once.
		return containsFold(e.URL, token[len("dom:"):])
	case strings.HasPrefix(lower, "cod:"):
		return containsFold(e.Code, token[len("cod:"):])
	case strings.HasPrefix(lower, "st:"):
		return containsFold(strconv.Itoa(e.Status), token[len("st:"):])
	default:
		// Unprefixed token: match against any field.
		return containsFold(e.ClientIP, token) ||
			containsFold(e.Method, token) ||
			containsFold(e.URL, token) ||
			containsFold(e.Code, token) ||
			containsFold(strconv.Itoa(e.Status), token)
	}
}

// containsFold reports whether substr appears in s, case-insensitively.
func containsFold(s, substr string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(substr))
}

// visibleLogEntries is the single source of truth for which log entries the
// Logs panel displays: the full ring buffer when no filter is active, or the
// filterEntries result otherwise. Both the update path (updateViewportContent)
// and the render path (View -> RenderLogs) must go through this method so the
// raw viewport content and the colorized display never disagree.
func (m Model) visibleLogEntries() []parser.LogEntry {
	if m.logFilter == "" {
		return m.logEntries
	}
	return filterEntries(m.logEntries, m.logFilter)
}
