#!/usr/bin/env bash
# Fail when a non-interactive shell misses a user-local PATH dir that the
# interactive login shell has, or when the image PATH does not start with the
# base image's PATH. Run inside a built image as the container user:
#
#   docker run --rm -i -u <user> --entrypoint bash <image> -s <shell> <base PATH> < e2e/check-noninteractive-path.sh
#
# Args:  <shell>      bash | zsh (the image's login shell)
#        <base PATH>  the base image's own PATH (FROM <image>)
# Exit:  0 ok, 1 a check failed (printed), 2 could not check
#
# The PATH this script starts with is the image's ENV PATH, which docker exec
# gives every user, root included. Only dirs under /home/ are compared: the
# login shell also gets /usr/games and the like from /etc/profile. Those the
# base image's own skel ~/.bashrc adds (Amazon Linux: ~/.local/bin and ~/bin)
# are left out too: they are no plugin's.
set -uo pipefail

shell="${1:-}"
base_path="${2:-}"
image_path="$PATH"
[ -n "$base_path" ] || {
  echo "check-noninteractive-path: no base image PATH given" >&2; exit 2
}
fail=0

# shellcheck disable=SC2016 # expanded by the checked shell, not here
print_path='printf "\n@@%s@@\n" "$PATH"'

path_of() { # <cmd...>: the PATH the command prints between the markers
  "$@" </dev/null 2>/dev/null | sed -n 's/^@@\(.*\)@@$/\1/p' | tail -n 1
}

case "$shell" in
  bash | zsh) ref=$(path_of "$shell" -lic "$print_path") ;;
  *)
    echo "check-noninteractive-path: unknown shell '$shell'" >&2; exit 2
    ;;
esac
[ -n "$ref" ] || {
  echo "check-noninteractive-path: $shell printed no PATH" >&2; exit 2
}

skel_path=$(PATH=/usr/local/bin:/usr/bin:/bin path_of bash --noprofile --rcfile "${SKEL_DIR:-/etc/skel}/.bashrc" -ic "$print_path")

check() { # <label> <PATH seen>
  local label=$1 seen=$2 d dirs missing=()
  IFS=: read -ra dirs <<<"$ref"
  for d in "${dirs[@]}"; do
    case "$d" in /home/*) ;; *) continue ;; esac
    case ":$skel_path:" in *":$d:"*) continue ;; esac
    case ":$seen:" in *":$d:"*) ;; *) missing+=("$d") ;; esac
  done
  if [ "${#missing[@]}" -gt 0 ]; then
    echo "check-noninteractive-path: $label misses ${missing[*]}" >&2
    echo "check-noninteractive-path:   $shell login interactive PATH: $ref" >&2
    echo "check-noninteractive-path:   $label PATH: $seen" >&2
    fail=1
  fi
}

check "bash -c" "$(path_of bash -c "$print_path")"
check "sh -c" "$(path_of sh -c "$print_path")"
check "docker exec" "$image_path"

# Everything cocoon adds (plugin dirs, [container.env]) goes behind the base
# image's PATH: a dir in front would let a command there run in place of a
# system one for root, whether under /home or a user-writable /usr/local dir.
case "$image_path" in
  "$base_path" | "$base_path":*) ;;
  *)
    echo "check-noninteractive-path: image PATH does not start with the base image's $base_path: $image_path" >&2
    fail=1
    ;;
esac
exit "$fail"
