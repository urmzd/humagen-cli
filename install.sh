#!/usr/bin/env bash
# Install the latest humagen release and its local server, humagenctl.
#
#   curl -fsSL https://github.com/urmzd/humagen-cli/releases/latest/download/install.sh | bash
#
# Environment:
#   BIN          binary to install: humagen (default) or humagen-mcp
#   INSTALL_DIR  destination directory (default: $HOME/.local/bin)
#   DRY_RUN=1    print the asset that would be installed, then exit
#   HUMAGEN_SERVER=0  skip the local server, humagenctl
set -euo pipefail

REPO="urmzd/humagen-cli"
BIN="${BIN:-humagen}"
INSTALL_DIR="${INSTALL_DIR:-$HOME/.local/bin}"

case "$BIN" in
  humagen|humagen-mcp) ;;
  *)
    echo "Error: BIN must be 'humagen' or 'humagen-mcp', got '$BIN'." >&2
    exit 1
    ;;
esac

# Detect OS
OS="$(uname -s)"
case "$OS" in
  Darwin) GOOS="darwin" ;;
  Linux)  GOOS="linux" ;;
  *)
    echo "Error: Unsupported OS '$OS'. This script supports macOS and Linux." >&2
    exit 1
    ;;
esac

# Detect architecture
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64)  GOARCH="amd64" ;;
  aarch64|arm64) GOARCH="arm64" ;;
  *)
    echo "Error: Unsupported architecture '$ARCH'. Release binaries exist for amd64 and arm64." >&2
    exit 1
    ;;
esac

# Asset names follow <bin>-<goos>-<goarch>, matching the release workflow and
# `humagen update`.
ASSET_NAME="${BIN}-${GOOS}-${GOARCH}"

if [ "${DRY_RUN:-}" = "1" ]; then
  echo "$ASSET_NAME"
  exit 0
fi

# Check dependencies
if command -v sha256sum >/dev/null 2>&1; then
  SHA256="sha256sum"
elif command -v shasum >/dev/null 2>&1; then
  SHA256="shasum -a 256"
else
  echo "Error: sha256sum or shasum is required to verify the download." >&2
  exit 1
fi

# GitHub CLI authentication gives private repository members access to releases.
if command -v gh >/dev/null 2>&1 && gh auth status --hostname github.com >/dev/null 2>&1; then
  downloader=gh
  TAG="$(gh release view --repo "$REPO" --json tagName --jq .tagName)"
else
  if ! command -v curl >/dev/null 2>&1; then
    echo "Error: Install the GitHub CLI or curl to download a release." >&2
    exit 1
  fi
  downloader=curl
  RELEASE_JSON="$(curl -fsSL "https://api.github.com/repos/$REPO/releases/latest")"
  TAG="$(echo "$RELEASE_JSON" | grep '"tag_name"' | head -1 | sed 's/.*: *"//;s/".*//')"
fi

if [ -z "$TAG" ]; then
  echo "Error: Could not determine latest release tag." >&2
  exit 1
fi

echo "Latest release: $TAG"

# Download and verify
TMPDIR_INSTALL="$(mktemp -d)"
trap 'rm -rf "$TMPDIR_INSTALL"' EXIT

echo "Downloading $ASSET_NAME..."
if [ "$downloader" = gh ]; then
  gh release download "$TAG" --repo "$REPO" --dir "$TMPDIR_INSTALL" \
    --pattern "$ASSET_NAME" --pattern SHA256SUMS
else
  BASE_URL="https://github.com/$REPO/releases/download/$TAG"
  curl -fsSL -o "$TMPDIR_INSTALL/$ASSET_NAME" "$BASE_URL/$ASSET_NAME"
  curl -fsSL -o "$TMPDIR_INSTALL/SHA256SUMS" "$BASE_URL/SHA256SUMS"
fi

EXPECTED="$(awk -v name="$ASSET_NAME" '$2 == name || $2 == "*" name { print $1; exit }' "$TMPDIR_INSTALL/SHA256SUMS")"
if [ -z "$EXPECTED" ]; then
  echo "Error: $ASSET_NAME is not listed in SHA256SUMS for $TAG." >&2
  exit 1
fi
ACTUAL="$(cd "$TMPDIR_INSTALL" && $SHA256 "$ASSET_NAME" | awk '{ print $1 }')"
if [ "$EXPECTED" != "$ACTUAL" ]; then
  echo "Error: checksum mismatch for $ASSET_NAME (expected $EXPECTED, got $ACTUAL)." >&2
  exit 1
fi
echo "Checksum verified."

# Install
mkdir -p "$INSTALL_DIR"
cp "$TMPDIR_INSTALL/$ASSET_NAME" "$INSTALL_DIR/$BIN"
chmod +x "$INSTALL_DIR/$BIN"

echo "Installed $BIN ($TAG) to $INSTALL_DIR/$BIN"

# humagen keeps sessions on a local Humagen server, humagenctl. Install it
# with the installer the latest server release ships, which verifies its
# download the same way.
# Skip it with HUMAGEN_SERVER=0, for example to use only a hosted server.
if [ "$BIN" = humagen ] && [ "${HUMAGEN_SERVER:-1}" != 0 ] && ! command -v humagenctl >/dev/null 2>&1; then
  if command -v curl >/dev/null 2>&1; then
    echo "Installing the Humagen server (humagenctl)..."
    curl -fsSL https://github.com/urmzd/humagen/releases/latest/download/install.sh | HUMAGEN_INSTALL="$INSTALL_DIR" sh
  else
    echo "humagen installs the Humagen server on its first start."
  fi
fi

# Check PATH
case ":$PATH:" in
  *":$INSTALL_DIR:"*) ;;
  *)
    echo ""
    echo "WARNING: $INSTALL_DIR is not in your PATH."
    echo "Add it by appending this line to your shell profile (~/.bashrc, ~/.zshrc, etc.):"
    echo ""
    echo "  export PATH=\"$INSTALL_DIR:\$PATH\""
    echo ""
    ;;
esac
