#!/usr/bin/env bash
# Fail when npm's global prefix does not follow the user: the user's
# ~/.npm-global from a shell-less exec, sh -c and bash -c, and never a dir
# under the user's home for root. Installs a local tarball (npm pack, no
# registry) as the user and as root to prove it. Run inside a built image as
# root:
#
#   docker run --rm -i -u root --entrypoint bash <image> -s <user> < e2e/check-npm-prefix.sh
#
# Args:  <user>  the container user
# Exit:  0 ok (or the image has no npm), 1 a check failed (printed),
#        2 could not check
set -uo pipefail

user="${1:-}"
[ -n "$user" ] || {
  echo "check-npm-prefix: no user given" >&2
  exit 2
}
if ! command -v npm >/dev/null 2>&1; then
  echo "check-npm-prefix: no npm in the image, skipped"
  exit 0
fi
home="$(getent passwd "$user" | cut -d: -f6)"
[ -n "$home" ] || {
  echo "check-npm-prefix: no user '$user'" >&2
  exit 2
}
want="$home/.npm-global"
fail=0

# docker exec -u <user> sets HOME from passwd and keeps the image's ENV.
as_user() { runuser -u "$user" -- env HOME="$home" "$@"; }

root_prefix="$(cd / && npm config get prefix)"
case "$root_prefix/" in
  "$home"/*)
    echo "check-npm-prefix: root's npm prefix is $root_prefix, under $home" >&2
    fail=1
    ;;
esac
for label in exec "sh -c" "bash -c"; do
  case "$label" in
    exec) got="$(cd / && as_user npm config get prefix)" ;;
    "sh -c") got="$(cd / && as_user sh -c 'npm config get prefix')" ;;
    *) got="$(cd / && as_user bash -c 'npm config get prefix')" ;;
  esac
  if [ "$got" != "$want" ]; then
    echo "check-npm-prefix: $user's npm prefix ($label) is '$got', want '$want'" >&2
    fail=1
  fi
done

work="$(mktemp -d)" || exit 2
mkdir -p "$work/pkg" || exit 2
printf '%s\n' '{"name":"cocoon-npm-check","version":"1.0.0","bin":{"cocoon-npm-check":"cli.js"}}' \
  >"$work/pkg/package.json" || exit 2
printf '%s\n' '#!/usr/bin/env node' 'console.log("ok")' >"$work/pkg/cli.js" || exit 2
(cd "$work" && npm pack --silent ./pkg >/dev/null) || {
  echo "check-npm-prefix: npm pack failed" >&2
  exit 2
}
tgz="$work/cocoon-npm-check-1.0.0.tgz"
chmod -R a+rX "$work" || exit 2

# shellcheck disable=SC2016 # $1 is expanded by the inner bash
npm_i_g='npm install -g --no-audit --no-fund --loglevel=error "$1"'
if ! (cd / && as_user bash -c "$npm_i_g" sh "$tgz"); then
  echo "check-npm-prefix: $user's npm install -g (bash -c) failed" >&2
  fail=1
elif [ ! -x "$want/bin/cocoon-npm-check" ] ||
  [ "$(stat -c %U "$want/lib/node_modules/cocoon-npm-check")" != "$user" ]; then
  echo "check-npm-prefix: $user's npm install -g did not land in $want as $user" >&2
  ls -la "$want/bin" "$want/lib/node_modules" >&2 2>/dev/null
  fail=1
fi

# The image already has root-owned entries under the home (the workspace
# dir, the image-sync snapshots): compare before and after.
root_owned() { find "$home" -xdev -user root 2>/dev/null | LC_ALL=C sort; }
before="$(root_owned)"
if ! (cd / && bash -c "$npm_i_g" sh "$tgz"); then
  echo "check-npm-prefix: root's npm install -g failed" >&2
  fail=1
fi
added="$(LC_ALL=C comm -13 <(printf '%s\n' "$before") <(root_owned))"
if [ -n "$added" ]; then
  echo "check-npm-prefix: root's npm install -g left root-owned files under $home:" >&2
  printf '%s\n' "$added" | head -n 20 >&2
  fail=1
fi

rm -rf "$work"
exit "$fail"
