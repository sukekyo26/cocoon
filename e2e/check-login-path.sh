#!/usr/bin/env bash
# Fail when a login shell drops a directory of the image's PATH.
# Run inside a built image as the container user:
#
#   docker run --rm -i -u <user> --entrypoint bash <image> -s <shell> < e2e/check-login-path.sh
#
# or, as root, to check `su - <user>` instead:
#
#   docker run --rm -i -u root --entrypoint bash <image> -s <shell> <user> < e2e/check-login-path.sh
#
# or, as root with --root, to check the other way: root's login shells,
# su - root and sudo must not put back a dir root does not own (a plugin's
# dir the user can write sits behind root's non-login PATH only):
#
#   docker run --rm -i -u root --entrypoint bash <image> -s <shell> --root < e2e/check-login-path.sh
#
# Args:  <shell>   bash | zsh | fish (the image's login shell)
#        <user>    (optional) check `su - <user> -c` only; --root: root's own
# Exit:  0 ok, 1 a dir dropped or (--root) a dir not root's (printed),
#        2 could not check
#
# The PATH this script starts with is the image's ENV PATH. Debian's
# /etc/profile resets PATH in bash -l and sh -l, and su - starts every shell
# with the PATH of /etc/login.defs; /etc/profile.d/cocoon-path.sh (sourced
# from /etc/zsh/zprofile and /etc/fish/conf.d for zsh and fish) puts the
# image's dirs back. Both the login shell and sh -l are checked.
set -uo pipefail

shell="${1:-}"
su_user="${2:-}"
image_path="$PATH"
fail=0

check() { # <label> <PATH seen>
  local label=$1 seen=$2 d dirs missing=()
  IFS=: read -ra dirs <<<"$image_path"
  for d in "${dirs[@]}"; do
    case ":$seen:" in *":$d:"*) ;; *) missing+=("$d") ;; esac
  done
  if [ "${#missing[@]}" -gt 0 ]; then
    echo "check-login-path: $label drops ${missing[*]}" >&2
    echo "check-login-path:   image PATH: $image_path" >&2
    echo "check-login-path:   $label PATH: $seen" >&2
    fail=1
  fi
}

# The dir, or the nearest dir above it that exists, must be root's and not
# writable by group or others; anyone who can write it can make the dir.
root_safe() { # <dir>
  local d=$1 st
  while [ ! -e "$d" ]; do d=$(dirname "$d"); done
  st=$(stat -L -c '%u %A' "$d") || return 1
  [ "${st%% *}" = 0 ] && [[ "${st#* }" != ?????w* && "${st#* }" != ????????w* ]]
}

check_root() { # <label> <PATH seen>
  local label=$1 seen=$2 d dirs bad=()
  IFS=: read -ra dirs <<<"$seen"
  for d in "${dirs[@]}"; do
    [ -n "$d" ] || continue
    root_safe "$d" || bad+=("$d")
  done
  if [ "${#bad[@]}" -gt 0 ]; then
    echo "check-login-path: $label puts dirs root does not own: ${bad[*]}" >&2
    echo "check-login-path:   $label PATH: $seen" >&2
    fail=1
  fi
}

# shellcheck disable=SC2016 # expanded by the checked shell, not here
if [ "$su_user" = --root ]; then
  [ "$(id -u)" = 0 ] || {
    echo "check-login-path: --root must run as root" >&2
    exit 2
  }
  case "$shell" in
    fish) seen=$(fish -l -c 'string join : $PATH' </dev/null) || exit 2 ;;
    bash | zsh) seen=$("$shell" -lc 'printf %s "$PATH"' </dev/null) || exit 2 ;;
    *)
      echo "check-login-path: unknown shell '$shell'" >&2
      exit 2
      ;;
  esac
  check_root "root $shell -l" "$seen"
  seen=$(sh -lc 'printf %s "$PATH"' </dev/null) || exit 2
  check_root "root sh -lc" "$seen"
  seen=$(su - root -c 'printf %s "$PATH"' </dev/null) || exit 2
  check_root "su - root -c" "$seen"
  if command -v sudo >/dev/null; then
    seen=$(sudo sh -c 'printf %s "$PATH"' </dev/null) || exit 2
    check_root "sudo sh -c" "$seen"
    seen=$(sudo -i sh -c 'printf %s "$PATH"' </dev/null) || exit 2
    check_root "sudo -i" "$seen"
  fi
  exit "$fail"
fi

# shellcheck disable=SC2016 # expanded by the checked shell, not here
if [ -n "$su_user" ]; then
  case "$shell" in
    fish) print='string join : $PATH' ;;
    bash | zsh) print='printf %s "$PATH"' ;;
    *)
      echo "check-login-path: unknown shell '$shell'" >&2
      exit 2
      ;;
  esac
  seen=$(su - "$su_user" -c "$print" </dev/null) || exit 2
  check "su - $su_user -c" "$seen"
  exit "$fail"
fi

# shellcheck disable=SC2016 # expanded by the checked shell, not here
case "$shell" in
  fish)
    seen=$(fish -l -c 'string join : $PATH' </dev/null) || exit 2
    check "fish -l -c" "$seen"
    ;;
  bash | zsh)
    seen=$("$shell" -lc 'printf %s "$PATH"' </dev/null) || exit 2
    check "$shell -lc" "$seen"
    ;;
  *)
    echo "check-login-path: unknown shell '$shell'" >&2
    exit 2
    ;;
esac
seen=$(sh -lc 'printf %s "$PATH"' </dev/null) || exit 2
check "sh -lc" "$seen"
exit "$fail"
