#!/usr/bin/env bash
# Install cocoon (https://github.com/sukekyo26/cocoon)
#
# Inputs (env):
#   PIN              : cocoon version (without leading "v"); empty = latest
#   CHECKSUM_AMD64   : sha256 of amd64 binary; empty = verify against the
#                      release SHA256SUMS
#   CHECKSUM_ARM64   : sha256 of arm64 binary; empty = verify against the
#                      release SHA256SUMS
set -euo pipefail

ARCH="$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')"
case "$ARCH" in
  amd64)
    DOWNLOAD_ARCH="amd64"
    CHECKSUM="$CHECKSUM_AMD64"
    ;;
  arm64)
    DOWNLOAD_ARCH="arm64"
    CHECKSUM="$CHECKSUM_ARM64"
    ;;
  *)
    # Releases have only linux-amd64 and linux-arm64: stop here rather than
    # install the amd64 binary and fail with `exec format error` at first run.
    echo "cocoon plugin: unsupported architecture '${ARCH}' — releases have linux-amd64 and linux-arm64 only" >&2
    exit 1
    ;;
esac

# Accept a leading "v" in PIN, so a copied tag name does not become a /vv0.7.4/ path.
if [ -n "$PIN" ]; then
  VERSION="${PIN#v}"
else
  VERSION=$(curl -fsSLI --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
    -o /dev/null -w '%{url_effective}' https://github.com/sukekyo26/cocoon/releases/latest |
    sed 's|.*/tag/v||')
fi

base="https://github.com/sukekyo26/cocoon/releases/download/v${VERSION}"
curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
  "${base}/cocoon-linux-${DOWNLOAD_ARCH}" -o /tmp/cocoon

if [ -n "$CHECKSUM" ]; then
  echo "${CHECKSUM}  /tmp/cocoon" | sha256sum -c -
else
  # No user checksum: verify against the release's own SHA256SUMS.
  curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
    "${base}/SHA256SUMS" -o /tmp/cocoon.sums
  # Match the asset name literally (awk field compare, not a regex; strip the
  # binary-mode '*' marker some manifests prepend) and fail loudly if it is
  # absent so a shape change does not collapse into an opaque error.
  asset="cocoon-linux-${DOWNLOAD_ARCH}"
  expected="$(awk -v f="$asset" '{ n = $2; sub(/^\*/, "", n); if (n == f) { print $1; exit } }' /tmp/cocoon.sums)"
  if [ -z "$expected" ]; then
    echo "cocoon: ${asset} not found in SHA256SUMS" >&2
    exit 1
  fi
  echo "${expected}  /tmp/cocoon" | sha256sum -c -
  rm -f /tmp/cocoon.sums
fi

install -m 0755 /tmp/cocoon /usr/local/bin/cocoon
rm /tmp/cocoon
