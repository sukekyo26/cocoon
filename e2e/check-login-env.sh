#!/usr/bin/env bash
# Fail when a login shell that su - or sudo -i starts for <user> lacks a
# variable of the environment docker exec gives, or has it with another value;
# when root's su - (with each login shell the image has) gets the container's
# variables; or when the files the entrypoint saved them to are not <user>'s
# own, mode 0600, in a dir root keeps at 0711. Run as root by docker exec, in
# a container the entrypoint started:
#
#   docker exec -i -u root <container> bash -s <user> [tmpfs] < e2e/check-login-env.sh
#
# Args:  <user>   the container user
#        tmpfs    (optional) also require /run/cocoon to be a tmpfs, as the
#                 generated compose file mounts it
# Exit:  0 ok, 1 a check failed (printed), 2 could not check
set -uo pipefail

user="${1:-}"
want_tmpfs="${2:-}"
[ -n "$user" ] || {
  echo "check-login-env: no user given" >&2
  exit 2
}
fail=0

# The entrypoint moves login-env.nul into place last, after the uid remap
# and the chown.
for _ in $(seq 1 120); do
  [ -e /run/cocoon/login-env.nul ] && break
  sleep 1
done
[ -e /run/cocoon/login-env.nul ] || {
  echo "check-login-env: the entrypoint saved no environment in 120s" >&2
  exit 2
}
uid="$(id -u "$user")" && gid="$(id -g "$user")" || exit 2

for f in "/run/cocoon:0:0 711" "/run/cocoon/login-env.sh:$uid:$gid 600" "/run/cocoon/login-env.nul:$uid:$gid 600"; do
  got="$(stat -c '%u:%g %a' "${f%%:*}")" || exit 2
  if [ "$got" != "${f#*:}" ]; then
    echo "check-login-env: ${f%%:*} is '$got', want '${f#*:}'" >&2
    fail=1
  fi
done
if [ -n "$want_tmpfs" ] && [ "$(stat -f -c %T /run/cocoon)" != tmpfs ]; then
  echo "check-login-env: /run/cocoon is $(stat -f -c %T /run/cocoon), want tmpfs" >&2
  fail=1
fi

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

for sh in bash zsh fish; do
  sh_path="$(command -v "$sh")" || continue
  su - -s "$sh_path" -c 'env -0' </dev/null >"$out" || {
    echo "check-login-env: root's su - -s $sh_path failed" >&2
    fail=1
    continue
  }
  if grep -qz '^COCOON_USER=' "$out"; then
    echo "check-login-env: root's su - -s $sh_path has COCOON_USER" >&2
    fail=1
  fi
done
exit "$fail"
