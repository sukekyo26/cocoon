# Plugins

> [!WARNING]
> cocoon is in v0.x (alpha). By using it, please understand and accept that the plugin contracts (`plugin.toml` schema, install-script env vars, version-pin layout) may change before 1.0, and that breaking changes can land in any release. See the [CHANGELOG](../CHANGELOG.md) and the README's "Project status" section.

This page is the single source of truth for **plugin authoring**:
the `plugin.toml` schema, the rules for `install.<name>.sh` and
`install_user.sh`, the environment variables those scripts receive,
and the version-pin contract.

If you are an end user just trying to enable an existing plugin, you
only need one thing: list the plugin's id in `[plugins].enable` in
the config file. The rest of this page is for people writing or
modifying a plugin, except
[Running Chrome in the container](#running-chrome-in-the-container).

## What a plugin is

A plugin is a self-contained installer that the dockerfile generator
folds into the build. It has a `plugin.toml`, which describes the plugin
and declares one or more install methods, and shell scripts:

- `install.<name>.sh`, one for each method `plugin.toml` declares, runs
  during `docker build` to install the tool (the build runs the one method
  chosen). It may run as root or as the unprivileged user depending on
  `[install].requires_root`.
- `install_user.sh` (optional) runs **always** as the unprivileged user
  after `install.<name>.sh`. It exists to handle the small set of cases
  where root-owned install needs to be paired with user-owned
  configuration (see "`install.<name>.sh` vs `install_user.sh`" below).

The whole point of plugins is to keep cocoon's generator small while
still letting users add anything that is not in `[apt].packages` or
`[dnf].packages`.

## The three layers

Plugins are read from a layered filesystem that resolves
**project > user > embedded** priority:

| Layer | Path | Notes |
|---|---|---|
| project  | `<workspace>/.cocoon/plugins/<id>/`              | overrides everything else; on disk |
| user     | `~/.cocoon/plugins/<id>/`                        | overrides embedded; on disk |
| embedded | `internal/plugin/catalog/<id>/` (in the cocoon source repo, compiled into the binary via `go:embed`) | shipped inside the binary; **not present on a single-binary install** |

A project or user plugin directory may be a symlink to a directory
anywhere on disk. Only an entry named like a plugin id (lowercase letters,
digits and `-`, starting with a letter) claims that id; other names such as
`.DS_Store`, `README.md` or `.git` are ignored. An entry named like an id that
is not a directory (a file, a broken symlink, a symlink to a file) still hides
the lower layers' plugin of that id, and the commands that load it stop and
name it. The layer directory itself, and its parent `.cocoon`, must be absent
or a directory (a symlink to one is fine). Same-id directories are **not merged**: the highest-priority layer
wins completely. Inspect what wins with `cocoon plugin list` (the
`SOURCE` column shows the layer) and `cocoon plugin show <id>`.

To customise an embedded plugin, the supported workflow is to
**scaffold a new id with `cocoon plugin scaffold <new-id>`** and
adapt logic from there. If you have a clone of the cocoon repo,
you can also copy the embedded source directly into your overlay:
`cp -r internal/plugin/catalog/<id> ~/.cocoon/plugins/<id>/`. A
single-binary install does not include the embedded source on
disk, so this shortcut requires either a `git clone` of cocoon
or unpacking a source tarball (e.g. the GitHub Release source
archive).

## Directory layout

```
plugins/<id>/
├── plugin.toml         # required
├── install.<name>.sh   # required — one file per declared [install.methods.<name>] entry
└── install_user.sh     # optional (plugin-scoped, runs after whichever install.<name>.sh ran)
```

Every plugin declares one or more `[install.methods.<name>]` entries in
`plugin.toml` and ships one `install.<name>.sh` per entry. Plugins with a
single method still declare one `[install.methods.<name>]` entry; pick the
category that matches your install style (see "Method name categories" below).

The category vocabulary is also used by `cocoon plugin scaffold --template <name>`.

A plugin's **install snippet** (the `# Install …` comment + RUN block in
the generated Dockerfile) is emitted only when at least one of these is
present:

- `install.<name>.sh` (at least one — required by the loader)
- `install_user.sh`
- `[install.env]`

## Method name categories

Method names (the `<name>` in `[install.methods.<name>]` and the
corresponding `install.<name>.sh` filename) follow the categories
below so the config file `[plugins.methods]` table reads the
same way across the catalog. Plugin-specific names (e.g. `gh-cli`,
`bun-sh`) make users look up plugin.toml to figure out what they
picked.

| Category | Pick when … |
|:---|:---|
| `binary`    | The install is "drop a single binary on PATH". Includes the case where you `tar` a single file out of an archive. (kubectl, helm, terraform, shellcheck.) |
| `installer` | The install downloads a vendor-provided shell installer and runs it with `bash`/`sh`. Failure mode is "vendor domain blocked". (bun.sh, sh.rustup.rs, mise.run, astral.sh.) |
| `apt`       | The install registers an apt repository (or fetches a `.deb`) and runs `apt-get install`. (docker-cli, github-cli, google-chrome.) Works only on images that use apt. |
| `dnf`       | The install registers an rpm repository (or fetches an `.rpm`) and runs `dnf install`. (The same plugins.) Works only on images that use dnf (`amazonlinux`). |
| `archive`   | The install extracts a multi-file tar/zip into a directory tree (bin + lib + share + …) **or** runs a vendor installer that lives inside the archive. (go, node, zig, nerd-fonts, aws-cli.) |

**Catalog plugins must use one of these category names.** Custom plugins
under `~/.cocoon/plugins/<id>/` or `<workspace>/.cocoon/plugins/<id>/`
may use any name matching the validator's pattern
`^[a-z][a-z0-9_-]*$` when a genuinely novel install path doesn't fit,
but the category names above are strongly recommended even for
overlays — anything outside it is an authoring mistake to be flagged
in review.

