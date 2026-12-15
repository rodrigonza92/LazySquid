package app

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// openFilter returns a model with the filter bar open for editing on the
// focused Logs panel, optionally pre-seeded with an active query.
func openFilter(m Model, query string) Model {
	m.activePanel = 2
	m.logFilter = query
	res, _ := m.Update(keyRune("/"))
	return res.(Model)
}

func TestSlashOpensFilterEditOnLogsPanel(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2

	res, _ := m.Update(keyRune("/"))
	u := res.(Model)

	if !u.filterEditing {
		t.Errorf("filterEditing = false, want true after '/' on Logs panel")
	}
	if u.logFilter != "" {
		t.Errorf("logFilter = %q, want empty when opening a fresh filter", u.logFilter)
	}
}

func TestSlashOnOtherPanelsDoesNotOpenFilter(t *testing.T) {
	for _, panel := range []int{0, 1, 3} {
		m := minimalModel()
		m.activePanel = panel

		res, _ := m.Update(keyRune("/"))
		u := res.(Model)

		if u.filterEditing {
			t.Errorf("activePanel=%d: filterEditing = true, want false ('/' is Logs-panel only)", panel)
		}
	}
}

func TestSlashPreservesActiveFilterForEditing(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2
	m.logFilter = "abc"

	u := openFilter(m, "abc")

	if !u.filterEditing {
		t.Fatalf("filterEditing = false, want true")
	}
	if u.logFilter != "abc" {
		t.Errorf("logFilter = %q, want %q (edit in place)", u.logFilter, "abc")
	}
	if u.prevFilter != "abc" {
		t.Errorf("prevFilter = %q, want %q", u.prevFilter, "abc")
	}
}

func TestTypingWhileEditingDoesNotQuit(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2

	u := openFilter(m, "")

	res, cmd := u.Update(keyRune("q"))
	after := res.(Model)

	if cmd != nil {
		if _, ok := cmd().(tea.QuitMsg); ok {
			t.Errorf("typing 'q' while filter editing must not quit")
		}
	}
	if after.logFilter != "q" {
		t.Errorf("logFilter = %q, want %q (rune appended to filter)", after.logFilter, "q")
	}
}

func TestTypingWhileEditingDoesNotResetStats(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2
	// Populate stats and cached rankings via a real batch update.
	res, _ := m.Update(LogBatchMsg{Entries: filterTestEntries()})
	m = res.(Model)
	if len(m.topIPs) == 0 {
		t.Fatal("precondition: topIPs should be populated by a batch")
	}

	u := openFilter(m, "")
	res, _ = u.Update(keyRune("c"))
	after := res.(Model)

	if len(after.topIPs) == 0 {
		t.Errorf("typing 'c' while filter editing reset stats (topIPs emptied)")
	}
	if after.logFilter != "c" {
		t.Errorf("logFilter = %q, want %q", after.logFilter, "c")
	}
}

func TestTypingWhileEditingDoesNotOpenModals(t *testing.T) {
	keys := map[string]ModalState{
		"s": ModalSearchingIP,
		"b": ModalEnteringIP,
	}

	for k, wantState := range keys {
		m := minimalModel()
		m.activePanel = 2
		u := openFilter(m, "")

		res, _ := u.Update(keyRune(k))
		after := res.(Model)

		if after.modalState == wantState {
			t.Errorf("typing %q while filter editing opened modal state %d", k, wantState)
		}
		if after.logFilter != k {
			t.Errorf("typing %q: logFilter = %q, want %q", k, after.logFilter, k)
		}
	}
}

func TestFilterBackspaceRemovesLastRune(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2

	u := openFilter(m, "")
	res, _ := u.Update(keyRune("abc"))
	u = res.(Model)
	if u.logFilter != "abc" {
		t.Fatalf("precondition: logFilter = %q, want %q", u.logFilter, "abc")
	}

	res, _ = u.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	after := res.(Model)

	if after.logFilter != "ab" {
		t.Errorf("logFilter after backspace = %q, want %q", after.logFilter, "ab")
	}
}

func TestFilterBackspaceOnEmptyIsNoOp(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2

	u := openFilter(m, "")
	res, _ := u.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	after := res.(Model)

	if after.logFilter != "" {
		t.Errorf("logFilter = %q, want empty after backspace on empty filter", after.logFilter)
	}
	if !after.filterEditing {
		t.Errorf("filterEditing = false, want still true")
	}
}

func TestFilterSpaceAppendsToQuery(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2

	u := openFilter(m, "")
	res, _ := u.Update(keyRune("a"))
	u = res.(Model)
	res, _ = u.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	u = res.(Model)
	res, _ = u.Update(keyRune("b"))
	after := res.(Model)

	if after.logFilter != "a b" {
		t.Errorf("logFilter = %q, want %q (space enables multi-token queries)", after.logFilter, "a b")
	}
}

func TestFilterEnterConfirmsAndKeepsFilter(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2

	u := openFilter(m, "")
	res, _ := u.Update(keyRune("example"))
	u = res.(Model)

	res, _ = u.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	after := res.(Model)

	if after.filterEditing {
		t.Errorf("filterEditing = true, want false after Enter")
	}
	if after.logFilter != "example" {
		t.Errorf("logFilter = %q, want %q (filter stays active)", after.logFilter, "example")
	}
}

