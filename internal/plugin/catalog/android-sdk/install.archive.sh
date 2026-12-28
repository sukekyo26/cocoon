#!/usr/bin/env bash
# Install Android SDK command-line tools (https://developer.android.com/tools)
#
# Inputs (env):
#   PIN                       : commandline-tools BUILD_NUMBER (e.g. "11076708"); empty = latest
#                               (read from the stable cmdline-tools;latest package in
#                               https://dl.google.com/android/repository/repository2-3.xml)
#   CHECKSUM_AMD64            : sha256 of commandline-tools zip; falls back to
#                               CHECKSUM_ARM64 when empty (verification is skipped only
#                               when both are empty)
#   CHECKSUM_ARM64            : same artifact — dl.google.com ships one linux zip for
#                               every arch, so the same SHA pins both; consulted as a
#                               fallback when CHECKSUM_AMD64 is empty
#   ANDROID_SDK_API_LEVEL     : platform API level (e.g. "35"); supplied via [install.extra_versions]
#   ANDROID_SDK_BUILD_TOOLS   : build-tools version (e.g. "35.0.0"); supplied via [install.extra_versions]
#   ANDROID_SDK_EXTRA_PACKAGES: space-separated extra sdkmanager package ids (e.g.
#                               "emulator system-images;android-36;google_apis;x86_64");
#                               supplied via [install.extra_versions] as a list knob.
#                               Empty = install only the three baseline packages
set -euo pipefail

# The two extra_versions inputs are always emitted by the generator (with
# the plugin.toml default when [plugins.options] omits them). Guard at the
# entry rather than at the sdkmanager call: ${VAR:?msg} identifies the
# offending plugin input by name, instead of bash's generic "unbound" or
# sdkmanager's confusing "platforms;android-" / "build-tools;" error on
# an empty workspace override.
: "${ANDROID_SDK_API_LEVEL:?empty/unset — set api_level on android-sdk in [plugins.options], or restore the plugin.toml default}"
: "${ANDROID_SDK_BUILD_TOOLS:?empty/unset — set build_tools on android-sdk in [plugins.options], or restore the plugin.toml default}"

# extra_packages is opt-in, so an empty value is valid: read splits it into a
# zero-length array and the sdkmanager call below degrades to the baseline
# three. The ids contain ';', so whitespace is the only usable separator.
read -r -a EXTRA_PACKAGES <<<"${ANDROID_SDK_EXTRA_PACKAGES:-}"

# Yellow WARNING when stderr is a TTY (and NO_COLOR is unset) or
# FORCE_COLOR is set. NO_COLOR wins per no-color.org.
if [ -n "${NO_COLOR:-}" ]; then
  C_YEL=''
  C_RST=''
elif [ -n "${FORCE_COLOR:-}" ] || [ -t 2 ]; then
  C_YEL=$'\033[33m'
  C_RST=$'\033[0m'
else
  C_YEL=''
  C_RST=''
fi

# dl.google.com ships one linux command-line tools zip for every arch (not that
# every release runs on arm64: see the arm64 check below). plugin.toml declares
# shared_checksum, so cocoon gen passes the same checksum on both halves.
ARCH="$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')"
case "$ARCH" in
  amd64) CHECKSUM="$CHECKSUM_AMD64" ;;
  arm64) CHECKSUM="$CHECKSUM_ARM64" ;;
  *) CHECKSUM="$CHECKSUM_AMD64" ;;
esac

# Resolve the BUILD_NUMBER from the SDK repository XML that sdkmanager itself
# reads: the stable (channel-0) cmdline-tools;latest package names its linux
# archive commandlinetools-linux-<BUILD_NUMBER>_latest.zip. This is the
# "upstream latest" the version_capable contract (docs/plugins.md) requires
# when $PIN is empty. If it cannot be read, fail loud rather than guessing.
# LIMIT: reads repository2-3.xml only; if Google stops updating it in favour of
# a newer repository2-N.xml, latest goes stale silently. Switch to that one then.
if [ -n "$PIN" ]; then
  BUILD_NUMBER="$PIN"
