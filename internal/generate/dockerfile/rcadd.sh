# shellcheck shell=bash
# cocoon_rc_add LINE: append LINE to "$RC_FILE" unless a line of the file is
# already LINE, blanks at either end aside. Added by cocoon gen.
cocoon_rc_add() {
  local want have IFS=$' \t\n'
  if [ "$#" -ne 1 ]; then
    echo "cocoon_rc_add: give the line as one quoted argument, got $# arguments: $*" >&2
    return 1
  fi
  case $1 in
    *$'\n'*)
      echo "cocoon_rc_add: give one line per call, got: $1" >&2
      return 1
      ;;
  esac
  read -r want <<<"$1" || true
  if [ -z "$want" ]; then
    echo "cocoon_rc_add: the line is empty" >&2
    return 1
  fi
  if [ -f "$RC_FILE" ]; then
    while read -r have || [ -n "$have" ]; do
      [ "$have" = "$want" ] && return 0
    done <"$RC_FILE"
    if [ -s "$RC_FILE" ] && [ -n "$(tail -c 1 "$RC_FILE")" ]; then
      printf '\n' >>"$RC_FILE"
    fi
  fi
  printf '%s\n' "$1" >>"$RC_FILE"
}
