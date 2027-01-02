#!/usr/bin/env bash
# Real Docker round-trip for the cocoon generator. Run from a CI workflow
# (.github/workflows/e2e.yml or plugin-e2e.yml) after `just build` has
# produced bin/cocoon. Builds a fresh project, generates .devcontainer/,
# `docker buildx bake`s the image with GHA cache, checks that no setting is
# written twice into the login shell's rc files, and (except in the
# build-only single preset) execs into the running container so generation
# / install-script drift breaks CI before it breaks users.
#
# Required env:
#   COCOON          absolute path to the cocoon binary
#   PRESET          one of: minimal | single | amd64-full | arm64-full
#   PLUGIN          (single preset only) the one catalog plugin id to build
#   IMAGE           base image id (e.g. ubuntu, debian, node)
#   IMAGE_VERSION   image tag (e.g. 26.04, 26-bookworm-slim)
#
# Optional env:
#   SUDO_MODE       sudo posture to exercise, mirroring `cocoon init --sudo`:
#                     none     -> --sudo none; presets [container.security_opt]
#                                 no_new_privileges=true (sudo escalation blocked).
#                     password -> --sudo password; docker-entrypoint.sh sets the
#                                 password from the hash in the host's
#                                 ~/.cocoon/sudo-password at each start (the run
#                                 writes that file and removes it, and stops when
#                                 there is one already). This path also asserts the
#                                 core invariant: the image builds without the file
#                                 and holds no password, without a hash manage.sh
#                                 prepare stops and sudo refuses — no silent
#                                 fallback to passwordless — and the container
#                                 cannot change the file.
#                     unset    -> default passwordless sudo posture.
#                   The post-build / post-up checks assert the generated compose,
#                   the live kernel flag, and sudo behaviour match the mode.
#   LOGIN_SHELL     bash (default) | zsh, passed to `cocoon init --shell`.
#                   Every loaded image is checked with e2e/check-rc-duplicates.sh
#                   and e2e/check-login-path.sh in this shell. zsh builds read the bash cache scope
#                   and write none, so they do not grow the GHA cache.
#   PRE_HOME        non-empty: [dockerfile].pre_user_setup makes the user's home
#                   before useradd does, and the home-owner check also looks
#                   at what it made. Unset keeps the usual path (useradd
#                   makes the home), which every other run builds.
#   USER_SECTIONS   non-empty: add the sections `cocoon init` writes by itself
#                   only for a language image ([container.env],
#                   [container.shell.env], [[container.skel]] and [volumes])
#                   and check what they do. Not for a language image, whose
#                   cocoon.toml has them already.
#   PLUGIN_PACKAGES_ONLY
#                   non-empty: drop the [apt] or [dnf] table `cocoon init`
#                   writes, so the image has only cocoon's base packages, the
#                   login shell and the plugin's own packages. A package the
#                   plugin needs but does not list then fails the build or a
#                   check, instead of coming in with the default categories.
#   PLUGIN_SCRIPTS  inline: [workspace].plugin_scripts = "inline", so the
#                   Dockerfile holds the plugins' install scripts in COPY
#                   heredocs and no .devcontainer/plugins/ is written; the
#                   build and the checks run on that Dockerfile. Unset
#                   keeps the default "files".
#
# The presets differ in cost / coverage:
#   - minimal (PR e2e.yml)  — 0 plugins, runs across the base images
#     e2e/e2e-detect.sh picks, those of every OS on each PR that changes more
#     than documents, so generator image-family branching (apt-mirror, OS
#     family, dnf) is exercised there.
#   - single (plugin-e2e.yml) — one plugin ($PLUGIN) in its own base+1-plugin
#     image on debian 12 or amazonlinux 2023, build-only (BUILD_ONLY): the install RUN succeeding
#     and the rc-file and login PATH checks below passing are the checks, so
#     the round-trip is skipped and the image is removed right after the
#     checks. This is the CI plugin canary — one job per catalog plugin so a
#     failure names the culprit and no all-plugins image ever has to be
#     loaded. Run per
#     changed plugin on PRs and across the whole catalog on the weekly cron.
#   - amd64-full / arm64-full — every catalog plugin enabled in ONE image,
#     pinned to pin_entries below (un-pinned plugins float to LATEST). These
#     also catch plugin-vs-plugin breakage but are no longer wired to CI
#     (superseded by single, which avoids the all-plugins disk pressure);
#     kept for manual whole-image runs. The enabled set is derived from
#     internal/plugin/catalog/ at runtime so a new plugin auto-enrolls;
#     arm64-full subtracts the arm64-unsafe plugins in e2e/arm64-exclude.txt
#     (install.sh hard-codes amd64 or fails fast on arm64).
#   - PIN_MODE=latest floats every plugin to its upstream LATEST — the drift
#     canary that catches upstream packaging changes (e.g. a removed checksum
#     manifest) a release before users hit them. Default PIN_MODE=pinned keeps
#     the reproducible baseline. plugin-e2e.yml runs each plugin both ways.
#
# Local WSL2 cannot run this (gcc missing for `-race`); GHA-hosted
# ubuntu-latest / ubuntu-24.04-arm ship docker + buildx out of the box.

set -euxo pipefail

: "${COCOON:?COCOON unset (path to cocoon binary)}"
: "${PRESET:?PRESET unset (minimal | single | amd64-full | arm64-full)}"
: "${IMAGE:?IMAGE unset (base image id)}"
: "${IMAGE_VERSION:?IMAGE_VERSION unset}"

# PIN_MODE selects whether the full presets pin versions (reproducible
# baseline) or float every plugin to LATEST (weekly drift canary). The
# minimal preset ignores it (0 plugins). Default keeps the baseline.
PIN_MODE="${PIN_MODE:-pinned}"
case "$PIN_MODE" in
  pinned | latest) ;;
  *)
    echo "unknown PIN_MODE: $PIN_MODE (pinned | latest)" >&2
    exit 1
    ;;
esac

# Resolve the script and catalog dirs to absolute paths up front, before
# the `cd e2e/test-project` below, so they survive the cwd change. $0 may
# be relative (e.g. `bash e2e/docker-roundtrip.sh` from the repo root), so
# resolve it while still at the original cwd or the `cd` here would fail.
script_dir="$(cd "$(dirname "$0")" && pwd)"
catalog_dir="$(cd "$script_dir/../internal/plugin/catalog" && pwd)"

# Wipe any leftover project dir before init so reruns (local debugging,
# self-hosted runner with cached workspace) are idempotent — `cocoon
# init` refuses to overwrite an existing cocoon.toml without --force.
# The tree must survive the run: .github/workflows/{e2e,plugin-e2e}.yml scan
# it with `just trivy-static` after this script exits, so the cleanup belongs
# here (before init) and not in the EXIT trap.
rm -rf e2e/test-project
mkdir -p e2e/test-project
cd e2e/test-project
git init -q

# Derive the enabled plugin set from the embedded catalog so adding a
# plugin under internal/plugin/catalog/ auto-enrolls it here (no
# hand-kept list to drift).

