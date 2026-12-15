package app

import (
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/rodrigonza92/LazySquid/internal/squid"
)

// TestLoadBlockedIPsRearmsActiveTemp asserts that loadBlockedIPs reads the
// sidecar meta, keeps active (non-expired) temporary blocks in blockedIPs, and
// returns a tea.Cmd that re-arms the unblock timer. Executing the cmd produces
// an UnblockResultMsg for the IP synchronously (via a fakeClock seam — no real
// sleep), and feeding that msg back through Update removes the IP from
// blockedIPs (REQ-TBP-4).
func TestLoadBlockedIPsRearmsActiveTemp(t *testing.T) {
	dir := t.TempDir()
	aclPath := filepath.Join(dir, "blocked.acl")
	mgr := squid.NewACLManager(aclPath)

	// Use a fakeClock so the re-arm timer is driven synchronously: the cmd
	// executes via clock.Sleep(d) which advances virtual time and returns
	// immediately. This eliminates the flaky 50ms real-time wait that the
	// original test relied on (deferred issue: testing/fake-clock-seam).
	clock := newFakeClock()
	expiresAt := clock.Now().Add(50 * time.Millisecond)
	if err := mgr.AddIPWithType("10.0.0.7", "Temporary", &expiresAt); err != nil {
		t.Fatalf("seed temp block: %v", err)
	}

	m := minimalModel()
	m.aclManager = mgr
	m.clock = clock

	cmd := m.loadBlockedIPs()

	// Active temp block is present in blockedIPs after load.
	found := false
	for _, b := range m.blockedIPs {
		if b.IP == "10.0.0.7" && b.BlockType == "Temporary" {
			found = true
		}
	}
	if !found {
		t.Fatalf("REQ-TBP-4: active temp block should be in blockedIPs after load, got %+v", m.blockedIPs)
	}

	if cmd == nil {
		t.Fatalf("REQ-TBP-4: loadBlockedIPs should return a re-arm tea.Cmd, got nil")
	}

	msg := cmd()
	result, ok := msg.(UnblockResultMsg)
	if !ok {
		t.Fatalf("REQ-TBP-4: re-arm cmd must produce UnblockResultMsg, got %T (%v)", msg, msg)
	}
	if result.IP != "10.0.0.7" {
		t.Errorf("REQ-TBP-4: re-arm msg IP = %q, want 10.0.0.7", result.IP)
	}

	// Feeding the result back through Update removes the IP.
	updated, _ := m.Update(msg)
	u := updated.(Model)
	for _, b := range u.blockedIPs {
		if b.IP == "10.0.0.7" {
			t.Errorf("REQ-TBP-4: IP should be removed from blockedIPs after timer fires, got %+v", u.blockedIPs)
		}
	}
}

// TestLoadBlockedIPsPrunesExpiredTemp asserts that an already-expired temp
// block on startup is pruned (absent from blockedIPs) and no re-arm cmd is
// produced for it (REQ-TBP-3/4 negative case).
func TestLoadBlockedIPsPrunesExpiredTemp(t *testing.T) {
	dir := t.TempDir()
	aclPath := filepath.Join(dir, "blocked.acl")
	mgr := squid.NewACLManager(aclPath)

	expired := time.Now().Add(-1 * time.Hour)
	if err := mgr.AddIPWithType("10.0.0.8", "Temporary", &expired); err != nil {
		t.Fatalf("seed expired temp: %v", err)
	}

	m := minimalModel()
	m.aclManager = mgr

	cmd := m.loadBlockedIPs()

	for _, b := range m.blockedIPs {
		if b.IP == "10.0.0.8" {
			t.Errorf("REQ-TBP-3: expired temp should be pruned from blockedIPs on load, got %+v", m.blockedIPs)
		}
	}
	// No active temp ⇒ no re-arm cmd (nil or returns nil msg). Either is
	// acceptable; the key assertion is that no UnblockResultMsg is produced.
	if cmd != nil {
		if msg := cmd(); msg != nil {
			if _, ok := msg.(UnblockResultMsg); ok {
				t.Errorf("REQ-TBP-3/4: expired temp must not re-arm, but a cmd produced UnblockResultMsg")
			}
		}
	}
}

// Ensure tea.Msg reference is used (avoids unused-import in minimal variants).
var _ tea.Msg = UnblockResultMsg{}
