#!/usr/bin/env bash
# Install Android Studio (https://developer.android.com/studio)
#
# Inputs (env):
#   PIN            : "<version>-<codename>" (e.g. "2026.1.4.8-quail4-patch1");
#                    empty = the newest stable release in LIST_URL
#   CHECKSUM_AMD64 : sha256 of the Linux tarball; empty = the one in LIST_URL,
#                    else fail
#   CHECKSUM_ARM64 : unused (Android Studio for Linux is x86_64 only)
set -euo pipefail

ARCH="$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')"
if [ "$ARCH" != "amd64" ]; then
  echo "ERROR: Android Studio for Linux is x86_64 only (this image is ${ARCH})." >&2
  echo "       Remove android-studio from [plugins].enable on this architecture." >&2
  exit 1
fi

# Every release with its SHA-256, kept by JetBrains: Google has no such list.
LIST_URL="https://jb.gg/android-studio-releases-list.json"

# stop_at_list <reason>: the list does not give what the build needs.
stop_at_list() {
  echo "ERROR: cannot read the Android Studio releases in ${LIST_URL}: $1." >&2
  echo "       To build without the list, pin a version (\"android-studio=<version>-<codename>\"," >&2
  echo "       see https://developer.android.com/studio/archive) and set its SHA-256 as" >&2
  echo "       checksum_amd64 in [plugins.options].android-studio." >&2
  exit 1
}

CHECKSUM="${CHECKSUM_AMD64:-}"
if [ -z "$PIN" ] || [ -z "$CHECKSUM" ]; then
  curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
    "$LIST_URL" -o /tmp/android-studio-list.json || stop_at_list "the download failed"
fi

if [ -z "$PIN" ]; then
  # The same choice as [version.source.latest] in plugin.toml. jq 1.6 exits 0
  # on an empty input, so the output is checked too.
  PIN=$(jq -r '
    def numbers: split(".") | map(tonumber);
    [.. | objects | select(has("version") and has("channel"))
      | select(.channel == "Release" or .channel == "Patch")]
    | if all(.[]; .version | type == "string" and test("^[0-9]+(\\.[0-9]+)*$")) then .
      else error("a version is not dotted numbers") end
    | (map(.version | numbers) | max) as $newest
    | map(select((.version | numbers) == $newest))
    | if length == 1 then .[0] else error("no single newest stable release") end
    | .version as $version
    | [.. | objects | .link | strings
        | capture("/ide-zips/(?<version>[0-9.]+)/android-studio-(?<codename>[a-z0-9-]+)-linux\\.tar\\.gz$")
        | select(.version == $version) | .codename][0]
    | if . then "\($version)-\(.)" else error("no Linux tarball for \($version)") end
  ' /tmp/android-studio-list.json) || PIN=""
  [ -n "$PIN" ] || stop_at_list "no newest stable release found, so its format may have changed"
fi

# The tarball name carries the release codename, not the version, so both are
# needed to build the URL (the version-only name 404s). The version has no
# "-", so the first "-" of the pin separates the two.
if ! grep -qE '^[0-9.]+-[a-z0-9-]+$' <<<"$PIN"; then
  echo "ERROR: android-studio pin \"${PIN}\" is not <version>-<codename>." >&2
  echo "       Pin as \"android-studio=2026.1.4.8-quail4-patch1\": the version and codename" >&2
  echo "       are the two parts of .../ide-zips/<version>/android-studio-<codename>-linux.tar.gz" >&2
  echo "       at https://developer.android.com/studio/archive." >&2
  exit 1
fi
VERSION="${PIN%%-*}"
TARBALL="android-studio-${PIN#*-}-linux.tar.gz"
URL="https://dl.google.com/android/studio/ide-zips/${VERSION}/${TARBALL}"

# Stop before the ~1.5 GB download rather than install unverified.
if [ -z "$CHECKSUM" ]; then
  CHECKSUM=$(jq -r --arg path "/ide-zips/${VERSION}/${TARBALL}" \
    '[.. | objects | select(.link | strings | endswith($path)) | .checksum][0] // "none"' \
    /tmp/android-studio-list.json) || CHECKSUM=""
  [ -n "$CHECKSUM" ] || stop_at_list "its format may have changed"
  if ! grep -qE '^[0-9a-f]{64}$' <<<"$CHECKSUM"; then
    echo "ERROR: cannot verify Android Studio ${PIN}: ${LIST_URL}" >&2
    echo "       lists no SHA-256 for ${TARBALL}. Check the version. A release of the last few" >&2
    echo "       hours may not be listed yet: wait, or set checksum_amd64 in" >&2
    echo "       [plugins.options].android-studio. The current release's SHA-256 is at" >&2
    echo "       https://developer.android.com/studio." >&2
    exit 1
  fi
fi

# Not there when both the version and the checksum were given.
rm -f /tmp/android-studio-list.json

curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
  "$URL" -o /tmp/android-studio.tar.gz
echo "${CHECKSUM}  /tmp/android-studio.tar.gz" | sha256sum -c -

rm -rf /opt/android-studio
tar -xzf /tmp/android-studio.tar.gz -C /opt
rm -f /tmp/android-studio.tar.gz
if [ ! -x /opt/android-studio/bin/studio ]; then
  echo "ERROR: Android Studio ${VERSION} ships no native launcher (bin/studio)." >&2
  echo "       Pin a newer release in the enable array (see https://developer.android.com/studio/archive)." >&2
  exit 1
fi

# Launcher. Display forwarding (DISPLAY / WAYLAND_DISPLAY and the socket
# mounts) is host-specific and left to the user's cocoon.toml.
# shellcheck disable=SC2016 # the launcher expands $@ at run time
printf '%s\n' \
  '#!/bin/sh' \
  'exec /opt/android-studio/bin/studio "$@"' \
  >/usr/local/bin/android-studio
chmod 0755 /usr/local/bin/android-studio