all_plugins=()
for d in "$catalog_dir"/*/; do
  all_plugins+=("$(basename "$d")")
done

# arm64-unsafe plugins, kept in a shared data file that
# internal/plugin/e2e_exclude_test.go validates against the catalog.
# Trim each line (plain `read`, default IFS) so this parser matches that
# Go guard, which TrimSpace's before comparing; a trailing space must not
# turn an excluded id into a silent no-op.
arm64_exclude=()
while read -r line || [ -n "$line" ]; do
  case "$line" in
    '' | '#'*) continue ;;
  esac
  arm64_exclude+=("$line")
done <"$script_dir/arm64-exclude.txt"

# Every package category, kept in a shared data file that
# internal/packagecategories/e2e_categories_test.go validates against
# internal/packagecategories/packagecategories.go. Selecting all of them makes the
# build actually install every catalog package, so a name that is
# missing from the target's repositories breaks CI here instead of for a user.
# Same trimming reader as arm64_exclude above (matches the Go guard).
package_categories=()
while read -r line || [ -n "$line" ]; do
  case "$line" in
    '' | '#'*) continue ;;
  esac
  package_categories+=("$line")
done <"$script_dir/package-categories.txt"

# Manual version pins as "name=version" entries. Plugins absent here
# install LATEST; pins for plugins not enabled in the active preset are
# pruned automatically (see pins_for), so this single list serves both
# amd64-full and arm64-full. Bump an entry to roll a pinned version
# (surfaces as a deliberate diff in the e2e logs).
pin_entries=(
  android-sdk=14742923
  android-studio=2026.1.4.8-quail4-patch1
  antigravity-cli=1.6.7
  ast-grep=0.45.3
  aws-cli=2.34.48
  aws-sam-cli=1.160.1
  betterleaks=2.0.2
  bun=1.3.3
  cocoon=0.7.4
  codex=0.135.0
  copilot-cli=1.0.47
  dart=3.12.0
  docker-buildx=0.24.0
  flutter=3.44.0
  fnm=1.39.0
  gitleaks=8.30.1
  go=1.23.4
  golangci-lint=2.12.2
  helm=3.16.0
  just=1.51.0
  kubectl=1.31.0
  lazygit=0.44.1
  mise=2025.12.0
  nerd-fonts=3.4.0
  node=24.15.0
  opentofu=1.9.0
  proto=0.46.1
  rtk=1.3.0
  session-manager-plugin=1.2.814.0
  shellcheck=0.10.0
  shfmt=3.10.0
  starship=1.21.1
  terraform=1.10.5
  uv=0.5.7
  zig=0.17.1
)

# join_csv prints its args as a single comma-separated string.
join_csv() {
  local IFS=,
  echo "$*"
}

# pins_for prints the name=version CSV for the pin_entries whose plugin is
# in the given enabled set, dropping pins for plugins this preset omits.
pins_for() {
  local enabled=("$@")
  local entry name p out=()
  for entry in "${pin_entries[@]}"; do
    name="${entry%%=*}"
    for p in "${enabled[@]}"; do
      if [ "$p" = "$name" ]; then
        out+=("$entry")
        break
      fi
    done
  done
  join_csv "${out[@]}"
}

# Fail fast on a stale or mistyped pin: every pin_entries id must be a
# real, version-capable catalog plugin. pins_for silently drops a pin
# whose id matches no enabled plugin, so without this check a renamed or
# typo'd id would quietly demote that plugin to LATEST — yet the same id
# passed straight to `cocoon init --plugin-versions` is rejected, so the
# e2e harness must reject it too.
for entry in "${pin_entries[@]}"; do
  name="${entry%%=*}"
  found=""
  for p in "${all_plugins[@]}"; do
    if [ "$p" = "$name" ]; then
      found=1
      break
    fi
  done
  if [ -z "$found" ]; then
    echo "pin_entries: '$name' is not a catalog plugin (typo or renamed?)" >&2
    exit 1
  fi
  if ! grep -Eq '^version_capable[[:space:]]*=[[:space:]]*true[[:space:]]*$' \
    "$catalog_dir/$name/plugin.toml"; then
    echo "pin_entries: '$name' is not version_capable; it cannot be pinned" >&2
    exit 1
  fi
done

case "$PRESET" in
  minimal)
    plugins=""
    pins=""
    methods=""
    ;;
  amd64-full)
    enabled=("${all_plugins[@]}")
    plugins="$(join_csv "${enabled[@]}")"
    pins="$(pins_for "${enabled[@]}")"
    # Exercise the [install.methods]=binary path for rtk on this preset
    # (matches the offline / no-curl|sh use case the method was added for).
    # arm64-full keeps rtk's default installer method so both install paths
    # get real docker-build coverage per release.
    methods="rtk=binary"
    ;;
  arm64-full)
    enabled=()
    for p in "${all_plugins[@]}"; do
      skip=""
      for x in "${arm64_exclude[@]}"; do
        if [ "$p" = "$x" ]; then
          skip=1
          break
        fi
      done
      if [ -z "$skip" ]; then
        enabled+=("$p")
      fi
    done
    plugins="$(join_csv "${enabled[@]}")"
    pins="$(pins_for "${enabled[@]}")"
    # No --plugin-methods on arm64-full — exercises rtk's default method
    # (installer) end-to-end as the counterpart to amd64-full's binary path.
    # Both real-Docker installs run per release.
    methods=""
    ;;
  single)
    # One plugin in its own base+1-plugin image. The drift canary
    # (.github/workflows/plugin-e2e.yml) runs this per catalog plugin so a
    # failure names the culprit and the image it --loads for the rc check
    # stays small, never a multi-GB all-plugins image (the old amd64-full
    # disk-exhaustion failure mode). It uses cocoon's default-on package
    # categories, not every one (see the package_cats_arg block below), or none
    # with PLUGIN_PACKAGES_ONLY.
    : "${PLUGIN:?PLUGIN unset (single preset)}"
    found=""
    for p in "${all_plugins[@]}"; do
      if [ "$p" = "$PLUGIN" ]; then
        found=1
        break
      fi
    done
    [ -n "$found" ] || {
      echo "single: '$PLUGIN' is not a catalog plugin (typo or renamed?)" >&2
      exit 1
    }
    enabled=("$PLUGIN")
    plugins="$PLUGIN"
    pins="$(pins_for "$PLUGIN")"
    methods=""
    # Plugin verification == build success + the rc and login PATH checks.
    # The runtime round-trip (compose up + exec) only asserts plugin-independent
    # entrypoint / UID-remap / no-new-privileges properties, which the
    # minimal preset and the --sudo none matrix already cover, so single
    # skips it: build the install RUN, check the rc files and login PATH,
    # discard the image.
    BUILD_ONLY=1
    ;;
  *)
    echo "unknown preset: $PRESET" >&2
    exit 1
    ;;
esac

# In latest mode the full presets float every plugin to its upstream LATEST
# so the drift canary surfaces upstream packaging changes (e.g. a removed
# checksum manifest) before users hit them. minimal has no plugins to float.
[ "$PIN_MODE" = latest ] && pins=""

extra=()
[ -n "$plugins" ] && extra+=(--plugins "$plugins")
[ -n "$pins" ] && extra+=(--plugin-versions "$pins")
[ -n "$methods" ] && extra+=(--plugin-methods "$methods")
LOGIN_SHELL="${LOGIN_SHELL:-bash}"
case "$LOGIN_SHELL" in
  bash | zsh) ;;
  *)
    echo "unknown LOGIN_SHELL: $LOGIN_SHELL (bash | zsh)" >&2
    exit 1
    ;;
esac
extra+=(--shell "$LOGIN_SHELL")

# SUDO_MODE (e2e.yml matrix) selects the sudo posture via `cocoon init
# --sudo <mode>`; unset leaves the default passwordless posture. ubuntu runs
# the default, none, and password paths so each gets a Docker round-trip.
SUDO_MODE="${SUDO_MODE:-}"
case "$SUDO_MODE" in
  '') ;;
  none | password) extra+=(--sudo "$SUDO_MODE") ;;
  *)
    echo "unknown SUDO_MODE: $SUDO_MODE (none | password | empty)" >&2
    exit 1
    ;;
esac

PLUGIN_SCRIPTS="${PLUGIN_SCRIPTS:-}"
case "$PLUGIN_SCRIPTS" in
  '' | inline) ;;
  *)
    echo "unknown PLUGIN_SCRIPTS: $PLUGIN_SCRIPTS (inline | empty)" >&2
    exit 1
    ;;
esac

# Package categories. minimal and the full presets install EVERY catalog
# category (package-categories.txt) so a package missing from the target's
# repositories — the yq-not-on-jammy class of failure — breaks CI here, not for a
# user; minimal carries that availability canary across the
# base images e2e.yml runs it on. single omits the flag and uses cocoon's default-on categories
# (what a user gets by default). Those can supply a package the plugin
# forgot to list, so one run per arch sets PLUGIN_PACKAGES_ONLY instead.
package_cats_arg=()
if [ "$PRESET" != single ]; then
  package_cats_arg=(--package-categories="$(join_csv "${package_categories[@]}")")
fi

# service-name and the in-container username are kept identical ("dev")
# so the `docker compose exec dev` step below targets the right service.
# Using a different service-name (e.g. "e2e") would silently break exec
# because `exec <service>` resolves against the compose service id, which
# mirrors the config file's [container].service_name.
# --certificates opts the workspace into TLS auto-bake from
# ~/.cocoon/certs/. Required here because the e2e matrix exercises the
# cert wiring path end-to-end (docker buildx bake consuming
# additional_contexts, the RUN --mount=type=bind, the downstream
# update-ca-certificates). Cert-free flows are covered by Go unit tests;
# the e2e overhead of running both branches through the full matrix is
# not worth it.
"$COCOON" init --yes \
  --service-name dev \
  --username dev \
  --image "$IMAGE" \
  --image-version "$IMAGE_VERSION" \
  --mount-root . \
  --devcontainer=false \
  --certificates \
  "${package_cats_arg[@]}" \
  "${extra[@]}"
# --package-categories cannot select none (an empty value means the defaults).
if [ -n "${PLUGIN_PACKAGES_ONLY:-}" ]; then
  sed -i -E '/^\[(apt|dnf)\]/,/^\]/d' cocoon.toml
fi
# cocoon init always writes [workspace].
if [ "$PLUGIN_SCRIPTS" = inline ]; then
  sed -i '/^\[workspace\]$/a plugin_scripts = "inline"' cocoon.toml
fi
# Files only their owner may read in a synced volume, a file a bind mount
# below it hides, and a dir a root step makes in it, for the image-sync checks after the
# sudo checks below.
cat >>cocoon.toml <<'EOF_DOCKERFILE'

[dockerfile]
post_plugins = """RUN mkdir -p ~/.local/share/cocoon-e2e/sec ~/.local/share/cocoon-e2e/nested && chmod 700 ~/.local/share/cocoon-e2e/sec && echo s >~/.local/share/cocoon-e2e/sec/f && chmod 600 ~/.local/share/cocoon-e2e/sec/f && echo image >~/.local/share/cocoon-e2e/nested/img
USER root
RUN mkdir /home/${USERNAME}/.local/share/cocoon-e2e/rootdir && echo r >/home/${USERNAME}/.local/share/cocoon-e2e/rootdir/f"""
EOF_DOCKERFILE
# PRE_HOME: pre_user_setup makes the home before useradd does, with a root
# ~/.local below a home already given to uid 1000 and a ~/.bashrc of its own,
# for the home-owner check after the build. Other runs keep the usual path,
# where useradd makes the home. Not ~/.local/bin or ~/bin: Ubuntu's skel
# .profile puts them on the login PATH only, failing check-noninteractive-path.
if [ -n "${PRE_HOME:-}" ]; then
  cat >>cocoon.toml <<'EOF_PRE_HOME'
pre_user_setup = """USER root
RUN mkdir -p /home/${USERNAME}/.local/share/cocoon-e2e-pre && { cat /etc/skel/.bashrc 2>/dev/null || true; echo '# cocoon-e2e: pre_user_setup'; } >/home/${USERNAME}/.bashrc && chown 1000:1000 /home/${USERNAME}"""
EOF_PRE_HOME
fi
# As cocoon init writes them for a language image: a variable next to PATH in
# [container.env] (GOPATH there), and the PATH dir in both env sections, so the
# PATH checks below compare them too.
if [ -n "${USER_SECTIONS:-}" ]; then
  mkdir -p .cocoon/skel
  echo cocoon-e2e-skel >.cocoon/skel/e2e
  cat >>cocoon.toml <<'EOF_USER_SECTIONS'

[container.env]
E2E_DIR = "/home/${USERNAME}/.cocoon-e2e-vol"
PATH = "$PATH:/home/${USERNAME}/.cocoon-e2e-vol/bin"

[container.shell.env]
PATH = "$HOME/.cocoon-e2e-vol/bin:$PATH"

[[container.skel]]
source = ".cocoon/skel/e2e"
target = ".cocoon-e2e-skel"

[volumes]
cocoon-e2e-vol = "/home/${USERNAME}/.cocoon-e2e-vol"
EOF_USER_SECTIONS
fi
# A bind mount below ~/.local for the image-sync check at the end: the copy
# into the ~/.local volume must leave what is mounted below it as it is.
nested_src="$PWD/e2e-nested-src"
mkdir -p "$nested_src"
# shellcheck disable=SC2016 # cocoon gen expands ${USERNAME}, not the shell
printf '\n[[mounts]]\nsource = "%s"\ntarget = "/home/${USERNAME}/.local/share/cocoon-e2e/nested"\n' "$nested_src" >>cocoon.toml
# A bind mount whose parents the image does not have, for the mount-parent
# check at the end. Its source's owner must survive the run.
mount_src="$PWD/e2e-mount-src"
mkdir -p "$mount_src"
mount_src_owner="$(stat -c %u:%g "$mount_src")"
# shellcheck disable=SC2016 # cocoon gen expands ${USERNAME}, not the shell
printf '\n[[mounts]]\nsource = "%s"\ntarget = "/home/${USERNAME}/.cocoon-e2e-m/a/b"\n' "$mount_src" >>cocoon.toml
"$COCOON" gen

# A PLUGIN_PACKAGES_ONLY run that still installs the default packages would pass
# without checking anything.
if [ -n "${PLUGIN_PACKAGES_ONLY:-}" ] && grep -Eq '^# Project-defined \[(apt|dnf)\]' .devcontainer/Dockerfile; then
  echo "PLUGIN_PACKAGES_ONLY: the generated Dockerfile still installs [apt].packages or [dnf].packages; fix the sed on cocoon.toml above" >&2
  exit 1
fi
# A PLUGIN_SCRIPTS=inline run that builds the scripts from plugins/ would pass
# without building the heredocs.
if [ "$PLUGIN_SCRIPTS" = inline ] &&
  { [ -e .devcontainer/plugins ] || ! grep -qF "<<'COCOON_PLUGIN_EOF'" .devcontainer/Dockerfile; }; then
  echo "PLUGIN_SCRIPTS=inline: the generated Dockerfile does not hold the scripts in COPY heredocs; check the sed on cocoon.toml above, or how internal/generate/dockerfile/scripts.go writes the heredocs" >&2
  exit 1
fi

# Surface the generated artifacts to the CI log so PR reviewers can read
# exactly what cocoon emitted for this preset / image (matters most
# after generator changes). The GitHub Actions group markers
# keep the dumps collapsed by default so they don't drown the rest of
# the step.
echo "::group::.devcontainer/Dockerfile"
cat .devcontainer/Dockerfile
echo "::endgroup::"
if [ -d .devcontainer/plugins ]; then
  echo "::group::.devcontainer/plugins"
  tail -n +1 .devcontainer/plugins/*/*.sh
  echo "::endgroup::"
