#!/usr/bin/env bash
# Install the newest humagen release and its local server, humagenctl. A
# release whose files are still uploading, or never were, is skipped.
#
#   curl -fsSL https://raw.githubusercontent.com/urmzd/humagen-cli/main/install.sh | bash
#
# Environment:
#   BIN          binary to install: humagen (default) or humagen-mcp
#   INSTALL_DIR  destination directory (default: $HOME/.local/bin)
#   DRY_RUN=1    print the asset that would be installed, then exit
#   HUMAGEN_SERVER=0  skip the local server, humagenctl
#   HUMAGEN_NO_MODIFY_PATH=1  do not add INSTALL_DIR to PATH in your shell profile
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
else
  if ! command -v curl >/dev/null 2>&1; then
    echo "Error: Install the GitHub CLI or curl to download a release." >&2
    exit 1
  fi
  downloader=curl
fi

# newest_release REPO NAME... prints the tag of REPO's newest published
# release that has every file NAME. A release is published before its files
# are uploaded, and a cancelled release run leaves it without them, so the
# newest release can be incomplete; it is skipped with a note. Drafts and
# prereleases are skipped. It reads the 10 newest releases in one request,
# without jq: each tag, its draft and prerelease flags, and the download URL
# of each of its files, in the order the API lists them.
newest_release() {
  local repo="$1" json
  shift
  if [ "$downloader" = gh ]; then
    json="$(gh api "repos/$repo/releases?per_page=10")" || return 1
  else
    json="$(curl -fsSL "https://api.github.com/repos/$repo/releases?per_page=10")" || return 1
  fi
  printf '%s' "$json" |
    grep -oE '"(tag_name|draft|prerelease)": *("[^"]*"|true|false)|"browser_download_url": *"[^"]*"' |
    awk -v names="$*" -v repo="$repo" '
      function settle(   i, missing) {
        if (tag == "" || found || hidden) return
        missing = ""
        for (i = 1; i <= n; i++) if (!(want[i] in have)) missing = missing " " want[i]
        if (missing == "") { print tag; found = 1; return }
        print "Release " tag " of " repo " does not have" missing " yet; skipping it." > "/dev/stderr"
      }
      BEGIN { n = split(names, want, " ") }
      /^"tag_name"/ { settle(); split($0, f, "\""); tag = f[4]; hidden = 0; split("", have) }
      /^"(draft|prerelease)"/ { if ($0 ~ /true$/) hidden = 1 }
      /^"browser_download_url"/ { split($0, f, "\""); file = f[4]; sub(/.*\//, "", file); have[file] = 1 }
      END { settle(); exit !found }
    '
}

if ! TAG="$(newest_release "$REPO" "$ASSET_NAME" SHA256SUMS)"; then
  echo "Error: none of the 10 newest releases of $REPO has $ASSET_NAME and SHA256SUMS." >&2
  exit 1
fi

echo "Release: $TAG"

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
# An absolute path, so the PATH entry below does not depend on the directory
# a shell is in.
INSTALL_DIR="$(cd "$INSTALL_DIR" && pwd)"
cp "$TMPDIR_INSTALL/$ASSET_NAME" "$INSTALL_DIR/$BIN"
chmod +x "$INSTALL_DIR/$BIN"

echo "Installed $BIN ($TAG) to $INSTALL_DIR/$BIN"

# humagen keeps sessions on a local Humagen server, humagenctl. Install it
# with the installer of the newest server release that has this platform's
# archive, pinned to that release, which verifies its download the same way.
# Skip it with HUMAGEN_SERVER=0, for example to use only a hosted server.
if [ "$BIN" = humagen ] && [ "${HUMAGEN_SERVER:-1}" != 0 ] && ! command -v humagenctl >/dev/null 2>&1; then
  SERVER_REPO="urmzd/humagen"
  if command -v curl >/dev/null 2>&1 &&
    SERVER_TAG="$(newest_release "$SERVER_REPO" install.sh "humagen_${GOOS}_${GOARCH}.tar.gz" SHA256SUMS)"; then
    echo "Installing the Humagen server (humagenctl $SERVER_TAG)..."
    curl -fsSL "https://github.com/$SERVER_REPO/releases/download/$SERVER_TAG/install.sh" |
      HUMAGEN_INSTALL="$INSTALL_DIR" HUMAGEN_VERSION="$SERVER_TAG" sh
  else
    echo "humagen installs the Humagen server on its first start."
  fi
fi

# Put INSTALL_DIR on PATH. Do nothing when it is already there or when
# HUMAGEN_NO_MODIFY_PATH=1. Otherwise append one marked block to the profile of
# the current shell, once. Print the manual line when the shell is unknown or
# the profile cannot be written.
PATH_MARKER="# added by the humagen installer"

print_path_hint() {
  echo ""
  echo "$INSTALL_DIR is not in your PATH."
  echo "Add it by appending this line to your shell profile:"
  echo ""
  echo "  export PATH=\"$INSTALL_DIR:\$PATH\""
  echo ""
}

add_install_dir_to_path() {
  case ":$PATH:" in
    *":$INSTALL_DIR:"*) return 0 ;;
  esac
  [ "${HUMAGEN_NO_MODIFY_PATH:-}" = 1 ] && { print_path_hint; return 0; }

  # The directory goes into the profile in single quotes, so nothing in it
  # runs when the shell starts.
  local quoted
  quoted="'$(printf '%s' "$INSTALL_DIR" | sed "s/'/'\\\\''/g")'"
  local profile="" line="" reload=""
  case "$(basename "${SHELL:-}")" in
    zsh)
      profile="${ZDOTDIR:-$HOME}/.zshrc"
      line="export PATH=$quoted:\"\$PATH\""
      ;;
    bash)
      if [ "$(uname -s)" = Darwin ]; then
        # A login shell reads only the first of these that exists, so a new
        # .bash_profile would hide an existing .bash_login or .profile.
        profile="$HOME/.bash_profile"
        for candidate in "$HOME/.bash_profile" "$HOME/.bash_login" "$HOME/.profile"; do
          if [ -f "$candidate" ]; then
            profile="$candidate"
            break
          fi
        done
      else
        profile="$HOME/.bashrc"
      fi
      line="export PATH=$quoted:\"\$PATH\""
      ;;
    fish)
      profile="${XDG_CONFIG_HOME:-$HOME/.config}/fish/conf.d/humagen.fish"
      # fish single quotes end at ' and take \\ and \' as escapes.
      line="fish_add_path '$(printf '%s' "$INSTALL_DIR" | sed -e 's/\\/\\\\/g' -e "s/'/\\\\'/g")'"
      ;;
    *)
      print_path_hint
      return 0
      ;;
  esac

  if [ -f "$profile" ] && grep -qxF "$line" "$profile" 2>/dev/null; then
    echo "$profile already adds $INSTALL_DIR to PATH."
  elif ! { mkdir -p "$(dirname "$profile")" \
      && printf '\n%s\n%s\n' "$PATH_MARKER" "$line" >>"$profile"; } 2>/dev/null; then
    print_path_hint
    return 0
  else
    echo "Added $INSTALL_DIR to PATH in $profile."
  fi

  if [ "$(basename "${SHELL:-}")" = fish ]; then
    reload="$line"
  else
    reload="source \"$profile\""
  fi
  echo "Use it in this shell now: $reload"
}
# end PATH helpers

add_install_dir_to_path
