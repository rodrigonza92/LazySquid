package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/rodrigonza92/LazySquid/internal/parser"
	"github.com/rodrigonza92/LazySquid/internal/squid"
	"github.com/rodrigonza92/LazySquid/internal/ssh"
	"github.com/rodrigonza92/LazySquid/internal/ui/panels"
	cryptossh "golang.org/x/crypto/ssh"
)

const maxLogEntries = 500

// Update routes messages and returns the updated model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

		if !m.ready {
			m.ready = true
		}

		// Size the persisted viewport exactly like the render path (view.go
		// grid + panels.RenderLogs) so auto-follow stays anchored.
		m.syncLogViewportSize()

		return m, nil

	case tea.KeyPressMsg:
		// Help key works even when a modal is active
		if key.Matches(msg, Keys.Help) {
			if m.modalState == ModalHelp {
				m.modalState = m.prevModalState
				m.prevModalState = ModalIdle
			} else {
				m.prevModalState = m.modalState
				m.modalState = ModalHelp
			}
			return m, nil
		}

		// If modal is active, handle modal input
		if m.modalState != ModalIdle {
			return m.handleModalKey(msg)
		}

		// If server selector is active, handle selector keys
		if m.showingSelector {
			return m.handleSelectorKey(msg)
		}

		// While the log filter bar is being edited, ALL keys go to the
		// filter. This must precede the main switch below: single-letter
		// bindings (q/c/s/b/u) would otherwise eat typed text.
		if m.filterEditing {
			return m.handleFilterKey(msg)
		}

		// Esc clears the active log filter before any other binding.
		if m.logFilter != "" && key.Matches(msg, Keys.Esc) {
			m.logFilter = ""
			m.syncLogViewportSize()
			return m, nil
		}

		// "/" opens the filter bar when the Logs panel is focused.
		if m.activePanel == 2 && key.Matches(msg, Keys.Filter) {
			m.prevFilter = m.logFilter
			m.filterEditing = true
			m.syncLogViewportSize()
			return m, nil
		}

		// Clear tip on any keypress after reading it
		m.tipMessage = ""

		switch {
		case key.Matches(msg, Keys.Clear):
			m.statsTracker.Reset()
			m.topIPs = nil
			m.topDomains = nil
			return m, nil

		case key.Matches(msg, Keys.Quit):
			// Stop the tailer and metrics ticker before quitting.
			if m.logTailer != nil {
				m.logTailer.Stop()
			}
			if m.metricsTicker != nil {
				m.metricsTicker.Stop()
			}
			m.executor.Close()
			m.stopTailerContext()
			return m, tea.Quit

		case key.Matches(msg, Keys.Tab):
			// Cycle forward through 4 panels.
			m.activePanel = (m.activePanel + 1) % 4
			if m.activePanel == 2 {
				m.logViewport.GotoBottom()
			}
			return m, nil

		case key.Matches(msg, Keys.ShiftTab):
			// Cycle backward through 4 panels.
			m.activePanel = (m.activePanel + 3) % 4
			if m.activePanel == 2 {
				m.logViewport.GotoBottom()
			}
			return m, nil

		case key.Matches(msg, Keys.Search):
			m.modalState = ModalSearchingIP
			m.modalInput = ""
			m.modalErr = ""
			return m, nil

		case key.Matches(msg, Keys.Block):
			m.modalState = ModalEnteringIP
			m.modalInput = ""
			m.modalIP = ""
			m.modalErr = ""
			m.modalDuration = 0
			return m, nil

		case key.Matches(msg, Keys.Unblock):
			if m.activePanel == 3 && len(m.blockedIPs) > 0 {
				idx := m.blockedListCursor
				if idx >= 0 && idx < len(m.blockedIPs) {
					ip := m.blockedIPs[idx].IP
					// REQ-BLK-1: return a Cmd that performs the ACL op and
					// emits UnblockResultMsg; do NOT mutate blockedIPs inline.
					return m, unblockIPCmd(m.aclManager, ip)
				}
			}
			return m, nil

		case key.Matches(msg, Keys.Left, Keys.Right):
			// Switch tabs within Panel 2 (rankings) when focused.
			if m.activePanel == 1 {
				if key.Matches(msg, Keys.Right) {
					m.rankingsTab = 1
				} else {
					m.rankingsTab = 0
				}
			}
			return m, nil

		case key.Matches(msg, Keys.Up, Keys.Down):
			// Navigate within the focused panel.
			if m.activePanel == 2 {
				// Scroll within Panel 3 (logs).
				var cmd tea.Cmd
				if key.Matches(msg, Keys.Up) {
					m.logViewport, cmd = m.logViewport.Update(tea.KeyPressMsg{Code: tea.KeyUp})
				} else {
					m.logViewport, cmd = m.logViewport.Update(tea.KeyPressMsg{Code: tea.KeyDown})
				}
				return m, cmd
			}
			if m.activePanel == 3 && len(m.blockedIPs) > 0 {
				// Navigate within Panel 4 (blocked IPs).
				if key.Matches(msg, Keys.Down) && m.blockedListCursor < len(m.blockedIPs)-1 {
					m.blockedListCursor++
				} else if key.Matches(msg, Keys.Up) && m.blockedListCursor > 0 {
					m.blockedListCursor--
				}
				return m, nil
			}
			return m, nil
		}

	case InitTailerMsg:
		// Local startup: set up tailer on the real model.
		const logPath = "/var/log/squid/access.log"
		const pollInterval = 250 * time.Millisecond

		m.stopTailerContext()
		ctx, cancel := context.WithCancel(context.Background())
		m.tailerCtx = ctx
		m.tailerCancel = cancel
		m.tailerStatus = TailerWaiting

		t := parser.NewTailer(logPath, pollInterval)
		ch, err := t.Start(ctx)
		if err != nil {
			return m, func() tea.Msg { return ErrMsg{Err: err} }
		}
		m.logTailer = t
		m.logEntriesCh = ch

		return m, m.initTailer()

	case SelectServerMsg:
		// W3: capture TOFU first-connect info via the onTOFU hook so a
		// ServerTrustedMsg can be surfaced to the user after the dial.
		var tofuHost string
		var tofuKey cryptossh.PublicKey
		tofuFired := false
		client, err := ssh.ConnectWithTOFU(msg.Server, func(host string, key cryptossh.PublicKey) {
			tofuHost = host
			tofuKey = key
			tofuFired = true
		})
		if err != nil {
			m.selectorErr = fmt.Sprintf("Connection failed: %s", err)
			return m, nil
		}
		m.selectorErr = ""
		// Close old local executor.
		m.executor.Close()
		// Set new SSH executor.
		m.executor = ssh.NewExecutor(client, msg.Server)
		m.serverName = msg.Server.Name
		m.serverUser = msg.Server.User
		m.serverHost = msg.Server.Host
		m.showingSelector = false

		// Create ACLManager with executor and per-server acl_path (or default).
		aclPath := msg.Server.ACLPath
		if aclPath == "" {
			aclPath = squid.ACLPath
		}
		m.aclManager = squid.NewACLManagerWithExecutor(aclPath, m.executor)
		// Reload blocked IPs from the remote server and capture the re-arm
		// cmd for active temporary blocks (REQ-TBP-4).
		m.rearmCmd = m.loadBlockedIPs()

		// Stop old tailer if any.
		if m.logTailer != nil {
			m.logTailer.Stop()
		}

		// Set up remote tailer directly on the real model (not a copy).
		m.stopTailerContext()
		ctx, cancel := context.WithCancel(context.Background())
		m.tailerCtx = ctx
		m.tailerCancel = cancel
		m.tailerStatus = TailerWaiting

		byteCh, err := m.executor.TailFile(ctx, "/var/log/squid/access.log")
		if err != nil {
			return m, func() tea.Msg { return ErrMsg{Err: err} }
		}
		m.logTailer = parser.NewRemoteTailer(ctx, byteCh)
		m.logEntriesCh = m.logTailer.Entries()

		cmds := []tea.Cmd{m.initTailer(), m.initMetricsTicker(), m.fetchMetricsOnce(), m.rearmCmd}
		if tofuFired {
			cmds = append(cmds, serverTrustedCmd(tofuHost, tofuKey))
		}
		return m, tea.Batch(cmds...)

	case LogBatchMsg:
		// Update status on first successful entry.
		if m.tailerStatus != TailerOnline {
			m.tailerStatus = TailerOnline
		}

		// Append the whole batch to the ring buffer, trimming ONCE to
		// maxLogEntries so only the last maxLogEntries survive.
		m.logEntries = append(m.logEntries, msg.Entries...)
		if len(m.logEntries) > maxLogEntries {
			m.logEntries = m.logEntries[len(m.logEntries)-maxLogEntries:]
		}

		// Refresh viewport content once per batch (retained per spec
		// decision #4 / discovery #220): bubbles viewport.SetContent only
		// auto-scrolls to the bottom on shrink, never on growth, so GotoBottom
		// below must read the POST-batch line count to pin auto-follow during
		// ring filling. Moving this call after GotoBottom would anchor the
		// scroll to a stale frame. Once-per-BATCH (vs once-per-ENTRY) is the
		// real amortization win.
		m.updateViewportContent()

		// Mutate stats once per batch under a single write lock.
		m.statsTracker.UpdateBatch(msg.Entries)
		m.topIPs = m.statsTracker.TopIPs(10)
		m.topDomains = m.statsTracker.TopDomains(10)

		// When the log panel is focused, auto-scroll once per batch.
		if m.activePanel == 2 {
			m.logViewport.GotoBottom()
		}

		// Re-queue the next batch read from the tailer channel.
		return m, m.logTailerCmd()

	case SquidMetricsMsg:
		m.squidMetrics.status = msg.Status
		m.squidMetrics.pid = msg.PID
		m.squidMetrics.cpuPercent = msg.CPUPercent
		m.squidMetrics.ramMB = msg.RAMMB
		m.squidMetrics.hitRatio = msg.HitRatio
		m.squidMetrics.reqPerSec = msg.ReqPerSec
		m.squidMetrics.cpuAvailable = msg.CPUAvailable
		m.squidMetrics.ramAvailable = msg.RAMAvailable
		m.squidMetrics.hitRatioAvailable = msg.HitRatioAvailable
		m.squidMetrics.reqPerSecAvailable = msg.ReqPerSecAvailable
		// Re-queue the ticker for the next cycle.
		return m, m.initMetricsTicker()

	case ErrMsg:
		// Non-fatal error: remain in waiting state.
		m.tailerStatus = TailerWaiting
		return m, nil

	case BlockResultMsg:
		if msg.Success {
			blockType := "Permanent"
			var expiresAt time.Time
			if m.modalDuration > 0 {
				blockType = "Temporary"
				expiresAt = time.Now().Add(time.Duration(m.modalDuration) * time.Minute)
			}
			m.blockedIPs = append(m.blockedIPs, squid.BlockedIP{
				IP:        m.modalIP,
				BlockType: blockType,
				ExpiresAt: expiresAt,
			})

			m.tipMessage = "✓ IP blocked! Run 'sudo squid -k reconfigure' to apply"

			duration := m.modalDuration
			ip := m.modalIP
			m.modalState = ModalIdle
			m.modalInput = ""
			m.modalIP = ""
			m.modalDuration = 0
			m.modalErr = ""

			if blockType == "Temporary" && duration > 0 {
				return m, m.startUnblockTimer(ip, duration)
			}
			return m, nil
		}
		m.modalErr = msg.Message
		m.modalState = ModalEnteringIP
		return m, nil

	case UnblockResultMsg:
		// REQ-BLK-2: mutate blockedIPs only on success; on error surface
		// the failure via tipMessage and leave blockedIPs untouched.
		if msg.Err != nil {
			m.tipMessage = "✗ Unblock failed: " + msg.Err.Error()
			return m, nil
		}
		for i, bip := range m.blockedIPs {
			if bip.IP == msg.IP {
				m.blockedIPs = append(m.blockedIPs[:i], m.blockedIPs[i+1:]...)
				break
			}
		}
		if m.blockedListCursor >= len(m.blockedIPs) {
			m.blockedListCursor = len(m.blockedIPs) - 1
		}
		if m.blockedListCursor < 0 {
			m.blockedListCursor = 0
		}
		m.tipMessage = "✓ IP unblocked! Run 'sudo squid -k reconfigure' to apply"
		return m, nil

	case ServerTrustedMsg:
		// W3: surface the TOFU "trusted host (first connection)" warning so
		// the user is informed a new host key was pinned to known_hosts.
		m.tipMessage = fmt.Sprintf(
			"Trusted host %s (first connection, key %s added to known_hosts)",
			msg.Host, msg.KeyFingerprint,
		)
		return m, nil
	}

	return m, nil
}