fi
echo "::group::.devcontainer/docker-compose.yml"
cat .devcontainer/docker-compose.yml
echo "::endgroup::"

# The generated tree must land under .devcontainer/ exclusively; any
# leakage back into config/ or to the project root is a regression.
# The .env file sets the compose project name (COMPOSE_PROJECT_NAME, which
# also prefixes the volume names) and the values manage.sh reads.
test -f .devcontainer/Dockerfile
test -f .devcontainer/docker-compose.yml
test -f .devcontainer/docker-entrypoint.sh
test -f .devcontainer/.env
test ! -d config

# The generated compose must match the requested sudo posture; this guards
# the committed artifact a regression would ship. The live-container
# counterpart (kernel flag + sudo) is asserted after `up -d` below.
#   none     -> security_opt: ["no-new-privileges:true"]
#   password -> a sudo_password secret sourced from ~/.cocoon/sudo-password; no no-new-privileges
#   default  -> neither
case "$SUDO_MODE" in
  none)
    grep -q 'no-new-privileges:true' .devcontainer/docker-compose.yml ||
      {
        echo "SUDO_MODE=none but compose is missing no-new-privileges:true" >&2
        exit 1
      }
    ;;
  password)
    grep -qF '/.cocoon/sudo-password"' .devcontainer/docker-compose.yml ||
      {
        echo "SUDO_MODE=password but compose does not take the secret from ~/.cocoon/sudo-password" >&2
        exit 1
      }
    ! grep -q no-new-privileges .devcontainer/docker-compose.yml ||
      {
        echo "SUDO_MODE=password unexpectedly emitted no-new-privileges" >&2
        exit 1
      }
    ;;
  *)
    ! grep -q no-new-privileges .devcontainer/docker-compose.yml ||
      {
        echo "default run unexpectedly emitted no-new-privileges in compose" >&2
        exit 1
      }
    ! grep -q sudo_password .devcontainer/docker-compose.yml ||
      {
        echo "default run unexpectedly emitted a sudo_password secret" >&2
        exit 1
      }
    ;;
