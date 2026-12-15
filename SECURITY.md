# Security Policy

## Reporting a vulnerability

Please report security issues privately through
[GitHub Security Advisories](https://github.com/rodrigonza92/LazySquid/security/advisories/new)
rather than opening a public issue. Include a description of the issue, steps
to reproduce it, and the affected version or commit. You can expect an initial
response as soon as possible; please allow time for a fix before public
disclosure.

## Security notes

- LazySquid runs as root in localhost mode to read the Squid access log and
  manage Squid ACL files under `/etc/squid`. Run it as root only when you need
  localhost mode, and prefer a valid remote `servers.yaml` configuration to
  run unprivileged over SSH.
- Blocking and unblocking IPs modifies Squid ACL files. Review your Squid
  configuration and ACL path before running the tool as root.
- Remote host keys are pinned on first connection (TOFU) in
  `~/.config/lazysquid/known_hosts`. Verify the fingerprint on first connect.
- Never include credentials, private keys, or full access logs in bug reports.
