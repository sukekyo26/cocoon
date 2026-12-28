#!/usr/bin/env bash
# Install Nerd Fonts (Meslo) (https://github.com/ryanoasis/nerd-fonts)
#
# Inputs (env):
#   PIN              : Nerd Fonts version (without leading "v"); empty = latest
#   CHECKSUM_AMD64   : sha256 of Meslo.tar.xz; empty = verify against the
#                      release SHA-256.txt
#   CHECKSUM_ARM64   : same value — Meslo.tar.xz is architecture-independent
#                      (plugin.toml declares shared_checksum)
set -euo pipefail

if [ -n "$PIN" ]; then
  base="https://github.com/ryanoasis/nerd-fonts/releases/download/v${PIN}"
else
  base="https://github.com/ryanoasis/nerd-fonts/releases/latest/download"
fi

curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
  "${base}/Meslo.tar.xz" -o /tmp/Meslo.tar.xz

ARCH="$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')"
case "$ARCH" in
  arm64) CHECKSUM="$CHECKSUM_ARM64" ;;
  *) CHECKSUM="$CHECKSUM_AMD64" ;;
esac
if [ -n "$CHECKSUM" ]; then
  echo "${CHECKSUM}  /tmp/Meslo.tar.xz" | sha256sum -c -
else
  # No user checksum: verify against the release's own SHA-256.txt.
  curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
    "${base}/SHA-256.txt" -o /tmp/nerd.sums
  # Match the asset name literally (awk field compare, not a regex; strip the
  # binary-mode '*' marker some manifests prepend) and fail loudly if it is
  # absent so a manifest-shape change does not collapse into an opaque error.
  expected="$(awk '{ n = $2; sub(/^\*/, "", n); if (n == "Meslo.tar.xz") { print $1; exit } }' /tmp/nerd.sums)"
  if [ -z "$expected" ]; then
    echo "nerd-fonts: Meslo.tar.xz not found in SHA-256.txt" >&2
    exit 1
  fi
  echo "${expected}  /tmp/Meslo.tar.xz" | sha256sum -c -
  rm -f /tmp/nerd.sums
fi

mkdir -p ~/.fonts/Meslo
tar -xf /tmp/Meslo.tar.xz -C ~/.fonts/Meslo
fc-cache -fv
rm /tmp/Meslo.tar.xz
