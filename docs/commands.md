# Commands

> [!WARNING]
> cocoon is in v0.x (alpha). By using it, please understand and accept that the CLI flags and subcommands may change before 1.0, and that breaking changes can land in any release. See the [CHANGELOG](../CHANGELOG.md) and the README's "Project status" section.

Reference for every command exposed by the `cocoon` binary.

## Quick reference

| Command | Purpose |
|---|---|
| `cocoon init` | Generate `cocoon.toml` interactively |
| `cocoon gen` | Generate `.devcontainer/` artifacts |
| `cocoon gen workspace` | Generate `<name>.code-workspace` at the project root |
| `cocoon lock` | Resolve plugin versions and write `cocoon.lock` for reproducible builds |
| `cocoon plugin list` | List every available plugin (embedded + overlays) |
| `cocoon plugin show <id>` | Print the resolved manifest for one plugin |
| `cocoon plugin pin <id> <ref>` | Emit a `[plugins].enable` array element pinning the version (stdout, or in-place with `--write`) |
| `cocoon plugin scaffold <id>` | Create a new `<id>/` directory from a template |
| `cocoon self-update` | Replace this binary with the latest GitHub release |
| `cocoon version` | Print binary version |
| `cocoon help [command]` | Print help (Cobra builtin) |
| `cocoon completion {bash,zsh,fish,powershell}` | Generate shell completion scripts (Cobra builtin) |

---

## `cocoon init`