func TestFilterEscRestoresPreviousValue(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2
	m.logFilter = "abc"

	u := openFilter(m, "abc")
	res, _ := u.Update(keyRune("d"))
	u = res.(Model)
	if u.logFilter != "abcd" {
		t.Fatalf("precondition: logFilter = %q, want %q", u.logFilter, "abcd")
	}

	res, _ = u.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	after := res.(Model)

	if after.filterEditing {
		t.Errorf("filterEditing = true, want false after Esc")
	}
	if after.logFilter != "abc" {
		t.Errorf("logFilter = %q, want %q (prevFilter restored)", after.logFilter, "abc")
	}
}

func TestFilterEscOnFreshEditClearsFilter(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2

	u := openFilter(m, "")
	res, _ := u.Update(keyRune("junk"))
	u = res.(Model)

	res, _ = u.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	after := res.(Model)

	if after.filterEditing {
		t.Errorf("filterEditing = true, want false after Esc")
	}
	if after.logFilter != "" {
		t.Errorf("logFilter = %q, want empty (prevFilter was empty)", after.logFilter)
	}
}

func TestEscClearsActiveFilterWhenNotEditing(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2
	m.logFilter = "example"

	res, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	after := res.(Model)

	if after.logFilter != "" {
		t.Errorf("logFilter = %q, want empty (Esc clears active filter)", after.logFilter)
	}
	if after.filterEditing {
		t.Errorf("filterEditing = true, want false")
	}
}

func TestEscWithNoFilterIsHarmless(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2

	res, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	after := res.(Model)

	if after.logFilter != "" || after.filterEditing {
		t.Errorf("Esc with no filter should be a no-op, got logFilter=%q filterEditing=%v", after.logFilter, after.filterEditing)
	}
}

func TestSlashWhileEditingIsTypedIntoFilter(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2

	u := openFilter(m, "")
	res, _ := u.Update(keyRune("a/"))
	after := res.(Model)

	if after.logFilter != "a/" {
		t.Errorf("logFilter = %q, want %q ('/' typed literally while editing)", after.logFilter, "a/")
	}
	if !after.filterEditing {
		t.Errorf("filterEditing = false, want still true")
	}
}

func TestModalKeepsPrecedenceOverFilter(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2
	m.modalState = ModalEnteringIP

	res, _ := m.Update(keyRune("/"))
	u := res.(Model)

	if u.filterEditing {
		t.Errorf("filterEditing = true, want false (modal routing wins)")
	}
	if u.modalInput != "/" {
		t.Errorf("modalInput = %q, want %q (key routed to modal input)", u.modalInput, "/")
	}
}

func TestFilterEditingSurvivesTypingAllBoundLetters(t *testing.T) {
	// Every panel-level single-letter binding must be captured as filter
	// text while editing. "?" is intentionally excluded: it is the global
	// help toggle, checked before all routing (see
	// TestHelpKeyWorksWhileFilterEditing).
	for _, k := range []string{"q", "c", "s", "b", "u", "j", "k", "h", "l"} {
		m := minimalModel()
		m.activePanel = 2
		u := openFilter(m, "")

		res, _ := u.Update(keyRune(k))
		after := res.(Model)

		if after.logFilter != k {
			t.Errorf("typing %q: logFilter = %q, want %q", k, after.logFilter, k)
		}
		if !after.filterEditing {
			t.Errorf("typing %q: filterEditing = false, want true", k)
		}
		if after.modalState != ModalIdle {
			t.Errorf("typing %q: modalState = %d, want ModalIdle", k, after.modalState)
		}
	}
}

// TestHelpKeyWorksWhileFilterEditing asserts the global help toggle keeps its
// precedence over filter editing (mirroring modal input states), and that
// dismissing help returns to filter editing with the query intact.
func TestHelpKeyWorksWhileFilterEditing(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2
	u := openFilter(m, "")
	res, _ := u.Update(keyRune("ab"))
	u = res.(Model)

	// "?" opens help even while editing.
	res, _ = u.Update(keyRune("?"))
	withHelp := res.(Model)
	if withHelp.modalState != ModalHelp {
		t.Fatalf("modalState = %d, want ModalHelp ('?' toggles help globally)", withHelp.modalState)
	}

	// "?" again closes help and editing resumes with the query intact.
	res, _ = withHelp.Update(keyRune("?"))
	after := res.(Model)
	if after.modalState != ModalIdle {
		t.Fatalf("modalState = %d, want ModalIdle after closing help", after.modalState)
	}
	if !after.filterEditing {
		t.Errorf("filterEditing = false, want true (editing resumes after help)")
	}
	if after.logFilter != "ab" {
		t.Errorf("logFilter = %q, want %q (query preserved across help)", after.logFilter, "ab")
	}
}

func TestFilterLiveNarrowsWhileTyping(t *testing.T) {
	m := minimalModel()
	m.activePanel = 2
	m.logEntries = filterTestEntries()

	u := openFilter(m, "")
	res, _ := u.Update(keyRune("upload"))
	after := res.(Model)

	visible := after.visibleLogEntries()
	if len(visible) != 1 {
		t.Fatalf("visibleLogEntries() len = %d, want 1 (live filtering while typing)", len(visible))
	}
	if visible[0].ClientIP != "10.0.0.5" {
		t.Errorf("visible[0].ClientIP = %q, want %q", visible[0].ClientIP, "10.0.0.5")
	}
}
