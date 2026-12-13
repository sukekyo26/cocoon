#!/usr/bin/env bash
# Fail when the build left an entry under /usr/local or /opt that root does
# not own and the base image did not already have: a root install RUN that
# unpacked a tarball keeping its owner (the tarball's uid, 1000 or 1001, can
# be the container user's). Run inside a built image as root:
#
#   docker run --rm -i -u root -v <list>:/tmp/base-nonroot:ro --entrypoint bash \
#     <image> -s /tmp/base-nonroot < e2e/check-root-owned.sh
#
# Args:  <list>  the base image's own such paths, one per line (may be empty)
# Exit:  0 ok, 1 a check failed (printed), 2 could not check
set -uo pipefail

base="${1:-}"
[ -r "$base" ] || {
  echo "check-root-owned: cannot read the base image's list '$base'" >&2
  exit 2
}
dirs=()
for d in /usr/local /opt; do
  [ -d "$d" ] && dirs+=("$d")
done
[ "${#dirs[@]}" -gt 0 ] || exit 0

# LIMIT: the trees a plugin hands to the user on purpose are listed by hand
# (flutter, android-sdk); add one when another plugin chowns its install dir.
if ! found="$(find "${dirs[@]}" -xdev ! -uid 0 \
  ! -path /usr/local/flutter ! -path '/usr/local/flutter/*' \
  ! -path /usr/local/android-sdk ! -path '/usr/local/android-sdk/*' -print)"; then
  echo "check-root-owned: find failed" >&2
  exit 2
fi
[ -n "$found" ] || exit 0
added="$(grep -vxF -f "$base" <<<"$found")"
grep_rc=$?
# 1 is "every entry is the base image's own"; 2 and up is grep failing.
if [ "$grep_rc" -ge 2 ]; then
  echo "check-root-owned: grep failed (exit $grep_rc) on '$base'" >&2
  exit 2
fi
[ -n "$added" ] || exit 0

echo "check-root-owned: $(wc -l <<<"$added") entries under ${dirs[*]} are not root's (first 20):" >&2
head -n 20 <<<"$added" | while IFS= read -r p; do
  stat -c '  %u:%g %n' "$p" >&2
done
exit 1