Generate `cocoon.toml` in the current directory. An existing config file of the project (`cocoon.toml` here or in `.cocoon/`) is refused unless `--force`, which rewrites that file in place; with config files both here and in `.cocoon/`, init stops. Run in a directory named `.cocoon`, the project root is its parent, and files init writes besides the config (the image path fix's skel file, `.devcontainer/.env.local`) go under the project root.

A flag that sets an answer skips the prompt for it, and `--yes` skips them all. A bool flag says no with `=false` (`--devcontainer=false`); with a space, `false` is an extra argument and `cocoon init` stops. Without `--yes`, `--sudo password` still asks for the password. With a question left to ask and no terminal to read the answer from (in CI, or with `TERM=dumb` and an input that is not a terminal), `cocoon init` asks nothing and stops with exit code 2: pass `--yes` with `--service-name` and `--username`.

### Flags

| Flag | Type | Description |
|---|---|---|
| `--yes` | bool | Skip prompts. `--service-name` and `--username` become required. |
| `--service-name <name>` | string | Compose service name (required with `--yes`). |
| `--username <name>` | string | In-container user (required with `--yes`). |
| `--image <id>` | string | Base image (DockerHub canonical name): `debian` \| `ubuntu` \| `amazonlinux` \| `node` \| `python` \| `golang` \| `rust`. Defaults to `debian` when omitted. For `amazonlinux`, see [Amazon Linux 2023](configuration.md#amazon-linux-2023). |
| `--image-version <ver>` | string | Base image tag. Any well-formed Docker tag is accepted (first character alnum or `_`; `.` / `-` allowed in trailing positions; no slash, no colon), except that `amazonlinux` takes only `2023` or a dated tag of it (`2023.` followed by digits and dots); existence in the upstream registry is left to `docker pull`. Requires `--image` to be set. When omitted, defaults to the image's first suggested tag (`debian` → `12`). |
| `--image-path-fix` | bool | Turn on the [PATH auto-injection](configuration.md#language-image-path-auto-injection) of a language image; `--image-path-fix=false` turns it off. Needs `--image` set to `node`, `python`, `golang` or `rust`, for which it is on by default; `cocoon init` stops otherwise. |
| `--shell <id>` | string | Container login shell: `bash` \| `zsh`. |
| `--mount-root <path>` | string | Mount range: `"."` (the project root, default), `".."` (parent), or more `..` joined with `/` (`"../.."`). |
| `--dir <path>` | string | In-container workdir parent under `/home/<user>/` (default `"workspace"`). Takes the values of [`[workspace].dir`](configuration.md#workspace), such as `"work/myproject"`. |
| `--devcontainer` | bool | Write `.devcontainer/devcontainer.json` (on by default); `--devcontainer=false` skips it. |
| `--certificates` | bool | Write `[certificates] enable = true` (host TLS auto-bake from `~/.cocoon/certs/`); `--certificates=false` omits the section (the default). |
| `--sudo <mode>` | string | In-container sudo policy: `nopasswd` (default, passwordless), `password` (requires `SUDO_PASSWORD` from `.devcontainer/.env.local`, set each time the container starts), or `none` (`no_new_privileges = true`, disables sudo). Interactive `password` prompts for the password and writes `.env.local` (0600). |
| `--package-categories <ids>` | string | Comma-separated package category IDs. The packages go to `[apt]`, or to [`[dnf]`](configuration.md#dnf) with `--image amazonlinux`. |
| `--plugins <ids>` | string | Comma-separated plugin IDs to enable. |
| `--plugin-versions <id>=<ref>,...` | string | Comma-separated `<id>=<ref>` pins for `version_capable` plugins. Each `<id>` must also appear in `--plugins`, must be `version_capable`, and may not repeat. The version is written inline in the generated config file's `[plugins].enable` array (e.g. `--plugin-versions go=1.23.4` → the element `"go=1.23.4"`); `<id>=latest` leaves the plugin unpinned (the element `"go"`); no checksums. |
| `--plugin-methods <id>=<method>,...` | string | Comma-separated `<id>=<method>` choices of install method, written to `[plugins.methods]`. Each `<id>` must also appear in `--plugins`, and `<method>` must be one the plugin declares under `[install.methods]` that works on the image: `apt` does not on `amazonlinux`, nor `dnf` on the others. |
| `--alias-bundles <ids>` | string | Comma-separated shell-alias bundle IDs (e.g. `git,ls`). |
| `--ports <values>` | string | Comma-separated docker-compose short-form port mappings (e.g. `3000:3000,5432:5432`). Accepts every form documented for `[ports].forward`: container-only `3000`, ranges `3000-3005:3000-3005`, IPv4/IPv6 binds `127.0.0.1:8001:8001` / `[::1]:80:80`, and protocols `6060:6060/udp`. Empty / omitted = no active `[ports]` block (the commented-out template stays so the section is discoverable). |
| `--force` | bool | Overwrite the existing config file in place (`cocoon.toml` or `.cocoon/cocoon.toml`), and a skel file the image path fix writes (`.cocoon/skel/npmrc`). |

### Interactive flow

When run without `--yes`, prompts are shown one screen at a time:

1. service name
2. username
3. base image
4. image version (filtered by the chosen image)
5. login shell
6. alias bundles (multi-select)
7. mount range
8. devcontainer y/n
9. certificates y/n (opt in to host TLS auto-bake from `~/.cocoon/certs/`; default no)
10. sudo policy: `nopasswd` (default, passwordless), `password`, or `none` (`no_new_privileges = true`); choosing `password` also asks for the password
11. port forwards (comma-separated docker-compose short forms; blank to skip — the commented-out `[ports]` template stays for later opt-in)
12. package categories (multi-select)
13. plugins (multi-select)

On a small terminal a prompt may not fit: in a short one a prompt can show no options, in a narrow one the cursor of a long list such as the plugins can leave the screen, and in a very small one the title line can be hidden. Make the terminal wider or taller, or skip that prompt by passing its flag (`--sudo`, `--alias-bundles`, `--package-categories`, `--plugins`).

### Examples

```bash
# Fully interactive
cocoon init

# Non-interactive
cocoon init --yes \
    --service-name myapp --username dev \
    --image debian --image-version 12 \
    --shell bash --mount-root . --devcontainer \
    --package-categories text-editors,vcs,utilities,compression,build \
    --plugins go,uv,github-cli \
    --alias-bundles git,ls \
    --ports 3000:3000,5432:5432
```

---

## `cocoon gen`

Read the config file, resolve the layered plugin catalog (project ∪ user ∪ embedded), and write `.devcontainer/`. Plugin install scripts go into `.devcontainer/plugins/<id>/`, which the generated Dockerfile mounts, so the build needs no external context beyond the project tree. Generation is fully offline: when a [`cocoon.lock`](#cocoon-lock) is present, each locked plugin's resolved version and per-arch checksums are baked into the Dockerfile (`PIN` / `CHECKSUM_*`) so the build is reproducible. The lock must match the config file — the same check as [`cocoon lock --check`](#cocoon-lock): when it does not (a pin, an enabled plugin, a `[plugins.options]` value or where a plugin fetches its checksums changed since the last `cocoon lock`), `cocoon gen` stops with the same message and exit code 3 and writes nothing. A malformed lock stops it too, with exit code 1. Re-run `cocoon lock`, then `cocoon gen`. Without a lock file, `cocoon gen` runs as before.

With [`plugin_scripts = "inline"`](configuration.md#workspace) in `[workspace]`, the scripts go into the Dockerfile instead, there is no `plugins/`, and the notes below on `plugins/` do not apply, except that `cocoon gen` deletes the scripts it wrote there before. A script with the line `COCOON_PLUGIN_EOF` then stops `cocoon gen`.

When you commit `.devcontainer/`, commit `.devcontainer/plugins/` too: the Dockerfile does not build without it. A `.dockerignore` at the project root must not leave it out either, or the build stops with `"/.devcontainer/plugins": not found`. If yours leaves out everything (`*`) or every `plugins` directory (`**/plugins`), add these lines after that, or set `plugin_scripts = "inline"` if you cannot change the file:

```text
!.devcontainer/docker-entrypoint.sh
!.devcontainer/plugins
```

`cocoon gen` deletes the scripts in `.devcontainer/plugins/` that the config no longer uses, and only files it wrote itself, which have the comment `# Auto-generated by cocoon — do not edit directly.` as their first or second line. It stops, writing nothing, when `plugins/` or the `<id>/` of an enabled plugin is a symbolic link or a file.

### Flags

| Flag | Type | Description |
|---|---|---|
| `--config <path>` | string | Path to the config file (default: discovered from cwd). It must be a regular file your user can read: anything else, a pipe or a process substitution (`<(…)`) too, is a usage error (exit code 2). |
| `--output <dir>` | string | Project root to write artifacts under (default: the project root — the config file's directory, or its parent when that is `.cocoon`). It is also the build context, so a [`[[container.skel]]`](configuration.md#containerskel) `source` is read from there: put it there. |
| `--check` | bool | Write nothing: compare `.devcontainer/` with what `cocoon gen` writes, and exit 3 when they differ. See [Checking `.devcontainer/` in CI](#checking-devcontainer-in-ci). |
| `--locked` | bool | For reproducible CI, also fail when `cocoon.lock` is missing (unless no plugin can be locked) and when an enabled plugin without a pinned version has no `cocoon.lock` entry (a [sourceless plugin](#sourceless-plugins)). Without it, gen runs without a lock and such plugins warn and fall back to resolving the latest version at build time. |

### Examples

```bash
# From the project root
cocoon gen

# Specify a config file elsewhere
cocoon gen --config ./infra/cocoon.toml --output ./infra
```

### Checking `.devcontainer/` in CI

`cocoon gen --check` runs the same steps as `cocoon gen` and compares the result with the files under `.devcontainer/` instead of writing them. It writes nothing under `.devcontainer/`, and does not create `~/.cocoon/certs/` or the `[home_files]` files, nor look at them: something in their way (a directory where a `[home_files]` file goes, a file at `~/.cocoon/certs`) stops `cocoon gen`, not `--check`. When the files match, it prints one line and exits 0. When they differ, it lists each file and exits 3: run `cocoon gen` and commit the result. `cocoon gen` can then still stop on what `--check` does not look at, as above.

```text
cocoon: .devcontainer differs from what `cocoon gen` writes; run `cocoon gen` and commit the result:
  .devcontainer/Dockerfile (changed)
  .devcontainer/manage.sh (missing)
```

A file is listed when `cocoon gen` would change it:

- Its content differs (`changed`), it is not there (`missing`), or a symbolic link or another file that is not a regular one (not a directory) is where `cocoon gen` writes a file (`not a regular file`).
- Its owner execute permission differs (`execute permission differs`). Other permission bits are not compared: git records only whether a file is executable.
- It is a script in `.devcontainer/plugins/` that `cocoon gen` deletes (`cocoon gen deletes it`), or a `docker-compose.build.yml` it wrote for a [`shared_image`](configuration.md#sharing-one-image-in-a-team) that is no longer set.
- With `[container.sudo] mode = "password"`, `.devcontainer/.gitignore` is missing or lacks the `.env.local` line.

Files `cocoon gen` does not write, such as `.devcontainer/.env.local` or files of your own, are not compared. A `cocoon.lock` that does not match the config file stops `--check` as it stops `cocoon gen` (exit code 3), and so does `--locked`. A file it cannot read, or a `plugins/` that is a symbolic link or a file, stops it with exit code 1. So does a directory where `cocoon gen` writes a file, which `cocoon gen` cannot replace either: remove the directory, then run `cocoon gen`.

The result depends on the config file, `cocoon.lock`, the plugins and the cocoon version, and on these things of the machine:

- `.devcontainer/.env` sets `COMPOSE_PROJECT_NAME` from the name of the project directory. Check the repository out in a directory with the same name as where you ran `cocoon gen` (GitHub Actions uses the repository's name).
- A plugin overridden in `~/.cocoon/plugins/<id>/` gives other files on that machine.

In CI, use the cocoon version the files were generated with: another version may write them differently. A plugin without a pinned version and without a `cocoon.lock` entry does not change the result when a new version comes out, as the build resolves it.

```bash
cocoon gen --check --locked
```

### TLS certificates

The generated `Dockerfile` / `docker-compose.yml` / `devcontainer.json` carry cert auto-bake wiring **only when the workspace opts in** via `[certificates] enable = true` (or `cocoon init --certificates`). Cert-free workspaces commit cert-free artifacts (no `additional_contexts`, no `RUN --mount=type=bind`, no `initializeCommand`). When opted in, the trust store ingests any `~/.cocoon/certs/*.crt` and `*.cer` files at build time. See [`[certificates]` in `configuration.md`](configuration.md#certificates) for the full setup and team workflow.

### `cocoon gen workspace`

Generate a VS Code `.code-workspace` file from the `[code_workspace]` section of the config file. By default the file is written in the project root (**not** under `.devcontainer/`), so VS Code can open it with `code <name>.code-workspace` and treat it as the project's entry point. Pass `--output <dir>` to redirect the file elsewhere — folder paths are always relativized against the directory the file is actually written to, so VS Code resolves them correctly from that location. Paths in `folders[]` are `~`-expanded as well, which is what lets entries like `"~/.claude"` resolve to a path VS Code can traverse upward.

`cocoon gen` itself does **not** emit this file — the subcommand is opt-in.

#### Flags

| Flag | Type | Description |
|---|---|---|
| `--config <path>` | string | Path to the config file (default: discovered from cwd), as for [`cocoon gen`](#cocoon-gen). |
| `--output <dir>` | string | Project root to write the `.code-workspace` under (default: the project root). |
| `--name <basename>` | string | Output file basename without `.code-workspace` (default: `[code_workspace].name` or project directory basename). Validated as a single path segment. |
| `--folder <path>[=<name>]` | repeatable | Append a folder after `[code_workspace].folders`. Supports `~` expansion. Pass `=<name>` to override the auto-derived display name. |

#### Examples

```bash
# Use [code_workspace] from the config file as-is
cocoon gen workspace

# Add ad-hoc folders without editing the config file
cocoon gen workspace --folder ~/.config/nvim --folder ../sibling-repo=Sibling

# Override the file name
cocoon gen workspace --name my-stack
```

See [`[code_workspace]` in `configuration.md`](configuration.md#code_workspace) for the TOML schema and path-resolution rules.

---

## `cocoon lock`

Resolve every enabled `version_capable` plugin's `[plugins].enable` version pin to a concrete version (plus per-arch SHA256 checksums) over the network, and write `cocoon.lock` next to the config file. `cocoon gen` then consumes `cocoon.lock` offline so the generated `.devcontainer/` is reproducible — same plugin versions, same checksums, no network call at generation time.

- A plugin without a pinned version is frozen to the newest release. A pinned version (`"<id>=x.y.z"`) keeps its version and gains recorded per-arch checksums.
- With [`[lockfile].min_release_age_days`](configuration.md#min_release_age_days), a plugin without a pinned version is frozen to the newest release published at least that many days ago.
- Re-run `cocoon lock` after every change it records, then `cocoon gen`: a version pin (by hand or with [`cocoon plugin pin --write`](#cocoon-plugin-pin-id-ref)), a plugin added to or removed from `[plugins].enable`, a `[plugins.options]` value, or where a plugin fetches its checksums (`[version.source.checksum]` or `[version.source.arch]` in its `plugin.toml`, including a new cocoon whose built-in plugin changed them). Until then `cocoon gen` stops, because the lock no longer matches. Removing a plugin or changing only `[plugins.options]` needs no network (the recorded versions are reused); a new version or a newly added plugin is resolved over the network, and a changed checksum source is fetched again at the locked version.
- A plugin overridden in `~/.cocoon/plugins/<id>/` (the user layer) is not committed, yet it decides whether that plugin can be locked, which checksums it needs and where they are fetched from, so a committed lock can go stale on machines without the override. When a drift involves such a plugin, `cocoon gen`, `cocoon lock --check` and `cocoon lock` name it; to share one lock, move the override to the project layer (`.cocoon/plugins/<id>/`), which is committed.
- The lock file is named `cocoon.lock` by default; set [`[lockfile].name`](configuration.md#lockfile) in the config file to use a different basename (both `cocoon lock` and `cocoon gen` honor it).
- `cocoon lock` downloads no plugin file unless you pass `--download`. When the upstream publishes no SHA-256 for a version (GitHub has none for files uploaded before June 2025), the version is still locked, `cocoon lock` warns that it stays unverified, and the build downloads it without verification. `cocoon lock --download` downloads such files once, computes their SHA-256 and records it. Nothing confirms that first download; the recorded value makes every later build get the same file.
- Checksums of plugins released on GitHub come from the GitHub API, which allows 60 requests per hour without a token. Set `GITHUB_TOKEN` to raise the limit. An invalid or expired token stops `cocoon lock`, also where it would work without one.
- A new pin of a plugin whose latest version is a GitHub release, and which has no checksum to record (such as `mise` and `uv`), is checked with one request to the GitHub API: when the version has no release, `cocoon lock` stops. When GitHub cannot be asked (no connection, the request limit, an invalid token), the pin is locked all the same, and one warning names the versions that were not confirmed.
- Re-running is idempotent: already-locked entries are reused with **no network call** unless `--upgrade` is passed or the entry needs its checksums again (a newly declared architecture or a changed checksum source, fetched at the locked version, or `--download` with a checksum still missing). A computed checksum is kept as long as the version and the checksum source stay the same. `--upgrade` re-resolves the plugins without a pinned version to the current newest release (with `min_release_age_days`, as above); pinned versions never change. `--upgrade <id>...` re-resolves only the plugins named; every other plugin is handled as by `cocoon lock` without `--upgrade`. A named plugin that is pinned, or that `cocoon.lock` does not record, is left as it is with a warning. An id that is not in `[plugins].enable` is a usage error (exit code 2), and nothing is written.

### `cocoon.lock`

A generated, committed TOML file — machine-owned, so do **not** hand-edit it; re-run `cocoon lock` instead. It carries a top-level `lock_version` (lock-format version) and `inputs_hash` (a digest of the enabled plugins and their constraints, used by `cocoon gen` and `cocoon lock --check` to detect drift from the config file), then one `[[plugins]]` entry per resolved plugin:

| Field | Meaning |
|---|---|
| `id` | Plugin id. |
| `requested` | How the entry was locked: `"latest"` for an element without a version, `"=x.y.z"` for a pinned one. |
| `version` | The concrete resolved version. |
| `checksum_amd64` / `checksum_arm64` | Per-arch SHA256 of the downloaded artifact. Omitted for plugins without a checksum to record (e.g. `verify = "pgp"` or `| bash` installers), for an architecture in `checksum_unavailable` or with a hand-written checksum in `[plugins.options]`, and for an architecture the plugin leaves out of `[metadata].arches`. |
| `checksum_computed` | The architectures whose checksum `cocoon lock --download` computed from the downloaded file, not one the upstream publishes. |
| `checksum_unavailable` | The architectures the upstream publishes no checksum for. The build downloads them without verification until `cocoon lock --download` records one. |
| `checksum_source_hash` | A digest of where the checksums were fetched from (the plugin's `[version.source.checksum]` and `[version.source.arch]`, plus the repository and tag prefix for `github-asset`). When the plugin now declares another source, the entry is stale. Omitted when the plugin fetches no checksum. |
| `extra` | Frozen subcomponent selectors, when the plugin has them (e.g. android-sdk's `api_level`). |

### Flags

| Flag | Type | Description |
|---|---|---|
| `--config <path>` | string | Path to the config file (default: discovered from cwd), as for [`cocoon gen`](#cocoon-gen). |
| `--check` | bool | Verify `cocoon.lock` matches the config file **without resolving** (no network). Exits 3 on drift — a missing lock, a changed `inputs_hash`, any enabled plugin whose recorded `requested` or `[plugins.options]` values no longer match, an entry for a plugin the config file no longer locks, an entry without the checksum of an architecture the plugin declares in `[metadata].arches` (for a plugin whose checksums `cocoon lock` can fetch, unless the entry lists the architecture in `checksum_unavailable`), or an entry whose checksums were fetched from another source than the plugin declares now (`checksum_source_hash`). Plain `cocoon lock` fetches such checksums again at the locked version. For CI. Cannot be combined with `--download`. |
| `--download` | bool | Download the files whose upstream publishes no SHA-256, compute it and record it. Only checksums still missing are computed, at the locked version; combine with `--upgrade` to move to the newest release first. It applies to every plugin, also when `--upgrade` names some. |
| `--upgrade [<id>...]` | bool | Re-resolve the plugins without a pinned version, or only those named by the ids, to the current newest release, or, with [`min_release_age_days`](configuration.md#min_release_age_days), the newest one that is old enough. Pinned versions are untouched. Ids cannot be combined with `--check`. |

### Sourceless plugins

A few plugins have no "latest" that cocoon can resolve to a reproducible version. The upstreams of **`aws-cli`** (unversioned download alias) and **`zig`** (only `master`, a rolling dev build) expose no machine-readable "latest". Without a version in the element, `cocoon lock` cannot lock them, so it **skips** them (no lock entry is written) and leaves them to `cocoon gen`, which installs the latest at build time. That build is **not reproducible**: `cocoon gen` warns and `cocoon gen --locked` fails. Pin an exact version inline in the `[plugins].enable` array (e.g. `"aws-cli=2.34.48"`) to make them reproducible — `cocoon lock` then records the pin.

For `zig`, write `"zig"` to get the `master` dev build. `"zig=master"` stops `cocoon lock`: that build and its checksum change daily. Zig 0.5.0 and older stop it too, as they have no arm64 build: use 0.6.0 or newer, or write `checksum_amd64` and `checksum_arm64` in `[plugins.options]`.

### Locking without the upstream

A plugin that is already in `cocoon.lock` is not asked for again, so plain `cocoon lock`, `cocoon gen` and a build with the lock work when its upstream cannot be reached. To get a first lock on a machine that cannot reach it, run `cocoon lock` on one that can, and share `cocoon.lock`. Or write the version in `[plugins].enable` and its checksum in `[plugins.options]`; `cocoon lock` then asks nothing for that plugin. For one with no checksum to record, the version is enough. If its latest version is a GitHub release, `cocoon lock` still tries to confirm that the version exists, and when it cannot ask, locks it with a warning. For a plugin this works for, the error that stops it names what to write:

```toml
[plugins]
enable = ["android-studio=<version>-<codename>"]

[plugins.options]
android-studio = { checksum_amd64 = "<64-hex>" }
```

A plugin that installs on both architectures needs `checksum_arm64` too. Where a checksum is not accepted is in [`[plugins.options]`](configuration.md#pluginsoptions).

### Examples

```console
$ cocoon lock
Locked go 1.23.4
Locked uv 0.5.11
Wrote /home/alice/proj/cocoon.lock (2 plugin(s))
```

Resulting `cocoon.lock` (excerpt):

```toml
# cocoon.lock — generated by `cocoon lock`; do not edit by hand.
# Records resolved plugin versions + per-arch checksums for reproducible builds.

lock_version = 2
inputs_hash = '…'

[[plugins]]
id = 'go'
requested = 'latest'
version = '1.23.4'
checksum_amd64 = '…'
checksum_arm64 = '…'
checksum_source_hash = '…'

[[plugins]]
id = 'uv'
requested = 'latest'
version = '0.5.11'
```

```bash
# Refresh the plugins without a pinned version to the newest releases
cocoon lock --upgrade

# Refresh only these two
cocoon lock --upgrade go uv

# CI gate: fail if the committed lock no longer matches the config file
cocoon lock --check
```

---

## `cocoon plugin`

Inspect and author cocoon plugins. Plugins live in three layers, resolved with priority **project > user > embedded**:

| Layer | Path | Source |
|---|---|---|
| project | `<workspace>/.cocoon/plugins/<id>/` | overlay scaffolded in place or copied from another overlay |
| user | `~/.cocoon/plugins/<id>/` | overlay scaffolded or copied from another overlay |
| embedded | `internal/plugin/catalog/<id>/` (in the cocoon source repo, compiled into the binary via `go:embed`) | shipped with cocoon; **not on disk** for single-binary installs |

To enable an embedded plugin, just add its id to `[plugins].enable` in the config file. To customise an embedded plugin, the supported workflow is `cocoon plugin scaffold <new-id>` and adapting logic. If you have a clone of the cocoon repo (or an unpacked source tarball), `cp -r internal/plugin/catalog/<id> ~/.cocoon/plugins/<id>/` works as a shortcut; on a single-binary install the embedded source is not present on disk.

Overlays are read at `gen` time only; placing files in `~/.cocoon/plugins/<id>/` does not enable a plugin on its own — `[plugins].enable` is the activation list.

> Authoring a plugin? See [`docs/plugins.md`](plugins.md) for the full `plugin.toml` schema, the `install.<method>.sh` / `install_user.sh` rules, and the version-pin contract.

### `cocoon plugin list`

**Purpose:** show every plugin id reachable through the layered view, with the source layer that wins for each id.

**Example (excerpt):**

```console
$ cocoon plugin list
ID           SOURCE    DESCRIPTION                                             URL
claude-code  embedded  Claude Code — AI-powered coding assistant by Anthropic  https://github.com/anthropics/claude-code
go           embedded  Go programming language                                 https://github.com/golang/go
my-internal  user      internal CLI                                            https://git.example.com/team/internal-cli
```

**Flags:**

| Flag | Description |
|---|---|
| `--source <embedded\|user\|project>` | Filter to plugins resolved from a single layer (single value only). |

**Gotchas:** when the same id exists in multiple layers, only the highest-priority layer is shown. Delete the overlay directory directly (e.g. `rm -rf ~/.cocoon/plugins/<id>`) to reveal the next layer.

### `cocoon plugin show <id>`

**Purpose:** print the resolved `plugin.toml` (parsed and re-rendered into a stable diff-friendly form) plus the source layer that owns it.

**Example:**

```console
$ cocoon plugin show go
id:           go
source:       embedded
name:         Go
description:  Go programming language
url:          https://github.com/golang/go
requires_root: true
version_capable: true
verify:       checksum
apt_packages: build-essential
dnf_packages: gcc, gcc-c++, make
path:         /usr/local/go/bin, /home/${USERNAME}/go/bin
volumes:      /home/${USERNAME}/go
env:
  GOPATH=/home/${USERNAME}/go
```

**Gotchas:** errors with `plugin "<id>" not found in any layer` if the id is unknown. A plugin that takes settings in [`[plugins.options]`](configuration.md#pluginsoptions) also gets an `options:` block with their defaults. `apt_packages`, `dnf_packages`, `env` and `options` are sorted alphabetically for stable diffs — the order does not match `plugin.toml` source order.

### `cocoon plugin pin <id> <ref>`

**Purpose:** pin a version for a `version_capable` plugin in the config file's `[plugins].enable` array. The pin is emitted as an array element — `"<id>=<ref>"` — that the plugin's install script reads via `$PIN`. A bare `<ref>` (e.g. `1.23.4`) is written with the version spelled bare (`"go=1.23.4"`); passing `latest` drops the pin and writes `"go"`; `*`, a leading `=` or a range (`>=`, `^`, …) is rejected with a usage error.

**Example (default — stdout, manual paste):**

```console
$ cocoon plugin pin go 1.23.4
# Add (or update) this entry in the [plugins].enable array in your config file:

"go=1.23.4"
```

**Example (`--write` — in-place mutation):**

```console
$ cocoon plugin pin go 1.23.4 --write
Updated /home/alice/proj/cocoon.toml: [plugins].enable "go=1.23.4"
```

If the project has a `cocoon.lock`, run `cocoon lock` next: `cocoon gen` stops until the lock records the new pin.

`--write` upserts the `<id>` element in the `[plugins].enable` array — replacing the existing `"<id>"` / `"<id>=..."` element if the id is already enabled, or appending a new one — and changes nothing else: the array's other elements, comments and layout, and the rest of the file, stay as they were. With `--method`, it replaces or adds the `<id>` key under `[plugins.methods]` the same way. The result is read back as TOML before it is written.

**Flags:**

| Flag | Description |
|---|---|
| `--method <name>` | Install method to validate the ref against (when the plugin declares more than one). |
| `--write` | Upsert the pin element in the config file's `[plugins].enable` array (auto-discovered from cwd). |

**Gotchas:**

- A pin only makes sense for plugins whose `[version].version_capable = true`. For any other plugin, such an element stops `cocoon gen` and `cocoon lock`.
- Checksums are not pinned here. They are recorded in `cocoon.lock` by `cocoon lock`; until then the install script's fallback verifies each download against the checksum the upstream publishes with the release.
- `--write` requires a discoverable config file from cwd. Without `--write`, the command needs no config file: it reads the plugin layers to check the id, and also the project's (`.cocoon/plugins`) when it finds a config file. It looks for one as the other commands do, so a wrong config place on the way (see [Discovery order](configuration.md#discovery-order)) stops it, also outside a project.
- `--write` reads the config file as `cocoon gen` does. When gen cannot read it (not valid TOML, unknown tables or keys, or values of the wrong type), `--write` stops with gen's error and leaves the file unchanged. Values only gen's later checks refuse (an empty `username`, a version range in `enable`) do not stop `--write`.
- `--write` edits `[plugins]` and `[plugins.methods]` only when each is written as a table header (`[plugins]` with `enable = [ … ]` under it, `[plugins.methods]` with one `<id> = "<method>"` per line). When the file writes them another way (an inline table, or dotted keys such as `plugins.enable = …`) or lists an id twice in `enable`, `--write` stops with exit code 1, names the key, the line and the form to write instead, and leaves the file unchanged.
- When the config file is a symlink, `--write` rewrites the file it leads to and keeps the symlink. If that file's directory is not writable, it stops and changes nothing.

### `cocoon plugin scaffold <id>`

**Purpose:** create a new `<id>/` directory containing a `plugin.toml` and an `install.<category>.sh` skeleton from a template named after a catalog method-name category (`installer`, `binary`, `apt`, `dnf` or `archive`; see [Method name categories](plugins.md#method-name-categories)). Use it to bootstrap a new project- or user-scope plugin without copying boilerplate by hand.

**Example:**

```console
$ cd ~/projects/myapp
$ cocoon plugin scaffold gh-cli \
    --template installer --version-capable \
    --name "GitHub CLI" --description "GitHub CLI" \
    --url "https://cli.github.com" \
    --non-interactive
OK: scaffolded /home/alice/projects/myapp/.cocoon/plugins/gh-cli (2 files)
```

**Templates:**

| Template | Use when | Boilerplate |
|---|---|---|
| `installer` | upstream ships `curl ... \| bash` (uv, proto, mise) | `$PIN` env-var-driven version; no checksum verification |
| `binary` | upstream ships a single binary you drop on PATH (helm, kubectl, terraform) | `$PIN` + `$CHECKSUM_AMD64` / `$CHECKSUM_ARM64` + `uname -m` switch |
| `apt` | apt repository or `.deb` package (docker-cli, github-cli, google-chrome) | apt keyring + sources.list scaffold; no `$PIN` plumbing |
| `dnf` | rpm repository or `.rpm` package, for images that use dnf (the same plugins) | `/etc/yum.repos.d` scaffold with the signature check on; no `$PIN` plumbing |
| `archive` | upstream ships multi-file tar/zip extracted to a tree (go, node, zig) | `$PIN` + `$CHECKSUM_AMD64` / `$CHECKSUM_ARM64` + `tar --strip-components=1` |

**Flags:**

| Flag | Description |
|---|---|
| `--plugins-dir <path>` | Output directory. Default: `<workspace>/.cocoon/plugins` (auto-discovered from the config file). |
| `--name <name>` | Display name (e.g. `"GitHub CLI"`). |
| `--description <text>` | Short description. Do not embed the upstream URL — pass it via `--url`. |
| `--url <url>` | Upstream project URL (`https://...`, no whitespace). Required under `--non-interactive`. |
| `--requires-root` | The install script runs as root. |
| `--version-capable` | Generate `$PIN` / `$CHECKSUM_*` boilerplate. |
| `--template <kind>` | `installer` \| `binary` \| `apt` \| `dnf` \| `archive`. |
| `--with-install-user` | Also generate `install_user.sh` (runs as the unprivileged user after `install.<category>.sh`). |
| `--non-interactive` | Skip prompts; require all fields above. With a question left to ask and no terminal to read the answer from, scaffold stops (exit code 2) unless this is given. |
| `--force` | When `<plugins-dir>/<id>/` already exists, write the scaffold's files over the ones of the same name. Other files in the directory stay, including the install script of another template. A file at `<plugins-dir>/<id>` stops the scaffold even with `--force`: remove it first. |

**Gotchas:**

- Without `--plugins-dir` and outside a cocoon project (no discoverable config file), scaffold refuses with an actionable error rather than silently writing to `./plugins/<id>/`.
- `--template binary` requires `--version-capable`; the scaffold rejects `binary` without `--version-capable`.
- A scaffold has one method. For a plugin that installs with apt on some images and dnf on others, add the second `[install.methods.<name>]` and its script by hand; see [Images that use dnf](plugins.md#images-that-use-dnf).
- After scaffolding, the generated `plugin.toml` is reloaded under the same strict validator the runtime uses; if it fails (bad name, missing or malformed `url`, etc.), the directory is rolled back.
- Like overlays from `add`, a scaffolded plugin still needs to be listed in `[plugins].enable` to take effect at `gen` time.

---

## `cocoon self-update`

Replace the running binary with the latest GitHub release. The new binary is fetched together with `SHA256SUMS`, verified, and swapped in via atomic rename (with a cross-device fallback).

| Flag | Description |
|---|---|
| `--check-only` | Report whether an update is available without downloading. Exit 3 means an update exists. |
| `--force` | Re-install even when already at the latest version. |

---

## `cocoon version`

Print the cocoon binary version (set at build time via `-X main.Version`). `cocoon --version` and `cocoon -v` print the same.

---

## `cocoon help [command]`

Cobra builtin. Prints help for the given command. `cocoon help <command>` is equivalent to `cocoon <command> --help`. A topic that names no command (`cocoon help nope`, `cocoon help gen nope`) is a usage error (exit code 2). So is a word next to `--help` or `--version` that names no command or is more than the command takes (`cocoon nope --help`, `cocoon gen nope --help`, `cocoon --version nope`): the error is the one printed without the flag. With fewer arguments than the command takes, `--help` still prints its help (`cocoon plugin pin go --help`).

---

## `cocoon completion {bash,zsh,fish,powershell}`

Cobra builtin. Generates shell completion scripts; an unknown shell (`cocoon completion nope`) is a usage error (exit code 2):

```bash
# bash (system-wide)
cocoon completion bash | sudo tee /etc/bash_completion.d/cocoon

# zsh (user-local)
cocoon completion zsh > "${fpath[1]}/_cocoon"

# fish
cocoon completion fish > ~/.config/fish/completions/cocoon.fish

# PowerShell
cocoon completion powershell | Out-String | Invoke-Expression
```

---

## Environment variables

| Variable | Purpose |
|---|---|
| `COCOON_LANG` | Highest-priority locale override for cocoon prompts and inline TOML comments. |
| `LC_ALL` / `LC_MESSAGES` / `LANG` | Fallback locale chain. Any value starting with `ja` selects Japanese. |
| `COCOON_INSTALL_DIR` | `install.sh`: target directory (default: `$HOME/.local/bin`). |
| `COCOON_INSTALL_TIMEOUT` | `install.sh`: how many seconds each request waits for an answer while nothing comes (default: `120`; a whole number from `1` to `99999`). |

---

## Exit codes

| Code | Meaning |
|---|---|
| `0` | Success |
| `1` | Failure (`ErrFailure`-wrapped), such as a mistake in the config file (a value cocoon refuses, or text that is not valid TOML), or a file cocoon cannot read or write. Also a lock file cocoon cannot read: malformed (run `cocoon lock` to write it again) or written by a newer cocoon (upgrade cocoon) |
| `2` | Usage error (`ErrUsage`-wrapped), such as a wrong flag, no config file found, a `--config` value that is not a regular file your user can read (a pipe is not), or a prompt of `cocoon init` or `cocoon plugin scaffold` with no terminal to read the answer from |
| `3` | Out of date (`ErrOutOfDate`-wrapped): cocoon read the config file and the lock file, and what it checked does not match. `cocoon gen --check` finds files that differ (run `cocoon gen`), the lock file does not match the config file or, with `--locked` or `cocoon lock --check`, is missing (run `cocoon lock`), or `cocoon self-update --check-only` finds a newer release. The command it names does not promise to pass: `cocoon gen` can still stop on what `--check` does not look at (see [Checking `.devcontainer/` in CI](#checking-devcontainer-in-ci)) |
| `130` | A prompt of `cocoon init` or `cocoon plugin scaffold` was canceled (Ctrl-C) |
