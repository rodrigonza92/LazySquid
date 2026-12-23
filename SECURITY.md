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
  `~/.config/lazysquid/known_hosts` (0600 inside a 0700 directory). TOFU
  trusts the first key without out-of-band proof, so verify the displayed
  SHA-256 fingerprint on first connect before trusting the host. A changed
  key is rejected; remove the server's line from `known_hosts` to re-trust
  it after an intentional key rotation.
- `~/.config/lazysquid/servers.yaml` holds internal hostnames, users and
  paths. Keep it and its directory private (`chmod 600` for the file,
  `chmod 700` for the directory); LazySquid warns at load if group or other
  permission bits are set.
- Releases ship `checksums.txt` plus GitHub artifact attestations for the
  binaries and checksum file. Verify provenance with
  `gh attestation verify <file> --repo rodrigonza92/LazySquid`. CI and
  release Actions are pinned to full commit SHAs, and Dependabot tracks
  `gomod` and `github-actions` updates weekly.
- Never include credentials, private keys, or full access logs in bug reports.