esac

# Build via `docker buildx bake` to opt into BuildKit's GHA cache
# backend. `docker compose build` cannot pass cache-from/cache-to
# without baking CI concerns into the generated docker-compose.yml
# (which is the user-visible artifact). Bake reads the same compose
# file and lets us inject cache settings purely on the CI side.
#
# Two compose-side conveniences we have to replicate manually:
#   1. .env loading — compose auto-loads .env from the compose file's
#      directory; bake does not. We read .env into an array and pass
#      it inline to bake's child process via `env KEY=VAL ... cmd`.
#   2. Path resolution — compose resolves `context: ..` relative to
#      the compose file's directory; bake resolves it relative to its
#      own cwd. Without an override bake fails with
#      `lstat ../.devcontainer: no such file or directory`. We pin both
#      paths absolutely via `--set "*.context=$PWD"` and
#      `--set "*.dockerfile=$PWD/.devcontainer/Dockerfile"`.
#
# `arch` is derived from `uname -m` with an explicit case so an
# unexpected runner architecture fails loudly here instead of producing
# a malformed `linux/<garbage>` platform string downstream. Decided
# before cache_scope below because the minimal preset folds arch into
# its scope key.
case "$(uname -m)" in
  x86_64) arch=amd64 ;;
  aarch64) arch=arm64 ;;
  *)
    printf 'unsupported runner arch: %s\n' "$(uname -m)" >&2
    exit 1
    ;;
esac

# Cache scope split:
#   - minimal: per-arch + per-image (`e2e-minimal-<arch>-<image>`). The
#     base FROM layer differs entirely between images AND between
#     architectures of the same image (amd64 ubuntu vs arm64 ubuntu both
#     run in the push matrix), so a shared scope would have ~0% hit
#     rate while paying the write contention.
#   - amd64-full / arm64-full: per-preset (`e2e-<preset>`). Both ride on
#     debian 12 and benefit from sharing the apt prelude across runs
#     of the same preset; the preset name already encodes the arch.
# GHA cache backend further isolates by branch.
# mode=max captures all layers (within the 10GB/repo limit).
# The rc check and, for non-build-only presets, the subsequent
# `compose up -d` reuse the just-loaded image instead of rebuilding.
#   - single: per-plugin + per-arch + per-pin-mode
#     (`e2e-single-<plugin>-<arch>-<mode>`) so the weekly plugin builds
#     do not thrash one shared scope; the two pin modes of the same plugin
#     in one job share the base+apt prelude via the local buildkit cache.
case "$PRESET" in
  minimal) cache_scope="e2e-minimal-${arch}-${IMAGE}" ;;
  single) cache_scope="e2e-single-${PLUGIN}-${arch}-${PIN_MODE}" ;;
  *) cache_scope="e2e-${PRESET}-${PIN_MODE}" ;;
esac

