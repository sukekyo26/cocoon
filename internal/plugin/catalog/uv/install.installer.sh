#!/usr/bin/env bash
# Install uv (fast Python package and project manager) (https://github.com/astral-sh/uv)
#
# Inputs (env):
#   PIN       : uv version to install; empty = latest
set -euo pipefail

# UV_NO_MODIFY_PATH: the installer would otherwise add its own
# `. "$HOME/.local/bin/env"` to every shell's rc; PATH comes from [install].path.
if [ -n "$PIN" ]; then
  curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
    "https://astral.sh/uv/${PIN}/install.sh" | UV_NO_MODIFY_PATH=1 bash
else
  curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
    https://astral.sh/uv/install.sh | UV_NO_MODIFY_PATH=1 bash
fi
