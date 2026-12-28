#!/usr/bin/env bash
# Install ast-grep (https://github.com/ast-grep/ast-grep)
#
# Inputs (env):
#   PIN              : ast-grep version (e.g. "0.51.4"; the tags carry no "v"); empty = latest
#   CHECKSUM_AMD64   : sha256 of app-x86_64-unknown-linux-gnu.zip; empty to skip verification
#   CHECKSUM_ARM64   : sha256 of app-aarch64-unknown-linux-gnu.zip; empty to skip verification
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

# The gnu build: the musl zip is not static and needs the musl loader, which
# Debian and Ubuntu lack. The gnu one needs an older glibc than Debian 12 and Ubuntu 22.04 ship.
ARCH="$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')"
case "$ARCH" in
  amd64)
    ASSET="app-x86_64-unknown-linux-gnu.zip"
    CHECKSUM="$CHECKSUM_AMD64"
    ;;
  arm64)
    ASSET="app-aarch64-unknown-linux-gnu.zip"
    CHECKSUM="$CHECKSUM_ARM64"
    ;;
  *)
    echo "ast-grep: unsupported architecture: $ARCH" >&2
    exit 1
    ;;
esac

if [ -n "$PIN" ]; then
  VERSION="$PIN"
else
  VERSION=$(curl -fsSLI --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
    -o /dev/null -w '%{url_effective}' https://github.com/ast-grep/ast-grep/releases/latest |
    sed 's|.*/tag/||')
fi

curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
  "https://github.com/ast-grep/ast-grep/releases/download/${VERSION}/${ASSET}" -o /tmp/ast-grep.zip

if [ -n "$CHECKSUM" ]; then
  echo "${CHECKSUM}  /tmp/ast-grep.zip" | sha256sum -c -
else
  printf '%sWARNING: SHA256 verification skipped for ast-grep (no checksum recorded; run cocoon lock, then cocoon gen)%s\n' "$C_YEL" "$C_RST" >&2
fi

# Only ast-grep: the bundled short name sg is deprecated and clashes with the OS's /usr/bin/sg.
unzip -oq /tmp/ast-grep.zip ast-grep -d /usr/local/bin
chmod 0755 /usr/local/bin/ast-grep
rm /tmp/ast-grep.zip
/usr/local/bin/ast-grep --version
