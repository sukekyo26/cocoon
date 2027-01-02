#!/usr/bin/env bash
# Install Antigravity CLI (https://github.com/google-antigravity/antigravity-cli)
#
# Inputs (env):
#   PIN              : Antigravity CLI version (e.g. "1.6.7"); empty = latest
#   CHECKSUM_AMD64   : sha256 of the x64 tarball; empty to skip verification
#   CHECKSUM_ARM64   : sha256 of the arm64 tarball; empty to skip verification
set -euo pipefail

# Yellow WARNING when stderr is a TTY (and NO_COLOR is unset) or
# FORCE_COLOR is set. NO_COLOR wins per no-color.org.
if [ -n "${NO_COLOR:-}" ]; then
  C_YEL=''
  C_RST=''
elif [ -n "${FORCE_COLOR:-}" ] || [ -t 2 ]; then
  C_YEL=$'\033[33m'
  C_RST=$'\033[0m'
else
  C_YEL=''
  C_RST=''
fi

ARCH="$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')"
case "$ARCH" in
  amd64)
    DOWNLOAD_ARCH="x64"
    CHECKSUM="$CHECKSUM_AMD64"
    ;;
  arm64)
    DOWNLOAD_ARCH="arm64"
    CHECKSUM="$CHECKSUM_ARM64"
    ;;
  *)
    echo "antigravity-cli: unsupported architecture: $ARCH" >&2
    exit 1
    ;;
esac

if [ -n "$PIN" ]; then
  VERSION="$PIN"
else
  # Release tags have no leading "v".
  VERSION=$(curl -fsSLI --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
    -o /dev/null -w '%{url_effective}' https://github.com/google-antigravity/antigravity-cli/releases/latest |
    sed 's|.*/tag/||')
fi

TARBALL="agy_cli_linux_${DOWNLOAD_ARCH}.tar.gz"
curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
  "https://github.com/google-antigravity/antigravity-cli/releases/download/${VERSION}/${TARBALL}" \
  -o "/tmp/${TARBALL}"

if [ -n "$CHECKSUM" ]; then
  echo "${CHECKSUM}  /tmp/${TARBALL}" | sha256sum -c -
else
  # The releases have no checksums file, only per-asset digests in the GitHub
  # API, so a build without a cocoon.lock has nothing to verify against.
  printf '%sWARNING: SHA256 verification skipped for Antigravity CLI (no checksum recorded; run cocoon lock, then cocoon gen)%s\n' "$C_YEL" "$C_RST" >&2
fi

# The tarball holds one file, named antigravity. ~/.local/bin is the user's, so
# that `agy update` can replace it.
tar -xzf "/tmp/${TARBALL}" -C /tmp/ antigravity
mkdir -p "$HOME/.local/bin"
install -m 0755 /tmp/antigravity "$HOME/.local/bin/agy"
rm "/tmp/${TARBALL}" /tmp/antigravity
