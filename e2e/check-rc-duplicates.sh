#!/usr/bin/env bash
# Fail when the rc files an interactive shell reads set the same thing twice.
# Run inside a built image as the container user:
#
#   docker run --rm -i -u <user> --entrypoint bash <image> -s <shell> < e2e/check-rc-duplicates.sh
#
# Args:  <shell>   bash | zsh | fish (the image's login shell)
# Env:   SKEL_DIR  where the base image's skel files are (default /etc/skel)
# Exit:  0 no duplicate, 1 duplicate found (printed), 2 could not check
#
# Only the files an interactive shell reads are checked (bash: ~/.bashrc;
# zsh: ~/.zshenv, ~/.zshrc; fish: conf.d/*.fish, ~/.cocoonrc.fish,
# config.fish). Login-only
# files are left out on purpose: rustup writes ~/.profile and ~/.bashrc
# alike, and the skel ~/.profile adds ~/.local/bin again after ~/.bashrc.
#
# Check A: source those files in a shell that reads no startup file itself,
# from an empty environment, and fail when PATH holds a directory twice.
# Catches duplicates written differently (set --export vs set -gx).
# Check B: fail when a setting line appears more often than in the skel files
# (Debian's skel .bashrc has `case "$TERM" in` twice of its own). Catches
# duplicates that dedupe themselves on PATH, such as rustup's env script.
#
# LIMIT: fish universal variables (fish_user_paths, written by
# fish_add_path) are not read under --no-config and are not checked.
set -uo pipefail

shell="${1:-}"
skel="${SKEL_DIR:-/etc/skel}"
base_path=/usr/local/bin:/usr/bin:/bin

case "$shell" in
  bash) files=(.bashrc) ;;
  zsh) files=(.zshenv .zshrc) ;;
  fish)
    files=()
    for f in "$HOME"/.config/fish/conf.d/*.fish; do
      [ -f "$f" ] && files+=("${f#"$HOME"/}")
    done
    # The image's rc, read from /etc/fish/config.fish, comes before the
    # user's config.fish.
    files+=(.cocoonrc.fish .config/fish/config.fish)
    ;;
  *)
    echo "check-rc-duplicates: unknown shell '$shell' (bash | zsh | fish)" >&2
    exit 2
    ;;
esac
command -v "$shell" >/dev/null || {
  echo "check-rc-duplicates: $shell is not installed" >&2
  exit 2
}

fail=0

# --- Check A ---------------------------------------------------------------
src=''
for f in "${files[@]}"; do
  case "$shell" in
    fish) src+="test -f \"\$HOME/$f\"; and source \"\$HOME/$f\"; " ;;
    *) src+="[ -f \"\$HOME/$f\" ] && . \"\$HOME/$f\"; " ;;
  esac
done
# shellcheck disable=SC2016 # expanded by the checked shell, not here
case "$shell" in
  bash) cmd=(bash --norc --noprofile -i -c "$src"'echo "__COCOON_PATH__=$PATH"') ;;
  zsh) cmd=(zsh -f -i -c "$src"'echo "__COCOON_PATH__=$PATH"') ;;
  fish) cmd=(fish --no-config -i -c "$src"'echo "__COCOON_PATH__="(string join : $PATH)') ;;
esac
out=$(env -i HOME="$HOME" USER="$(id -un)" TERM=dumb PATH="$base_path" "${cmd[@]}" 2>/dev/null </dev/null)
path=$(sed -n 's/^__COCOON_PATH__=//p' <<<"$out" | tail -n 1)
if [ -z "$path" ]; then
  echo "check-rc-duplicates: could not read PATH from $shell after sourcing ${files[*]}" >&2
  exit 2
fi
# The starting directories are not counted: an rc file adding one of them
# again is not a duplicate of its own.
dups=$(tr : '\n' <<<"$path" | grep -vxF -e '' -e /usr/local/bin -e /usr/bin -e /bin | sort | uniq -d)
if [ -n "$dups" ]; then
  while IFS= read -r d; do
    printf 'PATH holds %s twice after sourcing %s\n' "$d" "${files[*]}"
  done <<<"$dups"
  fail=1
fi

# --- Check B ---------------------------------------------------------------
# Trimmed setting lines: no blank, comment or syntax-only line.
# shellcheck disable=SC2016 # awk program, not shell
setting_lines='{ l = $0; sub(/^[ \t]+/, "", l); sub(/[ \t]+$/, "", l) }
  l != "" && l !~ /^#/ && l !~ /^(fi|then|else|esac|done|do|end|\{|\}|;;)$/'
now=$(for f in "${files[@]}"; do
  [ -f "$HOME/$f" ] && awk -v f="~/$f" "$setting_lines"' { print f ":" FNR "\t" l }' "$HOME/$f"
done)
base=$(for f in "${files[@]}"; do
  [ -f "$skel/$f" ] && awk "$setting_lines"' { print l }' "$skel/$f"
done)
while IFS= read -r line; do
  [ -n "$line" ] || continue
  # The line goes in through ENVIRON: awk -v would expand its backslashes.
  n=$(L="$line" awk -F'\t' '$2 == ENVIRON["L"]' <<<"$now" | wc -l)
  b=$(L="$line" awk '$0 == ENVIRON["L"]' <<<"$base" | wc -l)
  if [ "$n" -gt "$b" ]; then
    printf 'same line %d times (skel has %d): %s\n' "$n" "$b" "$line"
    L="$line" awk -F'\t' '$2 == ENVIRON["L"] { print "  at " $1 }' <<<"$now"
    fail=1
  fi
done < <(cut -f2 <<<"$now" | sort | uniq -d)

exit "$fail"
