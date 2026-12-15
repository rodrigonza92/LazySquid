package parser

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// LogEntry represents a single parsed line from Squid's native access.log format.
type LogEntry struct {
	Timestamp   time.Time
	Elapsed     int64
	ClientIP    string
	Code        string // TCP_HIT, TCP_MISS, TCP_TUNNEL, NONE_NONE, etc.
	Status      int    // HTTP status code (200, 403, 503, 000)
	Bytes       int64
	Method      string // CONNECT, GET, POST, or empty
	URL         string
	PeerStatus  string // HIER_DIRECT, HIER_NONE
	PeerHost    string
	RequestMime string
	Raw         string // original line for viewport display
}

// ParseLine parses a single Squid native access.log line into a LogEntry.
//
// Squid native log format (space-separated, 10 fields):
//
//	timestamp elapsed client_ip code/status bytes method url rfc931 peerstatus/peerhost type
//
// Special cases handled:
//   - IPv6 in peerhost (e.g. HIER_DIRECT/2606:4700::6812:1f4e): code/status is split from the RIGHT
//     to avoid colons in the value portion causing false splits.
//   - "-" as method or url: mapped to empty string.
//   - NONE_NONE/000 with error:transaction-end-before-headers: the url field contains the error string.
func ParseLine(raw string) (LogEntry, error) {
	// Use strings.Fields to split on any whitespace.
	fields := strings.Fields(raw)
	if len(fields) < 10 {
		return LogEntry{}, fmt.Errorf("parse: expected at least 10 fields, got %d", len(fields))
	}

	e := LogEntry{Raw: raw}

	// 1. Timestamp — epoch seconds.subseconds (e.g. "1784894216.959").
	// Parse as string parts to avoid float64 precision loss.
	ts := fields[0]
	parts := strings.SplitN(ts, ".", 2)
	sec, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return LogEntry{}, fmt.Errorf("parse: invalid timestamp %q: %w", fields[0], err)
	}
	var nsec int64
	if len(parts) == 2 {
		fracStr := parts[1]
		// Pad or truncate to 9 digits (nanoseconds).
		if len(fracStr) > 9 {
			fracStr = fracStr[:9]
		}
		frac, err := strconv.ParseInt(fracStr, 10, 64)
		if err != nil {
			return LogEntry{}, fmt.Errorf("parse: invalid timestamp fraction %q: %w", parts[1], err)
		}
		// Scale to nanoseconds based on digit count.
		switch len(fracStr) {
		case 3: // milliseconds
			nsec = frac * 1e6
		case 6: // microseconds
			nsec = frac * 1e3
		case 9: // nanoseconds
			nsec = frac
		default:
			// Non-standard — scale by multiplying.
			for i := len(fracStr); i < 9; i++ {
				frac *= 10
			}
			nsec = frac
		}
	}
	e.Timestamp = time.Unix(sec, nsec)

	// 2. Elapsed — milliseconds.
	e.Elapsed, err = strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return LogEntry{}, fmt.Errorf("parse: invalid elapsed %q: %w", fields[1], err)
	}

	// 3. Client IP.
	e.ClientIP = fields[2]

	// 4. Code/Status — split on LAST '/' (IPv6 colons may appear in later fields but
	//    never in the code portion itself; splitting from the right is safe).
	codeStatus := fields[3]
	if lastSlash := strings.LastIndex(codeStatus, "/"); lastSlash >= 0 {
		e.Code = codeStatus[:lastSlash]
		statusStr := codeStatus[lastSlash+1:]
		status, err := strconv.Atoi(statusStr)
		if err != nil {
			return LogEntry{}, fmt.Errorf("parse: invalid status %q: %w", statusStr, err)
		}
		e.Status = status
	} else {
		return LogEntry{}, fmt.Errorf("parse: no '/' in code/status field %q", codeStatus)
	}

	// 5. Bytes.
	e.Bytes, err = strconv.ParseInt(fields[4], 10, 64)
	if err != nil {
		return LogEntry{}, fmt.Errorf("parse: invalid bytes %q: %w", fields[4], err)
	}

	// 6. Method — "-" means no method (e.g. errored requests).
	if fields[5] == "-" {
		e.Method = ""
	} else {
		e.Method = fields[5]
	}

	// 7. URL — "-" means no URL; may also contain error strings like
	//    "error:transaction-end-before-headers".
	if fields[6] == "-" {
		e.URL = ""
	} else {
		e.URL = fields[6]
	}

	// 8. rfc931 (ident lookup) — almost always "-", skip.

	// 9. PeerStatus/PeerHost — split on FIRST '/' (peerhost can contain colons for IPv6).
	peerField := fields[8]
	if firstSlash := strings.Index(peerField, "/"); firstSlash >= 0 {
		e.PeerStatus = peerField[:firstSlash]
		e.PeerHost = peerField[firstSlash+1:]
	} else {
		e.PeerStatus = peerField
	}

	// 10. Type/MIME — "-" means no content type.
	if len(fields) > 9 {
		if fields[9] == "-" {
			e.RequestMime = ""
		} else {
			e.RequestMime = fields[9]
		}
	}

	return e, nil
}
