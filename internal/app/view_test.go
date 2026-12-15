package app

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/rodrigonza92/LazySquid/internal/squid"
	"github.com/rodrigonza92/LazySquid/internal/stats"
)

// minimalModel returns a Model with enough fields set to render the layout.
func minimalModel() Model {
	return Model{
		ready:           true,
		width:           100,
		height:          30,
		serverName:      "localhost",
		showingSelector: false,
		modalState:      ModalIdle,
		statsTracker:    stats.New(),
		aclManager:      squid.NewACLManager("/tmp/test-blocked-ip.acl"),
		logViewport:     viewport.New(viewport.WithWidth(10), viewport.WithHeight(10)),
		clock:           realClock{},
	}
}

func TestFooterShowsServerLabelLocalhost(t *testing.T) {
	m := minimalModel()
	m.serverName = "localhost"

	result := m.View().Content

	if !strings.Contains(result, "localhost") {
		t.Errorf("footer should contain 'localhost' for localhost server")
	}
}

// keyRune builds a v2 key-press message carrying printable text.
func keyRune(text string) tea.KeyPressMsg {
	var code rune
	if r := []rune(text); len(r) > 0 {
		code = r[0]
	}
	return tea.KeyPressMsg{Code: code, Text: text}
}

// Helper to simulate a key press and return the updated model.
func keyPress(t *testing.T, m Model, keys string) Model {
	t.Helper()
	msg := keyRune(keys)
	result, _ := m.Update(msg)
	return result.(Model)
}

func TestSearchKeyFromIdleOpensSearchModal(t *testing.T) {
	m := minimalModel()
	result := keyPress(t, m, "s")
	if result.modalState != ModalSearchingIP {
		t.Errorf("modalState = %d, want %d (ModalSearchingIP)", result.modalState, ModalSearchingIP)
	}
}

func TestSearchKeyIsNoOpWhenModalActive(t *testing.T) {
	m := minimalModel()
	m.modalState = ModalEnteringIP

	result := keyPress(t, m, "s")

	// Modal state should be unchanged — 's' is NOT routed when modal is active.
	// The 's' may be typed into the modal's input field (that's expected in ModalEnteringIP).
	if result.modalState != ModalEnteringIP {
		t.Errorf("modalState changed to %d, want %d (ModalEnteringIP unchanged)", result.modalState, ModalEnteringIP)
	}
}

func TestSearchModalValidIPTransitionsToDetail(t *testing.T) {
	m := minimalModel()
	m.modalState = ModalSearchingIP
	// Type "192.168.1.50"
	upd, _ := m.Update(keyRune("192.168.1.50"))
	m = upd.(Model)
	// Press Enter
	result, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	updated := result.(Model)
	if updated.modalState != ModalIPDetail {
		t.Errorf("modalState = %d, want %d (ModalIPDetail)", updated.modalState, ModalIPDetail)
	}
	if updated.searchIP != "192.168.1.50" {
		t.Errorf("searchIP = %q, want %q", updated.searchIP, "192.168.1.50")
	}
}

func TestSearchModalInvalidIPShowsError(t *testing.T) {
	m := minimalModel()
	m.modalState = ModalSearchingIP
	// Type invalid IP
	upd, _ := m.Update(keyRune("999.999.999.999"))
	m = upd.(Model)
	// Press Enter
	result, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	updated := result.(Model)
	if updated.modalState != ModalSearchingIP {
		t.Errorf("modalState = %d, want %d (ModalSearchingIP, should stay on error)", updated.modalState, ModalSearchingIP)
	}
	if updated.modalErr == "" {
		t.Errorf("expected non-empty modalErr for invalid IP")
	}
}

func TestSearchModalEscReturnsToIdle(t *testing.T) {
	m := minimalModel()
	m.modalState = ModalSearchingIP

	result, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})

	updated := result.(Model)
	if updated.modalState != ModalIdle {
		t.Errorf("modalState = %d, want %d", updated.modalState, ModalIdle)
	}
}

func TestIPDetailEscReturnsToIdle(t *testing.T) {
	m := minimalModel()
	m.modalState = ModalIPDetail
	m.searchIP = "192.168.1.50"

	result, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})

	updated := result.(Model)
	if updated.modalState != ModalIdle {
		t.Errorf("modalState = %d, want %d", updated.modalState, ModalIdle)
	}
	if updated.searchIP != "" {
		t.Errorf("searchIP should be cleared, got %q", updated.searchIP)
	}
}

func TestIPDetailBlockPreFillsModalIP(t *testing.T) {
	m := minimalModel()
	m.modalState = ModalIPDetail
	m.searchIP = "10.0.0.5"

	result, _ := m.Update(keyRune("b"))

	updated := result.(Model)
	// Should go to ModalChoosingType with modalIP prefilled.
	if updated.modalState != ModalChoosingType {
		t.Errorf("modalState = %d, want %d (ModalChoosingType)", updated.modalState, ModalChoosingType)
	}
	if updated.modalIP != "10.0.0.5" {
		t.Errorf("modalIP = %q, want %q", updated.modalIP, "10.0.0.5")
	}
}

func TestIPDetailUnblockRemovesIP(t *testing.T) {
	m := minimalModel()
	m.modalState = ModalIPDetail
	m.searchIP = "10.0.0.5"
	// The test for unblock is tricky because it calls aclManager which reads files.
	// For now, verify the key routing doesn't break.
	result, _ := m.Update(keyRune("u"))
	updated := result.(Model)
	// Should transition away from ModalIPDetail.
	if updated.modalState == ModalIPDetail {
		t.Errorf("modalState should change from ModalIPDetail after unblock")
	}
}

func TestSearchKeyFromDetailStillNoOp(t *testing.T) {
	m := minimalModel()
	m.modalState = ModalIPDetail

	result := keyPress(t, m, "s")

	if result.modalState != ModalIPDetail {
		t.Errorf("pressing 's' from ModalIPDetail should be no-op, modalState changed to %d", result.modalState)
	}
}

func TestFooterShowsServerLabelRemote(t *testing.T) {
	m := minimalModel()
	m.serverName = "proxy1"
	m.serverUser = "admin"
	m.serverHost = "192.168.1.100"

	result := m.View().Content

	if !strings.Contains(result, "proxy1") {
		t.Errorf("footer should contain server name 'proxy1'")
	}
	if !strings.Contains(result, "admin@192.168.1.100") {
		t.Errorf("footer should contain 'admin@192.168.1.100'")
	}
}
