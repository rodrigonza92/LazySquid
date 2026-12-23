package config

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestValidateACLPathAcceptReject is a table-driven test for the exported
// validateACLPath pure function (REQ-CFG-1, REQ-CFG-2, REQ-CFG-3).
func TestValidateACLPathAcceptReject(t *testing.T) {
	tt := []struct {
		name    string
		path    string
		wantErr bool
	}{
		// Valid (REQ-CFG-1, REQ-CFG-2, REQ-CFG-3 happy path).
		{name: "valid absolute under /etc/squid", path: "/etc/squid/web.acl", wantErr: false},

		// Non-absolute rejected (REQ-CFG-1).
		{name: "relative path", path: "rel.acl", wantErr: true},
		{name: "home-tilde path", path: "~/x.acl", wantErr: true},
		{name: "empty path", path: "", wantErr: true},

		// Outside /etc/squid rejected (REQ-CFG-2).
		{name: "outside base", path: "/tmp/x.acl", wantErr: true},
		{name: "directory traversal escaping base", path: "/etc/squid/../etc/passwd", wantErr: true},
		{name: "traversal to bad", path: "/etc/squid/../bad", wantErr: true},

		// Adversarial / metachar / regex (REQ-CFG-3).
		{name: "shell injection semicolon", path: "/etc/squid/a.acl; rm -rf /", wantErr: true},
		{name: "command substitution", path: "/etc/squid/$(whoami).acl", wantErr: true},
		{name: "newline injection", path: "/etc/squid/a.acl\nother", wantErr: true},
		{name: "missing extension", path: "/etc/squid/noext", wantErr: true},
		{name: "invalid chars in name", path: "/etc/squid/bad name.acl", wantErr: true},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			err := validateACLPath(tc.path)
			if tc.wantErr {
				if err == nil {
					t.Errorf("validateACLPath(%q): expected error, got nil", tc.path)
				}
			} else {
				if err != nil {
					t.Errorf("validateACLPath(%q): expected nil, got %v", tc.path, err)
				}
			}
		})
	}
}

// TestValidateACLErrorNamesOffendingValue asserts the error message contains
// the offending acl_path value (REQ-CFG-4).
func TestValidateACLErrorNamesOffendingValue(t *testing.T) {
	offender := "/etc/squid/../etc/passwd"
	err := validateACLPath(offender)
	if err == nil {
		t.Fatalf("expected error for %q", offender)
	}
	if !strings.Contains(err.Error(), offender) {
		t.Errorf("REQ-CFG-4: error %q does not name offending value %q", err.Error(), offender)
	}
}

// TestLoadServersCollectAllErrors asserts that LoadServers validates every
// server's acl_path and returns an error naming BOTH invalid entries rather
// than failing fast on the first (collect-not-fail-fast).
func TestLoadServersCollectAllErrors(t *testing.T) {
	dir := t.TempDir()
	yamlPath := filepath.Join(dir, "servers.yaml")

	content := `servers:
  - name: bad1
    host: 10.0.0.1
    port: 22
    user: admin
    acl_path: rel.acl
  - name: bad2
    host: 10.0.0.2
    port: 22
    user: admin
    acl_path: /tmp/outside.acl
`
	if err := os.WriteFile(yamlPath, []byte(content), 0644); err != nil {
		t.Fatalf("write yaml: %v", err)
	}

	_, err := LoadServersFromPath(yamlPath)
	if err == nil {
		t.Fatalf("expected error naming both invalid acl_paths")
	}
	if !strings.Contains(err.Error(), "rel.acl") {
		t.Errorf("collect-all: error should name 'rel.acl', got %q", err.Error())
	}
	if !strings.Contains(err.Error(), "/tmp/outside.acl") {
		t.Errorf("collect-all: error should name '/tmp/outside.acl', got %q", err.Error())
	}
}

// TestLoadServersValidPathNoError asserts a clean config produces no error.
func TestLoadServersValidPathNoError(t *testing.T) {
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

	servers, err := LoadServersFromPath(yamlPath)
	if err != nil {
		t.Fatalf("expected no error for valid config, got %v", err)
	}
	if len(servers) != 1 || servers[0].Name != "good" {
		t.Errorf("expected one server 'good', got %+v", servers)
	}
}

// TestLoadServersMissingFileReturnsNil asserts the backward-compat behavior:
// a missing servers.yaml means localhost mode (nil servers, nil error).
func TestLoadServersMissingFileReturnsNil(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "nope.yaml")

	servers, err := LoadServersFromPath(missing)
	if err != nil {
		t.Fatalf("missing file should not error, got %v", err)
	}
	if servers != nil {
		t.Errorf("missing file should return nil servers, got %+v", servers)
	}
}

// TestWarnInsecureConfigPermissions covers LS-05: a servers.yaml file or its
// parent directory with group/other bits warns clearly with the chmod fix,
// while private 0600/0700 modes stay silent.
func TestWarnInsecureConfigPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits are not meaningful on Windows")
	}

	t.Run("insecure file warns with chmod 600", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "servers.yaml")
		if err := os.WriteFile(path, []byte("servers: []\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}

		var buf bytes.Buffer
		warnInsecureConfigPermissions(path, &buf)
		out := buf.String()
		if !strings.Contains(out, "warning:") || !strings.Contains(out, path) || !strings.Contains(out, "chmod 600") {
			t.Errorf("warning = %q, want warning naming %q and chmod 600", out, path)
		}
	})

	t.Run("insecure parent dir warns with chmod 700", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "servers.yaml")
		if err := os.WriteFile(path, []byte("servers: []\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0o600); err != nil {
			t.Fatal(err)
		}

		var buf bytes.Buffer
		warnInsecureConfigPermissions(path, &buf)
		out := buf.String()
		if !strings.Contains(out, "warning:") || !strings.Contains(out, dir) || !strings.Contains(out, "chmod 700") {
			t.Errorf("warning = %q, want warning naming %q and chmod 700", out, dir)
		}
	})

	t.Run("private file and dir stay silent", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "servers.yaml")
		if err := os.WriteFile(path, []byte("servers: []\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0o600); err != nil {
			t.Fatal(err)
		}

		var buf bytes.Buffer
		warnInsecureConfigPermissions(path, &buf)
		if buf.Len() != 0 {
			t.Errorf("expected no warning for 0600/0700, got %q", buf.String())
		}
	})
}
