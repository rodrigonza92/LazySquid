package ssh

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

// TestTOFUHookProvidesFingerprintableKey locks the onTOFU seam contract that
// ServerTrustedMsg relies on: when a host is trusted on first connect, the
// hook receives the dial hostname and an ssh.PublicKey whose fingerprint the
// UI can render via ssh.FingerprintSHA256 (W3 fix).
//
// Gated by testing.Short() because the verifier touches the knownhosts + ssh
// packages, but no real network is used — only the pure buildHostKeyCallback.
func TestTOFUHookProvidesFingerprintableKey(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping ssh-touching TOFU test in short mode")
	}

	dir := t.TempDir()
	knownHosts := filepath.Join(dir, "known_hosts")
	if err := os.WriteFile(knownHosts, nil, 0o644); err != nil {
		t.Fatalf("touch known_hosts: %v", err)
	}

	observed := genKey(t)
	var gotHost string
	var gotKey ssh.PublicKey
	cb, err := buildHostKeyCallback(knownHosts, func(host string, key ssh.PublicKey) {
		gotHost = host
		gotKey = key
	})
	if err != nil {
		t.Fatalf("buildHostKeyCallback: %v", err)
	}
	if err := cb(dialAddr, fakeAddr(), observed); err != nil {
		t.Fatalf("TOFU first connect should succeed, got %v", err)
	}
	if gotHost != dialAddr {
		t.Errorf("onTOFU hostname = %q, want %q", gotHost, dialAddr)
	}
	if gotKey == nil {
		t.Fatalf("onTOFU key was nil; UI cannot compute a fingerprint")
	}
	fp := ssh.FingerprintSHA256(gotKey)
	if !strings.HasPrefix(fp, "SHA256:") {
		t.Errorf("FingerprintSHA256 = %q, want a SHA256:-prefixed fingerprint", fp)
	}
}
