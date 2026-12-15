package squid

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

const (
	ACLPath       = "/etc/squid/lazysquid_blocked_ips.acl"
	SquidConfPath = "/etc/squid/squid.conf"
)

// Block types recorded in the sidecar meta.json.
const (
	BlockPermanent = "Permanent"
	BlockTemporary = "Temporary"
	sidecarSuffix  = ".meta.json"
)

// BlockedIP represents a blocked IP with metadata for the UI.
type BlockedIP struct {
	IP        string
	BlockType string // BlockPermanent or BlockTemporary
	ExpiresAt time.Time
}

// BlockMeta is the per-IP metadata persisted in the sidecar
// `<aclPath>.meta.json` so temporary blocks survive restarts (REQ-TBP-1).
type BlockMeta struct {
	Type      string     `json:"type"`                // BlockPermanent | BlockTemporary
	ExpiresAt *time.Time `json:"expiresAt,omitempty"` // nil for Permanent
}

// ACLManager handles reading and writing the Squid blocked IPs ACL file plus
// its sidecar meta.json that records block type/expiry.
type ACLManager struct {
	mu       sync.Mutex
	path     string
	executor Executor
}

// NewACLManager creates a new ACLManager using the local executor.
func NewACLManager(path string) *ACLManager {
	return &ACLManager{path: path, executor: NewLocalExecutor()}
}

// NewACLManagerWithExecutor creates a new ACLManager with the given executor.
func NewACLManagerWithExecutor(path string, exec Executor) *ACLManager {
	return &ACLManager{path: path, executor: exec}
}

// AddIP appends a Permanent IP to the ACL file (and sidecar).
func (m *ACLManager) AddIP(ip string) error {
	return m.AddIPWithType(ip, BlockPermanent, nil)
}

// AddIPWithType appends an IP to the ACL file with the given block type and
// optional expiry, persisting both the ACL and the sidecar meta.json
// (REQ-TBP-1). blockType must be BlockPermanent or BlockTemporary; a
// Temporary block SHOULD carry a non-nil expiresAt.
func (m *ACLManager) AddIPWithType(ip, blockType string, expiresAt *time.Time) error {
	if !IsValidIPv4(ip) {
		return fmt.Errorf("invalid IP address: %s", ip)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	ips, err := m.loadIPs()
	if err != nil {
		return err
	}
	for _, existing := range ips {
		if existing == ip {
			return fmt.Errorf("IP %s is already blocked", ip)
		}
	}

	ips = append(ips, ip)
	if err := m.writeIPs(ips); err != nil {
		return err
	}

	meta, err := m.loadMeta()
	if err != nil {
		return err
	}
	if meta == nil {
		meta = map[string]BlockMeta{}
	}
	meta[ip] = BlockMeta{Type: blockType, ExpiresAt: expiresAt}
	return m.saveMeta(meta)
}

// RemoveIP removes an IP from the ACL file and the sidecar.
func (m *ACLManager) RemoveIP(ip string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	ips, err := m.loadIPs()
	if err != nil {
		return err
	}

	found := false
	filtered := make([]string, 0, len(ips))
	for _, existing := range ips {
		if existing == ip {
			found = true
		} else {
			filtered = append(filtered, existing)
		}
	}
	if !found {
		return fmt.Errorf("IP %s is not in the block list", ip)
	}

	if err := m.writeIPs(filtered); err != nil {
		return err
	}

	// Drop the entry from the sidecar too.
	meta, err := m.loadMeta()
	if err != nil {
		return err
	}
	if _, ok := meta[ip]; ok {
		delete(meta, ip)
		return m.saveMeta(meta)
	}
	return nil
}

// LoadIPs returns all currently blocked IPs from the ACL file.
func (m *ACLManager) LoadIPs() ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loadIPs()
}

