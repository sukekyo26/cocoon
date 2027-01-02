# cocoon — local Go development tasks.
# https://just.systems  (install: `brew install just`, `cargo install just`,
# or download from https://github.com/casey/just/releases)

pkgs       := "./..."
cover_file := "coverage.out"
# The only golangci-lint pin: `setup` installs it, and `_golangci-lint` checks it.
golangci_lint_version := "2.16.0"
# The only gopls pin: `lint` runs it with `go run`, so there is nothing to install.
gopls_version := "0.25.0"
# Default version is the trimmed contents of the repo-root VERSION file.
# Override at build time with e.g. `VERSION=1.2.3 just build`.
version    := env_var_or_default("VERSION", trim(`cat VERSION 2>/dev/null || echo 0.0.0-dev`))
ldflags    := "-s -w -X github.com/sukekyo26/cocoon/internal/version.Version=" + version
# Trivy scan target: the generated .devcontainer/ tree to audit. cocoon's own
# repo has no .devcontainer/, so the default points at the sandbox
# e2e/docker-roundtrip.sh leaves behind (CI's target; its trap tears down
# containers, not the directory). Override per invocation, e.g.
# `just trivy-static ~/myproject/.devcontainer`.
devcontainer_dir := "e2e/test-project/.devcontainer"
trivy_ignore     := justfile_directory() + "/.trivyignore.yaml"

# List available recipes
default:
    @just --list

# Installs into `$(go env GOBIN)`, or the first GOPATH entry's bin when GOBIN is
# unset; `go` and `just` must already be present.
# CI runs this recipe too.
# govulncheck and shfmt are pinned as `tool` dependencies in go.mod and run via
# `go tool`. shellcheck has no `go install` path; install it from your OS
# package manager (the recipe warns if it is missing).
# Install the pinned golangci-lint that `just ci` needs.
setup:
    #!/usr/bin/env bash
    set -euo pipefail
    # Mirror where `go install` would land so the printed path is accurate:
    # $GOBIN if set, else the first GOPATH entry's bin.
    bindir="$(go env GOBIN)"
    [ -n "${bindir}" ] || bindir="$(go env GOPATH | cut -d: -f1)/bin"
    mkdir -p "${bindir}"
    echo "Installing dev tools into ${bindir} ..."
    # The pinned install.sh SHA256-verifies the downloaded binary.
    curl -sSfL --proto '=https' --tlsv1.2 \
        https://raw.githubusercontent.com/golangci/golangci-lint/114493f9b3e7257d29e4130f2b4a4aadefbb6845/install.sh \
        | sh -s -- -b "${bindir}" "v{{golangci_lint_version}}"
    command -v shellcheck >/dev/null 2>&1 \
        || echo >&2 "NOTE: shellcheck not found — how to install: https://github.com/koalaman/shellcheck#installing"
    command -v trivy >/dev/null 2>&1 \
        || echo >&2 "NOTE: trivy not found — see https://github.com/aquasecurity/trivy/releases or 'brew install trivy' (only needed for the trivy-* recipes; not part of 'just ci')"
    echo "Done. Ensure ${bindir} is on your PATH, then run 'just ci'."

# Fail unless the golangci-lint that PATH resolves to is the pinned version.
_golangci-lint:
    #!/usr/bin/env bash
    set -euo pipefail
    pinned="{{golangci_lint_version}}"
    if ! path="$(command -v golangci-lint)"; then
        echo "golangci-lint not found on PATH; this repo pins ${pinned}." >&2
        echo "Run 'just setup'. If it is still not found, add the directory 'just setup' prints to PATH." >&2
        exit 1
    fi
    found="$(golangci-lint version --short 2>/dev/null || true)"
    if [ "${found#v}" != "${pinned}" ]; then
        echo "golangci-lint version mismatch: this repo pins ${pinned}, but PATH has ${found:-an unknown version} at ${path}." >&2
        echo "Run 'just setup'. If this error stays, ${path} shadows the copy it installed: remove it, or put the directory 'just setup' prints earlier on PATH." >&2
        exit 1
    fi

# Format Go source with gofumpt + goimports (via golangci-lint formatters)
fmt: _golangci-lint
    golangci-lint fmt {{pkgs}}

