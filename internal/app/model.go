package app

import (
	"context"
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/rodrigonza92/LazySquid/config"
	"github.com/rodrigonza92/LazySquid/internal/parser"
	"github.com/rodrigonza92/LazySquid/internal/squid"
	"github.com/rodrigonza92/LazySquid/internal/ssh"
	"github.com/rodrigonza92/LazySquid/internal/stats"
)

// ModalState tracks the IP blocking modal flow.
type ModalState int

const (
	ModalIdle ModalState = iota
	ModalEnteringIP
	ModalChoosingType
	ModalEnteringDuration
	ModalExecuting
	ModalHelp
	ModalSearchingIP
	ModalIPDetail
)

// BlockResultMsg carries the result of a block operation.
type BlockResultMsg struct {
	Success bool
	Message string
}

// UnblockResultMsg carries the result of an unblock operation (REQ-BLK-1).
// The block/unblock commands return a tea.Cmd that emits this msg instead of
// mutating model state inline; the Update loop mutates blockedIPs only after
// a successful result (REQ-BLK-2).
type UnblockResultMsg struct {
	IP  string
	Err error
}

// ServerTrustedMsg is emitted after a successful first-connect (TOFU) so the
// UI can surface a "trusted host (first connection)" reminder in tipMessage.
// Carrying the SHA256 fingerprint lets the user verify the pinned key (W3 fix).
type ServerTrustedMsg struct {
	Host           string
	KeyFingerprint string
}

// LogBatchMsg wraps a batch of parsed log entries as a tea.Msg for the
// Bubbletea event loop. A batch carries between 1 and maxBatch entries drained
// from the tailer channel in a single round-trip; a single entry is simply a
// batch of length 1.
type LogBatchMsg struct {
	Entries []parser.LogEntry
}

// ErrMsg wraps a non-fatal error to display in the UI.
type ErrMsg struct {
	Err error
}

// SquidMetricsMsg carries real-time Squid metrics from the polling goroutine.
type SquidMetricsMsg struct {
	Status     string
	PID        int32
	CPUPercent float64
	RAMMB      float64
	HitRatio   float64
	ReqPerSec  float64
	// Availability flags distinguish a real zero sample from unknown data.
	CPUAvailable       bool
	RAMAvailable       bool
	HitRatioAvailable  bool
	ReqPerSecAvailable bool
}

// InitTailerMsg is sent during Init() to set up the local tailer on the real model.
type InitTailerMsg struct{}

// SelectServerMsg is sent when the user selects a server from the selector.
type SelectServerMsg struct {
	Server ssh.ServerConfig
}

// TailerStatus represents the current state of the log tailer.
type TailerStatus int

const (
	TailerOffline TailerStatus = iota
	TailerWaiting
	TailerOnline
)

// Model is the flat Bubbletea model driving the TUI.
type Model struct {
	// activePanel is the currently focused panel index:
	// 0 = metrics, 1 = rankings, 2 = logs, 3 = blocked
	activePanel int

	// Terminal dimensions from WindowSizeMsg.
	width  int
	height int

	// ready becomes true after the first WindowSizeMsg.
	ready bool

	// logViewport is the bubbles/viewport component for Panel 3.
	logViewport viewport.Model

	// rankingsTab tracks which tab is active in Panel 2:
	// 0 = Top IPs, 1 = Top Domains.
	rankingsTab int

	// logEntries is a ring buffer of parsed log entries (max 500).
	logEntries []parser.LogEntry

	// logFilter is the active Logs panel filter query ("" when inactive).
	logFilter string

	// filterEditing is true while the user is typing in the filter bar.
	filterEditing bool

	// prevFilter holds the filter value before entering edit mode so Esc
	// can restore it (cancel semantics).
	prevFilter string

	// logTailer controls the background goroutine tailing the access log.
	logTailer *parser.Tailer

	// logEntriesCh receives parsed entries from the tailer goroutine.
	logEntriesCh <-chan parser.LogEntry

	// tailerCtx and tailerCancel control the tailer lifecycle.
	tailerCtx    context.Context
	tailerCancel context.CancelFunc

	// tailerStatus indicates whether the tailer is online, waiting, or offline.
	tailerStatus TailerStatus

	// statsTracker aggregates traffic statistics by IP and domain.
	statsTracker *stats.StatsTracker

	// topIPs is the cached top 10 IPs by traffic (updated on each new entry).
	topIPs []stats.TrafficEntry

	// topDomains is the cached top 10 domains by traffic (updated on each new entry).
	topDomains []stats.TrafficEntry

	// squidMetrics holds the latest metrics from squidclient + gopsutil.
	squidMetrics struct {
		status             string
		pid                int32
		cpuPercent         float64
		ramMB              float64
		hitRatio           float64
		reqPerSec          float64
		cpuAvailable       bool
		ramAvailable       bool
		hitRatioAvailable  bool
		reqPerSecAvailable bool
	}

	// metricsTicker controls periodic squid metrics polling.
	metricsTicker    *time.Ticker
	metricsTickerCtx context.Context

	// IP blocking
	aclManager        *squid.ACLManager
	blockedIPs        []squid.BlockedIP
	modalState        ModalState
	modalInput        string // IP or duration input text
	modalIP           string // IP being blocked (preserved during duration input)
	modalDuration     int    // minutes for temporary block
	modalErr          string // error message in modal
	blockedListCursor int    // selection in Panel 4

	// SSH/Remote
	executor        squid.Executor // current executor (local or SSH)
	servers         []ssh.ServerConfig
	serverName      string // display name, "localhost" by default
	showingSelector bool   // show server selector on startup
	selectorCursor  int
	selectorErr     string // error message in the server selector

	// IP search detail state
	searchIP string // searched IP (computed live on render)

	// Server identity
	serverUser string // SSH user (empty for localhost)
	serverHost string // SSH host (empty for localhost)

	// Modal help
	prevModalState ModalState // state to restore after dismissing help

	// Tip message — shown after block/unblock to remind about reconfigure
	tipMessage string

	// rearmCmd holds the startup re-arm command produced by loadBlockedIPs
	// for active temporary blocks; it is batched into Init() so the timers
	// fire inside the Bubbletea loop (REQ-TBP-4).
	rearmCmd tea.Cmd

	// clock is the seam used for time reads and Sleep in timer paths.
	// Defaults to realClock in both production constructors; tests override
	// it with a fakeClock to drive timer expiry synchronously
	// (testing/fake-clock-seam).
	clock Clock
}

