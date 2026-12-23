package ssh

import (
	"bufio"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"strings"
	"sync/atomic"

	"github.com/rodrigonza92/LazySquid/internal/squid"
	"golang.org/x/crypto/ssh"
)

// lineBuffer is the TailFile line channel capacity. Drops remain possible
// under extreme load but are rare and always counted (drop-observability).
const lineBuffer = 1000

// sshSession is the subset of *ssh.Session used by SSHExecutor. It exists so
// executor tests can inject a fake session without an SSH server.
type sshSession interface {
	Close() error
	CombinedOutput(cmd string) ([]byte, error)
	StdoutPipe() (io.Reader, error)
	Start(cmd string) error
	Signal(sig ssh.Signal) error
}

// SSHExecutor implements squid.Executor over an SSH connection.
type SSHExecutor struct {
	client      *ssh.Client
	config      ServerConfig
	tailDropped atomic.Int64 // tail lines discarded on a full line channel
	openSession func() (sshSession, error)
	closeClient func() error
}

// Compile-time assertion that SSHExecutor satisfies squid.Executor.
var _ squid.Executor = (*SSHExecutor)(nil)

// NewExecutor creates an SSHExecutor for the given client and config.
func NewExecutor(client *ssh.Client, config ServerConfig) *SSHExecutor {
	return &SSHExecutor{client: client, config: config}
}

func (e *SSHExecutor) newSession() (sshSession, error) {
	if e.openSession != nil {
		return e.openSession()
	}
	return e.client.NewSession()
}

// DroppedLines returns the number of tail lines dropped by TailFile because
// the line channel was full. Safe to read concurrently with tailing.
func (e *SSHExecutor) DroppedLines() int64 {
	return e.tailDropped.Load()
}

// Name returns the display name of this server.
func (e *SSHExecutor) Name() string {
	return e.config.Name
}

// shellQuote wraps s in single quotes and escapes any inner single quote as
// '\” so the result can be embedded safely in a remote shell command. This
// closes the shell-injection vector from user-controlled IPs and paths
// (REQ-SSH-2).
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// buildRunCommand builds a remote command string from name + args, single
// quoting every argument (REQ-SSH-2).
func buildRunCommand(name string, args ...string) string {
	parts := make([]string, 0, 1+len(args))
	parts = append(parts, name)
	for _, a := range args {
		parts = append(parts, shellQuote(a))
	}
	return strings.Join(parts, " ")
}

// buildWriteCommand builds the remote shell command that atomically writes
// data to path via a per-call mktemp (REQ-SSH-3), avoiding the fixed
// /tmp/lazysquid.tmp path that races under concurrent writes.
func buildWriteCommand(path string, data []byte) string {
	b64 := base64.StdEncoding.EncodeToString(data)
	return fmt.Sprintf("TMP=$(mktemp); printf '%%s' '%s' | base64 -d > \"$TMP\" && mv \"$TMP\" %s",
		b64, shellQuote(path))
}

// RunCommand executes a command on the remote server and returns combined output.
func (e *SSHExecutor) RunCommand(name string, args ...string) (string, error) {
	session, err := e.newSession()
	if err != nil {
		return "", fmt.Errorf("SSH session failed: %w", err)
	}
	defer session.Close()

	cmd := buildRunCommand(name, args...)

	output, err := session.CombinedOutput(cmd)
	if err != nil {
		return "", fmt.Errorf("remote command failed (%s): %s: %w", cmd, string(output), err)
	}
	return string(output), nil
}

// ReadFile reads a remote file via SSH cat.
// Returns squid.ErrFileNotFound if the file does not exist.
func (e *SSHExecutor) ReadFile(path string) ([]byte, error) {
	out, err := e.RunCommand("cat", path)
	if err != nil {
		if strings.Contains(err.Error(), "No such file or directory") {
			return nil, squid.ErrFileNotFound
		}
		return nil, err
	}
	return []byte(out), nil
}

// WriteFile writes data to a remote file atomically: base64-encode content,
// decode via a per-call mktemp, then mv the temp over the destination. Each
// call uses its own remote mktemp path so concurrent writes no longer race
// on a fixed /tmp/lazysquid.tmp (REQ-SSH-3).
func (e *SSHExecutor) WriteFile(path string, data []byte) error {
	cmd := buildWriteCommand(path, data)
	session, err := e.newSession()
	if err != nil {
		return fmt.Errorf("SSH session for write failed: %w", err)
	}
	defer session.Close()

	output, err := session.CombinedOutput(cmd)
	if err != nil {
		return fmt.Errorf("remote write failed (%s): %s: %w", cmd, string(output), err)
	}
	return nil
}

// TailFile runs "tail -f" on the remote server and streams lines back.
func (e *SSHExecutor) TailFile(ctx context.Context, path string) (<-chan []byte, error) {
	ch := make(chan []byte, lineBuffer)

	session, err := e.newSession()
	if err != nil {
		close(ch)
		return ch, fmt.Errorf("SSH session for tail failed: %w", err)
	}

	stdout, err := session.StdoutPipe()
	if err != nil {
		session.Close()
		close(ch)
		return ch, err
	}

	if err := session.Start(buildRunCommand("tail", "-f", path)); err != nil {
		session.Close()
		close(ch)
		return ch, fmt.Errorf("remote tail failed: %w", err)
	}

	go func() {
		defer session.Close()
		defer close(ch)

		e.streamLines(ctx, stdout, ch)

		// The remote tail blocks on reads; if the app cancelled, signal it
		// so the session is released.
		if ctx.Err() != nil {
			session.Signal(ssh.SIGTERM)
		}
	}()

	return ch, nil
}

// streamLines scans lines from r and sends them to ch without blocking.
// Lines that arrive while ch is full are discarded and counted in
// tailDropped. Returns when r reaches EOF or ctx is cancelled. Keeping this
// synchronous and reader-based makes the drop path unit-testable without an
// SSH session.
func (e *SSHExecutor) streamLines(ctx context.Context, r io.Reader, ch chan<- []byte) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 64*1024)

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
				// Remote tail ended or connection closed.
				return
			}
		}
	}
}

// Close closes the underlying SSH connection.
func (e *SSHExecutor) Close() error {
	if e.closeClient != nil {
		return e.closeClient()
	}
	return e.client.Close()
}
