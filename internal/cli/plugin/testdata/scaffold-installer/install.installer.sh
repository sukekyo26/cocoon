#!/usr/bin/env bash
# Install Demo via the upstream installer script.
# Method category: installer — downloads the vendor's script and runs it.
#
# Inputs (env):
#   PIN : Demo version to install; empty = latest
set -euo pipefail

# TODO: replace https://example.com/install.sh with the upstream installer URL.
url="https://example.com/install.sh"
if [ -n "$PIN" ]; then
  url="https://example.com/${PIN}/install.sh"
fi
# curl writes to a file: a download it tries again would reach a pipe twice.
curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
  "$url" -o /tmp/demo-install.sh
bash /tmp/demo-install.sh
rm /tmp/demo-install.sh
