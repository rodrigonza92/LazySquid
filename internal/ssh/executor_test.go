package ssh

import (
	"context"
	"strings"
	"testing"

	"github.com/rodrigonza92/LazySquid/internal/squid"
)

// TestShellQuote is a table-driven test for the pure shellQuote helper
// (REQ-SSH-2). Every arg must be wrapped in single quotes with any inner
// single quote escaped as '\” so no raw shell metacharacter survives.
func TestShellQuote(t *testing.T) {
	t.Parallel()
	tt := []struct {
		name  string
		input string
		want  string
	}{
		{name: "simple", input: "abc", want: "'abc'"},
		{name: "with space", input: "a b", want: "'a b'"},
		{name: "inner single quote", input: "a'b", want: "'a'\\''b'"},
		{name: "inner double quote", input: `a"b`, want: `'a"b'`},
		{name: "command substitution", input: "$(whoami)", want: "'$(whoami)'"},
		{name: "semicolon injection", input: "; rm -rf /", want: "'; rm -rf /'"},
		{name: "backticks", input: "`id`", want: "'`id`'"},
		{name: "empty string", input: "", want: "''"},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			if got := shellQuote(tc.input); got != tc.want {
				t.Errorf("shellQuote(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

// TestBuildRunCommandEscapesArgs asserts RunCommand's command builder quotes
// every argument (REQ-SSH-2).
func TestBuildRunCommandEscapesArgs(t *testing.T) {
	t.Parallel()
	got := buildRunCommand("sudo", "/etc/squid/squid.conf", "; rm -rf /")
	if !strings.HasPrefix(got, "sudo '") {
		t.Errorf("buildRunCommand should quote first arg, got %q", got)
	}
	if !strings.Contains(got, "'; rm -rf /'") {
		t.Errorf("buildRunCommand should escape injection arg, got %q", got)
	}
}

// TestTailFileQuotesPath asserts remote tail builds its command through
// buildRunCommand so hostile paths (spaces, apostrophes, semicolons, command
// substitution) are single-quoted and cannot inject shell syntax (LS-03).
func TestTailFileQuotesPath(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		path string
		want string
	}{
		{"plain", "/var/log/squid/access.log", "tail '-f' '/var/log/squid/access.log'"},
		{"spaces", "/var/log/my squid/access.log", "tail '-f' '/var/log/my squid/access.log'"},
		{"apostrophe", "/var/log/it's.log", "tail '-f' '/var/log/it'\\''s.log'"},
		{"semicolon", "/var/log/a;rm -rf /", "tail '-f' '/var/log/a;rm -rf /'"},
		{"command substitution", "/var/log/$(whoami).log", "tail '-f' '/var/log/$(whoami).log'"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := &fakeSSHSession{stdout: strings.NewReader("")}
			e := executorWithSession(fs, nil)
			ch, err := e.TailFile(context.Background(), tc.path)
			if err != nil {
				t.Fatalf("TailFile(%q): %v", tc.path, err)
			}
			for range ch {
			}
			if fs.started != tc.want {
				t.Errorf("started command = %q, want %q", fs.started, tc.want)
			}
			if fs.started != buildRunCommand("tail", "-f", tc.path) {
				t.Errorf("tail command should use buildRunCommand, got %q", fs.started)
			}
		})
	}
}

// TestBuildWriteCommandUsesPerCallMktemp asserts the remote write command
// uses a per-call mktemp instead of the fixed /tmp/lazysquid.tmp path, and
// that the destination path is shell-quoted (REQ-SSH-3).
func TestBuildWriteCommandUsesPerCallMktemp(t *testing.T) {
	t.Parallel()
	path := "/etc/squid/lazysquid_blocked_ips.acl"
	cmd1 := buildWriteCommand(path, []byte("1.2.3.4\n"))
	cmd2 := buildWriteCommand(path, []byte("5.6.7.8\n"))

	for i, cmd := range []string{cmd1, cmd2} {
		if strings.Contains(cmd, "/tmp/lazysquid.tmp") {
			t.Errorf("REQ-SSH-3: cmd #%d references fixed tmp path /tmp/lazysquid.tmp: %q", i, cmd)
		}
		if !strings.Contains(cmd, "mktemp") {
			t.Errorf("REQ-SSH-3: cmd #%d does not use mktemp: %q", i, cmd)
		}
		// Destination must be quoted.
		if !strings.Contains(cmd, "'"+path+"'") {
			t.Errorf("REQ-SSH-3: cmd #%d does not quote destination path: %q", i, cmd)
		}
	}
}

// TestSSHExecutorSatisfiesExecutor is a compile-time assertion that
// SSHExecutor implements the squid.Executor interface.
func TestSSHExecutorSatisfiesExecutor(t *testing.T) {
	t.Parallel()
	var _ squid.Executor = (*SSHExecutor)(nil)
}

// TestStreamLinesDropsExactCount asserts streamLines counts exactly the
// lines discarded on a full channel and delivers the rest — synchronous,
// no SSH client, no goroutines.
func TestStreamLinesDropsExactCount(t *testing.T) {
	t.Parallel()
	e := &SSHExecutor{}

	ch := make(chan []byte, 2)
	var input strings.Builder
	for i := 0; i < 5; i++ {
		input.WriteString("1784894217.123 100 10.0.0.1 TCP_MISS/404 1234 GET http://example.com/ - HIER_DIRECT/1.2.3.4 -\n")
	}

	e.streamLines(context.Background(), strings.NewReader(input.String()), ch)

	if got := e.DroppedLines(); got != 3 {
		t.Errorf("DroppedLines() = %d, want 3", got)
	}
	if got := len(ch); got != 2 {
		t.Errorf("delivered lines in channel = %d, want 2", got)
	}
}

// TestSSHExecutorFreshDroppedLinesZero asserts a newly created executor with
// no traffic reads 0 (drop-observability: fresh component reads zero).
func TestSSHExecutorFreshDroppedLinesZero(t *testing.T) {
	t.Parallel()
	e := &SSHExecutor{}
	if got := e.DroppedLines(); got != 0 {
		t.Errorf("fresh DroppedLines() = %d, want 0", got)
	}
}

// TestLineBufferCapacity asserts the SSH tail channel uses the raised 1000
// capacity (drop-observability: capacities applied).
func TestLineBufferCapacity(t *testing.T) {
	t.Parallel()
	if lineBuffer != 1000 {
		t.Errorf("lineBuffer = %d, want 1000", lineBuffer)
	}
}
