package ssh

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rodrigonza92/LazySquid/internal/squid"
	"golang.org/x/crypto/ssh"
)

// --- conn.go ---

func TestSudoUserHomeDirUnknownUser(t *testing.T) {
	if _, ok := sudoUserHomeDir("lazysquid-user-that-does-not-exist"); ok {
		t.Fatal("sudoUserHomeDir returned ok for a nonexistent user")
	}
}

func TestConfigDirAndKnownHostsFile(t *testing.T) {
	t.Run("SUDO_USER unset uses HOME", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("SUDO_USER", "")
		t.Setenv("HOME", home)

		wantDir := filepath.Join(home, ".config", "lazysquid")
		if got := configDir(); got != wantDir {
			t.Errorf("configDir() = %q, want %q", got, wantDir)
		}
		if got := knownHostsFile(); got != filepath.Join(wantDir, "known_hosts") {
			t.Errorf("knownHostsFile() = %q, want %q", got, filepath.Join(wantDir, "known_hosts"))
		}
	})

	t.Run("SUDO_USER unknown falls back to /root", func(t *testing.T) {
		t.Setenv("SUDO_USER", "lazysquid-user-that-does-not-exist")
		t.Setenv("HOME", t.TempDir())

		want := filepath.Join("/root", ".config", "lazysquid")
		if got := configDir(); got != want {
			t.Errorf("configDir() = %q, want %q", got, want)
		}
	})

	t.Run("unset HOME falls back to /root", func(t *testing.T) {
		t.Setenv("SUDO_USER", "")
		t.Setenv("HOME", "")

		want := filepath.Join("/root", ".config", "lazysquid")
		if got := configDir(); got != want {
			t.Errorf("configDir() = %q, want %q", got, want)
		}
	})
}

func TestBuildHostKeyCallbackErrors(t *testing.T) {
	t.Run("config dir creation fails", func(t *testing.T) {
		blocker := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
			t.Fatalf("seed blocker: %v", err)
		}
		_, err := buildHostKeyCallback(filepath.Join(blocker, "known_hosts"), nil)
		if err == nil {
			t.Fatal("expected error when config dir cannot be created")
		}
	})

	t.Run("known_hosts path is a directory", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "known_hosts")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		_, err := buildHostKeyCallback(dir, nil)
		if err == nil {
			t.Fatal("expected error when known_hosts is a directory")
		}
	})

	t.Run("malformed known_hosts", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "known_hosts")
		if err := os.WriteFile(path, []byte("this is not a known_hosts line\n"), 0o600); err != nil {
			t.Fatalf("seed known_hosts: %v", err)
		}
		_, err := buildHostKeyCallback(path, nil)
		if err == nil {
			t.Fatal("expected error for malformed known_hosts")
		}
	})
}

func TestHostKeyTOFUWithNilHook(t *testing.T) {
	path := filepath.Join(t.TempDir(), "known_hosts")
	cb, err := buildHostKeyCallback(path, nil)
	if err != nil {
		t.Fatalf("buildHostKeyCallback: %v", err)
	}
	if err := cb(dialAddr, fakeAddr(), genKey(t)); err != nil {
		t.Fatalf("TOFU with nil hook should succeed, got %v", err)
	}
}

func TestConnectFailsWhenHostKeyVerifierCannotBeSetup(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("seed blocker: %v", err)
	}
	t.Setenv("SUDO_USER", "")
	t.Setenv("HOME", blocker)
	t.Setenv("SSH_AUTH_SOCK", "")

	cfg := ServerConfig{Name: "test", Host: "192.0.2.1", Port: 22, User: "u", KeyPath: filepath.Join(t.TempDir(), "missing")}
	if _, err := Connect(cfg); err == nil {
		t.Fatal("Connect should fail when the host-key verifier cannot be set up")
	}
	if _, err := ConnectWithTOFU(cfg, func(string, ssh.PublicKey) {}); err == nil {
		t.Fatal("ConnectWithTOFU should fail when the host-key verifier cannot be set up")
	}
}

// --- executor.go ---

type fakeSSHSession struct {
	output    []byte
	comboErr  error
	stdout    io.Reader
	stdoutErr error
	startErr  error
	closeErr  error
	started   string
	combined  string
	signals   []ssh.Signal
	closed    int
}

