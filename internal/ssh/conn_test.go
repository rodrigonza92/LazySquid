package ssh

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// pubKeyEqual reports whether two ssh.PublicKey represent the same key.
func pubKeyEqual(a, b ssh.PublicKey) bool {
	if a == nil || b == nil {
		return a == b
	}
	return bytes.Equal(a.Marshal(), b.Marshal())
}

// genKey generates an ed25519 key and returns its ssh.PublicKey form.
func genKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519 keygen: %v", err)
	}
	pk, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatalf("ssh.NewPublicKey: %v", err)
	}
	return pk
}

// fakeAddr returns a net.Addr usable by the host-key callback.
func fakeAddr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 22}
}

// dialAddr is the host:port address the SSH layer passes to HostKeyCallback,
// matching t.dialAddress in x/crypto/ssh/handshake.go.
const dialAddr = "testhost:22"

// TestHostKeyMismatchRejected asserts the verifier rejects a key that differs
// from the pinned one with ErrHostKeyMismatch (REQ-SSH-1, mismatch scenario).
// Gated by testing.Short() — no real network is used, but we keep the gate as
// required by the project's testing-capabilities.
func TestHostKeyMismatchRejected(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping host-key verification test in short mode")
	}

	dir := t.TempDir()
	knownHosts := filepath.Join(dir, "known_hosts")

	pinned := genKey(t)
	presented := genKey(t)

	// Pre-pin keyA for "host".
	if err := os.WriteFile(knownHosts, []byte(knownhosts.Line([]string{dialAddr}, pinned)+"\n"), 0644); err != nil {
		t.Fatalf("seed known_hosts: %v", err)
	}

	cb, err := buildHostKeyCallback(knownHosts, func(string, ssh.PublicKey) {})
	if err != nil {
		t.Fatalf("buildHostKeyCallback: %v", err)
	}

	err = cb(dialAddr, fakeAddr(), presented)
	if err == nil {
		t.Fatalf("REQ-SSH-1: expected ErrHostKeyMismatch for different key, got nil")
	}
	if !errors.Is(err, ErrHostKeyMismatch) {
		t.Errorf("REQ-SSH-1: expected errors.Is(err, ErrHostKeyMismatch), got %v", err)
	}

	// The persisted entry must be unchanged after a rejected mismatch.
	data, _ := os.ReadFile(knownHosts)
	if !strings.Contains(string(data), knownhosts.Line([]string{dialAddr}, pinned)) {
		t.Errorf("REQ-SSH-1: known_hosts entry should be unchanged after mismatch")
	}
}

// TestHostKeyTOFUPersistsAndMatches asserts the first-run TOFU path persists
// the observed key, surfaces a warning via the onTOFU hook, and that a
// subsequent connect with the same key matches (REQ-SSH-1, TOFU scenario).
func TestHostKeyTOFUPersistsAndMatches(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping host-key verification test in short mode")
	}

	dir := t.TempDir()
	knownHosts := filepath.Join(dir, "known_hosts")

	observed := genKey(t)
	var tofuHost string
	var tofuKey ssh.PublicKey
	onTOFU := func(hostname string, key ssh.PublicKey) {
		tofuHost = hostname
		tofuKey = key
	}

	// Empty known_hosts file (TOFU first run).
	if err := os.WriteFile(knownHosts, nil, 0644); err != nil {
		t.Fatalf("touch known_hosts: %v", err)
	}

	cb, err := buildHostKeyCallback(knownHosts, onTOFU)
	if err != nil {
		t.Fatalf("buildHostKeyCallback: %v", err)
	}

	if err := cb(dialAddr, fakeAddr(), observed); err != nil {
		t.Fatalf("REQ-SSH-1 TOFU: first connect should succeed, got %v", err)
	}
	if tofuHost != dialAddr || tofuKey == nil {
		t.Errorf("REQ-SSH-1: onTOFU warning hook not invoked (host=%q key=%v)", tofuHost, tofuKey)
	}
	if !pubKeyEqual(tofuKey, observed) {
		t.Errorf("REQ-SSH-1: onTOFU should receive the observed key")
	}

	// The pinned key must now be present in known_hosts.
	data, _ := os.ReadFile(knownHosts)
	if !strings.Contains(string(data), knownhosts.Line([]string{dialAddr}, observed)) {
		t.Errorf("REQ-SSH-1: TOFU should persist the observed key in known_hosts")
	}

	// Rebuild callback (fresh knownhosts.New reads the updated file) and
	// assert the same key now matches without re-triggering TOFU.
	tofuHost = ""
	tofuKey = nil
	cb2, err := buildHostKeyCallback(knownHosts, onTOFU)
	if err != nil {
		t.Fatalf("rebuild buildHostKeyCallback: %v", err)
	}
	if err := cb2(dialAddr, fakeAddr(), observed); err != nil {
		t.Errorf("REQ-SSH-1: subsequent connect with pinned key should match, got %v", err)
	}
	if tofuKey != nil {
		t.Errorf("REQ-SSH-1: onTOFU should NOT fire on a known-host match")
	}

	// A different key on the second build must be rejected as a mismatch.
	if err := cb2(dialAddr, fakeAddr(), genKey(t)); err == nil {
		t.Errorf("REQ-SSH-1: different key after pinning must be rejected")
	} else if !errors.Is(err, ErrHostKeyMismatch) {
		t.Errorf("REQ-SSH-1: expected ErrHostKeyMismatch after mismatch, got %v", err)
	}
}

// TestHostKeyCallbackCreatesConfigDir asserts the verifier creates the
// config directory lazily when it does not exist (os.MkdirAll 0700).
func TestHostKeyCallbackCreatesConfigDir(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping host-key verification test in short mode")
	}

	dir := t.TempDir()
	nested := filepath.Join(dir, "nested", "configdir", "known_hosts")

	cb, err := buildHostKeyCallback(nested, func(string, ssh.PublicKey) {})
	if err != nil {
		t.Fatalf("buildHostKeyCallback should create config dir lazily: %v", err)
	}
	if cb == nil {
		t.Fatalf("expected non-nil callback")
	}
	if _, err := os.Stat(filepath.Dir(nested)); err != nil {
		t.Errorf("config dir not created: %v", err)
	}
}