# The generated docker-compose.yml declares
# `additional_contexts: cocoon_user_certs: ${HOME}/.cocoon/certs` so
# users can drop private CA certs into a host-side directory
# and have them auto-baked at build time.
#
# Two CI-side concerns we have to handle that end users don't:
#   1. Path existence — BuildKit resolves the named context path before
#      the build starts and errors if the directory does not exist.
#      VS Code Dev Containers users get this auto-created via
#      devcontainer.json's initializeCommand; bake (this CI) and
#      `docker compose build` directly don't run that hook, so we mkdir
#      explicitly. The directory stays empty in CI, so the Dockerfile's
#      `if find ... ; then ... fi` branch no-ops and no certs land in
#      the image.
#   2. Filesystem entitlement (bake-only) — `docker buildx bake` treats
#      build contexts outside the bake working dir as privileged reads
#      and refuses to start without an explicit `--allow=fs.read=<path>`
#      grant. `docker compose build` does NOT enforce this, so end
#      users running compose directly are unaffected. We pass the flag
#      below.
mkdir -p "${HOME:?HOME unset}/.cocoon/certs"

env_args=()
project=""
while IFS= read -r line || [ -n "$line" ]; do
  case "$line" in
    '' | '#'*) continue ;;
    COMPOSE_PROJECT_NAME=*) project="${line#*=}" ;;
  esac
  env_args+=("$line")
done <.devcontainer/.env

# compose prefers a COMPOSE_PROJECT_NAME in the caller's environment over
# .env, and ignores an empty -p, so check the name before every call pins it.
[[ "$project" =~ ^[a-z0-9][a-z0-9_-]*$ ]] || {
  printf 'COMPOSE_PROJECT_NAME in .devcontainer/.env is missing or not a valid compose project name: %s\n' "$project" >&2
  exit 1
}
dc() {
  docker compose -p "$project" -f .devcontainer/docker-compose.yml "$@"
}

# Every preset --loads the image under the name compose expects, so the rc
# check below and the compose round-trip run the same image. single loads
# one base+1-plugin image at a time and removes it after the check.
image_name="$(dc config --images)"
output_arg=(--load --set "*.tags=${image_name}")

# zsh builds read the bash scope (shared base layers) but never write
# one: the repo's GHA cache is at its size limit. Nor does the single preset on
# amazonlinux, whose layers the debian scope it reads does not have.
cache_to_arg=()
if [ "$LOGIN_SHELL" = bash ] && [ "$PRESET/$IMAGE" != single/amazonlinux ]; then
  cache_to_arg=(--set "*.cache-to=type=gha,scope=${cache_scope},mode=max")
fi

# Spaces, also at an end, ':' and '=' must survive the way into the hash.
e2e_sudo_password=' e2e p@s:w=rd'
sudo_password_file="$HOME/.cocoon/sudo-password"

env "${env_args[@]}" docker buildx bake \
  -f .devcontainer/docker-compose.yml \
  --allow="fs.read=${HOME}/.cocoon/certs" \
  "${output_arg[@]}" \
  --set "*.context=$PWD" \
  --set "*.dockerfile=$PWD/.devcontainer/Dockerfile" \
  --set "*.cache-from=type=gha,scope=${cache_scope}" \
  "${cache_to_arg[@]}" \
  --set "*.platform=linux/${arch}" \
  dev

# Password mode: the build above had no password file, so the image must hold a
# locked account, and manage.sh prepare must stop until the file holds a hash.
if [ "$SUDO_MODE" = password ]; then
  if [ -e "$sudo_password_file" ]; then
    echo "$sudo_password_file exists; this check replaces and removes it, so move it away first" >&2
    exit 1
  fi
  shadow="$(docker run --rm -u root --entrypoint getent "$image_name" shadow dev | cut -d: -f2)"
  case "$shadow" in
    '!'*) ;;
    *)
      echo "password mode: the account in the image is not locked" >&2
      exit 1
      ;;
  esac
  prepare_must_stop() {
    local rc=0
    .devcontainer/manage.sh prepare 2>prepare.log || rc=$?
    if [ "$rc" -ne 1 ] || ! grep -qF "$1" prepare.log || ! grep -qF "run 'cocoon sudo-password'" prepare.log; then
      echo "manage.sh prepare: rc=${rc}, want 1, '$1' and the command to run" >&2
      cat prepare.log >&2
      exit 1
    fi
  }
  prepare_must_stop 'no sudo password yet'
  trap 'rm -f "$sudo_password_file"' EXIT
  printf '%s\n' "$e2e_sudo_password" >"$sudo_password_file"
  prepare_must_stop 'does not hold the hash of a password'
  printf '%s\n' "$e2e_sudo_password" | "$COCOON" sudo-password
  test "$(stat -c %a "$sudo_password_file")" = 600
  .devcontainer/manage.sh prepare

  # Where the container also sees the file through another mount, the
  # entrypoint must refuse the password.
  in_reach="$(docker run -d -v "$sudo_password_file:/run/secrets/sudo_password:ro" -v "$HOME:/mnt" \
    "$image_name" sleep infinity)"
  for _ in $(seq 1 30); do
    docker logs "$in_reach" 2>&1 | grep 'also in reach through /mnt' >/dev/null && break
    sleep 1
  done
  in_reach_ok=1
  docker logs "$in_reach" 2>&1 | grep 'also in reach through /mnt' >/dev/null || in_reach_ok=0
  if printf '%s\n' "$e2e_sudo_password" | docker exec -i -u dev "$in_reach" sudo -S -k -p '' true; then
    in_reach_ok=0
  fi
  docker rm -f "$in_reach" >/dev/null
  if [ "$in_reach_ok" -ne 1 ]; then
    echo "password sudo was not refused though the container could replace the password file" >&2
    exit 1
  fi
fi

# No setting may be written twice into the rc files the login shell reads
# (cocoon and an upstream installer, or cocoon and the skel .bashrc).
rc_check_rc=0
docker run --rm -i -u dev -e HOME=/home/dev -w /home/dev --entrypoint bash "$image_name" \
  -s "$LOGIN_SHELL" <"$script_dir/check-rc-duplicates.sh" || rc_check_rc=$?
if [ "$rc_check_rc" -ne 0 ]; then
  echo "::error::rc-file check failed (exit ${rc_check_rc}): plugin=${PLUGIN:-$PRESET} shell=${LOGIN_SHELL} mode=${PIN_MODE} image=${IMAGE}:${IMAGE_VERSION}"
  echo "::group::rc files of the image"
  docker run --rm -u dev -e HOME=/home/dev -w /home/dev --entrypoint bash "$image_name" -c \
    'for f in .bashrc .profile .zshenv .zshrc; do
       [ -f "$f" ] && { echo "== ~/$f"; cat -n "$f"; }
     done; true'
  echo "::endgroup::"
  exit 1
fi

# codex update works only while codex sees itself as installed by OpenAI's
# installer. The install script only warns. doctor exits 1 without a sign-in.
case ",${plugins}," in
  *,codex,*)
    codex_doctor="$(docker run --rm -u dev -e HOME=/home/dev --entrypoint /home/dev/.local/bin/codex \
      "$image_name" doctor --json || true)"
    if ! grep -qF '"update action": "standalone installer"' <<<"$codex_doctor"; then
      echo "::error::codex does not see itself as installed by OpenAI's installer, so codex update would fail"
      printf '%s\n' "$codex_doctor"
      exit 1
    fi
    ;;
