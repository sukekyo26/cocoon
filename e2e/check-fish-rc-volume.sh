#!/usr/bin/env bash
# Fail when fish does not read the image's rc exactly once with an older
# image's ~/.config volume mounted, or when root reads it. Run inside a built
# fish image, with a non-empty volume at the user's ~/.config:
#
#   docker run --rm -i -u <user> -e HOME=/home/<user> -v <vol>:/home/<user>/.config \
#     --entrypoint bash <image> -s user < e2e/check-fish-rc-volume.sh
#   docker run --rm -i -u root -e HOME=/home/<user> --entrypoint bash <image> \
#     -s root < e2e/check-fish-rc-volume.sh
#
# Args:  user | root   who runs it; root keeps HOME at the user's home, so only
#                      the uid guard keeps it from reading the user's rc
# Exit:  0 ok, 1 wrong count (printed), 2 could not check
#
# The rc's last line sources ~/.cocoon/.shellrc.fish; the line added there
# counts how many times fish read the rc.
set -uo pipefail

who="${1:-}"
case "$who" in
  user) want='n=1' ;;
  root) want='n=' ;;
  *)
    echo "check-fish-rc-volume: unknown runner '$who' (user | root)" >&2
    exit 2
    ;;
esac

# shellcheck disable=SC2016
printf '%s\n' 'set -gx COCOON_E2E_RC (math (set -q COCOON_E2E_RC; and echo $COCOON_E2E_RC; or echo 0) + 1)' \
  >>"$HOME/.cocoon/.shellrc.fish" || exit 2

fail=0
for mode in '-c' '-l -i -c'; do
  # shellcheck disable=SC2016,SC2086
  got=$(env -u COCOON_E2E_RC fish $mode 'echo "n=$COCOON_E2E_RC"' </dev/null 2>&1 | grep '^n=')
  if [ "$got" != "$want" ]; then
    echo "check-fish-rc-volume: $who fish $mode printed '$got', want '$want'" >&2
    fail=1
  fi
done
exit "$fail"
