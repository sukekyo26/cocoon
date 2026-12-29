# Configuration (`cocoon.toml`)

> [!WARNING]
> cocoon is in v0.x (alpha). By using it, please understand and accept that the config file schema, the CLI flags, and the plugin contracts may change before 1.0, and that breaking changes can land in any release. See the [CHANGELOG](../CHANGELOG.md) and the README's "Project status" section.

`cocoon.toml` is the single source of truth that drives `cocoon gen` (where it is looked for: [Discovery order](#discovery-order) below). This page documents every section and field accepted by the schema.

`cocoon init` writes a fresh file with sensible defaults plus commented-out templates for opt-in features. For most projects, editing the generated file is enough; this reference covers every accepted field for when you need it.

## Discovery order

`cocoon gen` walks upward from the current directory looking for a config file. At each directory it checks two places:

1. `<dir>/cocoon.toml`
2. `<dir>/.cocoon/cocoon.toml`

It then ascends to the parent directory and repeats, stopping at a `.git` boundary or `$HOME`. The closest directory that holds one wins. A directory named `.cocoon` is skipped during the walk, so running from inside `.cocoon/` finds the same file as running from its parent. Pass `--config <path>` to `cocoon gen`, `cocoon gen workspace` or `cocoon lock` to override discovery.

A config file in `<dir>/.cocoon/` works exactly like one in `<dir>`: the project root is `<dir>` (where `.devcontainer/` and the `.code-workspace` are written, what is mounted, what the Compose project is named after, and what relative paths in the file are read from), and project plugins live in `<dir>/.cocoon/plugins/`. Only `cocoon.lock` stays beside the config file (`<dir>/.cocoon/cocoon.lock`). When `<dir>` holds a config file both directly and in `.cocoon/`, discovery stops with an error naming both: delete or move one of them (or pass `--config`).

In every directory the walk passes, each of these places must hold nothing or a regular file your user can read. A directory, a broken symbolic link, a symbolic link loop, a named pipe or a file your user cannot read at one of them stops the commands that look for the config file, even when another place holds a good one: `cocoon gen`, `cocoon gen workspace` and `cocoon lock` without `--config`, and the `cocoon plugin` commands (`cocoon plugin scaffold` only without `--plugins-dir`). The error names the place and says how to fix it, and the command exits with code 1. `cocoon init` checks the two places of the project only (the current directory, or its parent when run in `.cocoon`), and stops on them the same way.

## Commands that check the config

`cocoon gen`, `cocoon gen --check`, `cocoon gen workspace`, `cocoon lock` and `cocoon lock --check` all read the config file and the enabled plugins, and stop on the same mistakes in them, with any other flags too. This page says "`cocoon gen` and `cocoon lock` refuse it" for all of them.

The checks below also read files on the host, so not every command runs them:

| Check | `cocoon gen` | `cocoon gen --check` | `gen workspace`, `lock`, `lock --check` |
|---|---|---|---|
| What a [`[[container.skel]]`](#containerskel) `source` holds, and that it is there, your user can read it and all in it, and a symbolic link at the `source` itself or at a directory on the way to it is relative, with any `..` only at its start, and stays in the build context | yes | yes | no |
| What is at a [`[home_files]`](#home_files) entry in your home | yes | no | no |
| Whether your user can read and enter [`[certificates]`](#certificates)' `~/.cocoon/certs` | yes | no | no |

For these checks, the sections below write "`cocoon gen`, which reads the `source`" for `cocoon gen` and `cocoon gen --check`, and "`cocoon gen`" for `cocoon gen` alone, without `--check`.

## Section index

| Section | Required? | Purpose |
|---|---|---|
| `[workspace]` | optional | Generation-wide knobs (mount range, in-container workdir parent, Dev Container toggle) |
| `[container]` | **required** | Image identity (service name, username, image / version) |
| `[container.resources]` | optional | Compose resource limits |
| `[container.shell]` | optional | Login shell + per-shell rc injection |
| `[container.env]` | optional | Image environment variables (Dockerfile `ENV`) |
| `[container.hosts]` | optional | Extra `/etc/hosts` entries |
| `[container.dns]` | optional | Custom DNS resolvers and search domains |
| `[container.sysctls]` | optional | Kernel parameters |
| `[container.capabilities]` | optional | Linux capabilities to add / drop |
| `[container.security_opt]` | optional | Compose `security_opt` |
| `[container.sudo]` | optional | sudo password policy (`mode`) |
| `[[container.skel]]` | optional | Dotfiles seeded into `/etc/skel` |
| `[plugins]` | **required** | Enabled plugins (versions pinned inline in `enable`) |
| `[plugins.methods]` | optional | Per-plugin install-method selection |
| `[plugins.options]` | optional | Per-plugin subcomponent version knobs |
| `[lockfile]` | optional | Lock file settings (name, minimum release age) |
| `[apt]` | optional | Extra apt packages |
| `[apt.mirror]` | optional | Regional apt mirror |
| `[apt.proxy]` | optional | apt-get HTTP / HTTPS proxy |
| `[[apt.sources]]` | optional | Third-party apt repositories |
| `[dnf]` | optional | Extra dnf packages and the dnf proxy, on `amazonlinux` instead of `[apt]` |
| `[[dnf.repos]]` | optional | Third-party dnf repositories |
| `[ports]` | optional | Host port forwarding |
| `[volumes]` | optional | Named Docker volumes |
| `[env]` | optional | Container environment variables |
| `[[mounts]]` | optional | Extra host bind mounts |
| `[home_files]` | optional | Per-file bind mounts under `~/` |
| `[locale]` | optional | Timezone and language |
| `[certificates]` | optional | Opt into TLS auto-bake from `~/.cocoon/certs/` (default off) |
| `[dockerfile]` | optional | Custom Dockerfile fragments |
| `[services.<name>]` | optional | Sidecar services |
| `[devcontainer.*]` | optional | Pass-through fields for `devcontainer.json` |
| `[code_workspace]` | optional | The `.code-workspace` file `cocoon gen workspace` writes |

---

## `[workspace]`

Generation-wide knobs. All fields optional; defaults apply when omitted.

| Field | Type | Default | Description |
|---|---|---|---|
| `mount_root` | string | `"."` | `"."` mounts the project root; a chain of `".."` segments mounts an ancestor that many levels up (`".."` = parent so sibling repos are visible, `"../.."` = grandparent, …). Only `"."` or a pure `".."` chain is accepted. |
| `dir` | string | `"workspace"` | In-container workdir parent under `/home/<user>/`. Slashes allowed for nested paths (e.g. `"work/myproject"`). Useful when a tool like AWS SAM expects a specific in-container path. Allowed chars: `[A-Za-z0-9._+-]` per segment; no leading/trailing slash, no empty, `.` or `..` segments. The workspace mount follows the place rules of a [`[[mounts]]`](#mounts) `target`: `cocoon gen` and `cocoon lock` refuse a `dir` inside `~/.image-sync`, or at or inside a file in the image (`.bashrc`, `.profile`), as the image would not build. |
| `devcontainer` | bool | `true` | Emit `.devcontainer/devcontainer.json` for VS Code Reopen-in-Container. |
| `plugin_scripts` | string | `"files"` | Where `cocoon gen` puts the plugin install scripts. `"files"`: in `.devcontainer/plugins/`, so a diff of the Dockerfile and a diff of the scripts stay apart. `"inline"`: in the Dockerfile, which then builds without `plugins/`. The image is the same either way. |

```toml
[workspace]
mount_root = "."
dir = "workspace"
devcontainer = true
```

With `mount_root = "."` (default) the in-container path is `/home/<user>/<dir>/<service>`; with any parent mount (`".."`, `"../.."`, …) the mounted ancestor maps flat onto `/home/<user>/<dir>` and the project sits at its original depth beneath it. Use a deeper chain when the project is nested several levels down on the host but you still need its higher-level siblings visible — e.g. project root `…/org/workspace/app` with `mount_root = "../../.."` exposes the `org` parent.

---

## `[container]` (required)

Image identity. `service_name`, `username`, `image`, `image_version` are all required.

| Field | Type | Validation | Description |
|---|---|---|---|
| `service_name` | string | `^[a-z][a-z0-9_-]+$` (2 or more characters) | Compose `services:` key and `container_name`, which Compose refuses at one character. Used as `docker compose exec <service_name>`. |
| `username` | string | `^[a-z_][a-z0-9_-]*$` | Linux user created inside the container. The name of the base image's uid 1000 account (`ubuntu` on ubuntu:24.04, `node` on the node images) works too: that account is replaced. A name the image uses for another id (`root`, `daemon`, `users`) stops the build. |
| `image` | string | `debian` \| `ubuntu` \| `amazonlinux` \| `node` \| `python` \| `golang` \| `rust` | Base image for `FROM`, written **verbatim** as DockerHub's canonical image name — `golang` (not `go`) — so a reader can recreate the FROM line from the config file alone, with no cocoon-side alias resolution. |
| `image_version` | string | plain Docker tag: first character must be alnum or `_`; trailing characters add `.` / `-`; no slash, no colon | Image tag (e.g. `26.04`, `24-bookworm-slim`, `1.26-bookworm`). The table below is the curated suggestion list cocoon offers in `cocoon init`; **any well-formed tag the upstream registry publishes is accepted**, so you can pin a patch or new minor (e.g. `1.26.4-bookworm` the day it ships) without waiting for a cocoon release. `amazonlinux` takes only tags of 2023; see below the table. |
| `shared_image` | string | image name in lowercase, with no tag or digest | Image the team shares in a registry, such as `ghcr.io/<owner>/<name>`. The container starts from it instead of being built on each machine; see [below](#sharing-one-image-in-a-team). Unset: every machine builds its own. |
| `docker_socket` | bool | — | Mount `/var/run/docker.sock` for docker-in-docker. Pair with the `docker-cli` plugin so the container has a client to use it. To start another cocoon project from inside, see [below](#starting-another-project-from-inside-the-container). Default `false`. |
| `group_add` | `[]string` | each entry: group name (`^[a-z_][a-z0-9_-]*\$?$`), numeric GID or `device:<path>` | Supplementary groups the container user joins. Names and GIDs go to Compose `group_add:`. A group **name** must already exist in the image's `/etc/group`; a numeric GID needs no matching entry. `device:<path>` joins the group of a device that `devices` maps, looked up at start-up; see [below](#joining-a-devices-group). |
| `devices` | `[]string` | `HOST:CONTAINER[:rwm]`; both paths absolute | Host devices mapped into the container (Compose `devices:`), e.g. `/dev/dri` for GPU rendering. CDI device syntax is not supported. |
| `ipc` | string | `none` \| `host` \| `private` \| `shareable` \| `service:<name>` \| `container:<name>` | IPC namespace mode (Compose `ipc:`). `host` exposes a large shared-memory segment, often needed by ML workloads. |
| `gpus` | string | `all` | Request GPU access (Compose `gpus:`). Only the literal `all` is currently supported. |

**Suggested image / version pairs** (not exhaustive):

| `image` | `image_version` (suggestions) | FROM line emitted |
|---|---|---|
| `ubuntu` | `26.04`, `24.04`, `22.04` | `FROM ubuntu:<v>` |
| `debian` | `12`, `13` | `FROM debian:<v>` |
| `amazonlinux` | `2023` | `FROM amazonlinux:<v>` |
| `node` | `26-bookworm-slim`, `26-trixie-slim`, `24-bookworm-slim`, `24-trixie-slim` | `FROM node:<v>` |
| `python` | `3.14-slim-bookworm`, `3.14-slim-trixie` | `FROM python:<v>` |
| `golang` | `1.26-bookworm`, `1.26-trixie` | `FROM golang:<v>` |
| `rust` | `1.96-bookworm`, `1.96-trixie` | `FROM rust:<v>` |

`cocoon init` exposes these as **Tab-completion suggestions** on the version input — press Tab to cycle through them or type any other tag directly. `--image-version <tag>` accepts the same set on the non-interactive path. Validation only enforces the tag format (no slash, no colon) and, for `amazonlinux`, the release: `2023` or a dated tag of it such as `2023.12.20261219.0`. Other `amazonlinux` tags (`2`, `latest` and so on) are refused. Whether the tag actually exists in the upstream registry is left to `docker pull` at build time.

The built-in plugins work on every image. `amazonlinux` installs packages with dnf, so its extra packages go in [`[dnf]`](#dnf); every other image uses apt and [`[apt]`](#apt). `cocoon gen` and `cocoon lock` stop when the config file has the section of the other one. See [Amazon Linux 2023](#amazon-linux-2023) for what else differs. `ubuntu` pulls from Ubuntu archives (archive.ubuntu.com); the other apt images are Debian-based variants (bookworm or trixie) and pull from deb.debian.org. [`[apt.mirror]`](#aptmirror) rewrites the archive URLs listed for each image in `AptArchives` (see `internal/config/images.go`).

**Image vs plugin (mutually exclusive pairs):** picking a language-runtime image that overlaps with an existing cocoon plugin is rejected at validation time, because the plugin would either overwrite the base layer (go) or shadow it on `$PATH` (rust). Either drop the plugin from `[plugins].enable`, or switch to `image = "ubuntu"`, `"debian"` or `"amazonlinux"` and pin the version inline in the `enable` array (e.g. `"go=1.23.4"`).

| Picking `image = …` | …and enabling plugin | Outcome |
|---|---|---|
| `golang` | `go` | **rejected** — base already provides Go |
| `rust` | `rust` | **rejected** — base already provides Rust |
| `python` | `uv` | accepted — uv adds a binary, leaves Python alone |
| `node`, `python` | (no matching plugin) | n/a |

```toml
[container]
service_name = "myapp"
username = "dev"
image = "debian"
image_version = "12"

# Or pick a language-runtime image and skip the plugin entirely:
# image = "node"
# image_version = "24-bookworm-slim"

# group_add = ["audio", "device:/dev/dri/renderD128"]
# devices   = ["/dev/dri:/dev/dri"]
# ipc       = "host"
# gpus      = "all"
```

### Amazon Linux 2023

`image = "amazonlinux"` builds on Amazon Linux 2023. [`[dnf]`](#dnf) has a whole `cocoon.toml` to start from.

**Before you rebuild, pull the image:** `docker pull amazonlinux:2023`. The release of the base image decides which package versions dnf installs, so with an old image on your machine a rebuild installs the old packages again, without their security fixes. If `image_version` is a dated tag, pulling changes nothing: change it to a newer date.

What differs from the apt images:

| | apt images (Debian 12 where it depends on the release) | `amazonlinux` |
|---|---|---|
| Extra packages, proxy, repositories | [`[apt]`](#apt), [`[apt.proxy]`](#aptproxy), [`[[apt.sources]]`](#aptsources) | [`[dnf]`](#dnf) `packages` and `proxy`, [`[[dnf.repos]]`](#dnfrepos) |
| Mirror | [`[apt.mirror]`](#aptmirror) | no setting |
| `python3` | 3.11 | 3.9. For a newer one, add `python3.14` to `[dnf].packages` or use the `uv` plugin |
| glibc, `gcc` | 2.36, 12.2 | 2.34, 11.5. A binary that needs a newer glibc does not start |
| `/bin/sh` | dash | bash, so a `sh` script with bash-only syntax works here but fails on the other images |
| `yq` | the Python one | the Go one (v4), whose expressions are written differently |
| `fzf`, `fd-find`, `ncdu` | in the image's repositories | [in SPAL](#packages-amazon-linux-does-not-have), which you add yourself; `cocoon init` leaves them out of the package categories |
| Command that `fd-find` installs | `fdfind` | `fd` |
| `vi` | comes with `vim` | in `vim-minimal`; `vim-enhanced` alone brings only `vim` |
| `shasum`, and perl's `Digest::SHA` and `JSON::PP` | come with `git` | not there even with `git`. Use `sha256sum`, or add `perl-Digest-SHA` (`shasum` too) or `perl-JSON-PP` to `[dnf].packages` |
| `bat` | in the image's repositories | not available |
| zsh suggestions while you type (`zsh-autosuggestions`) | installed with `default = "zsh"` | not available; `cocoon gen` says so in a warning, and zsh works without them |
| Commands such as `openssl`, `passwd`, `chsh` and `pidof` | there | not there, unless a package you install needs one; add `openssl`, `passwd`, `util-linux-user` (`chsh`) or `procps-ng` (`pidof`) to `[dnf].packages` |
| Java of the `android-sdk` plugin | OpenJDK 17 | Amazon Corretto 21 |
| Mode of the user's home | 0755 | 0700 |
| umask of an interactive bash that is not a login shell | 0022 | 0002: new files are writable by the group |
| `LC_ALL` in an interactive shell that is not a login shell | the same value as `LANG` | empty; `LANG` has the value, so the language is the same |
| Mode of `/etc/shadow` | 0640 | 0400. The base image has 0000, with which `sudo` fails during the build on some hosts, such as Ubuntu with a `docker-container` builder. A scan that asks for 0000, such as one for the CIS benchmark, reports it |
| Merged CA file of [`[certificates]`](#certificates) | `/etc/ssl/certs/ca-certificates.crt` | `/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem` |

**Plugins by CPU.** All built-in plugins install on `amd64`. On `arm64` the same ones install as on the other images: `android-studio` and `flutter` do not, as their vendors publish nothing for it. CI does not build plugins on `amazonlinux` on `arm64`.

**How plugins install.** A plugin that installs with apt elsewhere installs with dnf here (`docker-cli` takes the rpms for Enterprise Linux 9, as Docker publishes none for Amazon Linux). There is nothing to choose: leave `[plugins.methods]` alone, as `docker-cli = "apt"` there stops `cocoon gen` and `cocoon lock`. So does a plugin of your own that does not say how it installs with dnf; see [Images that use dnf](plugins.md#images-that-use-dnf).

### Joining a device's group

Mapping a device with `devices` is not always enough for the container user to open it: a device such as `/dev/kvm` opens only for members of the group that owns it. That group's GID differs per host, so write `device:<path in the container>` in `group_add` and let the container look it up when it starts.

```toml
[container]
devices   = ["/dev/kvm:/dev/kvm"]
group_add = ["device:/dev/kvm"]
```

- No host GID ends up in `cocoon.toml` or the generated files, so machines with different GIDs can share `.devcontainer/`.
- The path must be the container side of a `devices` entry, or a path below it. With `devices = ["/dev/dri:/dev/dri"]` you can write `device:/dev/dri/renderD128`.
- A directory (`device:/dev/dri`) passes `cocoon gen` but is skipped at start-up. List the devices one by one.

In the cases below the container still starts, and the entrypoint logs one line. If the container is up but the device does not open, look at `docker logs <service_name>`.

| Log line | Meaning |
|---|---|
| `not a device node in the container` | A directory, or a path the container does not have. No group is added. |
| `its GID is 0` / `its GID is 65534` | The device belongs to root's group, or rootless Docker hides its GID. No group is added. If the user cannot open the device, give it a group of its own with a udev rule on the host, then recreate the container. |
| `its GID 44 is the group video in the container` | The container already has a group with that GID. The user joins it and **can now do everything that group may do**. |

### Starting another project from inside the container

With `docker_socket = true`, `docker compose` inside the container talks to the host's Docker daemon, and the daemon looks up every bind mount **on the host**. So another cocoon project starts from inside only when **its path is the same inside the container and on the host**. Otherwise `docker compose up` stops with `bind source path does not exist: <path>`.

For a project at `/home/alice/work/app` on the host, start it from a container whose own project is also directly under `/home/alice/work`, with:

```toml
[workspace]
mount_root = ".."
dir = "work"

[container]
username = "alice"
docker_socket = true
```

`~` and `${HOME}` in [`[home_files]`](#home_files) and [`[[mounts]]`](#mounts) then name the host's home too. If the paths cannot match (another username, a macOS `/Users/…` home), start the project on the host.

- [`[certificates]`](#certificates) is read by `docker compose` itself, not by the daemon: put the certificates in `~/.cocoon/certs/` of the container you start from.
- If you started a project this way with cocoon 0.20.2 or earlier, Docker may have created empty directories on the host at the container's paths. While they are there, the start does not stop and the workspace stays empty. On the host, check that such a directory is empty and delete it with `rmdir` (they belong to root, so use `sudo`).

### `[container.resources]`

Compose resource limits for the service. A field left out, or a string field left empty (`""`), takes the default in the table; `cpus` and `memory` left out are not written, so Docker does not limit them. A value you write must be above 0, except `-1` for `pids_limit` and 0 for `stop_grace_period`.

| Field | Type | Default | Notes |
|---|---|---|---|
| `shm_size` | string | `"1gb"` | A size Compose reads: a whole number of bytes, or a number with a unit `b`, `k`, `m`, `g`, `t` or `p`, such as `"2gb"` or `"512m"`. |
| `pids_limit` | int | `4096` | `-1` for no limit. |
| `stop_grace_period` | string | `"30s"` | A duration with only the units `h`, `m`, `s`, `ms`, `us` or `ns` (not `d` or `w`), such as `"1m30s"`; `"0s"` stops the container without waiting. |
| `cpus` | float | not set (no limit) | From `0.00001` (Docker sets no limit below it) to `3.4e38`, such as `2.0` or `0.5`. |
| `memory` | string | not set (no limit) | A size, as `shm_size`. Written as `mem_limit`. |
| `nofile_soft` | int | `65536` | At most `nofile_hard`. |
| `nofile_hard` | int | `1048576` | |

### `[container.shell]`

Login shell plus per-shell rc injection. Aliases / env are appended to the rc file inside the image at build time, as `alias k='v'` and `export K=V`. Env values are emitted with double-quote semantics — fully-safe values stay unquoted (`export EDITOR=vim`), anything else is wrapped in `"..."` — so `$HOME` / `$PATH` are expanded by the shell when the rc is sourced (e.g. `NPM_CONFIG_PREFIX = "$HOME/.local"` resolves to `/home/<user>/.local`). POSIX `$(cmd)` command substitution also expands. For a literal `$`, the value passed to the generator must contain `\$` — in TOML that's a basic string `"\\$RAW"` or a literal string `'\$RAW'` (a plain `"\$RAW"` is not a valid TOML escape). Alias bodies stay single-quoted because the shell re-parses them on invocation, so a `$1` / `$HOME` inside an alias still resolves at call time.

| Field | Type | Default | Notes |
|---|---|---|---|
| `default` | string | `"bash"` | `bash` or `zsh`. |
| `aliases` | inline table | — | Alias keys must match `^[a-zA-Z_][a-zA-Z0-9_-]*$`. |
| `env` | inline table | — | Env keys must match `^[A-Z_][A-Z0-9_]*$` (uppercase) and not be a name cocoon or the container user sets or a `COMPOSE_*` name (see [`[env]`](#env)). `PATH` and the names [`[locale]`](#locale) sets are fine here: they change only your shells. The image sets `LC_ALL`, which wins over the other `LC_*` names, so to change one of them set `LC_ALL = ""` too. |

```toml
[container.shell]
default = "bash"
aliases = { ll = "ls -lah", gs = "git status" }
env     = { EDITOR = "vim", PAGER = "less -R" }
```

> `EDITOR=vim` / `nano` requires the `text-editors` package category. `EDITOR=code` works when the container is launched from VS Code Dev Containers (which injects the `code` shim). `PAGER=less` requires the `utilities` package category.

`[container.shell]` is for project-level settings checked into the repo. For **per-user, container-rebuild-persistent** edits, the rc file also sources `~/.cocoon/.shellrc` on every shell start; that path is backed by a Docker named volume so edits survive `docker compose down && up --build` and are reset only by `docker compose down -v`. See ["Shell injection" in `architecture.md`](architecture.md#shell-injection) for how the rc file is composed at build time and how the in-container `~/.cocoon/` differs from the host's cocoon CLI working area.

#### Language-image PATH auto-injection

`cocoon init` offers — and defaults on for — an auto-injection into `[container.shell.env]` and [`[container.env]`](#containerenv) when you pick a language base image. Without it, the official image's package managers either (a) write user installs to root-owned `/usr/local/...` directories (`npm install -g`, `pip install`, failing with `EACCES` and — on python 3.11+ — PEP 668), (b) write them to a shared dir outside the user's volumes (`go install` → `/go/bin`, `cargo install` → `/usr/local/cargo/bin`), so they are gone when the container is recreated, or (c) place binaries in a writable user dir that is not on `PATH` (`pip install --user` → `$HOME/.local/bin`). The injection points each tool at a dir in the user's home when the image sends it elsewhere and extends `PATH` so the bin dir is reachable.

The bin dir goes on `PATH` in both tables, for different shells:

- `[container.shell.env]` prepends it in the interactive shell (the VS Code terminal, `docker exec -it … bash`), so a tool you upgrade yourself (`npm install -g npm`) wins over the image's copy.
- `[container.env]` appends it to the image `PATH`, so scripts, `bash -c`, `postCreateCommand` and `docker exec` find the tools you installed. It is appended because root sees it too: the system dirs stay first in root's `PATH`. In those shells the image's copy of a command wins over yours.

The interactive shell therefore lists the dir twice, which is harmless. A plugin that adds the same dir (uv, mise, rtk, claude-code and copilot-cli add `~/.local/bin`) puts it in the image `PATH` and the interactive shell once more, as cocoon does not merge plugin dirs with these tables' values. In a login shell (`bash -l`, `sh -l`, `su -`) the dir comes before the system dirs: `/etc/profile.d/cocoon-path.sh` puts the image's dirs back in front of the ones Debian's `/etc/profile` sets.

For `golang` and `rust`, `[container.env]` also sets the tool's install root (`GOPATH`, `CARGO_INSTALL_ROOT`) to a dir in the user's home that a named volume keeps. `go install` and `cargo install` then land there from every shell, scripts and `docker exec` included, and survive a rebuild; a script or Makefile that reads `$GOPATH` sees the same dir. Root sees these variables too: an install run as root writes root-owned files there, and the user's next install fails with permission denied once a dir it writes to is root's (for example, a root `go install` before the user's first one makes `~/go/bin` root's). Install these tools as the user; to repair, run `sudo chown -R "$(id -un)": ~/go` (or `~/.cargo`) in the container, or, without `sudo`, `docker exec -u root <container> chown -R <user>: /home/<user>/go` from the host.

npm's prefix is not an env var. For `node`, `cocoon init` also writes `.cocoon/skel/npmrc` (`prefix=${HOME}/.npm-global`) and a [`[[container.skel]]`](#containerskel) entry that copies it to the user's `~/.npmrc`. `npm install -g` then lands in `~/.npm-global` from every shell, scripts and `docker exec` included, while root reads only its own `~/.npmrc` and keeps the image's `/usr/local`. The `node` plugin writes the same line. `cocoon gen` and `cocoon lock` refuse `.npmrc` when it is in both this entry and [`[home_files]`](#home_files), as the mount always hides the image's file. To share the host's `~/.npmrc`, add `prefix=${HOME}/.npm-global` to the host file (the host's npm then uses it too) and delete the `[[container.skel]]` entry and `.cocoon/skel/npmrc`. With the `node` plugin, the shared file also hides the plugin's line: add the same line, or pass `--prefix ~/.npm-global`. npm expands `${HOME}` when it reads the file, so in a process without `HOME` (`env -u HOME`) the prefix is taken relative to the working directory.

The interactive prompt previews the exact keys / values before asking, and the generated blocks are preceded by self-documenting comment lines (added reason / removal consequence / coexist warning against the inline `env = { ... }` form, why `[container.env]` appends, and what the install root does for root) so the auto-added sections read correctly even months later. To drop it, re-run `cocoon init --force` and answer no, or pass `--image-path-fix=false`; `--image-path-fix` turns it on without the prompt for scripted runs (either way, `--image` must be `node`, `python`, `golang` or `rust`, the images the fix is for).

| `[container].image` | `[container.shell.env]` entries auto-added | `[container.env]` entries auto-added |
|---|---|---|
| `node` | `PATH = "$HOME/.npm-global/bin:$PATH"` (plus the `~/.npmrc` above) | `PATH = "$PATH:/home/${USERNAME}/.npm-global/bin"` |
| `python` | `PATH = "$HOME/.local/bin:$PATH"` | `PATH = "$PATH:/home/${USERNAME}/.local/bin"` |
| `golang` | `PATH = "$HOME/go/bin:$PATH"` | `GOPATH = "/home/${USERNAME}/go"`, `PATH = "$PATH:/home/${USERNAME}/go/bin"` |
| `rust` | `PATH = "$HOME/.cargo/bin:$PATH"` | `CARGO_INSTALL_ROOT = "/home/${USERNAME}/.cargo"`, `PATH = "$PATH:/home/${USERNAME}/.cargo/bin"` |

`ubuntu`, `debian` and `amazonlinux` do not surface the prompt — they have no language runtime to fix up. `rust` sets `CARGO_INSTALL_ROOT` rather than `CARGO_HOME`: rustup updates itself in `$CARGO_HOME/bin`, so `CARGO_HOME` stays the image's `/usr/local/cargo`, with rustup and `cargo build`'s registry cache (not in a volume, so a rebuild empties the cache). Only `cargo install`'s output goes to `~/.cargo`.

> **Inline `env = { ... }` and `[container.shell.env]` cannot coexist.** TOML treats them as conflicting definitions of the same `env` key under `[container.shell]`, so `cocoon gen` and `cocoon lock` refuse the file (`toml: key env should be a table, not a value`). Once the auto-injected subsection is present, append further env keys *inside* that subsection rather than uncommenting the inline-form hint above. The generated config file carries the same warning in two places (the `[container.shell]` env example block and the auto-comment above the auto-injected subsection) so the constraint stays visible whichever block you edit first.

Enabling the matching cocoon plugin (`node` / `go` / `rust`) for the same image is already rejected as a conflict, so the auto-injection only ever pairs with images you are using *without* the cocoon plugin overlay.

### `[container.env]`

Environment variables baked into the image as one Dockerfile `ENV` (keys sorted), written after the plugin installs. Every process in the container sees them — non-interactive shells, `docker exec`, and root included.

```toml
[container.env]
PATH = "$PATH:/home/${USERNAME}/tools/bin"
TOOL_HOME = "/opt/tool"
```

The build expands `$VAR` / `${VAR}` from the image's earlier `ENV` and `ARG` (`$PATH`, `${USERNAME}`) and runs nothing, so these are rejected with a hint:

- Keys: not matching `^[A-Za-z_][A-Za-z0-9_]*$`; the names [`[env]`](#env) refuses, `PATH` aside: `HOME`, `USER`, `USERNAME`, `CONTAINER_SERVICE_NAME`, `COCOON_*` and `COMPOSE_*` (`USERNAME` is also the build argument that the later `USER`, `WORKDIR` and `RUN` steps read), and `TZ`, `LANG`, `LANGUAGE` and `LC_*`, which [`[locale]`](#locale) sets.
- `$HOME` / `$USER` (also `${HOME}`, `${USER}`): empty during the build. Write `/home/${USERNAME}` / `${USERNAME}`. Longer names such as `$HOMEBREW_PREFIX` and `$USERNAME` are fine.
- `$(cmd)` and backticks: not run; the text would stay literal.
- `~` at the start or after a `:`: not expanded.
- `${...}` other than `${NAME}`, `${NAME:-word}` and `${NAME:+word}`, or one without its closing `}`: the build fails on it.
- `"`, `\`, and control characters other than tab (newline, carriage return, NUL, …): they would break the quoted `ENV` line or the build.
- A `PATH` without `$PATH` / `${PATH}`: it would replace the image `PATH`, so the later build steps and the entrypoint could not find their commands. Write `"$PATH:<dir>"`.

**Root sees these too.** Append dirs the container user can write to (`"$PATH:<dir>"`); prepending one puts it before the system dirs in root's `PATH`, so a file the user drops there would run in place of a system command for root.

Plugin dirs follow the same line: they are appended behind the image's `PATH` and put in front in interactive shells and in bash and sh login shells (see [Plugin directories on `PATH`](plugins.md#plugin-directories-on-path)). In a non-interactive shell a command the image also has wins over the plugin's, for example a language image's `node` over the one proto or mise installed, or a `java` from apt or dnf over mise's. To have the plugin's win there, run the command from an interactive or login shell (`bash -lc`), call it by its full path, or prepend its dir here (`PATH = "/home/${USERNAME}/.proto/shims:$PATH"`) accepting the root caveat above. Root still runs a plugin's command whose name no system dir has (`adb`, `flutter`, `cargo`, `uv`, mise's shims) from a dir the user can write.

**Which env table to use:**

| Table | Set in | Seen by | `$HOME` | Use for |
|---|---|---|---|---|
| [`[env]`](#env) | Compose `environment:` | every process, at run time | the host's (Docker Compose fills in `$VAR` / `${VAR}` [each time it runs](#env)) | secrets and host values |
| `[container.env]` | Dockerfile `ENV` | every process (the build steps after it, and root too) | rejected — write `/home/${USERNAME}` | image-wide settings such as an appended `PATH` |
| [`[container.shell.env]`](#containershell) | the login shell's rc file | interactive shells | expanded | user-only settings: install prefixes, a prepended `PATH`, editor and pager |

**`su -` and `sudo -i`.** Both start the user's login shell from a clean environment. At each start the entrypoint saves the container's environment, as `docker exec` sees it (`[env]`, `[container.env]`, the plugins' `[install.env]`, the locale and the base image's `ENV`), to `/run/cocoon/`, readable only by the container user. The user's login shell (bash or zsh) sets them before it reads `~/.profile` or the rc files, also over a value PAM or `/etc/profile` gave (Ubuntu's `LANG`), so `su - <user>` and `sudo -i -u <user>` see the same values as `docker exec -u <user>`, and your own settings still win. Names the shell owns (`UID`, `PPID`) keep the shell's value. Root's login shell does not get them, and a container started as the user (Compose `user:`, `docker run --user`) skips the entrypoint's root step and saves nothing. The generated Compose file mounts a tmpfs on `/run/cocoon`; an image started without it (`docker run`) keeps the saved values, `[env]` secrets included, in the container's writable layer.

### `[container.hosts]`

Extra `/etc/hosts` entries. Keys are hostnames (RFC 1123); values are IPv4 / IPv6 addresses or the literal `"host-gateway"` (resolves to the host machine).

```toml
[container.hosts]
"db.local"     = "host-gateway"
"corp.example" = "10.0.0.42"
```

### `[container.dns]`

Custom DNS configuration.

| Field | Type | Notes |
|---|---|---|
| `servers` | array of strings | Validated as IPv4 / IPv6. |
| `search` | array of strings | Validated as RFC 1123 hostnames. |

### `[container.sysctls]`

Kernel parameters passed verbatim to Compose. Keys match `^[a-z][a-z0-9._-]*$`; values may be int or string.

```toml
[container.sysctls]
"vm.max_map_count" = 262144
```

### `[container.capabilities]`

Linux capability changes. Names are uppercase without the `CAP_` prefix.

```toml
[container.capabilities]
add  = ["SYS_PTRACE"]
drop = ["AUDIT_WRITE"]
```

### `[container.security_opt]`

| Field | Type | Notes |
|---|---|---|
| `seccomp` | string | `"unconfined"`, or the path of a profile file as seen from `.devcontainer/` (e.g. [for Chrome](plugins.md#running-chrome-in-the-container)). Must be non-empty if set. |
| `apparmor` | string | Same. |
| `no_new_privileges` | bool | Block setuid privilege escalation. |

> **Note:** `no_new_privileges = true` blocks **all** setuid privilege
> escalation, including `sudo`. cocoon's generated image installs `sudo` and
> grants the container user passwordless sudo — plugin install steps use
> `sudo -u` and `cocoon exec` relies on it — so enabling this makes `sudo`
> inside the running container a silent no-op. Leave it unset unless your
> workflow never needs runtime privilege escalation.
>
> `cocoon init --sudo none` presets this block to `no_new_privileges = true`. The
> intended use is **running untrusted code or AI agents inside the container**:
> a compromised process cannot escalate to root via `sudo`. UID/GID/DOCKER_GID
> remapping is unaffected — the entrypoint performs it as root before dropping
> privileges — so only post-startup manual `sudo` stops working. When you do
> need root in a hardened container, get it from the host with
> `docker exec -u root -it <container> su -` (an in-container process has no
> such path without the docker socket). Go through `su -`: root's `PATH` in
> `docker exec` ends with the plugins' directories, some of which the user can
> write (see [Plugin directories on `PATH`](plugins.md#plugin-directories-on-path)).
> `su -`, `sudo -i` and `sudo` leave them out; `bash -l` keeps them on Ubuntu and Amazon Linux.

### Sharing one image in a team

With `shared_image`, CI builds the image once and everyone starts the container from it, in VS Code and with `manage.sh up`, without building it on their own machine.

```toml
[container]
service_name = "app"
username = "dev"
image = "debian"
image_version = "13"
shared_image = "ghcr.io/<owner>/<name>" # no tag: cocoon gen adds it
```

**The tag.** `cocoon gen` computes it from what the image is built from: the Dockerfile, the entrypoint, the plugins' install scripts, the build arguments, and the files of [`[[container.skel]]`](#containerskel) with their execute permission. A setting that changes one of them gives a new tag, so an old image never passes for a new config's. `[ports]`, `[env]`, `[container.resources]` and `[devcontainer]` do not change it; a mount or a volume below the home does, as the image holds its directory. The whole name goes into `docker-compose.yml` and, as `SHARED_IMAGE`, into `.env`. Commit `.devcontainer/` so that everyone, CI included, has the same tag. If you do run `cocoon gen` on several machines, use the same cocoon version, as another one may give another tag. The name of the project directory does not change the tag, but it is in `.env` as `COMPOSE_PROJECT_NAME`, so `cocoon gen --check` fails in a directory with another name.

**Getting the image.** `manage.sh prepare` runs before the container starts: VS Code runs it through the generated `initializeCommand`, and `manage.sh up` runs it first.

| The image | What happens |
|---|---|
| is on this machine | The container starts. Nothing is downloaded, so it works offline. |
| is in the registry | It is pulled. |
| is not in the registry yet (this tag) | It is built on this machine. This is what happens right after you change the config. It stays on this machine; cocoon never pushes. |
| is refused by the registry | It stops and names the `docker login` to run. ghcr.io also answers this way when the package does not exist at all. |
| cannot be reached, or fails in another way | It stops and shows Docker's error. |
| is not made for this machine's CPU | It stops. Build it with `./.devcontainer/manage.sh build`, then start again. |

It also stops when a container from before is there, since that one would keep the old image. If you set your own `initializeCommand` under [`[devcontainer]`](#devcontainer), it replaces the generated one: add `./.devcontainer/manage.sh prepare` to it. Without it, Dev Containers still pulls the image, but does not build one that the registry does not have.

**After the config changed.** When you take in a change that gave a new tag, run "Rebuild Container" in VS Code: opening alone gets the new image but keeps the container made from the old one. `manage.sh up` recreates the container by itself.

**First use.** Each person logs in once. For ghcr.io, make a personal access token (classic) with the `read:packages` scope and give it as the password to `docker login ghcr.io -u <your GitHub name>`.

**Building and pushing in CI.** The build section is in a file of its own, `docker-compose.build.yml`, because Dev Containers builds whenever the compose file has one. Lay both files together to build:

```bash
cocoon gen --check # a forgotten gen would leave the old tag
cd .devcontainer
image="$(sed -n 's/^SHARED_IMAGE=//p' .env)"
docker buildx create --use --driver docker-container
docker buildx bake --allow=fs.read=.. \
  -f docker-compose.yml -f docker-compose.build.yml --push <service_name>
```

Skip the build when `docker buildx imagetools inspect "$image"` finds the tag. Push from pull requests too: then the image is there by the time the change is merged. The image needs no secret: with [`[container.sudo]`](#containersudo) `mode = "password"`, the password is set when the container starts.

**Building here.** `manage.sh build` and `rebuild` build on this machine under the shared tag, and the container then runs that image. To go back to the shared one, run `./.devcontainer/manage.sh clean image` and start the container again. `clean image` and `clean` remove the image of the current tag, not those of earlier tags, and stop with Docker's error when another container uses it, such as that of a second checkout.

**Limits.**

- A file that a [`[dockerfile]`](#dockerfile) fragment copies by itself, and `.dockerignore`, are not in the tag: after changing one, change the fragment too (a comment is enough).
- In a directory that is a [`[[container.skel]]`](#containerskel) `source`, every file counts for the tag, also one git does not track, such as `.DS_Store`. A tag made with such a file differs from the one CI computes, and `cocoon gen --check` fails there: delete the file and run `cocoon gen` again. For the same reason, do not put `.devcontainer` in a `source`: it holds the last tag, so each `cocoon gen` would make a new one.
- While the tag stays the same, the image keeps what it was built with: the distribution's packages, and plugins with neither a pinned version nor a `cocoon.lock` entry.
- `shared_image` cannot be combined with [`[certificates]`](#certificates) `enable = true`, which builds each host's own CA files into the image.

Removing `shared_image` goes back to building on each machine; `cocoon gen` then deletes the `docker-compose.build.yml` it wrote.

### `[container.sudo]`

| Field | Type | Notes |
|---|---|---|
| `mode` | string | `"nopasswd"` (default) or `"password"`. |

Selects the sudoers policy baked into the image. `"nopasswd"` (or omitting the
section) grants passwordless sudo. `"password"` makes `sudo` require a password.

With `mode = "password"`, the password is read from `.devcontainer/.env.local`
— the line `SUDO_PASSWORD=<your-password>` — **each time the container starts**.
Compose mounts the file into the container as a secret and the entrypoint sets
the password from it. The image holds no password, neither the plaintext nor a
hash, so it can be built without the file; the container environment and
`docker inspect` do not show the password either. To change it, edit the file
and restart the container.

**When the file has no usable `SUDO_PASSWORD` line, `sudo` refuses every
password** — password mode never silently falls back to passwordless. When the
file itself is missing, compose does not start the container. Do not drop
`DAC_OVERRIDE` in [`[container.capabilities]`](#containercapabilities): without it
the entrypoint cannot read a file only you may read, and `sudo` refuses. `cocoon gen` warns when
`.env.local` is missing or empty, and `./.devcontainer/manage.sh prepare` stops
with the line to write; `manage.sh up` and `rebuild` run it first, and VS Code
runs it through the generated `initializeCommand`. If you set your own
`initializeCommand` under [`[devcontainer]`](#devcontainer), it replaces the generated one: add
`./.devcontainer/manage.sh prepare` to it to keep the check.

`cocoon gen` also writes a `.devcontainer/.gitignore` that excludes
`.env.local`. The file is host-local, so each developer creates their own;
`cocoon init --sudo password` writes it for you interactively (mode 0600).

`mode = "password"` is mutually exclusive with `[container.security_opt]
no_new_privileges = true` (the latter blocks setuid escalation, so the password
could never be used); `cocoon gen` and `cocoon lock` refuse the combination. To
disable sudo entirely, use `no_new_privileges` instead — there is no `mode = "none"`. If you
later switch away from password mode, delete the now-unused
`.devcontainer/.gitignore` by hand (cocoon stops regenerating it but does not
remove it).

### `[[container.skel]]`

Dotfiles seeded into the new user's home via `/etc/skel`. Repeatable.

| Field | Type | Validation |
|---|---|---|
| `source` | string | Relative to the build context: the project root, or the output directory with `cocoon gen --output`. Each segment made only of `[A-Za-z0-9._+-]`, with no leading `/` or `-` and no empty, `.` or `..` segment. The image build reads the build context as `/`, so a symbolic link at the `source` itself or at a directory on the way to it from the build context must be relative, with any `..` only at its start, and never lead above the build context; otherwise the build follows it elsewhere than your system does. `cocoon gen`, which reads the `source`, stops when it does not exist, your user cannot read it or something in it, or a link there is not such a link. |
| `target` | string | `/etc/skel`-relative; same rules, and no trailing `/`. |

Both paths go unquoted into the generated Dockerfile `COPY` line, where `$`, wildcards (`*`, `?`) and quotes change what is copied, so `cocoon gen` and `cocoon lock` refuse any character outside that set. To seed a file whose name has one, put it in a directory and name the directory as `source`: the names inside it are not checked.

```toml
[[container.skel]]
source = ".cocoon/skel/example.bashrc"
target = ".bashrc"
```

A bind mount ([`[[mounts]]`](#mounts), [`[home_files]`](#home_files) or the workspace) at an entry's `target` or one of its parent directories always hides the file, so `cocoon gen` and `cocoon lock` refuse it. `cocoon gen`, which reads the `source`, also refuses what a file at the `target` cannot take: a mount inside it, and a [`[volumes]`](#volumes) value or a plugin's volume at it (a volume is a directory). For a file a `source` directory puts, it refuses any mount at or inside it: a bind, a `[volumes]` value or a plugin's volume.

A `target` cannot go where the image would not build. `cocoon gen` and `cocoon lock` refuse one inside the login shell's rc file or a file `/etc/skel` gives every home (`.bashrc/x`, `.profile/x`; on `amazonlinux`, `.bash_profile/x` instead of `.profile/x`), and one at or inside `~/.image-sync`. `cocoon gen`, which reads the `source`, also refuses a directory `source` whose `target` is such a file or another entry's file, a `target` inside another entry's file (`.a/b` under a file `.a`), and a file `source` whose `target` is `~/.local`, `~/.cocoon` or a directory another entry's `source` puts (`.sdd/sub` where a directory `.sdd` has `sub/`). A directory at `~/.local` or `~/.cocoon` is fine, as is a file at the rc file or a file `/etc/skel` gives: it takes the place of the image's.

A named volume there (a [`[volumes]`](#volumes) entry, a plugin's volume such as starship's `~/.config`, or `~/.cocoon`) gets the file only on the first start: Docker fills a named volume from the image only while the volume is empty, so a changed file reaches the container only once the volume is removed (`.devcontainer/manage.sh clean volumes`, which deletes its data). `cocoon gen` warns about it. Below `~/.local` and the plugin volumes cocoon refreshes from the image, a rebuild brings the file each time. To have every rebuild bring it, put the `target` outside the volume.

---

## `[plugins]` (required)

| Field | Type | Validation |
|---|---|---|
| `enable` | array of strings | Each element is `"<id>"` or `"<id>=<version>"`. The id must match `^[a-z][a-z0-9-]*$`. Duplicate ids rejected. An id that no layer (project `.cocoon/plugins/<id>/`, user `~/.cocoon/plugins/<id>/`, built-in) has a `plugin.toml` for stops `cocoon gen` and `cocoon lock`. **Array order is the install order** (preserved). |

`enable` is both the activation list and the version-pin list — the version is
spelled inline after `=`, on the same element as the id. Each element is one of:

| Element form | Meaning |
|---|---|
| `"<id>"` | Enable, unpinned. Resolves to the upstream latest; `cocoon lock` freezes it to a concrete version. |
| `"<id>=<version>"` | Exact pin. The version is **bare** (e.g. `"go=1.23.4"`, not `"go==1.23.4"`). The install script receives it via `$PIN`. |

Nothing else is accepted. Each of these stops `cocoon gen` and `cocoon lock` with an
error that says what is wrong:
`"<id>=latest"` and `"<id>=*"` (write `"<id>"`), range operators (`>=`, `^`,
`~`, `<`, …), a second `=`, and spaces anywhere in the element.

```toml
[plugins]
enable = [
    "go=1.23.4",       # exact pin
    "uv",              # unpinned: the latest, frozen by cocoon lock
    "github-cli",
]
```

Run `cocoon plugin list` to see every available plugin (embedded + user / project overlays).

A few plugins have no "latest" that cocoon can resolve to a reproducible
version (`aws-cli`, `zig` — see [`cocoon lock`](commands.md#sourceless-plugins));
`cocoon lock` skips these when the element has no version (the build then
resolves the latest non-reproducibly), so pin an exact version in the `enable` array (e.g.
`"aws-cli=2.34.48"`) when you need a reproducible build.

Checksums do **not** live in the config file. Per-arch SHA256 checksums are
recorded in a `cocoon.lock` file by `cocoon lock`, which also resolves any
element without a version to a concrete version. When no checksum has been recorded yet,
most install scripts still verify the download against the checksum the upstream
publishes with the release (trust-on-first-use); the others download it without
verification, and `cocoon gen` warns about them when you pin a version. Plugins with `verify = "pgp"`
(e.g. `aws-cli`) verify downloads against a bundled signature and never carry a
checksum.

### `[plugins.methods]`

Pick the install method for plugins that declare more than one
`[install.methods]` entry. Each key is a plugin id in `[plugins].enable` and
each value is the method name; plugins absent here use their `default_method`.
A key missing from `[plugins].enable`, or a method the plugin does not declare
under `[install.methods]`, stops `cocoon gen` and `cocoon lock`.

```toml
[plugins.methods]
rtk = "binary"
```

See [Multiple install methods](plugins.md#multiple-install-methods-installmethods)
for how a plugin declares methods.

### `[plugins.options]`

Per-plugin side table for the **subcomponent version knobs** a plugin declares
under `[install.extra_versions]` (run `cocoon plugin show <id>` to see them).
It carries **only** those extra knobs — the plugin's own version stays in the
`enable` array, not here. android-sdk is the motivating example: `cmdline-tools`
is pinned in `enable` (`"android-sdk=14742923"`), while `api_level` /
`build_tools` are selected here (which parts of the SDK stay the same from build
to build: [`android-sdk`](plugins.md#catalog-tour)):

```toml
[plugins]
enable = [
    "android-sdk=14742923",   # the cmdline-tools version
]

[plugins.options]
android-sdk = { api_level = "36", build_tools = "36.0.0" }
```

Each key is a plugin id in `[plugins].enable` (a key missing from it stops
`cocoon gen` and `cocoon lock`), and each value is an inline table. Only keys
the plugin declares under `[install.extra_versions]` are accepted — an unknown key (a typo, or a
declaration removed upstream) stops `cocoon gen` and `cocoon lock` instead of silently
falling back to the default.

A knob the plugin declares as a **list** takes an array of strings instead of a
single value. android-sdk's `extra_packages` adds arbitrary `sdkmanager`
packages on top of the baseline platform-tools / platform / build-tools — the
emulator and a system image, say:

```toml
[plugins.options]
android-sdk = { api_level = "36", build_tools = "36.0.0", extra_packages = [
    "emulator",
    "system-images;android-36;google_apis;x86_64",
] }
```

Elements are joined with a single space on the way to the install script, so
each one must be a single token: an empty or whitespace-containing element is
rejected. An array written for a key the plugin declares as a single value
(`api_level = ["36", "37"]`) is rejected too.

From command-line tools 24.0, `sdkmanager` runs the Android CLI. When you run
`sdkmanager` in the container, the Android CLI downloads itself (about 275MB)
into `~/.android` on its first run and sends usage metrics. To install
packages without sending them, run
`android --no-metrics sdk install <package>` instead. The image build passes
`--no-metrics` itself and leaves nothing in root's `~/.android`.

**Manual checksums.** Per-arch checksums normally live in `cocoon.lock`, recorded
by `cocoon lock` (with `--download` when the upstream publishes none). You may
also write one here by hand, for instance to require a value you checked
yourself. A hand-written checksum wins over the one in `cocoon.lock`, and
`cocoon lock` does not look that one up:

```toml
[plugins.options]
codex = { checksum_amd64 = "<64-hex>", checksum_arm64 = "<64-hex>" }
```

A plugin that declares `[metadata].arches` needs only the checksums of those
architectures (`android-studio = { checksum_amd64 = "<64-hex>" }`). A plugin that
declares `shared_checksum` downloads one file for every architecture and needs
one checksum (`android-sdk = { checksum_amd64 = "<64-hex>" }`).

`flutter`, `zig` and `android-studio` need no hand-recorded checksum either:
`cocoon lock` records the one their upstream lists for the version. Write
one for a version the list does not have, which stops `cocoon lock` otherwise.

A `checksum_*` value must be 64 lowercase hex characters, and goes with one
version: update it when you change the pin. Setting one is rejected for a
`verify = "pgp"` plugin (which verifies a signature in-script) and for a plugin whose install method is
`installer`, `apt` or `dnf` (which installs via an upstream script, apt-get or dnf and never
consumes `$CHECKSUM_*`). Override values follow the same character
rules as the inline version: no `"`, `\`, `\n`, `\r`, `$`, or backtick, since
each flows into the Dockerfile RUN-prefix `KEY="..."` env pair. See the
[plugin authoring guide](plugins.md) for how a plugin declares these.

---

## `[lockfile]`

Optional. Settings of the lock file, which `cocoon lock` writes and
`cocoon gen` reads in the directory of the discovered config file.

| Field | Type | Default | Description |
|---|---|---|---|
| `name` | string | `cocoon.lock` | Lock file basename. Must be a single filename of `[A-Za-z0-9._-]` that ends in `.lock`, in any letter case (`deps.lock`, `Deps.LOCK`) — no `/` (so the lock always lands next to the config file), and not `.` / `..`. Ending in `.lock` keeps the lock off your config file, the `<name>.code-workspace` file that `cocoon gen workspace` writes, and the `.cocoon` and `.devcontainer` directories, as none of them ends in `.lock`. The answer does not depend on the host, so `Cocoon.toml`, which a file system that ignores case (the macOS default) takes for your config file, is refused on Linux too. |
| `min_release_age_days` | integer | no limit | How many days ago a version must have been published for `cocoon lock` to take it for a plugin without a pinned version: 1 to 365. See [below](#min_release_age_days). |

```toml
[lockfile]
name = "deps.lock"
min_release_age_days = 7
```

Omit `name` to keep the default `cocoon.lock`. The name is not part of the
lock's `inputs_hash`, so changing it does not make the lock out of date for
`cocoon gen` or `cocoon lock --check`. Rename the file along with it, as every
command looks only for the file of the new name: otherwise `cocoon gen` finds
no lock and builds without it, `cocoon gen --locked` and `cocoon lock --check`
stop because the lock is missing, and `cocoon lock` writes a new lock, choosing
a version again for every plugin without a pinned version. cocoon leaves the file of the old name as it is.

### `min_release_age_days`

A release that an attacker publishes with a stolen account is often found and
taken back within days. With `min_release_age_days = 7`, `cocoon lock` and
`cocoon lock --upgrade` take for a plugin without a pinned version the newest version published at least
7 days (7 × 24 hours) ago:

```text
Locked uv 0.13.13 (the latest, 0.13.17, was published on 2026-12-16, less than 7 day(s) ago)
```

`cocoon lock` chooses a version for a plugin without a pinned version when it is not in the
lock yet, when its entry in the lock was locked from a pin (you went from
`"uv=0.13.17"` back to `"uv"`), and with `--upgrade`. Otherwise it keeps the
entry without looking at the dates. To choose, it compares the newest version
published at least the days ago (the aged version), the upstream's latest
version, and the version in the lock. A version in the lock above the
upstream's latest (one the upstream took back) counts as none.

| Aged version | Version in the lock | `cocoon lock` |
|---|---|---|
| is the latest | any | locks the latest |
| below the latest | newer than the aged version | keeps the locked one and warns |
| below the latest | none, or not newer than the aged version | locks the aged version |
| none, or the upstream does not tell when its latest was published | locked without a pin | keeps the locked one and warns |
| none, or the upstream does not tell when its latest was published | none, or locked from a pin | stops, and leaves the lock file as it is: set a version in `[plugins].enable` |

The upstream does not tell the date for a plugin of your own that does not
[declare it](plugins.md#versioned-plugins-version_capable--true).

To take a fix before the days have passed, pin it: `"uv=0.13.17"`. A pin is never
checked. When you go back to `"uv"`, the next `cocoon lock` chooses by the table,
with the pinned version as the one in the lock: it keeps the pin while no newer
version is old enough, and locks an older one only when the upstream took the pin
back. It stops while no version at all is old enough, so keep the pin until then.
Once it keeps or locks a version, the entry counts as locked without a pin: a
later `cocoon lock` keeps it without looking at the dates, so run
`cocoon lock --upgrade` (`cocoon lock --upgrade uv` for this plugin only) to move
to a newer version once one is old enough.

The setting is not part of `inputs_hash`, and a version already in the lock stays.
To choose those again too, delete the lock file and run `cocoon lock`.

It asks the GitHub API more often: once or twice more for most plugins whose latest
version is too new, and for codex up to 9 times with 30 days. Set `GITHUB_TOKEN` if you
enable many plugins; without it the API allows 60 requests per hour.

What it does not cover:

- Versions you pin, and versions already in the lock.
- What is installed without the lock: plugins that cannot be locked (such as
  `claude-code` and `rust`), apt and dnf packages, and plugins without a pinned version when you run
  `cocoon gen` without a lock. The build takes the newest.
- An attack nobody notices within the days you set.
- A wrong clock: the age is counted from the clock of the machine, so one that is
  ahead lets a newer version through.
- Dates are what the upstream says. For GitHub releases, `go`, `dart` and `android-sdk`, a file replaced
  after the release counts as new. `kubectl`, `terraform`, `session-manager-plugin` and
  `cocoon` are downloaded from elsewhere, and only their GitHub release is checked,
  so a file replaced there is not noticed. Nor is a changed entry in the lists
  `android-studio` and `flutter` read their versions, dates and checksums from.

---

## `[apt]`

For the images that install packages with apt: all but `amazonlinux`, which takes [`[dnf]`](#dnf).

| Field | Type | Description |
|---|---|---|
| `packages` | array of strings | Extra Debian packages installed on top of cocoon's minimal base + selected init categories. Each entry is `name[:arch][=version\|/release]` with a lowercase Debian name (`^[a-z0-9][a-z0-9+.-]+$`). Surrounding whitespace is trimmed; whitespace inside a name, shell characters, and apt-get options are rejected. List fallbacks for a package that is named differently per image as `"a \| b"` (see below). |

#### Alternatives (`"a | b"`)

Some libraries are renamed between releases (e.g. the 64-bit `time_t` transition turned `libasound2` into `libasound2t64` on Debian 13 / Ubuntu 24.04), so no single name installs on every supported image. Write the candidates in one entry, separated by `|`:

```toml
[apt]
packages = ["libasound2t64 | libasound2", "fonts-noto-cjk"]
```

- Candidates are tried left to right at build time with `apt-get install -s`; the first installable one is installed and printed to the build log (`cocoon: apt alternative -> …`). A virtual package with a single provider counts as installable.
- If none is installable, the build stops with an error naming the candidates.
- Whitespace around `|` is optional. An empty candidate (`"a |"`, `"a || b"`) is rejected.
- The same syntax works in a plugin's `plugin.toml` `[apt].packages`.
- Deduplication treats a group as one entry: identical groups (ignoring spacing) collapse, but a candidate inside a group is not compared with single-name entries, and the base-package redundancy warning does not fire for groups.
- A layer without any group renders exactly as before.

### `[apt.mirror]`

| Field | Type | Validation |
|---|---|---|
| `url` | string | Must start with `http://` or `https://`. May not contain whitespace, `'`, `|`, `&`, or `\` (to avoid sed corruption in the generated Dockerfile). |

On the Debian-based images, security updates still come from `http://deb.debian.org/debian-security`: Debian mirrors do not carry them under the same URL. On `ubuntu`, they come from the mirror too.

### `[apt.proxy]`

| Field | Type | Notes |
|---|---|---|
| `http` | string | Validated as `http://` or `https://`. |
| `https` | string | Same. |

### `[[apt.sources]]`

Third-party apt repositories with signed-by GPG keys. The key is fetched from `key_url` and dearmored under `/etc/apt/keyrings/`.

| Field | Type | Notes |
|---|---|---|
| `name` | string | Pattern `^[a-z][a-z0-9-]*$`. Must be unique. |
| `suite` | string | Pattern `^[a-z][a-z0-9._-]*$`. |
| `components` | array of strings | At least one entry; pattern `^[a-z][a-z0-9_-]*$` per entry. |
| `url` | string | `http://` or `https://`. |
| `key_url` | string | `http://` or `https://`. |
| `arch` | string | `amd64` \| `arm64` \| `i386` \| `armhf` \| `ppc64el` \| `s390x` (optional). |

---

## `[dnf]`

For `image = "amazonlinux"`, which installs packages with dnf. Write package names as dnf knows them, which often differ from Debian's (`xz`, not `xz-utils`).

| Field | Type | Description |
|---|---|---|
| `packages` | array of strings | Extra packages installed on top of cocoon's minimal base + selected init categories. Each entry is a package name, with a version if you like: `"jq"`, `"python3.14"`, `"nginx-1.31.11"`. Options, groups (`@…`), paths, URLs and globs are rejected. |
| `proxy` | string | Proxy for dnf, for HTTP and HTTPS alike. `http://` or `https://`. Written to `/etc/dnf/dnf.conf`, so `dnf` in the running container uses it too. |
| `repo_packages` | array of strings | Packages that add a repository, such as `spal-release`. Installed after `[[dnf.repos]]` and before `packages`, so `packages` can use the repository. Same form as `packages`. |

Whether a package exists is known only at build time: for a name no repository has, the build stops with `No match for argument: <name>`.

### `[[dnf.repos]]`

Third-party dnf repositories. Every package from one must be signed with the key at `key_url`; there is no way to turn the check off. If a repository's HTTPS certificate is from a private CA, set up [`[certificates]`](#certificates) too: the build trusts it before it reads any repository.

| Field | Type | Notes |
|---|---|---|
| `name` | string | Required. Pattern `^[a-z][a-z0-9-]*$`. Must be unique. The repository's id in the container is `cocoon-<name>`. |
| `url` | string | Required. `http://` or `https://`; the directory that has `repodata/`. `$basearch` becomes `x86_64` or `aarch64`. |
| `key_url` | string | Required. `http://` or `https://`. |

A whole `cocoon.toml` that installs two plugins, packages of Amazon Linux and one package from a repository of its own:

```toml
[container]
service_name = "myapp"
username = "dev"
image = "amazonlinux"
image_version = "2023"
docker_socket = true

[plugins]
enable = ["node", "docker-cli"]

[dnf]
packages = ["git", "jq", "vim-enhanced", "packer"]

[[dnf.repos]]
name = "hashicorp"
url = "https://rpm.releases.hashicorp.com/AmazonLinux/latest/$basearch/stable"
key_url = "https://rpm.releases.hashicorp.com/gpg"
```

- **A repository that cannot be reached** stops the build, and later every `dnf install` in the container, also one that needs nothing from it. The same goes for the repositories that plugins add (`docker-cli`, `github-cli` and others). To leave one out for one command, pass its id: `sudo dnf install --disablerepo=cocoon-hashicorp <package>`. `dnf repolist` lists the ids.
- **A package that both your repository and Amazon Linux have** comes from the one with the higher version. dnf compares the epoch, a number in front of the version, first: nginx.org's nginx loses to Amazon Linux's even when it is newer. Write the version in `packages` (`"nginx-1.31.11"`) to get it.

#### Packages Amazon Linux does not have

`fzf`, `fd-find` and `ncdu` are in SPAL (Supplementary Packages for Amazon Linux), a repository you add yourself:

```toml
[dnf]
repo_packages = ["spal-release"]
packages = ["fzf", "fd-find", "ncdu"]
```

cocoon does not add SPAL by itself because AWS does not track CVEs for its packages: a scanner that finds nothing in them does not mean they are safe. `bat` and `zsh-autosuggestions` are not in SPAL either.

---

## `[ports]`

| Field | Type | Description |
|---|---|---|
| `forward` | array | Either Compose short-form strings or long-form tables. Short form covers `[HOST_IP:][HOST:]CONTAINER[/PROTOCOL]` with numeric ranges (`N-M`) and `tcp`/`udp` protocols. Long form uses the keys `target`, `published`, `host_ip`, `protocol`, `mode`. |

Examples of accepted short forms (`cocoon init --ports` and `cocoon gen` check them by the same rules):

```toml
[ports]
forward = [
    "3000",                            # container port only
    "3000-3005",                       # container range
    "8000:8000",                       # host:container
    "9090-9091:8080-8081",             # host range:container range
    "49100:22",                        # host:container
    "127.0.0.1:8001:8001",             # IPv4 bind:host:container
    "127.0.0.1:5000-5010:5000-5010",   # IPv4 bind:host range:container range
    "6060:6060/udp",                   # host:container/protocol
    "[::1]:80:80",                     # IPv6 bind:host:container
]
```

Each numeric component must be in `[1, 65535]`.

---

## `[volumes]`

Named Docker volumes mapped under the container's home. Format: `<volume-name> = <path inside container>`.

A volume name is made of `[A-Za-z0-9._-]` and does not start with `.`: it goes bare in front of the docker-compose volume spec, where a leading `.` makes it a host path. A sidecar's `volumes` key may start with `.`, as its volume is named `<sidecar>_<key>`. Every volume of the generated compose needs its own name: a `[volumes]` key equal to a sidecar's `<sidecar>_<key>`, to a plugin's volume at another place, or to `local` or `cocoon` (cocoon's own) stops `cocoon gen` and `cocoon lock`, and so does a sidecar volume whose Docker name `<sidecar>_<key>` equals `<service_name>_<name>` of the main service.

```toml
[volumes]
my-data = "/home/${USERNAME}/.my-tool"
```

`cocoon gen` replaces `${USERNAME}` in the path with `[container].username`, so a `USERNAME` exported in the host shell does not change it.

Each value is a container path: absolute, each segment made only of `[A-Za-z0-9._+-]` and the `${USERNAME}` placeholder, with no empty, `.` or `..` segment (one trailing `/` is fine). `cocoon gen` and `cocoon lock` refuse any other value, as the path goes unquoted into the generated Dockerfile `RUN` line and the docker-compose volume spec. A `[[mounts]]` `target` and a sidecar's `volumes` values and `mounts` targets follow this path rule too, but not the home rule below.

A value must be a dir below the home (`/home/${USERNAME}/…`, or the same path with the literal user name). `cocoon gen` and `cocoon lock` refuse the home itself (`/home/${USERNAME}`), a dir above it (`/home`) and any place outside it (`/var/lib/docker`, `/opt/data`, `/tmp`). Docker fills a named volume from the image only while the volume is empty, so after the first start a rebuilt image would no longer reach what the volume covers: in the home, the shell's rc file, the [`[[container.skel]]`](#containerskel) files and the image-sync copies into `~/.local` and plugin volumes; outside it, the packages, apt's records and cocoon's setup. To keep a place outside the home, use a bind mount in [`[[mounts]]`](#mounts).

A value must also stay clear of the places cocoon and the plugins keep. `cocoon gen` and `cocoon lock` refuse a value inside a volume of cocoon's (`~/.local`, `~/.cocoon`) or of an enabled plugin (`~/.config/foo` with starship): the place already persists across rebuilds, so it needs no entry, and the copy from the image into the outer volume would skip it. A value on a bind mount inside such a volume (the workspace, a `[[mounts]]` target) passes: the nearest mount around it decides. A value inside another `[volumes]` value passes too: each is a volume of its own. To keep it apart, put it outside, such as `/home/${USERNAME}/.my-tool`. They also refuse `~/.local`, `~/.cocoon`, `~/.image-sync` and any place inside `~/.image-sync`, the workspace itself, and a file in the image or any place inside one: the shell's rc file (`~/.bashrc` or `~/.zshrc`) and the files `/etc/skel` gives every home (`~/.bashrc`, `~/.profile`, `~/.bash_logout`; on `amazonlinux`, `~/.bash_profile` instead of `~/.profile`). A volume is a directory and cannot sit on a file or inside one, so the image would not build. `cocoon gen`, which reads the [`[[container.skel]]`](#containerskel) sources, refuses a value at or inside an entry's `target` that is a file, or a file an entry's directory puts, too. At another file the image has, such as one a `[dockerfile]` step or a plugin writes, the image build stops. A value at a plugin's volume (`~/.config` with starship) joins that volume, with a warning.

The image creates the dirs on the way to each mount under the home (a volume, a `[[mounts]]` target, a `[home_files]` file, the workspace) owned by the user. A volume that already exists keeps the dirs Docker makes in it for a mount added later root-owned: recreate the volume (`.devcontainer/manage.sh clean volumes`, which deletes its data) or `chown` them with `docker exec -u root`.

---

## `[env]`

Environment variables passed into the container. Keys match `^[A-Za-z_][A-Za-z0-9_]*$`. Values may include `${VAR}` references. `cocoon gen` writes them to the compose file as they are, and Docker Compose resolves them each time it runs: from the environment of the shell that runs `docker compose` first, then from `.devcontainer/.env`. A variable in neither becomes an empty string, with a warning. `cocoon gen` rewrites `.devcontainer/.env`, so set your own variables in the shell, not there. A container keeps the values it was created with: after a change, `docker compose up` (`.devcontainer/manage.sh up`) recreates it with the new ones, while `docker compose restart` does not.

For a value built into the image (such as an appended `PATH`), use [`[container.env]`](#containerenv); the [table there](#containerenv) compares the env tables.

Some names are refused here and in [`[container.env]`](#containerenv), [`[container.shell.env]`](#containershell) and a plugin's `[install.env]`, since each of them reaches the container's environment: `HOME`, `USER`, `USERNAME`, `CONTAINER_SERVICE_NAME` and `COCOON_*`, which cocoon or the container user set, and any `COMPOSE_*` name. Docker Compose reads `COMPOSE_*` from its environment ahead of a project's `.env`, so every `docker compose` run in the container would take the value, also for another project started there: with `COMPOSE_PROJECT_NAME`, that project takes this container's project name, and its `manage.sh clean` stops and removes this container. To set one for a single command, put it before the command (`COMPOSE_PROJECT_NAME=x docker compose …`). Other names reach such a project too: Docker Compose reads any `${…}` its compose file leaves (an `[env]` value, a `[[mounts]]` source) from this container's environment first.

Names with a place of their own in the config file are refused too, so that one value does not silently override the other:

| Name | Refused in | Write it in |
|---|---|---|
| `TZ` | `[env]`, `[container.env]`, a plugin's `[install.env]` | [`[locale]`](#locale) `timezone` |
| `LANG`, `LANGUAGE`, `LC_*` | the same | [`[locale]`](#locale) `lang` |
| `PATH` | `[env]` | [`[container.env]`](#containerenv), as `"$PATH:<dir>"` |

A `PATH` here would replace the image's (`$PATH` is the host's), and the plugins' tools, or the entrypoint itself, would not be found. To change any of these in your own shells only, use [`[container.shell.env]`](#containershell). A sidecar's `[services.<name>.env]` takes them all.

```toml
[env]
OPENAI_API_KEY = "${OPENAI_API_KEY}"
DEBUG          = "1"
```

---

## `[[mounts]]`

Extra bind mounts from host to container. Repeatable.

| Field | Type | Required | Description |
|---|---|---|---|
| `source` | string | yes | Host path, starting with `/`, `.`, `~` or `$` (Docker Compose reads any other value as a volume name). No `:` outside `${…}`, which Docker Compose reads as the end of the host path. Docker Compose expands `${…}` before it reads the path, so a `:` or a start that the expansion brings in is not checked. |
| `target` | string | yes | Container path, by the path rule of the [`[volumes]`](#volumes) values: absolute, segments of `[A-Za-z0-9._+-]` and the `${USERNAME}` placeholder only, no empty, `.` or `..` segment. It may be outside the home. |
| `readonly` | bool | no | Default `false`. |

```toml
[[mounts]]
source   = "~/.ssh"
target   = "/home/${USERNAME}/.ssh"
readonly = true
```

`cocoon gen` replaces `${USERNAME}` in `target` with `[container].username`. `source` is a host path and is written as is: Docker Compose interpolates any `${…}` in it, like `[env]` values, from the host shell first and then `.devcontainer/.env`. With a different `USERNAME` in the host shell, `${USERNAME}` in `source` and in `target` can differ.

Docker Compose keeps one mount per container path, so `cocoon gen` and `cocoon lock` refuse a `target` that another mount already uses (another `[[mounts]]` entry, [`[home_files]`](#home_files), [`[volumes]`](#volumes), the workspace, `[container].docker_socket`, or `~/.local`, `~/.cocoon` and `~/.image-sync`, which cocoon keeps for itself). A `target` at a plugin volume's path replaces that volume. At a plugin's `refresh_volumes` dir (`~/.bun` with bun), the image-sync copy skips it, so the host's files stay as they are, and `cocoon gen` warns that the plugin's files from the image (its tool) are not in the container. A mount inside another is fine, except inside `~/.image-sync`, where the image keeps its snapshots, and inside a file: a [`[home_files]`](#home_files) entry, the shell's rc file, a file `/etc/skel` gives every home (`~/.bashrc`, `~/.profile`, `~/.bash_logout`; on `amazonlinux`, `~/.bash_profile` instead of `~/.profile`) or `/var/run/docker.sock`. `cocoon gen` and `cocoon lock` refuse a `target` there: nothing can be mounted inside a file, so the image would not build or the container would not start. `cocoon gen`, which reads the [`[[container.skel]]`](#containerskel) sources, refuses a `target` inside an entry's `target` that is a file, or inside a file an entry's directory puts, too. A `target` at the rc file or a file `/etc/skel` gives is fine when its `source` is a file: the host's file takes its place (a directory there stops the container start), and `cocoon gen` warns when a bind hides the shell's rc file. A `target` of the whole home (`/home/${USERNAME}`) hides the image's home files and the image-sync copies.

---

## `[certificates]`

Opt in to TLS certificate auto-bake from `~/.cocoon/certs/` on the host.

| Field | Type | Default | Notes |
|---|---|---|---|
| `enable` | bool | `false` | When `true`, the generators wire host TLS certificates into the build. |

```toml
[certificates]
enable = true
```

When the section is absent or `enable = false`, the generated `Dockerfile`,
`docker-compose.yml`, and `devcontainer.json` contain **no cert-related wiring
at all** — no `additional_contexts`, no `RUN --mount=type=bind`, no
`initializeCommand`, no `SSL_CERT_FILE` / `CURL_CA_BUNDLE` /
`REQUESTS_CA_BUNDLE` / `NODE_EXTRA_CA_CERTS` ENV exports. Cert-free teams
commit artifacts that have zero corp-CA machinery.

When enabled, drop PEM-formatted `.crt` / `.cer` files into **`~/.cocoon/certs/`**
on the host. They are picked up at container build time and merged into the
trust store automatically.

`cocoon gen` stops before it writes anything when your user cannot read or enter
`~/.cocoon/certs/`: the build would stop when it cannot be entered, and leave the
certificates out when it cannot be read.

```sh
mkdir -p ~/.cocoon/certs
cp /path/to/corp-ca.crt ~/.cocoon/certs/
./.devcontainer/manage.sh build
```

This directory is a host-side global location, not a config file section.
**Multiple cocoon projects share the same corp CA bundle** — there is no need
to copy the cert into each project.

### Team workflow

The generated `.devcontainer/` is host-independent and meant to be committed:
`.env` carries no `UID`/`GID`/`DOCKER_GID`, and `docker-entrypoint.sh` resolves
the container user's identity from the bind-mounted workspace at container
start. Commit the whole directory and every teammate builds it as-is — no
per-host regeneration, no shared cocoon binary. Settings that read files on the
host, such as the corporate-CA wiring below, [`[home_files]`](#home_files) and
[`[[mounts]]`](#mounts), still need those files on each teammate's host.

Generated `.devcontainer/*` **cert artifacts** depend on whether the workspace
opted in. Opted-in workspaces share the same cert-wired artifacts across the
team; opted-out workspaces share cert-free artifacts.

| Member | cocoon binary | `~/.cocoon/certs/` creation | Required action |
|---|---|---|---|
| Generator (workspace opted in) | yes | created by `cocoon gen` (mode 0700) | `cocoon gen && commit` |
| Generator (workspace opted out) | yes | not created — section is absent | nothing cert-related to do |
| VS Code user (no cert needed) | not needed | created by `initializeCommand` when section enabled | nothing — just open dev container |
| VS Code user (cert needed) | not needed | created by `initializeCommand` when section enabled | `cp corp.crt ~/.cocoon/certs/` then Rebuild Container |
| `manage.sh` / plain `docker compose` / CI (workspace opted in) | not needed | **manual `mkdir -p ~/.cocoon/certs`** | one-time mkdir, drop cert if needed, build |

> **Note**: If you build the dev container without VS Code (e.g. `./.devcontainer/manage.sh build`, `docker compose build` directly, CI), run `mkdir -p ~/.cocoon/certs` once on the host before the first build. VS Code Dev Containers users get this automatically via `initializeCommand`. In CI add a single `mkdir -p ~/.cocoon/certs` to the setup step.

### How it works (when enabled)

- `.devcontainer/docker-compose.yml`: declares `additional_contexts: cocoon_user_certs: ${HOME:?…}/.cocoon/certs` so the host directory is exposed to BuildKit as a named build context (no copy). The `${HOME:?…}` form fails fast if `HOME` is unset on the host.
- `.devcontainer/Dockerfile`: emits a `RUN --mount=type=bind,from=cocoon_user_certs … if find … ; then … update-ca-certificates ; fi` block so any `*.crt` / `*.cer` files are installed into the trust store at build time, before the main package install. `.cer` files are copied in renamed to `.crt`, because `update-ca-certificates` only ingests the `.crt` extension. On `amazonlinux` the command is `update-ca-trust`, which takes both extensions. This lets the build complete on networks that intercept TLS with a private CA. The block also sets `SSL_CERT_FILE` / `CURL_CA_BUNDLE` / `REQUESTS_CA_BUNDLE` / `NODE_EXTRA_CA_CERTS` to the merged system bundle (`/etc/ssl/certs/ca-certificates.crt`; on `amazonlinux`, `/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem`) so language runtimes that read those env vars find the new CAs without further configuration.
- `.devcontainer/devcontainer.json`: emits `initializeCommand: "mkdir -p ${HOME:?…}/.cocoon/certs"` so VS Code Dev Containers users have the host directory created before the build, with no cocoon binary required.

### Caveats

- **All** files in `~/.cocoon/certs/` flow through to BuildKit as the build context, not just `.crt` / `.cer` files. Do not store private keys (`.key`) or other sensitive material in this directory.
- Certificates must be **PEM-encoded** (the `-----BEGIN CERTIFICATE-----` text form). The `.crt` / `.cer` extension is only a naming convention and does not imply an encoding; a **DER-encoded** (binary) `.cer` is skipped by `update-ca-certificates` even after the rename. Convert it first: `openssl x509 -inform der -in corp.cer -out corp.crt`. `amazonlinux` takes DER files too.
- If both `corp.crt` and `corp.cer` exist, on the images that use apt they map to the same destination filename and one overwrites the other — harmless, since `update-ca-certificates` deduplicates by content.
- After updating a certificate, rebuild the container. BuildKit hashes the bind-mount content into the layer cache key, so the relevant RUN layer rebuilds automatically.

---

## `[home_files]`

Files persisted via per-file bind mounts. Each path is relative to `~/` (no leading or trailing `/`, no `~`, no empty, `.` or `..` segment). Per-segment characters are restricted to `[A-Za-z0-9._+-]` because the path is interpolated verbatim into the generated `initializeCommand` shell snippet — anything with shell-special meaning (`$`, backticks, `;`, `&`, `|`, `<`, `>`, `*`, `?`, `!`, quotes, backslashes, whitespace) is rejected so a repo-provided config file cannot inject commands into the host shell. Use this to share host-side configs like `~/.gitconfig` into the container.

```toml
[home_files]
files = [".gitconfig", ".claude.json"]
```

An entry follows the same rules as a [`[[mounts]]`](#mounts) `target`, except that it cannot replace a plugin volume: a file cannot be mounted over the volume's directory, so share the directory with `[[mounts]]` instead.

Nothing can be mounted below an entry, since it is a single file: `cocoon gen` and `cocoon lock` refuse another entry, a [`[[mounts]]`](#mounts) `target` or a [`[volumes]`](#volumes) value under it (`.foo/bar` under `.foo`). They also refuse an entry that the workspace is mounted under: remove the entry or change `[workspace].dir`. To share a directory, use `[[mounts]]`. An entry follows the place rules of a `[[mounts]]` `target` too: `cocoon gen` and `cocoon lock` refuse one inside `~/.image-sync`, or inside a file in the container (`.bashrc/x`, `.profile/x`).

An entry cannot be inside `~/.cocoon` (`.cocoon/certs`, `.cocoon/plugins/foo`, `.cocoon/.shellrc`): on the host, cocoon keeps its own files there (your plugins in `~/.cocoon/plugins`, the certificates of [`[certificates]`](#certificates) in `~/.cocoon/certs`), and `cocoon gen` would create a file among them. `cocoon gen` and `cocoon lock` refuse it, with or without `[certificates]`. They also refuse `~/.cocoon` or an entry inside it written in other letter case (`.Cocoon/certs`, `.COCOON`), on every host, as a file system that ignores case (the macOS default) takes it for the same place. Two entries whose paths differ only in letter case (`.foo` and `.FOO`, `.FOO/bar` and `.foo/BAR`), or one under the other in other letter case (`.foo` and `.FOO/bar`), are refused too, on every host, for the same reason: they are one file, or one is inside the other. Apart from these, an entry is compared with its case: `.Local/x` is fine. To put a host file in the container's `~/.cocoon`, such as the personal rc file `~/.cocoon/.shellrc`, use [`[[mounts]]`](#mounts) (`source = "~/.cocoon/.shellrc"`, `target = "/home/${USERNAME}/.cocoon/.shellrc"`) and create the host file yourself: `cocoon gen` does not create a `[[mounts]]` `source`. An entry inside `~/.local` (`.local/share/foo/history`) is fine.

**How the host file is prepared.** The generated `docker-compose.yml` references the host source as `${HOME:?HOME must be set on the host}/<rel>`, so the bind path is resolved at `docker compose up` time on whichever host the user actually runs it from (the gen environment and the up environment can differ). If the file is missing on the host, `docker compose up` stops with `bind source path does not exist: <path>`. These create it beforehand, empty and with mode `0600`:

- `cocoon gen` itself touches each entry under `~/` (idempotent — existing files are left untouched). A symbolic link there is left as it is, even one to a directory or one your user cannot follow. One that leads nowhere (a broken symbolic link, a symbolic link loop or a symbolic link through a file) stops `cocoon gen` before it writes anything, as `docker compose up` would stop on it: fix the link or the entry. A directory there stops `cocoon gen` before it writes anything: an entry is a single file, so share a directory with [`[[mounts]]`](#mounts) instead, and delete the directory with `rmdir` only if it is an empty one Docker made (see below). So does something other than a directory where a directory on the way goes (a file `~/.config` for `.config/gh/hosts.yml`): make it a directory (for a symbolic link, fix where it points) or fix the entry.
- The generated `devcontainer.json` runs the same `touch` via its `initializeCommand`, so VS Code "Reopen in Container" users do not need to invoke `cocoon gen` separately.

Without them (for example `./.devcontainer/manage.sh up` in a fresh clone, with no cocoon installed), create the file the error names yourself: `touch ~/.gitconfig`; for an entry such as `.config/gh/hosts.yml`, first `mkdir -p ~/.config/gh`. Up to cocoon 0.20.2, Docker created an empty **directory** there instead. It is not replaced by itself: check that it is empty, delete it with `rmdir` (use `sudo` if it belongs to root), then create the file.

**Running `cocoon gen` inside a container.** If `/.dockerenv` is detected, `cocoon gen` emits a warning to stderr and still proceeds — the compose source is `${HOME:?…}` so the file does resolve correctly when `docker compose up` is later invoked from the host, but the host-side `touch` will have run inside the inner container, not on the Docker host. Run `cocoon gen` on the host before `docker compose up` to actually create the host files.

---

## `[locale]`

| Field | Type | Default | Notes |
|---|---|---|---|
| `timezone` | string | unset | IANA timezone name, spelled exactly (e.g. `"Asia/Tokyo"`, `"UTC"`). Unknown names, old names (`"Japan"`, `"US/Pacific"`; the error says the current one) and other `TZ` forms (`"JST-9"`) are refused. `"${TZ}"` takes the host's value when the container is created, unchecked. When omitted, `TZ` is not set and the image's default applies (usually UTC). |
| `lang` | string | `"en_US.UTF-8"` | Pattern `^[a-z]{2,3}_[A-Z]{2}\.UTF-8$`. |

These set `TZ`, `LANG`, `LANGUAGE` and `LC_ALL` for the whole container; [`[env]`](#env) and the other tables every process sees refuse those names. For another value in your own shells only, use [`[container.shell.env]`](#containershell).

---

## `[dockerfile]`

Inject custom Dockerfile fragments at well-defined hook points. The injected content is passed through verbatim; verify your own RUN commands.

| Field | Type | When |
|---|---|---|
| `pre_user_setup` | string | Runs before `useradd`, as the base image's user. What it creates under `/home/<user>` becomes the user's, and the `/etc/skel` files it did not write are added; the home must not be a symbolic link. A home it creates keeps the mode it gave it (useradd would use the image's default, for example 750 on ubuntu:24.04). |
| `post_plugins` | string | Runs after every plugin's `install.<category>.sh`, as the container user. Plugin dirs are behind the image's `PATH` here: call a plugin's tool by its full path when the image has a command of the same name. What a root step here creates in `~/.local` or a plugin's `[install].refresh_volumes` becomes the user's, with setuid and setgid bits and file capabilities dropped. |

After each fragment, cocoon puts back what its own steps rely on, so a `USER`, `SHELL` or `COCOON_*` variable you set applies only inside that fragment:

- After `pre_user_setup`: `USER root` and `SHELL ["/bin/sh", "-c"]`. A `SHELL` set there no longer reaches the later steps or `post_plugins`; repeat it at the top of `post_plugins` if you need it there.
- After `post_plugins`: `SHELL ["/bin/sh", "-c"]` and the `COCOON_*` variables the container's entrypoint reads.

`HOME` and `USERNAME` cannot be put back. Do not set them with `ENV` or `ARG` in a fragment (write paths as `/home/${USERNAME}/...`); if a fragment changes them, the next generated step stops the build with a message naming the fragment.

Starting a new stage with `FROM` in a fragment is not supported. It usually stops the build with the same message, because the new stage drops `ARG USERNAME`.

```toml
[dockerfile]
pre_user_setup = """
RUN apt-get update && apt-get install -y my-extra-pkg
"""
```

On `amazonlinux`, install with `dnf install -y my-extra-pkg`.

---

## `[services.<name>]`

Sidecar services on the same Compose network (e.g. postgres, redis). Each `<name>` must match `^[a-z][a-z0-9_-]*$` and must not collide with `[container].service_name`.

| Field | Type | Required | Notes |
|---|---|---|---|
| `image` | string | yes | OCI image. Must not be empty. |
| `ports` | array | no | Same forms and rules as [`[ports].forward`](#ports): short-form strings or long-form tables. |
| `env` | map | no | Keys match `^[A-Za-z_][A-Za-z0-9_]*$`. |
| `volumes` | map | no | Keys are made of `[A-Za-z0-9._-]`. Values are container paths, by the path rule of the [`[volumes]`](#volumes) values (absolute, segments of `[A-Za-z0-9._+-]` and the `${USERNAME}` placeholder only, no empty, `.` or `..` segment); they may be outside the home, such as `/var/lib/postgresql/data`. The reserved key `local` is rejected. |
| `mounts` | array of tables | no | Same shape and rules as `[[mounts]]`. |
| `command` | string or array of strings | no | Override the image's CMD. An array is passed to Compose as a list; `[]` or `""` drops the image's CMD. |
| `depends_on` | array of strings | no | Other sidecar names. May not reference itself or the main service. |
| `healthcheck` | table | no | Forwarded to Compose. Values may be strings, numbers, booleans, arrays or tables; a TOML date or time is rejected. |
| `restart` | string | no | One of `no`, `always`, `on-failure`, `unless-stopped`. |
| `privileged` | bool | no | Compose `privileged:`. For images that inject host devices or kernel features (e.g. an Android emulator needing `/dev/binder`). |
| `devices` | `[]string` | no | `HOST:CONTAINER[:rwm]`; both paths absolute. Same shape as `[container].devices`. |
| `[services.<name>.capabilities]` | table | no | `add` / `drop` Linux capabilities, same shape as `[container.capabilities]`. (Sidecars run their own image, so the entrypoint-required-drop guard does not apply.) |
| `security_opt` | table | no | Same shape as `[container.security_opt]` (`seccomp` / `apparmor` / `no_new_privileges`). |

```toml
[services.postgres]
image = "postgres:16-alpine"
env   = { POSTGRES_PASSWORD = "dev" }
ports = ["5432:5432"]

# Privileged sidecar with host devices — e.g. an Android emulator (redroid).
[services.emulator]
image      = "redroid/redroid:13.0.0-latest"
privileged = true
devices    = ["/dev/binder:/dev/binder"]
ports      = ["5555:5555"]
```

---

## `[devcontainer.*]`

Anything under `[devcontainer.*]` is merged into the generated `devcontainer.json` verbatim. It cannot be combined with `[workspace] devcontainer = false`, which writes no `devcontainer.json`: `cocoon gen` and `cocoon lock` stop. Remove the tables, or set `devcontainer = true`.

```toml
[devcontainer.customizations.vscode]
extensions = [
    "ms-azuretools.vscode-docker",
    "eamodio.gitlens",
]
```

---

## `[code_workspace]`

Defines a VS Code `.code-workspace` file that `cocoon gen workspace` writes in the project root by default (**not** under `.devcontainer/`). The output directory can be redirected with `--output <dir>`; the generator always relativizes folder paths against the directory the file is actually written to, so VS Code resolves them correctly regardless of where the file lands. The generator expands `~` as well, so a `"~/.claude"` entry lets VS Code traverse upward to `$HOME`-adjacent directories from the same window.

This section has no effect on `cocoon gen` itself — the `.code-workspace` file is only written when you explicitly run `cocoon gen workspace`.

```toml
[code_workspace]
# Output file basename without ".code-workspace" (default: project directory basename).
name = "my-stack"

# Inline-table array. `name` is optional and defaults to the basename of the
# resolved path.
folders = [
    { path = "." },
    { path = "~/.claude" },
    { path = "../sibling-repo" },
    { path = "~/.config/nvim", name = "Neovim" },
]

[code_workspace.settings]
"editor.tabSize" = 2
"files.autoSave" = "afterDelay"

[code_workspace.extensions]
recommendations = ["golang.go", "ms-azuretools.vscode-docker"]
```

### Path resolution

Folder paths are relativized against the **directory the `.code-workspace` file lives in** — by default that is the project root, but it shifts when `--output` is passed.

| Input                | Resolves to (default output, project at `/home/u/proj`, `$HOME=/home/u`) |
|---|---|
| `.`                  | `.`                                                       |
| `../sibling-repo`    | `../sibling-repo`                                         |
| `~/.claude`          | `../.claude`                                              |
| `~/.config/nvim`     | `../.config/nvim`                                         |
| `/etc/nginx`         | `../../../etc/nginx`                                      |

Relative entries like `../sibling-repo` are interpreted from the project root (so the value keeps the same meaning whether or not `--output` is set); the result is then re-anchored on the output directory for VS Code to consume.

- `name` is optional. When omitted, the basename of the resolved path is used (`.` falls back to the project directory's basename).
- `~user` (other-user home expansion) is rejected; only the current user's `~` and `~/<rest>` are supported.
- `settings` is passed through verbatim to the `.code-workspace` `"settings"` object. When empty, the key is elided.
- `extensions.recommendations` becomes the `"extensions": { "recommendations": [...] }` block. Empty list elides the whole `"extensions"` object.

See [`cocoon gen workspace`](commands.md#cocoon-gen-workspace) for the CLI flags that pair with this section.