// handleSelectorKey processes key presses when the server selector is shown.
func (m Model) handleSelectorKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, Keys.Up):
		if m.selectorCursor > 0 {
			m.selectorCursor--
		}
		return m, nil

	case key.Matches(msg, Keys.Down):
		maxIdx := len(m.servers) // 0 = localhost only, N servers = N options
		if m.selectorCursor < maxIdx {
			m.selectorCursor++
		}
		return m, nil

	case key.Matches(msg, Keys.Enter):
		m.selectorErr = ""
		if m.selectorCursor == 0 {
			// Localhost selected — set up local tailer on the real model.
			m.showingSelector = false
			m.serverName = "localhost"
			m.serverUser = ""
			m.serverHost = ""

			const logPath = "/var/log/squid/access.log"
			const pollInterval = 250 * time.Millisecond

			m.stopTailerContext()
			ctx, cancel := context.WithCancel(context.Background())
			m.tailerCtx = ctx
			m.tailerCancel = cancel
			m.tailerStatus = TailerWaiting

			t := parser.NewTailer(logPath, pollInterval)
			ch, err := t.Start(ctx)
			if err != nil {
				return m, func() tea.Msg { return ErrMsg{Err: err} }
			}
			m.logTailer = t
			m.logEntriesCh = ch

			return m, tea.Batch(m.initTailer(), m.initMetricsTicker(), m.fetchMetricsOnce())
		}
		// SSH server selected.
		idx := m.selectorCursor - 1
		if idx >= 0 && idx < len(m.servers) {
			return m, func() tea.Msg {
				return SelectServerMsg{Server: m.servers[idx]}
			}
		}
		return m, nil

	case key.Matches(msg, Keys.Quit):
		if m.logTailer != nil {
			m.logTailer.Stop()
		}
		if m.metricsTicker != nil {
			m.metricsTicker.Stop()
		}
		m.executor.Close()
		m.stopTailerContext()
		return m, tea.Quit
	}

	return m, nil
}

