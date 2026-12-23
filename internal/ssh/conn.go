package ssh

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// sudoUserHomeDir resolves the home directory of SUDO_USER, mirroring
// config.userHomeDir so the known_hosts file lives under the real user's
// config directory even when lazysquid runs under sudo.
func sudoUserHomeDir(name string) (string, bool) {
	u, err := user.Lookup(name)
	if err != nil {
		return "", false
	}
	return u.HomeDir, true
}

// HostKeyFingerprint returns the SHA-256 fingerprint of a host public key in
// the standard "SHA256:<base64>" form, or "" for a nil key. Callers surface
// it whenever TOFU pins a new host key so the user can verify it out-of-band.
func HostKeyFingerprint(key ssh.PublicKey) string {
	if key == nil {
		return ""
	}
	return ssh.FingerprintSHA256(key)
}

// ErrHostKeyMismatch is returned (or wrapped) by the host-key verifier when a
// server presents a key that differs from the one pinned for it in
// known_hosts. UI and tests switch on it with errors.Is (REQ-SSH-1).
var ErrHostKeyMismatch = errors.New("ssh: host key mismatch")

// ServerConfig holds the connection parameters for a remote Squid server.
type ServerConfig struct {
	Name    string `yaml:"name"`
	Host    string `yaml:"host"`
	Port    int    `yaml:"port"`
	User    string `yaml:"user"`
	KeyPath string `yaml:"key_path"`
	ACLPath string `yaml:"acl_path"`
}

// knownHostsFile returns the path to the lazysquid-managed known_hosts file
// inside the user's config directory.
func knownHostsFile() string {
	return filepath.Join(configDir(), "known_hosts")
}

// configDir returns the lazysquid config directory (~/.config/lazysquid),
// honoring SUDO_USER the same way config.LoadServers does.
func configDir() string {
	home := "/root"
	if sudoUser := os.Getenv("SUDO_USER"); sudoUser != "" {
		if dir, ok := sudoUserHomeDir(sudoUser); ok {
			home = dir
		}
	} else if h, err := os.UserHomeDir(); err == nil {
		home = h
	}
	return filepath.Join(home, ".config", "lazysquid")
}

// buildHostKeyCallback returns an ssh.HostKeyCallback implementing
// trust-on-first-use (TOFU) host-key pinning against the given known_hosts
// file. The parent config directory is created lazily (0700). The first time
// a host is seen, its presented key is appended to known_hosts and the onTOFU
// hook is invoked so callers can surface a warning. A subsequent connect
// presenting a different key is rejected with an error wrapping
// ErrHostKeyMismatch.
//
// This function is the testable seam for REQ-SSH-1: the returned callback can
// be exercised directly with synthetic keys — no SSH network connection is
// required.
func buildHostKeyCallback(knownHostsPath string, onTOFU func(hostname string, key ssh.PublicKey)) (ssh.HostKeyCallback, error) {
	if dir := filepath.Dir(knownHostsPath); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("ssh: create config dir: %w", err)
		}
	}
	// knownhosts.New opens the file; ensure it exists (touch) so a first-run
	// connect does not fail with "file not found".
	if _, err := os.Stat(knownHostsPath); os.IsNotExist(err) {
		if err := os.WriteFile(knownHostsPath, nil, 0o600); err != nil {
			return nil, fmt.Errorf("ssh: init known_hosts: %w", err)
		}
	} else if err != nil {
		return nil, fmt.Errorf("ssh: stat known_hosts: %w", err)
	}

	knownCB, err := knownhosts.New(knownHostsPath)
	if err != nil {
		return nil, fmt.Errorf("ssh: load known_hosts: %w", err)
	}

	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		return verifyHostKey(knownHostsPath, knownCB, onTOFU, hostname, remote, key)
	}, nil
}

// verifyHostKey applies the TOFU/mismatch policy against a pre-built
// knownhosts callback. It is separated from the closure so the policy is
// unit-testable with synthetic keys.
func verifyHostKey(knownHostsPath string, knownCB ssh.HostKeyCallback, onTOFU func(string, ssh.PublicKey), hostname string, remote net.Addr, key ssh.PublicKey) error {
	err := knownCB(hostname, remote, key)
	if err == nil {
		return nil // known host, key matches
	}

	var ke *knownhosts.KeyError
	if errors.As(err, &ke) && len(ke.Want) == 0 {
		// First-run TOFU: persist the observed key and allow.
		if werr := appendKnownHost(knownHostsPath, hostname, key); werr != nil {
			return fmt.Errorf("ssh: pin host key (TOFU): %w", werr)
		}
		if onTOFU != nil {
			onTOFU(hostname, key)
		}
		return nil
	}

	// Non-empty Want (mismatch) or any other error: reject.
	return fmt.Errorf("%w for host %q", ErrHostKeyMismatch, hostname)
}

// appendKnownHost appends a known_hosts line for the given host+key.
func appendKnownHost(path, hostname string, key ssh.PublicKey) error {
	line := knownhosts.Line([]string{hostname}, key) + "\n"
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(line)
	return err
}

// Connect establishes an SSH connection using key auth and/or ssh-agent.
//
// Host keys are pinned via trust-on-first-use (REQ-SSH-1): the first
// connection to a host records its key in ~/.config/lazysquid/known_hosts via
// the buildHostKeyCallback onTOFU hook. Subsequent connections to the same
// host MUST present the same key or the dial fails with an error wrapping
// ErrHostKeyMismatch. InsecureIgnoreHostKey is no longer used.
//
// Connect does not surface the TOFU first-connect warning; callers that need
// it should use ConnectWithTOFU (W3).
func Connect(config ServerConfig) (*ssh.Client, error) {
	return ConnectWithTOFU(config, nil)
}

// ConnectWithTOFU behaves like Connect but invokes onTOFU when a host is
// trusted on first connect, passing the dial hostname and the pinned
// ssh.PublicKey so the caller can surface a "trusted host" warning to the UI
// (W3 fix). onTOFU may be nil.
func ConnectWithTOFU(config ServerConfig, onTOFU func(hostname string, key ssh.PublicKey)) (*ssh.Client, error) {
	var auths []ssh.AuthMethod

	// Try key file if specified.
	if config.KeyPath != "" {
		key, err := os.ReadFile(config.KeyPath)
		if err == nil {
			signer, err := ssh.ParsePrivateKey(key)
			if err == nil {
				auths = append(auths, ssh.PublicKeys(signer))
			}
		}
	}

	// Try ssh-agent.
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		if agentConn, err := net.Dial("unix", sock); err == nil {
			auths = append(auths, ssh.PublicKeysCallback(agent.NewClient(agentConn).Signers))
		}
	}

	hostKeyCallback, err := buildHostKeyCallback(knownHostsFile(), onTOFU)
	if err != nil {
		return nil, fmt.Errorf("ssh: host key verifier setup failed: %w", err)
	}

	addr := fmt.Sprintf("%s:%d", config.Host, config.Port)
	client, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{
		User:            config.User,
		Auth:            auths,
		HostKeyCallback: hostKeyCallback,
		Timeout:         10 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("SSH connection failed to %s: %w", addr, err)
	}

	return client, nil
}
