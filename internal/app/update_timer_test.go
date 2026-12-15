package app

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rodrigonza92/LazySquid/internal/squid"
)

// TestStartUnblockTimerSurfacesResult asserts that startUnblockTimer's
// returned tea.Cmd emits an UnblockResultMsg — NOT a silent nil on error and
// NOT an UnblockTimerMsg — mirroring the re-arm path so the UI sees both
// failures (error surfaced, blockedIPs preserved) and successes (IP removed,
// confirming tip set). Drives the produced Cmd directly so no real sleep is
// required (minutes=0 → time.Sleep(0)).
func TestStartUnblockTimerSurfacesResult(t *testing.T) {
	tests := []struct {
		name            string
		ip              string
		setup           func(t *testing.T) Model
		wantErrInMsg    bool
		wantBlockedLen  int
		wantTipContains string
	}{
		{
			name: "RemoveIP failure surfaces UnblockResultMsg with Err and preserves blockedIPs",
			ip:   "1.2.3.4",
			setup: func(t *testing.T) Model {
				m := modelWithBlocked("1.2.3.4")
				m.executor.(*fakeExecutor).readErr = errors.New("remote remove failed")
				return m
			},
			wantErrInMsg:    true,
			wantBlockedLen:  1,
			wantTipContains: "Unblock failed",
		},
		{
			name: "RemoveIP success removes IP and sets confirming tip",
			ip:   "10.0.0.7",
			setup: func(t *testing.T) Model {
				dir := t.TempDir()
				mgr := squid.NewACLManager(filepath.Join(dir, "blocked.acl"))
				if err := mgr.AddIPWithType("10.0.0.7", squid.BlockTemporary, nil); err != nil {
					t.Fatalf("seed temp block: %v", err)
				}
				m := minimalModel()
				m.aclManager = mgr
				m.blockedIPs = []squid.BlockedIP{{IP: "10.0.0.7", BlockType: squid.BlockTemporary}}
				return m
			},
			wantErrInMsg:    false,
			wantBlockedLen:  0,
			wantTipContains: "unblocked",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := tc.setup(t)

			cmd := m.startUnblockTimer(tc.ip, 0)
			if cmd == nil {
				t.Fatalf("startUnblockTimer must return a tea.Cmd, got nil")
			}
			msg := cmd()
			result, ok := msg.(UnblockResultMsg)
			if !ok {
				t.Fatalf("startUnblockTimer cmd must produce UnblockResultMsg, got %T (%v)", msg, msg)
			}
			if result.IP != tc.ip {
				t.Errorf("msg.IP = %q, want %q", result.IP, tc.ip)
			}
			if tc.wantErrInMsg && result.Err == nil {
				t.Errorf("expected msg.Err non-nil on RemoveIP failure, got nil")
			}
			if !tc.wantErrInMsg && result.Err != nil {
				t.Errorf("expected msg.Err nil on RemoveIP success, got %v", result.Err)
			}

			// Feed the result back through Update and assert state.
			updated, _ := m.Update(msg)
			u := updated.(Model)

			if len(u.blockedIPs) != tc.wantBlockedLen {
				t.Errorf("blockedIPs len = %d, want %d (got %+v)", len(u.blockedIPs), tc.wantBlockedLen, u.blockedIPs)
			}
			if !strings.Contains(strings.ToLower(u.tipMessage), strings.ToLower(tc.wantTipContains)) {
				t.Errorf("tipMessage = %q, want substring %q", u.tipMessage, tc.wantTipContains)
			}
		})
	}
}