// updateViewportContent rebuilds the viewport content from the VISIBLE log
// entries (ring buffer narrowed by the active filter via
// m.visibleLogEntries()), keeping the raw update path consistent with the
// colorized render path.
func (m *Model) updateViewportContent() {
	entries := m.visibleLogEntries()
	if len(entries) == 0 {
		if m.logFilter != "" {
			m.logViewport.SetContent(fmt.Sprintf("no matches for %q", m.logFilter))
		} else {
			m.logViewport.SetContent("Waiting for log data...")
		}
		return
	}

	// Build the content string from the ring buffer.
	// Each entry is rendered in its raw form; color coding is applied
	// by the panel renderer (logs.go).
	var content string
	for _, entry := range entries {
		content += entry.Raw + "\n"
	}
	m.logViewport.SetContent(content)
}

// handleModalKey processes key presses when a modal is active.
func (m Model) handleModalKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch m.modalState {
	case ModalHelp:
		switch {
		case key.Matches(msg, Keys.Esc), key.Matches(msg, Keys.Quit), key.Matches(msg, Keys.Enter):
			m.modalState = m.prevModalState
			m.prevModalState = ModalIdle
		}
		return m, nil
	case ModalEnteringIP:
		switch {
		case key.Matches(msg, Keys.Esc):
			m.modalState = ModalIdle
			m.modalInput = ""
			m.modalErr = ""

		case key.Matches(msg, Keys.Enter):
			ip := strings.TrimSpace(m.modalInput)
			if !isValidIPv4(ip) {
				m.modalErr = "Invalid IP address"
				return m, nil
			}
			// Check if already blocked
			for _, bip := range m.blockedIPs {
				if bip.IP == ip {
					m.modalErr = "IP already blocked"
					return m, nil
				}
			}
			m.modalIP = ip
			m.modalState = ModalChoosingType
			m.modalErr = ""

		case msg.Code == tea.KeyBackspace:
			if len(m.modalInput) > 0 {
				m.modalInput = m.modalInput[:len(m.modalInput)-1]
			}

		default:
			if msg.Text != "" {
				m.modalInput += msg.Text
			}
		}

	case ModalChoosingType:
		switch {
		case key.Matches(msg, Keys.Esc):
			m.modalState = ModalIdle

		case key.Matches(msg, Keys.Enter):
			// Permanent block — execute immediately
			m.modalDuration = 0
			m.modalState = ModalExecuting
			return m, m.executeBlock()

		case key.Matches(msg, Keys.Block):
			// Temporary block — choose duration
			m.modalState = ModalEnteringDuration
			m.modalInput = "30"
		}

	case ModalSearchingIP:
		switch {
		case key.Matches(msg, Keys.Esc):
			m.modalState = ModalIdle
			m.modalInput = ""
			m.modalErr = ""

		case key.Matches(msg, Keys.Enter):
			ip := strings.TrimSpace(m.modalInput)
			if !isValidIPv4(ip) {
				m.modalErr = "Invalid IP address"
				return m, nil
			}
			m.searchIP = ip
			m.modalState = ModalIPDetail
			m.modalErr = ""

		case msg.Code == tea.KeyBackspace:
			if len(m.modalInput) > 0 {
				m.modalInput = m.modalInput[:len(m.modalInput)-1]
			}

		default:
			if msg.Text != "" {
				m.modalInput += msg.Text
			}
		}

	case ModalIPDetail:
		switch {
		case key.Matches(msg, Keys.Esc):
			m.modalState = ModalIdle
			m.searchIP = ""

		case key.Matches(msg, Keys.Block):
			// Pre-fill the block modal with this IP.
			m.modalIP = m.searchIP
			m.modalState = ModalChoosingType
			m.modalErr = ""

		case key.Matches(msg, Keys.Unblock):
			// REQ-BLK-1: return a Cmd that performs the ACL op and emits
			// UnblockResultMsg; do NOT mutate blockedIPs inline.
			ip := m.searchIP
			m.modalState = ModalIdle
			m.searchIP = ""
			return m, unblockIPCmd(m.aclManager, ip)
		}

	case ModalEnteringDuration:
		switch {
		case key.Matches(msg, Keys.Esc):
			m.modalState = ModalChoosingType

		case key.Matches(msg, Keys.Enter):
			if m.modalInput == "" {
				m.modalInput = "30"
			}
			dur := 0
			for _, r := range m.modalInput {
				dur = dur*10 + int(r-'0')
			}
			if dur <= 0 {
				dur = 30
			}
			m.modalDuration = dur
			m.modalState = ModalExecuting
			return m, m.executeBlock()

		case msg.Code == tea.KeyBackspace:
			if len(m.modalInput) > 0 {
				m.modalInput = m.modalInput[:len(m.modalInput)-1]
			}

		default:
			if msg.Text != "" {
				for _, r := range msg.Text {
					if r >= '0' && r <= '9' {
						m.modalInput += string(r)
					}
				}
			}
		}
	}

	return m, nil
}

