#!/usr/bin/env bash
# Fail when a dir on the way to a mount under the home is not the container
# user's or the user cannot write to it. Docker makes a missing mount point's
# parents root-owned, so the image must already have them as the user's. Run
# inside the container as the user, without a uid remap:
#
#   docker compose run --rm -T -e HOST_UID=1000 -e HOST_GID=1000 dev \
#     bash -s <dir>... <e2e/check-mount-parents.sh
#
# Args:  <dir>...  the dirs to check
# Exit:  0 ok, 1 a check failed (printed), 2 could not check (also when the
#        entrypoint left it running as root or not as HOST_UID:HOST_GID)
set -uo pipefail

[ "$#" -gt 0 ] || {
  echo "check-mount-parents: no dirs given" >&2
  exit 2
}
want="$(id -u):$(id -g)" || exit 2
if [ "$want" = "0:0" ] || [ "$want" != "${HOST_UID:-}:${HOST_GID:-}" ]; then
  echo "check-mount-parents: running as $want, want HOST_UID:HOST_GID (${HOST_UID:-unset}:${HOST_GID:-unset}) and not root" >&2
  exit 2
fi
rc=0
for d in "$@"; do
  if ! got="$(stat -c %u:%g "$d")"; then
    echo "check-mount-parents: cannot stat $d" >&2
    exit 2
  fi
  if [ "$got" != "$want" ]; then
    echo "check-mount-parents: $d is owned by $got, want $want" >&2
    rc=1
  elif ! { : >"$d/.cocoon-e2e-write" && rm -f "$d/.cocoon-e2e-write"; }; then
    echo "check-mount-parents: $d is $want's but not writable" >&2
    rc=1
  fi
done
exit "$rc"
