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
# Args:  <shell>   bash | zsh | fish (the image's login shell)
#        <user>    (optional) check `su - <user> -c` only
# Exit:  0 every dir kept, 1 a dir dropped (printed), 2 could not check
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
