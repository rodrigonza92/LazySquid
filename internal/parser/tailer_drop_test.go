package parser

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// sampleDropLine is a valid Squid native access.log line for drop tests.
const sampleDropLine = "1784894217.123    100 10.0.0.1 TCP_MISS/404 1234 - - - HIER_DIRECT/1.2.3.4 -"

// TestRemoteTailerDropsExactCount asserts the remote tailer counts exactly
// the lines discarded on a full entries channel with no consumer. Fills are
// cap()-relative so counts stay exact across capacity changes.
func TestRemoteTailerDropsExactCount(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	inCh := make(chan []byte)
	tailer := NewRemoteTailer(ctx, inCh)

	total := cap(tailer.entries) + 5
	for i := 0; i < total; i++ {
		inCh <- []byte(sampleDropLine)
	}
	// Fence: receiving it proves the sequential loop fully processed every
	// prior line (all drop decisions made) before the drain below can free
	// entries slots. It is unparseable, so it never touches entries itself.
	inCh <- []byte("fence: not a log line")
	close(inCh)
	for range tailer.entries { // drain; close gives happens-before
	}

	if got := tailer.Dropped(); got != 5 {
		t.Errorf("Dropped() = %d, want 5", got)
	}
}

// TestTailerPollOnceDropsExactCount asserts one poll cycle over a file with
// more new lines than the channel capacity drops exactly the overflow.
func TestTailerPollOnceDropsExactCount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatalf("seed empty log: %v", err)
	}

	tailer := NewTailer(path, time.Hour)
	tailer.tryOpen()

	capE := cap(tailer.entries)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open log for append: %v", err)
	}
	for i := 0; i < capE+10; i++ {
		fmt.Fprintln(f, sampleDropLine)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close log: %v", err)
	}

	tailer.pollOnce()

	if got := tailer.Dropped(); got != 10 {
		t.Errorf("Dropped() = %d, want 10", got)
	}
	if got := len(tailer.entries); got != capE {
		t.Errorf("len(entries) = %d, want cap %d", got, capE)
	}
}

// TestFreshTailerDroppedZero asserts newly created tailers read 0 drops.
func TestFreshTailerDroppedZero(t *testing.T) {
	local := NewTailer(filepath.Join(t.TempDir(), "access.log"), time.Hour)
	if got := local.Dropped(); got != 0 {
		t.Errorf("fresh local tailer Dropped() = %d, want 0", got)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	remote := NewRemoteTailer(ctx, make(chan []byte))
	if got := remote.Dropped(); got != 0 {
		t.Errorf("fresh remote tailer Dropped() = %d, want 0", got)
	}
}

// TestTailerEntriesCapacity asserts both constructors use the raised 2000
// entries capacity (drop-observability: capacities applied).
func TestTailerEntriesCapacity(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	local := NewTailer(filepath.Join(t.TempDir(), "access.log"), time.Hour)
	if got := cap(local.entries); got != 2000 {
		t.Errorf("local entries cap = %d, want 2000", got)
	}
	remote := NewRemoteTailer(ctx, make(chan []byte))
	if got := cap(remote.entries); got != 2000 {
		t.Errorf("remote entries cap = %d, want 2000", got)
	}
}