// executeBlock returns a tea.Cmd that adds the modal IP to the ACL with the
// chosen block type/expiry, persisting both the ACL and sidecar meta.json
// (REQ-TBP-1).
func (m Model) executeBlock() tea.Cmd {
	ip := m.modalIP
	duration := m.modalDuration
	return func() tea.Msg {
		blockType := squid.BlockPermanent
		var expiresAt *time.Time
		if duration > 0 {
			t := time.Now().Add(time.Duration(duration) * time.Minute)
			expiresAt = &t
			blockType = squid.BlockTemporary
		}
		err := m.aclManager.AddIPWithType(ip, blockType, expiresAt)
		if err != nil {
			return BlockResultMsg{Success: false, Message: err.Error()}
		}
		return BlockResultMsg{Success: true, Message: "IP blocked: " + ip}
	}
}

// unblockIPCmd returns a tea.Cmd that removes ip from the ACL and emits an
// UnblockResultMsg carrying the IP and any error. The model only mutates
// blockedIPs when Update receives the resulting msg (REQ-BLK-1, REQ-BLK-2).
func unblockIPCmd(mgr *squid.ACLManager, ip string) tea.Cmd {
	return func() tea.Msg {
		err := mgr.RemoveIP(ip)
		return UnblockResultMsg{IP: ip, Err: err}
	}
}