else
  REPO_XML_URL="https://dl.google.com/android/repository/repository2-3.xml"
  # A failed download leaves an empty file, which stops with the error below.
  curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
    "$REPO_XML_URL" -o /tmp/android-repository.xml || : >/tmp/android-repository.xml
  # sed puts each element on its own line so the XML's own line breaks do not
  # matter. awk reads to the end and prints in END: exiting early would SIGPIPE
  # sed, and pipefail would then throw away a number already found and stop
  # with the error below. Preview channels can carry the same path, so only
  # the channel-0 package counts, and only when it is neither a preview nor
  # obsolete. cocoon lock reads the list by the same rules (sdkVersions).
  BUILD_NUMBER=$(sed 's/>/>\n/g' /tmp/android-repository.xml | awk '
    /<remotePackage[^>]*path="cmdline-tools;latest"/ { inpkg = !/obsolete="true"/; stable = 0; preview = 0; zip = "" }
    inpkg && /<channelRef[^>]*ref="channel-0"/ { stable = 1 }
    inpkg && /<preview>/ { preview = 1 }
    inpkg && zip == "" && match($0, /commandlinetools-linux-[0-9]+_latest\.zip/) {
      zip = substr($0, RSTART, RLENGTH)
    }
    inpkg && /<\/remotePackage>/ {
      if (stable && !preview && zip != "" && found == "") found = zip
      inpkg = 0
    }
    END { gsub(/[^0-9]/, "", found); print found }
  ') || BUILD_NUMBER=""
  rm /tmp/android-repository.xml
  case "$BUILD_NUMBER" in
    '' | *[!0-9]*)
      echo "ERROR: failed to resolve latest commandline-tools BUILD_NUMBER from ${REPO_XML_URL}." >&2
      echo "       Pin explicitly in the enable array: \"android-sdk=<BUILD_NUMBER>\"" >&2
      echo "       (the number is in the commandlinetools-linux-<BUILD_NUMBER>_latest.zip URL" >&2
      echo "       of the stable cmdline-tools;latest package at the URL above)." >&2
      exit 1
      ;;
  esac
  echo "android-sdk: latest commandline-tools BUILD_NUMBER=${BUILD_NUMBER} (stable cmdline-tools;latest in ${REPO_XML_URL})"
fi

# Local mirror of [install.env].ANDROID_HOME. The Dockerfile emits the ENV
# line AFTER the install RUN, so this script cannot rely on it during the
# build itself — keep the path in lockstep with plugin.toml.
ANDROID_SDK_ROOT="/usr/local/android-sdk"

curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
  "https://dl.google.com/android/repository/commandlinetools-linux-${BUILD_NUMBER}_latest.zip" \
  -o /tmp/android-cmdline-tools.zip

if [ -n "$CHECKSUM" ]; then
  echo "${CHECKSUM}  /tmp/android-cmdline-tools.zip" | sha256sum -c -
else
  printf '%sWARNING: SHA256 verification skipped for Android SDK (no checksum recorded; pin a version, run cocoon lock --download, then cocoon gen)%s\n' "$C_YEL" "$C_RST" >&2
fi

# The zip ships a top-level "cmdline-tools/" dir, but sdkmanager expects the
# layout "<root>/cmdline-tools/latest/" so it can later co-exist with other
# versioned cmdline-tools releases. Stage into a scratch dir, then relocate.
rm -rf /tmp/android-out "${ANDROID_SDK_ROOT}"
mkdir -p "${ANDROID_SDK_ROOT}/cmdline-tools"
unzip -q /tmp/android-cmdline-tools.zip -d /tmp/android-out
mv /tmp/android-out/cmdline-tools "${ANDROID_SDK_ROOT}/cmdline-tools/latest"
rm -rf /tmp/android-out /tmp/android-cmdline-tools.zip

SDKMANAGER="${ANDROID_SDK_ROOT}/cmdline-tools/latest/bin/sdkmanager"

# commandline-tools 24.0+ hand sdkmanager to the Android CLI, which downloads
# itself (~275MB) into ANDROID_USER_HOME (default ~/.android) and sends usage
# metrics unless run with --no-metrics (DO_NOT_TRACK does not stop it).
# sdkmanager runs $ANDROID_CLI_BIN when set. The Java-only releases ignore
# ANDROID_CLI_BIN and write their repository cache to ANDROID_USER_HOME. Keep
# both in a scratch home that never reaches the image.
CLI_HOME="$(mktemp -d)"
trap 'rm -rf "$CLI_HOME"' EXIT
printf '#!/bin/sh\nexec %s --no-metrics "$@"\n' \
  "${ANDROID_SDK_ROOT}/cmdline-tools/latest/bin/android" >"$CLI_HOME/android-no-metrics"
chmod +x "$CLI_HOME/android-no-metrics"
export ANDROID_USER_HOME="$CLI_HOME" ANDROID_CLI_BIN="$CLI_HOME/android-no-metrics"

# Accept all SDK licences non-interactively. `yes` exits with SIGPIPE once
# sdkmanager closes stdin; `|| true` keeps the pipeline non-fatal under
# `set -euo pipefail`. sdkmanager itself surfaces real failures via the next
# `sdkmanager` call's exit status.
yes 2>/dev/null | "${SDKMANAGER}" --sdk_root="${ANDROID_SDK_ROOT}" --licenses >/dev/null || true

PACKAGES=(
  "platform-tools"
  "platforms;android-${ANDROID_SDK_API_LEVEL}"
  "build-tools;${ANDROID_SDK_BUILD_TOOLS}"
  "${EXTRA_PACKAGES[@]}"
)

sdk_install_failed() {
  echo "ERROR: $1" >&2
  echo "       api_level=\"${ANDROID_SDK_API_LEVEL}\", build_tools=\"${ANDROID_SDK_BUILD_TOOLS}\"," >&2
  echo "       extra_packages=\"${ANDROID_SDK_EXTRA_PACKAGES:-}\"" >&2
  echo "       Check those values in [plugins.options].android-sdk against the ids" >&2
  echo "       listed by \`sdkmanager --list\` (a typo in a package id fails here)." >&2
  exit 1
}

