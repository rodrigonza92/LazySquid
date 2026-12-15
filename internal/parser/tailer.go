package parser

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// entriesBuffer is the entries channel capacity for both tailer
// constructors. Drops remain possible under extreme load but are rare and
// always counted (drop-observability).
const entriesBuffer = 2000

// Tailer tails a Squid access.log file with rotation detection.
// It runs in a background goroutine and sends parsed LogEntry values
// to a buffered channel. Non-blocking sends mean the channel can drop
// entries if the receiver is not consuming fast enough.
type Tailer struct {
	path         string
	pollInterval time.Duration
	entries      chan LogEntry
	cancel       context.CancelFunc
	lastInode    uint64
	lastDevice   uint64
	lastOffset   int64
	file         *os.File
	mu           sync.Mutex
	dropped      atomic.Int64 // entries discarded on a full entries channel
}

// Dropped returns the number of entries discarded because the entries
// channel was full. The counter starts at 0 and increases monotonically;
// it is safe to read concurrently with tailing.
func (t *Tailer) Dropped() int64 {
	return t.dropped.Load()
}

// NewTailer creates a new Tailer for the given path with the specified
// poll interval. Start() must be called to begin reading.
func NewTailer(path string, pollInterval time.Duration) *Tailer {
	return &Tailer{
		path:         path,
		pollInterval: pollInterval,
		entries:      make(chan LogEntry, entriesBuffer),
	}
}

// Start begins polling the log file in a background goroutine. It does not
// fail if the file does not exist yet — the polling loop will retry opening
// it periodically. Returns a read-only channel that receives parsed LogEntry
// values.
func (t *Tailer) Start(ctx context.Context) (<-chan LogEntry, error) {
	ctx, cancel := context.WithCancel(ctx)
	t.cancel = cancel

	// Try opening the file. If it doesn't exist yet, the polling loop
	// will retry on each tick.
	t.tryOpen()

	go t.poll(ctx)

	return t.entries, nil
}

// Stop cancels the polling goroutine, closes the entries channel, and
// closes the file. Safe to call multiple times.
func (t *Tailer) Stop() {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.cancel != nil {
		t.cancel()
		t.cancel = nil
	}
	if t.file != nil {
		t.file.Close()
		t.file = nil
	}
}

// Entries returns the read-only channel of parsed log entries.
func (t *Tailer) Entries() <-chan LogEntry {
	return t.entries
}

// tryOpen attempts to open the log file. If successful, it records the
// inode, device, and initial size. If it fails (e.g. file not found),
// the file handle stays nil and the polling loop will retry.
func (t *Tailer) tryOpen() {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.file != nil {
		return
	}

	file, err := os.Open(t.path)
	if err != nil {
		return
	}

	fi, err := file.Stat()
	if err != nil {
		file.Close()
		return
	}

	stat := fileStat(fi)
	t.lastInode = stat.inode
	t.lastDevice = stat.device
	t.lastOffset = fi.Size()
	t.file = file
}

// open opens the log file and records its inode, device, and size.
func (t *Tailer) open() error {
	file, err := os.Open(t.path)
	if err != nil {
		return fmt.Errorf("tailer: open %s: %w", t.path, err)
	}

	fi, err := file.Stat()
	if err != nil {
		file.Close()
		return fmt.Errorf("tailer: stat %s: %w", t.path, err)
	}

	stat := fileStat(fi)
	t.lastInode = stat.inode
	t.lastDevice = stat.device
	t.lastOffset = fi.Size()

	t.file = file
	return nil
}

// reopen closes the old file handle and opens a new one.
func (t *Tailer) reopen() error {
	if t.file != nil {
		t.file.Close()
		t.file = nil
	}
	t.lastOffset = 0
	return t.open()
}

// poll runs the polling loop in a goroutine.
func (t *Tailer) poll(ctx context.Context) {
	ticker := time.NewTicker(t.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			t.pollOnce()
		}
	}
}

// pollOnce performs a single file check and reads new lines.
func (t *Tailer) pollOnce() {
	t.mu.Lock()

	// If we don't have an open file, try to open it now.
	if t.file == nil {
		t.mu.Unlock()
		t.tryOpen()
		t.mu.Lock()
	}
	file := t.file
	if file == nil {
		t.mu.Unlock()
		return
	}

	// Stat the path to detect rotation.
	pathFi, pathErr := os.Stat(t.path)
	if pathErr != nil {
		// File may have been temporarily removed during rotation.
		t.mu.Unlock()
		return
	}

	pathStat := fileStat(pathFi)

	// If inode or device changed, the file was rotated.
	if pathStat.inode != t.lastInode || pathStat.device != t.lastDevice {
		if err := t.reopen(); err != nil {
			t.mu.Unlock()
			return
		}
		// After reopening, skip what already exists in the new file.
		fi, err := t.file.Stat()
		if err != nil {
			t.mu.Unlock()
			return
		}
		t.lastOffset = fi.Size()
		t.mu.Unlock()
		return
	}

	// Check if the file has grown.
	fi, err := file.Stat()
	if err != nil {
		t.mu.Unlock()
		return
	}
	if fi.Size() <= t.lastOffset {
		t.mu.Unlock()
		return
	}

	// Seek to the last known offset.
	if _, err := file.Seek(t.lastOffset, io.SeekStart); err != nil {
		t.mu.Unlock()
		return
	}

	// Read new lines.
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)

	for scanner.Scan() {
		line := scanner.Text()
		entry, err := ParseLine(line)
		if err != nil {
			// Skip unparseable lines.
			continue
		}

		// Non-blocking send: drop if channel buffer is full.
		select {
		case t.entries <- entry:
		default:
			t.dropped.Add(1)
		}
	}

	// Update position to where the scanner left off.
	if pos, err := file.Seek(0, io.SeekCurrent); err == nil {
		t.lastOffset = pos
	}

	t.mu.Unlock()
}

// statResult holds the inode and device numbers for rotation detection.
type statResult struct {
	inode  uint64
	device uint64
}

// fileStat extracts inode and device from a FileInfo using platform-specific
// syscall.Stat_t (works on Linux, Darwin, and other Unix systems).
func fileStat(fi os.FileInfo) statResult {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return statResult{}
	}
	return statResult{
		inode:  st.Ino,
		device: uint64(st.Dev),
	}
}

// NewRemoteTailer creates a Tailer that reads from a remote byte channel
// (e.g. from SSH "tail -f"). The remote loop starts immediately.
func NewRemoteTailer(ctx context.Context, ch <-chan []byte) *Tailer {
	t := &Tailer{
		path:    "remote",
		entries: make(chan LogEntry, entriesBuffer),
	}
	go t.remoteLoop(ctx, ch)
	return t
}

// remoteLoop reads from the remote byte channel and sends parsed LogEntry values.
func (t *Tailer) remoteLoop(ctx context.Context, ch <-chan []byte) {
	defer close(t.entries)
	for {
		select {
		case <-ctx.Done():
			return
		case data, ok := <-ch:
			if !ok {
				return
			}
			line := string(data)
			entry, err := ParseLine(line)
			if err != nil {
				continue
			}
			entry.Raw = line
			select {
			case t.entries <- entry:
			default:
				// Drop if full.
				t.dropped.Add(1)
			}
		}
	}
}
