#!/usr/bin/env bash
# Run cocoon lock against the real upstreams for every catalog plugin that
# declares a [version.source.latest] or a [version.source.checksum], and check
# what it recorded. The exit code alone is not enough: cocoon lock also exits 0
# when it skips a "latest" it cannot resolve, and when it finds no checksum
# (checksum_unavailable), which is how an upstream answering 401 looks.
#
#   COCOON=bin/cocoon e2e/lock-resolve.sh [<id>...]
#   e2e/lock-resolve.sh --list
#
# Args:  <id>    only these plugins (default: all of them)
#        --list  print "<id>=<version>", and the cocoon lock flag if any, of
#                each plugin instead of locking it
# Exit:  0 ok, 1 a plugin failed or has no version to lock (printed)
set -euo pipefail

script_dir="$(cd "$(dirname "$0")" && pwd)"
catalog="$script_dir/../internal/plugin/catalog"
roundtrip="$script_dir/docker-roundtrip.sh"

# Versions of the plugins without a [version.source.latest] that cannot be in
# docker-roundtrip.sh's pin_entries: the image build there runs without a lock,
# and android-studio's install script cannot verify an older release by itself.
lock_only_pins=(
  android-studio=2026.1.4.8-quail4-patch1
)

pin_entries=()
eval "$(sed -n '/^pin_entries=($/,/^)$/p' "$roundtrip")"
if [ "${#pin_entries[@]}" -eq 0 ]; then
  echo "lock-resolve: no pin_entries=( array in $roundtrip" >&2
  exit 1
fi

# Anchored, as the catalog names these tables in comments too.
has_latest() { grep -q '^\[version\.source\.latest\]' "$catalog/$1/plugin.toml"; }

# checksum_type prints the type of plugin $1's [version.source.checksum], or
# nothing when it declares none.
checksum_type() {
  sed -nE '/^\[version\.source\.checksum\]/,/^\[/s/^type[[:space:]]*=[[:space:]]*"([^"]*)".*/\1/p' \
    "$catalog/$1/plugin.toml"
}

# version_of prints the version to lock plugin $1 at.
version_of() {
  local entry
  if has_latest "$1"; then
    echo latest
    return
  fi
  for entry in "${pin_entries[@]}" "${lock_only_pins[@]}"; do
    if [ "${entry%%=*}" = "$1" ]; then
      echo "${entry#*=}"
      return
    fi
  done
  echo "lock-resolve: $1 declares no [version.source.latest] and has no pinned version: add \"$1=<version>\" to pin_entries in e2e/docker-roundtrip.sh" >&2
  return 1
}

# lock_flag prints the flag plugin $1 needs to get a checksum: the upstream of
# the "download" type lists none, so only the download shows the file is there.
lock_flag() {
  if [ "$(checksum_type "$1")" = download ]; then
    echo --download
  fi
}

# check_lock reports what is missing from the lock at $2 for plugin $1.
check_lock() {
  if ! grep -q "^id = '$1'$" "$2"; then
    echo "$1 is not in the lock"
    return 1
  fi
  if [ "$(checksum_type "$1")" = none ]; then
    return 0
  fi
  if grep -q '^checksum_unavailable' "$2"; then
    echo "the upstream gave no checksum ($(grep '^checksum_unavailable' "$2"))"
    return 1
  fi
  if ! grep -qE "^checksum_(amd64|arm64) = '[0-9a-f]{64}'$" "$2"; then
    echo "the lock has no checksum"
    return 1
  fi
}

list=""
if [ "${1:-}" = --list ]; then
  list=1
  shift
fi

selected=()
for manifest in "$catalog"/*/plugin.toml; do
  id="$(basename "$(dirname "$manifest")")"
  if has_latest "$id" || [ -n "$(checksum_type "$id")" ]; then
    selected+=("$id")
  fi
done

plugins=("${selected[@]}")
if [ "$#" -gt 0 ]; then
  plugins=("$@")
  for id in "${plugins[@]}"; do
    if [[ " ${selected[*]} " != *" $id "* ]]; then
      echo "lock-resolve: '$id' is not a catalog plugin that declares a [version.source.latest] or a [version.source.checksum]" >&2
      exit 1
    fi
  done
fi

if [ -n "$list" ]; then
  for id in "${plugins[@]}"; do
    version="$(version_of "$id")"
    flag="$(lock_flag "$id")"
    echo "$id=$version${flag:+ $flag}"
  done
  exit 0
fi

: "${COCOON:?COCOON unset (path to cocoon binary)}"
cocoon="$(realpath "$COCOON")"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

echo "Locking ${#plugins[@]} plugin(s)"
fails=()
for id in "${plugins[@]}"; do
  echo "::group::cocoon lock $id"
  dir="$work/$id"
  mkdir "$dir"
  start=$SECONDS
  problem=""
  if version="$(version_of "$id")"; then
    flag="$(lock_flag "$id")"
    printf '[container]\nservice_name = "dev"\nusername = "dev"\nimage = "ubuntu"\nimage_version = "24.04"\n\n[plugins]\nenable = ["%s=%s"]\n' \
      "$id" "$version" >"$dir/cocoon.toml"
    if (cd "$dir" && "$cocoon" lock ${flag:+"$flag"}); then
      problem="$(check_lock "$id" "$dir/cocoon.lock")" || true
    else
      problem="cocoon lock failed"
    fi
  else
    problem="no version to lock"
  fi
  echo "::endgroup::"
  if [ -n "$problem" ]; then
    fails+=("$id")
    echo "::error::lock-resolve: $id: $problem"
  else
    echo "ok: $id=$version ($((SECONDS - start))s)"
  fi
done

if [ "${#fails[@]}" -gt 0 ]; then
  echo "lock-resolve: ${#fails[@]} plugin(s) failed: ${fails[*]}" >&2
  exit 1
fi
echo "lock-resolve: all ${#plugins[@]} plugin(s) locked"
