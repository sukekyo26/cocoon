#!/usr/bin/env bash
# Print the paths a pull request changes, for the detect jobs of
# .github/workflows/e2e.yml and plugin-e2e.yml.
#
#   EVENT=pull_request BASE_SHA=<sha> HEAD_SHA=<sha> e2e/changed-files.sh
#
# Env:    EVENT               the workflow's event name
#         BASE_SHA, HEAD_SHA  pull_request only: the ends of the PR; their
#                             common ancestor must be in the clone too
# Stdout: one path per line, a moved file under its old and its new path; nothing
#         for an event other than pull_request
# Exit:   0 ok, not 0 when git could not list them (what is printed may then be
#         only a part, so the caller must set pipefail)
set -euo pipefail

cd "$(dirname "$0")/.."
if [ "${EVENT:?EVENT must be the event name of the workflow}" != pull_request ]; then
  exit 0
fi
# core.quotePath=false passes a non-ASCII path as is, not quoted, so the rules
# of the detect scripts match it. --no-renames keeps the old path of a moved file.
# LIMIT: a path with a newline, tab, " or \ still comes quoted; use -z (and
# read NUL-separated paths in the detect scripts) if such a path is ever added.
git -c core.quotePath=false diff --no-renames --name-only \
  "${BASE_SHA:?BASE_SHA must be the commit of the base branch}...${HEAD_SHA:?HEAD_SHA must be the last commit of the PR}"
