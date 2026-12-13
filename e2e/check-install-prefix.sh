#!/usr/bin/env bash
# Fail when go install, cargo install or deno install as the container user
# does not land under the user's home from a non-interactive sh -c and
# bash -c (which, like docker exec, read no rc file), when the image sets an install-root
# variable (GOPATH, CARGO_INSTALL_ROOT, DENO_INSTALL_ROOT) to anything but the
# user's dir, when a volume-backed dir of these tools already holds a
# root-owned entry in the built image, or when the user's rustup update
# fails with the image's rustup. Installs local sources only (no registry).
# Tools the image does not have are skipped. Run inside a built image as root:
#
#   docker run --rm -i -u root --entrypoint bash <image> -s <user> < e2e/check-install-prefix.sh
#
# Args:  <user>  the container user
# Exit:  0 ok, 1 a check failed (printed), 2 could not check
#
# Root's installs are not checked: the language images' fix and the go
# plugin put the user's dirs in the image ENV, which root sees too.
set -uo pipefail

user="${1:-}"
[ -n "$user" ] || {
  echo "check-install-prefix: no user given" >&2
  exit 2
}
home="$(getent passwd "$user" | cut -d: -f6)"
[ -n "$home" ] || {
  echo "check-install-prefix: no user '$user'" >&2
  exit 2
}
fail=0

# docker exec -u <user> sets HOME from passwd and keeps the image's ENV.
as_user() { runuser -u "$user" -- env HOME="$home" "$@"; }
has() { as_user sh -c 'command -v "$1" >/dev/null 2>&1' sh "$1"; }

work="$(mktemp -d)" || exit 2
chown "$user": "$work" || exit 2
trap 'rm -rf "$work"' EXIT

# <tool> <var> <dir>: the image's value of <var>, when set, must be <dir>
# (an empty value counts as set: some tools read it as "no root").
check_var() {
  if [ -n "${!2+x}" ] && [ "${!2}" != "$3" ]; then
    echo "check-install-prefix: $1: the image sets $2='${!2}', want '$3'" >&2
    fail=1
  fi
}

# <tool> <dir>: no root-owned entry under the volume-backed <dir> in the
# built image (a volume starts from the image's files).
check_owner() {
  [ -d "$2" ] || return 0
  local owned
  owned="$(find "$2" -xdev -user root -print 2>&1 | head -n 20)"
  if [ -n "$owned" ]; then
    echo "check-install-prefix: $1: root-owned entries under $2 in the image:" >&2
    printf '%s\n' "$owned" >&2
    fail=1
  fi
}

# <tool> <var> <bin dir> <name> <script>: run <script> as the user under sh -c
# and bash -c, with $1 the command to install, and expect
# <bin dir>/<name>-<shell> owned by the user, and first on the user's PATH
# when the image sets <var> (an image that leaves it to the tool's default
# may not put the dir on PATH).
check_install() {
  local tool="$1" var="$2" bindir="$3" name="$4" src="$5"
  local label bin got
  for label in sh bash; do
    bin="$name-$label"
    (cd "$work" && as_user "$label" -c "$src" "$label" "$bin") >"$work/$bin.log" 2>&1 || {
      echo "check-install-prefix: $tool: $user's install ($label) failed:" >&2
      tail -n 5 "$work/$bin.log" >&2
      fail=1
      continue
    }
    got="$bindir/$bin"
    [ -e "$got" ] || got="nowhere in $bindir"
    [ -z "${!var+x}" ] || got="$(as_user sh -c 'command -v "$1"' sh "$bin")"
    if [ "$got" != "$bindir/$bin" ] || [ "$(stat -c %U "$bindir/$bin" 2>/dev/null)" != "$user" ]; then
      echo "check-install-prefix: $tool: $user's install ($label) is at '$got', want '$bindir/$bin' owned by $user" >&2
      fail=1
    fi
  done
}

if has go; then
  check_var go GOPATH "$home/go"
  check_owner go "$home/go"
  # shellcheck disable=SC2016 # expanded by the inner sh
  go_src='mkdir -p "$1" && cd "$1" && printf "module %s\n\ngo 1.21\n" "$1" >go.mod && printf "package main\n\nfunc main() {}\n" >main.go && GOTOOLCHAIN=local GOPROXY=off GOFLAGS=-mod=mod go install .'
  check_install go GOPATH "$home/go/bin" cocoon-go "$go_src"
else
  echo "check-install-prefix: no go in the image, skipped"
fi

if has cargo; then
  check_var cargo CARGO_INSTALL_ROOT "$home/.cargo"
  check_owner cargo "$home/.cargo"
  # shellcheck disable=SC2016 # expanded by the inner sh
  cargo_src='cargo new -q --vcs none "$1" && cargo install -q --offline --path "$1"'
  check_install cargo CARGO_INSTALL_ROOT "$home/.cargo/bin" cocoon-cargo "$cargo_src"
  # The language image's rustup lives outside the user's home and updates
  # itself there (in $CARGO_HOME/bin); a rustup in the user's home (the rust
  # plugin) is not run, as its update would fetch a new toolchain.
  rustup_bin="$(command -v rustup)"
  if [ -n "$rustup_bin" ] && [ "${rustup_bin#"$home"/}" = "$rustup_bin" ]; then
    if ! (cd "$work" && as_user rustup update) >"$work/rustup.log" 2>&1; then
      echo "check-install-prefix: cargo: $user's rustup update failed:" >&2
      tail -n 5 "$work/rustup.log" >&2
      fail=1
    fi
  fi
else
  echo "check-install-prefix: no cargo in the image, skipped"
fi

if has deno; then
  check_var deno DENO_INSTALL_ROOT "$home/.deno"
  check_owner deno "$home/.deno"
  printf '%s\n' 'console.log("ok")' >"$work/check.ts" && chmod a+r "$work/check.ts" || exit 2
  check_install deno DENO_INSTALL_ROOT "$home/.deno/bin" cocoon-deno "deno install -q -g -n \"\$1\" $work/check.ts"
else
  echo "check-install-prefix: no deno in the image, skipped"
fi

exit "$fail"
