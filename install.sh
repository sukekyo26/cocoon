#!/usr/bin/env sh
# install.sh — fetch the latest cocoon release and drop it into your PATH.
#
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/sukekyo26/cocoon/main/install.sh | sh
#
# Environment overrides:
#   COCOON_VERSION       Pin to a specific version (e.g. "0.1.0"); default "latest".
#   COCOON_INSTALL_DIR   Where to drop the binary; default "$HOME/.local/bin".
#   COCOON_REPO          GitHub repository slug; default "sukekyo26/cocoon".
#   COCOON_API_BASE      GitHub API base URL; default "https://api.github.com".
#                        Useful for GitHub Enterprise Server or test mocks.
#   COCOON_RELEASE_BASE  GitHub release host; default "https://github.com".
#   COCOON_API_TOKEN     Optional bearer token sent to COCOON_API_BASE. Lifts the
#                        anonymous rate limit (60 req/hour per IP → 5000 with a
#                        GitHub token); typically only set in CI / automation.
#   COCOON_INSTALL_TIMEOUT  Seconds to wait for an answer while nothing comes, for
#                        each request; default "120".
#
# The script verifies the binary's SHA-256 against the SHA256SUMS asset
# from the same release before installing.

set -eu

# Color output when stderr is a TTY (and NO_COLOR is unset) or when
# FORCE_COLOR is set. NO_COLOR wins over FORCE_COLOR per no-color.org.
if [ -n "${NO_COLOR:-}" ]; then
  C_RED=''
  C_RST=''
elif [ -n "${FORCE_COLOR:-}" ] || [ -t 2 ]; then
  C_RED=$(printf '\033[31m')
  C_RST=$(printf '\033[0m')
else
  C_RED=''
  C_RST=''
fi

REPO="${COCOON_REPO:-sukekyo26/cocoon}"
INSTALL_DIR="${COCOON_INSTALL_DIR:-$HOME/.local/bin}"
VERSION="${COCOON_VERSION:-latest}"
API_BASE="${COCOON_API_BASE:-https://api.github.com}"
RELEASE_BASE="${COCOON_RELEASE_BASE:-https://github.com}"
# Strip a single trailing slash so callers may pass either ".../api/v3" or
# ".../api/v3/" without producing "//<rest>" URLs that some mirrors / GHES
# reverse proxies reject.
API_BASE="${API_BASE%/}"
RELEASE_BASE="${RELEASE_BASE%/}"
API_TOKEN="${COCOON_API_TOKEN:-}"
TIMEOUT="${COCOON_INSTALL_TIMEOUT:-120}"

err() { printf "%scocoon-install: %s%s\n" "$C_RED" "$*" "$C_RST" >&2; }
die() {
  err "$*"
  exit 1
}

require() {
  command -v "$1" >/dev/null 2>&1 || die "missing required tool: $1"
}

# The digits are listed: a range may take more in some locales.
case "$TIMEOUT" in
  '' | 0* | *[!0123456789]* | ??????*)
    die "COCOON_INSTALL_TIMEOUT must be a number of seconds from 1 to 99999, in digits alone"
    ;;
esac

# fetch writes what is at the URL $1 to the file $2, sending the header $3 if there is one. An answer that says the
# server is in trouble is tried again up to three times; a server or a proxy that goes silent for TIMEOUT seconds is
# given up on (curl ends with 28). Call it neither in $(...) nor in a pipe: its die would end that subshell alone.
# curl's own --retry is not used: some builds of curl 8.14.1 then end with 0 on a 404 or a transfer cut short.
# LIMIT: a connection refused or cut, or a name not found, is not tried again; add its exit code if it comes up.
# LIMIT: the whole download has no time limit: a slow server that keeps sending is waited for to the end.
fetch() {
  for pause in 1 2 4 ''; do
    rc=0
    status=$(curl -fsSL --proto '=https' --tlsv1.2 --connect-timeout "$TIMEOUT" --speed-limit 1 --speed-time "$TIMEOUT" \
      -w '%{http_code}' ${3:+-H "$3"} "$1" -o "$2") || rc=$?
    [ "$rc" -ne 0 ] || return 0
    [ "$rc" -ne 28 ] ||
      die "download failed: $1; check your network and proxy and run it again; COCOON_INSTALL_TIMEOUT sets how many seconds to wait for an answer (now $TIMEOUT)"
    case "$status" in
      408 | 429 | 500 | 502 | 503 | 504) ;;
      *) return 1 ;;
    esac
    if [ -z "$pause" ]; then
      printf 'cocoon-install: %s still answers %s after 4 tries; GitHub may be having trouble, try again later\n' "$1" "$status" >&2
      return 1
    fi
    printf 'cocoon-install: %s answered %s; trying again in %s s\n' "$1" "$status" "$pause" >&2
    sleep "$pause"
  done
}

