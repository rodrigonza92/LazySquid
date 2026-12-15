package squid

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// readMeta decodes the sidecar meta.json at aclPath.meta.json into a map.
func readMeta(t *testing.T, aclPath string) map[string]BlockMeta {
	t.Helper()
	data, err := os.ReadFile(aclPath + ".meta.json")
	if err != nil {
		t.Fatalf("read sidecar: %v", err)
	}
	var meta map[string]BlockMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		t.Fatalf("decode sidecar: %v", err)
	}
	return meta
}

// TestSidecarPersistsBlockMeta asserts that adding two Temporary blocks (one
// expiring T1, one T2) and one Permanent block persists a sidecar
// `<acl>.meta.json` decoding to the expected three-entry map (REQ-TBP-1).
func TestSidecarPersistsBlockMeta(t *testing.T) {
	dir := t.TempDir()
	aclPath := filepath.Join(dir, "blocked.acl")
	mgr := NewACLManager(aclPath)

	t1 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	t2 := t1.Add(30 * time.Minute)
	if err := mgr.AddIPWithType("10.0.0.1", "Temporary", &t1); err != nil {
		t.Fatalf("AddIPWithType T1: %v", err)
	}
	if err := mgr.AddIPWithType("10.0.0.2", "Temporary", &t2); err != nil {
		t.Fatalf("AddIPWithType T2: %v", err)
	}
	if err := mgr.AddIPWithType("10.0.0.3", "Permanent", nil); err != nil {
		t.Fatalf("AddIPWithType Permanent: %v", err)
	}

	meta := readMeta(t, aclPath)
	if len(meta) != 3 {
		t.Fatalf("REQ-TBP-1: expected 3 meta entries, got %d (%+v)", len(meta), meta)
	}
	if m, ok := meta["10.0.0.1"]; !ok || m.Type != "Temporary" || m.ExpiresAt == nil || !m.ExpiresAt.Equal(t1) {
		t.Errorf("REQ-TBP-1: 10.0.0.1 meta wrong: %+v", m)
	}
	if m, ok := meta["10.0.0.2"]; !ok || m.Type != "Temporary" || m.ExpiresAt == nil || !m.ExpiresAt.Equal(t2) {
		t.Errorf("REQ-TBP-1: 10.0.0.2 meta wrong: %+v", m)
	}
	if m, ok := meta["10.0.0.3"]; !ok || m.Type != "Permanent" || m.ExpiresAt != nil {
		t.Errorf("REQ-TBP-1: 10.0.0.3 meta wrong: %+v", m)
	}
}

// TestLoadIPsWithMetaMissingSidecarAllPermanent asserts a missing sidecar is
// treated as "all blocks are Permanent" and does not error (REQ-TBP-2).
func TestLoadIPsWithMetaMissingSidecarAllPermanent(t *testing.T) {
	dir := t.TempDir()
	aclPath := filepath.Join(dir, "blocked.acl")
	// Write an ACL file with IPs but no sidecar (mimics an old install).
	if err := os.WriteFile(aclPath, []byte("10.0.0.9\n10.0.0.10\n"), 0644); err != nil {
		t.Fatalf("write acl: %v", err)
	}

	mgr := NewACLManager(aclPath)
	ips, err := mgr.LoadIPsWithMeta()
	if err != nil {
		t.Fatalf("REQ-TBP-2: missing sidecar must not error, got %v", err)
	}
	if len(ips) != 2 {
		t.Fatalf("REQ-TBP-2: expected 2 IPs, got %d", len(ips))
	}
	for _, b := range ips {
		if b.BlockType != "Permanent" {
			t.Errorf("REQ-TBP-2: missing sidecar ⇒ IP %s should be Permanent, got %q", b.IP, b.BlockType)
		}
		if !b.ExpiresAt.IsZero() {
			t.Errorf("REQ-TBP-2: IP %s should have zero ExpiresAt, got %v", b.IP, b.ExpiresAt)
		}
	}
}

// TestLoadIPsWithMetaPrunesExpiredTemps asserts that on load, expired
// temporary blocks are pruned from both in-memory state AND the re-written
// ACL/sidecar, while future temps survive (REQ-TBP-3).
func TestLoadIPsWithMetaPrunesExpiredTemps(t *testing.T) {
	now := time.Now()
	dir := t.TempDir()
	aclPath := filepath.Join(dir, "blocked.acl")
	mgr := NewACLManager(aclPath)

	expired := now.Add(-1 * time.Hour)
	future := now.Add(1 * time.Hour)
	if err := mgr.AddIPWithType("10.0.0.1", "Temporary", &expired); err != nil {
		t.Fatalf("add expired: %v", err)
	}
	if err := mgr.AddIPWithType("10.0.0.2", "Temporary", &future); err != nil {
		t.Fatalf("add future: %v", err)
	}

	ips, err := mgr.LoadIPsWithMeta()
	if err != nil {
		t.Fatalf("LoadIPsWithMeta: %v", err)
	}
	// In-memory: expired absent, future present.
	for _, b := range ips {
		if b.IP == "10.0.0.1" {
			t.Errorf("REQ-TBP-3: expired 10.0.0.1 should be pruned from memory, got %+v", b)
		}
	}
	found := false
	for _, b := range ips {
		if b.IP == "10.0.0.2" {
			found = true
		}
	}
	if !found {
		t.Errorf("REQ-TBP-3: future 10.0.0.2 should survive prune, got %+v", ips)
	}

	// Re-written ACL must not contain the expired IP.
	aclData, _ := os.ReadFile(aclPath)
	if containsLine(string(aclData), "10.0.0.1") {
		t.Errorf("REQ-TBP-3: expired IP should be removed from re-written ACL: %q", string(aclData))
	}
	if !containsLine(string(aclData), "10.0.0.2") {
		t.Errorf("REQ-TBP-3: future IP should remain in ACL: %q", string(aclData))
	}

	// Re-written sidecar must not contain the expired entry.
	meta := readMeta(t, aclPath)
	if _, ok := meta["10.0.0.1"]; ok {
		t.Errorf("REQ-TBP-3: expired IP should be removed from re-written sidecar")
	}
	if _, ok := meta["10.0.0.2"]; !ok {
		t.Errorf("REQ-TBP-3: future IP should remain in re-written sidecar")
	}
}

// containsLine reports whether the given text contains a line equal to s.
func containsLine(text, s string) bool {
	for _, line := range splitLines(text) {
		if line == s {
			return true
		}
	}
	return false
}

func splitLines(s string) []string {
	var lines []string
	cur := ""
	for _, r := range s {
		if r == '\n' {
			lines = append(lines, cur)
			cur = ""
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}
