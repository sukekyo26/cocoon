# Changelog

All notable changes to cocoon are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.0.0/). Any release, even a patch
release, may contain breaking changes; they are marked **BREAKING**.

## [Unreleased]

## [0.22.2] - 2027-01-02

### Added

- Add `cocoon sudo-password`, which sets the password for `mode = "password"` in `[container.sudo]`. Run
  it once on the host: all your projects use the same password. It asks twice, or reads the first line
  of stdin when stdin is not a terminal.
- Add the `betterleaks` plugin ([betterleaks/betterleaks](https://github.com/betterleaks/betterleaks)), a
  secret scanner for git repositories, files and container images.
- Add the `antigravity-cli` plugin ([google-antigravity/antigravity-cli](https://github.com/google-antigravity/antigravity-cli)),
  Google's coding agent for the terminal (`agy`). Its automatic updates are off, so the version you pin or
  lock stays until you run `agy update`.
- Add prompts to `cocoon gen workspace`: it asks for the name of the file and for the folders to open, and
  offers the project and the folders beside it. With `--folder` nothing is asked.

### Changed

- **BREAKING**: Change password sudo to take the password from `~/.cocoon/sudo-password` on the host, which
  holds only a hash, instead of the plain text in each project's `.devcontainer/.env.local`. If you use
  `mode = "password"`, run `cocoon sudo-password` and then `cocoon gen`, and recreate the container with a
  newly built image (`./.devcontainer/manage.sh rebuild`, or "Rebuild Container" in VS Code). An image built
  before refuses every password. Then delete `.devcontainer/.env.local`: nothing reads it, and it still
  holds the password in plain text. Only after that, remove its line from `.devcontainer/.gitignore`.
  cocoon leaves both files as they are.
- **BREAKING**: Change `cocoon gen` to stop when password sudo is on and `mount_root`, `[[mounts]]`,
  `[home_files]` or `[[services.<name>.mounts]]` shows `~/.cocoon/sudo-password` to a container, such as
  `mount_root = ".."` in a project directly under your home.
- **BREAKING**: Change the `codex` plugin to lay codex out as OpenAI's installer does, so `codex update` works
  in the container. codex moves from `/usr/local/bin` to `~/.local/bin`, and the image grows by about 700 MB.
  - To move: remove `codex = "binary"` from `[plugins.methods]` if you have it, run `cocoon lock` if you have
    a `cocoon.lock`, then run `cocoon gen` and rebuild the image. If `[plugins.options]` has checksums for
    codex, replace them with those of `codex-package-…`. Your sign-in and settings in `~/.codex` stay.
  - Versions before 0.133.0 can no longer be installed.
  - Without a checksum in `cocoon.lock`, the build now checks the download against the checksums published
    with the release, and stops when they differ. It used to only warn that nothing was checked.
  - When the image changes, codex goes back to the image's version. `manage.sh rebuild` always makes a new
    image, so it does too. Earlier versions stay in the volume, about 500 MB each, until `codex update` next
    installs a newer one; it then keeps only the version before it.
  - If `[[mounts]]` shows the host's `~/.codex` to the container, it hides the image's codex. codex then works
    only when the host runs Linux, has codex from OpenAI's installer, and has the same home path and CPU type.
- **BREAKING**: Change a plugin's `plugin.toml` to reject `${version}`, `${arch}` and any other `${...}` in
  the fields of `[version.source]` that are used as written: `url` of `latest`, `list_url` of `releases`,
  and `suffix` and the `manifest_url` of `json-list` in `checksum`. `cocoon lock` asked for a URL with the
  placeholder still in it. Write a value that is the same for every version and architecture. The
  built-in plugins are not affected.
- Change `[install].refresh_volumes` of a plugin to also take a directory right below one of its `volumes`.
- Change `cocoon lock` to go on when a plugin fails, instead of stopping at the first one and writing
  nothing. It writes the plugins it could lock, lists every failure at the end, and still ends with exit
  code 1. Run it again after fixing them. A plugin that was locked before keeps its version, so a failed
  `--upgrade` can now upgrade some plugins and not others. After a first `cocoon lock` that failed in part,
  `cocoon gen` now stops until `cocoon lock` succeeds; before, it went on with a warning.
- Change `cocoon lock` to try again, up to two times, after a lost connection or a server error such as 502.
- Change the error of `cocoon lock` for a version without a checksum upstream to also suggest a newer version.
- **BREAKING**: Change `cocoon gen` and `cocoon lock` to stop on keys of `[devcontainer]` that did not do what
  they say. Move `settings`, `extensions`, `devPort` and `mcp` from right under
  `[devcontainer.customizations]` to `[devcontainer.customizations.vscode]`: VS Code did not read them.
  Remove `image`, `build` and `dockerFile`, which could make VS Code open a container other than the one
  cocoon makes. Use `image` and `image_version` in `[container]`, and `[dockerfile]`, instead.
- Change `cocoon gen` to warn about a top-level key of `[devcontainer]` that is misspelled, such as
  `forwardPort`, is written the old way, such as `settings`, or has no effect under Docker Compose, such as
  `runArgs`. For a misspelled key it offers a close name when there is one, and for the others it says where
  to write the setting. The files are still written.
- Change `cocoon gen workspace` to keep what is in a `.code-workspace` file that is there. It used to
  write the whole file anew; now it changes only `folders`, and settings, extensions and comments stay.
  The folders in the file become exactly those you choose or pass with `--folder`. It stops on a file it
  cannot read as JSON and on a symbolic link, instead of replacing them. Only a folder whose name you
  change with `--folder <path>=<name>` is written anew, without the comments and keys you added to it.
- Change the errors about a mistyped name to offer the names close to it, as in
  `unknown plugin "terrafrom" (did you mean "terraform"?)`. This covers the keys and tables of `cocoon.toml`,
  `plugin.toml` and `cocoon.lock`, and the plugin ids in `[plugins].enable`, `cocoon init`,
  `cocoon plugin show` and `cocoon plugin pin`.
- Change the error for several wrong values in `cocoon.toml` or `plugin.toml` to list them all, one per
  line, instead of the first one and `(and 1 more)`.
- Change the help and the errors of cocoon that named a guide, such as `docs/plugins.md`, to give the
  address of its page on the docs website, https://sukekyo26.github.io/cocoon/. The guides in `docs/`
  are now there.

### Fixed

- **Security**: Fix code in the container being able to become root with password sudo by reading the
  password, which was there in plain text, or by writing another one for the next start. The container now
  sees only a hash and cannot change it.
- **Security**: Fix `cocoon init` recommending `password` sudo, as well as `none`, for running untrusted
  code or AI agents. The text now recommends only `none`: `password` prevents accidental `sudo`, but code
  in the container can still steal the password when you type it.
- Fix `terraform` without a version stopping `cocoon lock` and, with no entry in `cocoon.lock`, the image
  build, while the HashiCorp service that cocoon asked for the latest version is down. It answered only with
  errors (502) for a time. cocoon now asks the API of the site that terraform is downloaded from instead. A
  project that builds without an entry in `cocoon.lock` gets the fix with the next `cocoon gen`.
- Fix the "Image version" screen of `cocoon init` saying that Tab cycles through the suggestions. Tab
  accepts the current one and goes on. The text now says to pick with the arrow keys, or to type another
  tag at "Other (manual input)". In Japanese, the screens for `devcontainer.json` and certificates now
  call the button `はい`, as it is labeled, instead of `Yes`.
- Fix `cocoon plugin pin`, `cocoon plugin show` and `cocoon self-update --check-only` ignoring that their
  output could not be written, such as to a file on a full disk: they ended with exit code 0, or 3 for a
  newer release. They now report the error and end with 1, as `cocoon plugin list` does.
- Fix `cocoon self-update` blaming the checksum when the disk fails to store the end of the download. It
  now reports the write error.

### Removed

- **BREAKING**: Remove the `[code_workspace]` table. cocoon now stops when `cocoon.toml` has it. Delete
  `[code_workspace]`, `[code_workspace.settings]` and `[code_workspace.extensions]`, and choose the folders
  with `cocoon gen workspace`. In a script or CI, where there is no terminal, pass them with `--folder`. A
  `.code-workspace` file you have keeps its settings and extensions; write new ones in that file.

## [0.22.1] - 2026-12-29

### Added

- Add the settings that `[plugins.options]` takes to `cocoon plugin show`: an `options:` block lists the
  name and the default of each, such as `api_level=35` for `android-sdk`. The output for a plugin
  without such settings is unchanged.

### Fixed

- Fix the image build stopping when `[apt.mirror].url` is a Debian mirror. The security archive was
  rewritten to the mirror too, which does not carry it there. On the Debian-based images (`debian`,
  `node`, `python`, `golang`, `rust`), security updates now always come from
  `http://deb.debian.org/debian-security`. `ubuntu` is unchanged.
- Fix the closing message of `cocoon gen` naming only `manage.sh up`, which does not rebuild an existing
  image, so a tool added to the config file did not reach the container. It now also says how to apply a
  config change to a container you already started: `manage.sh build` then `manage.sh up`, or "Rebuild
  Container" in VS Code. With `shared_image`, it names `manage.sh up` alone, which gets the new image.

## [0.22.0] - 2026-12-29

### Added

- Add Amazon Linux 2023 as a base image: `image = "amazonlinux"`, `image_version = "2023"` (or a dated
  tag of it). It installs packages with dnf, so extra packages, a proxy and third-party repositories
  go in the new `[dnf]` and `[[dnf.repos]]` instead of `[apt]`; `cocoon init` writes `[dnf]` for this
  image. Every built-in plugin installs there on amd64. On arm64, those that install on the other images are
  expected to, but no build has checked it. What differs from Debian and Ubuntu is in
  [Amazon Linux 2023](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.md#amazon-linux-2023).
- Add the install method `dnf` (`install.dnf.sh`) and `[dnf].packages` to `plugin.toml`, for Amazon
  Linux. A plugin of your own that has `[apt].packages` or only the method `apt` cannot be used there
  without them; the other images do not need them. An older cocoon rejects a `plugin.toml` that has
  `[dnf]`. `cocoon plugin scaffold --template dnf` makes a template, and `cocoon plugin show` lists the
  dnf packages. See [Images that use dnf](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/plugins.md#images-that-use-dnf).
- Add plugin ids to `cocoon lock --upgrade`: `cocoon lock --upgrade go uv` upgrades only these two and
  handles the others as `cocoon lock` without `--upgrade` does. A plugin that is pinned, or that
  `cocoon.lock` does not record, is left as it is with a warning.
- Add arm64 support to the `google-chrome` plugin. On an arm64 machine, such as a Mac with Apple
  silicon, the build used to stop because the plugin only looked for the amd64 package.

### Changed

- **BREAKING**: Change the name of the `cocoon init` flag `--apt-categories` to `--package-categories`,
  as the packages can also come from dnf now. It takes the same ids. With the old name, `cocoon init`
  stops with exit code 2: replace it in your scripts.
- **BREAKING**: Change a plugin's `plugin.toml` to reject `EL_RELEASE` in
  `[install.extra_versions].<key>.env`: cocoon now sets it for the `dnf` method. Give the variable
  another name, both there and in the install script that reads it.
- Change the built-in plugins, except those that install with apt, and the `cocoon plugin scaffold`
  templates to find the CPU architecture with `uname -m` instead of `dpkg --print-architecture`.
  They choose the same file for each CPU as before. A plugin of your own that uses `dpkg` keeps
  working on Debian and Ubuntu. After upgrading, run `cocoon gen`; your `cocoon.lock` stays valid, so
  `cocoon lock` is not needed. The next build installs every plugin again once.

### Fixed

- Fix the emulator of `android-sdk` not starting because shared libraries such as `libdrm.so.2` or
  `libpng16.so.16` were missing, with `emulator` in `extra_packages` or with only a system image,
  which brings the emulator with it. The build now installs them, and stops if `emulator -version`
  fails, so a library that a newer emulator needs is noticed there.
- Fix `proto install` (for most tools, such as bun), `gitleaks git` and `sam init` failing in a
  container without `git`, for example when `cocoon.toml` has no `[apt]`. The `proto`, `gitleaks` and
  `aws-sam-cli` plugins now install `git`, which these commands run.
- Fix `manage.sh` telling you to install a missing `docker buildx` with `apt-get`, which macOS, Fedora
  and Amazon Linux do not have. It now names the package for apt and dnf, and a place in your home
  directory for the binary, which works on any OS.

### Removed

- **BREAKING**: Remove `fish` as the container's login shell. `[container.shell] default` and
  `cocoon init --shell` now take only `bash` or `zsh`; with `default = "fish"`, `cocoon gen` and
  `cocoon lock` stop with exit code 1. Set `default` to one of the two, rewrite fish syntax in the
  `aliases` there (`(cmd)` is `$(cmd)`), then run `cocoon gen` and rebuild the container. Move what you
  need from `~/.cocoon/.shellrc.fish` to `~/.cocoon/.shellrc`, in the syntax of the new shell. The old
  file, `~/.local/share/fish` and `~/.config/fish` are no longer read, so you can delete them.
  `cocoon completion fish` stays.
- **BREAKING**: Remove `RC_SYNTAX` from the variables a plugin's install scripts get, as it could only
  be `posix` now. In a plugin of your own, delete the check of `RC_SYNTAX` and the fish lines. Left in,
  it stops the build with `RC_SYNTAX: unbound variable` under `set -u`, or, depending on how it is
  written, leaves the rc file wrong without stopping. `RC_FILE` and `LOGIN_SHELL` stay.

## [0.21.5] - 2026-12-28

### Added

- Add `COCOON_INSTALL_TIMEOUT` to `install.sh`: how many seconds each request waits for an answer
  while nothing comes (default `120`).
- Add the latest type `sdk-repository` to `plugin.toml`, which finds the latest version in the XML
  list of Android SDK packages. A `plugin.toml` that uses it is rejected by an older cocoon.

### Changed

- **BREAKING**: Change `cocoon lock` to record the latest `android-sdk` command-line tools when
  `enable` has no version, where it used to skip the plugin, so `cocoon gen --locked` now takes
  `"android-sdk"`. `min_release_age_days` works for it too, and `cocoon lock --download` records
  the SHA-256. If your project has a `cocoon.lock` and enables `"android-sdk"` without a version,
  run `cocoon lock` again, then `cocoon gen`: until you run `cocoon lock`, `cocoon gen` stops with
  exit code 3. `platform-tools` and the revision of the platform are still the newest at each build.
- Change where an `android-sdk` build on arm64 stops when the command-line tools cannot run there
  (23.0 and later): when `sdkmanager` fails, whether the version is pinned, locked or the latest,
  with one message that names a version that works. Without a version it used to stop before the
  download.
- **BREAKING**: Change a plugin's `plugin.toml` to reject `CURL_HOME` in
  `[install.extra_versions].<key>.env`: cocoon now sets it in every install RUN. Give the variable
  another name, both there and in the install script that reads it.
- **BREAKING**: Change `copilot-cli` to have the install method `binary` only, without `installer`,
  which was the default. The same file is installed in the same place. After upgrading, run
  `cocoon gen`; an existing `cocoon.lock` stays valid. If `[plugins.methods]` has
  `copilot-cli = "installer"`, delete that line first: with it, `cocoon gen` and `cocoon lock` stop
  with exit code 1. An interactive `cocoon init` may have written it even if you never chose it.
  Versions older than 0.0.370 have no checksum file on GitHub and now stop the build: pin `0.0.370`
  or later.

### Fixed

- Fix `install.sh` failing at the first temporary error from GitHub, such as a 503. It now tries the
  download again up to three times, after 1, 2 and 4 seconds. A 404 still fails at once.
- Fix `install.sh` waiting forever for a server or a proxy that goes silent. It now gives up after
  `COCOON_INSTALL_TIMEOUT` seconds and says what to check.
- Fix `install.sh` leaving its temporary directory behind when Ctrl+C or SIGTERM stops it where
  `sh` is dash (Debian, Ubuntu).
- Fix an image build waiting forever when a plugin's download goes silent with the connection still
  open. `curl` now gives up after 30 seconds without a connection or 60 seconds without a byte, in
  your own plugins and in the installers a plugin runs too; with its retries, a built-in plugin's
  download fails after about four and a half minutes. When the home of the user a plugin's script runs as (root or the
  container user) has a `.curlrc` or `.config/curlrc`, `curl` uses that file instead, without these
  limits. After upgrading, run `cocoon gen`; the next build installs every plugin again once.
- Fix a plugin's download that is cut midway and tried again being used with its first part twice. The
  build mostly failed, but an upstream installer script could run its first part twice, and `go`,
  `kubectl` and `session-manager-plugin` without a version could look for a wrong one. When every try
  fails, no part of an installer script runs any more. After upgrading, run `cocoon gen`. A plugin of
  your own that takes the output of `curl` from a pipe or `$(…)`, as the `installer` and `apt` templates
  of `cocoon plugin scaffold` did, keeps doing so: have `curl` write to a file with `-o` and read that
  file.
- Fix `go`, `kubectl` and `terraform` without a version stopping at a 404 when the upstream's answer has
  no version. The build now says so and asks you to pin one.
- Fix the build sometimes going on with a broken key when the download of an `[[apt.sources]]` key is
  cut midway. The build now stops there, and gives up on a key when nothing comes for 60 seconds.
- **Security**: Fix `copilot-cli` being installed unverified, without a word, when its
  `SHA256SUMS.txt` could not be downloaded. The build now stops and says what to do. The SHA-256 in
  `cocoon.lock`, which was ignored for `copilot-cli` by default, is now checked too.

## [0.21.4] - 2026-12-27

### Added

- Add `shared_image` to `[container]`: the name of an image the team shares in a registry, such as
  `shared_image = "ghcr.io/<owner>/<name>"`. VS Code and `manage.sh up` then pull the image CI built
  instead of building it on each machine. `cocoon gen` adds a tag made from what the image is built
  from, so a changed config never gets an old image, and writes the build section to
  `docker-compose.build.yml`. When the registry does not have the tag yet, the image is built on
  the machine; when it cannot be pulled for another reason, the start stops and says what to do. It
  cannot be combined with `[certificates]`. Without `shared_image` nothing changes.

### Changed

- Change `--help` to show the values an on/off flag takes: `--force[=true|false]`, where it
  used to show `--force` alone. What the flags accept is the same as before.
- Change `[container.sudo] mode = "password"` to set the password from
  `.devcontainer/.env.local` each time the container starts, where it used to be built into the
  image. A changed password now takes a container restart instead of a rebuild, and the image holds
  no password hash and builds without the file. After upgrading, run `cocoon gen` and rebuild the
  container once.
- Change what happens in `[container.sudo] mode = "password"` without a usable `SUDO_PASSWORD`
  line. The build used to fail; now `manage.sh up`, `manage.sh rebuild` and VS Code stop before
  they start the container and name the line to write, through the new `manage.sh prepare`. If you
  set your own `initializeCommand` under `[devcontainer]`, add `./.devcontainer/manage.sh prepare` to
  it. Started another way, compose stops when the file is missing; when only the line is, the
  container runs but `sudo` refuses every password.

## [0.21.3] - 2026-12-22

### Changed

- **BREAKING**: Change `[plugins].enable` to take an element in two forms only: `"<id>"`
  (the newest version, which `cocoon lock` freezes) and `"<id>=<version>"` (an exact pin).
  `"go=latest"`, `"go=*"`, `"go==1.23.4"` and an element with a space anywhere
  (`" go"`, `"go = 1.23.4"`) used to pass, and `"go=LATEST"` or `"go==latest"` pinned a
  version named "latest" that the upstream does not have. `cocoon gen` and `cocoon lock`
  now stop on each of them and say which of the two forms to write. Write `"go"` for
  `"go=latest"`. `cocoon plugin pin go latest`, `cocoon init --plugin-versions go=latest`
  and typing `latest` in the version picker of `cocoon init` now write `"go"`, and
  `cocoon plugin pin --write` turns an existing `"go=latest"` into `"go"`.
  `cocoon plugin pin` and `cocoon init --plugin-versions` now stop on `*` and on a
  version that starts with `=`, and give the reason in the language of the messages.
  The `cocoon gen` warning, the `cocoon gen --locked` error and the `cocoon lock`
  messages about a plugin without a version no longer say "latest".
- **BREAKING**: Change `[devcontainer.*]` to be refused together with `[workspace] devcontainer = false`,
  which writes no `devcontainer.json` to merge them into. The settings used to be dropped
  without a word. `cocoon gen` (with `--check` too), `cocoon gen workspace` and `cocoon lock`
  now stop and say to remove the `[devcontainer]` tables or set `devcontainer = true`. A
  table with no keys (`[devcontainer]` alone) still passes.
- **BREAKING**: Change `cocoon gen` and `cocoon lock` to check `[container.resources]`. A size
  (`shm_size`, `memory`) must be written as Compose reads it, `stop_grace_period` with only the
  units `h`, `m`, `s`, `ms`, `us` or `ns`, and a value must be above 0, except `-1` for `pids_limit` (no limit) and 0 for
  `stop_grace_period` (no wait). `cpus` must be from 0.00001, below which Docker sets no limit, to
  3.4e38, above which Compose cannot read the file. `nofile_soft` must be at most `nofile_hard`,
  a side left out counting as its default. Any value used to pass, so a broken one stopped only
  `docker compose` or the container start, or set no limit without a word. `cocoon gen` (with
  `--check` too), `cocoon gen workspace` and `cocoon lock` now stop, name the field and give an
  example. An empty `shm_size` or `stop_grace_period` now takes the default, as an empty
  `memory` already did, instead of a value Compose cannot read. The configuration docs now list
  all seven fields with the defaults cocoon writes.
- **BREAKING**: Change `cocoon init`'s `--devcontainer`, `--certificates` and
  `--image-path-fix` to say both answers in one flag each: `--x` (or `--x=true`) turns it
  on and `--x=false` turns it off; leaving it out asks, or takes the default with `--yes`.
  `--devcontainer=false` and `--image-path-fix=false` used to be dropped and write the
  setting turned on. `--no-devcontainer`, `--no-certificates` and `--no-image-path-fix`
  are gone and stop as unknown flags. `--image-path-fix=false` now stops, like
  `--image-path-fix`, without `--image` or with an image that has no fix.
- **BREAKING**: Change `cocoon init` and `cocoon plugin scaffold` to stop with exit code 2 (was 1)
  when they would ask a question but have no terminal to read the answer from: no terminal at
  all (CI, `setsid`), or `TERM=dumb` with an input that is not a terminal. They now name the
  flags to pass (`--yes` with `--service-name` and `--username`; `--non-interactive` with
  `--name`, `--description` and `--url`) instead of an error from the prompt library, and
  write nothing. Piping answers into `TERM=dumb cocoon init` stops too: when the input ran
  out, it used to write a `cocoon.toml` with an empty service name and user name. Pass the
  answers as flags with `--yes` instead. With a terminal, the prompts are shown as before,
  also when the input is redirected.
- **BREAKING**: Rename the flag of `cocoon gen`, `cocoon gen workspace` and `cocoon lock` that
  names the config file from `--workspace` to `--config`. It takes the same path and
  checks it the same way, and its errors now name `--config`. `--workspace` is gone and
  stops as an unknown flag (exit code 2).
- **BREAKING**: Change the exit code of a check that finds something out of date to 3:
  `cocoon gen --check` finding files that differ, a lock file that does not match the
  config file (`cocoon gen`, `cocoon gen --locked`, `cocoon lock --check`) or is missing
  (`--locked`, `cocoon lock --check`), and `cocoon self-update --check-only` finding a
  newer release. These used to exit 2, the code of a wrong flag or argument, and
  `--check-only` 100. `--check-only` now prints that line to stderr, and with `--force`
  exits 0 when the release is the same. A lock file cocoon cannot read (malformed, or
  written by a newer cocoon), `cocoon gen --locked` stopping on a plugin with no version
  and nowhere to look one up, `cocoon plugin pin --write` refusing a config file it cannot
  rewrite, and a removed current directory with `--config` or `--output` now
  exit 1 instead of 2.
- **BREAKING**: Change the environment variable cocoon reads first to pick the language of
  its messages from `WORKSPACE_LANG` to `COCOON_LANG`. The order is now `COCOON_LANG`,
  `LC_ALL`, `LC_MESSAGES`, `LANG`. `WORKSPACE_LANG` is no longer read: set
  `COCOON_LANG` instead.

### Fixed

- Fix the `[apt.mirror]` note in the `cocoon.toml` that `cocoon init` writes, which told
  to match a `[container].os` that does not exist: it now says `[container].image`.
- Fix the `cocoon gen` warning and the `cocoon gen --locked` error telling you to run
  `cocoon lock` for a plugin without a version whose latest version cocoon cannot determine,
  such as `aws-cli`: `cocoon lock` skips such a plugin, so the warning and the error stayed.
  They now say to set a version in `[plugins].enable` (`"<id>=<version>"`) and run
  `cocoon lock`, as `cocoon lock` does.

### Removed

- **BREAKING**: Remove what was kept for config files and plugins of older versions.
  cocoon no longer looks for `workspace.toml` or `.cocoon/workspace.toml`: name the file
  `cocoon.toml`. `os` / `os_version` under `[container]`, a top-level `[shell]` and
  `[plugins.versions]` now stop `cocoon gen` as unknown keys, and `version` / `pin` in
  `[plugins.options]` as keys the plugin does not declare, without a note on how to move
  them. A plugin may now declare `pin` under `[install.extra_versions]`, and a `version`
  it declares there can be set in `[plugins.options]`. An `install.sh` beside
  `plugin.toml` is no longer looked at.
- **BREAKING**: Remove the `plugin.toml` fields no plugin of the catalog uses: `build_args`
  under `[install]`, and `conflicts` and `default` under `[metadata]`. A `plugin.toml` that
  has one of them is now refused as having an unknown key. Plugins are no longer checked
  against each other: `cocoon gen` and `cocoon lock` used to stop on two enabled plugins one
  of which named the other in `conflicts`. `cocoon plugin list` no longer has the DEFAULT
  column, `cocoon plugin show` no longer prints `default:`, and `cocoon plugin scaffold` no
  longer takes `--default` or asks for it. To pass a build-time value to an install script,
  write `ARG <name>=<value>` in `[dockerfile] pre_user_setup`.
- **BREAKING**: Remove `IMAGE` and `IMAGE_VERSION` from the generated `.devcontainer/.env`.
  Nothing cocoon generates reads them: the build args in `docker-compose.yml` and the
  `ARG` defaults in the `Dockerfile` carry the values from `cocoon.toml` themselves. A
  script of your own that read them from `.devcontainer/.env`, and a `${IMAGE}` or
  `${IMAGE_VERSION}` in an `[env]` value or a `[[mounts]]` source, no longer get them
  from there (Docker Compose warns and uses an empty string). In a script, read `image`
  and `image_version` under `[container]` in `cocoon.toml` instead; in `[env]` and
  `[[mounts]]`, write the value itself. Run `cocoon gen` to pick it up.

## [0.21.2] - 2026-12-21

### Added

- New `ast-grep` plugin ([ast-grep/ast-grep](https://github.com/ast-grep/ast-grep)), a
  structural code search, lint and rewrite tool. It installs only `ast-grep`, not
  the short name `sg`.
- Add `cocoon gen --check`. It compares `.devcontainer/` with what `cocoon gen` writes,
  without writing anything, and exits 2 listing each file that differs. Run it in CI to
  catch a hand-edited file or a forgotten `cocoon gen`.

### Changed

- Change the base image lists to put `debian`, the default, first: the base image
  picker of `cocoon init` now opens with the cursor on the top row, and the
  `--image` help, the image errors and the image comment `cocoon init` writes
  list `debian` first too.
- Change the bun, fnm, mise, proto and starship plugins to add each rc line only
  when the rc file does not have it yet, so a line that a `[[container.skel]]`
  dotfile already has is no longer added twice. They use the new `cocoon_rc_add`,
  which `cocoon gen` defines in each install script that calls it, so your own
  plugins can call it too (see the plugins guide).
- Change `[lockfile].name` to take only a name that ends in `.lock`, in any letter case
  (`"deps.lock"`, `"Deps.LOCK"`). A name such as `"Cocoon.toml"`, `"WORKSPACE.toml"` or
  `"ws.code-workspace"` used to pass, and `cocoon lock` wrote the lock over your config file
  (where the file system ignores case, the macOS default) or over the `.code-workspace` that
  `cocoon gen workspace` writes. `cocoon gen`, `cocoon gen --check`, `cocoon gen workspace`,
  `cocoon lock` and `cocoon lock --check` now stop on a name that does not end in `.lock`
  (`"deps.lck"`, `"lockfile"`, `"cocoon.lock.bak"`), on every host. Change it to a name that
  ends in `.lock`, then rename your lock file to it or run `cocoon lock` again.

### Fixed

- Fix `cocoon init` showing no options in the shell alias bundle picker, and
  leaving the last options of the apt category and plugin pickers out of view.
- Fix the prompts of `cocoon init` and `cocoon plugin scaffold` losing their title
  line when the prompt is just taller than the terminal, as the plugin picker is on
  an 80x24 terminal. Fix the multi-select pickers of `cocoon init` also breaking a
  long option onto the next line, which pushed the cursor row out of view: a long
  option now ends with `…` at the edge of the terminal, and `/` still matches its
  whole text. A very small terminal can still hide a prompt's title or options.
- Fix the description of the `cocoon init` base image picker naming only `golang`
  and `rust` as images that disable the matching plugin: picking `node` disables
  the `node` plugin too.
- Fix `cocoon gen`, `cocoon lock`, `cocoon init`, `cocoon self-update` and other
  commands exiting with code 1 instead of 2 on a usage error: an unknown flag, a
  flag without its value or with a value of the wrong type, the wrong number of
  arguments, or an unknown subcommand. Every command now exits with 2 on these, as
  `cocoon plugin` already did.
- Fix `cocoon init` exiting with code 2 when you cancel a prompt (Ctrl-C). It
  now exits with 130, as `cocoon plugin scaffold` does, and both say so in your
  language.
- Fix the error for the wrong number of arguments being in English whatever the
  language, and calling an extra argument an unknown command (`cocoon lock x` said
  `unknown command "x" for "cocoon lock"`). It now says, in English or Japanese, that
  the command takes no arguments and which are extra, how many arguments it takes with
  its usage line, or, for `cocoon`, `cocoon gen` and `cocoon plugin`, that the subcommand
  is unknown and where to list them.
- Fix the error for a flag being pflag's English whatever the language, down to Go's
  own text (`cocoon lock --check=maybe` said `invalid argument "maybe" for "--check"
  flag: strconv.ParseBool: parsing "maybe": invalid syntax`). It now says, in English or
  Japanese, which flag is unknown (and, for `-check`, that one dash takes one-letter
  flags and a long flag takes two), that a flag needs a value, that a flag takes true or
  false, or that the flag is not written as one. The exit code stays 2.
- Fix `cocoon help` with an unknown topic (`cocoon help nope`, `cocoon help gen nope`),
  `cocoon <command> help` followed by anything (`cocoon gen help nope`), and
  `cocoon completion` with an unknown shell (`cocoon completion nope`) printing the help of
  another command and exiting 0. They now say, in English or Japanese, which name is
  unknown or extra, and exit 2. `cocoon help <command>`, `cocoon <command> help`,
  `cocoon completion` and `--help` still print the help; `cocoon completion --help` now
  lists `cocoon completion [flags]` and `help` too.
- Fix `cocoon completion bash help` (and `zsh`, `fish`, `powershell`) ending with an
  error. It now prints the help, as `cocoon lock help` does.
- Fix `cocoon completion bash --help` (and `zsh`, `fish`, `powershell`) printing its
  description and the `--no-descriptions` flag in English when the language is Japanese.
- Fix `--help` and `--version` hiding a misspelt command or an extra argument:
  `cocoon gne --help` printed the help of `cocoon`, `cocoon gen x --help` that of
  `cocoon gen`, and `cocoon --version x` the version, all exiting 0. They now print
  the error they print without `--help` or `--version` (`cocoon gne`, `cocoon gen x`)
  and exit 2, as `cocoon help gne` does. A command given fewer arguments than it
  takes still prints its help (`cocoon plugin pin go --help`).
- Fix `cocoon gen` stopping with a raw rename, mkdir or read error, at times after
  writing part of `.devcontainer/`, when a directory is where it writes a file (a
  generated file, or `.devcontainer/.gitignore` with password sudo) or when
  `.devcontainer` or the `--output` directory is not a directory. It now writes
  nothing, names the path and says to remove it and run `cocoon gen`, with the same
  message as `cocoon gen --check`.
- Fix `cocoon gen workspace`, `cocoon plugin scaffold`, `cocoon init`, and `cocoon gen` for
  `~/.cocoon/certs`, stopping with a raw rename, mkdir, lstat or read error, at times after
  writing some files, when a directory is where they write a file or a file is where they
  make a directory. They now write nothing, name the path and say to remove it and run the
  command again. When your user cannot write to or enter the directory where `cocoon gen`
  makes `~/.cocoon/certs`, it now writes nothing either, names that directory and says to
  let your user write to and enter it, with `sudo chown` if root owns it, instead of a raw
  `mkdir … permission denied` error after writing `.devcontainer/`. `cocoon init` no longer
  ends with exit code 0 without saving the sudo password you typed when
  `.devcontainer/.env.local` is a directory. `cocoon gen --check`
  still does not look at the host's `[home_files]` paths or `~/.cocoon/certs`.
- Fix cocoon commands stopping with a raw error (`layered open …`, `fsx: create temp …`,
  `getwd: no such file or directory`), or telling you to fix permissions, when a path they
  read or write is a symbolic link loop, a symbolic link through a file, a broken symbolic
  link, a file in place of a directory, a directory your user cannot enter or read, a path
  longer than the file system allows, or on a read-only file system. They now name the
  path that is wrong (the link, the directory or the file), say what it is and what cocoon
  could not read or write there, and say how to fix it. When the current directory has
  been removed, they say so.
- Fix `cocoon gen` writing `.devcontainer/`, then telling you to remove a directory that
  `[home_files]` lists, such as `~/.ssh`, with `rm -rf`, and stopping with a raw
  `lstat … not a directory` error after writing `.devcontainer/` when something other than
  a directory is on the way to an entry (a file `~/.gitconfig` for `.gitconfig/x`), or
  with a raw `mkdir`, `open` or `lstat … permission denied` error when your user cannot
  write to or enter a directory on the way (a `~/.config` that root owns, for
  `.config/gh/hosts.yml`). It now stops before writing `.devcontainer/` and names the
  entry, as `home_files.files.0`. It writes nothing at all. For a directory, it says
  that an entry is a single file and that `[[mounts]]` shares a directory, and to delete it with `rmdir` only when it is an
  empty directory Docker made. For something on the way, it names it, says what it is (a
  file, a broken symbolic link, a symbolic link loop or a symbolic link through a file)
  and how to fix it, or to change the entry. For a directory your user cannot write to or
  cannot enter, it names it, says which, and says to let your user write to it or enter it
  (with `sudo chown` if root owns it), or to change the entry. `cocoon gen --check` still
  does not look at the host's `[home_files]` paths.
- Fix `cocoon init`, `cocoon gen`, `cocoon lock` and the `cocoon plugin` commands saying
  to fix the permissions of `.cocoon` when `.cocoon` is a file, not a directory. They now
  name it, say that it is not a directory, and say to remove or rename it.
- Fix `cocoon gen` writing `.devcontainer/` and a `[home_files]` file, then stopping
  with a raw `lstat … not a directory` error, when one `[home_files]` entry is under
  another (`files = [".foo", ".foo/bar"]`). `cocoon gen`, `cocoon gen --check`,
  `cocoon gen workspace`, `cocoon lock` and `cocoon lock --check` now stop before
  writing anything and name both entries. They also stop on a `[[mounts]]` target, a
  `[volumes]` value or the workspace under a `[home_files]` entry, which
  `docker compose up` could not mount. This stops `files = [".foo", ".foo/bar"]` also
  where the host's `~/.foo` is a symbolic link to a directory, which `cocoon gen` used
  to accept: list only `.foo`, or share the directory with `[[mounts]]`. An entry that
  differs from another only in letter case (`.foo` and `.FOO`, `.FOO/bar` and `.foo/BAR`),
  or that is under another in other letter case (`.foo` and `.FOO/bar`), stops too, on
  every host: where the file system ignores case (the macOS default), they are one file,
  or one is inside the other.
- Fix `cocoon gen` telling you to remove `~/.cocoon/certs`, the directory of your
  certificates, when `[certificates]` is enabled and `[home_files]` lists `.cocoon/certs`;
  when that directory did not exist yet, it said so only after writing `.devcontainer/`
  and the directory. `cocoon gen`, `cocoon gen --check`, `cocoon gen workspace`,
  `cocoon lock` and `cocoon lock --check` now stop before writing anything on a
  `[home_files]` entry inside `~/.cocoon`, where cocoon keeps your plugins and
  certificates, with or without `[certificates]`. This also stops entries such as
  `.cocoon/certs/x`, `.cocoon/plugins/foo` and `.cocoon/.shellrc`, which `cocoon gen` used
  to accept by creating an empty file there: remove them from `[home_files]`, and to
  share `~/.cocoon/.shellrc` with the container, use `[[mounts]]`. An entry that differs
  only in letter case (`.Cocoon/certs`, `.COCOON`) stops too, on every host: where the
  file system ignores case (the macOS default), it is `~/.cocoon` or inside it.
- Fix `cocoon gen` writing `.devcontainer/` inside `.cocoon/` when run from
  `<root>/.cocoon` entered in other letter case (`cd .COCOON`) on a host whose file
  system ignores case (the macOS default). It took `.COCOON` for the project root, so it
  also named the Compose project `cocoon` and did not read the plugins in
  `<root>/.cocoon/plugins/`. `cocoon gen`, `cocoon gen --check`, `cocoon gen workspace`,
  `cocoon lock`, `cocoon lock --check`, `cocoon init` and the `cocoon plugin` commands
  now work there as they do from `.cocoon`, wherever the two spellings name one
  directory (such as through a symbolic link on Linux). The search for the config file
  also stops at your home directory reached in other letter case.
- Fix the search for the config file not stopping at your home directory when `HOME`
  ends in `/` (`HOME=/home/dev/`, also `//` or `/./`): run below it, `cocoon gen` read a
  `cocoon.toml` or `workspace.toml` above your home directory and wrote `.devcontainer/`
  beside it. `cocoon gen`, `cocoon gen --check`, `cocoon gen workspace`, `cocoon lock`,
  `cocoon lock --check` and the `cocoon plugin` commands now stop at your home directory,
  as they do without the `/`.
- Fix `cocoon gen`, `cocoon gen --check`, `cocoon lock` and `cocoon lock --check` saying
  `INFO: plugin <id> overridden by project` (or `user`) for a plugin that replaces nothing:
  one of your own whose id no lower layer has, or one `[plugins].enable` does not list. They
  now say it only when an enabled plugin replaces one of the same id below it: a built-in
  plugin, or, for a project plugin, a user plugin. The note that a user plugin can make
  `cocoon.lock` differ by machine no longer calls a plugin of your own an override either,
  and no longer names a plugin `[plugins].enable` does not list.
- Fix `cocoon gen` accepting mounts that stop the image build or the container start, or
  that sit among the image snapshots. `cocoon gen`, `cocoon gen --check`,
  `cocoon gen workspace`, `cocoon lock` and `cocoon lock --check` now stop before writing
  anything on a `[[mounts]]` target, a `[home_files]` entry or the workspace inside
  `~/.image-sync`; on any mount inside a file in the container (the shell's rc file, the
  `~/.bashrc`, `~/.profile` and `~/.bash_logout` that `/etc/skel` gives every home, and
  `/var/run/docker.sock`); on a `[volumes]` value at a file `/etc/skel` gives other than
  the shell's rc file; and on a plugin's volume or the workspace at the rc file or a file
  `/etc/skel` gives. `cocoon gen` and `cocoon gen --check`, which read the
  `[[container.skel]]` sources, stop the same way at a `[[container.skel]]` target that is
  a file and at a file a `[[container.skel]]` directory puts: on a mount inside it, and on
  a `[volumes]` value or a plugin's volume at it. A `[[mounts]]` target or a
  `[home_files]` entry at the rc file or a file `/etc/skel` gives still passes, as its
  host file takes the place of the image's. The five commands also stop on a bind that
  hides a `[[container.skel]]` file, which only `cocoon gen` and `cocoon gen --check`
  stopped on, and the error for a `[volumes]` value at the shell's rc file now says that
  the image build stops, not the container start. A `[[container.skel]]` target inside the
  rc file or a file `/etc/skel` gives, or at or inside `~/.image-sync`, stops them too.
  `cocoon gen` and `cocoon gen --check` also stop on a directory source whose target is
  such a file or another entry's file, on a target inside another entry's file, and on a
  file source whose target is `~/.local`, `~/.cocoon` or a directory another entry's
  source puts: the image would not build. A directory at `~/.local` or `~/.cocoon`, and a
  file at the rc file or a file `/etc/skel` gives, still pass.
- Fix `cocoon gen` writing `~/.cocoon/certs`, `[home_files]` files and part of
  `.devcontainer/` before it stops, when your user cannot write to `.devcontainer`, the
  `--output` directory, the home directory or a `.devcontainer/plugins` directory it
  removes an old install script from, cannot read `.devcontainer/plugins`, or
  `.devcontainer/.gitignore` cannot be read or is a symbolic link through a file. It now
  checks before writing anything and writes nothing. `cocoon gen` and `cocoon init` also
  stop, instead of waiting forever or replacing it, when `.devcontainer/.gitignore` or a
  `.cocoon/skel` file that `cocoon init` writes is not a regular file (a named pipe, a
  device, or a symbolic link to one), and `cocoon init`, when you choose password
  sudo, stops naming `.devcontainer/.env.local` instead of saying it already exists and
  going on when it is a symbolic link through a file. When the `--output` path is the one
  that is wrong, the error says to pass another path to `--output` instead of telling you
  to remove it.
- Fix `cocoon gen` saying nothing, or that the file is missing or empty, when
  `.devcontainer/.env.local`, from which the image build reads the sudo password with
  password sudo, is a directory, a named pipe or another file that is not a regular file,
  a symbolic link loop, a broken symbolic link, a symbolic link through a file or a file
  your user cannot read. It now warns that the build cannot use it, naming the path and
  how to fix it, and still exits 0.
- Fix `cocoon init` and `cocoon lock` stopping with a raw error
  (`write …/cocoon.toml: open …: permission denied`) or without saying which file, when
  they cannot write `cocoon.toml`, a `.cocoon/skel` file or `cocoon.lock`. They now say
  which file and how to fix it.
- Fix cocoon commands passing over a wrong `cocoon.toml` or `workspace.toml` (also in
  `.cocoon/`): a directory, a broken symbolic link, a named pipe or a file your user
  cannot read, in the project or in a directory above it that the search for the config
  file reaches. Depending on the command and on what was wrong, cocoon said that no config
  file or no project plugin was found, waited forever for a named pipe, went on without
  the project's plugins or without reading the wrong file, or used another config file it
  found and exited 0; `cocoon init` said that a named pipe or a file your user cannot read
  already exists and to use `--force` to overwrite it; and `cocoon init` and
  `cocoon plugin scaffold` wrote their files anyway, `cocoon init` even at the other end
  of a broken symbolic link. Every command that looks for the config file now names the
  wrong place, says what it is and how to fix it, and exits 1 without writing anything,
  and `cocoon init` does the same for the places in the project.
- Fix cocoon commands waiting forever when `cocoon.lock`, or a `plugin.toml` or install
  script in `.cocoon/plugins` or `~/.cocoon/plugins`, is a named pipe. They now name it,
  say that it is not a regular file, and exit 1; `cocoon plugin list` shows that plugin as
  one it cannot load, as it does for a `plugin.toml` your user cannot read.
- Fix `--workspace` taking paths that are not a config file your user can read: a
  directory or a file your user cannot read exited with code 1; nothing there, a broken
  symbolic link or a path through a file stopped with a raw `stat` error; a named pipe
  nothing writes to waited forever; and a pipe or a process substitution
  (`--workspace <(…)`, or `--workspace /dev/stdin` fed by a pipe) was read as the config
  file. `--workspace` now takes only a regular file your user can read
  (a `/dev/stdin` fed from a file is still read); for anything else it exits 2,
  names the path, says what it is and says to pass another path.
- Fix `cocoon gen` passing a `[[container.skel]]` `source` that the image build cannot
  copy as your system sees it: one that does not exist, is a broken symbolic link or a
  symbolic link loop, goes through a symbolic link that the image build follows elsewhere
  than your system does (one that is absolute, climbs above the build context or has `..`
  after a name, as the image build reads the build context as `/`), or that your user
  cannot read, also a file or directory inside it. The image build stopped on these,
  copied another file than the one your system sees, or copied a file your user cannot
  read as an empty file. `cocoon gen` and `cocoon gen --check` also stopped with a raw
  `lstat` error when a mount sat inside a `source` directory your user cannot enter. Both
  now stop before writing anything, name the entry (`container.skel.0.source`) and the
  path, and say how to fix it. With `cocoon gen --output`, the `source` is read from the
  output directory, the build context, as the image build reads it.
- Fix `cocoon gen` passing a `~/.cocoon/certs` your user cannot read or enter: the image
  build stopped when it cannot be entered, and left out your certificates without a word
  when it cannot be read. It now stops before writing anything and says how to fix it.
- Fix `cocoon gen` passing a `[home_files]` file that is a broken symbolic link, a
  symbolic link loop or a symbolic link through a file, which stopped `docker compose up`
  with `bind source path does not exist`. It now stops before writing anything and names
  the entry. A symbolic link that leads to a file or a directory still passes, also one
  your user cannot follow.
- Fix `cocoon init` writing `.cocoon/skel/npmrc` and then stopping when it cannot write
  `cocoon.toml` (the project directory is read-only, or `--force` meets a read-only
  `cocoon.toml`). It now checks `cocoon.toml` first and writes nothing.

## [0.21.1] - 2026-12-18

### Removed

- **BREAKING**: Remove the GitHub Pages mirror (`https://sukekyo26.github.io/cocoon/`)
  and `COCOON_PAGES_BASE` of `install.sh`. cocoon is now published only on GitHub
  Releases. If you use that URL or that variable, install with the first command in
  the README. The `cocoon` plugin now downloads from GitHub Releases too: if you
  enable it, update cocoon and run `cocoon gen` (with a `cocoon.lock`, run
  `cocoon lock` first). A Dockerfile from an older cocoon that installs the plugin no
  longer builds once the mirror is gone.

## [0.21.0] - 2026-12-18

### Added

- Add `plugin_scripts` to `[workspace]`. `"files"`, the default, writes the
  install scripts of the plugins to `.devcontainer/plugins/`. `"inline"` writes
  them into the Dockerfile.

### Changed

- **BREAKING**: Change `cocoon gen` to write the install scripts of the enabled
  plugins to `.devcontainer/plugins/<id>/` instead of putting them in the
  Dockerfile, so a diff shows the image and the scripts apart. Run `cocoon gen`,
  and if you commit `.devcontainer/`, commit `plugins/` too. The Dockerfile no
  longer builds without that directory: a `.gitignore` or `.dockerignore` must
  not leave it out. `cocoon gen` deletes the scripts of plugins you disable.
  The next build installs the plugins again. To keep a single Dockerfile, set
  `plugin_scripts = "inline"` in `[workspace]`.

- Change how plugin install scripts run: standard input is now empty, and `$0` is
  the script's path. A command that read standard input used to swallow the rest
  of the script. A script may now have the line `COCOON_PLUGIN_EOF`, except with
  `plugin_scripts = "inline"`.

## [0.20.5] - 2026-12-17

### Added

- Add the `device:<path>` form to `group_add` in `[container]`. When the container
  starts, it looks up the GID of a device that `devices` maps, such as
  `device:/dev/kvm`, and adds the user to that group, so `cocoon.toml` no longer
  needs the host's GID. Names and numbers work as before. For an existing
  container, run `cocoon gen`, then `manage.sh build` and `manage.sh up`.

- Add `min_release_age_days` to `[lockfile]`. With `min_release_age_days = 7`,
  `cocoon lock` takes for `"latest"` the newest version published at least 7 days
  ago, so a release that was just hijacked does not get into the lock. When no
  version is old enough or the date is unknown, a first lock stops, and `--upgrade`
  keeps the locked version and warns. Pinned versions are not checked. A plugin of
  your own tells the dates with `[version.source.releases]` in its `plugin.toml`,
  or with `date_field` when its latest type is `json-list`. An older cocoon
  rejects a `plugin.toml` with `[version.source.releases]`.

- Add the latest type `json-list` to `plugin.toml`, which finds the latest version
  in the list of a `json-list` checksum. A `plugin.toml` that uses it is rejected by
  an older cocoon.

### Changed

- **BREAKING**: Change `cocoon lock` to record the latest `android-studio` and
  `flutter`, which it skipped until now. `cocoon gen` stops on a `cocoon.lock`
  without them: run `cocoon lock` once. `cocoon lock --upgrade` moves them to the
  latest too. When the list of releases cannot be reached, `cocoon lock` stops
  instead of skipping them.

- Change the `android-studio` plugin to find the latest version and the SHA-256 in
  the list of releases that JetBrains publishes, not on Google's download page. A
  build without a lock no longer stops on a pin of an older release. A new release
  is in the list some hours later; until then a pin of it needs `checksum_amd64`.
  The plugin now also installs `jq`.

- Change the error of `cocoon lock` when a request to the upstream fails, to say
  what to do, also in Japanese. A version the upstream does not have: check the
  version in `[plugins].enable`. A 403 or 429 from the GitHub API, which may be
  its request limit: set `GITHUB_TOKEN`, or wait. An invalid `GITHUB_TOKEN`: fix
  or unset it. Until now it was the HTTP status, with the URL more than once. What
  stops the command and the exit code stay the same.

- Change the error of `cocoon lock` when it cannot get a version or a checksum from
  the upstream, to name what to write in `[plugins].enable` and `[plugins.options]`
  to lock without it. Nothing is named where that would not work, such as
  for `rtk` and `copilot-cli` with the `installer` method. For those two, the error
  about a version the upstream does not have no longer says to write a checksum.

- Change `cocoon lock` to stop when a new pin of `bun`, `mise`, `opentofu`, `proto`
  or `uv` has no release on GitHub. Until now a mistyped version got into the lock,
  and the image build failed. When GitHub cannot be asked, the pin is locked as
  before, with a warning. The same goes for a plugin of your own whose latest type
  is `github-release` and checksum type is `none`. If GitHub does not have a release
  for every version of it, remove `[version.source]` from its `plugin.toml`.

## [0.20.4] - 2026-12-17

### Added

- Add the SHA-256 of `aws-sam-cli`, `codex`, `fnm`, `shellcheck` and `shfmt` to
  what `cocoon lock` records, so a build with a lock verifies them. The value
  comes from the GitHub API. Set `GITHUB_TOKEN` if you reach its limit of 60
  requests per hour.

- Add `cocoon lock --download`, which downloads the files GitHub has no SHA-256
  for (uploaded before June 2025), computes it and records it. Plain
  `cocoon lock` downloads no file: it locks such a version, and warns that it
  stays unverified and how much `--download` would download. `cocoon.lock` marks
  both cases, in `checksum_computed` and `checksum_unavailable`.

- Add the SHA-256 of `android-sdk` to what `cocoon lock --download` records, when
  you pin a version. Google publishes no SHA-256 for that file, so plain
  `cocoon lock` leaves it unverified with a warning. On `latest`, `cocoon lock`
  still skips the plugin.

- Add the SHA-256 of `android-studio`, `flutter` and `zig` to what `cocoon lock`
  records, when you pin a version. It comes from the list of releases that
  JetBrains, Flutter and Zig publish, so an `android-studio` pin keeps building
  after a newer release ships. A version the list does not have stops
  `cocoon lock`. On `latest`, `cocoon lock` still skips these plugins.

- Add the checksum type `github-asset` to `plugin.toml`, for a plugin released on
  GitHub without a checksum file. A `plugin.toml` that uses it is rejected by an
  older cocoon.

- Add the checksum type `download` to `plugin.toml`, for a file whose upstream
  publishes no SHA-256: `cocoon lock --download` computes it from `asset_url`.
  `[version.source.latest]` may now be left out of a source with a checksum. An
  older cocoon rejects a `plugin.toml` that does either.

- Add the checksum type `json-list` to `plugin.toml`, for an upstream that lists
  its releases and their SHA-256 in one JSON document. A `plugin.toml` that uses
  it is rejected by an older cocoon.

### Changed

- **BREAKING**: Change `cocoon.lock` to `lock_version = 2`. An older cocoon cannot
  read a lock this version writes, so upgrade cocoon together across a team. This
  version still reads a `lock_version = 1` lock, and `cocoon lock` rewrites it as 2.

- **BREAKING**: Change `cocoon gen` to stop on a `cocoon.lock` that has
  `android-sdk`, `android-studio`, `aws-sam-cli`, `codex`, `flutter`, `fnm`,
  `shellcheck`, `shfmt` or `zig` without a checksum. Run `cocoon lock` once; it
  keeps the locked versions.

- **BREAKING**: Change `cocoon lock` to stop on two kinds of `zig` pin, whose
  checksums it cannot record.
  - `zig=master`, a build that changes daily: write `zig` or `zig=latest`, which
    installs the same build.
  - Zig 0.5.0 and older, which have no arm64 build: use 0.6.0 or newer, or write
    `checksum_amd64` and `checksum_arm64` in `[plugins.options]`.

- Change `[plugins.options]` to take `checksum_amd64` and `checksum_arm64` also for
  a plugin whose checksum `cocoon lock` records; it used to be an error. The
  hand-written value wins over the one in `cocoon.lock`.

- Change the generated `docker-compose.yml` to list the plugins' volumes in
  volume name order. Enabling or disabling a plugin no longer moves the lines of
  the other volumes. The next `cocoon gen` reorders the lines once, and the next
  `docker compose up` then recreates the container once. The volumes keep their
  names, mount places and data; files you put outside the volumes and the host
  mounts are lost with the old container.

- Change the generated `Dockerfile` to list the plugins' apt packages in name
  order. Enabling, disabling or reordering plugins no longer moves the lines of
  the other packages. If the next `cocoon gen` reorders the lines, the next build
  rebuilds the image once from that layer. The plugins' packages stay the same,
  and `[apt].packages` keeps the order you wrote.
  - When one plugin of your own lists a package (`jq`) and another lists the same
    package with an older version (`jq=<version>`), the build can now stop at
    `apt-get install` where it used to pass: depending on the `enable` order, apt
    silently ignored the version. Write the package the same way in both.

- Change the description of the `google-chrome` plugin, shown by
  `cocoon plugin list` and `cocoon plugin show`, to say that the browser works
  with a GUI too. It used to name headless testing only.

### Fixed

- Fix a container with `docker_socket = true` not starting when it was restarted
  after the GID of the host's docker group had changed (after reinstalling
  Docker, for example): it stopped with
  `groupadd: group 'docker-host' already exists`. The group that `id` shows in
  the container is now named after its GID, such as `host-989`, instead of
  `docker-host`. Run `cocoon gen`, then `manage.sh build` and `manage.sh up`, to
  get the fix.

## [0.20.3] - 2026-12-16

### Changed

- **BREAKING**: Change `.devcontainer/manage.sh` to stop (exit 2), without
  touching Docker, on arguments a command does not take. Re-run `cocoon gen` to
  get this.
  - An extra argument used to be ignored: `clean containers volumes` removed
    only the containers, and `rebuild now` ran `rebuild`. Run one command with
    one target at a time. `exec` still passes everything to the container.
  - An empty target, such as `clean "$X"` with `X` unset, used to remove
    everything, volumes included. To remove everything, write `clean` or
    `clean all`.

- **BREAKING**: Change `cocoon gen`, `cocoon gen workspace` and `cocoon lock` to
  refuse a `[locale].timezone` that is not a current IANA timezone name: an
  unknown name (`Asia/Tokio`, `asia/tokyo`), an old name (`Japan`,
  `US/Pacific`) and other `TZ` forms (`JST-9`, `:Asia/Tokyo`, an absolute
  path). Any value used to pass, and the container could silently run on UTC;
  an old name worked on some images only. Write the current name, such as
  `Asia/Tokyo`; for an old name, the error says which. A value with `$`, such
  as `${TZ}`, and an empty value still work as before.

- **BREAKING**: Change `cocoon lock` (and `--upgrade`) to stop, leaving the file
  as it is, on two kinds of `cocoon.lock` it used to call malformed and replace:
  - a lock it cannot read, such as one without read permission (exit 1). Fix its
    permissions, or remove it and run `cocoon lock`.
  - a lock written by a newer cocoon (exit 2). Upgrade cocoon.

- **BREAKING**: Change `docker compose up` to stop with
  `bind source path does not exist` when the workspace or a `[home_files]` file
  is not on the host. Docker used to create an empty directory there and start
  the container with it. Re-run `cocoon gen` to get this. Two cases now stop:
  - A project started from inside a cocoon container (`docker_socket = true`)
    whose path there differs from the host's; its workspace used to be empty.
    Start it on the host, or make the two paths the same. `manage.sh up` and
    `manage.sh rebuild` say so when they fail inside a container.
  - A `[home_files]` file missing on the host. Run `cocoon gen` on the host,
    or create the file with `touch`.

  Empty directories from earlier starts stay on the host and keep the start from
  stopping: check that they are empty and delete them with `rmdir`.

- **BREAKING**: Change `cocoon gen`, `cocoon gen workspace` and `cocoon lock` to
  refuse a project or user plugin whose `name` in `plugin.toml` has a line break,
  a tab or another control character. A line break used to put the rest of the
  name into the generated Dockerfile as a line of its own. Write the name on one
  line, with spaces. `cocoon plugin scaffold` refuses such a `--name` too, a tab
  for example.

### Fixed

- Fix the messages about a project or user plugin that cannot be loaded:
  - `cocoon plugin show` and `cocoon plugin pin` name the `plugin.toml` to edit
    by its path on disk, as `cocoon gen` does, not `<id>/plugin.toml`, and no
    longer say to remove the id from `[plugins].enable`.
  - When `plugin.toml` or its directory cannot be read (its permissions, for
    example), these commands, `cocoon gen` and `cocoon lock` say which file it
    is and what to do.
  - `cocoon plugin list` keeps such a plugin on one line, in your language, and
    points at `cocoon plugin show <id>` for the reason. An error of several
    lines used to break the table.

- Fix `cocoon plugin list` breaking its table when a project or user plugin has a
  line break, a tab or another control character in its `description` or `url`.
  Each plugin now takes one line, with a space in place of those characters.

- Fix the messages about a `cocoon.lock` that stops a command:
  - For a lock written by cocoon 0.20.1 or earlier, `cocoon gen` and
    `cocoon lock --check` no longer say that a plugin's checksum source changed;
    they say that the lock has no record of it, or a different one.
  - The reason a lock is malformed, such as an empty version, is now in Japanese
    too when cocoon speaks Japanese.
  - When the lock cannot be read, `cocoon gen` and `cocoon lock --check` now say
    what to do, in the user's language.

- Fix `cocoon lock`, `cocoon lock --check` and `cocoon gen workspace` accepting
  a different `checksum_amd64` and `checksum_arm64` in `[plugins.options]` for a
  plugin that downloads the same file on every architecture, such as
  `android-sdk`. They now stop, as `cocoon gen` always did, and all of them name
  the entry (`plugins.options.<id>.checksum_arm64`) in your language. Keep only
  one of the two, or give both the same value.

- Fix `cocoon lock` keeping in `cocoon.lock` the checksum of an architecture that
  the plugin no longer lists in `[metadata].arches`. `cocoon lock --check` still
  passes a lock that has one.

- Fix seven plugins not installing an apt package they need. It showed only
  when `[apt].packages` lacked the package and nothing else installed it; the
  packages `cocoon init` selects by default include all of them. Each plugin
  now installs its own:
  - `aws-cli` and `aws-sam-cli` (`unzip`), `nerd-fonts` and `zig`
    (`xz-utils`): the image build failed.
  - `rust` (`gcc` and `libc6-dev`): `cargo build` failed with
    ``linker `cc` not found``.
  - `mise` (`libatomic1`): installing Node.js 25 or later, the latest LTS
    included, failed.
  - `lazygit` (`git`): `lazygit` did not start.

## [0.20.2] - 2026-12-16

### Added

- New `fnm` plugin ([Schniz/fnm](https://github.com/Schniz/fnm)), a Node.js
  version manager. Run `fnm install` and `fnm use` in the container; changing
  to a directory with a `.nvmrc` or `.node-version` switches the version by
  itself. The versions you install are kept in a volume when the container is
  recreated. Scripts and other shells that read no rc file use fnm's default
  version; on `image = "node"` they find the image's own Node.js first. With
  the `node` plugin also enabled, fnm's Node.js comes first.

### Changed

- **BREAKING**: Change cocoon to stop when a directory holds a config file both
  directly (`cocoon.toml` or `workspace.toml`) and in `.cocoon/`: `cocoon gen`,
  `cocoon lock` and the `cocoon plugin` commands name both files and exit 1,
  writing nothing. The one in the directory used to win silently. `--workspace`
  naming one of them still works. `cocoon init` now also counts
  `.cocoon/cocoon.toml` and `.cocoon/workspace.toml` as an existing config: it
  refuses without `--force`, `--force` rewrites that file in place, and with
  config files in both places it stops the same way, with or without `--force`.
  Run inside a directory named `.cocoon`, init checks and writes for its
  parent's project.

- **BREAKING**: Change `cocoon.toml`, `plugin.toml` and `cocoon.lock` to refuse
  table and key names that differ from the documented ones only in case
  (`[CONTAINER]`, `Image`, `[install.ENV]`). They used to be read as the
  lower-case name, and two such tables were merged with the later value
  silently winning. Every command that reads these files, and
  `cocoon plugin pin --write` before it writes, now stops on them as unknown
  fields and names the spelling to use. Keys you name yourself, such as those
  under `[env]` or `[volumes]`, keep their case.

- Stop `cocoon plugin pin --write`, as `cocoon gen` does, on a config file
  gen cannot read: unknown tables and keys, values of the wrong type, the
  removed top-level `[shell]` and `[plugins.versions]`, or text that is not
  valid TOML. It now gives gen's error and exits 1, and leaves the file
  unchanged. It used to rewrite the file on the first three, and on
  `[plugins.versions]` and invalid TOML it gave its own error with exit 2.
  Values gen's checks refuse, such as an empty `username`, still pass, so
  `--write` can still fix a bad pin.

- **BREAKING**: Change `cocoon gen` to stop, with the entry named, on config
  values that the generated files read as something else or cannot hold:
  - a `[[container.skel]]` `source` or `target` with a segment holding
    anything but letters, digits, `.`, `_`, `+` and `-`, or a `.` segment.
    The Dockerfile `COPY` expanded a `$` and matched a wildcard (`*`, `?`), so
    a different file could be copied silently; names with `@`, `,`, `=`, `%`,
    `#`, `!`, `&`, `(`, a `~` inside, or non-ASCII letters are refused too. To
    seed such a file, put it in a directory and name the directory as
    `source`: the names inside it are not checked;
  - a `.` segment in a `[home_files].files` entry (`a/./b`);
  - a `[volumes]` key that starts with `.` (Docker Compose mounted the host
    path `.devcontainer/<key>` instead of a volume) or holds a space, `:` or
    `$`, and the same characters in a sidecar's `volumes` key;
  - a `:` outside `${…}` in a `[[mounts]]` or sidecar `mounts` `source`
    (Docker Compose took the rest as the container path), and a `source` that
    does not start with `/`, `.`, `~` or `$` (Docker Compose read it as a
    volume name).

- Accept `+` in `[home_files].files` entries and in `[workspace].dir`, as in
  the container paths of `[volumes]` and `[[mounts]]`.

- **BREAKING**: Refuse `COMPOSE_*` names, `CONTAINER_SERVICE_NAME`, and
  (outside `[container.env]` and `[install.env]`, which already refused them)
  `HOME`, `USER`, `USERNAME` and `COCOON_*` in `[env]`, `[container.env]`,
  `[container.shell.env]` and a plugin's `[install.env]`. Each of these reaches
  the container's environment, where every `docker compose` run reads
  `COMPOSE_*` ahead of a project's `.env`: with `COMPOSE_PROJECT_NAME` set,
  another cocoon project started in the container took this container's project
  name, and its `manage.sh clean` stopped and removed this container.
  `COCOON_USER` in `[env]` kept the container from starting. To set a
  `COMPOSE_*` name for one command, put it before the command. Sidecar
  `[services.<name>.env]` is unchanged. A plugin's `[install].build_args` and
  `[install.extra_versions]` env names now refuse `CONTAINER_SERVICE_NAME` too,
  as they refuse the other names cocoon sets.

- **BREAKING**: Refuse `TZ`, `LANG`, `LANGUAGE` and `LC_*` in `[env]`,
  `[container.env]` and a plugin's `[install.env]`, and `PATH` in `[env]`. With
  `[locale]` set, they silently overrode it or had no effect, and a `PATH` in
  `[env]` replaced the image's: the plugins' tools were not found, or the
  container did not start. Write the time zone and language in `[locale]`, and
  `PATH = "$PATH:<dir>"` in `[container.env]`. `[container.shell.env]` still
  takes all of them, for your own shells only, and is the place for what
  `[locale]` cannot say, such as `LC_ALL = "C"`. The warning for a `TZ` in
  `[env]` that differs from `[locale].timezone` is gone, as that is now an
  error.

- **BREAKING**: Change `[volumes]` to take only dirs below the home
  (`/home/${USERNAME}/…`) that are not inside another volume. `cocoon gen`,
  `cocoon gen workspace`, `cocoon lock` and `cocoon lock --check` now stop with
  the entry named on:
  - a value that is not below the home, such as the home itself, `/home`,
    `/etc`, `/var/lib/docker` or `/opt/data`. Docker fills a named volume from
    the image only while it is empty, so after the first start a rebuilt image
    no longer reached what the volume covered: the shell rc, the
    `[[container.skel]]` files and the refreshed `~/.local` and plugin dirs in
    the home, and packages, apt's records and cocoon's setup outside it. Keep a
    place outside the home with a bind mount in `[[mounts]]`;
  - a value inside a volume of cocoon's (`~/.local`, `~/.cocoon`) or of an
    enabled plugin (`~/.config/foo` with starship), inside `~/.image-sync`, or
    at the shell's rc file. The place inside a volume already persists, so drop
    the entry or put it outside, such as `/home/${USERNAME}/.my-tool`.

  `cocoon gen` already stopped on `~/.local`, `~/.cocoon`, `~/.image-sync` and
  the workspace itself; the other three commands now do too.

- **BREAKING**: Change a sidecar's `ports` to follow the `[ports].forward` rule:
  short-form strings or tables with `target`, `published`, `host_ip`,
  `protocol`, `mode`. An integer (`6379`), a Compose variable
  (`"${PORT}:6379"`) and `"127.0.0.1::6379"` used to pass and now stop
  `cocoon gen` with the entry named: write `"6379"` or `{ target = 6379 }`, the
  port number itself, and `{ target = 6379, host_ip = "127.0.0.1" }`.
  `cocoon gen` also stops on a `command` that is neither a string nor an array
  of strings, and on a TOML date or time in `healthcheck`.

- Stop `cocoon gen workspace`, `cocoon lock` and `cocoon lock --check`, as
  `cocoon gen` does, on mounts and volumes that clash. They used to pass:
  - a `[[mounts]]` target, a `[home_files]` entry or the workspace at a place
    another mount uses (`[container].docker_socket` included) or at `~/.local`,
    `~/.cocoon` or `~/.image-sync`;
  - two volumes of the generated compose with one key or Docker volume name (a
    `[volumes]` key equal to `local`, `cocoon`, a plugin's volume or a
    sidecar's `<sidecar>_<key>`);
  - a plugin volume at `~/.local`, `~/.cocoon` or `~/.image-sync`.

- **BREAKING**: Change a project or user plugin layer to stop on an entry that
  is not a plugin directory, instead of silently ignoring it. A file, a broken
  symlink or a symlink to a file named like a plugin id (`.cocoon/plugins/go`,
  `~/.cocoon/plugins/go`) now stops `cocoon gen`, `cocoon lock`,
  `cocoon plugin show` and `pin` with the entry and what to do, and
  `cocoon plugin list` shows the reason on that id's row. Before, a built-in or
  user plugin of the same id was used without a word. `.cocoon/plugins` or
  `~/.cocoon/plugins` (or its parent `.cocoon`) that is a file, a broken
  symlink or cannot be read, or a parent directory on its path that cannot be
  searched (such as `$HOME`), now stops these commands too and names the path
  to fix, instead of being treated as absent. Names that are not plugin ids,
  such as `.DS_Store`, `README.md` or a `.git` directory, are ignored, and a
  `.git` directory no longer shows up in `cocoon plugin list` or as
  `plugin .git overridden by user` in `cocoon gen`.

- **BREAKING**: Change a `[plugins.methods]` or `[plugins.options]` key missing
  from `[plugins].enable` to stop `cocoon gen`, `cocoon lock` and
  `cocoon lock --check` with the same message naming the entry
  (`plugins.methods.<id>`, `plugins.options.<id>`), in your language. Before,
  `[plugins.methods]` passed without a word, and `[plugins.options]` stopped
  only `cocoon gen`, with an English-only message.

- **BREAKING**: Change `cocoon.lock` to record where each entry's checksums were
  fetched from (`checksum_source_hash`). A lock written by v0.20.1 or earlier
  that holds fetched checksums has no such record, so `cocoon gen`,
  `cocoon gen --locked` and `cocoon lock --check` stop on it with exit code 2:
  run `cocoon lock` once. Older cocoon versions refuse the new lock. These
  commands used to pass a lock whose checksums came from another place than the
  plugin now declares (`[version.source.checksum]` or `[version.source.arch]`
  changed, or the plugin stopped fetching checksums) and baked the old checksums
  into the Dockerfile, and `cocoon lock` kept them. They now stop, and
  `cocoon lock` fetches the checksums again at the locked version.

- Name the plugin overridden in `~/.cocoon/plugins/` when `cocoon gen`,
  `cocoon gen --locked` or `cocoon lock --check` stops on a `cocoon.lock` that
  no longer matches because of it, and when `cocoon lock` skips it. The user
  layer is not committed, so such an override can make the committed lock stale
  on other machines; move it to `.cocoon/plugins/` to share one lock.

### Fixed

- Fix `cocoon gen` with a config file in `.cocoon/` (`.cocoon/cocoon.toml` or
  `.cocoon/workspace.toml`): it now generates exactly what the same file in the
  project root generates. `.devcontainer/` and the `.code-workspace` used to
  land in `.cocoon/`, only `.cocoon/` was mounted, the Compose project was
  named `.cocoon`, which Docker Compose refuses, project plugins were looked up
  in `.cocoon/.cocoon/plugins/`, and skel and relative paths were read from
  `.cocoon/`. `cocoon.lock` stays beside the config file. `cocoon init` run
  inside `.cocoon/` now writes the skel file and `.env.local` under the project
  root too.

- Fix `cocoon plugin pin --write` replacing a symlinked config file with a
  regular file and leaving the file it led to without the pin. It now rewrites
  that file and keeps the symlink. When that file's directory is not writable
  it stops with exit 1 and changes nothing.

- Fix the errors for a config file, `plugin.toml` or `cocoon.lock` that does
  not decode being in English in a Japanese environment: an unknown key or
  table, a name in the wrong case, a syntax error, and the hints to move
  `[plugins.versions]` and a top-level `[shell]` are now translated, with the
  same line window. `cocoon plugin pin --write` now gives the same
  `[plugins.versions]` hint as `cocoon gen`.

- Fix the `[services.<name>]` example in `docs/configuration.md` and in the
  `cocoon.toml` that `cocoon init` writes: it set the sidecar's variables with
  `environment`, which is not a key, so `cocoon gen` stopped on the copied
  example. The key is `env`.

- Fix `cocoon lock` and `cocoon lock --check` accepting `[plugins]` settings
  the enabled plugin does not take, and `cocoon gen` stopping on them with an
  English-only message that did not name the entry. A `[plugins.methods]`
  method the plugin does not declare, a `[plugins.options]` key it does not
  declare or an array on a single-value key, a hand-typed checksum the plugin
  cannot use, a pin or a `[plugins.options]` table on a plugin that is not
  version_capable now stop `cocoon gen`, `cocoon gen workspace`, `cocoon lock`
  and `cocoon lock --check` with the same message naming the entry
  (`plugins.methods.<id>`, `plugins.options.<id>.<key>`,
  `plugins.enable.<index>`) and what the plugin declares, in your language.
  Before, `cocoon lock` recorded an undeclared `[plugins.options]` key in the
  lock, and with a lock in place `cocoon gen` and `cocoon lock --check` said
  the lock was stale (exit 2) instead of naming the key; they now exit 1.

- Fix `cocoon gen` and `cocoon init` accepting a one-character
  `[container] service_name` such as `s`, which Docker Compose then refused
  as a `container_name`. Both now stop before writing, and the error for a
  bad `service_name` says which names work: 2 or more characters, starting
  with a lowercase letter. A one-character sidecar name
  (`[services.<name>]`) still works.

- Fix `cocoon gen` writing the project directory's name as
  `COMPOSE_PROJECT_NAME` in `.devcontainer/.env` even when Docker Compose
  refuses it (a `.`, a space or a non-ASCII letter, as in `my.app`, `my app`
  or `café`), so `docker compose` and `manage.sh` stopped with `invalid
  project name`. The name is now made as Docker Compose makes one from a
  directory name: lowercased, with every character other than `a-z`, `0-9`,
  `_` and `-` dropped and a leading `-` or `_` dropped (`my.app` gives
  `myapp`). A name that already worked is unchanged. When nothing is left
  (a name of only Japanese letters, `...`), `cocoon gen` stops before
  writing and asks to rename the directory.

- Fix `cocoon gen` writing a docker-compose.yml whose top-level volumes clash:
  a `[volumes]` key or a plugin's volume equal to a sidecar's
  `<sidecar>_<key>` (or two sidecars', such as `a`'s `b_c` and `a_b`'s `c`)
  gave one key twice and docker compose could not read the file, and a sidecar
  volume whose Docker name equals one of the main service's (sidecar `app_db`'s
  `a` and `[volumes]` `db_a` with `service_name = "app"`) silently shared
  one volume. `cocoon gen` now stops with the entry and the other volume. The
  errors for a `[volumes]` key cocoon uses itself (`local`, `cocoon`), a
  `[volumes]` key equal to a plugin's volume, two plugins with one volume name,
  and a volume on `~/.local`, `~/.cocoon` or `~/.image-sync` now name the
  entry and come in the user's language. A `[volumes]` entry at a plugin
  volume's place now merges into it with a warning even when its key is the
  volume name of that or another enabled plugin (`[volumes] aws =
  "/home/${USERNAME}/.gcloud"` with `aws-cli` and `gcloud` enabled); this
  was an error before.

- Fix a sidecar's `command` array and `ports` table reaching
  `docker-compose.yml` as one string (`"[redis-server --appendonly yes]"`,
  `"map[target:80]"`). An array `command` is now a YAML sequence and a table
  port a long-syntax mapping.

- Fix `.devcontainer/manage.sh` acting on another project when the shell
  exports `COMPOSE_PROJECT_NAME`: `clean` removed that project's containers
  while its prompt named this one. Every command now passes the project name
  from `.devcontainer/.env` to `docker compose -p`, and stops before calling
  Docker when that name is missing, set twice, or not a valid compose project
  name (quoted, with a comment, CRLF): re-run `cocoon gen` to rewrite the file.

- Fix the commands cocoon tells you to run starting or building another
  project when the shell exports `COMPOSE_PROJECT_NAME`: docker compose takes
  the shell's name ahead of `.devcontainer/.env`. `.devcontainer/manage.sh`
  gains `up` (start the container, always detached) and `build` (build the
  image with the cache), which pass the `.env` project name as `manage.sh`'s
  other commands do, and the next steps of `cocoon init` and `cocoon gen`, the
  README, the generated Dockerfile's `USERNAME` check and the `[volumes]`
  comment of `cocoon init` now name `manage.sh up`, `manage.sh build` and
  `manage.sh clean volumes` instead of `docker compose`. VS Code's "Reopen in
  Container" also prefers a `COMPOSE_PROJECT_NAME` in its own environment,
  which cocoon cannot override: the README says how to avoid it.

- Fix the next steps of `cocoon gen`, `cocoon init` and `cocoon gen workspace`
  naming a path that did not work from the current directory. `cocoon gen`
  always printed `.devcontainer/docker-compose.yml` and
  `./.devcontainer/manage.sh`, also when run from a subdirectory or with
  `--output` or `--workspace`; a path with a space was printed
  unquoted in `code <path>`. They now print the path of the file itself,
  starting with `./` inside the current directory and absolute outside it,
  quoted for the shell when needed.

- Fix `cocoon gen` saying nothing when a `[[container.skel]]` file lands in a
  named volume (a `[volumes]` entry, a plugin's volume such as starship's
  `~/.config`, or `~/.cocoon`). The volume takes the file only on the first
  start, so a changed file did not reach the container after a rebuild. `cocoon
  gen` now warns with the entry and the volume; `~/.local` and the plugin
  volumes refreshed from the image are not warned about.

- Stop the image-sync copy from overwriting the host's files when a `[[mounts]]`
  entry targets a plugin's `refresh_volumes` dir (`~/.bun` with bun). The bind
  replaces the plugin's volume there, so the copy now skips it, and `cocoon gen`
  warns that the plugin's files from the image are not in the container: keep
  them in the host dir, or choose another target.

- Fix fish not picking up a rebuilt image's shell setup when `~/.config` is a
  volume (the `starship`, `github-cli` and `android-studio` plugins, or a
  `[volumes]` entry): `[container.shell]` aliases and env and the plugins' rc
  lines stayed as the first image wrote them. cocoon now writes the fish rc to
  `~/.cocoonrc.fish`, outside every volume, and `/etc/fish/config.fish` reads
  it for the user. In a container whose `~/.config` volume already exists,
  fish still reads the older image's `~/.config/fish/config.fish` after the
  new rc, so its old values win: delete that file.

- Fix the image build failing with `groupadd: group 'ubuntu' already exists`
  when `username` is the name of the base image's own uid 1000 account
  (`ubuntu` on ubuntu:24.04, `node` on the node images): that account and its
  home are now removed first, so the home is made as for any other name, with
  the `[[container.skel]]` files. A name the image uses for another id (`root`,
  `daemon`, `users`) stops the build with a message saying to choose another
  `username`.

- Fix `[locale].timezone` having no effect, with no warning, on
  `image = "ubuntu"` when no other package brings in the time zone data: the
  container stayed on UTC. With the packages `cocoon init` selects by default
  this happened on 22.04; on 24.04 and 26.04 they bring the data in. cocoon now
  installs `tzdata` in every image, so a `TZ` in `[container.shell.env]` works
  too. An ubuntu image that did not have it grows by about 2.4 MiB (6.7 MiB on
  22.04). If you list `tzdata` in `[apt].packages`, `cocoon gen` now warns that
  it is redundant; remove it. The comment `cocoon init` writes no longer says
  that `timezone` defaults to the host's: without it, the image's default
  applies (usually UTC).

- Fix the `node` plugin installing a Node.js that does not start
  (`libatomic.so.1: cannot open shared object file`). It happened with
  Node.js 25 and later, the latest LTS included, when neither the base image
  nor another package brought `libatomic1`, as `build-essential` does; the
  packages `cocoon init` selects by default include it. The plugin now
  installs `libatomic1` itself, and the image build stops when the installed
  `node` does not start.

- Fix the `rtk` plugin's `binary` method putting `LICENSE` and
  `LICENSE-ENGINE` in `~/.local/bin` beside `rtk` for rtk 1.0.0 and later
  (`latest` included): it now extracts only `rtk`. Files it put there
  before stay in the `~/.local` volume; delete them.

- Fix the `rtk` plugin failing on amd64 with a version before 0.23.0 by
  downloading a file rtk does not publish (rtk's static build for amd64
  starts at 0.23.0). Both the `installer` and `binary` methods now stop
  before the download and ask for `rtk=0.23.0` or later, as they do for a
  version before 1.2.0 on arm64.

## [0.20.1] - 2026-12-14

### Added

- Add `[install].refresh_volumes` to `plugin.toml`: a plugin lists the
  `[install].volumes` entries that hold its tool, and the container copies the
  image's files into those volumes on the first start after the image changes.
  Files you added to the volume are kept. See
  [`docs/plugins.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/plugins.md).

- Add `[metadata].arches` to `plugin.toml`: a plugin that installs only on
  some architectures lists them (`arches = ["amd64"]`), and `cocoon gen` and
  `cocoon lock` then ask for the checksums of those architectures only. Left
  out, a plugin supports both `amd64` and `arm64`, as before. When you add an
  architecture to `arches`, `cocoon lock` fetches its missing checksum at the
  locked version, and `cocoon lock --check` reports the lock as out of date
  until then. See [`docs/plugins.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/plugins.md).

- Add `[version].upstream_checksum` to `plugin.toml`: a plugin whose checksum
  `cocoon lock` cannot record, but whose install script verifies the download
  against the checksum the upstream publishes and fails without one, sets
  `upstream_checksum = true`. `cocoon gen` then prints an info note instead of
  the unverified-download warning. `cocoon plugin scaffold` writes it for the
  binary and archive templates. A `plugin.toml` that sets it is rejected by
  older cocoon versions. See [`docs/plugins.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/plugins.md).

- Add `[version].shared_checksum` to `plugin.toml`: a plugin whose install
  script downloads the same file on every architecture sets
  `shared_checksum = true`, and `cocoon gen` then passes its one checksum to
  both architectures. `android-sdk` and `nerd-fonts` set it. Two different checksums for such a plugin stop `cocoon gen`.
  It is rejected with `verify = "pgp"`, without `version_capable = true`, and
  when `[version.source]` uses `${arch}`. See [`docs/plugins.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/plugins.md).

- Add `[container.env]` to `cocoon.toml`: environment variables written into
  the image as a Dockerfile `ENV`, so non-interactive shells, `docker exec`
  and root see them too (`[container.shell.env]` only reaches the shell rc
  file). Values that the build cannot expand (`$HOME`, `$USER`, `$(cmd)`,
  `~`) and a `PATH` without `$PATH` are rejected with a hint. See
  [`docs/configuration.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.md#containerenv).

### Changed

- **BREAKING**: Change `cocoon gen` to check every container path in
  `cocoon.toml` by one rule: `[volumes]` values, `[[mounts]].target`, and a
  sidecar's `volumes` values and `mounts` targets must be absolute, with
  segments of `[A-Za-z0-9._+-]` and the `${USERNAME}` placeholder only and no
  empty, `.` or `..` segment (one trailing `/` is fine). Values that passed
  before now stop `cocoon gen` with the key and the value: a relative path,
  whitespace, `;`, `$`, `:` or a quote in a `[volumes]` value (which changed
  the generated `RUN` line or the compose volume spec), a `.` or `..` segment
  in any of them, and a sidecar path with any of these. Write the path it
  leads to, such as `/home/${USERNAME}/.cache`. A `[[mounts]].target` may now
  hold `+`.
  For your own plugins: an `[install].volumes` entry must be
  `/home/${USERNAME}/<name>` with `<name>` of `[A-Za-z0-9._-]` holding a character
  other than `.` (`[install].path` keeps its rule, now shared with these).
  See [`docs/configuration.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.md#volumes).

- Change how `~/.local` receives the image's files: the container copies them
  into the `~/.local` volume only on the first start after the image changes,
  not on every start, so a file you changed there (for example a self-updated
  tool) is no longer reset by a plain restart. A failed copy now prints a
  warning with the next step to `docker logs` and the container still starts,
  where it used to stop the container from starting.
- Change the interactive prompts of `cocoon init` and `cocoon plugin scaffold`
  to the v2 releases of the Charm libraries (huh, Bubble Tea, Bubbles, Lip
  Gloss). The prompts no longer ask the terminal for its background colour and
  always use the colours meant for a light background, so on a dark terminal
  the titles and highlights look different. The Yes/No buttons of the
  `cocoon plugin scaffold` confirm prompts now sit at the left. With
  `NO_COLOR` set, bold and reverse video stay (only colours are dropped). With
  `TERM=dumb`, the line-by-line prompts now keep colour escape codes in their
  titles even when `NO_COLOR` is set.

- **BREAKING**: Change `cocoon gen` and `cocoon lock` to stop with an error,
  instead of a warning, when `[plugins].enable` names a plugin that no layer
  resolves, and to write nothing. A configuration that used to build an image
  without that plugin now fails. For an id that no project
  (`.cocoon/plugins/<id>/`), user (`~/.cocoon/plugins/<id>/`) or built-in
  plugin has, the error says to check the spelling with `cocoon plugin list`,
  put your own plugin in one of those directories, or remove the id from
  `[plugins].enable`; with a version (`"<id>=<version>"`) or a `cocoon.lock`
  entry, the same error replaces one that said the plugin was not enabled. A
  project or user directory without `plugin.toml` is named, and the error says
  when it hides a user or built-in plugin of the same id.

- **BREAKING**: Change `cocoon gen` to stop, and write nothing, when
  `cocoon.lock` no longer matches the config file, instead of building with the
  lock's recorded version, checksums and `[plugins.options]` values. It applies
  the same check as `cocoon lock --check`: a version pin, a plugin added to or
  removed from `[plugins].enable`, or a `[plugins.options]` value changed since
  the last `cocoon lock`. `cocoon gen`, `cocoon gen --locked` and
  `cocoon lock --check` now stop with the same message and exit code 2, for a
  malformed lock too. Run `cocoon lock`, then `cocoon gen`. `cocoon gen --locked`
  also stops when there is no `cocoon.lock` and a plugin can be locked, and
  `cocoon gen workspace` no longer reads the lock. `cocoon plugin pin --write`
  now says to run `cocoon lock` next when the project has a lock.

- **BREAKING**: Change a plugin's `plugin.toml` to reject `HOME`, `USER`,
  `USERNAME` and any `COCOON_*` name in `[install.env]`,
  `[install].build_args` and `[install.extra_versions].<key>.env`, as
  `[container.env]` already does: cocoon and the container user set these.
  The error names the plugin's file and key; give the variable another name.

- **BREAKING**: Change a plugin's `plugin.toml` to reject `TAR_OPTIONS` in
  `[install].build_args` and `[install.extra_versions].<key>.env`: cocoon now
  sets it in every install RUN. Give the variable another name.

- **BREAKING**: Change how a plugin adds to `PATH`: it lists its directories
  in the new `[install].path`, and cocoon places them. `PATH` in
  `[install.env]` is rejected with the line to write instead, naming the
  plugin's file. To move a plugin, split the old value at `:`, drop `$PATH`,
  and write each variable out (`$GOPATH/bin` becomes
  `/home/${USERNAME}/go/bin`; `${USERNAME}` is the only variable allowed).
  A directory you appended (`"$PATH:/x"`) is now also put in front in
  interactive shells. Install scripts keep finding the earlier plugins'
  tools by name during the build, and no plugin writes `PATH` lines into the
  login shell's rc file any more. See
  [`docs/plugins.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/plugins.md#plugin-directories-on-path).

- Change where the plugins' directories sit in `PATH`: the image's `PATH`
  now ends with them, after the system directories. Interactive shells (the
  VS Code terminal, `bash -i`), bash and sh login shells (`bash -lc`) and
  fish (`fish -c` too) put them in front. Where the image
  also has a command of the same name, `bash -c`, `sh -c`, `docker exec`,
  zsh's `-c` / `-lc` and `[dockerfile].post_plugins` now run the image's: for
  example a language image's `node` or `python` over the one proto, mise or
  uv installed, or an apt `java`, `git` or `cmake` over mise's or proto's.
  Run such a command from an interactive or login shell (`bash -lc`), call it
  by its full path, or prepend its directory in `[container.env]` (see
  [`docs/configuration.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.md#containerenv) for the
  caveat for root).

- Change the `[dockerfile]` fragments so that a `USER` or `SHELL` set in one
  applies only inside it: cocoon puts back `USER root` and
  `SHELL ["/bin/sh", "-c"]` after `pre_user_setup`, and
  `SHELL ["/bin/sh", "-c"]` after `post_plugins`. A `SHELL` set in
  `pre_user_setup` no longer reaches `post_plugins`; repeat it there if you
  need it. A fragment that sets `HOME` or `USERNAME` (with `ENV` or `ARG`) now
  stops the build with a message naming the fragment; starting a stage with
  `FROM` in a fragment is not supported. See
  [`docs/configuration.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.md#dockerfile).

- **BREAKING**: Change the `android-studio` plugin to stop the build when it
  cannot verify the download, instead of installing it unverified. Without
  `checksum_amd64`, the install step takes the SHA-256 from the
  https://developer.android.com/studio table, which lists only the current
  release: a pinned older release, or an unpinned build when the table cannot
  be read, now fails before the download. To keep building an older pin, set
  `checksum_amd64` in `[plugins.options].android-studio`; the error shows a
  `curl … | sha256sum` command for the value. That hashes the file the server
  sends now, unchecked against any published value, and only lets later builds
  notice if the file changes. Pin the version before setting the checksum:
  without a pin, the next release no longer matches.

- Change the `android-sdk` plugin to stop an unpinned build on arm64 before
  any download and ask for a pin: the latest command-line tools' `sdkmanager`
  runs `bin/android`, an x86-64 binary, so they cannot install on arm64. Pin a
  Java-only release in `[plugins].enable`, such as `"android-sdk=14742923"`
  (20.0). When a pinned release fails at `sdkmanager` on arm64 and ships
  `bin/android`, the error now says so.

- **BREAKING**: Change the `rtk` plugin to install the static (musl) build on
  arm64, as it does on amd64. The glibc build it installed before needs glibc
  2.39, so it did not run on Debian 12 or Ubuntu 22.04. rtk publishes the
  static arm64 build from 1.2.0, so on arm64 a version before 1.2.0 now stops
  the build before the download, with both the `installer` and `binary`
  methods, and `cocoon lock` stops on such a pin on any host, as the release
  has no file to record a checksum for. `cocoon.lock` now records the static
  build's checksum for arm64: a lock written before this change makes the
  `binary` method stop on arm64 with a checksum mismatch, and a lock that holds
  a version before 1.2.0 for `rtk` or `rtk=latest` makes the build stop as
  above. For either, delete rtk's `[[plugins]]` entry in `cocoon.lock` and run
  `cocoon lock`; replace a `checksum_arm64` you set in
  `[plugins.options].rtk` with the static build's value.

- **BREAKING**: Change the `node` plugin to set npm's global prefix in the
  container user's `~/.npmrc` (`prefix=${HOME}/.npm-global`) instead of the
  `NPM_CONFIG_PREFIX` image `ENV`. Root saw that `ENV` too, so root's
  `npm install -g` wrote root-owned files into the user's `~/.npm-global`;
  root's `npm install -g` now goes to `/usr/local/node`. The image no longer
  has `NPM_CONFIG_PREFIX`. If you share the host's `~/.npmrc` through
  `[home_files]`, it hides the image's file, and the user's `npm install -g`
  fails with `EACCES` until the host file has the `prefix=` line. See
  [`docs/configuration.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.md#language-image-path-auto-injection).

### Removed

- **BREAKING**: Remove the `deno` plugin and the `denoland/deno` base image.
  `image = "denoland/deno"` is now refused by `cocoon gen` and
  `cocoon init --image`. Leaving `deno` in `[plugins].enable` stops `cocoon gen` and
  `cocoon lock` with an error: remove it, or copy
  `internal/plugin/catalog/deno/` from cocoon v0.20.0 to
  `~/.cocoon/plugins/deno/` or `.cocoon/plugins/deno/` (see
  [`docs/plugins.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/plugins.md)) and use it with another base image.

### Fixed

- A project or user plugin directory placed as a symlink
  (`.cocoon/plugins/<id>` or `~/.cocoon/plugins/<id>` linking to a directory)
  is now that layer's plugin in `cocoon gen`, `cocoon lock` and
  `cocoon plugin list` / `show` / `pin`. Before, it was skipped, and a
  built-in plugin of the same id was used without a word.
  `cocoon plugin show`, `pin` and `list` on a plugin directory without
  `plugin.toml` now name the directory and what to do, as `cocoon gen` does.

- Fix the error for a project or user plugin's `plugin.toml` naming only
  `<id>/plugin.toml`: it now names the file in `.cocoon/plugins/` or
  `~/.cocoon/plugins/` that needs the change.

- Fix validation errors in `plugin.toml` and `cocoon.toml` that named the
  field twice. `install.volumes: volumes contains duplicate entries` now
  reads `install.volumes: contains duplicate entries`, and
  `ports.forward.0.target: target must be an integer` reads
  `ports.forward.0.target: must be an integer`.

- Fix a plugin's `[install.env]` written as an inline table
  (`env = { … }`), as dotted keys (`env.X = …`) or with a comment after the
  `[install.env]` header producing no `ENV` line in the Dockerfile. Every TOML
  form now gives the same `ENV` lines in the order written. `cocoon gen` stops
  with an error naming the key when the same key is declared twice, such as
  under both `[install.env]` and `[install.ENV]`.

- Fix `cocoon plugin pin --write` reporting success while writing a
  `cocoon.toml` that no longer parses, or that enables a different set of
  plugins, when `[plugins]` or `[plugins.methods]` was written as an inline
  table or with dotted keys, a header had spaces or quotes, or the `enable`
  array held a comment, a `'literal'` or a `"""multi-line"""` string. It now
  replaces or adds only the pinned element and the `[plugins.methods]` key,
  keeping comments and layout, and reads the result back before writing.
  Forms it cannot edit, an id listed twice in `enable`, and files that are not
  valid TOML are refused with the line and the form to write instead, and the
  file is left unchanged. See [`docs/commands.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/commands.md).

- Fix `cocoon gen` letting Docker Compose silently drop one of two mounts at
  the same container path (`[[mounts]]`, `[home_files]`, `[volumes]`, the
  workspace, the Docker socket and cocoon's own `~/.local` / `~/.cocoon`), and
  a bind mount hide a `[[container.skel]]` file such as the `~/.npmrc` that
  `cocoon init` writes for `node`. `cocoon gen` now refuses both and names the
  two entries, and warns when a bind hides the shell's rc file. A `[[mounts]]`
  entry at a plugin volume's path now replaces the volume.

- Fix the dirs Docker creates on the way to a mount under the home (a
  `[[mounts]]` target, a `[home_files]` file, a nested workspace such as
  `cocoon init`'s `~/workspace`, or a `[volumes]` path written with the
  literal username) being owned by root, so the user could not write there
  when the container keeps uid 1000 or starts as the user. The image now
  creates them owned by the user. Rebuild the image to apply it.

- Fix `docker compose up` of a cocoon project started from inside another
  cocoon container using the outer container's service name for
  `container_name` and the volume names, which made the start fail on a
  container name clash. The generated `docker-compose.yml` now writes the
  service name itself instead of `${CONTAINER_SERVICE_NAME}`; the variable
  inside the container and `.devcontainer/.env` are unchanged. Run
  `cocoon gen` to pick it up.

- Fix a `USERNAME`, `IMAGE` or `IMAGE_VERSION` exported in the host shell
  overriding the values from `cocoon.toml`
  in the generated `docker-compose.yml`: the build args, the workspace mount,
  `working_dir` and every container path written with `${USERNAME}` (plugin
  volumes, `[volumes]`, `[[mounts]].target`, `[home_files]`, sidecar volumes
  and mount targets). The file now carries the values themselves. Host-side
  values (`source`, `[env]`, other sidecar fields) are still interpolated by
  Docker Compose, and the project name still follows
  `COMPOSE_PROJECT_NAME`. `.devcontainer/.env` is unchanged. Run `cocoon gen`
  to pick it up.

- **Security**: Fix files a plugin unpacks as root under `/usr/local` and
  `/opt` (`node`, `helm`, `just`, `opentofu` and the other tarball
  installs) keeping the tarball's owner (uid 1000 or 1001), which let the
  container user rewrite commands on root's `PATH`. Install RUNs now run
  with `TAR_OPTIONS=--no-same-owner`. Rebuild an existing image to apply it.

- Fix tools installed with the language images' user-local PATH fix (`npm
  install -g`, `pip install --user`, `go install`, `cargo install`)
  being found only in interactive shells: `cocoon init` now
  also writes `[container.env]` with the bin dir appended to the image
  `PATH`, so scripts, `bash -c`, `postCreateCommand` and `docker exec` find
  them. Interactive shells keep the bin dir first as before. To apply it to
  an existing `cocoon.toml`, add the one line for your image under
  `[container.env]` (for `node`: `PATH = "$PATH:/home/${USERNAME}/.npm-global/bin"`;
  see the table in [`docs/configuration.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.md#language-image-path-auto-injection))
  and keep `[container.shell.env]` as it is.

- Fix `npm install -g` failing with `EACCES` outside the interactive shell
  (scripts, `bash -c`, `docker exec`) on the `node` image with
  `cocoon init`'s PATH fix. `cocoon init` now writes `.cocoon/skel/npmrc`
  and a `[[container.skel]]` entry that puts npm's prefix in the user's
  `~/.npmrc`, and no longer writes `NPM_CONFIG_PREFIX` into
  `[container.shell.env]`; `--force` also overwrites that file. In an
  existing `cocoon.toml`, rerun `cocoon init --force` or add the entry; a
  `NPM_CONFIG_PREFIX` left in `[container.shell.env]` does no harm.

- Fix `go install` and `cargo install` missing the user's
  volume on the `golang` and `rust` images with
  `cocoon init`'s PATH fix: `go install` went to the image's `/go/bin` and
  `cargo install` outside the interactive shell to `/usr/local/cargo/bin`,
  both lost when the container was recreated. `cocoon init` now sets `GOPATH`
  or `CARGO_INSTALL_ROOT` to the dir in the user's home
  in `[container.env]`, so every shell installs there, and no longer writes
  `CARGO_INSTALL_ROOT` into `[container.shell.env]`. Root sees these too: a
  root install leaves root-owned files there, which can make the user's next
  install fail (see
  [`docs/configuration.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.md#language-image-path-auto-injection)).
  In an existing `cocoon.toml`, rerun `cocoon init --force` or add the line.

- Fix root running a user-writable plugin directory before the system
  directories: with a plugin enabled, a bare `docker exec` and root's
  `bash -c` searched `~/.local/bin`, `~/.cargo/bin` and the like before
  `/usr/bin`, so a file the container user put there ran in place of a system
  command for root.

- Fix the image's `PATH` listing the same plugin directory more than once
  (`~/.local/bin` three times with `uv`, `mise` and `rtk`).

- Fix login shells on Debian-based images losing the plugins' `PATH`:
  Debian's `/etc/profile` resets `PATH`, so `bash -lc` and `sh -lc` did not
  find `bun`, `proto` or `go`. The image now adds
  `/etc/profile.d/cocoon-path.sh`, which puts back the image's `PATH`
  directories that are missing for the container user (root is left as is).
  With zsh or fish as the login shell, `su - <user>` also gets them back
  (zsh and fish do not read `/etc/profile`, so their login files source the
  same file), and a plugin's `PATH` directory no longer appears twice in an
  interactive shell.

- Fix tools installed with `mise use` not being found outside interactive
  shells: `bash -c`, `bash -lc` and `docker exec` now find them through
  mise's shims.

- Fix the generated Dockerfile writing the same setting twice into the login
  shell's rc file: the `bun` and `uv` installers no longer add PATH lines to
  it, the `rust` plugin leaves the
  `. "$HOME/.cargo/env"` line to rustup instead of adding a second copy, and
  the bash completion block is added only when `~/.bashrc` does not load
  bash-completion already (the Debian and Ubuntu default `.bashrc` does).

- Fix `su - <user>` and `sudo -i -u <user>` losing the container's
  environment variables other than `PATH` (the locale, `COCOON_*`, the
  plugins' `[install.env]` such as mise's `MISE_DATA_DIR`, `[container.env]`
  and `[env]`). The entrypoint now saves the environment `docker exec` sees
  at each start to `/run/cocoon/` (a tmpfs in the generated Compose file),
  readable only by the container user, and the user's login shell (bash, zsh
  or fish) sets them before `~/.profile` and the rc files, also over
  Ubuntu's `LANG` from PAM. Root's login shell does not get them. See
  [`docs/configuration.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.md#containerenv).

- Fix the image build failing when `[dockerfile].pre_user_setup` sets a
  `SHELL` with `pipefail` (for example
  `SHELL ["/bin/bash", "-o", "pipefail", "-c"]`) on an image without a uid 1000
  user, or a `USER` other than root.

- Fix the image build failing with `Permission denied` when
  `[dockerfile].pre_user_setup` creates something under the user's home
  (for example `RUN mkdir -p /home/dev/.local/share`). useradd left that
  home owned by root and without the `/etc/skel` files; the image now copies
  in the missing skel files and gives everything under the home to the user,
  keeping files the fragment wrote. A home that is a symbolic link stops the
  build with a message.

- Fix `bun`, `proto` and `nerd-fonts` staying at the old version after you
  change their version in `cocoon.toml` and rebuild the image: their named
  volume used to hide the new files until you deleted the volume. The new
  version now reaches the container on the first start after the rebuild,
  without `manage.sh clean volumes`.

- Fix the copy of the image's files into `~/.local` (and into the volumes a
  plugin lists in `[install].refresh_volumes`) writing into the mounts below
  it: a `[[mounts]]` bind mount (a directory on the host), a `[home_files]`
  file or a `[volumes]` volume. Without a UID/GID remap, the copy also failed
  when Docker had created the mount's parent
  directories owned by root. The copy now leaves every mount below the volume
  as it is, so such a volume no longer receives the image's new files after a
  rebuild, and the parent directories belong to the user.

- Fix a directory that a root step in `[dockerfile].post_plugins` or a
  plugin that installs as root creates in `~/.local` (or in a volume a plugin
  lists in `[install].refresh_volumes`) staying owned by root, so the user
  could not write there. The build now gives the user every file and
  directory in these directories before the copy is taken, so what you create
  there as root belongs to the user, and the setuid and setgid bits and file
  capabilities on such files are dropped. Without a UID/GID remap (a host UID
  of 1000), a volume made before this change in that setup warns on every
  start after a rebuild; recreate it with `.devcontainer/manage.sh clean
  volumes` (this deletes the data in this project's volumes).

- Fix `cocoon gen` warning that a pinned plugin downloads WITHOUT
  verification when only one of `checksum_amd64` / `checksum_arm64` is set.
  The warning now names the architectures whose checksum is missing ("when
  building for arm64 … Set checksum_arm64"), and `android-studio` and
  `flutter`, which install on amd64 only, no longer ask for `checksum_arm64`.
  `android-sdk` and `nerd-fonts`, which download one file for every
  architecture, no longer warn: one checksum verifies both.
  A copy of a built-in plugin under `~/.cocoon/plugins/` or
  `.cocoon/plugins/` keeps the old warning until you add `arches` to its
  `plugin.toml`.

- Fix `cocoon gen` warning that a pinned `flutter`, `zig` or `android-studio`
  without a checksum, or a plugin made with `cocoon plugin scaffold`, downloads
  WITHOUT verification: their install steps verify against the checksum the
  upstream publishes for the release. `cocoon gen` now prints an info note
  instead (`INFO: 'flutter' is pinned to "3.44.1" without a recorded checksum;
  when building for amd64 the install step verifies the download against the
  checksum the upstream publishes for this release, …`). A scaffolded plugin
  keeps the warning until you add `upstream_checksum = true` to its
  `plugin.toml`.

- Fix the `android-sdk` plugin failing to build on `latest` with
  `failed to resolve latest commandline-tools BUILD_NUMBER`: the download page
  no longer shows the build number, so the install step now reads it from the
  SDK repository XML (`repository2-3.xml`). The latest command-line tools
  (24.0) print deprecation warnings for `sdkmanager` and `--licenses` and an
  Android CLI metrics notice in the build log, and exit 0 for a package id
  that does not exist. The install step now checks that each package from
  `api_level`, `build_tools` and `extra_packages` was installed and stops with
  the ids that were not.

- Fix the `android-sdk` plugin leaving about 275MB of Android CLI files in
  root's `~/.android` and sending Android CLI usage metrics during the image
  build with command-line tools 24.0 and later. The install step now runs the
  Android CLI with `--no-metrics` and a temporary home that it removes, and
  stops the build if the Android CLI still records metrics. Running
  `sdkmanager` in the container still downloads the Android CLI into
  `~/.android` and sends usage metrics; to install packages without sending
  them, run `android --no-metrics sdk install <package>` instead. See
  [`docs/configuration.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.md#pluginsoptions).

- **Security**: Build cocoon with Go 1.27.5 (was 1.27.1) to pick up the
  `net/http`, `net/textproto`, `crypto/tls`, `crypto/x509` and `encoding/json`
  fixes (GO-2026-6603, GO-2026-6605, GO-2026-6607, GO-2026-6608, GO-2026-6610,
  GO-2026-6611, GO-2026-6613, GO-2026-6617, GO-2026-6809, GO-2026-6859,
  GO-2026-7038, GO-2026-7049, GO-2026-7051, GO-2026-7052), which the release
  binaries reach through their HTTPS calls and JSON decoding (release check,
  plugin resolution).

## [0.20.0] - 2026-10-07

### Added

- New `session-manager-plugin` plugin
  ([aws/session-manager-plugin](https://github.com/aws/session-manager-plugin)),
  the AWS CLI plugin behind `aws ssm start-session` and ECS Exec. Enable it
  together with `aws-cli`. The `.deb` is verified against AWS's bundled PGP
  signing key, and `cocoon lock` can freeze the latest version. AWS signs
  releases from 1.2.707.0 onward, so pins older than that fail.

## [0.19.0] - 2026-09-28

### Added

- `[plugins.options].android-sdk` accepts `extra_packages`, a list of extra
  `sdkmanager` package ids installed on top of platform-tools / the platform /
  build-tools — the Android Emulator and its system images, an NDK, CMake:

  ```toml
  [plugins.options]
  android-sdk = { api_level = "37.2", build_tools = "37.0.0", extra_packages = [
      "emulator",
      "system-images;android-37.0;google_apis;x86_64",
  ] }
  ```

  Listing `emulator` also installs the shared libraries it needs at runtime
  (`libpulse0`, `libxkbfile1`), so they no longer have to be added to `[apt]`
  by hand. The option is empty by default (the emulator is ~800 MB and a
  system image ~2.5 GB, which a build-only image should not carry), so an
  existing `cocoon.toml` builds exactly as before. A typo in a package id
  fails the build with a message naming the option and its value.
- `[plugins.options]` values may now be an array of strings, not just a
  string, for the knobs a plugin declares as a list (`list = true` under
  `[install.extra_versions]`). The elements are joined with a single space
  before reaching the install script; an empty or whitespace-containing
  element is rejected when the config file is read, and an array written for
  a knob the plugin declares as a single value (`api_level = ["36", "37"]`) is
  rejected by `cocoon gen`.

### Changed

- The `android-studio` launcher now starts the IDE through the native launcher
  `bin/studio` instead of the script launcher `bin/studio.sh`, so Android
  Studio no longer shows the "launched with a script launcher" notification on
  every start. A pinned release that ships no `bin/studio` fails at build time
  with an error asking for a newer pin.

## [0.18.0] - 2026-09-25

### Added

- New `android-studio` plugin (Android Studio IDE for Linux, x86_64 only;
  ~1.5 GB download, ~3.5 GB installed under `/opt/android-studio`). Pin it as
  `"android-studio=<version>-<codename>"` (e.g.
  `"android-studio=2026.1.4.8-quail4-patch1"`), since the tarball name carries
  the release codename; unpinned installs the current release from
  https://developer.android.com/studio. The download is verified against
  `checksum_amd64` in `[plugins.options].android-studio`, or the SHA-256 the
  /studio page lists when the pin is the current release; an older pin without
  a checksum installs unverified with a warning. Start it with
  `android-studio`; display forwarding (`[[mounts]]` for the X11 / Wayland
  socket and `DISPLAY` / `WAYLAND_DISPLAY` in `[env]`) and CJK fonts are left to
  your `cocoon.toml`. IDE settings persist through a `~/.config` volume.
- `[apt].packages` (in both `cocoon.toml` and a plugin's `plugin.toml`) accepts
  Debian-style alternatives: `"libasound2t64 | libasound2"` installs the first
  candidate that is installable on the image, tried left to right at build
  time, and prints the choice to the build log. This covers libraries renamed
  by the 64-bit `time_t` transition, which have no single name that works on
  every supported image. The build stops with an error when no candidate is
  installable. Layers without alternatives render exactly as before.

### Changed

- Build cocoon with Go 1.27.1 (was 1.26.6). The prebuilt macOS binaries now
  require macOS 13 Ventura or later (a Go 1.27 requirement); on macOS 12 or
  earlier, stay on the current release. Building from source now requires
  Go 1.27 or later.

### Fixed

- **Security**: Validate every `[apt].packages` entry in `cocoon.toml` and
  `plugin.toml` before it is written into the generated Dockerfile. Values were
  interpolated verbatim, so a newline or shell syntax in a package name could
  inject Dockerfile instructions or commands into the build. Each entry (or
  `|` candidate) must now be `name[:arch][=version|/release]` with a lowercase
  Debian name; surrounding whitespace is trimmed, but whitespace inside a
  name, shell characters, and apt-get options such as `"-t"` are rejected. To
  pull a package from a specific release, write `"pkg/release"` instead of
  passing `-t` as a separate entry.

## [0.17.2] - 2026-08-12

### Fixed

- **Security**: Build cocoon with Go 1.26.5 (was 1.26.4) to pick up the
  `crypto/tls` fix for GO-2026-5856 (privacy leak when Encrypted Client Hello
  is in use), which the release binaries reach through their HTTPS calls
  (release check, plugin resolution).

## [0.17.1] - 2026-06-22

### Added

- `.devcontainer/manage.sh` gained an `exec <cmd...>` subcommand that runs a
  command in the running container as the remap target user (`--user` resolved
  from the generated `.env`). Because the container starts as root (UID remap
  via the entrypoint's `setpriv` drop), a bare `docker compose exec` lands you
  as root with none of your shell environment (starship, aliases, history);
  `./manage.sh exec zsh` enters as the right user instead. Arguments pass
  through verbatim, so flags like `exec ls -la` reach the container.

## [0.17.0] - 2026-06-20

### Added

- New `rtk` plugin ([rtk-ai/rtk](https://github.com/rtk-ai/rtk), a CLI proxy
  that cuts LLM token usage on common dev commands). It ships two install
  methods: `installer` (default; pipes the upstream `install.sh`) and `binary`
  (downloads the release tarball straight from GitHub Releases). Select
  `binary` via `[plugins.methods] rtk = "binary"` in environments where
  `raw.githubusercontent.com` is blocked (e.g. Zscaler) or where piping
  `curl | sh` is forbidden by policy.

## [0.16.0] - 2026-06-17

### Added

- `[services.<name>]` sidecars now accept `privileged`, `devices`,
  `[services.<name>.capabilities]` (`add` / `drop`), and `security_opt`.
  `devices`, `capabilities`, and `security_opt` mirror the existing
  `[container]` fields; `privileged` is new (the main container has no
  `privileged` option). This lets a sidecar inject host devices and kernel
  features, e.g. an Android emulator (redroid) that needs `privileged` and
  `/dev/binder`. Capability and device values are validated like the
  container's; the entrypoint-required-drop guard does not apply to sidecars
  (they run their own image).

## [0.15.7] - 2026-06-10

### Fixed

- **Security**: `cocoon gen` and `cocoon lock` now reject a `cocoon.lock` whose
  recorded plugin `version` — or any `[plugins.extra]` value — contains a
  character that is unsafe to embed in the generated Dockerfile (newline,
  carriage return, `"`, `\`, `$`, or backtick). A hand-edited lock, or a value
  resolved from a compromised upstream, could otherwise break out of the
  install step's `PIN="..."` (or a per-plugin extra-version) env pair and inject
  arbitrary `RUN` instructions that run at `docker build` time. The
  `[plugins].enable` pin and `[plugins.options]` values were already validated
  against the same character set; this closes the lock as the one remaining path
  into those build arguments.
- `cocoon gen` no longer doubles the artifact-name prefix in generation failure
  messages (`dockerfile: dockerfile: …`, `compose: compose: …`,
  `envfile: envfile: …`). Each generator already prefixes its error with the
  artifact name, so the CLI now renders the cause once.

## [0.15.6] - 2026-06-10

### Changed

- `[workspace] mount_root` now accepts a chain of `".."` segments (`"../.."`,
  `"../../.."`, …) in addition to `"."` and `".."`, mounting an ancestor that
  many levels above the project. Use it when the project is nested several
  levels deep on the host but a higher-level ancestor and its siblings must be
  visible inside the container. `cocoon init` gains a "Custom" mount-range
  option that prompts for the chain, and `--mount-root` accepts the same values.
  The `"."` and `".."` behaviours are unchanged.

## [0.15.5] - 2026-06-09

### Changed

- The generated Dockerfile now installs apt packages in three separate layers —
  base + login-shell packages, then your `[apt].packages`, then plugin
  dependencies — ordered least- to most-volatile so the earlier layers stay
  cached. Editing `[apt].packages` or toggling plugins no longer rebuilds the
  apt layers before it. The `[apt].packages` layer is independent of plugin
  selection: a package needed by both your config and a plugin is installed once
  in the `[apt]` layer and omitted from the plugin layer.

### Fixed

- The generated Dockerfile no longer lists the same apt package twice within one
  `apt-get install` step. Packages are de-duplicated within each apt layer, and
  base / login-shell packages are not repeated in the `[apt]` or plugin layers.

## [0.15.4] - 2026-06-08

### Changed

- `cocoon init` image-version suggestions for the language base images now
  offer a Debian trixie variant alongside bookworm, refreshed to the latest
  upstream releases: `node` (`26`/`24` LTS × bookworm/trixie), `python`
  (`3.14-slim-bookworm`, `3.14-slim-trixie`), `golang` (`1.26-bookworm`,
  `1.26-trixie`), `rust` (`1.96-bookworm`, `1.96-trixie`), and `denoland/deno`
  (`debian-2.8.2`). bookworm stays the default pick; any other well-formed tag
  is still accepted via manual input.

## [0.15.3] - 2026-06-08

### Changed

- `cocoon lock` no longer errors when a `version_capable` plugin without a
  `[version.source]` (`aws-cli`, `android-sdk`, `flutter`, `zig`) is enabled on
  `"latest"` (or unpinned). It now skips such a plugin (recording no lock entry)
  and `cocoon gen` installs the latest at build time. That build is not
  reproducible (`cocoon gen` warns; `cocoon gen --locked` still fails), so pin an
  exact version (e.g. `"aws-cli=2.34.48"`) for reproducibility; `zig` on
  `"latest"` resolves to the `master` dev build.

### Fixed

- `cocoon init`: when typing a custom value on the manual-input row of a
  version prompt, the keys `j`, `k`, `g`, and `G` are now entered as text
  instead of being intercepted as list navigation (up/down/top/bottom).

## [0.15.2] - 2026-06-07

### Fixed

- The `claude-code` plugin now installs `bubblewrap` and `socat`, the OS tools
  Claude Code's bash sandbox needs for process isolation and its network proxy.
  Previously the sandbox preflight reported `socat: not installed` (and relied
  on another plugin to supply `bwrap`).

## [0.15.1] - 2026-06-07

### Fixed

- The `codex` plugin now installs `bubblewrap`, so Codex runs its command
  sandbox with the OS `bwrap` instead of falling back to a bundled copy (and no
  longer prints the "could not find bubblewrap on PATH" warning).

## [0.15.0] - 2026-06-07

### Added

- `cocoon gen`, `cocoon lock`, and `cocoon plugin` now discover `cocoon.toml`
  first and fall back to `workspace.toml` when it is absent, so a project may use
  either filename. When both exist in the same directory, `cocoon.toml` wins; a
  config file in a closer directory still beats the preferred name in a parent.

### Changed

- `cocoon init` now generates `cocoon.toml` instead of `workspace.toml`.
  `workspace.toml` remains a fully supported configuration filename (discovered
  as a fallback), so existing projects keep working without a rename.

## [0.14.2] - 2026-06-07

### Changed

- `cocoon gen` no longer warns when two plugins declare the same volume mount
  path. The paths still deduplicate to a single volume; the notice was just
  noise, and unactionable when the plugins are built in. A collision between a
  `workspace.toml` volume and a plugin still warns, since renaming your own
  volume resolves it.

### Fixed

- `cocoon gen` (and `cocoon lock`) now localize their generator diagnostics —
  volume-path collisions, `[apt]`/base-package overlap, verbatim `[dockerfile]`
  hooks, pin-without-checksum, `[env].TZ` override, skipped `forwardPorts`, and
  plugin override / missing-plugin notices — to the active language. A Japanese
  environment no longer sees these warnings in English while the rest of the
  output is Japanese.
- `cocoon self-update`, `cocoon lock`, `cocoon plugin pin`, and the `cocoon init`
  screen-reader prompts now print their runtime output (progress, success,
  paste-in snippets) in the active language instead of always in English.
  (`cocoon plugin list` / `cocoon plugin show` keep their column headers and
  field labels in English — they mirror `plugin.toml` field identifiers.)
- Error messages are now localized to the active language: usage/failure errors
  across all subcommands and `workspace.toml` / `plugin.toml` validation messages
  render in Japanese under a Japanese locale. Error text cocoon wraps verbatim
  from the Go standard library (filesystem, TOML parser, network) stays in
  English.

## [0.14.1] - 2026-06-05

### Fixed

- `cocoon gen` no longer warns to set a manual `[plugins.options]` checksum for
  plugins whose install method cannot consume one (`installer` and `apt`
  categories, e.g. `uv`), and no longer emits an empty `CHECKSUM_AMD64` /
  `CHECKSUM_ARM64` on their install step. Setting a manual checksum for such a
  plugin is now rejected with a clear error.

## [0.14.0] - 2026-06-04

### Added

- `cocoon lock` resolves each enabled `version_capable` plugin's version
  constraint to a concrete version (and per-arch SHA256 checksums) over the
  network and writes `cocoon.lock` at the workspace root, so `cocoon gen`
  produces a reproducible workspace. A `"latest"` constraint is frozen to the
  newest release; `"=x.y.z"` pins gain recorded checksums. `--check` verifies
  the lock matches `workspace.toml` without resolving (for CI); `--upgrade`
  re-resolves `"latest"` constraints. Plugins whose upstream exposes no
  machine-readable version (`aws-cli`, `android-sdk`, `flutter`) must be pinned
  to an exact version.
- `cocoon gen` now consumes `cocoon.lock` (when present) to bake each locked
  plugin's resolved version and checksums into the generated Dockerfile —
  offline and reproducibly. `cocoon gen --locked` fails if any enabled plugin
  uses `"latest"` without a lock entry (for reproducible CI); without it, such
  plugins warn and fall back to resolving the latest version at build time.
- `[plugins.options].<id>` accepts manual `checksum_amd64` / `checksum_arm64`
  values (64 lowercase hex chars) for the few plugins whose upstream publishes
  no machine-readable checksum (`codex`, `shellcheck`, `shfmt`, `aws-sam-cli`),
  so those can still be built with SHA256 verification. `cocoon gen` rejects a
  manual checksum for any plugin whose checksum `cocoon lock` resolves
  automatically (the lock value would win) or for a `verify = "pgp"` plugin.
- `[lockfile].name` in `workspace.toml` overrides the lock file's basename
  (default `cocoon.lock`); both `cocoon lock` (write) and `cocoon gen` (read)
  honor it. The name must be a single safe filename and is not part of the
  lock's `inputs_hash`.

### Changed

- **BREAKING**: Plugin versions are now pinned inline in the `[plugins].enable`
  array (uv/pip-style), so each plugin is named once. An element is `"<id>"`
  (enabled, unpinned), `"<id>=1.23.4"` (an exact pin, version spelled bare), or
  `"<id>=latest"`. Array order is the install order. Plugins with extra version
  inputs (e.g. android-sdk's `api_level` / `build_tools`) declare them in a new
  `[plugins.options]` table — the main version stays in `enable`. Range
  operators (`>=`, `^`, `~`, …) are not supported.
- **BREAKING**: `cocoon plugin pin <id> <ref>` now emits (or, with `--write`,
  upserts) a `[plugins].enable` array element — `"<id>=<ref>"`, or
  `"<id>=latest"` — instead of a `[plugins.versions]` line, and no longer
  accepts `--amd64-checksum` / `--arm64-checksum`.

### Removed

- **BREAKING**: The `[plugins.versions]` table was removed from `workspace.toml`
  (including its `checksum_amd64` / `checksum_arm64` keys). Versions move to the
  `[plugins].enable` array, extra knobs to `[plugins.options]`, and per-arch
  checksums are recorded in `cocoon.lock`. cocoon rejects a `workspace.toml`
  that still carries `[plugins.versions]`, with a migration hint.

## [0.13.0] - 2026-06-03

### Added

- `cocoon init --sudo nopasswd|password|none` (and a matching interactive
  prompt) replaces the `--secure` / `--no-secure` flags with a single tri-state
  selection for the in-container sudo policy:
  - `nopasswd` (default): passwordless sudo, unchanged.
  - `password`: sudo requires a password set in a new `[container.sudo] mode =
    "password"` field. The password is read at image **build time** from
    `.devcontainer/.env.local` (a single `SUDO_PASSWORD=...` line) via a Docker
    build secret (`RUN --mount=type=secret`): the **plaintext** never lands in
    an image layer, the build cache, the container environment, or
    `docker inspect` — only the derived hash in `/etc/shadow` (as for any
    password-bearing Unix account).
    `cocoon gen` adds the compose `secrets:` wiring and a `.devcontainer/.gitignore`
    that excludes `.env.local`, and warns when password mode is on but
    `.env.local` is missing or empty. A missing or empty `SUDO_PASSWORD` fails the build —
    there is no silent fallback to passwordless. Choosing `password`
    interactively prompts for the password and writes `.devcontainer/.env.local`
    (mode 0600, never overwriting an existing one); `--yes --sudo password` sets
    the mode and leaves you to create the file. Requires BuildKit (the generated
    Dockerfile already enables it).
  - `none`: presets `[container.security_opt] no_new_privileges = true` (the
    former `--secure` behavior). Mutually exclusive with password mode.

### Removed

- **BREAKING**: `cocoon init --secure` / `--no-secure` are removed in favor of
  the unified `cocoon init --sudo` flag. Replace `--secure` with `--sudo none`
  and `--no-secure` with `--sudo nopasswd` in scripts and CI; cocoon does not
  accept the old names as aliases. The `[container.security_opt]
  no_new_privileges` field is unchanged, so existing `workspace.toml` files keep
  loading without edits.

## [0.12.0] - 2026-06-02

### Added

- `cocoon init --secure` (and a matching interactive prompt) presets
  `[container.security_opt] no_new_privileges = true` in the generated
  `workspace.toml`. This hardens the container for running untrusted code or AI
  agents by blocking setuid privilege escalation; the trade-off is that
  in-container `sudo` becomes a no-op (get root from the host with
  `docker exec -u root` when needed). UID/GID/DOCKER_GID remapping is
  unaffected. Default behavior is unchanged — pass `--no-secure` or omit the
  flag to keep passwordless `sudo`.

### Changed

- `cocoon init` now defaults to `debian:12` (bookworm) instead of `ubuntu:26.04`
  when `--image` / `--image-version` are omitted. The interactive image-version
  picker lists debian `12` first (recommended); `ubuntu` and every other
  supported image and tag stay selectable.

### Fixed

- `android-sdk` plugin now installs `default-jdk-headless` instead of the
  pinned `openjdk-17-jdk-headless`, which Debian 13 (trixie) and Ubuntu
  24.04+ no longer package — the plugin previously failed to build on those
  images. The metapackage resolves to each image's default JDK (17 on
  bookworm, 21 on trixie / Ubuntu 24.04+).

## [0.11.0] - 2026-06-01

### Added

- New `agent` apt category (default OFF) selectable in `cocoon init`, bundling
  `jq`, `yq`, `ripgrep`, `fd-find`, `tree`, and a system `python3` (+ `pip` /
  `venv`) — the tools AI-agent workflows reach for, in one checkbox. It overlaps
  `search` (ripgrep, fd-find) and `utilities` (tree); selecting it alongside
  them is idempotent (each package is installed once).

### Removed

- **BREAKING**: The `json-yaml` and `python3` apt categories were folded into
  the new `agent` category and removed. Migration: replace
  `--apt-categories json-yaml` or `--apt-categories python3` with
  `--apt-categories agent` — an unknown category id now fails fast with a usage
  error. The `search` category (`fzf`, `ripgrep`, `bat`, `fd-find`) is
  unchanged, so `ripgrep` / `fd-find` stay available à la carte without the full
  `agent` bundle.

## [0.10.2] - 2026-05-31

### Changed

- The generated `.devcontainer/docker-compose.yml` now double-quotes every
  string value (e.g. `command: "sleep infinity"`, `ipc: "host"`, `dns` entries,
  `environment` values). Previously only values containing a YAML-special
  character were quoted, so the output mixed quoted and unquoted scalars. This
  is a formatting change only — parsing and runtime behaviour are identical
  (`${VAR}` interpolation still works). Run `cocoon gen` to regenerate.

### Fixed

- `.devcontainer/devcontainer.json` `forwardPorts` now lists the container-side
  port for `[ports].forward` entries whose host and container ports differ
  (e.g. `"30002:3000"`, or long form `{ target = 5432, published = 15432 }`).
  Previously the host port was emitted, which told VS Code to forward a
  container port that nothing listens on. The generated `docker-compose.yml`
  `ports:` mapping is unchanged; run `cocoon gen` to regenerate existing
  `.devcontainer/` output.

## [0.10.1] - 2026-05-31

### Fixed

- `cocoon self-update` no longer fails with `context deadline exceeded` while
  downloading the binary on a slow connection. The asset download (the ~12MB
  binary and `SHA256SUMS`) now has its own 3-minute timeout, separate from the
  30-second GitHub Releases lookup, so a transfer that needs more than 30s to
  complete can finish instead of tripping the API-sized deadline.

## [0.10.0] - 2026-05-31

### Added

- New `azure-cli` plugin installs the [Azure CLI](https://learn.microsoft.com/cli/azure)
  (`az`) from Microsoft's official apt repository (`packages.microsoft.com`),
  verified by Microsoft's signing key. Microsoft publishes the repo per release
  codename, so on a base whose codename it has not shipped yet (e.g. Debian 13)
  the install fails fast with guidance rather than a broken build. Persists
  `~/.azure` so `az login` state survives container rebuilds.
- New `gcloud` plugin installs the [Google Cloud CLI](https://cloud.google.com/sdk)
  (`gcloud`, `gsutil`, `bq`) from Google's official apt repository
  (`packages.cloud.google.com`), verified by Google's signing key. Sets
  `CLOUDSDK_CONFIG=~/.gcloud` and persists it so `gcloud auth login` survives
  container rebuilds.
- New `golangci-lint` plugin installs the [Go linters runner](https://github.com/golangci/golangci-lint)
  from its GitHub Release binary. It is `version_capable` (pin via
  `[plugins.versions].golangci-lint`); unpinned builds resolve the latest
  release and verify the download against the release `checksums.txt`.
- New `codex` plugin installs the [OpenAI Codex CLI](https://github.com/openai/codex),
  OpenAI's terminal coding agent, from its GitHub Release musl binary. It is
  `version_capable` (pin via `[plugins.versions].codex`) and persists `~/.codex`
  (auth/config) across rebuilds. OpenAI publishes no checksum manifest, so
  unpinned builds warn-and-skip verification (like `shfmt` / `shellcheck`); pin
  `checksum_amd64` / `checksum_arm64` for a verified build.

### Changed

- Remove the mirror URL from the `cocoon` plugin's `binary` install-method
  description shown by `cocoon plugin show`.

## [0.9.2] - 2026-05-31

### Changed

- The `shfmt` plugin no longer fetches the upstream `sha256sums.txt` manifest
  to verify an unpinned (LATEST) download. shfmt removed that manifest upstream
  as of v3.13.0 (GitHub now provides per-asset digests natively), which made an
  unpinned `shfmt` build hard-fail. `shfmt` now follows the same model as
  `shellcheck`: when `checksum_amd64` / `checksum_arm64` is pinned in
  `[plugins.versions]` the download is verified against it; otherwise
  verification is skipped with a warning and the build proceeds. Pin a version
  with its checksum for a fully verified, reproducible install.

### Fixed

- The `node` plugin failed to install at its default (unpinned, latest-LTS)
  version. The version-resolution step piped `curl` of nodejs.org's ~200 KB
  `index.tab` straight into `awk ... exit`; awk closing the pipe on the first
  match aborted curl with a write error (exit 23) that `set -o pipefail` turned
  into a build failure. The index is now downloaded before parsing. Pinned
  `node` versions were unaffected.

## [0.9.1] - 2026-05-30

### Changed

- The TLS certificate auto-bake feature (`[certificates] enable = true`) now also
  ingests `*.cer` files from `~/.cocoon/certs/`, in addition to `*.crt`. Both are
  merged into the container trust store at build time (`.cer` files are copied in
  renamed to `.crt`, since `update-ca-certificates` only ingests the `.crt`
  extension). Certificates must be PEM-encoded; DER-encoded `.cer` files are
  skipped — convert with `openssl x509 -inform der -in x.cer -out x.crt` first.

### Fixed

- **Security**: `cocoon gen` now rejects newline characters in
  `[container.shell.env]` / `[container.shell.aliases]` values, and newlines or
  double-quotes in plugin `[install.env]` values. Such characters could
  previously break out of the generated Dockerfile heredoc / `ENV` line and
  inject arbitrary build-time directives. `$`-expansion (`$HOME`, `$PATH`,
  `$(cmd)`) stays supported.
- `cocoon gen` no longer prints a doubled `failure: failure:` prefix when
  loading or generation fails; the error now carries a single prefix.
- `cocoon gen` / `cocoon plugin pin` now report a permission or I/O error
  hit while searching for `workspace.toml`, instead of silently treating the
  directory as having no workspace.

## [0.9.0] - 2026-05-30

### Changed

- The `terraform` and `opentofu` plugins now verify every download against
  the upstream GPG release signature (the HashiCorp / OpenTofu signing keys
  are bundled in the install scripts), the same `verify = "pgp"` model as
  `aws-cli`. Verification is **always on** — previously an unpinned build
  skipped the integrity check with a warning. As a result, `[plugins.versions]`
  no longer accepts `checksum_amd64` / `checksum_arm64` for these two
  (`cocoon gen` rejects them, matching `aws-cli`); a `pin` still selects the
  version. No per-release checksum maintenance is required, and an expired
  upstream key still verifies past signatures — only an actual key rotation
  needs a key refresh.
- The `lazygit`, `gitleaks`, `just`, `shfmt`, `starship`, `deno`,
  `docker-buildx`, `helm`, and `copilot-cli` plugins now verify their
  download against the checksum manifest the upstream publishes with each
  release (a `checksums.txt` / `SHA256SUMS` file, or a per-asset `.sha256`
  / `.sha256sum`) when no `checksum_amd64` / `checksum_arm64` is pinned in
  `[plugins.versions]`. Previously an unpinned build skipped verification
  with a warning; now the default build is always checked. A user-supplied
  checksum still takes precedence, and there is no per-release checksum
  maintenance — the manifest is fetched from the same release as the
  artifact.
- The `kubectl`, `go`, `node`, `zig`, `dart`, `flutter`, `nerd-fonts`, and
  `cocoon` plugins now verify their download against the checksum the
  upstream publishes (a `.sha256` / `.sha256sum` sidecar, a `SHASUMS256.txt`
  / `SHA-256.txt` / `SHA256SUMS` manifest, or the `shasum` / `sha256` field
  in the upstream's release JSON) when no `checksum_amd64` / `checksum_arm64`
  is pinned in `[plugins.versions]`. Previously an unpinned build skipped
  verification with a warning; now the default build is always checked. A
  user-supplied checksum still takes precedence, and no per-release checksum
  maintenance is required. `go` now downloads from `dl.google.com/go` (the
  CDN `go.dev/dl` already redirects to) so the tarball and its `.sha256`
  share one host.

### Fixed

- **Security**: the `google-chrome` plugin now installs Chrome from
  Google's signed apt repository (`signed-by` keyring) instead of fetching
  the `.deb` over TLS and installing it unverified. apt verifies every
  Chrome package against Google's pinned signing key, matching the
  `docker-cli` / `github-cli` plugins. Chrome for Linux remains amd64-only.
- The `docker-cli` plugin no longer needs the `gnupg` package (the `vcs`
  apt category) at build time: it stores the Docker signing key
  ASCII-armored and references it directly via `signed-by` instead of
  piping it through `gpg --dearmor`. Enabling `docker-cli` while the
  `vcs` category was deselected previously failed with
  `gpg: command not found` on the minimal base. apt package signature
  verification is unchanged.

## [0.8.0] - 2026-05-30

### Added

- New `[install.extra_versions]` section in `plugin.toml` lets a plugin
  expose subcomponent versions as user-overridable knobs. Each entry
  declares a key (used in `[plugins.versions].<id>` to override),
  an `env` name (passed to the install script as that env variable),
  and a `default` (used when the workspace.toml override is absent).
  `env` must match `^[A-Z_][A-Z0-9_]*$` and must not collide with
  cocoon-reserved env variables (`PIN`, `CHECKSUM_*`, `RC_FILE`,
  `RC_SYNTAX`, `LOGIN_SHELL`, `COCOON_INSTALL_METHOD`, `USERNAME`)
  or with any name in `[install].build_args`. Plugin `[install].build_args`
  entries themselves are now rejected when they collide with the
  same reserved env set: the `build_args` pair is appended to the
  RUN env prefix after the framework values and would silently
  shadow them. Reserved keys
  (`pin`, `checksum_amd64`, `checksum_arm64`) are rejected as
  `extra_versions` keys (declaring one would be a no-op because the
  user can never override it via `[plugins.versions]`). `default` is
  required and non-empty. Both the plugin-side `default` and any
  workspace-side override are rejected if they contain `"`, `\`,
  `\n`, `\r`, `$`, or backtick: the value flows into a `KEY="..."`
  env pair on the Dockerfile RUN line, where the first four runes
  would break the shell quoting and `$` / backtick would trigger
  parameter or command substitution at build time instead of passing
  through as a literal version string.
- `[plugins.versions].<id>` inline tables in `workspace.toml` now
  accept keys beyond the reserved `pin` / `checksum_amd64` /
  `checksum_arm64` triple, provided the named plugin declares them
  under `[install.extra_versions]`. Example:
  `android-sdk = { pin = "14742923", api_level = "36", build_tools = "36.0.0" }`.
  Unknown keys (typos, removed declarations) are rejected by
  `cocoon gen` so misconfigurations fail fast instead of silently
  falling back to the plugin default. `cocoon plugin pin <id> --write`
  preserves any extra keys present on the existing line — it rewrites
  `pin` / `checksum_*` only.
- `android-sdk` plugin (catalog id `android-sdk`, `archive` method).
  Installs Android command-line tools (`sdkmanager`) at
  `/usr/local/android-sdk` and runs `sdkmanager` in the same RUN to
  pull `platform-tools`, `platforms;android-<api_level>`, and
  `build-tools;<build_tools>`. Exposes `ANDROID_HOME`,
  `ANDROID_SDK_ROOT`, and prepends `cmdline-tools/latest/bin` +
  `platform-tools` to `PATH`. Ships OpenJDK 17 (AGP 8.x baseline)
  via apt. `pin` is the commandline-tools `BUILD_NUMBER`; an empty
  `pin` resolves to the latest BUILD_NUMBER advertised on
  <https://developer.android.com/studio> at build time, matching the
  `version_capable` contract. `api_level` (default `35`) and `build_tools`
  (default `35.0.0`) are exposed via `[install.extra_versions]` so
  workspaces can override the platform / build-tools versions without
  touching the catalog. Linux amd64 / arm64 both supported (the ZIP
  is JVM-only; the same SHA pins both halves). The Android emulator
  and `system-images` are deliberately out of scope for the initial
  drop. Combine with `flutter` to turn the `flutter doctor` Android
  toolchain check green.

### Changed

- `cocoon self-update` now fails fast with a remediation hint when the
  install directory is not writable by the current user (e.g. the binary
  lives at a root-owned location like `/usr/local/bin/cocoon`). Previously
  the command downloaded the new asset (~12 MB) and verified its SHA256
  before failing at the `rename` step with a raw `permission denied` that
  exposed an internal `*.cocoon-update.tmp` path. The error now points at
  the offending directory and tells the user to rerun with
  `sudo <selfPath> self-update`. `cocoon self-update --check-only` is
  read-only by design and skips this preflight, so a version check still
  works without sudo on root-owned install paths.

### Fixed

- **Security**: Reject `[plugins.versions].<id>.pin` values containing `"`,
  `\`, `\n`, `\r`, `$`, or backtick. The pin flows into a `PIN="..."` env pair
  on the Dockerfile RUN line; a bare quote could previously break out of the
  quoting and `$` / backtick could trigger parameter or command substitution,
  so a crafted `workspace.toml` could run arbitrary commands at `docker build`
  time. This matches the guard already applied to `[install.extra_versions]`
  override values.

## [0.7.6] - 2026-05-24

### Added

- New `gitleaks` plugin in the embedded catalog: installs the
  [gitleaks](https://github.com/gitleaks/gitleaks) secret scanner from the
  official GitHub Release tarball into `/usr/local/bin/gitleaks` with SHA256
  verification (`linux_x64` / `linux_arm64`). When `gitleaks = { pin = "..." }`
  is omitted from `[plugins.versions]`, the install script resolves the
  latest stable tag from `https://github.com/gitleaks/gitleaks/releases/latest`.
  `default = false` — enable explicitly via `[plugins].enable = [..., "gitleaks"]`.

## [0.7.5] - 2026-05-24

### Added

- GitHub Pages mirror (`.github/workflows/pages.yml`) publishes `install.sh`,
  the prebuilt cocoon binaries, and `SHA256SUMS` to
  `https://sukekyo26.github.io/cocoon/` on every release. Each release tag is
  archived under `/v<tag>/` and the current latest release is mirrored at
  `/latest/` + `/VERSION`. This is an alternative install path served from
  `*.github.io` for environments that can reach `*.github.io` but not
  `raw.githubusercontent.com` / `api.github.com`. Because
  `actions/deploy-pages` replaces the entire site on each deploy, the
  workflow rebuilds the full layout every run by iterating
  `gh release list` and downloading each tag's assets — historical tags
  therefore stay reachable across releases. GitHub Releases is the source
  of truth: the release marked "latest" populates `/install.sh`, `/VERSION`,
  and `/latest/`. `workflow_dispatch` takes no inputs and just rebuilds
  from the current Releases state (use it to back-fill a missed release or
  recover from stale Pages content).
- `install.sh` now accepts `COCOON_PAGES_BASE` (default empty). When set, the
  script reads the latest version from `$COCOON_PAGES_BASE/VERSION` (instead
  of the GitHub API) and downloads the binary + `SHA256SUMS` from
  `$COCOON_PAGES_BASE/v<tag>/...` (instead of `github.com/.../releases/...`).
  The existing GitHub-API / GitHub-Releases code path is unchanged when the
  variable is unset.
- README: documented the Pages mirror one-liner
  (`curl -fsSL https://sukekyo26.github.io/cocoon/install.sh | COCOON_PAGES_BASE=... sh`)
  as an alternative install path next to the default.
- New `cocoon` plugin in the embedded catalog: installs the cocoon binary
  inside the dev container by downloading it from the GitHub Pages mirror
  (`https://sukekyo26.github.io/cocoon/v<pin>/cocoon-linux-{amd64,arm64}`)
  with SHA256 verification. When `cocoon = { pin = "..." }` is omitted from
  `[plugins.versions]`, the install script resolves the latest stable from
  `https://sukekyo26.github.io/cocoon/VERSION`. The plugin downloads
  exclusively from Pages — no fallback to the `github.com/.../releases/download/...`
  route — so it works in environments that can reach `*.github.io` but not
  `raw.githubusercontent.com` / `api.github.com`. The plugin is `default = false`
  — enable it explicitly under `[plugins].enable = [..., "cocoon"]`.

## [0.7.4] - 2026-05-24

### Added

- New `just` plugin: installs the [just](https://github.com/casey/just) command runner (a modern alternative to make) from the official GitHub Release tarball into `/usr/local/bin/just` with SHA256 verification (`x86_64-unknown-linux-musl` / `aarch64-unknown-linux-musl`). When `just = { pin = "..." }` is omitted from `[plugins.versions]`, the install script resolves the latest stable from `https://github.com/casey/just/releases/latest` (note: just's release tags are bare semver without a `v` prefix, so the URL is `releases/download/<ver>/...`). The plugin is `default = false` — enable it explicitly under `[plugins].enable = [..., "just"]`.

## [0.7.3] - 2026-05-24

### Fixed

- `cocoon init`'s `--image-path-fix` (the default-on prompt for language base images) now also writes a top-level `[volumes]` block alongside the `[container.shell.env]` block so user installs survive `docker compose down && up --build` on the language image route. Previously the env was set (so `npm install -g <pkg>` / `cargo install <pkg>` / `go install <pkg>` / `deno install <script>` resolved to writable paths under `$HOME`) but the destination directories were not volume-mounted, so every container recreation wiped them — the asymmetric "PATH works but rebuild loses everything" footgun. The new block per image: `node` → `npm-global` (`$HOME/.npm-global`) + `npm` (`$HOME/.npm` cache); `golang` → `go` (`$HOME/go`, the full `$GOPATH`); `rust` → `cargo` (`$HOME/.cargo`); `denoland/deno` → `deno` (`$HOME/.deno`). Volume names follow the same `plugin.DeriveVolumeName` convention as the catalog plugins' `[install].volumes`, so the image route and the equivalent plugin route emit the same compose `volumes:` keys — swapping image⇄plugin yields a structurally equivalent compose snapshot. `python` is unchanged because its only install target (`$HOME/.local/bin`) is already covered by the unconditional `local:` named volume. The env and volume blocks are coupled to one toggle: `--no-image-path-fix` (or answering "no" at the prompt) skips both — volumes without env would mount directories the runtime never writes to. Re-run `cocoon init --force` (or hand-add a `[volumes]` block following the auto-comment format) to pick this up; existing workspace.toml files that already have an `[image-path-fix]`-generated `[container.shell.env]` block are not auto-migrated.

## [0.7.2] - 2026-05-24

### Added

- `cocoon init` now offers to auto-configure user-local `PATH` / install-prefix entries under `[container.shell.env]` when the chosen `[container].image` is a language base image (`node` / `python` / `golang` / `rust` / `denoland/deno`). Without it, the official image's package managers either (a) write user installs to root-owned `/usr/local/...` directories (`npm install -g`, `pip install`, `cargo install`, failing with `EACCES` and — on python 3.11+ — PEP 668), or (b) place binaries in a writable user dir that is not on `PATH` (`go install` → `$HOME/go/bin`, `deno install` → `$HOME/.deno/bin`, `pip install --user` → `$HOME/.local/bin`). The interactive prompt previews the exact entries before asking and defaults to yes; the generated block is preceded by three self-documenting comment lines (added reason / removal consequence / coexist warning against the inline `env = { ... }` form) so the auto-added section stays readable months later. Pair the prompt with two new flags: `--image-path-fix` forces the injection on, `--no-image-path-fix` skips it (both require `--image` to be set, since the fix is image-specific, and error against non-language images so a scripted typo fails fast rather than silently no-op'ing). `ubuntu` / `debian` do not surface the prompt. The per-image entries are: `node` → `NPM_CONFIG_PREFIX="$HOME/.npm-global"` + `PATH="$HOME/.npm-global/bin:$PATH"`; `python` → `PATH="$HOME/.local/bin:$PATH"`; `golang` → `PATH="$HOME/go/bin:$PATH"`; `rust` → `CARGO_INSTALL_ROOT="$HOME/.cargo"` + `PATH="$HOME/.cargo/bin:$PATH"` (`CARGO_HOME` is intentionally left at the image default so rustup and `cargo build`'s registry cache are not relocated); `denoland/deno` → `PATH="$HOME/.deno/bin:$PATH"`.

## [0.7.1] - 2026-05-23

### Fixed

- `cocoon gen` now uncomments the requested locales in `/etc/locale.gen` and invokes `locale-gen` with no arguments, instead of passing the locale list directly as `locale-gen <name>`. On some Debian-based images (notably `*-slim` variants) the `/etc/locale.gen` shipped by the `locales` package has every line commented out, and `locale-gen <name>` does not always materialise the requested locale — leaving the container to emit `bash: warning: setlocale: LC_ALL: cannot change locale (...)` on every shell start because `LC_ALL` is set but never generated. The new flow follows the canonical Debian/Ubuntu order (uncomment lines, then `locale-gen`) and is no-op safe on images that already have the locales uncommented.

## [0.7.0] - 2026-05-23

### Added

- `cocoon <command> --help` output now follows the same `WORKSPACE_LANG` / `LC_ALL` / `LC_MESSAGES` / `LANG` locale detection that drives `cocoon init` prompts and `cocoon gen` notices, so setting `WORKSPACE_LANG=ja` (or running in a `ja_*` locale) prints Japanese command descriptions, flag usages, and section headers across every subcommand (`init`, `gen`, `gen workspace`, `plugin {list,show,pin,scaffold}`, `self-update`, `version`, `completion`, `help`). English remains the default. The English root help layout shifts slightly: cocoon's bespoke header (`Commands:` with a trailing `Run 'cocoon <command> --help' for command-specific usage.` hint) is replaced with cobra's standard layout (`Available Commands:` with `Use "cocoon [command] --help" for more information about a command.`), aligning every subcommand's help on a single template. The translation only touches help/usage display — sub-command names, flag names, and option values stay ASCII for shell scripting.
- New `cocoon gen workspace` subcommand generates a VS Code `.code-workspace` file from a new `[code_workspace]` section in `workspace.toml`. The file is written at the project root (next to `workspace.toml`, **not** under `.devcontainer/`) so it can be opened directly with `code <name>.code-workspace`. `[code_workspace].folders` accepts inline-table entries (`{ path, name }`); `path` supports `~` home expansion and is relativized against the directory the `.code-workspace` file is written to (the workspace.toml directory by default, or `--output <dir>` when set), so an entry like `"~/.claude"` resolves to an upward-traversing relative path that VS Code can follow. `[code_workspace]` also accepts a `settings` table and `extensions.recommendations` list that pass through verbatim. Two new CLI flags pair with the section: `--name <basename>` overrides the output file name, and `--folder <path>[=<name>]` (repeatable) appends ad-hoc folders without editing `workspace.toml`. The existing `cocoon gen` is unchanged — the new subcommand is opt-in.
- `[workspace]` accepts a new optional `dir` field that overrides the in-container workdir parent directory under `/home/<user>/` (defaults to `workspace`). Slashes are allowed for nested paths (e.g. `dir = "work/myproject"`), so the in-container layout can mirror a specific host path — useful for tools like AWS SAM that key off absolute paths. The value flows through to `docker-compose.yml`'s bind mount + `working_dir`, `devcontainer.json`'s `workspaceFolder`, and the generated `Dockerfile`'s `WORKDIR`. `cocoon init` asks for it (or accepts `--dir` for non-interactive runs) and always writes `dir = "..."` into the generated `workspace.toml`.
- New `dart` plugin: installs the Dart SDK from `storage.googleapis.com/dart-archive/channels/stable/release/` into `/usr/local/dart` with SHA256 verification (`linux-x64` / `linux-arm64`). When `dart = { pin = "..." }` is omitted from `[plugins.versions]` the install script resolves the latest stable automatically from the official `channels/stable/release/latest/VERSION` endpoint. `PUB_CACHE=/home/${USERNAME}/.pub-cache` is persisted via a named volume so `dart pub global activate <pkg>` survives container rebuilds.
- New `flutter` plugin: installs the Flutter SDK from `storage.googleapis.com/flutter_infra_release/releases/stable/linux/` into `/usr/local/flutter` with SHA256 verification. **Linux/amd64 only** — Flutter does not publish official Linux/arm64 builds, so the install fails fast on arm64 hosts with a message suggesting `docker --platform linux/amd64` (Docker Desktop already does this automatically on Apple Silicon, so the failure only affects native arm64 Linux hosts). When `flutter = { pin = "..." }` is omitted from `[plugins.versions]` the install script resolves the latest stable from the official `releases_linux.json` manifest by cross-referencing `current_release.stable` against `releases[].hash`. `[apt].packages` bundles the Linux desktop build toolchain (`clang`, `cmake`, `ninja-build`, `pkg-config`, `libgtk-3-dev`, `liblzma-dev`, `build-essential`) plus archive/utility deps (`git`, `unzip`, `xz-utils`, `zip`, `libglu1-mesa`) so `flutter doctor`'s Linux toolchain comes up green without extra setup. `PUB_CACHE=/home/${USERNAME}/.pub-cache` and `/home/${USERNAME}/.flutter` are persisted via named volumes.

### Fixed

- `cocoon gen` now emits `[container.shell].env` values with double-quote semantics so `$HOME` / `$PATH` are expanded by the shell when the rc file is sourced (and `$(cmd)` on bash/zsh — fish needs 3.4+ for `$(cmd)`, otherwise its native `(cmd)` form). Previously every value was wrapped in single quotes (e.g. `export NPM_CONFIG_PREFIX='$HOME/.local'`), so `$HOME` stayed literal and tools like `npm install -g` ended up writing to a path that did not exist. The same fix applies to the fish translation (`set -gx K "$HOME/..."`). A literal `$` requires the value passed to the generator to contain `\$` (the backslash passes through to the shell); in TOML, spell that as a basic string `"\\$RAW"` or a literal string `'\$RAW'` (a plain `"\$RAW"` is not a valid TOML escape). Alias bodies keep POSIX single-quote semantics because the shell re-parses them on invocation, so `$1` and `$HOME` inside an alias still resolve at call time.

### Removed

- **BREAKING**: `[git]` and `[repositories]` are removed from `workspace.toml`. Both sections were already documented as deprecated; the loader now rejects them as unknown fields. Migration: replace `[git]` with `[home_files] files = [".gitconfig"]` and let the generated `.devcontainer/initializeCommand` bind-mount the host's `~/.gitconfig` (the file is touched at 0o600 if absent, so the bind mount does not create a directory). For `[repositories]`, set `mount_root = ".."` and `git clone` sibling repos under the parent directory on the host — the same "fat workspace" layout the old section attempted to express, but reproducible and authenticated through the host's existing git credentials.

## [0.6.0] - 2026-05-18

### Added

- `plugin.toml` gains an optional `[version].verify` field that selects how a `version_capable` plugin verifies its downloads: `"checksum"` (the default — the install script checks `$CHECKSUM_AMD64` / `$CHECKSUM_ARM64`) or `"pgp"` (the script verifies a bundled signature in-script and takes no per-workspace checksum). Setting `checksum_amd64` / `checksum_arm64` in `[plugins.versions]` for a `verify = "pgp"` plugin — or passing `cocoon plugin pin --amd64-checksum` / `--arm64-checksum` to one — is rejected with an actionable error.
- **Security**: Release binaries (`cocoon-linux-amd64`, `cocoon-linux-arm64`, `cocoon-darwin-amd64`, `cocoon-darwin-arm64`) and their `SHA256SUMS` now carry a signed build provenance attestation produced by the release workflow (SLSA provenance via Sigstore). After downloading an asset, confirm it was built by cocoon's GitHub Actions release pipeline — and not rebuilt or swapped elsewhere — with `gh attestation verify <file> --repo sukekyo26/cocoon`.

### Fixed

- **Security**: Pin every download in the `install.sh` bootstrap installer to HTTPS (`curl --proto '=https' --tlsv1.2`), matching the cocoon plugin install scripts. Previously the release-metadata and asset downloads accepted any protocol, so a network attacker could downgrade or redirect a request to plaintext HTTP and swap the `SHA256SUMS` list the integrity check verifies against.
- **Security**: The `aws-cli`, `aws-sam-cli`, and `nerd-fonts` plugins now verify their downloads and support version pinning. Previously each fetched the upstream `latest` artifact with no integrity check and ran its installer, so a poisoned upstream release or CDN meant arbitrary code execution as root during `docker build`. All three are now `version_capable` — pin them under `[plugins.versions]` like any other versioned plugin. `aws-cli` verifies the installer zip against AWS's detached PGP signature using a signing key bundled in the install script (AWS publishes no SHA256 sums); `aws-sam-cli` and `nerd-fonts` verify a SHA256 checksum against `checksum_amd64` / `checksum_arm64` when those are provided in `[plugins.versions]`.
- `cocoon gen` now rejects a plugin whose install script has CRLF (or bare CR) line endings, instead of embedding it in the install heredoc where the stray carriage returns silently corrupt every command during `docker build`. The error names the plugin and tells you to re-save the script with LF line endings. Only custom plugins authored on Windows are affected — the bundled catalog plugins all use LF.
- `cocoon gen` now reports plugin conflicts deterministically. When more than one pair of enabled plugins conflict, the same pair is named on every run (plugin ids are scanned in sorted order); previously the reported pair depended on Go's randomised map iteration, so repeated runs over the same `workspace.toml` could surface different conflict messages.
- `cocoon init --plugins` now rejects a duplicate plugin id (e.g. `--plugins go,go`) with a clear error, instead of writing a `workspace.toml` whose `[plugins].enable` list `cocoon gen` would later reject.
- `cocoon plugin pin` now rejects a plugin that is not `version_capable` with a clear error, instead of printing or writing a `[plugins.versions]` entry that `cocoon gen` would later hard-reject.

## [0.5.0] - 2026-05-16

### Added

- `[container]` accepts four new optional fields, each mapped to the matching Compose `services:` attribute: `group_add` (supplementary groups — group name or numeric GID — for the container user), `devices` (host device mappings `HOST:CONTAINER[:rwm]`), `ipc` (IPC namespace mode, e.g. `"host"` for ML workloads needing shared memory), and `gpus` (GPU access; only `"all"` is supported). `cocoon init` writes commented-out templates for all four under `[container]`.
- `cocoon gen` warns when the `docker-cli` plugin is enabled but `[container].docker_socket` is unset — the in-container Docker client then has no daemon socket to reach, so `docker` commands fail at runtime. The warning names the fix (`docker_socket = true` under `[container]`) and notes it is safe to ignore when the container targets a remote `DOCKER_HOST`. `cocoon init` also now emits a commented-out `docker_socket` template line under `[container]`.
- `cocoon gen` now also writes `.devcontainer/manage.sh`, a project-scoped Docker clean / rebuild helper run on the host. `./.devcontainer/manage.sh clean` removes this project's containers, networks, volumes, and locally-built image in one step; `clean containers` / `clean image` / `clean volumes` delete a single resource kind while preserving the others (e.g. `clean volumes` keeps the built image for a fast rebuild); `rebuild` rebuilds the image with `--no-cache` and recreates the container; `prune-cache` prunes the Docker build cache (which, unlike the others, cannot be scoped to one project and so is global). Destructive commands confirm first unless `-y` is passed. Scoping is automatic — the script drives `docker compose` against the generated compose file, so it never touches unrelated projects.

### Changed

- **BREAKING (generated artifacts)**: The generated `.devcontainer/` is now host-independent and safe to commit to a shared repository — every team member builds the same committed `.devcontainer/` with no per-host regeneration. The generated `.devcontainer/.env` no longer carries the `UID`, `GID`, or `DOCKER_GID` keys; `docker-compose.yml` drops the `user:` override, the `UID`/`GID`/`DOCKER_GID` `build.args`, and the `group_add:` entry; and the image builds the container user at a fixed uid/gid (1000). The container now starts as `root` and `docker-entrypoint.sh` remaps that user to the host owner of the bind-mounted workspace (and joins the docker socket's group when `docker_socket` is enabled) before dropping privileges back to the user. `devcontainer.json` gains `"remoteUser"` and `"updateRemoteUserUID": false` so VS Code attaches as the unprivileged user without running its own host-UID remap on top. Re-run `cocoon gen` to regenerate, then commit the result; teammates only need `docker compose build` (or to reopen the dev container). Because the entrypoint now needs the `CHOWN`, `SETUID`, and `SETGID` capabilities at container start, `cocoon gen` rejects a `[container.capabilities].drop` list that contains any of them (or `ALL`). `[[mounts]].target` is also validated more strictly — only `[A-Za-z0-9._/-]` and the `${USERNAME}` placeholder are allowed, since the target now also flows into the generated Dockerfile.
- **BREAKING (plugin authors)**: The `docker-cli` plugin no longer accepts a `DOCKER_GID` build arg — `[install].build_args` was removed from its `plugin.toml`. The container user's access to the mounted docker socket is configured at container start by `docker-entrypoint.sh`. Custom plugins that copied docker-cli's old `build_args = ["DOCKER_GID"]` pattern to receive a host group id should drop it and let the entrypoint handle the socket group instead.
- The `docker-cli` plugin is no longer enabled by default — its `plugin.toml` now has `default = false`. `cocoon init --yes` without `--plugins` generates `[plugins] enable = []` instead of pre-selecting `docker-cli`, and the interactive plugin picker starts with nothing pre-checked. Add `docker-cli` explicitly (via `--plugins` or the picker) when you need the in-container Docker client, and pair it with `docker_socket = true` so it can reach the host daemon.

## [0.4.0] - 2026-05-15

### Added

- `cocoon init` now prompts for an install method when an enabled plugin declares two or more entries under `[install.methods]` in its `plugin.toml`. Each option lists the method name and its description; the plugin's `default_method` is pre-selected so pressing Enter accepts the recommendation. Plugins with a single declared method are silently skipped — no prompt churn for the common case. The choice is written to a new `[plugins.methods]` table in the generated `workspace.toml` (`<plugin-id> = "<method-name>"` per line); plugins absent from the table fall back to `default_method` at install time. Method prompts run **before** version prompts so the per-method upstream URL surfaces correctly under the version picker description.
- New `cocoon init --plugin-methods` flag, mirroring the existing `--plugin-versions` flag: `--plugin-methods="<id>=<method>,<id>=<method>"` skips the prompt for each named plugin (each `<id>` must also appear in `--plugins`; `<method>` must be a key under that plugin's `[install.methods]`). Used together with `--yes`, this drives the new method selection non-interactively from CI.
- New `cocoon plugin pin --method <name>` flag: pin emits — or upserts under `--write` — both a `<id> = "<method>"` line under `[plugins.methods]` and the existing inline-table line under `[plugins.versions]`. The method is validated against the plugin's `plugin.toml` (error message lists declared method names so typos are easy to fix). Checksums (`--amd64-checksum` / `--arm64-checksum`) are workspace-scoped, not per-method; when switching methods refresh the checksums so the install script's SHA256 verification matches the new artifact.
- `copilot-cli` plugin offers two install methods: the default **`installer`** (the upstream `gh.io` installer) and **`binary`** (a direct download of `copilot-linux-${arch}.tar.gz` from the `github/copilot-cli` GitHub Release, dropped at `~/.local/bin/copilot`). Pick `binary` when `gh.io` is unreachable or policy forbids the `curl|sh` pattern. Switching methods is `cocoon init --plugin-methods="copilot-cli=binary"` (or via the interactive prompt) — refresh `checksum_amd64` / `checksum_arm64` in `[plugins.versions]` so the install script's SHA256 verification still matches the new artifact.

### Changed

- **BREAKING (plugin authors)**: `install.sh` as a plugin script filename is no longer supported. Every plugin in `internal/plugin/catalog/<id>/` now ships an `install.<category>.sh` instead, paired with a mandatory `[install.methods.<category>]` declaration in `plugin.toml`. The loader rejects a literal `install.sh` and reports the migration steps in the error. Category names follow a canonical 4-word vocabulary so the workspace `[plugins.methods]` table reads the same way across the catalog: **`binary`** (single binary placed on PATH), **`installer`** (vendor `curl ... | bash` script), **`apt`** (apt repo / .deb), **`archive`** (multi-file tar/zip extracted to a directory tree). Plugin authors with custom plugins under `~/.cocoon/plugins/<id>/install.sh` need to rename + add `[install.methods.<category>]` to `plugin.toml`; the error message walks them through it. End users with stock catalog plugins are unaffected.
- **BREAKING**: `cocoon plugin scaffold --template` accepts the 4 catalog vocabulary words (`installer` / `binary` / `apt` / `archive`) instead of the legacy `curl-pipe` / `tarball` / `generic` names. Scaffold output now lands at `install.<category>.sh` (not `install.sh`) and the generated `plugin.toml` includes a matching `[install.methods.<category>]` entry plus `default_method` — both made mandatory by the loader. `--template tarball` is rejected with an "unknown template" error; replace with `--template binary --version-capable`.

## [0.3.1] - 2026-05-14

### Added

- New `node` plugin: installs Node.js from the official nodejs.org tarball into `/usr/local/node` with SHA256 verification (`linux-x64` / `linux-arm64`). When `node = { pin = "..." }` is omitted from `[plugins.versions]` the install script resolves the latest LTS automatically by parsing `https://nodejs.org/dist/index.tab`. `NPM_CONFIG_PREFIX` is set to `/home/${USERNAME}/.npm-global` so `npm install -g` writes to a named volume under the user's home instead of `/usr/local`, and both `~/.npm` (cache) and `~/.npm-global` are persisted across rebuilds.
- New `deno` plugin: installs Deno from the GitHub Release `deno-*-unknown-linux-gnu.zip` asset into `/usr/local/bin/deno` with SHA256 verification (`x86_64` / `aarch64`). When `deno = { pin = "..." }` is omitted from `[plugins.versions]` the install script follows the `releases/latest` redirect to find the newest stable tag. `DENO_DIR=/home/${USERNAME}/.deno` is persisted across rebuilds via a named volume.
- Combining `image = "node"` with `[plugins].enable = ["node"]`, or `image = "denoland/deno"` with `[plugins].enable = ["deno"]`, is now a validation error and the matching plugin is hidden from the `cocoon init` picker. Both pairs have the plugin overwriting or shadowing the base image's runtime — node plugin prepends `/usr/local/node/bin` to PATH (shadowing the base's `/usr/local/bin/node`), and the deno plugin unzips directly over `/usr/local/bin/deno` — so enabling both wastes docker-build time. Mirrors the existing `golang` ↔ `go` and `rust` ↔ `rust` conflicts.
- `cocoon init` now offers a per-plugin version picker for every enabled `version_capable` plugin: a single-screen select with two rows — `LATEST` (resolved at container build time) on top and `Other (manual input)` below, where Enter on the bottom row turns it into an editable input. Mirrors the existing image-version picker. cocoon does not verify whether the typed pin actually exists upstream — the prompt description points the user at the upstream release page; only a TOML-safe character regex (same as `image_version`) is enforced. Plugins already pinned via `--plugin-versions` are skipped (flag wins). LATEST is encoded as the absence of an entry in `[plugins.versions]`, so the install script's PIN-empty branch resolves the latest version at container build time.
- New `kubectl` plugin: installs the Kubernetes CLI from `https://dl.k8s.io/release/v${VERSION}/bin/linux/${ARCH}/kubectl` into `/usr/local/bin/kubectl` with SHA256 verification (amd64 / arm64). When `kubectl = { pin = "..." }` is omitted from `[plugins.versions]` the install script resolves the latest stable line by reading `https://dl.k8s.io/release/stable.txt`.
- New `helm` plugin: installs the Kubernetes package manager from the official `https://get.helm.sh/helm-v${VERSION}-linux-${ARCH}.tar.gz` tarball into `/usr/local/bin/helm` with SHA256 verification (amd64 / arm64). When `helm = { pin = "..." }` is omitted from `[plugins.versions]` the install script follows the `releases/latest` redirect on the `helm/helm` GitHub repository to find the newest stable tag.
- New `shellcheck` plugin: installs the shell static analyser from the GitHub Release `shellcheck-v${VERSION}.linux.${DOWNLOAD_ARCH}.tar.xz` asset into `/usr/local/bin/shellcheck` with SHA256 verification (`x86_64` / `aarch64`). When `shellcheck = { pin = "..." }` is omitted the install script follows the `releases/latest` redirect on `koalaman/shellcheck`. The plugin pulls in the `xz-utils` apt package so the tarball can be extracted on minimal base images.
- New `shfmt` plugin: installs the Go-based shell formatter from the GitHub Release `shfmt_v${VERSION}_linux_${ARCH}` static binary into `/usr/local/bin/shfmt` with SHA256 verification (amd64 / arm64). When `shfmt = { pin = "..." }` is omitted the install script follows the `releases/latest` redirect on `mvdan/sh`.
- New `dev-tools` apt category (default OFF) installing `git-lfs` (large-file storage for ML model and media assets), `strace` (system-call tracing for diagnosing stuck container processes), and `tmux` (terminal multiplexer so long-running `docker exec` builds and trainings survive disconnects).
- New `docker-buildx` plugin: installs the BuildKit-based `docker buildx` CLI plugin (single binary) from the `docker/buildx` GitHub Release into `/usr/libexec/docker/cli-plugins/docker-buildx` with SHA256 verification (amd64 / arm64). Paired with the `docker-cli` plugin (or a docker-bundled base image) the container reaches parity with the cocoon e2e workflow's `docker buildx bake` invocation — `docker buildx version`, `buildx build --cache-from=type=gha`, multi-platform builds via host BuildKit, etc. When `docker-buildx = { pin = "..." }` is omitted from `[plugins.versions]` the install script follows the `releases/latest` redirect on `docker/buildx`.

### Changed

- **BREAKING**: `cocoon init` and `cocoon plugin pin --write` now emit `[plugins.versions]` as one section header with one inline-table line per plugin (`go = { pin = "1.23.4" }`) instead of the previous `[plugins.versions.<id>]` subsection blocks. The TOML loader still accepts both forms, but `cocoon plugin pin --write` refuses to operate on a workspace.toml that still contains legacy subsection blocks; convert each block to an inline-table line under `[plugins.versions]` before invoking `--write`. Existing files keep loading; regenerating them via `cocoon init` or `cocoon plugin pin --write` migrates the format.
- **BREAKING**: `plugin.toml` `[metadata]` gains a required `url` field, and the upstream URL is no longer embedded in `description` as `... (https://...)`. `cocoon init`'s per-plugin version picker now renders the upstream URL on its own line under the prompt description, so users can copy/paste it into a browser to look up valid version strings before pinning. `cocoon plugin show` adds a `url:` row and `cocoon plugin list` adds a `URL` column. `cocoon plugin scaffold` gains a `--url` flag (required under `--non-interactive`) and an interactive URL prompt; descriptions passed to `--description` no longer need to embed a URL in parentheses. User-authored plugins under `~/.cocoon/plugins/` or `<project>/.cocoon/plugins/` must add `url = "https://..."` under `[metadata]`; loading fails with `url must not be empty` otherwise.

### Removed

- **BREAKING**: The `custom-ps1` plugin was removed. `starship` covers every shell (bash / zsh / fish) the bash-only `custom-ps1` covered, with a single declarative config. Workspace.toml files that still list `"custom-ps1"` under `[plugins].enable` fail validation with an `unknown plugin` error; replace it with `"starship"` (or drop the entry) and re-run `cocoon gen`.

## [0.3.0] - 2026-05-13

### Added

- `cocoon init` now prompts for port forwards as a separate question and emits an active `[ports]` block only when the user provides values. Skipping the prompt (blank input) keeps the commented-out `# [ports]` template so the section remains discoverable for later opt-in. A new `--ports <values>` flag drives the non-interactive path: it accepts a comma-separated list of docker-compose short-form mappings — container-only (`3000`), host:container (`8000:8000`), ranges (`3000-3005:3000-3005` / `9090-9091:8080-8081`), IPv4/IPv6 binds (`127.0.0.1:8001:8001`, `[::1]:80:80`), and protocols (`6060:6060/udp`). Each entry is validated by the same regex + numeric range + IP literal check that `[ports].forward` runs at `cocoon gen` time, so a string init accepts is guaranteed to load. The interactive prompt's rejection message is localized via the i18n catalog (Japanese under `LANG=ja_*`); the `--ports` flag keeps an English usage error consistent with the other init flag validators (`--service-name`, `--image`, `--username`, etc.).
- Colorized CLI output: errors print in red, warnings in yellow, success messages (file writes, completions) in green, notices (e.g. update-available banner) in cyan, headers and labels in bold, and the `cocoon self-update` `downloading ...` progress line is dimmed. Applies to `cocoon`, `cocoon gen`, `cocoon init`, `cocoon self-update`, `cocoon plugin show|pin`, the `install.sh` boot-strap script, and the plugin install scripts (`internal/plugin/catalog/*/install.sh`). Honors `NO_COLOR` (https://no-color.org) and `FORCE_COLOR`; auto-disabled when stderr is not a TTY.
- Update notifier: every `cocoon <cmd>` invocation checks GitHub Releases once per 24 hours and prints a single-line cyan notice on stderr when a newer release exists (`A new version vX.Y.Z is available (current: vA.B.C). Run \`cocoon self-update\` to upgrade.`). The result is cached at `~/.cache/cocoon/update_check.json` (respects `$XDG_CACHE_HOME`). Skipped for `cocoon version`, `cocoon self-update`, `cocoon help`, `--version`, when stderr is not a TTY, when `COCOON_NO_UPDATE_CHECK=1` is set, and on any network or cache error (failures are silent so the notifier never blocks the actual command).
- `cocoon gen` now touches each `[home_files].files` entry on the host with mode `0600` when missing (idempotent — existing files are left as-is, symlinks are trusted, and existing directories surface an error pointing at `rm -rf <path>` for recovery). Pairs with a new `initializeCommand` step in the generated `devcontainer.json` so VS Code "Reopen in Container" users get the same preparation without invoking `cocoon gen`. Previously the bind source could be silently auto-created as an empty directory by Docker at `docker compose up` time when the file was missing, breaking file-shaped readers in the container.
- `cocoon gen` prints a "Host files for [home_files]:" notice listing each declared entry so developers who skip VS Code Dev Containers can verify the host files exist before `docker compose up`.
- `cocoon gen` emits a warning to stderr when it detects it is running inside a container (`/.dockerenv` exists) and `[home_files]` is non-empty, since the host-side touch then runs against the inner container's `$HOME` instead of the Docker host's. Generation still proceeds because the compose source is `${HOME:?…}`-interpolated and resolves correctly when `docker compose up` is later invoked from the host.
- `[container].image` accepts five new language-runtime base images in addition to the existing `ubuntu` / `debian`: `node` (`26-bookworm-slim` / `24-bookworm-slim` / `22-bookworm-slim`), `python` (`3.14-slim-bookworm` / `3.13-slim-bookworm` / `3.12-slim-bookworm`), `golang` (`1.26.3-bookworm` / `1.26-bookworm` / `1.25-bookworm` / `1.24-bookworm`), `rust` (`1.95-bookworm` / `1.94-bookworm` / `1.93-bookworm`), and `denoland/deno` (`debian-2.7.14` / `debian-2.6.10` / `debian-2.5.7`). All five resolve to Debian (bookworm) variants so the existing apt-based plugin catalog continues to work. Image ids are written as DockerHub's **canonical name** — `golang` (not `go`) and `denoland/deno` (vendor namespace spelled out) — so a reader can recreate the FROM line from workspace.toml alone, no cocoon-side alias resolution required. Picking a language-runtime image skips a manual apt install of that toolchain at the cost of a slightly larger FROM layer.
- `cocoon init` interactive picker lists all seven images and only offers the per-image whitelisted versions. `--image <id>` / `--image-version <tag>` cover the non-interactive path.
- `cocoon init`'s image-version prompt is a single-screen text input with Tab-completion suggestions sourced from the curated whitelist. Users can Tab through the recommended tags or type any other well-formed Docker tag the upstream registry publishes (e.g. `golang:1.26.4-bookworm` the day it ships). The non-interactive path (`--image-version <tag>`) accepts the same relaxed set.

### Changed

- The generated `devcontainer.json` `initializeCommand` now wraps every `${HOME:?…}`-derived path in double quotes and uses `dirname --`, so a host `$HOME` containing spaces (e.g. macOS `/Users/Jane Doe`) does not word-split. Applies to both the existing `[certificates]` mkdir step and the new `[home_files]` touch steps. Existing `.devcontainer/devcontainer.json` files need to be regenerated to pick up the new quoting.
- The generated `docker-compose.yml` writes `[home_files]` bind sources as `${HOME:?HOME must be set on the host}/<rel>` instead of an absolute path resolved at `cocoon gen` time. The compose file is now portable between the gen environment and the host that runs `docker compose up` (they no longer have to share `$HOME`); the failure mode shifts to a clear shell error when `HOME` is unset on the host instead of a silently collapsed `/<rel>` path. Existing `.devcontainer/docker-compose.yml` files need to be regenerated to pick up the new shape.
- `image_version` is no longer restricted to the curated `SupportedImageVersions` list. Validation now enforces only the Docker-tag character set (letters, digits, dot, underscore, hyphen — no slash or colon) so users can pin a patch / new minor (e.g. `golang:1.26.4-bookworm`) the day upstream publishes it. The whitelist becomes a quick-pick suggestion in `cocoon init` and the recommended-tags table in `docs/configuration.md`; tag existence in the upstream registry is left to `docker pull` at build time.
- **BREAKING**: `[container].os` / `os_version` renamed to `[container].image` / `image_version`. The supported value set widened from two Linux distributions to seven images, so a name keyed off "OS" no longer fits. Migration: replace `os = "ubuntu"` with `image = "ubuntu"` and `os_version = "26.04"` with `image_version = "26.04"`. The validator emits a fail-fast error containing the rewrite snippet for any workspace.toml still using the old keys, so the migration is one-shot per file.
- **BREAKING**: `cocoon init --os` / `--os-version` flags renamed to `--image` / `--image-version`. CI invocations that pinned the old flags need a search-and-replace; cocoon does not accept the old names as aliases.
- **BREAKING**: Generated `Dockerfile` ARG names `OS_IMAGE` / `OS_VERSION` and the matching `.env` / docker-compose interpolation keys are renamed to `IMAGE` / `IMAGE_VERSION`. Anything outside cocoon that referenced these (e.g. a custom `docker build --build-arg OS_IMAGE=...` invocation) must be updated.
- Combining `image = "golang"` with `[plugins].enable = ["go"]`, or `image = "rust"` with `[plugins].enable = ["rust"]`, is now a validation error. The base image and the matching plugin both ship the same toolchain — golang to `/usr/local/go` (plugin tar overwrites the base) and rust to `$HOME/.cargo` (plugin shadows the base on `$PATH`) — so enabling both wasted docker-build time without changing the runtime. Use the base image **or** the plugin, not both; the error message includes the actionable rewrite.

### Fixed

- `cocoon gen` no longer injects a hardcoded `"forwardPorts": [3000]` into the generated `.devcontainer/devcontainer.json` when the workspace declares no `[ports]` and no `[devcontainer].forward_ports` override. The key is now omitted entirely in that case, so VS Code's "Ports" panel and `docker compose ps` only show ports the user actually declared. Workspaces that opt in via `[ports].forward = [...]` or `cocoon init --ports ...` are unaffected. Existing `.devcontainer/devcontainer.json` files need to be regenerated to pick up the change.
- UDP-only `[ports].forward` entries (short form `"6060:6060/udp"` or long form `{ target = 53, protocol = "udp" }`) are no longer leaked into `devcontainer.json`'s `forwardPorts`. VS Code's port tunnel is TCP-only, so a UDP entry registered there would silently fail to forward; cocoon now skips those entries with a single-line warning (same shape as the existing range / mode=host skips) so the user can reconcile their compose-only ports with the devcontainer output.
- Update notifier no longer freezes after a wall-clock rollback. The 24h TTL check now treats a cached `checked_at` in the future (e.g. the laptop slept through a timezone change, or NTP corrected a fast clock) as stale and re-fetches on the next invocation, instead of silently honoring the future timestamp for hours or days.
- Update notifier no longer delays subcommands by up to 30 seconds when GitHub is unreachable. The network call now has a 2-second budget per invocation (down from `release.DefaultTimeout`), so a stalled `api.github.com` falls back to the silent-fail path almost immediately instead of stalling every `cocoon <cmd>` until the upstream timeout fires.
- **Security**: `[home_files].files` entries are now restricted to `[A-Za-z0-9._/-]+` per path segment. Shell-special characters (`$`, backticks, `;`, `&`, `|`, `<`, `>`, `*`, `?`, `!`, quotes, backslashes, whitespace) are rejected at validation time so a repo-provided `workspace.toml` cannot inject commands into the host shell through the generated `initializeCommand`. Existing workspaces that used only conventional dotfile names are unaffected; anything that previously passed validation by accident now fails with an actionable message.

### Removed

- **BREAKING**: `[container].ubuntu_version` (deprecated since v0.2.0) is removed. The strict TOML parser now rejects it as an unknown key. Migration: rewrite to `image = "ubuntu"` / `image_version = "..."` directly (the v0.2 chained deprecation `ubuntu_version` → `os` / `os_version` is no longer needed).

## [0.2.0] - 2026-05-11

### Added

- `install.sh` accepts `COCOON_API_BASE` (default `https://api.github.com`) and `COCOON_RELEASE_BASE` (default `https://github.com`) overrides so the public installer can target GitHub Enterprise Server or local mirrors.
- `install.sh` accepts `COCOON_API_TOKEN` to send a bearer Authorization header when calling the GitHub API. Lifts the anonymous 60 req/hour rate limit (which can bite CI pipelines that share runner IP pools); end users who run `curl ... | sh` once interactively typically don't need it.
- Mount a named Docker volume `cocoon` at `/home/<user>/.cocoon` inside the dev container so per-user shell tweaks survive container rebuilds. The container's rc file (bash / zsh / fish) sources `~/.cocoon/.shellrc` (or `~/.cocoon/.shellrc.fish` for fish) automatically; edit those files from inside the container and they persist across `docker compose down && up --build` (only `down -v` resets them).
- Add `cocoon init --plugin-versions=<id>=<ref>,...` so a single command emits both `[plugins] enable` and `[plugins.versions]` blocks. Each `<id>` must already appear in `--plugins`, must be `version_capable`, and may not repeat. Replaces the prior workflow of pasting `cocoon plugin pin` output by hand.
- Add `cocoon plugin pin --write` to insert (or replace) a `[plugins.versions.<id>]` block directly in `workspace.toml`. The line-based mutator preserves comments and blank lines outside the target block; the existing stdout-only behavior remains the default. If `workspace.toml` has any per-id key assignment under `[plugins.versions]` (e.g. `<id> = "..."` or `<id> = { ... }`), `--write` refuses with a usage error instead of appending a duplicate block.
- New `[certificates]` section in `workspace.toml` toggles host TLS certificate auto-bake from `~/.cocoon/certs/*.crt`. **Default `enable = false`** — teams that never deal with corporate CAs commit `Dockerfile` / `docker-compose.yml` / `devcontainer.json` artifacts that contain no cert-related wiring at all (no `additional_contexts`, no `RUN --mount=type=bind`, no `initializeCommand`, no `SSL_CERT_FILE` ENV exports). When enabled, the compose generator declares `additional_contexts: cocoon_user_certs: ${HOME:?…}/.cocoon/certs` and the Dockerfile uses `RUN --mount=type=bind,from=cocoon_user_certs …` to install any certificates into the trust store before other apt operations, which is required for builds on networks that intercept TLS with a private CA. The RUN body is a shell-side conditional, so the same enabled Dockerfile builds successfully whether the developer has user certs in `~/.cocoon/certs/` or not.
- `cocoon init --certificates` / `--no-certificates` flags + interactive prompt drive the new section. When enabled, the generated `workspace.toml` carries `[certificates] enable = true` and the live wiring lands in `.devcontainer/*`; when disabled the section is omitted and a commented template documents how to opt in later.
- Generated `.devcontainer/devcontainer.json` carries `initializeCommand: "mkdir -p ${HOME:?…}/.cocoon/certs"` only when `[certificates]` is enabled, so VS Code Dev Containers users in opted-in workspaces automatically have the host directory created before the build, without needing the cocoon binary themselves. Plain `docker compose build` users (CI etc.) bypass that hook and need to run `mkdir -p ~/.cocoon/certs` once on the host before the first build.
- `cocoon gen` creates `~/.cocoon/certs/` on the host (mode 0700) when missing and prints a short notice describing where to drop corporate / private CA `.crt` files — but only when the workspace has `[certificates] enable = true`. Cert-free workspaces cause no host-side side effect and no notice in stdout.
- `${HOME:?…}` parameter expansion in the generated compose `additional_contexts` and devcontainer `initializeCommand` makes both fail fast with a clear error when `HOME` is unset on the host, instead of silently collapsing the path to `/.cocoon/certs`.

### Changed

- `cocoon plugin scaffold` now shows a multi-paragraph description on the interactive `Add install_user.sh?` prompt that explains the root + user split, when to opt in vs skip, and points to starship as the canonical example. Both EN and JA prompt catalogs are updated.
- `cocoon gen` no longer materializes the plugin catalog into `~/.cocoon/cache/build-context/`. Each enabled plugin's `install.sh` (and `install_user.sh` when present) is now inlined directly into the generated `.devcontainer/Dockerfile` via a single-quoted bash heredoc, and the `additional_contexts: plugins:` entry is dropped from `docker-compose.yml`. The build needs no external Docker context beyond the project tree, which means `cocoon gen` works the same way from inside the dev container as from the host (the previous flow assumed the build always ran on the host because the cache lived under the host `$HOME`). Existing `~/.cocoon/cache/build-context/` directories are no longer recreated and can be removed manually with `rm -rf ~/.cocoon/cache/build-context`.
- **BREAKING**: `cocoon plugin scaffold` now defaults `--plugins-dir` to `<workspace>/.cocoon/plugins` (auto-discovered from `workspace.toml`) instead of `./plugins`. Without `--plugins-dir` and outside a cocoon project, scaffold refuses with an actionable error rather than writing to `./plugins/<id>/`. Pass `--plugins-dir <path>` explicitly to override.
- **BREAKING**: TLS certificate auto-bake source path moved from `<project>/certs/*.crt` to `~/.cocoon/certs/*.crt`, and the feature is now opt-in via `[certificates] enable = true` in `workspace.toml` (default off). Migration: drop `[certificates]\nenable = true` into `workspace.toml`, run `mkdir -p ~/.cocoon/certs && mv ./certs/*.crt ~/.cocoon/certs/`, then re-run `cocoon gen`. Project-level `certs/` directories are no longer scanned, and cert wiring is no longer emitted unless the workspace opts in.

### Fixed

- `install.sh` now works on macOS. Previously the script declared darwin support but called `sha256sum` (a Linux coreutils binary not shipped with macOS), so `curl ... | sh` died with `missing required tool: sha256sum`. The script now falls back to `shasum -a 256` when `sha256sum` is absent.
- `[install].build_args` is now honoured symmetrically across `install.sh` and `install_user.sh`. Previously, the generator emitted the matching `ARG <name>` Dockerfile line only next to the `install.sh` RUN, so a plugin shipped with only `install_user.sh` (no `install.sh`) plus `build_args` ended up with `${<name>}` resolving to the empty string at build time. The generator now emits one `ARG <name>` line per plugin, attached to whichever hook runs first, so both hooks see the build-arg value via the per-RUN env prefix. ARGs are stage-scoped, so a single declaration is sufficient and no redundant duplicate is produced when both hooks exist.
- `[workspace] mount_root` resolution in the generated `docker-compose.yml`. Compose resolves bind-mount relative paths against the compose file's directory (`.devcontainer/`), so the previous output was one level too shallow: `mount_root = ".."` mounted the project root instead of its parent (sibling repos were not visible) and `mount_root = "."` mounted `.devcontainer/` itself instead of the project. Both cases now emit one extra `..` so they resolve to the user-facing target.
- Plugin authors that ship an `[install.env]` table without an `install.sh` (env-only plugins) no longer have the `ENV` directives silently dropped from the generated Dockerfile; the env block is emitted as its own snippet so the variables still land in the image.
- Catalog `claude-code` and `copilot-cli` plugins now export `~/.local/bin` to `PATH` via `[install.env]` so the installed CLIs are reachable in interactive shells without depending on another plugin (e.g. `uv`) to set the same PATH.
- Catalog `go` plugin now installs `build-essential` (gcc / make) so cgo builds and `go install` of native-dependent tools work out of the box.

### Removed

- **BREAKING**: drop `cocoon plugin remove` subcommand. The implementation was a thin wrapper around `os.RemoveAll` and is fully equivalent to `rm -rf <overlay>`. Migration: replace `cocoon plugin remove <id> --scope user` with `rm -rf ~/.cocoon/plugins/<id>` (or `<workspace>/.cocoon/plugins/<id>` for project scope).
- **BREAKING**: drop `cocoon plugin add` subcommand. The implementation copied an embedded plugin into a writable overlay; the name "add" misleadingly read as "enable" (LayeredFS already exposes the embedded catalog through `[plugins].enable` alone). Migration: to enable an embedded plugin, just list its id in `[plugins].enable` in `workspace.toml`. To customise an embedded plugin, the supported workflow is `cocoon plugin scaffold <new-id>` and adapting the logic. With a cocoon source checkout (`git clone` of the repo, or an unpacked GitHub Release source tarball), `cp -r internal/plugin/catalog/<id> ~/.cocoon/plugins/<id>/` is a shortcut; single-binary installs do not include the embedded source on disk. The `plugin.Materialize` helper used by `add` is also removed.
- **BREAKING**: drop the `cocoon config` noun group (`get`, `list`, `volumes`, `plugin-get`, `plugin-list`, `plugin-volumes`, `plugins-table`, `validate-workspace`, `validate-plugins`, `has-section`, `list-sidecars`, `dump-devcontainer`, `dump-repositories`, `repositories`, `format-repositories`). The group existed to feed bash entry-point scripts that were retired in v0.1.0; nothing inside cocoon depends on it. External scripts that scraped `workspace.toml` via `cocoon config` should switch to a dedicated TOML parser (e.g., `tomlq`, `taplo`, or a small Go / Python helper).

## [0.1.0] - 2026-05-09

### Added

- Add `cocoon init` for interactive `workspace.toml` generation with prompts for service name, username, OS, OS version, login shell, mount range, devcontainer toggle, alias bundles, apt categories, and plugins.
- Add non-interactive flags (`--yes`, `--service-name`, `--username`, `--os`, `--os-version`, `--shell`, `--mount-root`, `--devcontainer`, `--no-devcontainer`, `--apt-categories`, `--plugins`, `--alias-bundles`, `--force`) so CI and scripts can drive `cocoon init` without TTY interaction.
- Add localized inline comments and commented-out section templates to the generated `workspace.toml` for in-file feature discovery.
- Add `cocoon gen` to emit `.devcontainer/{Dockerfile, docker-compose.yml, docker-entrypoint.sh, .env, devcontainer.json}` from `workspace.toml`.
- Add `cocoon plugin` noun group with `list`, `show`, `add`, `remove`, `pin`, and `scaffold` subcommands backed by an embedded plugin catalog and `LayeredFS` (project > user > embedded) overrides.
- Add `cocoon config` noun group exposing `get`, `list`, `volumes`, `plugin-get`, `plugin-list`, `plugin-volumes`, `plugins-table`, `validate-workspace`, `validate-plugins`, `has-section`, `list-sidecars`, `dump-devcontainer`, `dump-repositories`, `repositories`, and `format-repositories`.
- Add `cocoon self-update` with GitHub release download, SHA256 verification, and atomic-rename swap.
- Add `cocoon version`.
- Add 10 apt categories (`text-editors`, `vcs`, `utilities`, `compression`, `build`, `search`, `network`, `monitoring`, `python3`, `json-yaml`) selectable in `cocoon init`.
- Add 3 alias bundles (`git`, `ls`, `docker`) selectable in `cocoon init`, merged into `[container.shell] aliases`.
- Add Dockerfile-heredoc shell rc injection so `[container.shell] env` and `aliases` flow directly into `~/.bashrc` / `~/.zshrc` / `~/.config/fish/config.fish` at image build time.
- Add `COMPOSE_PROJECT_NAME` derivation from the project directory basename so docker compose namespacing matches the host directory.
- Add i18n catalog (English / Japanese) covering every CLI prompt, error message, and inline `workspace.toml` comment, switched via `WORKSPACE_LANG` / `LC_ALL` / `LC_MESSAGES` / `LANG`.

[Unreleased]: https://github.com/sukekyo26/cocoon/compare/v0.22.2...HEAD
[0.22.2]: https://github.com/sukekyo26/cocoon/compare/v0.22.1...v0.22.2
[0.22.1]: https://github.com/sukekyo26/cocoon/compare/v0.22.0...v0.22.1
[0.22.0]: https://github.com/sukekyo26/cocoon/compare/v0.21.5...v0.22.0
[0.21.5]: https://github.com/sukekyo26/cocoon/compare/v0.21.4...v0.21.5
[0.21.4]: https://github.com/sukekyo26/cocoon/compare/v0.21.3...v0.21.4
[0.21.3]: https://github.com/sukekyo26/cocoon/compare/v0.21.2...v0.21.3
[0.21.2]: https://github.com/sukekyo26/cocoon/compare/v0.21.1...v0.21.2
[0.21.1]: https://github.com/sukekyo26/cocoon/compare/v0.21.0...v0.21.1
[0.21.0]: https://github.com/sukekyo26/cocoon/compare/v0.20.5...v0.21.0
[0.20.5]: https://github.com/sukekyo26/cocoon/compare/v0.20.4...v0.20.5
[0.20.4]: https://github.com/sukekyo26/cocoon/compare/v0.20.3...v0.20.4
[0.20.3]: https://github.com/sukekyo26/cocoon/compare/v0.20.2...v0.20.3
[0.20.2]: https://github.com/sukekyo26/cocoon/compare/v0.20.1...v0.20.2
[0.20.1]: https://github.com/sukekyo26/cocoon/compare/v0.20.0...v0.20.1
[0.20.0]: https://github.com/sukekyo26/cocoon/compare/v0.19.0...v0.20.0
[0.19.0]: https://github.com/sukekyo26/cocoon/compare/v0.18.0...v0.19.0
[0.18.0]: https://github.com/sukekyo26/cocoon/compare/v0.17.2...v0.18.0
[0.17.2]: https://github.com/sukekyo26/cocoon/compare/v0.17.1...v0.17.2
[0.17.1]: https://github.com/sukekyo26/cocoon/compare/v0.17.0...v0.17.1
[0.17.0]: https://github.com/sukekyo26/cocoon/compare/v0.16.0...v0.17.0
[0.16.0]: https://github.com/sukekyo26/cocoon/compare/v0.15.7...v0.16.0
[0.15.7]: https://github.com/sukekyo26/cocoon/compare/v0.15.6...v0.15.7
[0.15.6]: https://github.com/sukekyo26/cocoon/compare/v0.15.5...v0.15.6
[0.15.5]: https://github.com/sukekyo26/cocoon/compare/v0.15.4...v0.15.5
[0.15.3]: https://github.com/sukekyo26/cocoon/compare/v0.15.2...v0.15.3
[0.15.2]: https://github.com/sukekyo26/cocoon/compare/v0.15.1...v0.15.2
[0.15.1]: https://github.com/sukekyo26/cocoon/compare/v0.15.0...v0.15.1
[0.15.0]: https://github.com/sukekyo26/cocoon/compare/v0.14.2...v0.15.0
[0.14.2]: https://github.com/sukekyo26/cocoon/compare/v0.14.1...v0.14.2
[0.14.1]: https://github.com/sukekyo26/cocoon/compare/v0.14.0...v0.14.1
[0.14.0]: https://github.com/sukekyo26/cocoon/compare/v0.13.0...v0.14.0
[0.13.0]: https://github.com/sukekyo26/cocoon/compare/v0.12.0...v0.13.0
[0.12.0]: https://github.com/sukekyo26/cocoon/compare/v0.11.0...v0.12.0
[0.11.0]: https://github.com/sukekyo26/cocoon/compare/v0.10.2...v0.11.0
[0.10.2]: https://github.com/sukekyo26/cocoon/compare/v0.10.1...v0.10.2
[0.10.1]: https://github.com/sukekyo26/cocoon/compare/v0.10.0...v0.10.1
[0.10.0]: https://github.com/sukekyo26/cocoon/compare/v0.9.2...v0.10.0
[0.9.2]: https://github.com/sukekyo26/cocoon/compare/v0.9.1...v0.9.2
[0.9.1]: https://github.com/sukekyo26/cocoon/compare/v0.9.0...v0.9.1
[0.9.0]: https://github.com/sukekyo26/cocoon/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/sukekyo26/cocoon/compare/v0.7.6...v0.8.0
[0.7.6]: https://github.com/sukekyo26/cocoon/compare/v0.7.5...v0.7.6
[0.7.5]: https://github.com/sukekyo26/cocoon/compare/v0.7.4...v0.7.5
[0.7.4]: https://github.com/sukekyo26/cocoon/compare/v0.7.3...v0.7.4
[0.7.3]: https://github.com/sukekyo26/cocoon/compare/v0.7.2...v0.7.3
[0.7.2]: https://github.com/sukekyo26/cocoon/compare/v0.7.1...v0.7.2
[0.7.1]: https://github.com/sukekyo26/cocoon/compare/v0.7.0...v0.7.1
[0.7.0]: https://github.com/sukekyo26/cocoon/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/sukekyo26/cocoon/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/sukekyo26/cocoon/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/sukekyo26/cocoon/compare/v0.3.1...v0.4.0
[0.3.1]: https://github.com/sukekyo26/cocoon/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/sukekyo26/cocoon/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/sukekyo26/cocoon/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/sukekyo26/cocoon/releases/tag/v0.1.0
