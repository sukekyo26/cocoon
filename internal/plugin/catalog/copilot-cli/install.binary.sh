#!/usr/bin/env bash
# Install GitHub Copilot CLI from the GitHub Releases binary tarball
# (https://github.com/github/copilot-cli/releases). The upstream gh.io
# installer fetches the same tarball but, when SHA256SUMS.txt cannot be
# fetched, installs it unverified without saying so: do not go back to it.
#
# Inputs (env):
#   PIN            : Copilot CLI version (without leading "v"); empty = latest
#   CHECKSUM_AMD64 : sha256 of copilot-linux-x64.tar.gz; empty = verify
#                    against the release SHA256SUMS.txt
#   CHECKSUM_ARM64 : sha256 of copilot-linux-arm64.tar.gz; empty = verify
#                    against the release SHA256SUMS.txt
set -euo pipefail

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
    echo "copilot-cli: unsupported architecture: $ARCH" >&2
    exit 1
    ;;
esac

if [ -n "$PIN" ]; then
  VERSION="$PIN"
else
  VERSION=$(curl -fsSLI --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
    -o /dev/null -w '%{url_effective}' https://github.com/github/copilot-cli/releases/latest |
    sed 's|.*/tag/v||')
fi

base="https://github.com/github/copilot-cli/releases/download/v${VERSION}"
TARBALL="copilot-linux-${DOWNLOAD_ARCH}.tar.gz"
curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
  "${base}/${TARBALL}" \
  -o "/tmp/${TARBALL}"

if [ -n "$CHECKSUM" ]; then
  echo "${CHECKSUM}  /tmp/${TARBALL}" | sha256sum -c -
else
  # No user checksum: verify against the release's own SHA256SUMS.txt.
  if ! curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
    "${base}/SHA256SUMS.txt" -o /tmp/copilot.sums; then
    echo "copilot-cli: could not download ${base}/SHA256SUMS.txt, so ${TARBALL} cannot be verified." >&2
    echo "copilot-cli: if the network failed, build again. Versions older than 0.0.370 have no SHA256SUMS.txt: pin copilot-cli=0.0.370 or later." >&2
    exit 1
  fi
  # Match the asset name literally (awk field compare, not a regex; strip the
  # binary-mode '*' marker some manifests prepend) and fail loudly if it is
  # absent so a manifest-shape change does not collapse into an opaque error.
  expected="$(awk -v f="$TARBALL" '{ n = $2; sub(/^\*/, "", n); if (n == f) { print $1; exit } }' /tmp/copilot.sums)"
  if [ -z "$expected" ]; then
    echo "copilot-cli: ${TARBALL} not found in SHA256SUMS.txt" >&2
    exit 1
  fi
  echo "${expected}  /tmp/${TARBALL}" | sha256sum -c -
  rm -f /tmp/copilot.sums
fi

# The release tarball is a single self-contained ELF binary at the
# archive root (no leading directory), so a straight `tar -xzf` into
# ~/.local/bin lands the launcher directly on PATH ([install].path adds
# ~/.local/bin to PATH). NB: do NOT add --strip-components=1 — that
# would silently skip the file because there is no leading path
# component to strip.
mkdir -p "$HOME/.local/bin"
tar -C "$HOME/.local/bin" -xzf "/tmp/${TARBALL}"
# Tarball entry already ships mode 0755, but re-assert it in case a
# future release ships a more permissive umask-dependent mode.
chmod 0755 "$HOME/.local/bin/copilot"

rm "/tmp/${TARBALL}"
