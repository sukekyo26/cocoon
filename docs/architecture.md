# Architecture

> [!WARNING]
> cocoon is in v0.x (alpha). By using it, please understand and accept that the CLI flags, the config file schema, and plugin contracts may change before 1.0, and that breaking changes can land in any release. See the [CHANGELOG](../CHANGELOG.md) and the README's "Project status" section.

## Design philosophy

cocoon reads a project-local config file, assembles the relevant plugin assets via a layered file source, and writes a `.devcontainer/` stack. Container lifecycle (build / up / down / exec) is handled by `docker compose` or VS Code Dev Containers.

These rules drive the design:

1. **Pure generator.** The output is plain Compose + Dockerfile, so any tool that speaks them works.
2. **IDE-neutral.** The same `.devcontainer/` runs under both VS Code Dev Containers and CLI-only workflows.
3. **Single static binary.** Plugins ship inside the binary via `go:embed`; `curl | sh` installs cocoon anywhere.

## High-level flow

```mermaid
flowchart LR
    user([User]) -->|cocoon init| toml[cocoon.toml]
    toml -->|cocoon gen| dc[.devcontainer/]
    dc --> dockerfile[Dockerfile]
    dc --> compose[docker-compose.yml]
    dc --> dcjson[devcontainer.json]
    dc --> envfile[.env]
    dc --> entry[docker-entrypoint.sh]
    dockerfile --> docker([docker compose up])
    compose --> docker
    dcjson --> vscode([VS Code Reopen-in-Container])
```

`cocoon init` walks the user through an interactive form and writes `cocoon.toml`. `cocoon gen` then turns that file into a `.devcontainer/` directory consumable by either Docker or VS Code.

For reproducible builds, an optional `cocoon lock` step sits between the two: it resolves every enabled `version_capable` plugin's version constraint (pinned inline in the `[plugins].enable` array) to a concrete version and per-arch checksums **over the network**, then writes `cocoon.lock` next to the config file. `cocoon gen` consumes that lock **offline**, so the same config file + `cocoon.lock` always generate the same `.devcontainer/`. The lock is the only point in the pipeline that reaches the network; generation itself stays hermetic. See [`cocoon lock` in `commands.md`](commands.md) for the file format and flags.

## Components

| Component | Path | Role |
|---|---|---|
| Discovery | `internal/config/discovery.go` | Walks cwd → `.cocoon/` → parents to locate `cocoon.toml`, stopping at `.git` or `$HOME`. |
| Plugin LayeredFS | `internal/plugin/layered.go` | Overlays project / user / embedded plugin trees with priority `project > user > embedded`. |
| Generators | `internal/generate/{dockerfile,compose,devcontainerjson,envfile,shellrc}` | Emit each artifact under `.devcontainer/`. Plugin install scripts are read directly from the LayeredFS and written to `.devcontainer/plugins/`, which the generated Dockerfile mounts. |
| Workspace generator | `internal/generate/codeworkspace` | Opt-in `cocoon gen workspace` subcommand. Reads `[code_workspace]` from the config file, `~`-expands folder paths and relativizes them against the directory the `.code-workspace` file is written to (the project root by default, or `--output` when set), and writes `<name>.code-workspace` at the project root (not under `.devcontainer/`). |
| i18n catalog | `internal/i18n/` | Switches CLI prompts and inline config-file comments between English and Japanese. |

## Plugin system

cocoon ships its plugin catalog inside the binary at build time. Each plugin lives under `internal/plugin/catalog/<id>/{plugin.toml, install.<category>.sh}` and is loaded through a 3-layer overlay so users can override or add plugins by dropping files under `~/.cocoon/plugins/` or `<project>/.cocoon/plugins/`.

```mermaid
flowchart TB
    enable[plugins.enable list] --> layered{LayeredFS lookup}
    layered -->|1st priority| project["&lt;project&gt;/.cocoon/plugins/"]
    layered -->|2nd priority| usr["~/.cocoon/plugins/"]
    layered -->|3rd priority| embedded["go:embed catalog"]
    project --> scripts[".devcontainer/plugins/&lt;id&gt;/"]
    usr --> scripts
    embedded --> scripts
    scripts --> dockerfile["Dockerfile RUN --mount=type=bind ..."]
```