# Verify the tree is formatted (CI gate)
fmt-check: _golangci-lint
    golangci-lint fmt --diff {{pkgs}}

# LIMIT: the go fix of the Go on PATH runs: one newer than go.mod's may know
# more fixes and fail fix-check on a clean tree.
# Rewrite Go to the newer forms go fix knows, and format, until nothing changes
fix: _golangci-lint
    #!/usr/bin/env bash
    set -euo pipefail
    for _ in 1 2 3 4 5; do
        go fix {{pkgs}}
        golangci-lint fmt {{pkgs}}
        if go fix -diff {{pkgs}} >/dev/null; then exit 0; fi
    done
    echo "fix: go fix still changes the code after 5 runs: read git diff" >&2
    exit 1

# Fail when go fix would change the code (CI gate)
fix-check:
    #!/usr/bin/env bash
    set -euo pipefail
    go fix -diff {{pkgs}} || {
        echo "fix-check: go fix failed or would change the code: run 'just fix' for a diff above; with no diff, fix the compiler's errors above" >&2
        exit 1
    }

# Run golangci-lint with the strict config, then gopls
lint: _golangci-lint && _gopls
    golangci-lint run {{pkgs}}

# gopls exits 0 whatever it finds, a file that does not parse included, so any
# line it prints fails. Files not yet added to git are checked too; a deleted
# one that git still lists is left out.
_gopls:
    #!/usr/bin/env bash
    set -euo pipefail
    files=()
    while IFS= read -r -d '' f; do
        if [ -e "$f" ]; then files+=("$f"); fi
    done < <(git ls-files -z --cached --others --exclude-standard -- '*.go')
    # A failure inside <(...) does not stop the script, and gopls given no file
    # finds nothing.
    if [ "${#files[@]}" -eq 0 ]; then
        echo "lint: git listed no .go file for gopls: see git's error above" >&2
        exit 1
    fi
    # stderr is not captured: `go run` writes "go: downloading ..." there.
    found="$(go run golang.org/x/tools/gopls@v{{gopls_version}} check -severity=hint "${files[@]}")" || {
        echo "lint: gopls failed: see its error above" >&2
        exit 1
    }
    if [ -n "$found" ]; then
        printf '%s\n' "$found"
        echo "lint: fix what gopls reports above" >&2
        exit 1
    fi

# Run `go vet`
vet:
    go vet {{pkgs}}

# Run go test with shuffled order (no race; race needs CGO + a C compiler)
test: build
    go test -shuffle=on {{pkgs}}

# Run go test with race detector (CI-only; needs CGO and gcc/clang installed)
test-race: build
    CGO_ENABLED=1 go test -race -shuffle=on {{pkgs}}

# Run go test with coverage and emit coverage.out + coverage.html
cover:
    go test -shuffle=on -covermode=atomic -coverpkg=./internal/... -coverprofile={{cover_file}} {{pkgs}}
    go tool cover -html={{cover_file}} -o coverage.html
    go tool cover -func={{cover_file}} | tail -1

# CI gate: coverage + total threshold (default 90%, override with MIN_COVERAGE)
cover-check:
    #!/usr/bin/env bash
    set -euo pipefail
    min_coverage="${MIN_COVERAGE:-90}"
    go test -shuffle=on -covermode=atomic \
        -coverpkg=./internal/... -coverprofile={{cover_file}} {{pkgs}}
    go tool cover -func={{cover_file}} | tail -1
    total=$(go tool cover -func={{cover_file}} | awk '/^total:/ {gsub("%","",$3); print $3}')
    echo "Total coverage: ${total}% (threshold: ${min_coverage}%)"
    awk -v t="$total" -v m="$min_coverage" 'BEGIN { exit (t+0 >= m+0) ? 0 : 1 }' || {
        echo "::error::Coverage ${total}% is below threshold ${min_coverage}%"
        exit 1
    }

# Run govulncheck against the module
vuln:
    go tool govulncheck ./...