require curl
require uname
require mktemp

# sha256: portable wrapper. Linux ships coreutils `sha256sum`; macOS ships
# `shasum` (Perl) which prints the same `<hash>  <filename>` format under
# `-a 256`. Both need to work because install.sh declares darwin support.
if command -v sha256sum >/dev/null 2>&1; then
  sha256() { sha256sum "$@"; }
elif command -v shasum >/dev/null 2>&1; then
  sha256() { shasum -a 256 "$@"; }
else
  die "missing required tool: sha256sum or shasum"
fi

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$os" in
  linux | darwin) ;;
  *) die "unsupported OS: $os (cocoon supports linux and darwin)" ;;
esac

arch=$(uname -m)
case "$arch" in
  x86_64 | amd64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) die "unsupported architecture: $arch" ;;
esac

tmp=$(mktemp -d)
# dash does not run the EXIT trap when a signal ends it.
# LIMIT: a signal sent to the shell alone (kill, timeout) waits for the curl running, up to COCOON_INSTALL_TIMEOUT
# seconds, or to the end of a slow download; Ctrl+C reaches curl too. Run curl in the background and wait for it if
# that wait comes to matter.
trap 'rm -rf "$tmp"' EXIT
trap 'rm -rf "$tmp"; trap - INT; kill -INT $$' INT
trap 'rm -rf "$tmp"; trap - TERM; kill -TERM $$' TERM

if [ "$VERSION" = "latest" ]; then
  releases_url="$API_BASE/repos/$REPO/releases/latest"
  fetch "$releases_url" "$tmp/release.json" "${API_TOKEN:+Authorization: Bearer $API_TOKEN}" ||
    die "failed to fetch release metadata: $releases_url (no release yet, or GitHub's API rate limit); try again later, or set COCOON_VERSION to a version, which skips the API"
  tag=$(sed -n 's/.*"tag_name": *"\(v\{0,1\}[^"]*\)".*/\1/p' "$tmp/release.json" | head -n1)
  [ -n "$tag" ] || die "could not parse tag_name from GitHub API response for $REPO"
else
  case "$VERSION" in
    v*) tag="$VERSION" ;;
    *) tag="v$VERSION" ;;
  esac
fi

# tag_name is "v0.1.0"; strip the "v" so the asset filename matches.
version=${tag#v}

asset="cocoon-$os-$arch"
base="$RELEASE_BASE/$REPO/releases/download/$tag"

err "downloading $asset@$version"
fetch "$base/$asset" "$tmp/$asset" || die "download failed: $base/$asset"
fetch "$base/SHA256SUMS" "$tmp/SHA256SUMS" || die "download failed: $base/SHA256SUMS"

expected=$(grep "  $asset\$" "$tmp/SHA256SUMS" | awk '{print $1}')
[ -n "$expected" ] || die "$asset not listed in SHA256SUMS"
actual=$(sha256 "$tmp/$asset" | awk '{print $1}')
[ "$expected" = "$actual" ] || die "checksum mismatch ($actual != $expected)"

mkdir -p "$INSTALL_DIR"
mv "$tmp/$asset" "$INSTALL_DIR/cocoon"
chmod +x "$INSTALL_DIR/cocoon"

err "installed cocoon $version to $INSTALL_DIR/cocoon"
case ":$PATH:" in
  *:"$INSTALL_DIR":*) ;;
  *) err "note: $INSTALL_DIR is not in PATH; add it to ~/.profile or ~/.zshrc" ;;
esac