`apt` and `dnf` go together: declare both, and each image takes its own
(see [Images that use dnf](#images-that-use-dnf)). The other categories
work on every image.

Plugins that declare only `[install].volumes` (no install hook, no env)
still affect the generated artifacts — `volumes` flows through a
separate path that produces the `mkdir -p` / `chown` block at the top
of the install phase and the named-volume declaration in
`docker-compose.yml`. Just no per-plugin install snippet.

## `plugin.toml` schema

| Section | Field | Type | Default | Required | Meaning |
|---|---|---|---|---|---|
| `[metadata]` | `name`            | string             | —     | ✓ | Human-readable display name. One line, without control characters such as a line break or a tab. |
| `[metadata]` | `description`     | string             | —     | ✓ | Short description. Should not embed the upstream URL — use the dedicated `url` field instead. |
| `[metadata]` | `url`             | string             | —     | ✓ | Upstream project URL (`https://...`, no whitespace). Surfaced by `cocoon init`'s per-plugin version picker, `cocoon plugin show` (`url:` row), and `cocoon plugin list` (`URL` column). |
| `[metadata]` | `arches`          | list of strings    | `["amd64", "arm64"]` |   | Architectures the plugin installs on: `amd64` and/or `arm64`, at least one, no duplicates. `cocoon gen` asks for (and `cocoon lock` fetches) the checksums of these architectures only. Set it when the install script fails on the others (`android-studio` and `flutter` declare `["amd64"]`), and add such a plugin to `e2e/arm64-exclude.txt`. Not the same as `[version.source.arch]`, which maps architecture names into URLs. |
| `[apt]`      | `packages`        | list of strings    | `[]`  |   | Apt packages installed before the install scripts run. Validated like `cocoon.toml` `[apt].packages`; write `"a \| b"` for a package named differently per image (see [`[apt]`](configuration.md#apt)). |
| `[dnf]`      | `packages`        | list of strings    | —     |   | The same for images that use dnf (`amazonlinux`), by dnf's names (`xz`, not `xz-utils`). Validated like `cocoon.toml` [`[dnf].packages`](configuration.md#dnf). A plugin with `[apt].packages` and no `[dnf]` stops `cocoon gen` on those images; see [Images that use dnf](#images-that-use-dnf). |
| `[install]`  | `requires_root`   | bool               | —     | ✓ | If true, the `install.<name>.sh` scripts run as root; otherwise as the unprivileged user. |
| `[install]`  | `env`             | map<string,string> | `{}`  |   | `ENV` lines emitted after the install runs. Values can reference earlier `ENV`/`ARG` vars. `PATH` is rejected here: list the directories in `[install].path`. `HOME`, `USER`, `USERNAME`, `CONTAINER_SERVICE_NAME` and any `COCOON_*` or `COMPOSE_*` name are rejected too, as in [`[env]`](configuration.md#env): cocoon and the container user set the first ones, and every `docker compose` run in the container would read a `COMPOSE_*` one. So are `TZ`, `LANG`, `LANGUAGE` and `LC_*`, which the user sets in [`[locale]`](configuration.md#locale). |
| `[install]`  | `path`            | list of strings    | `[]`  |   | Directories the plugin adds to `PATH`, in the order to search them. Each is an absolute path of `A-Z a-z 0-9 . _ + -` and `${USERNAME}` (the only variable), with no empty, `.` or `..` segment and no trailing `/`. cocoon owns their order (see [Plugin directories on `PATH`](#plugin-directories-on-path)); list a tool's directory here, not in `$RC_FILE`. |
| `[install]`  | `volumes`         | list of strings    | `[]`  |   | Per-user paths `/home/${USERNAME}/<name>`, where `<name>` is one segment of `A-Z a-z 0-9 . _ -` with a character other than `.` (it also names the Docker volume, which drops the leading dots and takes no `+`); each one is `mkdir -p`'d, `chown`'d, and declared as a docker named volume so its contents persist across rebuilds. Docker copies the image's files into a named volume only while the volume is empty, so a volume that holds the plugin's tool also needs `refresh_volumes`. |
| `[install]`  | `refresh_volumes` | list of strings    | `[]`  |   | The `volumes` entries whose files from the image are copied into the volume on the first container start after the image changes (`~/.local` always is). Files the user added to the volume are kept and nothing is deleted; files the image provides are overwritten. List a volume that holds the tool itself (bun's `~/.bun`); leave out volumes a tool updates by itself inside the container (rust's `~/.rustup`) or that hold packages the user installs (node's `~/.npm-global`), where overwriting would mix files of two versions. Each entry must also be in `volumes` (and so follow its rule) and must not be `.image-sync`. What a root install creates in these volumes becomes the user's at build time, with setuid and setgid bits and file capabilities dropped. |
| `[install]`  | `default_method`  | string             | —     | ✓ | Name of the method picked when the config file's `[plugins.methods]` does not pin one. Must be a key under `[install.methods]`. Required because `[install.methods]` is now mandatory (single-method plugins still declare one entry). |
| `[install.methods.<name>]` | `description` | string | — | ✓ | One-line description shown in `cocoon init`'s method picker. `<name>` matches `^[a-z][a-z0-9_-]*$` and must have a matching `install.<name>.sh` file on disk. **At least one method entry is required** per plugin. Pick `<name>` from the category words (see "Method name categories"). |
| `[install.extra_versions.<key>]` | `env`, `default` | inline table | — |   | Declare a user-overridable subcomponent version. `<key>` matches `^[a-z][a-z0-9_]*$`; `env` is the variable name passed to the install script (`^[A-Z_][A-Z0-9_]*$`, must not collide with reserved env names); `default` is used when `[plugins.options].<id>` does not set the key. See "Subcomponent versions" below. |
| `[version]`  | `version_capable` | bool               | —     | ✓ | If true, the install script accepts `$PIN` for version pinning (see "Versioned plugins" below). |
| `[version]`  | `verify`          | string             | `"checksum"` |   | Integrity mechanism: `"checksum"` (the install script verifies `$CHECKSUM_AMD64` / `$CHECKSUM_ARM64`) or `"pgp"` (the script verifies a bundled signature in-script and takes no per-workspace checksum). Only meaningful when `version_capable = true`. |
| `[version]`  | `upstream_checksum` | bool             | `false` |   | Set to `true` when `cocoon lock` cannot record the plugin's checksum (no `[version.source]`, or `checksum.type = "none"`) but the install script, given an empty `$CHECKSUM_<arch>`, verifies the download against the checksum the upstream publishes for the release and fails if it cannot get one (plugins from `cocoon plugin scaffold`'s binary and archive templates). `cocoon gen` then prints an info note instead of the unverified-download warning. Rejected when `[version.source.checksum]` resolves a checksum, with `verify = "pgp"`, or without `version_capable = true`. Older cocoon versions reject a `plugin.toml` that sets it. |
| `[version]`  | `shared_checksum` | bool             | `false` |   | Set to `true` when the install script downloads the same file on every architecture (`android-sdk`, `nerd-fonts`), so one checksum verifies them all. `cocoon gen` then passes a lone `checksum_amd64` or `checksum_arm64` (hand-typed or from `cocoon.lock`) as both `$CHECKSUM_AMD64` and `$CHECKSUM_ARM64`, and warns only when neither is set. When the two hand-typed values differ, `cocoon gen`, `cocoon gen workspace`, `cocoon lock` and `cocoon lock --check` stop. The script reads its own architecture's variable, like any other plugin. Rejected with `verify = "pgp"`, without `version_capable = true`, or when `[version.source]` uses `${arch}` (it fetches a different file per architecture). Older cocoon versions reject a `plugin.toml` that sets it. |

Strict unmarshal: unknown top-level fields and unknown keys inside
known sections are rejected loud. If loading a plugin prints
`unknown fields:` with `unknown field` under a key, something in
`plugin.toml` was renamed or removed — check this page for the current
schema.

### Plugin directories on `PATH`

cocoon collects every enabled plugin's `[install].path` and places the
directories itself, each one once:

- **The image (`ENV PATH`)**: behind the image's own `PATH`, in one line
  after the plugin installs. Root and non-interactive shells (`bash -c`,
  `docker exec`, scripts) find the plugins' tools, but a command the
  image also has (from the base image or a package) wins there. Some of these
  directories are the user's (`/home/${USERNAME}/…`, and the trees
  flutter and android-sdk hand to the user), so root runs a plugin's
  command by name from a directory the user can write. `su -`,
  `sudo -i` and `sudo` do not give them to root (`bash -l` keeps them
  on Ubuntu and Amazon Linux).
- **Interactive shells**: the rc file sources a file that puts the
  directories in front, so the plugins' tools win in the VS Code terminal.
  bash and sh login shells (`bash -lc`) and `su - <user>` (with any
  login shell) also get them in front, because
  `/etc/profile.d/cocoon-path.sh` puts back the image's directories that
  Debian's `/etc/profile` or `su -` drops.
- **Install scripts during the build**: each `install.<name>.sh` RUN gets
  the directories of the plugins installed before it in front of `PATH`,
  and `install_user.sh` gets every plugin's, so a script can call an
  earlier plugin's tool by name.

Among plugins, the one installed later comes first (root-requiring plugins
install before the others, each group in `[plugins].enable` order); within
a plugin, the order written. Directories are compared as written, so
spell a shared one (`/home/${USERNAME}/.local/bin`) the same way. A
variable other than `${USERNAME}` is rejected because the rc side runs
after the build, where only the user name is known: write `$GOPATH/bin`
as `/home/${USERNAME}/go/bin`. For a versioned install directory, link it
to a fixed name and list that.

`[install.env]` `PATH` is rejected with the `[install].path` line to
write instead.

## `install.<name>.sh` vs `install_user.sh`

Most plugins only need `install.<name>.sh`. Reach for `install_user.sh`
when **all** of these are true:

1. `[install].requires_root = true` (so `install.<name>.sh` runs as root), and
2. The plugin must touch user-owned files (`~/.bashrc`,
   `~/.config/<tool>/`, `~/.local/share/`, …) **or** run a setup
   command that has to execute as the unprivileged user (`<tool> init`,
   `git clone ~/.<tool>`, `conda init bash`, …).

The reason for the split: in a script that runs as root, `~`, `$HOME`
and `$RC_FILE` point into `/root`, so a line written there never reaches
the user's shell, and a file created under `/home/<user>` belongs to
root, so the user can't edit it. `install_user.sh` runs as the user:
write the user's shell setup there.

### Decision matrix

| Situation | Pick |
|---|---|
| `requires_root = false`; no rc edit needed | `install.<name>.sh` only |
| `requires_root = false`; rc edit needed (not for `PATH`, which goes in `[install].path`) | `install.<name>.sh` only — add the lines to `$RC_FILE` with `cocoon_rc_add` from inside `install.<name>.sh` |
| `requires_root = true`; only `apt-get` / `dnf` / `/usr/local/bin` work | `install.<name>.sh` only |
| `requires_root = true`; rc edit / `~/.config/<tool>` write / `<tool> init` | `install.<name>.sh` **and** `install_user.sh` |

### Concrete examples

| Plugin | `install.<name>.sh` does | `install_user.sh` does |
|---|---|---|
| starship (real)              | downloads & places `/usr/local/bin/starship` (root)        | adds `eval "$(starship init …)"` to `$RC_FILE` with `cocoon_rc_add` (user) |
| fzf (hypothetical)           | `apt-get install fzf` (root)                               | `git clone https://github.com/junegunn/fzf.git ~/.fzf && ~/.fzf/install --bash` (user) |
| oh-my-zsh (hypothetical)     | `apt-get install zsh` (root)                               | runs the upstream installer to populate `~/.oh-my-zsh` (user) |
| miniconda (hypothetical)     | extracts `/opt/conda` (root)                               | `conda init bash` writes a multi-line block into `$RC_FILE` (user); lines a tool writes itself do not go through `cocoon_rc_add` |

If there is no rc edit and no user-owned config to write, you don't
need `install_user.sh`, and most plugins in the catalog have none.

## Multiple install methods (`[install.methods]`)

Every plugin declares at least one `[install.methods.<name>]` entry; a
plugin offering multiple install paths simply declares more entries.
Each declared `<name>` must have a matching `install.<name>.sh` file on
disk (loader-enforced).

```toml
# plugin.toml — rtk with two methods
[install]
requires_root = false
default_method = "installer"

[install.methods.installer]
description = "Install via the upstream install.sh (default)"

[install.methods.binary]
description = "Direct binary from GitHub Releases (no curl|sh)"
```

With the matching `install.installer.sh` and `install.binary.sh` files
on disk, the plugin offers two install paths. The selection flows
through the config file:

```toml
[plugins.methods]
rtk = "binary"  # plugins absent here use their default_method
```

`cocoon init` shows a per-plugin method picker **only** when two or more
of the plugin's methods work on the chosen image; otherwise there is no
real choice. `apt` and `dnf` never work on the same image, so a plugin
with just these two gets no picker. The picker's pre-selected row is the
method cocoon would take by itself, so accepting the recommendation is
just Enter.

The chosen script receives every standard env var (`$PIN`,
`$CHECKSUM_AMD64`, `$CHECKSUM_ARM64`, `$RC_FILE`,
`$LOGIN_SHELL`) plus one additional value:

| Var | Meaning |
|---|---|
| `$COCOON_INSTALL_METHOD` | Selected method name (e.g. `"binary"`). Always set since every plugin declares `[install.methods]`. |

**Multi-method plugins** should fail-fast when the env is missing
(`: "${COCOON_INSTALL_METHOD:?missing}"`) and reject mismatched values
so a stale config file reference is caught before the script pulls
down the wrong artifact after a rename. **Single-method plugins** can
skip this check — the loader's `[install.methods]` enforcement
guarantees `$COCOON_INSTALL_METHOD` is set, and there is no sibling
script to mistake it for. See
`internal/plugin/catalog/rtk/install.installer.sh` and
`install.binary.sh` for the pattern.

**Pin/checksum scope.** Version pins live in the `[plugins].enable` array
(inline, e.g. `"go=1.23.4"`) and are **workspace-scoped, not method-scoped** —
the catalog deliberately keeps `plugin.toml` free of per-method checksums to
bound the diff every upstream release produces. Per-arch checksums are recorded
in `cocoon.lock` by `cocoon lock`, not in the config file. When switching
methods, re-run `cocoon lock` to refresh the recorded checksums so the install
script's `sha256sum -c -` still matches the new artifact.

**3-layer overlay.** Method resolution is currently **same-layer only**:
a plugin's `plugin.toml` and every declared `install.<name>.sh` must
live in the same layer (embedded / user / project). Cross-layer
distribution (e.g. one method script in the user layer and another in
the project layer) is not supported yet.

## Images that use dnf

`image = "amazonlinux"` installs packages with dnf; every other image uses
apt. A plugin says how it installs with dnf in `plugin.toml`:

- **Packages.** With `[apt].packages`, write `[dnf].packages` too, by dnf's
  names. When dnf needs none, write `[dnf]` with nothing under it: that says
  you looked. Without `[dnf]`, `cocoon gen` and `cocoon lock` stop on
  `amazonlinux`, as cocoon cannot know what the plugin needs there. A plugin
  that needs no package on any image writes neither.
- **Method.** With an `apt` method, add `dnf`: `[install.methods.dnf]` and
  `install.dnf.sh`. Leave `default_method = "apt"` as it is; cocoon takes
  `dnf` where apt does not exist. With only `apt`, `cocoon gen` and
  `cocoon lock` stop on `amazonlinux`. `binary`, `installer` and `archive`
  scripts run on both; when one of them installs packages itself, let it
  check: `if command -v apt-get >/dev/null; then … else dnf install …; fi`.
- **CPU architecture.** Use `uname -m`; `dpkg` does not exist there.

```toml
# plugin.toml — installs from the vendor's own repositories
[apt]
packages = ["gnupg", "xz-utils"]

[dnf]
packages = ["gnupg2", "xz"]

[install]
requires_root = true
default_method = "apt"

[install.methods.apt]
description = "Vendor's apt repository"

[install.methods.dnf]
description = "Vendor's rpm repository"
```

An `install.dnf.sh` that adds a repository writes it like this:

```bash
cat >/etc/yum.repos.d/mytool.repo <<EOF
[mytool]
name=My Tool
baseurl=https://example.com/rpm/el${EL_RELEASE}/\$basearch
enabled=1
gpgcheck=1
gpgkey=https://example.com/rpm/key.asc
skip_if_unavailable=0
priority=10
EOF
dnf install -y --setopt=install_weak_deps=False --allowerasing mytool
```

- `EL_RELEASE` is the Enterprise Linux release whose rpms fit the image (`9`
  for Amazon Linux 2023), for a vendor that has rpms for Enterprise Linux but
  not for Amazon Linux. Only the `dnf` method gets it.
- `gpgcheck=1` with `gpgkey` refuses a package that the vendor did not sign.
- `skip_if_unavailable=0` stops the build when the repository cannot be
  reached. In the running container it stops every `dnf install` too, until
  the repository is back or the user passes `--disablerepo=<id>`.
- `priority=10` is that of Amazon Linux's own repositories, so the higher
  version wins. With the default of 99, a package both have never comes from
  yours, unless its version is written out.
- `--allowerasing` lets a full package replace the small one of the image
  (`curl` and `curl-minimal`).

dnf does not check the signature of an `.rpm` file you downloaded yourself:
check it before you install it, with `sha256sum -c -` or `gpg --verify`.

## Environment variables passed to install scripts

`cocoon gen` writes both scripts to `.devcontainer/plugins/<id>/` (or into the
Dockerfile, with `plugin_scripts = "inline"` in `[workspace]`), and the
Dockerfile mounts each into its `RUN` and runs `bash` on the file. Standard
input is empty, and the file is mounted read-only outside `/tmp`. BuildKit and
`/bin/sh` do not touch the body — no `${VAR}` substitution happens before
bash. **bash, executing the body, expands
`$VAR` references at runtime using its environment.** The plugin
author writes `${USERNAME}`, `$RC_FILE`, etc. directly in the script;
they are resolved when bash runs the body.

bash's environment for that step is composed from two sources:

- **Per-RUN env prefix**: the generator emits `NAME="value"` pairs on
  the `bash …` line in the Dockerfile (e.g. `RC_FILE="…" bash <script>`).
  These bind `NAME` for that single RUN step only.
- **Dockerfile `ARG` promotion**: BuildKit promotes every `ARG`
  declared in the Dockerfile to a real environment variable for
  subsequent `RUN` commands (with a couple of internal-only
  exceptions). So `ARG USERNAME` makes `$USERNAME` available to the
  bash body without any per-RUN prefix.

| Variable | Source | What it is |
|---|---|---|
| `RC_FILE`        | per-RUN env, always | Absolute path to the login-shell rc file in the home of the user the script runs as. In a script that runs as the container user: `/home/<user>/.bashrc` or `/home/<user>/.zshrc`. In `install.<name>.sh` with `requires_root = true` it is root's (`/root/.bashrc`, …), which the user's shell does not read: write the user's shell setup from `install_user.sh`. The user's file sits directly in the home, outside every volume: write the shell's setup here, not under a plugin's `volumes`, so a rebuild reaches it. |
| `LOGIN_SHELL`    | per-RUN env, always | `bash` or `zsh`. |
| `TAR_OPTIONS`    | per-RUN env, always | `--no-same-owner`, so a root RUN's GNU tar does not keep the archive's owner (a tarball's uid can be the container user's). To keep the owner on purpose, put `--same-owner` on that tar's command line; it wins over `TAR_OPTIONS`. It reaches only the GNU tar the RUN runs directly: `sudo tar` drops it (sudo resets the environment), and other unpackers (bsdtar, Python's `tarfile`, `unzip -X`) ignore it, so fix the owner yourself after unpacking with those as root. |
| `CURL_HOME`      | per-RUN env, always | The directory of a `.curlrc` with which `curl` gives up on a download that stops: after 30 seconds without a connection, or 60 seconds without a byte. The script needs no flags for this, and the `curl` inside an installer it runs has the limits too. Each `--retry` waits as long again. To wait longer for one download, put `--speed-time <seconds>` on that `curl`; the command line wins. Empty when the home of the user the script runs as has a `.curlrc` or `.config/curlrc` (from `[container.skel]`, say): `curl` then reads that file and has no limits from cocoon. `sudo curl` does not get it either (sudo resets the environment); put the limits on that command line. |
| `USERNAME`       | Dockerfile `ARG`, always | The unprivileged container user name (declared via `ARG USERNAME` near the top of the generated Dockerfile and promoted to env by BuildKit). |
| `PIN`            | per-RUN env, only when `[version].version_capable = true` | Version string from the `<id>=<version>` element in the config file's `[plugins].enable` array (e.g. `"go=1.23.4"` → `PIN="1.23.4"`). Empty for an id without a version and no lock entry yet, meaning "use upstream latest". |
| `CHECKSUM_AMD64` | per-RUN env, only when `version_capable = true` and `verify = "checksum"` | `sha256` of the amd64 artifact from `cocoon.lock`, or empty until you run `cocoon lock` (the script then verifies against the upstream-published checksum, warning only if the upstream ships none). Not passed to `verify = "pgp"` plugins. |
| `CHECKSUM_ARM64` | same as above | `sha256` of the arm64 artifact. |
| `EL_RELEASE`     | per-RUN env, only for the `dnf` method | The Enterprise Linux release whose rpms fit the image: `9` for Amazon Linux 2023. See [Images that use dnf](#images-that-use-dnf). |
| `<EXTRA_ENV>`    | per-RUN env, when declared under `[install.extra_versions]` | One env var per declared subcomponent version. The plugin spells out the env name and a default; the user can override the value from the config file's `[plugins.options].<id>` inline table by writing the same key (e.g. `android-sdk = { api_level = "36" }`, with the main version pinned separately in `[plugins].enable` as `"android-sdk=..."`). A knob declared `list = true` takes an array instead, joined with single spaces. The reserved env names above (`PIN`, `CHECKSUM_AMD64`, `CHECKSUM_ARM64`, `RC_FILE`, `LOGIN_SHELL`, `TAR_OPTIONS`, `CURL_HOME`, `EL_RELEASE`, `PATH`, `HOME`, `USER`, `USERNAME`, `CONTAINER_SERVICE_NAME`, and any `COCOON_*` name) are off-limits for collision reasons. See "Subcomponent versions" below. |

Nothing on the developer's host machine evaluates the script — bash
runs the body inside the build environment, with the env composed as
above.

### Adding lines to the rc file

Add a line to `$RC_FILE` with `cocoon_rc_add`, not with `>>`:

```bash
cocoon_rc_add "eval \"\$(mytool init $LOGIN_SHELL)\""
```

`cocoon_rc_add LINE` appends `LINE` to `$RC_FILE` unless a line of the file
is already `LINE`, blanks at either end aside; a line indented inside an
`if`, a `case` or a function counts too. A line that a dotfile from
`[[container.skel]]` or the tool's own installer has written is then not
written twice; a commented-out line (`# eval …`) is not the same line. It
writes `LINE` as given, after a newline when the file does not end in one,
and creates the file when there is none.

Give one line per call, quoted as one argument. Each line is checked on its
own, so write a setting that takes several lines (`if …; then …; fi`) on one
line. A call with other than one argument, or a line with a newline in it or
with nothing but blanks, prints why and returns 1, which stops the build in a
script with `set -e` (as the `cocoon plugin scaffold` scripts have).

`cocoon gen` defines the function at the top of each install script that
calls it (on a line other than a comment), in `.devcontainer/plugins/<id>/`
and with `plugin_scripts = "inline"` alike, so a plugin in any layer can call
it. A script run outside cocoon has no such function.

### Downloading to a file

Give each `curl` that downloads something an `-o <file>`, then have `bash`,
`sed` or `jq` read the file:

```bash
curl -fsSL --retry 3 --retry-all-errors https://example.com/install.sh -o /tmp/mytool-install.sh
bash /tmp/mytool-install.sh
rm /tmp/mytool-install.sh
```

Do not take the download from stdout: not with `curl … | bash`, not with
`X=$(curl …)`, not with `curl … > file`. With `--retry`, `curl` starts a
download that was cut midway again from the beginning. It empties an `-o` file
first, but cannot take back what it wrote to stdout, so the first part arrives
twice.

Asking only where a "latest" URL leads is fine, since the download itself goes
to `-o /dev/null`: `X=$(curl -fsSLI -o /dev/null -w '%{url_effective}' …)`.

## Versioned plugins (`version_capable = true`)

A versioned plugin agrees to:

- Read `$PIN` and use it as the version. If `$PIN` is empty, fall
  back to upstream "latest" (curl-redirect, GitHub API, etc.).
- Choose the artifact by CPU architecture from `uname -m`, which prints
  `x86_64` or `aarch64`. To get `amd64` or `arm64`, as the built-in
  plugins do, write
  `ARCH="$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')"`.
- Verify the download. The `[version].verify` field picks how:
  - `verify = "checksum"` (the default) — when the user pins a checksum
    (`$CHECKSUM_AMD64` on amd64, `$CHECKSUM_ARM64` on arm64; a plugin
    declaring `shared_checksum = true` gets the same value in both) the script
    verifies the artifact against it. When no checksum is pinned, the
    script verifies the artifact against the checksum the **upstream
    publishes with the release** — a `.sha256` / `.sha256sum` sidecar, a
    `checksums.txt` / `SHA256SUMS` manifest, or a `shasum` / `sha256`
    field in the upstream's release JSON — fetched from the same upstream
    as the artifact. A few upstreams publish no checksum file with the
    release (e.g. `shfmt`, `shellcheck`): those scripts **warn loudly** and
    proceed whenever no checksum is recorded (they never silently skip). Run
    `cocoon lock` for a verified build: with
    `[version.source.checksum].type = "github-asset"` it records the SHA-256
    the GitHub API lists for the release file, and with `--download` it
    computes one when GitHub lists none. With `type = "download"` and the
    file's URL in `asset_url` (`android-sdk`), for an upstream that publishes
    no SHA-256 anywhere, only `cocoon lock --download` records one. With
    `type = "json-list"` it reads a JSON document at `manifest_url` that lists
    every release (`flutter`, `zig`, `android-studio`): it looks for the object,
    at any depth, whose `asset_field` is, or ends in `/` and, one of
    `asset_paths`, and takes the SHA-256 in its `checksum_field`. `asset_paths`
    may use `${version_before_dash}` and `${version_after_dash}` for a
    `<version>-<codename>` pin. A version the list does not have stops
    `cocoon lock`.
    With that checksum, `[version.source.latest]` may be `type = "json-list"`
    too (`android-studio`, `flutter`): of the objects in the same list that have both
    `version_field` and `channel_field`, it takes the highest version whose
    channel is in `channels`, and the codename from the file that matches
    `asset_paths`, which must then be a single entry without `${arch}`.
    `cocoon lock` stops when that version cannot be read, rather than lock an
    older one. A version that is not dotted numbers, such as `v1.12.13+hotfix.9`,
    is never taken: it is ignored when its number is below the highest version,
    and stops `cocoon lock` otherwise. With `date_field`, the field that has when
    each version was published, such as `December 7, 2026` or
    `2026-12-10T23:52:27Z`,
    [`min_release_age_days`](configuration.md#min_release_age_days) works too.
    `[version.source.latest]` may be left out; `cocoon lock` then locks only a
    pinned version.
    With `latest.type = "sdk-repository"` (`android-sdk`) `cocoon lock` reads the
    XML list of Android SDK packages at `url` and takes the package whose path is
    `field`, such as `"cmdline-tools;latest"`. The version is the number in its file
    name, where `checksum.asset_url` has `${version}`; `checksum.type` must be
    `sidecar` or `download`. Previews, obsolete packages and channels other than
    the stable one are left out. When the list has no such package,
    `cocoon lock` stops.
    [`min_release_age_days`](configuration.md#min_release_age_days) works too: the
    older versions are in the same list, and the date of one is the
    `Last-Modified` of its file.
    When `latest.type` is `text` or `json-field`, add
    `[version.source.releases]` with the GitHub repository in `repo` (and
    `strip_prefix`, such as `"v"`, when its tags have one), so that
    [`min_release_age_days`](configuration.md#min_release_age_days) can tell
    when a version was published. When the versions are not on GitHub, write
    `list_url` instead of `repo`: a JSON document that has every version as a
    string, between `strip_prefix` and `strip_suffix`. The date of a version is
    then the `Last-Modified` of its files at `checksum.asset_url`, which must
    have `${version}`, with `checksum.type` `sidecar` or `download` (see `go` and
    `dart`). An override of a built-in plugin needs its
    own copy: layers of the same id are not merged.
    With `latest.type` `github-release` and `checksum.type` `none`, `cocoon lock`
    asks GitHub, for each new pin, whether there is a release tagged
    `strip_prefix` followed by the version, and stops when there is none. For a
    private repository, set `GITHUB_TOKEN`: without it GitHub answers that there is
    no release. Remove `[version.source]` if the plugin also installs from tags
    without a release, if old tags have another prefix, or if versions come out
    before their GitHub release: a pin is then locked without asking, and the
    plugin without a pinned version is no longer locked.
    `cocoon lock` also cannot record a checksum the upstream does publish
    when the plugin has no `[version.source]` or the resolver cannot read
    the upstream's format. If such a plugin's script still verifies against
    the upstream value and fails without one, declare
    `upstream_checksum = true` in `[version]`: `cocoon gen` then prints an
    info note rather than the unverified-download warning. To record the
    value, copy the one the upstream lists into `[plugins.options]`.
    The fetched-checksum path defends against CDN/mirror corruption and
    accidental swaps; on its own it is not proof against a fully
    compromised upstream — record a checksum with `cocoon lock`, or prefer
    a `verify = "pgp"` plugin, when you need that.
  - `verify = "pgp"` — for upstreams that publish a detached signature
    but no SHA256 (e.g. AWS CLI). The script verifies the download
    in-script against a signing key bundled in the install script;
    `$CHECKSUM_AMD64` / `$CHECKSUM_ARM64` are not passed, and such a
    plugin never carries a checksum.

Users pin versions inline in the `[plugins].enable` array — the version goes
right after `=` on the same element as the id. Checksums are not recorded here —
they live in `cocoon.lock` (via `cocoon lock`):

```toml
[plugins]
enable = [
    "go=1.23.4",
    "aws-cli=2.34.48",   # verify = "pgp" — checksum handled by cocoon.lock
]
```

`cocoon plugin pin <id> <ref> --write` upserts the element for you.
See `docs/commands.md` for the full flag list.

A plugin where `version_capable = false` cannot be pinned: `cocoon gen`
and `cocoon lock` stop on an `<id>=<version>` element for it, and
`cocoon plugin pin` refuses to emit one.

### Subcomponent versions (`[install.extra_versions]`)

Some plugins install a primary artifact (pinned via `$PIN`) and then
fetch additional components whose versions the user may want to choose
independently — Android SDK's `cmdline-tools` (pinned) plus
`platforms;android-<level>` and `build-tools;<ver>` (separately
selectable) is the motivating example.

To expose a subcomponent as a user-overridable knob, declare it under
`[install.extra_versions]`:

```toml
[install.extra_versions]
api_level      = { env = "ANDROID_SDK_API_LEVEL",      default = "35" }
build_tools    = { env = "ANDROID_SDK_BUILD_TOOLS",    default = "35.0.0" }
extra_packages = { env = "ANDROID_SDK_EXTRA_PACKAGES", default = "", list = true }
```

- **Key** (`api_level`, `build_tools`) — what the user writes in
  `[plugins.options].<id>`. Matches `^[a-z][a-z0-9_]*$`. `checksum_amd64`
  and `checksum_arm64` are refused: in `[plugins.options]` they set the
  plugin's checksums.
- **`env`** — the env name the install script reads. Matches
  `^[A-Z_][A-Z0-9_]*$`, must not collide with the reserved env
  variables above or with another declared `env` inside
  `extra_versions`.
- **`list`** — optional, defaults to `false`. Marks the knob as a list
  of whitespace-free tokens instead of a single version string. The
  config file may then write an array (`extra_packages = ["emulator",
  "system-images;android-36;google_apis;x86_64"]`), which is joined with
  one space before it reaches `env`; the install script splits it back
  apart (`read -r -a PKGS <<<"$ANDROID_SDK_EXTRA_PACKAGES"`). An element
  that is empty or contains whitespace is rejected, since it could not
  survive that round trip. A list knob may declare an empty `default`
  (meaning "nothing extra"); a scalar knob may not.
- **`default`** — required, non-empty unless `list = true`. Used when the config file does
  not override the key. The install script should treat the env as
  required (e.g. `: "${ANDROID_SDK_API_LEVEL:?...}"`) so a misconfigured
  generator fails fast instead of producing a half-installed SDK. Both
  the `default` and any workspace override are rejected if they contain
  `"`, `\`, `\n`, `\r`, `$`, or backtick: the value is interpolated
  into the Dockerfile RUN-prefix `KEY="..."` env pair, where the first
  four runes would break the shell quoting and `$` / backtick would
  trigger parameter or command substitution at build time instead of
  passing through as a literal version string.

End-user override uses the `[plugins.options]` inline-table side table; the
plugin's own version stays in the `[plugins].enable` array:

```toml
[plugins]
enable = [
    "android-sdk=14742923",   # the cmdline-tools version (→ $PIN)
]

[plugins.options]
android-sdk = { api_level = "36", build_tools = "36.0.0", extra_packages = [
    "emulator",
    "system-images;android-36;google_apis;x86_64",
] }
```

Keys that are **not** declared under the plugin's
`[install.extra_versions]` stop `cocoon gen` and `cocoon lock`, naming
the key (`plugins.options.<id>.<key>`), so a typo (`api_levle = "..."`)
does not silently fall through to the default. An array written for a key
the plugin did **not** declare with `list = true` stops them the same way,
rather than silently joining into a multi-token value. `cocoon plugin pin <id> <ref>
--write` rewrites only the version pin in the `enable` array — it leaves
the plugin's `[plugins.options]` entry untouched.

## Catalog tour

Use these embedded plugins as templates when writing your own:

- **`go`** — `archive` method, `[install.env]` heavy. Good reference
  for `$PIN` + `$CHECKSUM_*` + arch switch.
- **`docker-cli`** — `apt` and `dnf` methods; each adds a third-party
  repository (keyring + `sources.list.d` entry, or a file in
  `/etc/yum.repos.d` that uses `$EL_RELEASE`) then installs from it.
  Reference for plugins that install from a vendor's repository. Disabled by default; enable it explicitly and
  set `[container].docker_socket = true` so the client reaches the host
  daemon.
- **`session-manager-plugin`** — `apt` and `dnf` methods that download a
  package file and check the vendor's signature with `gpg --verify` before
  they install it.
- **`proto`** — `installer` method; minimal install script because
  the upstream installer does the work, but with a `$PIN`-respecting
  version selection.
- **`starship`** — `binary` method, with `install_user.sh` too. Read
  both files together to understand the root → user split.
- **`lazygit`** — `binary` method, no `[install.env]`. Smallest
  versioned plugin in the catalog.
- **`rtk`** — two methods (`installer` + `binary`). Read both
  `install.installer.sh` and `install.binary.sh` to see the multi-method
  `$COCOON_INSTALL_METHOD` fail-fast pattern in action.
- **`android-sdk`** — `archive` method that downloads a ZIP and then
  drives a follow-up installer (`sdkmanager`) inside the same RUN.
  Reference for `[install.extra_versions]`: `api_level` and
  `build_tools` are declared so users can pin platform / build-tools
  versions independently of the `commandline-tools` `pin`, and
  `extra_packages` (a `list` knob) adds arbitrary `sdkmanager` package
  ids — `emulator`, `system-images;...`, `ndk;...`. It is empty by
  default because the emulator (~800 MB) and a system image (~2.5 GB)
  have no place in a build-only image; listing `emulator`, or a
  system image, which brings the emulator with it, also pulls in the
  runtime libraries the emulator needs (`libdrm2`, `libexpat1`,
  `libnss3`, `libpng16-16`, `libpulse0`, `libsm6`, `libxext6`, `libxi6`,
  `libxkbfile1`; on `amazonlinux`, the packages that have them there), and the build stops if `emulator -version` fails.
  What `cocoon.lock` fixes, and what each build installs the newest of:

  | Part | Version |
  |---|---|
  | `cmdline-tools` | fixed by `cocoon lock`, with or without a version in `enable` |
  | `build-tools` | fixed by `build_tools` |
  | `platforms` | the API level is fixed by `api_level`; its revision is the newest |
  | `platform-tools` (`adb`) | the newest |
  | `ndk;...`, `cmake;...` in `extra_packages` | fixed: the id has the full version |
  | `emulator`, `system-images;...` in `extra_packages` | the newest; a system image gets new revisions under the same id |

  From API level 37 the package ids have a minor number: write
  `api_level = "37.0"`, as there is no `platforms;android-37`.

  On arm64 it needs a pinned `commandline-tools` build: from 23.0,
  `sdkmanager` runs `bin/android`, an x86-64 binary. An arm64 build with such
  a release stops when `sdkmanager` fails, also when the version comes from
  `cocoon.lock`, and asks for a pin of a Java-only release such as
  `"android-sdk=14742923"` (20.0).
- **`android-studio`** — `archive` method for a multi-GB IDE (~1.5 GB
  download, ~3.5 GB installed under `/opt/android-studio`), x86_64 only.
  The tarball name carries a release codename, so the pin is
  `"android-studio=<version>-<codename>"` (e.g.
  `"android-studio=2026.1.4.8-quail4-patch1"`; both parts are in the
  `.../ide-zips/<version>/android-studio-<codename>-linux.tar.gz` URL on the
  [archive page](https://developer.android.com/studio/archive)). The latest version
  and the SHA-256 come from the
  [list of every release](https://jb.gg/android-studio-releases-list.json) that
  JetBrains publishes, both in `cocoon lock` and in a build without a lock.
  The latest is the newest of its `Release` and `Patch` channels, as on
  [the download page](https://developer.android.com/studio); a new release is
  in the list some hours later. When the list lacks the version or cannot be
  reached, `cocoon lock` stops, and so does a build without a lock, before the
  download. To go on without the list, pin the version and set its SHA-256,
  which the download page shows for the current release, as `checksum_amd64` in
  `[plugins.options].android-studio`. Without a pin, that value stops matching
  at the next release. With the version in `cocoon.lock`, neither `cocoon gen`
  nor the build reads the list.
  Launch it with `android-studio`. The plugin does not forward the display:
  bind-mount your host's X11 / Wayland socket with `[[mounts]]` and set
  `DISPLAY` / `WAYLAND_DISPLAY` in `[env]` for your environment. No CJK fonts
  are installed; add e.g. `fonts-noto-cjk` to `[apt]`, or
  `google-noto-sans-cjk-ttc-fonts` to `[dnf]` on `amazonlinux`, if Japanese /
  Chinese / Korean text renders as boxes. IDE settings persist in the
  `~/.config` volume and IDE-installed plugins in `~/.local`; `~/.cache`
  (indexes) is rebuilt after a container rebuild. With the `android-sdk`
  plugin, choose `/usr/local/android-sdk` as the SDK location in the setup
  wizard — the default `~/Android/Sdk` is lost on rebuild. The NDK's `lldb`
  needs ncurses libraries the plugin does not install; add them to `[apt]`
  or `[dnf]` for native debugging. Excluded from the automatic plugin-e2e runs
  (`e2e/plugin-e2e-exclude.txt`).

### Running Chrome in the container

With the default settings, Chrome from the `google-chrome` plugin starts neither
with a GUI nor headless: it ends with `setuid sandbox: failed to move to new
namespaces`. Docker's default seccomp profile does not let it create the
namespaces its sandbox needs.

| Use | How |
|---|---|
| Open only pages you trust, such as tests of your own pages | `google-chrome-stable --no-sandbox` |
| Open other sites too, or start Chrome without a flag | the seccomp profile below |

`--no-sandbox` leaves the container's settings alone, but removes the protection
that confines a page. A malicious page that breaks into the browser can do
everything the container user can, by default including `sudo`.

To keep the sandbox, make a copy of Docker's default seccomp profile that also
allows `clone` and `unshare`. Run this on the host, not in the container, at the
project root; it needs `curl` and `jq`:

```bash
mkdir -p .cocoon
curl -fsSL https://raw.githubusercontent.com/moby/profiles/main/seccomp/default.json \
  | jq '.syscalls += [{"names": ["clone", "unshare"], "action": "SCMP_ACT_ALLOW"}]' \
  > .cocoon/chrome-seccomp.json
```

Then name the file in `cocoon.toml`, as a path from `.devcontainer/`:

```toml
[container.security_opt]
seccomp = "../.cocoon/chrome-seccomp.json"
```

Run `cocoon gen` and recreate the container. The profile lets every process in
the container, not only Chrome, create user namespaces, which exposes more of the
kernel to attack. `seccomp = "unconfined"` also works, but is not recommended: it
removes every limit on system calls. The file is a copy of Docker's defaults at
the time you made it, so make it again when you upgrade Docker.

Both ways were checked with Docker 29.10 on a host without AppArmor.

## Troubleshooting

- **`unknown field` under a key from `cocoon plugin show` / `gen`** — your
  `plugin.toml` carries a field that was renamed or removed. Cross
  reference the "`plugin.toml` schema" section above for the current
  schema. Common offenders are old fields that were dropped during
  refactors.
- **`ErrNilPluginsFS`** — internal: a caller built a
  `WorkspaceContext` without wiring up the layered plugin FS. Surface
  this only happens when cocoon's own integration code is being
  modified.
- **`cocoon plugin show <id>` says "not found in any layer"** — the
  id isn't in the embedded catalog and there is no overlay for it.
  Double-check the directory name matches the id you're passing.
- **`cocoon gen` / `cocoon lock` say "unknown plugin" for a `[plugins].enable`
  entry** — no layer has a `plugin.toml` for that id. Check the spelling with
  `cocoon plugin list`, put your plugin in `.cocoon/plugins/<id>/` or
  `~/.cocoon/plugins/<id>/`, or remove the id from `[plugins].enable`. When
  the error says a directory "has no plugin.toml", that project or user
  directory claims the id (and hides a user or built-in plugin of the same id): add
  `plugin.toml` there or remove the directory.
- **A volume path is rejected** — `[install].volumes` entries must
  match `^/home/\$\{USERNAME\}/[^/]+$`: a single segment under
  `/home/${USERNAME}/`, no nested paths. Create nested paths
  (`mkdir -p $HOME/.cache/foo/bar`) in a script that runs as the user
  (`install_user.sh` when `requires_root = true`) instead of declaring
  them as volumes.

## Related docs

- [`architecture.md`](architecture.md) — why the layered FS and
  the mounted-script design exist.
- [`configuration.md`](configuration.md) — the `[plugins]`,
  `[plugins.methods]`, and `[plugins.options]` sections of the config file.
- [`commands.md`](commands.md) — `cocoon plugin <subcmd>` reference.
