<div align="center">
  <img src="assets/banner.png" alt="LazySquid" width="850" />
</div>

<br />

<p align="center">
  <a href="https://github.com/rodrigonza92/LazySquid/stargazers"><img src="https://badgen.net/github/stars/rodrigonza92/LazySquid?icon=github" alt="GitHub stars" /></a>
  &nbsp;
  <a href="https://github.com/rodrigonza92/LazySquid/releases/latest"><img src="https://badgen.net/github/release/rodrigonza92/LazySquid?icon=github" alt="Latest release" /></a>
  &nbsp;
  <a href="https://github.com/rodrigonza92/LazySquid/blob/main/LICENSE"><img src="https://badgen.net/github/license/rodrigonza92/LazySquid" alt="License" /></a>
</p>

**LazySquid** is a terminal UI for Squid Proxy monitoring and management. Inspired by Lazydocker and Lazygit, it gives you a real-time dashboard for your Squid Proxy — monitor traffic, block IPs, track top consumers, and manage remote servers, all from your terminal.

## Previews

| | |
|---|---|
| ![Server selector at startup](assets/screenshots/01-select-server.png) | ![Dashboard: metrics, live logs, rankings and blocked IPs](assets/screenshots/02-dashboard-metrics.png) |
| ![Rankings: Top Domains tab](assets/screenshots/03-rankings-top-domains.png) | ![Logs filtered by client IP](assets/screenshots/04-logs-filter.png) |
| ![Search IP dialog](assets/screenshots/05-search-ip.png) | ![IP detail: traffic, top domains and recent logs](assets/screenshots/06-ip-detail.png) |
| ![Keybindings help](assets/screenshots/07-keybindings.png) | |

---

## Quick Start

```bash
# Localhost mode (requires Go 1.26+, root needed for log/ACL access)
sudo go run .

# Or build and run
go build -o lazysquid .
sudo ./lazysquid

# Remote mode (valid ~/.config/lazysquid/servers.yaml) — no root needed
./lazysquid
```

**That's it.** If Squid is running, you'll see live metrics and logs immediately.

---

## Features

| Panel | What it shows |
|-------|---------------|
| **Metrics** | Squid status (Running/Stopped), CPU, RAM, Cache Hit Ratio, Requests/sec |
| **Rankings** | Top 10 IPs and domains by traffic |
| **Logs** | Live access log stream with color-coded entries (green=HIT, red=DENIED, yellow=MISS) |
| **Blocked IPs** | Currently blocked IPs with remaining time for temporary blocks; temporary blocks survive restarts (expired ones are pruned on launch, active ones re-arm their timers) |

| Key | Action |
|-----|--------|
| `Tab` / `Shift+Tab` | Cycle through panels |
| `↑/k` `↓/j` | Navigate lists |
| `←/h` `→/l` | Switch rankings tab |
| `b` | Block IP (temporary or permanent) |
| `u` | Unblock selected IP |
| `s` | Search a tracked IP (inspect traffic, top domains, recent log entries) |
| `/` | Filter logs |
| `c` | Clear stats |
| `?` | Toggle keybinding help |
| `q` / `Ctrl+C` | Quit |
| `Enter` | Confirm |
| `Esc` | Cancel |

---

## Installation

### Option 1: Build from source

```bash
git clone https://github.com/rodrigonza92/LazySquid.git
cd LazySquid
go build -o lazysquid .
sudo ./lazysquid
```

To run `lazysquid` from any directory, copy the binary into your PATH:

```bash
sudo cp lazysquid /usr/local/bin/lazysquid
```

> [!TIP]
> Use `/usr/local/bin` (not `~/.local/bin`) so the binary is also found when running `sudo lazysquid` in localhost mode — sudo's `secure_path` does not include user-local bin directories. The install script (Option 2) already installs to `/usr/local/bin` automatically.

### Option 2: Install script

