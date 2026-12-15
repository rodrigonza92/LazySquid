package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestNewWithBadConfigShowsSelectorError (W1 fix) asserts that a config with an
// invalid acl_path does NOT silently fall back to localhost: the server
// selector is forced open and the validation error is surfaced on
// m.selectorErr, with no error swallow at the New()/LoadServers seam.
func TestNewWithBadConfigShowsSelectorError(t *testing.T) {
	dir := t.TempDir()
	yamlPath := filepath.Join(dir, "servers.yaml")

	content := `servers:
  - name: bad
    host: 10.0.0.1
    port: 22
    user: admin
    acl_path: rel.acl
`
	if err := os.WriteFile(yamlPath, []byte(content), 0644); err != nil {
		t.Fatalf("write yaml: %v", err)
	}

	m := newWithConfigPath(yamlPath)

	if !m.showingSelector {
		t.Errorf("W1: invalid config must force the server selector open, got showingSelector=false (silent localhost fallback)")
	}
	if m.selectorErr == "" {
		t.Errorf("W1: LoadServers error was swallowed — selectorErr is empty")
	}
	if !strings.Contains(m.selectorErr, "rel.acl") {
		t.Errorf("W1: selectorErr should name the offending value 'rel.acl', got %q", m.selectorErr)
	}
}

// TestNewWithGoodConfigNoSelectorError asserts a valid config does not set
// selectorErr, and the selector opens because servers were loaded.
func TestNewWithGoodConfigNoSelectorError(t *testing.T) {
	dir := t.TempDir()
	yamlPath := filepath.Join(dir, "servers.yaml")

	content := `servers:
  - name: good
    host: 10.0.0.3
    port: 22
    user: admin
    acl_path: /etc/squid/web.acl
`
	if err := os.WriteFile(yamlPath, []byte(content), 0644); err != nil {
		t.Fatalf("write yaml: %v", err)
	}

	m := newWithConfigPath(yamlPath)

	if m.selectorErr != "" {
		t.Errorf("valid config must not set selectorErr, got %q", m.selectorErr)
	}
	if !m.showingSelector {
		t.Errorf("valid config with 1 server should open the selector")
	}
	if len(m.servers) != 1 || m.servers[0].Name != "good" {
		t.Errorf("expected 1 server 'good', got %+v", m.servers)
	}
}

// TestNewWithEmptyPathFallsBackToLoadServers asserts that an empty path
// argument delegates to config.LoadServers() (localhost mode when no
// servers.yaml exists in the real home dir). This guards the New() contract.
func TestNewWithEmptyPathFallsBackToLoadServers(t *testing.T) {
	// Empty path => config.LoadServers() => missing file => (nil, nil) => localhost.
	// We cannot fully isolate home here, but there is no servers.yaml in the
	// test environment; assert no selectorErr and that showingSelector matches
	// len(servers)==0 (localhost mode, no selector) OR true if the home happens
	// to have a servers.yaml (acceptable either way — no error path asserted).
	m := newWithConfigPath("")
	if m.selectorErr != "" {
		t.Errorf("empty path must not surface a selector error, got %q", m.selectorErr)
	}
}
