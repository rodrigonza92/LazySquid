package app

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"strings"
	"testing"

	"github.com/rodrigonza92/LazySquid/internal/squid"
	cryptossh "golang.org/x/crypto/ssh"
)

// fakeExecutor is a minimal squid.Executor used to drive block/unblock
// commands deterministically without touching the real filesystem.
type fakeExecutor struct {
	readErr  error
	readData []byte
	dropped  int64 // settable drop count for view tests (no goroutines)
}

func (f *fakeExecutor) RunCommand(string, ...string) (string, error) { return "", nil }
func (f *fakeExecutor) ReadFile(string) ([]byte, error)              { return f.readData, f.readErr }
func (f *fakeExecutor) WriteFile(string, []byte) error               { return nil }
func (f *fakeExecutor) TailFile(context.Context, string) (<-chan []byte, error) {
	return nil, nil
}
func (f *fakeExecutor) DroppedLines() int64 { return f.dropped }
func (f *fakeExecutor) Close() error        { return nil }

// modelWithBlocked builds a Model seeded with blockedIPs and a fake executor
// wired into its ACLManager, ready for Update-driven unblock tests.
func modelWithBlocked(ips ...string) Model {
	m := minimalModel()
	fake := &fakeExecutor{}
	m.executor = fake
	m.aclManager = squid.NewACLManagerWithExecutor("/tmp/test-blocked-ip.acl", fake)
	m.blockedIPs = make([]squid.BlockedIP, 0, len(ips))
	for _, ip := range ips {
		m.blockedIPs = append(m.blockedIPs, squid.BlockedIP{IP: ip, BlockType: "Permanent"})
	}
	m.blockedListCursor = 0
	m.activePanel = 3 // blocked panel focused so Unblock key is routed
	m.modalState = ModalIdle
	m.tipMessage = ""
	return m
}

// TestUnblockResultMsgSuccessShrinksBlockedIPs asserts that a successful
// UnblockResultMsg removes the IP from blockedIPs and sets a success tip
// (REQ-BLK-2, success scenario).
func TestUnblockResultMsgSuccessShrinksBlockedIPs(t *testing.T) {
	m := modelWithBlocked("1.2.3.4", "5.6.7.8")

	updated, _ := m.Update(UnblockResultMsg{IP: "1.2.3.4", Err: nil})
	u := updated.(Model)

	if len(u.blockedIPs) != 1 || u.blockedIPs[0].IP != "5.6.7.8" {
		t.Errorf("REQ-BLK-2: expected blockedIPs=[5.6.7.8], got %+v", u.blockedIPs)
	}
	if u.tipMessage == "" {
		t.Errorf("REQ-BLK-2: expected a success tip set on success, got empty tipMessage")
	}
}

// TestUnblockResultMsgErrorPreservesBlockedIPs asserts that an errored
// UnblockResultMsg leaves blockedIPs untouched and surfaces the error via the
// UI status line (REQ-BLK-2, error scenario).
func TestUnblockResultMsgErrorPreservesBlockedIPs(t *testing.T) {
	m := modelWithBlocked("1.2.3.4")

	updated, _ := m.Update(UnblockResultMsg{IP: "1.2.3.4", Err: errors.New("boom")})
	u := updated.(Model)

	if len(u.blockedIPs) != 1 || u.blockedIPs[0].IP != "1.2.3.4" {
		t.Errorf("REQ-BLK-2: errored unblock must preserve blockedIPs, got %+v", u.blockedIPs)
	}
	if u.tipMessage == "" {
		t.Errorf("REQ-BLK-2: expected an error surfaced in tipMessage, got empty")
	}
	if !strings.Contains(u.tipMessage, "boom") {
		t.Errorf("REQ-BLK-2: tipMessage should name the error, got %q", u.tipMessage)
	}
}

// TestUnblockKeyProducesResultCmd asserts that pressing the Unblock key
// produces a tea.Cmd whose execution yields an UnblockResultMsg carrying the
// target IP and the executor's error, WITHOUT mutating blockedIPs inline
// (REQ-BLK-1).
func TestUnblockKeyProducesResultCmd(t *testing.T) {
	sentinel := errors.New("remote remove failed")
	m := modelWithBlocked("1.2.3.4")
	m.executor.(*fakeExecutor).readErr = sentinel

	updated, cmd := m.Update(keyRune("u"))
	u := updated.(Model)

	// No inline state mutation: the IP is still present until the result Msg
	// resolves.
	if len(u.blockedIPs) != 1 || u.blockedIPs[0].IP != "1.2.3.4" {
		t.Errorf("REQ-BLK-1: unblock must not mutate blockedIPs inline, got %+v", u.blockedIPs)
	}
	if cmd == nil {
		t.Fatalf("REQ-BLK-1: unblock must return a tea.Cmd, got nil")
	}

	msg := cmd()
	result, ok := msg.(UnblockResultMsg)
	if !ok {
		t.Fatalf("REQ-BLK-1: cmd must produce UnblockResultMsg, got %T (%v)", msg, msg)
	}
	if result.IP != "1.2.3.4" {
		t.Errorf("REQ-BLK-1: msg.IP = %q, want %q", result.IP, "1.2.3.4")
	}
	if !errors.Is(result.Err, sentinel) {
		t.Errorf("REQ-BLK-1: msg.Err should wrap sentinel, got %v", result.Err)
	}
}

// TestServerTrustedMsgSetsTipMessage asserts that a ServerTrustedMsg (emitted
// after a TOFU first-connect) surfaces a "Trusted host <host>" reminder in
// tipMessage so the user sees the trusted-host warning in the UI (W3 fix).
func TestServerTrustedMsgSetsTipMessage(t *testing.T) {
	m := minimalModel()

	updated, _ := m.Update(ServerTrustedMsg{Host: "example.com", KeyFingerprint: "SHA256:abc123"})
	u := updated.(Model)

	if !strings.Contains(u.tipMessage, "Trusted host") {
		t.Errorf("W3: tipMessage should mention 'Trusted host', got %q", u.tipMessage)
	}
	if !strings.Contains(u.tipMessage, "example.com") {
		t.Errorf("W3: tipMessage should name the host, got %q", u.tipMessage)
	}
	if !strings.Contains(u.tipMessage, "SHA256:abc123") {
		t.Errorf("W3: tipMessage should include the key fingerprint, got %q", u.tipMessage)
	}
}

// TestServerTrustedCmdProducesServerTrustedMsg asserts the helper that turns a
// TOFU (host, key) pair into a tea.Cmd produces a ServerTrustedMsg carrying
// the host and the SHA256 fingerprint of the key (W3 fix).
func TestServerTrustedCmdProducesServerTrustedMsg(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519 keygen: %v", err)
	}
	key, err := cryptossh.NewPublicKey(pub)
	if err != nil {
		t.Fatalf("cryptossh.NewPublicKey: %v", err)
	}

	cmd := serverTrustedCmd("host.example", key)
	if cmd == nil {
		t.Fatalf("serverTrustedCmd must return a tea.Cmd, got nil")
	}
	msg := cmd()
	result, ok := msg.(ServerTrustedMsg)
	if !ok {
		t.Fatalf("serverTrustedCmd must produce ServerTrustedMsg, got %T (%v)", msg, msg)
	}
	if result.Host != "host.example" {
		t.Errorf("msg.Host = %q, want host.example", result.Host)
	}
	if !strings.HasPrefix(result.KeyFingerprint, "SHA256:") {
		t.Errorf("msg.KeyFingerprint = %q, want SHA256: prefix", result.KeyFingerprint)
	}
}