func (f *fakeSSHSession) Close() error {
	f.closed++
	return f.closeErr
}

func (f *fakeSSHSession) CombinedOutput(cmd string) ([]byte, error) {
	f.combined = cmd
	return f.output, f.comboErr
}

func (f *fakeSSHSession) StdoutPipe() (io.Reader, error) {
	if f.stdoutErr != nil {
		return nil, f.stdoutErr
	}
	return f.stdout, nil
}

func (f *fakeSSHSession) Start(cmd string) error {
	f.started = cmd
	return f.startErr
}

func (f *fakeSSHSession) Signal(sig ssh.Signal) error {
	f.signals = append(f.signals, sig)
	return nil
}

func executorWithSession(s sshSession, err error) *SSHExecutor {
	return &SSHExecutor{openSession: func() (sshSession, error) {
		if err != nil {
			return nil, err
		}
		return s, nil
	}}
}

func TestNewExecutorNameAndSessionFallback(t *testing.T) {
	e := NewExecutor(nil, ServerConfig{Name: "prod"})
	if got := e.Name(); got != "prod" {
		t.Errorf("Name() = %q, want prod", got)
	}
	if got := e.DroppedLines(); got != 0 {
		t.Errorf("DroppedLines() = %d, want 0", got)
	}
}

func TestRunCommandPaths(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		fs := &fakeSSHSession{output: []byte("ok")}
		e := executorWithSession(fs, nil)
		out, err := e.RunCommand("echo", "a b")
		if err != nil {
			t.Fatalf("RunCommand: %v", err)
		}
		if out != "ok" {
			t.Errorf("output = %q, want ok", out)
		}
		if fs.combined != "echo 'a b'" {
			t.Errorf("command = %q, want %q", fs.combined, "echo 'a b'")
		}
		if fs.closed != 1 {
			t.Errorf("session closed %d times, want 1", fs.closed)
		}
	})

	t.Run("session open error", func(t *testing.T) {
		e := executorWithSession(nil, errors.New("dial gone"))
		if _, err := e.RunCommand("echo"); err == nil {
			t.Fatal("expected session error")
		}
	})

	t.Run("command error includes output", func(t *testing.T) {
		fs := &fakeSSHSession{output: []byte("boom"), comboErr: errors.New("exit 1")}
		e := executorWithSession(fs, nil)
		_, err := e.RunCommand("cat", "/missing")
		if err == nil {
			t.Fatal("expected command error")
		}
		if !strings.Contains(err.Error(), "boom") || !strings.Contains(err.Error(), "exit 1") {
			t.Errorf("error should include output and cause, got %v", err)
		}
	})
}

func TestReadFilePaths(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		fs := &fakeSSHSession{output: []byte("1.2.3.4\n")}
		e := executorWithSession(fs, nil)
		data, err := e.ReadFile("/etc/squid/acl")
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		if string(data) != "1.2.3.4\n" {
			t.Errorf("data = %q", data)
		}
	})

	t.Run("not found", func(t *testing.T) {
		fs := &fakeSSHSession{comboErr: errors.New("cat: x: No such file or directory")}
		e := executorWithSession(fs, nil)
		if _, err := e.ReadFile("/missing"); !errors.Is(err, squid.ErrFileNotFound) {
			t.Errorf("err = %v, want squid.ErrFileNotFound", err)
		}
	})

	t.Run("other error", func(t *testing.T) {
		fs := &fakeSSHSession{comboErr: errors.New("permission denied")}
		e := executorWithSession(fs, nil)
		if _, err := e.ReadFile("/etc/shadow"); err == nil || errors.Is(err, squid.ErrFileNotFound) {
			t.Errorf("err = %v, want non-not-found error", err)
		}
	})
}