# Run after intentional changes to generators, help, or the output of
# `cocoon init` or `cocoon plugin scaffold`, then commit the updated golden /
# snapshot files under each package's testdata/ along with the source change.
# CI runs without -update-golden, so any drift fails the test job.
# Regenerate all golden / snapshot files in one shot.
regen-snapshots:
    go test ./internal/generate/dockerfile       -update-golden
    go test ./internal/generate/compose          -update-golden
    go test ./internal/generate/devcontainerjson -update-golden
    go test ./internal/cli/init                  -update-golden
    go test ./internal/cli/plugin                -run TestScaffoldGolden -update-golden
    go test ./internal/cli                       -run TestHelpGolden -update-golden

# Build a cocoon binary for the host OS/arch.
build:
    @mkdir -p bin
    CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags "{{ldflags}}" -o bin/cocoon ./cmd/cocoon

# Cross-compile bin/cocoon-{linux,darwin}-{amd64,arm64}.
build-all:
    @mkdir -p bin
    CGO_ENABLED=0 GOOS=linux  GOARCH=amd64 go build -trimpath -buildvcs=false -ldflags "{{ldflags}}" -o bin/cocoon-linux-amd64  ./cmd/cocoon
    CGO_ENABLED=0 GOOS=linux  GOARCH=arm64 go build -trimpath -buildvcs=false -ldflags "{{ldflags}}" -o bin/cocoon-linux-arm64  ./cmd/cocoon
    CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -trimpath -buildvcs=false -ldflags "{{ldflags}}" -o bin/cocoon-darwin-amd64 ./cmd/cocoon
    CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -buildvcs=false -ldflags "{{ldflags}}" -o bin/cocoon-darwin-arm64 ./cmd/cocoon

# Build all release binaries and write bin/SHA256SUMS for GitHub Releases.
release-assets: build-all
    #!/usr/bin/env bash
    set -euo pipefail
    cd bin
    # macOS ships shasum instead of sha256sum; both print "<hash>  <file>".
    if command -v sha256sum >/dev/null 2>&1; then sum=(sha256sum)
    elif command -v shasum >/dev/null 2>&1; then sum=(shasum -a 256)
    else echo "release-assets: install sha256sum (coreutils) or shasum (perl)" >&2; exit 1
    fi
    "${sum[@]}" cocoon-linux-amd64 cocoon-linux-arm64 \
                cocoon-darwin-amd64 cocoon-darwin-arm64 > SHA256SUMS
    echo "wrote bin/SHA256SUMS"

# Verify go.sum integrity (supply-chain check)
mod-verify:
    go mod verify

# Verify go.mod and go.sum are tidy (direct and indirect requirements, no unused modules)
mod-tidy-check:
    go mod tidy -diff

# Run shellcheck across all *.sh files in the repo (severity=style)
shellcheck:
    @command -v shellcheck >/dev/null 2>&1 || { echo >&2 "shellcheck not installed; how to install: https://github.com/koalaman/shellcheck#installing"; exit 1; }
    shellcheck --severity=style $(find . -type f -name '*.sh' -not -path './.git/*' -not -path './bin/*')

# Format all *.sh files in-place with shfmt (gofmt-style)
shfmt:
    go tool shfmt -i 2 -ci -w $(find . -type f -name '*.sh' -not -path './.git/*' -not -path './bin/*')

# Verify all *.sh files are shfmt-clean (CI gate)
shfmt-check:
    go tool shfmt -i 2 -ci -d $(find . -type f -name '*.sh' -not -path './.git/*' -not -path './bin/*')

# Trivy misconfiguration scan of a generated .devcontainer/. Only the
# Dockerfile is in scope: Trivy ships no misconfig checks for Compose, so
# docker-compose.yml is a no-op here (compose posture is asserted instead by
# the SUDO_MODE checks in e2e/docker-roundtrip.sh). CI gate: any finding not
# justified in .trivyignore.yaml exits 1.
# Scan a generated .devcontainer/ for Dockerfile misconfigurations.
trivy-config dir=devcontainer_dir:
    @command -v trivy >/dev/null 2>&1 || { echo >&2 "trivy not installed; see https://github.com/aquasecurity/trivy/releases or 'brew install trivy'"; exit 1; }
    trivy config --quiet --exit-code 1 --misconfig-scanners dockerfile --ignorefile "{{trivy_ignore}}" "{{dir}}"

