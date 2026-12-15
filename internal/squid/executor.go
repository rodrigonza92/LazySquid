package squid

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"time"
)

// ErrFileNotFound is returned by ReadFile when the file does not exist.
var ErrFileNotFound = errors.New("file not found")

// lineBuffer is the TailFile line channel capacity. Drops remain possible
// under extreme load but are rare and always counted (drop-observability).
const lineBuffer = 1000

// Executor abstracts command execution and file operations for local or remote operation.
type Executor interface {
	RunCommand(name string, args ...string) (string, error)
	ReadFile(path string) ([]byte, error)
	WriteFile(path string, data []byte) error
	TailFile(ctx context.Context, path string) (<-chan []byte, error)
	// DroppedLines returns the number of tail lines discarded because the
	// line channel was full. Starts at 0; monotonically increasing.
	DroppedLines() int64
	Close() error
}

// LocalExecutor runs commands on the local machine.
type LocalExecutor struct {
	tailDropped atomic.Int64 // tail lines discarded on a full line channel
}

// NewLocalExecutor creates a new LocalExecutor.
func NewLocalExecutor() *LocalExecutor {
	return &LocalExecutor{}
}

// DroppedLines returns the number of tail lines dropped by TailFile because
// the line channel was full. Safe to read concurrently with tailing.
func (e *LocalExecutor) DroppedLines() int64 {
	return e.tailDropped.Load()
}

// ReadFile reads a local file using os.ReadFile.
// Returns ErrFileNotFound if the file does not exist.
func (e *LocalExecutor) ReadFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrFileNotFound
		}
		return nil, err
	}
	return data, nil
}

// WriteFile writes data to a local file atomically (write temp, rename).
func (e *LocalExecutor) WriteFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "lazysquid_*.tmp")
	if err != nil {
		return fmt.Errorf("failed to create temp file: %w", err)
	}
	tmpPath := tmp.Name()

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return fmt.Errorf("failed to write temp file: %w", err)
	}
	tmp.Close()

	// Squid runs as the proxy/squid user and must be able to read the ACL,
	// so the temp file is explicitly set to 0644 before the atomic rename
	// (os.CreateTemp defaults to 0600). The rename preserves this mode,
	// making the final target readable by group/other (REQ-ACL-1).
	if err := os.Chmod(tmpPath, 0644); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("failed to set temp file mode: %w", err)
	}

	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("failed to rename temp file: %w", err)
	}

	return nil
}

// RunCommand executes a command locally and returns its stdout.
func (e *LocalExecutor) RunCommand(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	output, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return "", fmt.Errorf("%s failed: %s: %w", name, string(exitErr.Stderr), err)
		}
		return "", fmt.Errorf("%s failed: %w", name, err)
	}
	return string(output), nil
}

// TailFile follows a local file, sending new lines to the returned channel.
func (e *LocalExecutor) TailFile(ctx context.Context, path string) (<-chan []byte, error) {
	ch := make(chan []byte, lineBuffer)

	f, err := os.Open(path)
	if err != nil {
		close(ch)
		return ch, err
	}

	go func() {
		defer f.Close()
		defer close(ch)

		// Seek to end to only read new lines.
		f.Seek(0, io.SeekEnd)

		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)

		for {
			select {
			case <-ctx.Done():
				return
			default:
				if scanner.Scan() {
					line := make([]byte, len(scanner.Bytes()))
					copy(line, scanner.Bytes())
					select {
					case ch <- line:
					default:
						// Drop if full.
						e.tailDropped.Add(1)
					}
				} else {
					// No new data — wait and retry with file reopen for rotation.
					time.Sleep(250 * time.Millisecond)

					f.Close()
					f, err = os.Open(path)
					if err != nil {
						time.Sleep(5 * time.Second)
						continue
					}
					scanner = bufio.NewScanner(f)
					scanner.Buffer(make([]byte, 64*1024), 1024*1024)
				}
			}
		}
	}()

	return ch, nil
}

// Close is a no-op for LocalExecutor.
func (e *LocalExecutor) Close() error {
	return nil
}