func TestWriteFilePaths(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		fs := &fakeSSHSession{}
		e := executorWithSession(fs, nil)
		if err := e.WriteFile("/etc/squid/acl", []byte("1.2.3.4\n")); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if !strings.Contains(fs.combined, "mktemp") || !strings.Contains(fs.combined, "'/etc/squid/acl'") {
			t.Errorf("write command missing mktemp/quoted path: %q", fs.combined)
		}
		if fs.closed != 1 {
			t.Errorf("session closed %d times, want 1", fs.closed)
		}
	})

	t.Run("session open error", func(t *testing.T) {
		e := executorWithSession(nil, errors.New("dial gone"))
		if err := e.WriteFile("/etc/squid/acl", nil); err == nil {
			t.Fatal("expected session error")
		}
	})

	t.Run("write command error", func(t *testing.T) {
		fs := &fakeSSHSession{output: []byte("denied"), comboErr: errors.New("exit 1")}
		e := executorWithSession(fs, nil)
		err := e.WriteFile("/etc/squid/acl", []byte("x"))
		if err == nil || !strings.Contains(err.Error(), "denied") {
			t.Errorf("err = %v, want error with remote output", err)
		}
	})
}

func TestTailFilePaths(t *testing.T) {
	t.Run("session open error", func(t *testing.T) {
		e := executorWithSession(nil, errors.New("dial gone"))
		ch, err := e.TailFile(context.Background(), "/var/log/squid/access.log")
		if err == nil {
			t.Fatal("expected error")
		}
		if _, ok := <-ch; ok {
			t.Error("channel should be closed on session error")
		}
	})

	t.Run("stdout pipe error", func(t *testing.T) {
		fs := &fakeSSHSession{stdoutErr: errors.New("pipe failed")}
		e := executorWithSession(fs, nil)
		ch, err := e.TailFile(context.Background(), "/log")
		if err == nil {
			t.Fatal("expected error")
		}
		if _, ok := <-ch; ok {
			t.Error("channel should be closed on pipe error")
		}
		if fs.closed != 1 {
			t.Errorf("session closed %d times, want 1", fs.closed)
		}
	})

	t.Run("start error", func(t *testing.T) {
		fs := &fakeSSHSession{stdout: strings.NewReader(""), startErr: errors.New("no tail")}
		e := executorWithSession(fs, nil)
		ch, err := e.TailFile(context.Background(), "/log")
		if err == nil {
			t.Fatal("expected error")
		}
		if _, ok := <-ch; ok {
			t.Error("channel should be closed on start error")
		}
		if fs.closed != 1 {
			t.Errorf("session closed %d times, want 1", fs.closed)
		}
	})

	t.Run("streams lines", func(t *testing.T) {
		fs := &fakeSSHSession{stdout: strings.NewReader("one\ntwo\n")}
		e := executorWithSession(fs, nil)
		ch, err := e.TailFile(context.Background(), "/log")
		if err != nil {
			t.Fatalf("TailFile: %v", err)
		}
		var got []string
		for line := range ch {
			got = append(got, string(line))
		}
		if len(got) != 2 || got[0] != "one" || got[1] != "two" {
			t.Errorf("lines = %v, want [one two]", got)
		}
		if !strings.HasPrefix(fs.started, "tail -f ") {
			t.Errorf("started command = %q, want tail -f prefix", fs.started)
		}
	})

	t.Run("cancel signals SIGTERM", func(t *testing.T) {
		pr, pw := io.Pipe()
		fs := &fakeSSHSession{stdout: pr}
		e := executorWithSession(fs, nil)
		ctx, cancel := context.WithCancel(context.Background())
		ch, err := e.TailFile(ctx, "/log")
		if err != nil {
			t.Fatalf("TailFile: %v", err)
		}
		cancel()
		pw.Close()
		select {
		case <-ch:
			// Drain until closed.
			for range ch {
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for TailFile to close")
		}
		if len(fs.signals) != 1 || fs.signals[0] != ssh.SIGTERM {
			t.Errorf("signals = %v, want [SIGTERM]", fs.signals)
		}
	})
}

func TestSSHExecutorClosePaths(t *testing.T) {
	sentinel := errors.New("close failed")
	e := &SSHExecutor{closeClient: func() error { return sentinel }}
	if err := e.Close(); !errors.Is(err, sentinel) {
		t.Errorf("Close() = %v, want %v", err, sentinel)
	}
	e = &SSHExecutor{closeClient: func() error { return nil }}
	if err := e.Close(); err != nil {
		t.Errorf("Close() = %v, want nil", err)
	}
}
