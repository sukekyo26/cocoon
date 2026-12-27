#!/usr/bin/env bash
# Run cocoon lock against the real upstreams for every catalog plugin that
# declares a [version.source.latest] or a [version.source.checksum], and check
# what it recorded. The exit code alone is not enough: cocoon lock also exits 0
# when it skips a "latest" it cannot resolve, and when it finds no checksum
# (checksum_unavailable), which is how an upstream answering 401 looks.
# A plugin with a latest is then locked again under
# [lockfile].min_release_age_days, which reads when its versions were published.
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
  for entry in "${pin_entries[@]}"; do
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

# lock_in locks plugin $2 at version $3 in the new directory $1, with
# [lockfile].min_release_age_days = $4 if given, which needs no checksum and so
# no download. Version latest is written as the bare id: the config file takes
# no "<id>=latest".
lock_in() {
  local flag="" entry="$2=$3"
  if [ "$3" = latest ]; then
    entry="$2"
  fi
  mkdir "$1"
  printf '[container]\nservice_name = "dev"\nusername = "dev"\nimage = "ubuntu"\nimage_version = "24.04"\n\n[plugins]\nenable = ["%s"]\n' \
    "$entry" >"$1/cocoon.toml"
  if [ -n "${4:-}" ]; then
    printf '\n[lockfile]\nmin_release_age_days = %s\n' "$4" >>"$1/cocoon.toml"
  else
    flag="$(lock_flag "$2")"
  fi
  (cd "$1" && "$cocoon" lock ${flag:+"$flag"})
}

# locked_version prints the version in the lock of the one plugin in directory $1.
locked_version() { sed -n "s/^version = '\(.*\)'$/\1/p" "$1/cocoon.lock"; }

# reason prints cocoon's error in output $1, without the advice in the lines after it.
reason() { sed -n '/^cocoon: /{s///p;q;}' <<<"$1"; }

# check_dates locks plugin $1 under min_release_age_days. A version other than
# that of the lock in directory $2, which has no such limit, shows that cocoon
# read the dates and the list of older versions. It sets problem when neither
# try chooses one, else dated to what was checked.
check_dates() {
  local id="$1" dir="$2" days=365 latest chosen out published
  latest="$(locked_version "$dir")"
  if ! out="$(lock_in "$dir-365" "$id" latest "$days" 2>&1)"; then
    echo "$out"
    # The last YYYY-MM-DD of the failed output is the day the latest was published.
    published="$(grep -oE '[0-9]{4}-[0-9]{2}-[0-9]{2}' <<<"$out" | tail -n 1)" || true
    if [ -z "$published" ]; then
      problem="min_release_age_days = 365: $(reason "$out")"
      return
    fi
    # No version may be 365 days old. One older than the latest is enough, so
    # ask for a day more than the age of the latest. 365 is the most cocoon takes.
    days=$((($(date -u +%s) - $(date -u -d "$published" +%s)) / 86400 + 1))
    if [ "$days" -gt 365 ]; then
      days=365
    fi
    if ! out="$(lock_in "$dir-retry" "$id" latest "$days" 2>&1)"; then
      echo "$out"
      problem="min_release_age_days = 365, then $days (the latest is of $published): $(reason "$out")"
      return
    fi
    dir="$dir-retry"
  else
    dir="$dir-365"
  fi
  echo "$out"
  chosen="$(locked_version "$dir")"
  if [ -z "$latest" ] || [ -z "$chosen" ]; then
    problem="min_release_age_days = $days: no version in the lock"
  elif [ "$chosen" != "$latest" ]; then
    dated="min_release_age_days = $days chose $chosen"
  elif [ -z "${published:-}" ]; then
    dated="only the date of the latest checked: it is at least 365 days old"
  else
    problem="min_release_age_days = $days chose the latest, $latest, of $published"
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
  start=$SECONDS
  problem=""
  dated=""
  if version="$(version_of "$id")"; then
    if lock_in "$dir" "$id" "$version"; then
      problem="$(check_lock "$id" "$dir/cocoon.lock")" || true
      if [ -z "$problem" ] && [ "$version" = latest ]; then
        check_dates "$id" "$dir"
      fi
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
    echo "ok: $id=$version ($((SECONDS - start))s)${dated:+, $dated}"
  fi
done

if [ "${#fails[@]}" -gt 0 ]; then
  echo "lock-resolve: ${#fails[@]} plugin(s) failed: ${fails[*]}" >&2
  exit 1
fi
echo "lock-resolve: all ${#plugins[@]} plugin(s) locked"