// New creates a new Model with default state.
func New() Model {
	return newWithConfigPath("")
}

// newWithConfigPath creates a Model, loading servers from the given path. An
// empty path delegates to config.LoadServers() (reads ~/.config/lazysquid/
// servers.yaml). A non-empty path is passed to config.LoadServersFromPath,
// which lets tests inject a config file without touching the real home dir.
//
// Load errors are surfaced on m.selectorErr and force the server selector
// open so the user is notified their config is malformed —instead of silently
// falling back to localhost mode (W1 fix).
func newWithConfigPath(configPath string) Model {
	vp := viewport.New(viewport.WithWidth(10), viewport.WithHeight(10))
	vp.SetContent("Waiting for log data...")

	var servers []ssh.ServerConfig
	var loadErr error
	if configPath == "" {
		servers, loadErr = config.LoadServers()
	} else {
		servers, loadErr = config.LoadServersFromPath(configPath)
	}

	m := Model{
		activePanel:      0,
		rankingsTab:      0,
		logViewport:      vp,
		tailerStatus:     TailerOffline,
		statsTracker:     stats.New(),
		metricsTickerCtx: context.Background(),
		aclManager:       squid.NewACLManager(squid.ACLPath),
		modalState:       ModalIdle,
		executor:         squid.NewLocalExecutor(),
		servers:          servers,
		serverName:       "localhost",
		showingSelector:  len(servers) > 0,
		clock:            newClock(),
	}

	// Surface a config load error instead of silently dropping into localhost
	// mode. Force the selector open so the error is visible to the user.
	if loadErr != nil {
		m.selectorErr = loadErr.Error()
		m.showingSelector = true
	}

	m.rearmCmd = m.loadBlockedIPs()
	return m
}

// Init returns the initial commands for the program.
func (m Model) Init() tea.Cmd {
	if m.showingSelector {
		return nil // Wait for server selection
	}
	// Defer tailer setup to Update via InitTailerMsg so m.logEntriesCh is
	// set on the real model (not a copy). Batch the startup re-arm cmd for
	// active temporary blocks (REQ-TBP-4).
	cmds := []tea.Cmd{
		func() tea.Msg { return InitTailerMsg{} },
		m.initMetricsTicker(),
		m.fetchMetricsOnce(),
	}
	if m.rearmCmd != nil {
		cmds = append(cmds, m.rearmCmd)
	}
	return tea.Batch(cmds...)
}

// initTailer returns a tea.Cmd that reads one entry from m.logEntriesCh.
// m.logEntriesCh MUST be set before calling this (call setupRemoteTailer or
// setupLocalTailer first).
func (m Model) initTailer() tea.Cmd {
	return m.logTailerCmd()
}

// formatTailerStatus returns a human-readable string for the current tailer state.
func (m Model) formatTailerStatus() string {
	switch m.tailerStatus {
	case TailerOnline:
		return "Online"
	case TailerWaiting:
		return "Waiting for log..."
	default:
		return "Offline"
	}
}

// maxBatch caps how many entries one round-trip of logTailerCmd drains from
// the tailer channel. It is a consumer-side concern (not parser), tuned — like
// entriesBuffer — to amortize the per-batch work (ring append+trim, stats
// mutation, ranking recompute, viewport auto-scroll). One batch of up to 256
// entries costs a bounded few ms and drains a 2000-buffer in ~8 round-trips.
const maxBatch = 256