status=0
"${SDKMANAGER}" --sdk_root="${ANDROID_SDK_ROOT}" "${PACKAGES[@]}" || status=$?
# From 23.0, sdkmanager hands over to bin/android, which ships for x86-64 only.
# Where it cannot run, sdkmanager returns the shell's 126 or 127; an emulator may
# give a higher status. The Java-only releases return 1 for a mistyped id.
if [ "$ARCH" = arm64 ] && [ "$status" -ge 126 ] &&
  [ -e "${ANDROID_SDK_ROOT}/cmdline-tools/latest/bin/android" ]; then
  echo "ERROR: android-sdk: command-line tools ${BUILD_NUMBER} cannot install on arm64." >&2
  echo "       Their sdkmanager runs bin/android, an x86-64 binary that does not run on arm64." >&2
  echo "       Pin a release whose sdkmanager is Java-only in the enable array:" >&2
  echo "       \"android-sdk=14742923\" (command-line tools 20.0)," >&2
  echo "       then run cocoon gen (after cocoon lock, if the project has a cocoon.lock)." >&2
  exit 1
fi
if [ "$status" -ne 0 ]; then
  sdk_install_failed "sdkmanager failed to install the requested packages."
fi

# commandline-tools 24.0+ hands sdkmanager to the Android CLI, which exits 0
# even for a package id it cannot find, so check that each id landed: an id
# a;b;c installs under <root>/a/b/c. Entries starting with "-" are sdkmanager
# options passed through extra_packages, not package ids.
MISSING=()
for pkg in "${PACKAGES[@]}"; do
  case "$pkg" in -*) continue ;; esac
  [ -d "${ANDROID_SDK_ROOT}/${pkg//;//}" ] || MISSING+=("$pkg")
done
if [ "${#MISSING[@]}" -gt 0 ]; then
  sdk_install_failed "sdkmanager exited 0 but did not install: ${MISSING[*]}"
fi

# The Android CLI makes cli/analytics only when it records metrics, so its
# presence means --no-metrics did not reach it.
if [ -e "$CLI_HOME/cli/analytics" ]; then
  echo "ERROR: the Android CLI recorded usage metrics during this build." >&2
  echo "       The sdkmanager of this command-line tools release does not run \$ANDROID_CLI_BIN," >&2
  echo "       so android-sdk could not pass --no-metrics to the Android CLI." >&2
  echo "       Pin a Java-only release in the enable array: \"android-sdk=14742923\" (command-line tools 20.0)." >&2
  exit 1
fi

# The emulator is a native binary whose runtime deps the SDK does not carry.
# Look for the installed directory, not for "emulator" in EXTRA_PACKAGES: a
# system image depends on the emulator, so sdkmanager installs it unasked.
# Installed here, not with the plugin's packages in plugin.toml, so the default build-only image stays
# free of them. The list names libraries the JDK also brings on some images
# (expat, nss, libpng), because it does not on others. Debian 13 and
# Ubuntu 24.04 renamed libpng16-16; apt resolves the old name there.
#
# Every build gets the newest emulator, which may need more, so load it once.
# -version needs no display or KVM; ANDROID_TMP keeps its crash database out of
# the image.
#
# Neither branch cleans the package manager's cache: the generator runs every
# plugin install RUN with it cache-mounted (see installRunTmpl), so it never
# reaches the image layer and wiping it would only throw away the index this
# and the next build reuse.
if [ -d "${ANDROID_SDK_ROOT}/emulator" ]; then
  # apt-get first: Debian and Ubuntu have a dnf package too, without repositories.
  if command -v apt-get >/dev/null; then
    PACKAGE_SECTION="[apt]"
    apt-get update
    apt-get install -y --no-install-recommends \
      libdrm2 libexpat1 libnss3 libpng16-16 libpulse0 libsm6 libxext6 libxi6 libxkbfile1
  else
    PACKAGE_SECTION="[dnf]"
    dnf install -y --setopt=install_weak_deps=False --allowerasing \
      expat libdrm libpng libSM libXext libXi libxkbfile nspr nss nss-util pulseaudio-libs
  fi
  if ! ANDROID_TMP="$CLI_HOME" "${ANDROID_SDK_ROOT}/emulator/emulator" -version; then
    echo "ERROR: android-sdk: the installed emulator does not start (its output is above)." >&2
    echo "       If a shared library is missing, add the package that has it to ${PACKAGE_SECTION}.packages," >&2
    echo "       then run cocoon gen and build again." >&2
    exit 1
  fi
fi

# The non-root container user owns ~/.android (license cache) and ~/.gradle
# via volumes, but the SDK tree itself lives under /usr/local. Chown inside
# the same RUN keeps the ownership flip in a single image layer.
chown -R "${USERNAME}:${USERNAME}" "${ANDROID_SDK_ROOT}"
