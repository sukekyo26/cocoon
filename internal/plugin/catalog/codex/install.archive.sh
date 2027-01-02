#!/usr/bin/env bash
# Install the OpenAI Codex CLI (https://github.com/openai/codex) from its
# release package, laid out as OpenAI's installer lays it out: codex update
# works only on a codex under ~/.codex/packages/standalone/releases.
#
# Inputs (env):
#   PIN              : Codex version without the "rust-v" tag prefix; empty = latest
#   CHECKSUM_AMD64   : sha256 of the x86_64 package; empty = the release's own list
#   CHECKSUM_ARM64   : sha256 of the aarch64 package; empty = the release's own list
set -euo pipefail

ARCH="$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')"
case "$ARCH" in
  amd64)
    TARGET="x86_64-unknown-linux-musl"
    CHECKSUM="$CHECKSUM_AMD64"
    ;;
  arm64)
    TARGET="aarch64-unknown-linux-musl"
    CHECKSUM="$CHECKSUM_ARM64"
    ;;
  *)
    echo "codex: unsupported architecture: $ARCH" >&2
    exit 1
    ;;
esac

if [ -n "$PIN" ]; then
  VERSION="$PIN"
else
  VERSION=$(curl -fsSLI --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
    -o /dev/null -w '%{url_effective}' https://github.com/openai/codex/releases/latest |
    sed 's|.*/tag/rust-v||')
fi

base="https://github.com/openai/codex/releases/download/rust-v${VERSION}"
asset="codex-package-${TARGET}.tar.gz"
if ! curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
  "${base}/${asset}" -o /tmp/codex.tar.gz; then
  echo "codex: could not download ${asset} of version ${VERSION}. If the error above is 404, check the version: the package exists from 0.133.0 on." >&2
  exit 1
fi

if [ -z "$CHECKSUM" ]; then
  # No recorded checksum: verify against the release's own list.
  curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
    "${base}/codex-package_SHA256SUMS" -o /tmp/codex.sums
  CHECKSUM="$(awk -v f="$asset" '$2 == f { print $1; exit }' /tmp/codex.sums)"
  rm /tmp/codex.sums
  if [ -z "$CHECKSUM" ]; then
    echo "codex: ${asset} not found in codex-package_SHA256SUMS" >&2
    exit 1
  fi
fi
echo "${CHECKSUM}  /tmp/codex.tar.gz" | sha256sum -c -

standalone="$HOME/.codex/packages/standalone"
release="${standalone}/releases/${VERSION}-${TARGET}"
mkdir -p "$release" "$HOME/.local/bin"
tar -xzf /tmp/codex.tar.gz -C "$release"
rm /tmp/codex.tar.gz
ln -sfn bin/codex "${release}/codex"
ln -sfn "$release" "${standalone}/current"
ln -sfn "${standalone}/current/bin/codex" "$HOME/.local/bin/codex"

# Ask codex itself whether codex update will work. It exits 1 here without a
# sign-in, so only its answer counts. It leaves a temp dir in ~/.codex.
doctor="$("$HOME/.local/bin/codex" doctor --json 2>/dev/null || true)"
rm -rf "$HOME/.codex/tmp"
case "$doctor" in
  *'"update action": "standalone installer"'*) ;;
  *) echo "WARNING: codex ${VERSION} does not see itself as installed by OpenAI's installer, so \"codex update\" may not work in the container." >&2 ;;
esac