// logTailerCmd returns a tea.Cmd that blocks on the first receive from the
// tailer channel (zero CPU when idle), then non-blocking drains up to
// maxBatch entries, returning one LogBatchMsg with 1 <= len <= maxBatch.
// When the channel is closed it returns nil (no re-queue). Block-on-first
// keeps idle CPU at zero; the non-blocking drain batches the per-entry work.
//
// Control flow: the `!ok` and `default` branches `return` (not `break`),
// because a bare `break` would only exit the `select`, busy-looping the
// surrounding `for`. A mid-batch close returns the partial batch.
func (m Model) logTailerCmd() tea.Cmd {
	return func() tea.Msg {
		first, ok := <-m.logEntriesCh
		if !ok {
			return nil // closed before any entry -> stop re-queue
		}
		buf := make([]parser.LogEntry, 0, maxBatch)
		buf = append(buf, first)
		for len(buf) < maxBatch {
			select {
			case e, ok := <-m.logEntriesCh:
				if !ok {
					return LogBatchMsg{Entries: buf} // closed mid-batch -> partial
				}
				buf = append(buf, e)
			default:
				return LogBatchMsg{Entries: buf} // no more ready -> drained
			}
		}
		return LogBatchMsg{Entries: buf} // exactly maxBatch
	}
}

// initMetricsTicker starts (or restarts) a 10-second metrics polling ticker.
func (m Model) initMetricsTicker() tea.Cmd {
	if m.metricsTicker != nil {
		m.metricsTicker.Stop()
	}
	m.metricsTicker = time.NewTicker(10 * time.Second)
	return func() tea.Msg {
		<-m.metricsTicker.C
		return m.collectMetrics()
	}
}

// fetchMetricsOnce returns a fire-once command that collects metrics immediately.
func (m Model) fetchMetricsOnce() tea.Cmd {
	return func() tea.Msg {
		return m.collectMetrics()
	}
}

// collectMetrics fetches squid metrics using the current executor.
func (m Model) collectMetrics() SquidMetricsMsg {
	mgrInfo, mgrErr := squid.FetchMgrInfoWithExecutor(m.executor)
	sysStats := squid.FetchSystemStatsWithExecutor(m.executor)

	msg := SquidMetricsMsg{
		Status:             sysStats.Status,
		PID:                sysStats.PID,
		CPUPercent:         sysStats.CPUPercent,
		RAMMB:              sysStats.RAMMB,
		CPUAvailable:       sysStats.CPUAvailable,
		RAMAvailable:       sysStats.RAMAvailable,
		HitRatioAvailable:  false,
		ReqPerSecAvailable: false,
	}
	if mgrErr == nil && mgrInfo != nil {
		msg.HitRatio = mgrInfo.HitRatio
		msg.ReqPerSec = mgrInfo.ReqPerSec
		msg.HitRatioAvailable = true
		msg.ReqPerSecAvailable = true
		// For remote executors, gopsutil can't read the remote PID, so use
		// CPU/RAM from squidclient mgr:info instead.
		if !msg.CPUAvailable || mgrInfo.CPUPercent > 0 {
			msg.CPUPercent = mgrInfo.CPUPercent
		}
		if !msg.RAMAvailable || mgrInfo.RAMMB > 0 {
			msg.RAMMB = mgrInfo.RAMMB
		}
		msg.CPUAvailable = true
		msg.RAMAvailable = true
	}
	return msg
}

// loadBlockedIPs loads existing blocked IPs (with type/expiry) from the ACL
// file and its sidecar meta.json, prunes expired temporary blocks (syncing
// the ACL + sidecar to disk), seeds m.blockedIPs, and returns a tea.Cmd that
// re-arms an unblock timer for each still-active temporary block
// (REQ-TBP-3, REQ-TBP-4).
func (m *Model) loadBlockedIPs() tea.Cmd {
	ips, err := m.aclManager.LoadIPsWithMeta()
	if err != nil {
		m.blockedIPs = nil
		return nil
	}
	m.blockedIPs = ips

	now := m.clock.Now()
	var cmds []tea.Cmd
	for _, b := range m.blockedIPs {
		if b.BlockType == squid.BlockTemporary && !b.ExpiresAt.IsZero() && b.ExpiresAt.After(now) {
			cmds = append(cmds, m.rearmUnblockTimer(b.IP, b.ExpiresAt))
		}
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}

// rearmUnblockTimer returns a tea.Cmd that sleeps until expiresAt, removes the
// IP from the ACL, and emits an UnblockResultMsg so the Bubbletea loop can
// remove it from blockedIPs (REQ-TBP-4). The sleep goes through m.clock so
// tests can drive expiry synchronously via a fakeClock
// (testing/fake-clock-seam).
func (m Model) rearmUnblockTimer(ip string, expiresAt time.Time) tea.Cmd {
	return func() tea.Msg {
		if d := expiresAt.Sub(m.clock.Now()); d > 0 {
			m.clock.Sleep(d)
		}
		err := m.aclManager.RemoveIP(ip)
		return UnblockResultMsg{IP: ip, Err: err}
	}
}
