#!/usr/bin/env bash
set -euo pipefail

# LazySquid Installer
# Usage: curl -sSL https://raw.githubusercontent.com/rodrigonza92/LazySquid/main/install.sh | sudo bash

REPO="rodrigonza92/LazySquid"
BINARY="lazysquid"
INSTALL_DIR="/usr/local/bin"

# Resolve the real user's home directory. This script is typically piped to
# "sudo bash", under which $HOME points to /root — NOT where we want the user
# config. Prefer SUDO_USER (the invoking user) and look up their home via
# getent so we don't rely on $HOME being correct.
REAL_USER="${SUDO_USER:-$USER}"
REAL_HOME=$(getent passwd "$REAL_USER" | cut -d: -f6) || REAL_HOME="$HOME"
CONFIG_DIR="${REAL_HOME}/.config/lazysquid"

echo "==> Installing LazySquid..."

# Detect OS and architecture
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
ARCH=$(uname -m)

case "$ARCH" in
    x86_64) ARCH="amd64" ;;
    aarch64|arm64) ARCH="arm64" ;;
    *)
        echo "Unsupported architecture: $ARCH"
        echo "Build from source instead: https://github.com/$REPO"
        exit 1
        ;;
esac

# Check for Go (fallback to source build)
if command -v go &>/dev/null; then
    echo "   Building from source..."
    TMP_DIR=$(mktemp -d)
    cd "$TMP_DIR"
    git clone "https://github.com/$REPO.git" .
    # --tags only (NOT --always): with --always and no tags, git describe
    # prints the short SHA, so the "|| echo 'dev'" fallback never fires and
    # the binary reports a hash instead of "dev". Drop --always so the
    # fallback works before the first release tag exists.
    go build -ldflags="-X main.Version=$(git describe --tags 2>/dev/null || echo 'dev')" -o "$BINARY" .
    sudo mv "$BINARY" "${INSTALL_DIR}/"
    cd /
    rm -rf "$TMP_DIR"
else
    # Try downloading pre-built binary
    LATEST=$(curl -s "https://api.github.com/repos/$REPO/releases/latest" | grep '"tag_name"' | cut -d'"' -f4 || true)
    if [ -z "$LATEST" ]; then
        echo "Error: no published release found for $REPO and no Go toolchain is installed."
        echo "Install Go to build from source: https://go.dev/doc/install"
        echo "Or check for a release at: https://github.com/$REPO/releases"
        exit 1
    fi

    ASSET="${BINARY}_${OS}_${ARCH}"
    URL="https://github.com/$REPO/releases/download/$LATEST/${ASSET}"
    CHECKSUMS_URL="https://github.com/$REPO/releases/download/$LATEST/checksums.txt"
    echo "   Downloading ${BINARY} ${LATEST}..."

    TMP_DIR=$(mktemp -d)
    BIN_TMP="${TMP_DIR}/${ASSET}"
    SUMS_TMP="${TMP_DIR}/checksums.txt"
    curl -fsSL "$URL" -o "$BIN_TMP"
    curl -fsSL "$CHECKSUMS_URL" -o "$SUMS_TMP"

    if command -v sha256sum &>/dev/null; then
        ACTUAL=$(sha256sum "$BIN_TMP" | awk '{print $1}')
    elif command -v shasum &>/dev/null; then
        ACTUAL=$(shasum -a 256 "$BIN_TMP" | awk '{print $1}')
    else
        rm -rf "$TMP_DIR"
        echo "Error: neither sha256sum nor shasum is available to verify the download."
        exit 1
    fi

    EXPECTED=$(awk -v name="$ASSET" '$2 == name || $2 == "*" name {print $1; exit}' "$SUMS_TMP")
    if [ -z "$EXPECTED" ]; then
        rm -rf "$TMP_DIR"
        echo "Error: checksum for ${ASSET} not found in checksums.txt."
        exit 1
    fi
    if [ "$ACTUAL" != "$EXPECTED" ]; then
        rm -rf "$TMP_DIR"
        echo "Error: sha256 mismatch for ${ASSET}."
        echo "  expected: ${EXPECTED}"
        echo "  actual:   ${ACTUAL}"
        exit 1
    fi

    # Optional build-provenance check. Skipped when gh is absent, too old,
    # or not logged in, so installs keep working without the GitHub CLI.
    if command -v gh &>/dev/null && gh attestation verify --help &>/dev/null && gh auth status &>/dev/null; then
        echo "   Verifying build provenance with gh attestation..."
        if ! gh attestation verify "$BIN_TMP" --repo "$REPO"; then
            rm -rf "$TMP_DIR"
            echo "Error: provenance attestation verification failed for ${ASSET}."
            echo "Verify manually with: gh attestation verify <file> --repo ${REPO}"
            exit 1
        fi
    else
        echo "   Skipping provenance check (needs a recent, logged-in GitHub CLI)."
        echo "   Manual check: gh attestation verify lazysquid_${OS}_${ARCH} --repo ${REPO}"
    fi

    sudo mv "$BIN_TMP" "${INSTALL_DIR}/${BINARY}"
    sudo chmod +x "${INSTALL_DIR}/${BINARY}"
    rm -rf "$TMP_DIR"
fi

# Create config directory (owned by the real user, not root)
sudo -u "$REAL_USER" mkdir -p "$CONFIG_DIR"

# Create sample config if not exists (as the real user so they can edit it)
if [ ! -f "${CONFIG_DIR}/servers.yaml" ]; then
    sudo -u "$REAL_USER" tee "${CONFIG_DIR}/servers.yaml" >/dev/null << 'EOF'
# LazySquid server configuration
# Uncomment and customize for remote servers:
# servers:
#   - name: "my-server"
#     host: "192.168.1.100"
#     port: 22
#     user: "admin"
#     key_path: "/home/user/.ssh/id_ed25519"
EOF
    echo "   Created ${CONFIG_DIR}/servers.yaml (sample)"
fi

echo ""
echo "==> LazySquid installed successfully!"
echo ""
echo "    Run:  lazysquid        (remote mode — no root needed)"
echo "          sudo lazysquid   (localhost mode)"
echo ""
echo "    For remote servers, edit: ${CONFIG_DIR}/servers.yaml"
echo ""
