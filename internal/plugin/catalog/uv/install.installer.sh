#!/usr/bin/env bash
# Install uv (fast Python package and project manager) (https://github.com/astral-sh/uv)
#
# Inputs (env):
#   PIN       : uv version to install; empty = latest
set -euo pipefail

url="https://astral.sh/uv/install.sh"
if [ -n "$PIN" ]; then
  url="https://astral.sh/uv/${PIN}/install.sh"
fi
curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
  "$url" -o /tmp/uv-install.sh
# UV_NO_MODIFY_PATH: the installer would otherwise add its own
# `. "$HOME/.local/bin/env"` to every shell's rc; PATH comes from [install].path.
UV_NO_MODIFY_PATH=1 bash /tmp/uv-install.sh
rm /tmp/uv-install.sh
