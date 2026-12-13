#!/usr/bin/env bash
# Fail when a login shell that su - or sudo -i starts for <user> lacks a
# variable of the environment docker exec gives, or has it with another value;
# when root's su - gets the container's variables; or when the files the
# entrypoint saved them to are not <user>'s own, mode 0600 in a 0700 dir.
# Run as root by docker exec, in a container the entrypoint started:
#
#   docker exec -i -u root <container> bash -s <user> < e2e/check-login-env.sh
#
# Args:  <user>  the container user
# Exit:  0 ok, 1 a check failed (printed), 2 could not check
set -uo pipefail

user="${1:-}"
[ -n "$user" ] || {
  echo "check-login-env: no user given" >&2
  exit 2
}
uid="$(id -u "$user")" && gid="$(id -g "$user")" || exit 2
fail=0

# The entrypoint saves the environment before it drops to the user.
for _ in $(seq 1 30); do
  [ "$(stat -c %u /proc/1)" = "$uid" ] && break
  sleep 1
done
[ "$(stat -c %u /proc/1)" = "$uid" ] || {
  echo "check-login-env: the entrypoint did not drop to $user" >&2
  exit 2
}

for f in /run/cocoon:700 /run/cocoon/login-env.sh:600 /run/cocoon/login-env.nul:600; do
  got="$(stat -c '%u:%g %a' "${f%:*}")" || exit 2
  if [ "$got" != "$uid:$gid ${f##*:}" ]; then
    echo "check-login-env: ${f%:*} is '$got', want '$uid:$gid ${f##*:}'" >&2
    fail=1
  fi
done

# docker exec gives this shell the container's environment; the login shell
# sets these itself.
skip='^(PATH|HOME|USER|LOGNAME|SHELL|PWD|OLDPWD|SHLVL|TERM|MAIL|_)$'
declare -A want=()
while IFS= read -r -d '' kv; do
  n="${kv%%=*}"
  if ! [[ $n =~ ^[A-Za-z_][A-Za-z0-9_]*$ ]] || [[ $n =~ $skip ]]; then
    continue
  fi
  want[$n]="${kv#*=}"
done </proc/self/environ
[ -n "${want[COCOON_USER]-}" ] || {
  echo "check-login-env: no COCOON_USER in the docker exec environment" >&2
  exit 2
}

out="$(mktemp)" || exit 2
trap 'rm -f "$out"' EXIT
check() { # <label> <command...>: the command prints env -0 of the login shell
  local label=$1 kv n
  local -A got=()
  shift
  if ! "$@" >"$out"; then
    echo "check-login-env: $label failed" >&2
    fail=1
    return
  fi
  while IFS= read -r -d '' kv; do
    got[${kv%%=*}]="${kv#*=}"
  done <"$out"
  for n in "${!want[@]}"; do
    if [ -z "${got[$n]+x}" ]; then
      echo "check-login-env: $label has no $n" >&2
      fail=1
    elif [ "${got[$n]}" != "${want[$n]}" ]; then
      echo "check-login-env: $label has $n='${got[$n]}', want '${want[$n]}'" >&2
      fail=1
    fi
  done
}
# bash -s reads this script from stdin, so no command may read it.
# shellcheck disable=SC2329 # called through check
su_c() { su - "$user" -c 'env -0' </dev/null; }
# shellcheck disable=SC2329 # called through check
su_stdin() { printf 'env -0\n' | su - "$user"; }
# shellcheck disable=SC2329 # called through check
sudo_i() { sudo -i -u "$user" env -0 </dev/null; }
check "su - $user -c" su_c
check "su - $user (commands on stdin)" su_stdin
if command -v sudo >/dev/null; then
  check "sudo -i -u $user" sudo_i
fi

su - -c 'env -0' </dev/null >"$out" || exit 2
if grep -qz '^COCOON_USER=' "$out"; then
  echo "check-login-env: root's su - has COCOON_USER" >&2
  fail=1
fi
exit "$fail"