// serverTrustedCmd builds a tea.Cmd that emits a ServerTrustedMsg carrying the
// host and the SHA256 fingerprint of the TOFU-pinned key, so the Bubbletea
// loop can surface a "trusted host (first connection)" reminder (W3 fix).
func serverTrustedCmd(host string, key cryptossh.PublicKey) tea.Cmd {
	return func() tea.Msg {
		return ServerTrustedMsg{Host: host, KeyFingerprint: cryptossh.FingerprintSHA256(key)}
	}
}

// startUnblockTimer returns a tea.Cmd that waits for the given duration
// and then removes the IP from the ACL, emitting an UnblockResultMsg that
// carries any error. This mirrors rearmUnblockTimer so an auto-unblock
// failure is surfaced to the UI (tipMessage) instead of being swallowed,
// and the IP is left in blockedIPs until the user retries (W2 fix).
// The Update handler for UnblockResultMsg mutates blockedIPs on success
// and sets the error tip on failure.
func (m Model) startUnblockTimer(ip string, minutes int) tea.Cmd {
	return func() tea.Msg {
		m.clock.Sleep(time.Duration(minutes) * time.Minute)
		err := m.aclManager.RemoveIP(ip)
		return UnblockResultMsg{IP: ip, Err: err}
	}
}

// isValidIPv4 checks whether the given string is a valid IPv4 address.
func isValidIPv4(ip string) bool {
	return squid.IsValidIPv4(ip)
}

