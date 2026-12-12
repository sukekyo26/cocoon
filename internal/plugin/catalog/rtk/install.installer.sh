#!/usr/bin/env bash
# Install rtk via the upstream install.sh.
# Method category: installer — pipes the upstream install.sh through sh,
#                  exactly as the documented upstream flow does. Pick
#                  install.binary.sh when raw.githubusercontent.com is
#                  blocked (e.g. Zscaler) or curl|sh is forbidden.
#
# Inputs (env):
#   PIN                   : rtk version (without leading "v"); empty = latest
#   COCOON_INSTALL_METHOD : selected install method; must equal "installer"
set -euo pipefail

: "${COCOON_INSTALL_METHOD:?missing}"
if [ "$COCOON_INSTALL_METHOD" != "installer" ]; then
  echo "install.installer.sh invoked with COCOON_INSTALL_METHOD=$COCOON_INSTALL_METHOD; expected installer" >&2
  exit 1
fi

# An empty PIN lets upstream pick its latest release, which has the musl build.
if [ -n "$PIN" ]; then
  ARCH="$(dpkg --print-architecture)"
  # rtk publishes a static (musl) arm64 build only from 1.2.0; the glibc build
  # before it needs glibc 2.39, newer than Debian 12 and Ubuntu 22.04 ship.
  if [ "$ARCH" = arm64 ] && ! printf '%s\n%s\n' 1.2.0 "$PIN" | sort -C -V; then
    echo "rtk: version $PIN has no static (musl) build for arm64; rtk publishes one from 1.2.0, and its glibc build needs glibc 2.39, newer than Debian 12 and Ubuntu 22.04 ship." >&2
    echo "rtk: pin rtk=1.2.0 or later. If cocoon.lock holds this version for rtk or rtk=latest, delete rtk's [[plugins]] entry in cocoon.lock and run \`cocoon lock\`." >&2
    exit 1
  fi
fi

URL="https://raw.githubusercontent.com/rtk-ai/rtk/refs/heads/master/install.sh"
if [ -n "$PIN" ]; then
  curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors "$URL" |
    RTK_VERSION="v${PIN}" RTK_INSTALL_DIR="$HOME/.local/bin" sh
else
  curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors "$URL" |
    RTK_INSTALL_DIR="$HOME/.local/bin" sh
fi
