#!/usr/bin/env bash
# Pick the plugins .github/workflows/plugin-e2e.yml builds, and print its
# build matrix: one entry per (plugin, arch) on debian, and one per plugin on
# amazonlinux (amd64).
#
#   e2e/changed-files.sh | EVENT=pull_request e2e/plugin-e2e-detect.sh
#   EVENT=schedule e2e/plugin-e2e-detect.sh
#   EVENT=workflow_dispatch DISPATCH_PLUGIN=<id> e2e/plugin-e2e-detect.sh
#
# Env:    EVENT            pull_request, schedule or workflow_dispatch
#         DISPATCH_PLUGIN  workflow_dispatch: the catalog id of the one plugin to
#                          build (empty = all)
# Stdin:  pull_request only: the changed paths, one per line
# Stdout: include=<matrix JSON> and any=true|false, for $GITHUB_OUTPUT
# Exit:   0 ok, 1 an unknown EVENT, a DISPATCH_PLUGIN that is not a catalog id,
#         or the catalog's scripts could not be read
set -euo pipefail

cd "$(dirname "$0")/.."
catalog=internal/plugin/catalog
event="${EVENT:?EVENT must be pull_request, schedule or workflow_dispatch}"
dispatch="${DISPATCH_PLUGIN:-}"

# The cocoon_rc_add definition cocoon gen writes into the scripts that call it.
rc_add_def='internal/generate/dockerfile/(rcadd\.sh|scripts\.go)'

# Plugins that between them take the main kinds of install step the generator
# writes (one plugin per build image): helm (root), bun (not root,
# [install.env], refresh_volumes, cocoon_rc_add), node (install_user.sh),
# docker-cli (the apt or dnf method, by image).
generator_reps=(helm bun node docker-cli)

all_plugins() {
  local d
  for d in "$catalog"/*/; do basename "$d"; done
}

# plugin_ids prints the plugin id of each catalog path on stdin, once.
plugin_ids() {
  sed -nE "s#^${catalog}/([^/]+)/.*#\1#p" | sort -u
}

# rc_add_callers prints the catalog plugins whose scripts call cocoon_rc_add.
# A script that names it only in a comment is picked too: one build more,
# never one less.
rc_add_callers() {
  local files rc=0
  files="$(grep -l cocoon_rc_add "$catalog"/*/*.sh)" || rc=$?
  if [ "$rc" -gt 1 ]; then
    echo "detect: could not search $catalog/*/*.sh for cocoon_rc_add (grep exit $rc)" >&2
    return 1
  fi
  printf '%s\n' "$files" | plugin_ids
}

plugins=()
harness_changed=""
case "$event" in
  schedule)
    mapfile -t plugins < <(all_plugins)
    ;;
  workflow_dispatch)
    mapfile -t plugins < <(all_plugins)
    if [ -n "$dispatch" ]; then
      # Compare with the ids, not test for $catalog/<name>/: "../catalog/go"
      # or "go/" is a directory too. An id then goes into the matrix JSON as is.
      found=""
      for id in "${plugins[@]}"; do [ "$id" = "$dispatch" ] && found=1; done
      if [ -z "$found" ]; then
        printf 'detect: workflow_dispatch plugin %q is not a catalog plugin id; pass the name of a directory in %s/ (ls %s)\n' \
          "$dispatch" "$catalog" "$catalog" >&2
        exit 1
      fi
      plugins=("$dispatch")
    fi
    ;;
  pull_request)
    # Build the plugins whose own catalog/<id>/ files changed (still on disk —
    # a deleted plugin must not be built); when the cocoon_rc_add definition
    # changed, the plugins that call it, as it runs only in their builds; and
    # when a generator file that writes the plugins' install steps changed,
    # generator_reps. If none is left but the harness every build runs through
    # changed (docker-roundtrip.sh, check-rc-duplicates.sh,
    # check-login-path.sh, check-noninteractive-path.sh, check-npm-prefix.sh
    # (npm images run it in e2e.yml; here 'helm' proves it skips
    # without npm), check-install-prefix.sh (likewise for go and cargo),
    # check-root-owned.sh, check-login-env.sh, check-mount-parents.sh, the
    # shared data files, changed-files.sh, this script, the workflow, or the
    # cocoon_rc_add definition, which marks every plugin's script), smoke one representative
    # plugin ('helm'; its tarball is not root's): a harness regression breaks
    # ALL plugin builds — or silently false-greens them — and the weekly run
    # builds main, so a plugin build would first catch it after a release. If
    # nothing relevant changed, select nothing so build is skipped and the PR
    # pays only the detect step.
    diff="$(cat)"
    changed=()
    mapfile -t changed < <(printf '%s\n' "$diff" | plugin_ids)
    for id in "${changed[@]}"; do
      [ -d "$catalog/$id" ] && plugins+=("$id")
    done
    if grep -qE "^${rc_add_def}$" <<<"$diff"; then
      callers="$(rc_add_callers)"
      mapfile -t -O "${#plugins[@]}" plugins < <(printf '%s\n' "$callers" | sed '/^$/d')
    fi
    # The generator files: every non-test .go directly under
    # internal/generate/dockerfile/ (a split or renamed one too, as the new
    # name matches as well) and the files listed in
    # e2e/plugin-e2e-generator-files.txt.
    gen_files=()
    while read -r line || [ -n "$line" ]; do
      case "$line" in '' | '#'*) continue ;; esac
      gen_files+=("$line")
    done <e2e/plugin-e2e-generator-files.txt
    gen_changed=""
    # No grep -q at the end of the pipe: it could stop the first grep early,
    # whose SIGPIPE would then fail the pipe under pipefail.
    if grep -E '^internal/generate/dockerfile/[^/]+\.go$' <<<"$diff" |
      grep -v '_test\.go$' >/dev/null; then
      gen_changed=1
    fi
    for f in "${gen_files[@]}"; do
      if grep -qxF "$f" <<<"$diff"; then gen_changed=1; fi
    done
    if [ -n "$gen_changed" ]; then
      plugins+=("${generator_reps[@]}")
    fi
    if [ "${#plugins[@]}" -gt 0 ]; then
      mapfile -t plugins < <(printf '%s\n' "${plugins[@]}" | sort -u)
    fi
    if grep -qE \
      "^(e2e/docker-roundtrip\.sh|e2e/check-rc-duplicates\.sh|e2e/check-login-path\.sh|e2e/check-noninteractive-path\.sh|e2e/check-npm-prefix\.sh|e2e/check-install-prefix\.sh|e2e/check-root-owned\.sh|e2e/check-login-env\.sh|e2e/check-mount-parents\.sh|e2e/arm64-exclude\.txt|e2e/arm64-pin-only\.txt|e2e/plugin-e2e-exclude\.txt|e2e/plugin-e2e-generator-files\.txt|e2e/package-categories\.txt|e2e/changed-files\.sh|e2e/plugin-e2e-detect\.sh|\.github/workflows/plugin-e2e\.yml|${rc_add_def})$" \
      <<<"$diff"; then
      harness_changed=1
    fi
    ;;
  *)
    echo "unsupported event: $event" >&2
    exit 1
    ;;