esac

# A login shell (bash -lc, sh -lc) must keep every directory of the image's
# PATH; Debian's /etc/profile resets it.
login_path_rc=0
docker run --rm -i -u dev -e HOME=/home/dev -w /home/dev --entrypoint bash "$image_name" \
  -s "$LOGIN_SHELL" <"$script_dir/check-login-path.sh" || login_path_rc=$?
# su - resets PATH for every login shell, so check it too, from root.
docker run --rm -i -u root --entrypoint bash "$image_name" \
  -s "$LOGIN_SHELL" dev <"$script_dir/check-login-path.sh" || login_path_rc=$?
# su - root and sudo must not get the dirs back: the user can write some of
# them, and the docs send root in through su -.
docker run --rm -i -u root --entrypoint bash "$image_name" \
  -s root-mode <"$script_dir/check-login-path.sh" || login_path_rc=$?
if [ "$login_path_rc" -ne 0 ]; then
  echo "::error::login PATH check failed (exit ${login_path_rc}): plugin=${PLUGIN:-$PRESET} shell=${LOGIN_SHELL} mode=${PIN_MODE} image=${IMAGE}:${IMAGE_VERSION}"
  exit 1
fi

# The plugins' PATH dirs and the language images' PATH fix ([container.env])
# must reach non-interactive shells and docker exec, behind the base image's
# PATH. bake runs on a docker-container builder that keeps the base image to
# itself, so pull it here to read its PATH.
base_path="$(docker run --rm --entrypoint printenv "${IMAGE}:${IMAGE_VERSION}" PATH)"
echo "base image PATH: ${base_path}"
noninteractive_path_rc=0
docker run --rm -i -u dev -e HOME=/home/dev -w /home/dev --entrypoint bash "$image_name" \
  -s "$LOGIN_SHELL" "$base_path" <"$script_dir/check-noninteractive-path.sh" || noninteractive_path_rc=$?
if [ "$noninteractive_path_rc" -ne 0 ]; then
  echo "::error::non-interactive PATH check failed (exit ${noninteractive_path_rc}): plugin=${PLUGIN:-$PRESET} shell=${LOGIN_SHELL} image=${IMAGE}:${IMAGE_VERSION}"
  exit 1
fi

# npm installs globally to the user's ~/.npm-global from every shell, and
# root's npm never writes under the user's home. Skipped without npm.
npm_prefix_rc=0
docker run --rm -i -u root --entrypoint bash "$image_name" \
  -s dev <"$script_dir/check-npm-prefix.sh" || npm_prefix_rc=$?
if [ "$npm_prefix_rc" -ne 0 ]; then
  echo "::error::npm prefix check failed (exit ${npm_prefix_rc}): plugin=${PLUGIN:-$PRESET} shell=${LOGIN_SHELL} image=${IMAGE}:${IMAGE_VERSION}"
  exit 1
fi

# The user's go install and cargo install land in the user's
# home from sh -c and bash -c, the image's install-root variables name the
# user's dirs, those dirs hold nothing of root's, and the image's rustup
# updates. Each tool is skipped when the image does not have it.
install_prefix_rc=0
docker run --rm -i -u root --entrypoint bash "$image_name" \
  -s dev <"$script_dir/check-install-prefix.sh" || install_prefix_rc=$?
if [ "$install_prefix_rc" -ne 0 ]; then
  echo "::error::install prefix check failed (exit ${install_prefix_rc}): plugin=${PLUGIN:-$PRESET} shell=${LOGIN_SHELL} image=${IMAGE}:${IMAGE_VERSION}"
  exit 1
fi

# What the root install RUNs put under /usr/local and /opt is root's: a tarball
# unpacked keeping its owner would let the user (uid 1000, or the host's uid
# after the remap) rewrite commands on root's PATH. The base image's own
# entries are left out; an image without find lists none, so one it had would
# fail the check.
docker run --rm -u root --entrypoint sh "${IMAGE}:${IMAGE_VERSION}" -c \
  'command -v find >/dev/null || exit 0; for d in /usr/local /opt; do [ -d "$d" ] && find "$d" -xdev ! -uid 0 -print; done; true' \
  >base-nonroot.txt
root_owned_rc=0
docker run --rm -i -u root -v "$PWD/base-nonroot.txt:/tmp/base-nonroot:ro" --entrypoint bash "$image_name" \
  -s /tmp/base-nonroot <"$script_dir/check-root-owned.sh" || root_owned_rc=$?
if [ "$root_owned_rc" -ne 0 ]; then
  echo "::error::root-owned check failed (exit ${root_owned_rc}): plugin=${PLUGIN:-$PRESET} image=${IMAGE}:${IMAGE_VERSION}"
  exit 1
fi

# The root install RUNs leave nothing in root's ~/.android: the Android CLI
# that android-sdk's sdkmanager runs would otherwise keep ~275MB there.
root_android_rc=0
docker run --rm -u root --entrypoint sh "$image_name" -c 'test ! -e /root/.android' || root_android_rc=$?
if [ "$root_android_rc" -ne 0 ]; then
  echo "::error::root ~/.android check failed (exit ${root_android_rc}): plugin=${PLUGIN:-$PRESET} mode=${PIN_MODE} image=${IMAGE}:${IMAGE_VERSION}"
  docker run --rm -u root --entrypoint sh "$image_name" -c 'du -sh /root/.android; ls -A /root/.android' || true
  exit 1
fi

# The home is the user's and has the skel files. With PRE_HOME, what
# pre_user_setup made under it is the user's too and its ~/.bashrc was kept.
# With USER_SECTIONS, so are the volume's dir, whose owner a new volume takes,
# and the [[container.skel]] file.
home_owner_rc=0
docker run --rm -u root -e PRE_HOME="${PRE_HOME:-}" -e USER_SECTIONS="${USER_SECTIONS:-}" --entrypoint sh "$image_name" -c '
  h=/home/dev; rc=0; paths="$h"
  [ -z "$PRE_HOME" ] || paths="$h $h/.local $h/.local/share $h/.local/share/cocoon-e2e-pre $h/.bashrc"
  [ -z "$USER_SECTIONS" ] || paths="$paths $h/.cocoon-e2e-vol $h/.cocoon-e2e-skel"
  for p in $paths; do
    o="$(stat -c %u:%g "$p")" || { rc=1; continue; }
    [ "$o" = 1000:1000 ] || { echo "home-owner: $p is $o, want 1000:1000" >&2; rc=1; }
  done
  if [ -n "$PRE_HOME" ] && ! grep -qxF "# cocoon-e2e: pre_user_setup" "$h/.bashrc"; then echo "home-owner: ~/.bashrc from pre_user_setup was replaced" >&2; rc=1; fi
  for f in .profile .bash_profile; do
    if [ -e "/etc/skel/$f" ] && [ ! -e "$h/$f" ]; then echo "home-owner: /etc/skel/$f was not copied" >&2; rc=1; fi
  done
  exit "$rc"' || home_owner_rc=$?
