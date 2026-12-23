package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/rodrigonza92/LazySquid/internal/ssh"
)

// Sentinel errors for acl_path validation. Use errors.Is to switch on cause.
var (
	ErrACLAbsolute  = errors.New("acl_path must be absolute")
	ErrACLBase      = errors.New("acl_path must be under /etc/squid/")
	ErrACLFormat    = errors.New("acl_path has an invalid format")
	ErrACLMetachar  = errors.New("acl_path contains forbidden shell metacharacters")
	ErrACLExtension = errors.New("acl_path must end with .acl")
)

// aclPathPattern restricts the filename component of an acl_path to a safe
// subset of characters and requires a .acl extension.
var aclPathPattern = regexp.MustCompile(`^/etc/squid/[A-Za-z0-9_./-]+\.acl$`)

// aclMetachars are shell-significant characters that must never appear in an
// acl_path because the path is interpolated into remote shell commands.
const aclMetachars = ";&|$\\()<>`\n\r\t `\""

// validateACLPath validates a single acl_path against the security rules in
// REQ-CFG-1..4. It is a pure function (no I/O) so it can be table-tested.
//
// Rules:
//   - must be absolute (REQ-CFG-1)
//   - must live under /etc/squid/ after cleaning; traversal via ".." is
//     rejected (REQ-CFG-2)
//   - must match ^/etc/squid/[A-Za-z0-9_./-]+\.acl$ (REQ-CFG-3)
//   - must not contain shell metacharacters or newlines (REQ-CFG-3)
//
// The returned error message always names the offending value (REQ-CFG-4).
func validateACLPath(path string) error {
	if path == "" {
		return fmt.Errorf("%w: %q", ErrACLAbsolute, path)
	}
	if !filepath.IsAbs(path) {
		return fmt.Errorf("%w: %q", ErrACLAbsolute, path)
	}

	cleaned := filepath.Clean(path)
	if !strings.HasPrefix(cleaned, "/etc/squid/") {
		return fmt.Errorf("%w: %q", ErrACLBase, path)
	}
	// filepath.Clean collapses ".." so /etc/squid/../etc/passwd -> /etc/passwd,
	// which fails the prefix check above. Still detect the raw traversal to
	// produce a clearer message when the cleaned form slips past.
	if strings.Contains(path, "..") && cleaned != path {
		return fmt.Errorf("%w: %q", ErrACLBase, path)
	}

	if strings.ContainsAny(path, aclMetachars) {
		return fmt.Errorf("%w: %q", ErrACLMetachar, path)
	}

	if !aclPathPattern.MatchString(cleaned) {
		if !strings.HasSuffix(cleaned, ".acl") {
			return fmt.Errorf("%w: %q", ErrACLExtension, path)
		}
		return fmt.Errorf("%w: %q", ErrACLFormat, path)
	}

	return nil
}

// ServerList wraps the list of servers from the YAML config.
type ServerList struct {
	Servers []ssh.ServerConfig `yaml:"servers"`
}

// userHomeDir returns the home directory of the original user,
// even when running under sudo.
func userHomeDir() string {
	if sudoUser := os.Getenv("SUDO_USER"); sudoUser != "" {
		if u, err := user.Lookup(sudoUser); err == nil {
			return u.HomeDir
		}
	}
	home, err := os.UserHomeDir()
	if err == nil {
		return home
	}
	return "/root"
}

// LoadServers loads server configurations from ~/.config/lazysquid/servers.yaml.
// Returns nil, nil if the file does not exist (localhost mode).
//
// Every server's acl_path is validated with validateACLPath; ALL invalid
// entries are collected into a single error so the user can fix them in one
// pass instead of fix-one-rerun cycles.
func LoadServers() ([]ssh.ServerConfig, error) {
	home := userHomeDir()
	path := filepath.Join(home, ".config", "lazysquid", "servers.yaml")
	return LoadServersFromPath(path)
}

// LoadServersFromPath parses a YAML server list from the given path and
// validates every acl_path, collecting all validation errors. A missing file
// returns (nil, nil) for backward-compatible localhost mode.
//
// Exported so callers (and tests) can inject a config path without depending
// on the real home directory.
func LoadServersFromPath(path string) ([]ssh.ServerConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	warnInsecureConfigPermissions(path, os.Stderr)

	var list ServerList
	if err := yaml.Unmarshal(data, &list); err != nil {
		return nil, err
	}

	var errs []string
	for _, s := range list.Servers {
		if s.ACLPath == "" {
			continue // empty acl_path means "use the default" — not a user input
		}
		if verr := validateACLPath(s.ACLPath); verr != nil {
			errs = append(errs, verr.Error())
		}
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("invalid acl_path entries: %s", strings.Join(errs, "; "))
	}

	return list.Servers, nil
}

// configPermissionWarning returns a warning when path (a servers.yaml file or
// its parent config directory) grants group or other access (mode & 0o077),
// naming the chmod command that tightens it. It returns "" when the mode is
// already private or info is nil.
func configPermissionWarning(path string, info os.FileInfo) string {
	if info == nil {
		return ""
	}
	perm := info.Mode().Perm()
	if perm&0o077 == 0 {
		return ""
	}
	fix := "chmod 600 " + path
	if info.IsDir() {
		fix = "chmod 700 " + path
	}
	return fmt.Sprintf("warning: %s has insecure permissions %04o (group/other accessible); run: %s", path, perm, fix)
}

// warnInsecureConfigPermissions writes a warning to w when the servers.yaml
// file or its parent directory is group/other readable or writable. It never
// blocks loading; existing configs keep working while the user tightens modes.
func warnInsecureConfigPermissions(path string, w io.Writer) {
	if info, err := os.Stat(path); err == nil {
		if msg := configPermissionWarning(path, info); msg != "" {
			fmt.Fprintln(w, msg)
		}
	}
	dir := filepath.Dir(path)
	if info, err := os.Stat(dir); err == nil {
		if msg := configPermissionWarning(dir, info); msg != "" {
			fmt.Fprintln(w, msg)
		}
	}
}
