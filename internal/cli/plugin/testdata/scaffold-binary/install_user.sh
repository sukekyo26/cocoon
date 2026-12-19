#!/usr/bin/env bash
# Configure Demo Bin for the user's shell.
#
# TODO: add the shell's init lines to $RC_FILE with cocoon_rc_add, which
# cocoon gen defines; it skips a line the file already has. e.g.:
#   cocoon_rc_add "eval \"\$(yourtool init $LOGIN_SHELL)\""
# Add "# shellcheck disable=SC2016" right before the line if you use single
# quotes around an expression that intentionally must not be expanded.
set -euo pipefail

# Replace this no-op with the real configuration step.
:
