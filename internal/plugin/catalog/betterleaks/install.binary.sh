#!/usr/bin/env bash
# Install betterleaks (https://github.com/betterleaks/betterleaks)
#
# Inputs (env):
#   PIN              : betterleaks version (without leading "v"); empty = latest
#   CHECKSUM_AMD64   : sha256 of amd64 tarball; empty = verify against the
#                      release checksums file
#   CHECKSUM_ARM64   : sha256 of arm64 tarball; empty = verify against the
#                      release checksums file
set -euo pipefail

# betterleaks asset names use x64 / arm64 (NOT x86_64 / aarch64).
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
    echo "betterleaks: unsupported architecture: $ARCH" >&2
    exit 1
    ;;
esac

if [ -n "$PIN" ]; then
  VERSION="$PIN"
else
  VERSION=$(curl -fsSLI --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
    -o /dev/null -w '%{url_effective}' https://github.com/betterleaks/betterleaks/releases/latest |
    sed 's|.*/tag/v||')
fi

base="https://github.com/betterleaks/betterleaks/releases/download/v${VERSION}"
asset="betterleaks_${VERSION}_linux_${DOWNLOAD_ARCH}.tar.gz"

curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
  "${base}/${asset}" -o /tmp/betterleaks.tar.gz

if [ -n "$CHECKSUM" ]; then
  echo "${CHECKSUM}  /tmp/betterleaks.tar.gz" | sha256sum -c -
else
  # No user checksum: verify against the release's own checksums file.
  curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
    "${base}/checksums.txt" -o /tmp/betterleaks.sums
  # Match the asset name literally (awk field compare, not a regex; strip the
  # binary-mode '*' marker some manifests prepend) and fail loudly if it is
  # absent so a manifest-shape change does not collapse into an opaque error.
  expected="$(awk -v f="$asset" '{ n = $2; sub(/^\*/, "", n); if (n == f) { print $1; exit } }' /tmp/betterleaks.sums)"
  if [ -z "$expected" ]; then
    echo "betterleaks: ${asset} not found in checksums file" >&2
    exit 1
  fi
  echo "${expected}  /tmp/betterleaks.tar.gz" | sha256sum -c -
  rm -f /tmp/betterleaks.sums
fi

tar -xzf /tmp/betterleaks.tar.gz -C /usr/local/bin betterleaks
rm /tmp/betterleaks.tar.gz