// filterEntriesByIP returns log entries matching the given client IP.
func filterEntriesByIP(entries []parser.LogEntry, ip string) []parser.LogEntry {
	var result []parser.LogEntry
	for _, e := range entries {
		if e.ClientIP == ip {
			result = append(result, e)
		}
	}
	return result
}

// handleFilterKey processes key presses while the log filter bar is being
// edited. It mirrors the hand-rolled modal input approach in handleModalKey:
// KeyRunes (and KeySpace) append to the query, Backspace removes the last
// rune, Enter confirms (filter stays active, live filtering continues), and
// Esc cancels editing by restoring the pre-edit filter value.
func (m Model) handleFilterKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, Keys.Esc):
		m.logFilter = m.prevFilter
		m.filterEditing = false
		m.syncLogViewportSize()

	case key.Matches(msg, Keys.Enter):
		m.filterEditing = false
		m.syncLogViewportSize()

	case msg.Code == tea.KeyBackspace:
		if len(m.logFilter) > 0 {
			m.logFilter = m.logFilter[:len(m.logFilter)-1]
		}

	default:
		// Printable keys (including space) arrive in Key.Text; append them
		// so single-character and multi-token queries work.
		if msg.Text != "" {
			m.logFilter += msg.Text
		}
	}

	return m, nil
}

// syncLogViewportSize resizes the persisted log viewport to exactly the
// dimensions the render path draws: width colW-2 (floored at 1 so tiny
// terminals below the render minimum stay sane) and height
// panels.LogViewportHeight(rowH, filterBarVisible) for the gridLayout of
// the current terminal size. GotoBottom pins YOffset against this persisted
// height, so it must agree with RenderLogs or the newest entries fall below
// the visible window. When the height changes while the Logs panel is
// focused, the viewport re-anchors to the bottom only if it was following
// the tail (at the bottom before the change); a user who scrolled up keeps
// the reading position. Content is deliberately NOT refreshed here: that
// stays with the LogBatchMsg handler's updateViewportContent -> GotoBottom
// ordering.
func (m *Model) syncLogViewportSize() {
	colW, rowH := gridLayout(m.width, m.height)
	newHeight := panels.LogViewportHeight(rowH, m.logFilter != "" || m.filterEditing)
	heightChanged := newHeight != m.logViewport.Height()
	// Capture whether the viewport was following the tail BEFORE changing the
	// height, since AtBottom depends on the current height.
	wasAtBottom := m.logViewport.AtBottom()
	m.logViewport.SetWidth(max(colW-2, 1))
	m.logViewport.SetHeight(newHeight)
	if heightChanged && m.activePanel == 2 && wasAtBottom {
		m.logViewport.GotoBottom()
	}
}

// stopTailerContext cancels the active tailer context (if any) so the previous
// tailer's goroutines can exit before a new tailer replaces it or the program
// quits.
func (m *Model) stopTailerContext() {
	if m.tailerCancel != nil {
		m.tailerCancel()
		m.tailerCancel = nil
	}
}