# Trivy secret scan of a generated .devcontainer/. Matters most for plugins/:
# it holds the plugin install scripts verbatim,
# so a token committed into a catalog install.sh surfaces here. Needs no
# vulnerability DB. CI gate: any hit exits 1.
# Scan a generated .devcontainer/ for leaked secrets.
trivy-secret dir=devcontainer_dir:
    @command -v trivy >/dev/null 2>&1 || { echo >&2 "trivy not installed; see https://github.com/aquasecurity/trivy/releases or 'brew install trivy'"; exit 1; }
    trivy fs --quiet --scanners secret --exit-code 1 --ignorefile "{{trivy_ignore}}" "{{dir}}"

# Both build-free gates in one shot. They read the generated files alone,
# which is what makes them usable from plugin-e2e.yml, where the single preset
# removes each image right after its rc check.
# Run both build-free Trivy gates over a generated .devcontainer/.
trivy-static dir=devcontainer_dir: (trivy-config dir) (trivy-secret dir)

# Report-only CVE scan of a built image. Deliberately never gates: base image
# CVEs are upstream and unfixable here, so a red check would train reviewers
# to ignore it.
# Report HIGH/CRITICAL CVEs in a built image (never fails).
trivy-image image:
    @command -v trivy >/dev/null 2>&1 || { echo >&2 "trivy not installed; see https://github.com/aquasecurity/trivy/releases or 'brew install trivy'"; exit 1; }
    trivy image --quiet --exit-code 0 --scanners vuln --severity HIGH,CRITICAL --ignore-unfixed "{{image}}"

# Same misconfig gate against the committed generator snapshots. Needs no
# docker and no `cocoon gen`, so it runs on a bare checkout — the local smoke
# test before touching the Dockerfile generator. Covers the shell variants
# only; the CI gates above cover real output across every plugin.
# Run the misconfig gate against the committed Dockerfile snapshots.
trivy-golden:
    @command -v trivy >/dev/null 2>&1 || { echo >&2 "trivy not installed; see https://github.com/aquasecurity/trivy/releases or 'brew install trivy'"; exit 1; }
    trivy config --quiet --exit-code 1 --misconfig-scanners dockerfile --ignorefile "{{trivy_ignore}}" --file-patterns 'dockerfile:.*\.expected' internal/generate/dockerfile/testdata

# Needs floe: its version is in .floe/repository.yaml, and floe refuses another.
_floe:
    @command -v floe >/dev/null 2>&1 || { echo >&2 "floe not installed; get the version .floe/repository.yaml names from https://github.com/sukekyo26/floe/releases"; exit 1; }

# The pages are not committed: site.yml draws and publishes them.
# Draw the docs site's pages (site/*/*.html) from their data files.
site: _floe && _site-icon
    floe repository render

# floe's template docs has no setting for the tab's icon, so the pages take
# the one of site/index.html once they are drawn.
_site-icon:
    icon="$(grep -o '<link rel="icon"[^>]*>' site/index.html)" perl -0pi -e 's{</title>}{</title>$ENV{icon}}' site/*/*.html

# The checks that need no floe (both languages match, the examples work) are
# in `just test`. Not part of `just ci`, which must run without floe.
# Draw the docs site and check its templates, pages and links (CI gate).
site-check: _floe
    floe repository render
    floe repository check
    just _site-icon
    SITE_DRAWN=1 go test -count=1 -run '^TestPages$' ./tests/site

# Not run in CI: it needs Chrome and the network. Run it when the screens of
# `cocoon init` change.
# Take the docs site's pictures of `cocoon init` again (site/*/images).
site-images: build
    python3 tools/site-images/shoot.py bin/cocoon site

# Composite pre-push gate mirroring the GitHub Actions pipeline. The trivy-*
# recipes are deliberately excluded: they audit `cocoon gen` OUTPUT, which
# this repo does not carry and CI produces via e2e/docker-roundtrip.sh (which
# local WSL2 cannot run). Use `just trivy-golden` for the build-free local
# smoke test.
ci: fmt-check fix-check vet lint test cover-check vuln mod-verify mod-tidy-check shellcheck shfmt-check