if [ "$home_owner_rc" -ne 0 ]; then
  echo "::error::home-owner check failed (exit ${home_owner_rc}): plugin=${PLUGIN:-$PRESET} image=${IMAGE}:${IMAGE_VERSION}"
  exit 1
fi

# su - and sudo -i start the user's login shell from a clean environment; it
# must get back what docker exec gives, in every login shell, and root's must
# not. The entrypoint saves that environment at start, so run it, remapping
# the user to another uid to check the saved files' owner.
login_env_rc=0
login_env_ctr="$(docker run -d --hostname cocoon-e2e -e HOST_UID=4242 -e HOST_GID=4343 \
  -e "COCOON_E2E_VALUE=it's \"x\" \$HOME "$'\t' -e COCOON_E2E_EMPTY= "$image_name" sleep infinity)"
docker exec -i -u root "$login_env_ctr" bash -s dev <"$script_dir/check-login-env.sh" || login_env_rc=$?
docker rm -f "$login_env_ctr" >/dev/null
if [ "$login_env_rc" -ne 0 ]; then
  echo "::error::login environment check failed (exit ${login_env_rc}): plugin=${PLUGIN:-$PRESET} shell=${LOGIN_SHELL} image=${IMAGE}:${IMAGE_VERSION}"
  exit 1
fi

# BUILD_ONLY (single preset): the install RUN succeeded and the rc and login
# PATH checks passed, which is the whole verification. The round-trip below exercises
# plugin-independent entrypoint / UID-remap / no-new-privileges behaviour
# (covered by the minimal and --sudo none presets), so drop the image and
# stop here.
if [ -n "${BUILD_ONLY:-}" ]; then
  docker image rm "$image_name" >/dev/null
  echo "build-only: install RUN, rc and login PATH checks passed for plugin '${PLUGIN}' (${PIN_MODE}, ${LOGIN_SHELL}${PLUGIN_SCRIPTS:+, inline}); skipping runtime round-trip"
  exit 0
fi

dc up -d
# Always tear down (containers + volumes) on exit, including the
# `set -e` exits from the UID/GID poll below. Without the trap a
# mid-test failure leaves containers behind — irrelevant on
# ephemeral GHA runners but matters for local reruns and any
# future self-hosted runner.
cleanup() {
  dc down -v >/dev/null 2>&1 || true
  [ "$SUDO_MODE" != password ] || rm -f "$sudo_password_file"
}
trap cleanup EXIT
dc exec -T dev bash -lc 'echo cocoon-e2e-ok'

# docker-entrypoint.sh remaps the fixed-uid/gid (1000:1000) container
# user to the host owner of the bind-mounted workspace, then drops
# privileges. `up -d` returns before the entrypoint finishes, so poll
# until the in-container `dev` user resolves to the runner's uid AND
# gid — proof the committed, host-independent .devcontainer/ adapted
# to this host. Asserting gid catches a broken groupmod/primary-group
# remap that a uid-only check would miss.
host_uid="$(id -u)"
host_gid="$(id -g)"
container_uid=""
container_gid=""
for _ in $(seq 1 30); do
  container_uid="$(dc exec -T -u dev dev id -u 2>/dev/null | tr -d '\r\n' || true)"
  container_gid="$(dc exec -T -u dev dev id -g 2>/dev/null | tr -d '\r\n' || true)"
  if [ "$container_uid" = "$host_uid" ] && [ "$container_gid" = "$host_gid" ]; then
    break
  fi
  sleep 1
done
test "$host_uid" = "$container_uid" ||
  {
    echo "UID remap failed: host=$host_uid container=$container_uid" >&2
    exit 1
  }
test "$host_gid" = "$container_gid" ||
  {
    echo "GID remap failed: host=$host_gid container=$container_gid" >&2
    exit 1
  }

# The same login environment check through Compose, which mounts a tmpfs on
# /run/cocoon so the saved [env] values never reach the container's disk.
dc exec -T -u root dev \
  bash -s dev tmpfs <"$script_dir/check-login-env.sh"

# USER_SECTIONS: each section's effect in the running container.
if [ -n "${USER_SECTIONS:-}" ]; then
  # shellcheck disable=SC2016 # expands in the container
  dc exec -T -u dev dev bash -s "$LOGIN_SHELL" <<'EOF_USER_SECTIONS_CHECK' ||
rc=0
bad() { echo "user-sections: $1" >&2; rc=1; }
dir=/home/dev/.cocoon-e2e-vol
case "$PATH" in *":$dir/bin") ;; *) bad "[container.env] is not in docker exec: PATH=$PATH" ;; esac
[ "${E2E_DIR-}" = "$dir" ] || bad "[container.env] is not in docker exec: E2E_DIR=${E2E_DIR-}, want $dir"
seen="$("$1" -ic 'printf "\n%s\n" "$PATH"' </dev/null 2>/dev/null | tail -n 1)"
case "$seen" in "$dir/bin:"*) ;; *) bad "[container.shell.env] is not in the interactive $1: PATH=$seen" ;; esac
[ "$(cat /home/dev/.cocoon-e2e-skel)" = cocoon-e2e-skel ] || bad "[[container.skel]] did not put its file in the home"
grep -q " $dir " /proc/mounts || bad "[volumes] did not mount $dir"
touch "$dir/w" || bad "the user cannot write in the volume $dir"
exit "$rc"
EOF_USER_SECTIONS_CHECK
    {
      echo "::error::user-sections check failed: image=${IMAGE}:${IMAGE_VERSION}"
      exit 1
    }
fi

# Runtime proof of the requested sudo posture. The UID/GID poll above already
# proves the hardened modes do NOT break the root-phase entrypoint remap (the
# whole worry behind keeping them opt-in); these checks prove the posture took
# effect, run as `-u dev` because the image's final USER is root (sudo is moot
# for root):
#   1. /proc/self/status NoNewPrivs — the kernel flag docker sets from
#      security_opt; 1 under --sudo none, 0 otherwise. Image-independent.
#   2. sudo escalation — the user-visible effect, asserted per mode:
#        none     -> setuid sudo cannot raise privileges, so `sudo -n true` fails.
#        password -> `sudo -n true` fails (a password is required), but `sudo -S`
#                    with the seeded password succeeds.
#        default  -> the passwordless NOPASSWD grant makes `sudo -n true` succeed.
if [ "$SUDO_MODE" = none ]; then
  expected_nnp=1
else
  expected_nnp=0
fi
dc exec -T dev \
  grep -Eq "^NoNewPrivs:[[:space:]]+${expected_nnp}\$" /proc/self/status ||
  {
    echo "NoNewPrivs mismatch: expected ${expected_nnp} (SUDO_MODE=${SUDO_MODE:-default})" >&2
    dc exec -T dev \
      grep -i NoNewPrivs /proc/self/status >&2 || true
    exit 1
  }

# Capture sudo's exit code explicitly so the expected-failure paths (none /
# password) do not trip `set -e`.
sudo_rc=0
dc exec -T -u dev dev \
  sudo -n true || sudo_rc=$?