The generator reads each enabled plugin's `install.<category>.sh` (and `install_user.sh`, when present) directly from the LayeredFS and writes it to `.devcontainer/plugins/<id>/`, unchanged but for one comment line that marks it as generated and, in a script that calls `cocoon_rc_add`, that function's definition after it. The Dockerfile copies that directory into a stage of its own (`plugin-scripts`) and bind-mounts one script from it into each install `RUN`, with a `.curlrc` that makes `curl` give up on a stalled download, so a diff of the Dockerfile shows the image's structure, a diff of `plugins/` the scripts, and no script ends up in the image. Changing a script rebuilds its `RUN` and the layers after it. The stage's `COPY --chmod` makes the scripts readable to the container user whatever the modes on the host. `cocoon gen` deletes the marked scripts the config no longer uses, after it has written the Dockerfile. With `[workspace] plugin_scripts = "inline"`, the stage holds the scripts itself, one `COPY` heredoc each, and no `plugins/` is written; the install `RUN`s are the same. Per-script env vars (PIN / CHECKSUM_* / RC_FILE / etc.) live on the same `RUN` line so they stay scoped to that step. No host cache directory is created — the build needs nothing beyond the project tree itself, which is what makes `cocoon gen` work the same way from inside the dev container as from the host.

## Generator pipeline

```mermaid
sequenceDiagram
    participant cli as cocoon gen
    participant cfg as config.Discover
    participant fs as plugin.LayeredFS
    participant gen as Generators
    cli->>cfg: find the config file
    cfg-->>cli: WorkspaceContext
    cli->>fs: build LayeredFS (project ∪ user ∪ embedded)
    fs-->>cli: fs.FS
    cli->>gen: dockerfile / compose / devcontainerjson / envfile / shellrc (read install.<category>.sh through fs.FS)
    gen-->>cli: artifacts
    cli->>cli: write to .devcontainer/
```

Each artifact is rendered into memory first, then written atomically through `internal/cli/generate/WriteArtifacts`.

## Generated artifacts

```text
.devcontainer/
├── Dockerfile               # Container build; mounts the scripts in plugins/
├── plugins/<id>/*.sh        # Install scripts of the enabled plugins; not with plugin_scripts = "inline"
├── docker-compose.yml       # Compose file for the dev container + sidecars
├── docker-compose.build.yml # Only with [container] shared_image; the build section, laid over docker-compose.yml to build
├── docker-entrypoint.sh     # Remaps the user to the host UID/GID, then refreshes ~/.local and opted-in plugin volumes from the image
├── .env                     # COMPOSE_PROJECT_NAME, CONTAINER_SERVICE_NAME, USERNAME; SUDO_MODE in password mode, SHARED_IMAGE with shared_image (host-independent)
├── .gitignore               # Only in [container.sudo] password mode; ignores .env.local
└── devcontainer.json        # Only when [workspace] devcontainer = true
```

