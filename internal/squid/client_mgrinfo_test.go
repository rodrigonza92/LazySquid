package squid

import (
	"math"
	"testing"
)

// TestParseMgrInfoRealisticTranscript pins parseMgrInfo against a realistic
// squidclient mgr:info transcript: HTTP response headers, Sample Time and
// indented report lines. This is the shape SSHExecutor.RunCommand returns in
// remote mode.
func TestParseMgrInfoRealisticTranscript(t *testing.T) {
	transcript := `HTTP/1.1 200 OK
Server: squid/5.7
MIME-Version: 1.0
Date: Thu, 15 Dec 2026 12:00:00 GMT
Content-Type: text/plain
Expires: Thu, 15 Dec 2026 12:00:00 GMT
X-Cache: MISS from proxy
X-Cache-Lookup: MISS from proxy:3128
Via: 1.1 proxy (squid/5.7)
Connection: close

Squid Object Cache: Version 5.7
Build Info: Debian linux
Service Name: squid
Start Time:     Wed, 24 Jan 2018 21:56:25 GMT
Current Time:   Thu, 25 Jan 2018 01:53:47 GMT
Sample Time: 2026-12-15 12:00:00 UTC
Connection information for squid:
	Number of clients accessing cache:	2
	Number of HTTP requests received:	25119
	Request failure ratio:	 0.00
	Average HTTP requests per minute since start:	 105.8
	Average ICP messages per minute since start:	  0.0
Cache information for squid:
	Hits as % of all requests:	5min: 2.0%, 60min: 7.1%
	Hits as % of bytes sent:	5min: 2.2%, 60min: 2.3%
	Memory hits as % of hit requests:	5min: 100.0%, 60min: 62.0%
	Disk hits as % of hit requests:	5min: 0.0%, 60min: 33.3%
Resource usage for squid:
	UP Time:	14241.881 seconds
	CPU Time:	1789.357 seconds
	CPU Usage, 5 minute avg:	14.77%
	CPU Usage, 60 minute avg:	14.59%
	Maximum Resident Size: 133120 KB
`
	got := parseMgrInfo(transcript)
	if got.HitRatio != 2.0 {
		t.Errorf("HitRatio = %v, want 2.0", got.HitRatio)
	}
	wantRPS := 105.8 / 60
	if math.Abs(got.ReqPerSec-wantRPS) > 1e-9 {
		t.Errorf("ReqPerSec = %v, want %v", got.ReqPerSec, wantRPS)
	}
	if got.CPUPercent != 14.77 {
		t.Errorf("CPUPercent = %v, want 14.77", got.CPUPercent)
	}
	if got.RAMMB != 130 {
		t.Errorf("RAMMB = %v, want 130", got.RAMMB)
	}
}