esac

# Plugins too heavy for the automatic runs (e.g. a multi-GB IDE), listed in
# e2e/plugin-e2e-exclude.txt and validated against the catalog by
# internal/plugin/e2e_exclude_test.go. Only an explicit workflow_dispatch
# plugin still builds them, for one-off checks.
if [ -z "$dispatch" ]; then
  heavy=()
  while read -r line || [ -n "$line" ]; do
    case "$line" in '' | '#'*) continue ;; esac
    heavy+=("$line")
  done <e2e/plugin-e2e-exclude.txt
  kept=()
  for id in "${plugins[@]}"; do
    skip=""
    for h in "${heavy[@]}"; do [ "$h" = "$id" ] && skip=1; done
    if [ -n "$skip" ]; then
      echo "detect: skipping $id (e2e/plugin-e2e-exclude.txt)" >&2
    else
      kept+=("$id")
    fi
  done
  plugins=("${kept[@]}")
fi
# Smoke after the exclusion, so a PR touching only an excluded
# plugin plus the harness still builds 'helm'.
if [ "${#plugins[@]}" -eq 0 ] && [ -n "$harness_changed" ]; then
  plugins=(helm)
fi

# arm64-unsafe plugins (install.sh amd64-only / fails fast on
# arm64), shared with e2e/docker-roundtrip.sh and validated
# against the catalog by internal/plugin/e2e_exclude_test.go.
exclude=()
while read -r line || [ -n "$line" ]; do
  case "$line" in '' | '#'*) continue ;; esac
  exclude+=("$line")
done <e2e/arm64-exclude.txt
is_excluded() {
  local p
  for p in "${exclude[@]}"; do [ "$p" = "$1" ] && return 0; done
  return 1
}

# On debian amd64 always; arm64 unless the plugin is excluded.
debian='"image":"debian","image-version":"12"'
entries=()
for id in "${plugins[@]}"; do
  entries+=("{\"plugin\":\"$id\",\"arch\":\"amd64\",\"runs-on\":\"ubuntu-latest\",$debian}")
  entries+=("{\"plugin\":\"$id\",\"arch\":\"amd64\",\"runs-on\":\"ubuntu-latest\",\"image\":\"amazonlinux\",\"image-version\":\"2023\"}")
  if ! is_excluded "$id"; then
    entries+=("{\"plugin\":\"$id\",\"arch\":\"arm64\",\"runs-on\":\"ubuntu-24.04-arm\",$debian}")
  fi
done

include="[$(
  IFS=,
  echo "${entries[*]}"
)]"
echo "include=$include"
if [ "${#entries[@]}" -gt 0 ]; then
  echo "any=true"
else
  echo "any=false"
fi
echo "detect: ${#plugins[@]} plugin(s) -> ${#entries[@]} job(s)" >&2
