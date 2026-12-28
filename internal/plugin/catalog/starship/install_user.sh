#!/usr/bin/env bash
# Configure Starship for the user's login shell.
#
# Inputs (env):
#   RC_FILE     : absolute path to the user's login-shell rc file
#   LOGIN_SHELL : "bash" / "zsh" — picks `starship init <shell>`
set -euo pipefail

shell="${LOGIN_SHELL:-bash}"
# shellcheck disable=SC2016
cocoon_rc_add "eval \"\$(starship init ${shell})\""
