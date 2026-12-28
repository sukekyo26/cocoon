#!/usr/bin/env bash
# Install proto (multi-language version manager) (https://github.com/moonrepo/proto)
#
# Inputs (env):
#   PIN       : proto version to install; empty = latest
#   RC_FILE   : absolute path to the user's login-shell rc file
#   RC_SYNTAX : "posix" (bash/zsh) or "fish"
set -euo pipefail

args=(--no-profile --yes)
if [ -n "$PIN" ]; then
  args=("$PIN" "${args[@]}")
fi
curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
  https://moonrepo.dev/install/proto.sh -o /tmp/proto-install.sh
bash /tmp/proto-install.sh "${args[@]}"
rm /tmp/proto-install.sh

if [ "${RC_SYNTAX:-posix}" = "fish" ]; then
  # shellcheck disable=SC2016
  cocoon_rc_add 'set -gx PROTO_HOME $HOME/.proto'
else
  # shellcheck disable=SC2016
  cocoon_rc_add 'export PROTO_HOME="$HOME/.proto"'
fi