```bash
curl -sSL https://raw.githubusercontent.com/rodrigonza92/LazySquid/main/install.sh | sudo bash
```

The script downloads the prebuilt binary for your OS/architecture from the [latest release](https://github.com/rodrigonza92/LazySquid/releases/latest), verifies its sha256 against `checksums.txt`, and installs it to `/usr/local/bin`. If Go is available it can build from source instead.

Release binaries and `checksums.txt` carry GitHub artifact attestations. When a recent, logged-in GitHub CLI (`gh`) is available the script also runs `gh attestation verify`; you can always verify a downloaded file yourself:

```bash
gh attestation verify <file> --repo rodrigonza92/LazySquid
```

---

## Configuration

### Remote servers (optional)

Create `~/.config/lazysquid/servers.yaml`:

```yaml
servers:
  - name: "production-lima"
    host: "192.168.1.100"
    port: 22
    user: "admin"
    key_path: "/home/user/.ssh/id_ed25519"
    acl_path: "/etc/squid/lima_blocked_ips.acl"

  - name: "production-bogota"
    host: "10.0.0.50"
    port: 22
    user: "admin"
    key_path: "/home/user/.ssh/id_rsa"
    # acl_path not set: uses default /etc/squid/lazysquid_blocked_ips.acl
```

If this file exists, a server selector appears at startup. If not, LazySquid runs in localhost mode.

> [!IMPORTANT]
> **File permissions**: `servers.yaml` lists internal hostnames, users and paths. Keep the config directory and files private: `chmod 700 ~/.config/lazysquid && chmod 600 ~/.config/lazysquid/servers.yaml ~/.config/lazysquid/known_hosts`. LazySquid warns at load time if `servers.yaml` or its parent directory is group/other readable or writable.

> [!IMPORTANT]
> **acl_path**: Optional per-server ACL file path, **validated at load time**. It must be absolute, live under `/etc/squid/`, match `^/etc/squid/[A-Za-z0-9_./-]+\.acl$`, and contain no shell metacharacters (`; & | $ \` ( ) > <` and newlines). Invalid entries make LazySquid surface the error in the server selector instead of silently falling back to localhost. When set, all IP block/unblock operations use that path instead of the default `/etc/squid/lazysquid_blocked_ips.acl`. Useful when multiple managed servers share the same Squid instance with separate ACL files.

> [!NOTE]
> **SSH auth**: Key-based auth and ssh-agent are supported. Password auth is not supported. The remote user needs read access to the Squid access log and write access to the ACL path on the remote server (commands are not run with sudo).

> [!NOTE]
> **Host-key verification (TOFU)**: On first connect to a server, LazySquid pins its host key into `~/.config/lazysquid/known_hosts` and shows a "Trusted host <name> (first connection, key <sha256>) added to known_hosts" reminder with the key's `SHA256:` fingerprint. TOFU trusts the first key it sees without out-of-band proof, so a man-in-the-middle on that first connection could pin a rogue key — compare the displayed fingerprint with the server's real host key (for example `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub` on the server) before trusting. On every subsequent connect the key is checked against that file — if the server's key changes, the connection is refused with `host key mismatch`. `known_hosts` is created `0600` inside a `0700` directory; to re-trust a server after a legitimate key rotation, remove its line from `known_hosts`.

### Squid configuration

LazySquid expects:
- **Log format**: Default Squid native format (no custom `logformat`)
- **ACL file**: `/etc/squid/lazysquid_blocked_ips.acl` (created automatically on first block, or use `acl_path` for a custom location)
- **Squid config**: Must include lines like:
  ```
  acl blocked_ips src "/etc/squid/lazysquid_blocked_ips.acl"
  http_access deny blocked_ips
  ```
  If using a custom `acl_path`, update the Squid config's `acl` directive to match.

### Squid ACL setup guide

1. Add the ACL include directive to `squid.conf`:
   ```
   acl blocked_ips src "/etc/squid/lazysquid_blocked_ips.acl"
   http_access deny blocked_ips
   ```
2. Place this BEFORE any `http_access allow all` lines.
3. Create the empty ACL file:
   ```bash
   sudo touch /etc/squid/lazysquid_blocked_ips.acl
   ```
4. Reload Squid:
   ```bash
   sudo squid -k reconfigure
   ```

---

## Architecture

```
lazysquid/
├── main.go                     # Entry point, flags, dependency checks
├── internal/
│   ├── app/                    # Bubbletea model, update, view, keys
│   ├── parser/                 # Squid access log parser + tailer
│   ├── squid/                  # Squid interaction (client, system, ACL, executor)
│   ├── ssh/                    # SSH connection + remote executor
│   ├── stats/                  # Traffic aggregation (top IPs/domains)
│   └── ui/                     # Lipgloss styles, layout, panel components
└── config/                     # YAML server configuration loader
```

**Key design decision**: All command execution and file reading goes through the `squid.Executor` interface. This allows transparent switching between local and SSH-remote operation.

---

## Requirements

| Dependency | Required | Notes |
|------------|----------|-------|
| Go 1.26+ | To build | or use pre-built binary |
| Squid proxy | Yes | Tested with Squid 5.7 on Debian 12 |
| `squidclient` | Yes | Must be installed **on the proxy server** — for metrics polling (see [below](#squidclient-on-the-proxy-server)) |
| Root access | Localhost mode only | Remote mode (servers.yaml) runs unprivileged |

### squidclient on the proxy server

LazySquid polls Squid's cache manager through `squidclient`, so it must be installed **on the machine running Squid**: locally for localhost mode, or on each configured remote server (LazySquid executes it over SSH). Install it from your distribution's packages (Debian/Ubuntu: `sudo apt install squidclient`).

Verify it works on the proxy server:

```bash
sudo squidclient -p 3128 -h 127.0.0.1 mgr:menu
```

If that command prints the cache manager menu, LazySquid metrics will work on that server.

> [!NOTE]
> When `squidclient` is missing or the cache manager denies access, the Metrics panel shows `[N/A]` for CPU, RAM, Hit Ratio and Req/s instead of numbers.

---

## Roadmap

- [x] **Fase 1** — TUI skeleton with 4 panels
- [x] **Fase 2** — Live log parsing and tailing
- [x] **Fase 3** — Traffic rankings (top IPs, top domains)
- [x] **Fase 4** — Squid metrics (hit ratio, CPU, RAM)
- [x] **Fase 5** — IP blocking (temporary/permanent)
- [x] **Fase 6** — Remote server monitoring via SSH
- [x] **Fase 7** — Open-source release

---

## Development

```bash
# Build
go build -o lazysquid .

# Test
go test ./...

# Run locally
sudo ./lazysquid
```

### Making a release

Releases are produced from a version tag:

```bash
git tag -a vX.Y.Z -m "vX.Y.Z"
git push origin vX.Y.Z
```

Pushing a `v*` tag runs `.github/workflows/release.yml`, which builds the
`linux/amd64`, `linux/arm64`, `darwin/amd64` and `darwin/arm64` binaries
(stamping `main.Version` with the tag), generates `checksums.txt`, attests
their build provenance with GitHub artifact attestations, and publishes them
in a GitHub release. The install script downloads the binary matching the
host OS/arch, verifies its sha256 against that checksum file, and optionally
checks its attestation. Verify a download manually with
`gh attestation verify <file> --repo rodrigonza92/LazySquid`.

Workflow Actions are pinned to full commit SHAs with version comments, and
Dependabot (`.github/dependabot.yml`) groups weekly `gomod` and
`github-actions` update PRs.

---

## License

Copyright (C) 2026 Rodrigo Gonza

This project is licensed under the MIT License — see the [LICENSE](LICENSE) file for the full license text.