`[container.sudo]` password mode is the one case where `cocoon init` writes outside `cocoon.toml`: `cocoon init --sudo password` (interactively) seeds the gitignored `SUDO_PASSWORD` secret into `.devcontainer/.env.local` and upserts the matching ignore rule into `.devcontainer/.gitignore` (preserving any existing rules and the file's permissions). Compose mounts the file into the container as a secret; it never reaches the image, is never committed and never regenerated by `cocoon gen`.

`docker-entrypoint.sh` runs as root on every container start. It first remaps the container user's UID/GID to the host owner of the bind-mounted workspace — this is what makes the committed `.devcontainer/` host-independent — sets the sudo password in `[container.sudo]` password mode, then drops privileges and re-execs itself as that user via `setpriv`. The unprivileged re-entry refreshes named volumes from the image before `exec`'ing the command: Docker copies the image's files into a named volume only while it is empty, so after a rebuild the volume would otherwise hide the new files. At build time the Dockerfile snapshots `~/.local` and each enabled plugin's `[install].refresh_volumes` as root into one tar each, `~/.image-sync/files/<dir>.tar`, with a stamp naming the build in `~/.image-sync/stamps/<dir>` and in the dir itself (`.cocoon-image-stamp`). On start, a volume whose stamp differs has its snapshot extracted into it as the user (`tar -xp`, keeping each file's mode) and then the new stamp, so the copy runs once per image build; files the user added stay, nothing is deleted, and a symlink in the volume is replaced rather than written through. Mounts below the volume (a bind mount, another volume, a `[home_files]` file), read from `/proc/self/mountinfo`, are left out of the copy, so it writes nothing into them and their volumes get no new files from the image; before dropping privileges, the root path gives the user the directories between such a mount and the volume, which Docker creates root-owned. Before taking the snapshot, the build gives the user every file and directory in these dirs that is not theirs (a root step in `[dockerfile].post_plugins` or a plugin that installs as root may leave some), so the user can replace it in the volume: what is created there as root belongs to the user, with the setuid and setgid bits and file capabilities dropped, and a hard-linked file is first replaced by a copy so no file outside the dir changes owner. One of these dirs that a `[[mounts]]` entry targets is left out of the snapshot and the copy: the bind replaces its volume, and the copy would overwrite the host's files. A failed copy prints a warning and the container still starts, leaving the stamp stale so the next start retries. The snapshot is root-owned and the UID/GID remap's chown skips it, so a remap does not copy it into the container's writable layer.

## Mount strategy

`[workspace] mount_root` controls which slice of the host filesystem is exposed to the container.

| Value | Host source | Container target | Use case |
|---|---|---|---|
| `"."` (default) | project root | `/home/$USER/<dir>/<service>` | Single-repo development |
| `".."` | parent of the project root | `/home/$USER/<dir>` | Fat workspace where sibling repos must be visible |
| `"../.."`, … | the ancestor N levels above the project root | `/home/$USER/<dir>` | Project nested several levels deep on the host, but a higher-level ancestor (and its siblings) must be visible |

Only `"."` or a pure `".."` chain is accepted; the generated bind mount always resolves to an ancestor of the project directory. Every parent mount maps the chosen ancestor flat onto `/home/$USER/<dir>` (only `"."` nests under `<service>`).

`<dir>` defaults to `workspace` and can be overridden via `[workspace] dir` (e.g. `dir = "work/myproject"`) when the in-container path needs to mirror a specific host layout — useful for tools like AWS SAM that key off absolute paths. Multi-segment values land verbatim under `/home/$USER/`.

`devcontainer.json::workspaceFolder` follows the same choice so VS Code lands in the right directory.

### Persistent state volumes

These named Docker volumes are mounted unconditionally so user-writable state survives container rebuilds:

| Volume | Container path | Holds |
|---|---|---|
| `local` | `/home/$USER/.local` | XDG runtime / state — shell history, language tooling caches, etc. |
| `cocoon` | `/home/$USER/.cocoon` | User shellrc additions: `.shellrc` (POSIX) and `.shellrc.fish`. |

The image seeds `~/.cocoon/.shellrc{,.fish}` with comment-only placeholders; on first `docker compose up` Docker copies them into the empty named volume and from then on the volume is the source of truth. `docker compose down -v` resets it. The host directory `~/.cocoon/` is unrelated — that path holds the cocoon CLI's plugin overlays and certificates, neither of which are bind-mounted into the container.

## Shell injection

`[container.shell] env` and `aliases` are written directly into the container's rc file (`~/.bashrc`, `~/.zshrc`, or `~/.cocoonrc.fish`) at image build time using a Dockerfile heredoc. Each rc file sits directly in the home, outside every volume, so a rebuild reaches it; fish does not read `~/.cocoonrc.fish` itself, so `/etc/fish/config.fish` sources it for every user but root, before `~/.config/fish/config.fish`. `bash` / `zsh` / `fish` syntax differences (`alias k='v'` vs `alias k 'v'`, `export K=V` vs `set -gx K V`) are handled automatically.

The same heredoc also appends a final line that sources the user's persistent shellrc from the `cocoon` named volume (see "Persistent state volumes" above), so per-user edits survive container rebuilds without the user having to wire it up:

```dockerfile
RUN <<COCOON_RC_BLOCK
cat >>"$HOME/.bashrc" <<'COCOON_RC'
# Auto-generated by cocoon from [container.shell].
export EDITOR=vim
export NPM_CONFIG_PREFIX="$HOME/.local"
alias gs='git status'

# Source persistent user shellrc from the cocoon named volume
[ -f "$HOME/.cocoon/.shellrc" ] && . "$HOME/.cocoon/.shellrc"
COCOON_RC
COCOON_RC_BLOCK
```

Env values are emitted with double-quote semantics (fully-safe values stay unquoted; anything else is wrapped in `"..."`, with `$` left intact) so references like `$HOME` / `$PATH` are expanded by the shell when the rc file is sourced. `$(cmd)` command substitution works on bash/zsh and on fish 3.4+; older fish needs the native `(cmd)` form. A literal `$` requires the value to contain `\$` — write that in TOML as a basic string `"\\$RAW"` or a literal string `'\$RAW'`. Alias bodies use single quotes because the shell re-parses them on invocation, so `$1` and `$HOME` inside an alias still resolve at call time.

Bash / zsh source `~/.cocoon/.shellrc`; fish sources `~/.cocoon/.shellrc.fish`. The bootstrap is unconditional (it always emits, even when `[container.shell]` is unset), so the user can always edit the persistent file without re-generating.

## i18n

`internal/i18n/i18n.go::Detect` reads, in priority order:

1. `COCOON_LANG`
2. `LC_ALL`
3. `LC_MESSAGES`
4. `LANG`

Any value starting with `ja` selects the Japanese catalog; everything else falls back to English. The detection runs once per `cocoon` invocation and switches both interactive prompts and the inline comments embedded in the generated config file.

## CI/CD

| Workflow | File | Triggers | Purpose |
|---|---|---|---|
| Go CI | [`.github/workflows/go-ci.yml`](../.github/workflows/go-ci.yml) | PR / push to `develop` / Mon 06:00 UTC / `workflow_dispatch` / called by Release | `golangci-lint` + `go vet` + `go test` (race, shuffle) + coverage gate (≥ 90%) + `govulncheck` + cross-compile |
| ShellCheck | [`.github/workflows/shellcheck.yml`](../.github/workflows/shellcheck.yml) | PR / `workflow_dispatch` | ShellCheck (severity `style`) over the repository's shell scripts, except `bin/` |
| shfmt | [`.github/workflows/shfmt.yml`](../.github/workflows/shfmt.yml) | PR / `workflow_dispatch` | `just shfmt-check`: the formatting of every `*.sh` file |
| E2E | [`.github/workflows/e2e.yml`](../.github/workflows/e2e.yml) | PR / `workflow_dispatch` | Real Docker round-trip with the `minimal` preset across every supported base image (`cocoon init` → `gen` → `docker buildx bake` → check that no setting is written twice into the rc files (`e2e/check-rc-duplicates.sh`) and that login shells keep the image's `PATH` (`e2e/check-login-path.sh`) → `docker compose up/exec`; teardown via `trap`) |
| Plugin E2E | [`.github/workflows/plugin-e2e.yml`](../.github/workflows/plugin-e2e.yml) | PR / Mon 06:00 UTC / `workflow_dispatch` | Builds catalog plugins, one plugin per image. Which plugins each trigger builds, and how: [Plugin E2E](#plugin-e2e) below |
| Lock Resolve | [`.github/workflows/lock-resolve.yml`](../.github/workflows/lock-resolve.yml) | PR that changes a catalog `plugin.toml` or the resolver and lock code (the `paths` in the workflow) / Mon 06:00 UTC / `workflow_dispatch` | Runs `cocoon lock` against the real upstreams for each plugin that declares `[version.source.latest]` or `[version.source.checksum]` (`e2e/lock-resolve.sh`) |
| install.sh E2E | [`.github/workflows/install-sh-e2e.yml`](../.github/workflows/install-sh-e2e.yml) | PR into `develop` or `main` that changes `install.sh` or this workflow / Mon 06:00 UTC / a release is published / `workflow_dispatch` | Runs `install.sh` against the real GitHub releases on Linux amd64, Linux arm64 and macOS arm64 |
| Release | [`.github/workflows/release.yml`](../.github/workflows/release.yml) | push to `main` that changes `VERSION` / `workflow_dispatch` | When no release exists for the version in `VERSION`: run Go CI, then tag, build per-platform binaries, publish `gh release` with `SHA256SUMS` |

The rulesets on `develop`, `main` and `epic/*` require every Go CI job, ShellCheck, shfmt, **E2E result** and **Plugin E2E result**; the workflows that report them (Go CI, ShellCheck, shfmt, E2E and Plugin E2E) therefore run on PRs into any base branch. Lock Resolve and install.sh E2E are not required: they reach real upstreams, so a red run is a signal to look into, not a merge blocker. On a PR, the workflows build the commit GitHub makes by merging the PR's head into its base branch, so they test what the merge would give. E2E result is a job at the end of the E2E workflow that fails unless every leg succeeded, so a PR (and its auto-merge) waits for the whole E2E matrix, usually a few minutes. If a leg fails for a reason the change did not cause (a registry or network outage), re-run the failed jobs (`gh run rerun <run-id> --failed`, or **Re-run failed jobs** on the run's page); E2E result runs again with them.

### Plugin E2E

**Which plugins it builds.** Its first job, `detect` (`e2e/plugin-e2e-detect.sh`), picks the plugins for the trigger:

- **PR**: the workflow runs on every PR. `detect` reads the files the PR changes (`git diff` from where the PR branch left its base branch to the PR's head) and picks every plugin that any of these rules selects:
  1. A catalog plugin whose `internal/plugin/catalog/<id>/` files changed (a deleted plugin is not built).
  2. When the `cocoon_rc_add` definition (`internal/generate/dockerfile/rcadd.sh` or `scripts.go`) changed, every catalog plugin whose scripts call `cocoon_rc_add`.
  3. When a generator file that writes the plugins' install steps changed (a non-test `.go` file directly under `internal/generate/dockerfile/`, or a file listed in `e2e/plugin-e2e-generator-files.txt`), the plugins listed in `generator_reps` in `e2e/plugin-e2e-detect.sh`, chosen so that between them they take the main kinds of install step.
- **Mon 06:00 UTC**: every catalog plugin on `main`, the default branch.
- **`workflow_dispatch`**: the `plugin` input names one catalog plugin to build; left empty, every catalog plugin. A name that is not a catalog plugin id fails `detect`.

Plugins listed in `e2e/plugin-e2e-exclude.txt` (installs too heavy for CI) are then dropped, on every trigger except a `workflow_dispatch` that names the plugin. On a PR, if no plugin is left (the rules picked none, or only excluded ones) but a harness file changed, `detect` builds `helm` alone, so that the change is still built once. The harness files are the ones every plugin build runs through: the build and check scripts and the lists in `e2e/` that the builds read, `e2e/plugin-e2e-detect.sh` itself, the workflow and the `cocoon_rc_add` definition; `e2e/plugin-e2e-detect.sh` lists them. If no plugin is left otherwise, nothing is built and Plugin E2E result passes.

**How each plugin is built.** A selected plugin builds on debian 12 in an image of its own (`single` preset: the base plus that one plugin), in one job per architecture. Each job builds the image several times:

| Architecture | Builds |
|---|---|
| `amd64` | pinned, bash · latest, bash, install scripts inline · latest, zsh, without the default apt packages · latest, fish |
| `arm64` | pinned, bash · latest, bash, without the default apt packages |

- **pinned** installs the version listed in `pin_entries` in `e2e/docker-roundtrip.sh` (a plugin not listed there gets its latest); **latest** installs the newest upstream release, so it catches an upstream change (a moved URL, a removed checksum file) before users do.
- **without the default apt packages** drops the `[apt]` table `cocoon init` writes, so the image has only cocoon's base packages, the login shell and the plugin's own `[apt].packages`: a package the plugin needs but does not list fails the build or a check.
- **install scripts inline** sets `[workspace] plugin_scripts = "inline"`, so the Dockerfile holds the install scripts in `COPY` heredocs; the other builds take them from `.devcontainer/plugins/`.
- Plugins listed in `e2e/arm64-exclude.txt` build on `amd64` only. Plugins listed in `e2e/arm64-pin-only.txt` build only the pinned version on `arm64`.

There is no `docker compose` round-trip: each image is loaded, the checks `e2e/docker-roundtrip.sh` runs (the `e2e/check-*.sh` scripts, such as no setting written twice into the login shell's rc files and login shells keeping the image's `PATH`) run in throwaway containers started from it, and the image is then removed. The `amd64` job also runs the Trivy misconfig and secret scans (`just trivy-static`) over the `.devcontainer/` it generated.

Plugin E2E result fails unless every build that `detect` selected succeeded. The latest builds follow upstream releases, so a failure there can come from an upstream change rather than the PR: re-run the failed jobs if it was transient, otherwise fix that plugin in its own PR first and merge `develop` into this one.

The release workflow is **VERSION-bump driven**: bumping the `VERSION` file in a PR to `main` triggers tag creation and binary publication.