case "$SUDO_MODE" in
  none)
    test "$sudo_rc" -ne 0 ||
      {
        echo "SUDO_MODE=none but sudo escalation succeeded (no-new-privileges not enforced)" >&2
        exit 1
      }
    ;;
  password)
    test "$sudo_rc" -ne 0 ||
      {
        echo "SUDO_MODE=password but passwordless 'sudo -n' succeeded (no password required)" >&2
        exit 1
      }
    # The seeded password must authenticate. -k drops any cached timestamp so
    # this exercises real PAM auth; -p '' silences the prompt; -S reads stdin.
    pw_rc=0
    printf '%s\n' "$e2e_sudo_password" |
      dc exec -T -u dev dev \
        sudo -S -k -p '' true || pw_rc=$?
    test "$pw_rc" -eq 0 ||
      {
        echo "SUDO_MODE=password but the seeded password failed to authenticate (rc=$pw_rc)" >&2
        exit 1
      }
    # The user has the uid of the file's owner on the host, so only the
    # read-only mount keeps it from putting in a hash of its own.
    before="$(cat "$sudo_password_file")"
    # shellcheck disable=SC2016 # expands in the container
    if dc exec -T -u dev dev sh -c \
      'f=/run/secrets/sudo_password; echo x >"$f" || rm -f "$f" || mv -f /etc/hostname "$f" || chmod 666 "$f"'; then
      echo "the container's user changed /run/secrets/sudo_password" >&2
      exit 1
    fi
    test "$(cat "$sudo_password_file")" = "$before" ||
      {
        echo "the container changed the password file on the host" >&2
        exit 1
      }
    # Without a hash, a restart must drop the password of the start before.
    # The entrypoint warns after it locked the account, so wait for that.
    printf 'not a hash\n' >"$sudo_password_file"
    dc restart dev
    for _ in $(seq 1 30); do
      dc logs --no-log-prefix dev 2>&1 | grep 'does not hold the hash of a password' >/dev/null && break
      sleep 1
    done
    dc logs --no-log-prefix dev 2>&1 | grep 'does not hold the hash of a password' >/dev/null ||
      {
        echo "no warning from the entrypoint about a password file without a hash" >&2
        exit 1
      }
    if printf '%s\n' "$e2e_sudo_password" | dc exec -T -u dev dev sudo -S -k -p '' true; then
      echo "the previous sudo password still works after its hash was removed and the container restarted" >&2
      exit 1
    fi
    # A new password takes a restart, not a new container, though the command
    # replaces the file the container has mounted.
    printf 'changed\n' | "$COCOON" sudo-password
    dc restart dev
    pw_rc=1
    for _ in $(seq 1 30); do
      pw_rc=0
      printf 'changed\n' | dc exec -T -u dev dev sudo -S -k -p '' true || pw_rc=$?
      [ "$pw_rc" -eq 0 ] && break
      sleep 1
    done
    test "$pw_rc" -eq 0 ||
      {
        echo "the changed sudo password failed to authenticate after a restart (rc=$pw_rc)" >&2
        exit 1
      }
    ;;
  *)
    test "$sudo_rc" -eq 0 ||
      {
        echo "default run but passwordless sudo failed (rc=$sudo_rc)" >&2
        exit 1
      }
    ;;
esac

# Image-sync copy on the first start after the image changes, without a
# rebuild: make the ~/.local volume look like an older image's (stale stamp,
# a file missing) and restart. The entrypoint must extract the root-owned
# snapshot as the remapped user, keep the owner-only modes, warn about
# nothing, and record the image's stamp. The bind mount below ~/.local hides
# the image's nested/img and holds a marker; the copy must write nothing there.
dc exec -T -u dev dev \
  sh -c 'printf "stale\n" >~/.local/.cocoon-image-stamp && rm -rf ~/.local/share/cocoon-e2e/sec && touch ~/.local/share/cocoon-e2e/nested/marker'
dc restart dev
sync_state=""
sync_want="700 $host_uid 600 $host_uid nested-untouched "
for _ in $(seq 1 30); do
  sync_state="$(dc exec -T -u dev dev \
    sh -c 'cmp -s ~/.local/.cocoon-image-stamp ~/.image-sync/stamps/.local && cd ~/.local/share/cocoon-e2e && stat -c "%a %u" sec sec/f && test ! -e nested/img && test -e nested/marker && echo nested-untouched' 2>/dev/null | tr '\n' ' ' || true)"
  [ "$sync_state" = "$sync_want" ] && break
  sleep 1
done
test "$sync_state" = "$sync_want" ||
  {
    echo "image-sync copy failed: got '${sync_state}', want a stamp match and '${sync_want}'" >&2
    dc logs dev >&2 || true
    exit 1
  }
sync_logs="$(dc logs dev 2>&1)"
if grep -q 'could not refresh' <<<"$sync_logs"; then
  echo "image-sync copy printed a warning:" >&2
  printf '%s\n' "$sync_logs" >&2
  exit 1
fi

# Image-sync without a uid remap (a host uid of 1000, which the runner's uid
# is not): a new volume holds the image's files as Docker copied them, with
# the dir the root step made. After a stale stamp, the next start must copy
# the snapshot over them without a warning. COCOON_SUDO is off because plain
# docker run mounts no password file, which would warn in password mode.
noremap_vol="cocoon-e2e-noremap-$$"
trap 'cleanup; docker volume rm -f "$noremap_vol" >/dev/null 2>&1 || true' EXIT
noremap_run=(docker run --rm -v "$noremap_vol:/home/dev/.local" -e HOST_UID=1000 -e HOST_GID=1000 -e COCOON_SUDO= "$image_name")
"${noremap_run[@]}" sh -c 'printf "stale\n" >~/.local/.cocoon-image-stamp'
noremap_rc=0
noremap_out="$("${noremap_run[@]}" sh -c 'cmp -s ~/.local/.cocoon-image-stamp ~/.image-sync/stamps/.local && echo stamp-match' 2>&1)" || noremap_rc=$?
test "$noremap_rc" -eq 0 && test "$noremap_out" = "stamp-match" ||
  {
    echo "image-sync copy without a uid remap failed (rc=$noremap_rc), want only 'stamp-match':" >&2
    printf '%s\n' "$noremap_out" >&2
    exit 1
  }

# Mount parents without a uid remap: Docker makes a missing mount point's
# parents root-owned, so the image must already have them as the user's.
mount_rc=0
dc run --rm -T -e HOST_UID=1000 -e HOST_GID=1000 dev \
  bash -s /home/dev/.cocoon-e2e-m /home/dev/.cocoon-e2e-m/a <"$script_dir/check-mount-parents.sh" || mount_rc=$?
test "$mount_rc" -eq 0 || {
  echo "check-mount-parents failed (rc=$mount_rc)" >&2
  exit 1
}
test "$(stat -c %u:%g "$mount_src")" = "$mount_src_owner" || {
  echo "the bind mount's source $mount_src changed owner from $mount_src_owner to $(stat -c %u:%g "$mount_src")" >&2
  exit 1
}

# trap EXIT (installed after `up -d` above) runs `down -v` on exit.
