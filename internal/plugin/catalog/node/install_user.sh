#!/usr/bin/env bash
# Send the user's `npm install -g` to ~/.npm-global (a named volume) from
# every shell, scripts and docker exec included.
#
# The prefix goes in the user's ~/.npmrc, not in an ENV: an ENV would reach
# root too, whose global installs would then land in the user's volume. npm
# expands ${HOME} when it reads the file. A prefix the user's own ~/.npmrc
# (e.g. a [[container.skel]] copy) already sets is kept.
set -euo pipefail

npmrc="$HOME/.npmrc"
if ! grep -qs '^[[:space:]]*prefix[[:space:]]*=' "$npmrc"; then
  if [ -s "$npmrc" ] && [ -n "$(tail -c 1 "$npmrc")" ]; then
    printf '\n' >>"$npmrc"
  fi
  # shellcheck disable=SC2016 # npm expands ${HOME}, not the shell
  printf '%s\n' 'prefix=${HOME}/.npm-global' >>"$npmrc"
fi
