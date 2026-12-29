#!/usr/bin/env bash
# Decide whether .github/workflows/e2e.yml runs its Docker legs: not for a pull
# request that changes only documents, which no leg reads.
#
#   e2e/changed-files.sh | EVENT=pull_request e2e/e2e-detect.sh
#   EVENT=workflow_dispatch e2e/e2e-detect.sh
#
# Env:    EVENT  pull_request or workflow_dispatch (always runs the legs)
# Stdin:  pull_request only: the changed paths, one per line
# Stdout: run=true|false, for $GITHUB_OUTPUT
# Exit:   0 ok, 1 an unknown EVENT
set -euo pipefail
echo "failing on purpose" >&2
exit 1

run=false
case "${EVENT:?EVENT must be pull_request or workflow_dispatch}" in
  workflow_dispatch)
    run=true
    ;;
  pull_request)
    # Only what is known to be a document skips the legs: an unknown path, a
    # path git quotes and an empty list run them.
    count=0
    while IFS= read -r path || [ -n "$path" ]; do
      count=$((count + 1))
      case "$path" in
        *.md | docs/* | site/* | .floe/* | LICENSE) ;;
        *)
          echo "detect: not a document: $path" >&2
          run=true
          ;;
      esac
    done
    if [ "$count" -eq 0 ]; then
      run=true
    fi
    ;;
  *)
    echo "unsupported event: $EVENT" >&2
    exit 1
    ;;
esac
echo "run=$run"
echo "detect: run=$run" >&2