// LoadIPsWithMeta returns all currently blocked IPs with their persisted
// block type/expiry. Expired temporary blocks are pruned from both the ACL
// and the sidecar on load (REQ-TBP-3). A missing sidecar is treated as "all
// blocks are Permanent" and does not error (REQ-TBP-2).
func (m *ACLManager) LoadIPsWithMeta() ([]BlockedIP, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	ips, err := m.loadIPs()
	if err != nil {
		return nil, err
	}
	meta, err := m.loadMeta()
	if err != nil {
		return nil, err
	}

	now := time.Now()
	var kept []string
	result := make([]BlockedIP, 0, len(ips))
	pruned := false
	for _, ip := range ips {
		mEntry, ok := meta[ip]
		// Missing sidecar entry ⇒ Permanent (backward compat, REQ-TBP-2).
		if !ok {
			mEntry = BlockMeta{Type: BlockPermanent}
		}
		// Prune expired temps.
		if mEntry.Type == BlockTemporary && mEntry.ExpiresAt != nil && mEntry.ExpiresAt.Before(now) {
			pruned = true
			delete(meta, ip)
			continue
		}
		kept = append(kept, ip)
		var expiresAt time.Time
		if mEntry.ExpiresAt != nil {
			expiresAt = *mEntry.ExpiresAt
		}
		result = append(result, BlockedIP{
			IP:        ip,
			BlockType: mEntry.Type,
			ExpiresAt: expiresAt,
		})
	}

	// If any expired temp was pruned, sync the pruned ACL + sidecar to disk.
	if pruned {
		if err := m.writeIPs(kept); err != nil {
			return nil, err
		}
		if err := m.saveMeta(meta); err != nil {
			return nil, err
		}
	}

	return result, nil
}

// metaPath returns the sidecar path derived from the ACL path.
func (m *ACLManager) metaPath() string {
	return m.path + sidecarSuffix
}

// loadMeta reads the sidecar meta.json. A missing sidecar returns an empty
// (non-nil) map and no error, so callers can treat absent entries as
// Permanent (REQ-TBP-2).
func (m *ACLManager) loadMeta() (map[string]BlockMeta, error) {
	data, err := m.executor.ReadFile(m.metaPath())
	if err != nil {
		if errors.Is(err, ErrFileNotFound) {
			return map[string]BlockMeta{}, nil
		}
		return nil, fmt.Errorf("failed to read sidecar: %w", err)
	}
	if len(data) == 0 {
		return map[string]BlockMeta{}, nil
	}
	var meta map[string]BlockMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, fmt.Errorf("failed to parse sidecar: %w", err)
	}
	if meta == nil {
		meta = map[string]BlockMeta{}
	}
	return meta, nil
}

// saveMeta atomically writes the sidecar meta.json mirroring WriteFile's
// atomic tmp+rename semantics.
func (m *ACLManager) saveMeta(meta map[string]BlockMeta) error {
	if meta == nil {
		meta = map[string]BlockMeta{}
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal sidecar: %w", err)
	}
	if err := m.executor.WriteFile(m.metaPath(), data); err != nil {
		return fmt.Errorf("failed to write sidecar: %w", err)
	}
	return nil
}

// loadIPs reads IPs from the ACL file via executor (internal, no lock).
func (m *ACLManager) loadIPs() ([]string, error) {
	data, err := m.executor.ReadFile(m.path)
	if err != nil {
		if errors.Is(err, ErrFileNotFound) {
			return []string{}, nil
		}
		return nil, err
	}

	var ips []string
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		ips = append(ips, line)
	}
	return ips, scanner.Err()
}

// writeIPs writes IPs to the ACL file via executor (internal, no lock).
func (m *ACLManager) writeIPs(ips []string) error {
	// Build content in memory
	var buf bytes.Buffer
	for _, ip := range ips {
		fmt.Fprintln(&buf, ip)
	}

	// Write through executor (handles atomic write)
	if err := m.executor.WriteFile(m.path, buf.Bytes()); err != nil {
		return fmt.Errorf("failed to write ACL file: %w", err)
	}

	return nil
}

// IsValidIPv4 checks whether ip is a valid IPv4 address.
func IsValidIPv4(ip string) bool {
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return false
	}
	return parsed.To4() != nil
}
