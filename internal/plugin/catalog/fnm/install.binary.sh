#!/usr/bin/env bash
# Install fnm (Fast Node Manager) (https://github.com/Schniz/fnm)
#
# Inputs (env):
#   PIN              : fnm version without leading "v" (e.g. "1.39.0"); empty = latest
#   CHECKSUM_AMD64   : sha256 of fnm-linux.zip; empty to skip verification
#   CHECKSUM_ARM64   : sha256 of fnm-arm64.zip; empty to skip verification
#   RC_FILE          : absolute path to the user's login-shell rc file
#   RC_SYNTAX        : "posix" (bash/zsh) or "fish"
#   LOGIN_SHELL      : "bash" / "zsh" / "fish" — picks `fnm env --shell <shell>`
set -euo pipefail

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

ARCH="$(dpkg --print-architecture)"
case "$ARCH" in
  amd64)
    ASSET="fnm-linux.zip"
    CHECKSUM="$CHECKSUM_AMD64"
    ;;
  arm64)
    ASSET="fnm-arm64.zip"
    CHECKSUM="$CHECKSUM_ARM64"
    ;;
  *)
    echo "fnm: unsupported architecture: $ARCH" >&2
    exit 1
    ;;
esac

if [ -n "$PIN" ]; then
  VERSION="$PIN"
else
  VERSION=$(curl -fsSLI --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
    -o /dev/null -w '%{url_effective}' https://github.com/Schniz/fnm/releases/latest |
    sed 's|.*/tag/v||')
fi

curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
  "https://github.com/Schniz/fnm/releases/download/v${VERSION}/${ASSET}" -o /tmp/fnm.zip

if [ -n "$CHECKSUM" ]; then
  echo "${CHECKSUM}  /tmp/fnm.zip" | sha256sum -c -
else
  printf '%sWARNING: SHA256 verification skipped for fnm (no checksum recorded; run cocoon lock, then cocoon gen)%s\n' "$C_YEL" "$C_RST" >&2
fi

mkdir -p "$HOME/.local/bin"
unzip -oq /tmp/fnm.zip fnm -d "$HOME/.local/bin"
chmod 0755 "$HOME/.local/bin/fnm"
rm /tmp/fnm.zip
"$HOME/.local/bin/fnm" --version

# fnm env makes one symlink per shell in $XDG_RUNTIME_DIR, else in
# ~/.local/state, a volume where they would pile up across rebuilds.
shell="${LOGIN_SHELL:-bash}"
if [ "${RC_SYNTAX:-posix}" = "fish" ]; then
  # shellcheck disable=SC2016
  cocoon_rc_add 'env XDG_RUNTIME_DIR=/tmp $HOME/.local/bin/fnm env --use-on-cd --shell fish | source'
else
  cocoon_rc_add "eval \"\$(XDG_RUNTIME_DIR=/tmp \$HOME/.local/bin/fnm env --use-on-cd --shell ${shell})\""
  cocoon_rc_add '# bash and zsh remember where they found node: forget it, or the first fnm install and use in a shell go unseen.'
  # shellcheck disable=SC2016
  cocoon_rc_add 'fnm() { command fnm "$@"; set -- $?; hash -r; return "$1"; }'
fi
