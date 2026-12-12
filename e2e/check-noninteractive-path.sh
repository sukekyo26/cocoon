#!/usr/bin/env bash
# Fail when a non-interactive shell misses a user-local PATH dir that the
# interactive login shell has, or when the image PATH puts a user-local dir
# before a system dir. Run inside a built image as the container user:
#
#   docker run --rm -i -u <user> --entrypoint bash <image> -s <shell> < e2e/check-noninteractive-path.sh
#
# Args:  <shell>   bash | zsh | fish (the image's login shell)
# Exit:  0 ok, 1 a check failed (printed), 2 could not check
#
# The PATH this script starts with is the image's ENV PATH, which docker exec
# gives every user, root included. Only dirs under /home/ are compared: the
# login shell also gets /usr/games and the like from /etc/profile.
set -uo pipefail

shell="${1:-}"
image_path="$PATH"
fail=0

# shellcheck disable=SC2016 # expanded by the checked shell, not here
print_path='printf "\n@@%s@@\n" "$PATH"'
# shellcheck disable=SC2016
print_fish_path='printf "\n@@%s@@\n" (string join : $PATH)'

path_of() { # <cmd...>: the PATH the command prints between the markers
  "$@" </dev/null 2>/dev/null | sed -n 's/^@@\(.*\)@@$/\1/p' | tail -n 1
}

case "$shell" in
  fish) ref=$(path_of fish -l -i -c "$print_fish_path") ;;
  bash | zsh) ref=$(path_of "$shell" -lic "$print_path") ;;
  *)
    echo "check-noninteractive-path: unknown shell '$shell'" >&2; exit 2
    ;;
esac
[ -n "$ref" ] || {
  echo "check-noninteractive-path: $shell printed no PATH" >&2; exit 2
}

check() { # <label> <PATH seen>
  local label=$1 seen=$2 d dirs missing=()
  IFS=: read -ra dirs <<<"$ref"
  for d in "${dirs[@]}"; do
    case "$d" in /home/*) ;; *) continue ;; esac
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

# A user-local dir before a system dir would let the container user shadow a
# system command for root.
home_seen=""
IFS=: read -ra dirs <<<"$image_path"
for d in "${dirs[@]}"; do
  case "$d" in
    /home/*) home_seen="${home_seen:-$d}" ;;
    /usr/local/sbin | /usr/local/bin | /usr/sbin | /usr/bin | /sbin | /bin)
      if [ -n "$home_seen" ]; then
        echo "check-noninteractive-path: image PATH puts $home_seen before $d: $image_path" >&2
        fail=1
        break
      fi
      ;;
  esac
done
exit "$fail"
