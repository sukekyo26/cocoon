#!/usr/bin/env bash
# Decide which Docker legs .github/workflows/e2e.yml runs, and print its build
# matrix. A pull request that changes only documents, which no leg reads, runs
# none. Any other runs the OS legs; the language images (node, python, golang,
# rust) are Debian with a toolchain, so their legs run too only for a pull
# request into main, one that changes the language images' configuration or the
# E2E scripts, and a workflow_dispatch.
#
#   e2e/changed-files.sh | EVENT=pull_request BASE_REF=<branch> e2e/e2e-detect.sh
#   EVENT=workflow_dispatch e2e/e2e-detect.sh
#
# Env:    EVENT     pull_request or workflow_dispatch (always runs every leg)
#         BASE_REF  pull_request only: the branch the PR merges into
# Stdin:  pull_request only: the changed paths, one per line
# Stdout: run=true|false and include=<matrix JSON>, for $GITHUB_OUTPUT
# Exit:   0 ok, not 0 an unknown EVENT or no BASE_REF
set -euo pipefail

# The legs cover every entry of SupportedImages (internal/config/images.go) at
# the first of its Tags, on amd64. arm64 has one leg per package manager
# (ubuntu with sudo=password, and amazonlinux), for arm64-only generator drift
# without a long queue on every PR.
#
# scan-image marks one leg per base image: the CVE report is about the base
# image, so another leg on the same one would only repeat it.
#
# The sudo-mode legs run the sudo modes other than the default, which every
# other leg has:
#   none     -> no-new-privileges blocks escalation.
#   password -> the entrypoint sets the password from the hash in
#               ~/.cocoon/sudo-password at each start; without one sudo refuses
#               (no silent passwordless fallback), and the container cannot
#               change the file.
#
# pre-home (PRE_HOME in docker-roundtrip.sh): the sudo=none leg also builds with
# a pre_user_setup that makes the home before useradd, on ubuntu so the removal
# of its uid-1000 account runs too; the others keep the usual path.
#
# user-sections (USER_SECTIONS in docker-roundtrip.sh): the config sections that
# cocoon init writes by itself only for the language images, on an OS leg so
# that every PR builds them.
os_legs=(
  '{"label":"amd64 / ubuntu","runs-on":"ubuntu-latest","image":"ubuntu","image-version":"26.04","scan-image":true}'
  '{"label":"amd64 / debian","runs-on":"ubuntu-latest","image":"debian","image-version":"12","scan-image":true,"user-sections":"1"}'
  '{"label":"amd64 / amazonlinux","runs-on":"ubuntu-latest","image":"amazonlinux","image-version":"2023","scan-image":true}'
  '{"label":"arm64 / amazonlinux","runs-on":"ubuntu-24.04-arm","image":"amazonlinux","image-version":"2023"}'
  '{"label":"amd64 / ubuntu / sudo=none","runs-on":"ubuntu-latest","image":"ubuntu","image-version":"26.04","sudo-mode":"none","pre-home":"1"}'
  '{"label":"amd64 / ubuntu / sudo=password","runs-on":"ubuntu-latest","image":"ubuntu","image-version":"26.04","sudo-mode":"password"}'
  '{"label":"arm64 / ubuntu / sudo=password","runs-on":"ubuntu-24.04-arm","image":"ubuntu","image-version":"26.04","sudo-mode":"password"}'
)
language_legs=(
  '{"label":"amd64 / node","runs-on":"ubuntu-latest","image":"node","image-version":"26-bookworm-slim","scan-image":true}'
  '{"label":"amd64 / python","runs-on":"ubuntu-latest","image":"python","image-version":"3.14-slim-bookworm","scan-image":true}'
  '{"label":"amd64 / golang","runs-on":"ubuntu-latest","image":"golang","image-version":"1.26-bookworm","scan-image":true}'
  '{"label":"amd64 / rust","runs-on":"ubuntu-latest","image":"rust","image-version":"1.96-bookworm","scan-image":true}'
)

# The files that hold the language images' configuration: their names and tags,
# their PATH fix, and the code that writes it. images.go and render.go serve the
# OS images too, so some changes there run the language legs for nothing.
language_files=(
  internal/config/images.go
  internal/cli/init/image_path_fix.go
  internal/cli/init/render.go
)

run=false
languages=false
case "${EVENT:?EVENT must be pull_request or workflow_dispatch}" in
  workflow_dispatch)
    run=true
    languages=true
    ;;
  pull_request)
    if [ "${BASE_REF:?BASE_REF must be the branch the pull request merges into}" = main ]; then
      languages=true
    fi
    # Only what is known to be a document skips the legs: an unknown path, a
    # path git quotes and an empty list run them.
    count=0
    while IFS= read -r path || [ -n "$path" ]; do
      count=$((count + 1))
      case "$path" in
        *.md | docs/* | site/* | .floe/* | LICENSE) continue ;;
      esac
      echo "detect: not a document: $path" >&2
      run=true
      case "$path" in
        # A path git quotes may be any file.
        e2e/* | .github/workflows/e2e.yml | '"'*) languages=true ;;
      esac
      for f in "${language_files[@]}"; do
        if [ "$path" = "$f" ]; then languages=true; fi
      done
    done
    if [ "$count" -eq 0 ]; then
      run=true
      languages=true
    fi
    ;;
  *)
    echo "unsupported event: $EVENT" >&2
    exit 1
    ;;
esac

legs=()
if [ "$run" = true ]; then
  legs=("${os_legs[@]}")
  if [ "$languages" = true ]; then
    legs+=("${language_legs[@]}")
  fi
fi
echo "run=$run"
echo "include=[$(
  IFS=,
  echo "${legs[*]}"
)]"
echo "detect: base=${BASE_REF:-} run=$run languages=$languages -> ${#legs[@]} leg(s)" >&2
