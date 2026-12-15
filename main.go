package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"github.com/rodrigonza92/LazySquid/config"
	"github.com/rodrigonza92/LazySquid/internal/app"
	"github.com/rodrigonza92/LazySquid/internal/ssh"
)

// Version is set at build time via -ldflags.
var Version = "dev"

const usageText = `LazySquid — Terminal UI for Squid Proxy monitoring and management.

Usage:
  lazysquid [flags]

Flags:
  --help     Show this help message
  --version  Print version information

Keybindings (inside the TUI):
  Tab/Shift+Tab    Cycle panels
  ↑/k  ↓/j        Navigate lists
  ←/h  →/l        Switch rankings tab
  b                Block IP (opens modal)
  u                Unblock selected IP
  s                Search a tracked IP
  /                Filter logs
  c                Clear stats
  ?                Toggle keybinding help
  Enter            Confirm
  Esc              Cancel
  q / Ctrl+C       Quit

Requires root only in localhost mode. Remote mode (servers.yaml) runs
unprivileged.

Run localhost mode with: sudo lazysquid

Configuration:
  ~/.config/lazysquid/servers.yaml  — Remote SSH servers (optional)

More info: https://github.com/rodrigonza92/LazySquid
`

func main() {
	showVersion := flag.Bool("version", false, "Print version and exit")
	showHelp := flag.Bool("help", false, "Show this help message")
	flag.Parse()

	if *showVersion {
		fmt.Printf("lazysquid %s\n", Version)
		os.Exit(0)
	}

	if *showHelp {
		fmt.Print(usageText)
		os.Exit(0)
	}

	// Root privilege check: root is only required for localhost mode,
	// where the local executor reads /var/log/squid/access.log and writes
	// ACL files under /etc/squid. With a valid remote servers.yaml all
	// operations run over SSH and need no local privileges.
	servers, cfgErr := config.LoadServers()
	if rootRequired(servers, cfgErr) && os.Getuid() != 0 {
		fmt.Fprintln(os.Stderr, "LazySquid requires root privileges in localhost mode.")
		fmt.Fprintln(os.Stderr, "Run with sudo, or configure remote servers in ~/.config/lazysquid/servers.yaml to run unprivileged.")
		os.Exit(1)
	}

	// Dependencies check (non-blocking warnings). Local tools are only
	// used in localhost mode; remote mode runs everything over SSH.
	if rootRequired(servers, cfgErr) {
		checkDeps()
	}

	m := app.New()

	p := tea.NewProgram(m)

	// Handle OS signals for graceful shutdown.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)

	go func() {
		<-sigCh
		p.Quit()
	}()

	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error running TUI: %v\n", err)
		os.Exit(1)
	}
}

// rootRequired reports whether this launch needs local root privileges.
// Root is required for localhost mode — the local executor reads
// /var/log/squid/access.log and writes ACL files under /etc/squid. When a
// valid remote servers.yaml exists, all operations run over SSH and no
// local privileges are needed. A config load error is treated
// conservatively as requiring root: the app surfaces the error in the
// server selector, and localhost mode may still be selected there.
func rootRequired(servers []ssh.ServerConfig, cfgErr error) bool {
	return cfgErr != nil || len(servers) == 0
}

// checkDeps verifies that required external tools for localhost mode are
// available. Callers must gate it on rootRequired (localhost mode); remote
// mode uses none of these local tools.
func checkDeps() {
	deps := []struct {
		name    string
		command string
		args    []string
	}{
		{name: "squidclient", command: "which", args: []string{"squidclient"}},
		{name: "squid", command: "which", args: []string{"squid"}},
		{name: "systemctl", command: "which", args: []string{"systemctl"}},
	}

	for _, dep := range deps {
		if err := exec.Command(dep.command, dep.args...).Run(); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: %s not found — some features may be unavailable\n", dep.name)
		}
	}
}
