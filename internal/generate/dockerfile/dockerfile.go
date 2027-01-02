// Package dockerfile generates the workspace Dockerfile.
package dockerfile

import (
	"cmp"
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/shellrc"
	"github.com/sukekyo26/cocoon/internal/generate/tmplx"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// entrypointScript embeds docker-entrypoint.sh so cocoon ships as a single
// binary with no host-side script dependency.
//
//go:embed entrypoint.sh
var entrypointScript string

// EntrypointScript is written next to the Dockerfile with mode 0o755.
func EntrypointScript() string { return entrypointScript }

// ErrInvalidVersionOverride is returned when a plugin that downloads one file
// for every architecture is given two different checksums.
var ErrInvalidVersionOverride = errors.New("dockerfile: invalid version override")

// Options carries inputs Generate needs beyond ctx.
type Options struct {
	WorkspaceRoot string
	// RepoDir overrides the directory name baked into the rc-loader echo
	// lines. When empty, filepath.Base(WorkspaceRoot) is used. Tests set
	// this to a fixed value so snapshot output does not depend on the
	// checkout's directory name.
	RepoDir  string
	Plugins  map[string]*plugin.Plugin
	Warnings *warn.Sink
}

// osSetup holds the parts of the Dockerfile that depend on the base image's
// package manager.
type osSetup struct {
	// packages are the root steps that come before the user is created: the
	// package manager's configuration, the CA certificates and every package.
	packages string
	// sudoGroup is the group whose members may use sudo.
	sudoGroup string
	// shadowFix is a command that ends the RUN that creates the user; "" when
	// the image's /etc/shadow needs none.
	shadowFix string
	// certEnv points tools at the CA bundle; "" without [certificates].
	certEnv string
	// loginPathComment says why the login shells need the image's PATH put back.
	loginPathComment string
	// linkedDirsBehind makes login shells put back a dir that is another name of
	// one already in PATH behind the others: su - leaves out /bin here.
	linkedDirsBehind bool
	// loginEnvRedirect sends what loads the saved environment to a file that
	// login shells read after every file that changes a variable.
	loginEnvRedirect string
	// zprofile is the file zsh login shells read that must source
	// /etc/profile.d/cocoon-*.sh; "" when the image's zsh reads them by itself.
	zprofile string
	// bashCompletionSource names, as a regexp alternation, the files that load
	// bash-completion when the rc file sources one.
	bashCompletionSource string
	// zshAutosuggestions says whether zsh-autosuggestions is installed.
	zshAutosuggestions bool
}

// buildOSSetup returns the osSetup of the base image.
func buildOSSetup(
	ctx *generate.WorkspaceContext, plugins map[string]*plugin.Plugin, enabled []string, warnings *warn.Sink,
) (osSetup, error) {
	if ctx.Image().Family == config.FamilyDnf {
		return dnfSetup(ctx, plugins, enabled, warnings)
	}
	return aptSetup(ctx, plugins, enabled, warnings)
}

// certEnvBlock points the tools that read a CA bundle themselves at bundle.
func certEnvBlock(bundle string) string {
	return "# CA bundle env vars for tools that read them directly.\n" +
		"ENV SSL_CERT_FILE=" + bundle + "\n" +
		"ENV CURL_CA_BUNDLE=" + bundle + "\n" +
		"ENV REQUESTS_CA_BUNDLE=" + bundle + "\n" +
		"ENV NODE_EXTRA_CA_CERTS=" + bundle
}

type templateData struct {
	Image                  string
	ImageVersion           string
	PackageSetup           string
	SudoGroup              string
	ShadowFix              string
	LocaleLang             string
	LocaleLanguage         string
	RepoDir                string
	LoginShellPath         string
	LoginPathComment       string
	LoginEnvRedirect       string
	LinkedDirsBehind       bool
	Zprofile               string
	RCFilePath             string
	CustomShellRC          string
	ShellCompletionInit    string
	ShellHistoryInit       string
	DockerfilePreUserSetup string
	SkelCopies             string
	CustomCertificates     string
	PluginInstalls         string
	PluginScriptCopies     string
	ContainerEnv           string
	DockerfilePostPlugins  string
	FragmentChecks         fragmentChecks
	CocoonWorkspace        string
	CocoonBindPaths        string
	ImageSyncDirs          string
	WorkspaceDir           string
	SudoPasswordSetup      string
	PluginPathRCLine       string
	PluginPathFile         string
	PluginPathScript       string
}

//nolint:lll // Dockerfile RUN/echo lines cannot be wrapped without changing semantics.
var tmpl = tmplx.MustParse("dockerfile", `{{ define "giveToUser" }}      find "$dir/" -type f -links +1 \( ! -user "${USERNAME}" -o ! -group "${USERNAME}" \) \
        -exec sh -c 'for f; do cp -p "$f" "$f.cocoon-unlink" && mv -f "$f.cocoon-unlink" "$f" || exit 1; done' sh {} + && \
      find "$dir/" \( ! -user "${USERNAME}" -o ! -group "${USERNAME}" \) -exec chown -h "${USERNAME}:${USERNAME}" {} + && \{{ end -}}
{{ define "clearAccounts" }}getent passwd "${USERNAME}"{{ if eq . "late" }} 1000{{ end }} | sort -u | while IFS=: read -r name _ id _ _ ehome _; do \
        if [ "$id" != 1000 ]; then echo "cocoon: the base image already has a user '$name' (uid $id). cocoon replaces only an account with uid 1000, so it cannot create the user ${USERNAME}. Set another username in [container] of cocoon.toml and run cocoon gen." >&2; exit 1; fi; \
{{- if eq . "late" }}
        if [ "$ehome" = "/home/${USERNAME}" ]; then userdel "$name"; else userdel -r "$name"; fi || exit 1; \
{{- else }}
        userdel -r "$name" || exit 1; \
{{- end }}
    done && \
    getent group "${USERNAME}"{{ if eq . "late" }} 1000{{ end }} | sort -u | while IFS=: read -r name _ id _; do \
        if [ "$id" != 1000 ]; then echo "cocoon: the base image already has a group '$name' (gid $id). cocoon replaces only a group with gid 1000, so it cannot create the group ${USERNAME}. Set another username in [container] of cocoon.toml and run cocoon gen." >&2; exit 1; fi; \
        groupdel "$name" || exit 1; \
    done{{ end -}}
{{ define "cocoonEnv" -}}
ENV COCOON_USER=${USERNAME}
ENV COCOON_WORKSPACE="{{ .CocoonWorkspace }}"
ENV COCOON_BIND_PATHS="{{ .CocoonBindPaths }}"
{{ end -}}
# syntax=docker/dockerfile:1.7
# Auto-generated by cocoon — do not edit directly.
ARG IMAGE={{ .Image }}
ARG IMAGE_VERSION={{ .ImageVersion }}
{{ with .PluginScriptCopies -}}
# The plugins' install scripts and the .curlrc that gives up on a stalled
# download, bind-mounted into the RUNs below. Not in the image. --chmod lets the
# container user read them whatever the host's umask.
FROM scratch AS plugin-scripts
{{ . }}

{{ end -}}
FROM ${IMAGE}:${IMAGE_VERSION}

ARG USERNAME

{{ .PackageSetup }}

# The base image's account and group named ${USERNAME} (ubuntu:24.04 ships
# 'ubuntu', node 'node') go before pre_user_setup, home included, so the home
# is made from /etc/skel as for any other name. On an id other than 1000 the
# build stops. The layer's content is fixed, so it stays cached.
RUN {{ template "clearAccounts" "early" }}

{{ with .DockerfilePreUserSetup -}}
{{ . }}
# Back to root and /bin/sh, whatever the fragment above left: the steps below
# rely on both.
USER root
SHELL ["/bin/sh", "-c"]

{{ end -}}
{{ with .SkelCopies -}}
{{ . }}

{{ end -}}
# The container user is created with a FIXED uid/gid (1000) so the committed
# .devcontainer/ stays host-independent; docker-entrypoint.sh remaps it to the
# host owner at container start. An account or group still holding the name
# or id 1000 (the base image's 'ubuntu' when the user is another name, or one
# pre_user_setup made) is removed first when its id is 1000; on another id the
# build stops. Its home is kept when it is the user's: what pre_user_setup
# wrote there stays.
# useradd -m leaves a home that already exists (pre_user_setup wrote under
# it) owned by root and without /etc/skel, so then the missing skel entries
# are copied in and the whole home is given to the user, as the snapshot RUN below does for its dirs.
# The home keeps the mode that step gave it. A symlinked home is
# refused: the chown would follow it out of the home. A skel entry is skipped
# when its parent in the home is not a directory or resolves outside the home
# (a symlink pre_user_setup left there): what the user put there wins.
RUN {{ .FragmentChecks.PreRoot }}{{ template "clearAccounts" "late" }} && \
    groupadd -g 1000 ${USERNAME} && \
    home="/home/${USERNAME}" && \
    if [ -L "$home" ]; then echo "cocoon: $home is a symbolic link before the user is created, and giving the home to ${USERNAME} would follow it. Create $home as a directory, or leave it to useradd, in [dockerfile].pre_user_setup or the base image." >&2; exit 1; fi && \
    home_existed="" && if [ -d "$home" ]; then home_existed=1; fi && \
    useradd -m -s {{ .LoginShellPath }} -u 1000 -g 1000 ${USERNAME} && \
    if [ -n "$home_existed" ]; then \
      dir="$home"; \
      { [ ! -d /etc/skel ] || (cd /etc/skel && find . -mindepth 1 -exec sh -c 'd="$(readlink -f "$1")"; shift; for f; do p="$(readlink -f "$d/${f%/*}")"; case "$p/" in "$d"/*) ;; *) continue ;; esac; [ -d "$p" ] || continue; [ -e "$d/$f" ] || [ -L "$d/$f" ] || cp -a "$f" "$d/$f" || exit 1; done' sh "$dir" {} +); } && \
{{ template "giveToUser" }}
      true; \
    fi && \
    usermod -aG {{ .SudoGroup }} ${USERNAME} && \
    echo "${USERNAME} ALL=(ALL) NOPASSWD:ALL" > /etc/sudoers.d/${USERNAME} && \
    chmod 0440 /etc/sudoers.d/${USERNAME}{{ with .ShadowFix }} && \
    {{ . }}{{ end }}

USER ${USERNAME}
WORKDIR /home/${USERNAME}

# Set locale environment variables
ENV LANG={{ .LocaleLang }}
ENV LANGUAGE={{ .LocaleLanguage }}
ENV LC_ALL={{ .LocaleLang }}

# Inputs read by docker-entrypoint.sh, which remaps the fixed-uid user above
# to the host owner at container start.
{{ template "cocoonEnv" . }}
# Ensure the active login shell's rc file exists before any later RUN
# (plugin install scripts, cert env exports, completion init) adds lines to
# it. It sits directly in $HOME, outside every volume.
RUN {{ .FragmentChecks.PreUser }}touch "$HOME/{{ .RCFilePath }}"
{{- with .PluginPathRCLine }} && \
    printf '%s\n' '{{ . }}' >>"$HOME/{{ $.RCFilePath }}"
{{- end }}

# Seed ~/.cocoon with a placeholder rc file so the cocoon named volume
# (mounted at /home/${USERNAME}/.cocoon at runtime) inherits this comment
# header on first start. Edits inside the container persist across
# 'docker compose down' + 'up --build' because the named volume keeps the
# writable layer; only 'down -v' resets it.
RUN mkdir -p "$HOME/.cocoon" && \
    printf '# cocoon: persisted shell rc (bash/zsh). Edit freely; survives container rebuild.\n' \
        > "$HOME/.cocoon/.shellrc"

{{ .ShellCompletionInit }}

{{ with .CustomCertificates -}}
{{ . }}

{{ end -}}
{{ with .PluginInstalls -}}
{{ . }}

{{ end -}}
{{ with .ContainerEnv -}}
{{ . }}

{{ end -}}
{{ with .DockerfilePostPlugins -}}
{{ . }}
# Back to /bin/sh and the entrypoint's inputs, whatever the fragment above
# left; the RUN below sets its own USER.
SHELL ["/bin/sh", "-c"]
{{ template "cocoonEnv" $ }}
{{ end -}}
# Snapshot the image's files of each volume-backed dir below, with a stamp
# naming this build; docker-entrypoint.sh extracts a snapshot into its named
# volume when the volume's stamp differs. Runs as root after post_plugins so
# it holds whatever USER that left, and before the shell history setup so no
# history file lands in a snapshot. Each snapshot is one root-owned tar: the
# usermod -u of a uid remap leaves it alone, and the user can read it even
# when it holds files only their owner may read. The tar is taken before the
# stamp is written: a partial copy must not carry the stamp into the volume,
# or the next start would skip the retry. The dir's stamp belongs to the user,
# who rewrites it after each copy. Only a missing dir is created: install -d
# would also reset an existing one's mode. Every entry in a dir that is not
# the user's (a root step or plugin may leave some) is given to the user first:
# the user extracts the snapshot and could not replace it in the volume. A
# hard-linked file is first replaced by a copy, so the chown cannot reach its
# other names outside the dir on a storage driver that keeps the link. A dir
# below a volume has / in its name, which the snapshot and the stamp write as +.
USER root
RUN {{ .FragmentChecks.PostRoot }}stamp="$(cat /proc/sys/kernel/random/uuid)" && \
    mkdir -p "/home/${USERNAME}/.image-sync/files" "/home/${USERNAME}/.image-sync/stamps" && \
    for d in {{ .ImageSyncDirs }}; do \
      dir="/home/${USERNAME}/$d"; \
      key="$(printf '%s' "$d" | tr / +)"; \
      { [ -d "$dir" ] || install -d -o "${USERNAME}" -g "${USERNAME}" "$dir"; } && \
{{ template "giveToUser" }}
      tar --numeric-owner -C "$dir" -cf "/home/${USERNAME}/.image-sync/files/$key.tar" . && \
      printf '%s\n' "$stamp" >"$dir/.cocoon-image-stamp" && \
      chown "${USERNAME}:${USERNAME}" "$dir/.cocoon-image-stamp" && \
      printf '%s\n' "$stamp" >"/home/${USERNAME}/.image-sync/stamps/$key" || exit 1; \
    done
USER ${USERNAME}

# Setup persistent shell history
RUN {{ .FragmentChecks.PostUser }}{{ .ShellHistoryInit }}

{{ with .CustomShellRC -}}
{{ . }}

{{ end -}}
{{ .LoginPathComment }}
USER root
RUN <<'COCOON_PATH_BLOCK'
set -eu
f=/etc/profile.d/cocoon-path.sh
printf "cocoon_image_path='%s'\n" "$(printf '%s' "$PATH" | sed "s/'/'\\\\''/g")" >"$f"
cat >>"$f" <<'COCOON_PATH_SH'
if [ "$(command -p id -u)" != 0 ]; then
  PATH=$(
    set -f
    IFS=:
    add=
{{- if .LinkedDirsBehind }}
    behind=
{{- end }}
    for dir in $cocoon_image_path; do
      [ -n "$dir" ] || continue
{{- if .LinkedDirsBehind }}
      for seen in $add${PATH-}; do
        if [ "$dir" != "$seen" ] && [ "$dir" -ef "$seen" ]; then
          case ":${PATH-}$behind:" in *":$dir:"*) ;; *) behind="$behind:$dir" ;; esac
          continue 2
        fi
      done
{{- end }}
      case ":$add${PATH-}:" in
        *":$dir:"*) ;;
        *) add="$add$dir:" ;;
      esac
    done
    if [ -n "${PATH-}" ]; then
      printf '%s' "$add$PATH{{ if .LinkedDirsBehind }}$behind{{ end }}"
    else
      printf '%s' "${add%:}{{ if .LinkedDirsBehind }}$behind{{ end }}"
    fi
  )
  export PATH
fi
unset cocoon_image_path
COCOON_PATH_SH
cat {{ .LoginEnvRedirect }} <<'COCOON_ENV_SH'
if [ "$(command -p id -u)" != 0 ] && [ -r /run/cocoon/login-env.sh ]; then
  . /run/cocoon/login-env.sh
fi
COCOON_ENV_SH
{{- with .Zprofile }}
mkdir -p /etc/zsh
printf '%s\n' "emulate sh -c '. /etc/profile.d/cocoon-path.sh'" "emulate sh -c '. /etc/profile.d/cocoon-env.sh'" >>{{ . }}
{{- end }}
COCOON_PATH_BLOCK
{{- with .PluginPathFile }}

# The plugins' PATH dirs, in front in interactive shells: the rc line written
# next to the rc touch above sources this file. Written last so toggling a
# plugin rebuilds this layer only, not every plugin install.
RUN mkdir -p /etc/cocoon && cat >{{ . }} <<'COCOON_PLUGIN_PATH'
{{ $.PluginPathScript }}COCOON_PLUGIN_PATH
{{- end }}

# Entrypoint: runs as root to remap UID/GID to the host owner, then drops
# privileges to ${USERNAME} and re-execs itself. The unprivileged re-entry
# copies the ~/.image-sync snapshots into their volumes once per image build
# before exec'ing CMD.
COPY .devcontainer/docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh
RUN chmod +x /usr/local/bin/docker-entrypoint.sh

{{ with .SudoPasswordSetup -}}
{{ . }}

{{ end -}}
ENTRYPOINT ["docker-entrypoint.sh"]
CMD ["sleep", "infinity"]

WORKDIR /home/${USERNAME}/{{ .WorkspaceDir }}
`, nil)

// Generate produces the Dockerfile and the plugin install scripts that belong in
// generate.PluginScriptsDir: none when [workspace].plugin_scripts puts them in
// the Dockerfile.
func Generate(ctx *generate.WorkspaceContext, opts Options) (string, []Script, error) {
	cocoonWorkspace, bindPaths := cocoonEntrypointPaths(ctx)
	enabled := ctx.EnabledPlugins()
	for _, r := range ReplacedRefreshDirs(ctx, opts.Plugins, enabled) {
		opts.Warnings.Warn(warn.RefreshVolumeMounted, "mounts."+strconv.Itoa(r.Mount)+".target", r.PluginID, "~/"+r.Target)
	}

	plugins, err := renderPlugins(ctx, opts, enabled, bindPaths)
	if err != nil {
		return "", nil, err
	}
	setup, err := buildOSSetup(ctx, opts.Plugins, enabled, opts.Warnings)
	if err != nil {
		return "", nil, err
	}

	preUser, postPlugins := buildDockerfileHooks(ctx, opts.Warnings)
	_, lang, language := ctx.ResolveLocale()

	loginShell := ctx.LoginShell()
	rcPath := ctx.RCFilePath()
	zprofile := setup.zprofile
	if loginShell != "zsh" {
		zprofile = ""
	}

	customShellRC, err := shellrc.RenderDockerfileBlock(ctx)
	if err != nil {
		return "", nil, fmt.Errorf("dockerfile: %w", err)
	}

	pathRCLine, pathFile, pathScript := pluginPathRC(ctx, opts.Plugins, enabled)

	data := templateData{
		Image:                  ctx.WS.Container.Image,
		ImageVersion:           ctx.WS.Container.ImageVersion,
		PackageSetup:           setup.packages,
		SudoGroup:              setup.sudoGroup,
		ShadowFix:              setup.shadowFix,
		LocaleLang:             lang,
		LocaleLanguage:         language,
		RepoDir:                pickRepoDir(opts.RepoDir, cmp.Or(opts.WorkspaceRoot, ctx.ProjectDir)),
		LoginShellPath:         ctx.LoginShellPath(),
		LoginPathComment:       setup.loginPathComment,
		LoginEnvRedirect:       setup.loginEnvRedirect,
		LinkedDirsBehind:       setup.linkedDirsBehind,
		Zprofile:               zprofile,
		RCFilePath:             rcPath,
		CustomShellRC:          customShellRC,
		ShellCompletionInit:    buildShellCompletionInit(loginShell, rcPath, setup),
		ShellHistoryInit:       buildShellHistoryInit(loginShell, rcPath),
		DockerfilePreUserSetup: preUser,
		SkelCopies:             buildSkelCopies(ctx),
		CustomCertificates:     setup.certEnv,
		PluginInstalls:         plugins.installs,
		PluginScriptCopies:     plugins.scriptCopies,
		ContainerEnv:           buildContainerEnv(ctx.WS.Container.Env),
		DockerfilePostPlugins:  postPlugins,
		FragmentChecks:         buildFragmentChecks(preUser != "", postPlugins != "", ctx.Username()),
		CocoonWorkspace:        cocoonWorkspace,
		CocoonBindPaths:        strings.Join(bindPaths, ":"),
		ImageSyncDirs:          strings.Join(ImageSyncDirs(ctx, opts.Plugins, enabled), " "),
		WorkspaceDir:           ctx.WS.Workspace.DirOrDefault(),
		SudoPasswordSetup:      buildSudoPasswordSetup(ctx),
		PluginPathRCLine:       pathRCLine,
		PluginPathFile:         pathFile,
		PluginPathScript:       pathScript,
	}

	out, err := tmplx.Render(tmpl, data)
	if err != nil {
		return "", nil, fmt.Errorf("dockerfile: %w", err)
	}
	return out, plugins.scripts, nil
}

// renderedPlugins is the plugins' part of the Dockerfile. scripts are the files
// to write beside it.
type renderedPlugins struct {
	installs     string
	scriptCopies string
	scripts      []Script
}

func renderPlugins(
	ctx *generate.WorkspaceContext, opts Options, enabled, bindPaths []string,
) (renderedPlugins, error) {
	none := renderedPlugins{installs: "", scriptCopies: "", scripts: nil}
	overrides, err := shareChecksums(opts.Plugins, ctx.EffectivePluginVersions())
	if err != nil {
		return none, err
	}
	warnMissingChecksums(opts.Plugins, overrides, ctx.PluginMethods(), ctx.Image().Family, ctx.Lock != nil, opts.Warnings)
	installs, scripts, err := generatePluginInstalls(
		opts.Plugins, enabled, ctx.PluginsFS, userDirTargets(ctx, bindPaths), overrides, ctx.PluginMethods(),
		shellEnv{
			rcFileAbs:  ctx.RCFileAbs(),
			loginShell: ctx.LoginShell(),
			family:     ctx.Image().Family,
			elRelease:  ctx.Image().ELRelease,
		})
	if err != nil {
		return none, err
	}
	inline := ctx.WS.Workspace.InlinePluginScripts()
	copies, err := scriptCopies(scripts, inline)
	if err != nil {
		return none, err
	}
	if inline {
		scripts = nil
	}
	return renderedPlugins{installs: installs, scriptCopies: copies, scripts: scripts}, nil
}

// fragmentChecks holds the check that opens the first root RUN and the first
// user RUN after each [dockerfile] fragment.
type fragmentChecks struct {
	PreRoot, PreUser, PostRoot, PostUser string
}

//nolint:lll // the hints are single shell echo strings.
func buildFragmentChecks(prePresent, postPresent bool, username string) fragmentChecks {
	pre := fragmentCheck{
		fragment: "pre_user_setup",
		present:  prePresent,
		homeHint: "An ENV or ARG HOME in the base image changed it.",
		userHint: "Build with ./.devcontainer/manage.sh build, which passes USERNAME as a build argument.",
	}
	// Without the fragment, nothing cocoon generates between the user
	// creation and this check sets HOME or USERNAME: plugin and
	// [container.env] keys are refused by config.EnvKeyReserved.
	const editedHint = "Nothing cocoon generates sets it after the user is created: look for an ENV or ARG %s above this step in .devcontainer/Dockerfile, and run cocoon gen to rewrite the file."
	post := fragmentCheck{
		fragment: "post_plugins",
		present:  postPresent,
		homeHint: fmt.Sprintf(editedHint, "HOME"),
		userHint: fmt.Sprintf(editedHint, "USERNAME"),
	}
	return fragmentChecks{
		PreRoot:  buildFragmentCheck(pre, "creating the user", username),
		PreUser:  buildFragmentCheck(pre, "the shell rc setup", username),
		PostRoot: buildFragmentCheck(post, "the image-sync snapshot", username),
		PostUser: buildFragmentCheck(post, "the shell history setup", username),
	}
}

// fragmentCheck names a [dockerfile] fragment for buildFragmentCheck.
// homeHint and userHint say what to do when the fragment is absent, which
// depends on where in the Dockerfile the check runs.
type fragmentCheck struct {
	fragment string
	present  bool
	homeHint string
	userHint string
}

// buildFragmentCheck returns the commands, ending in a continuation, that
// open a RUN after a [dockerfile] fragment and fail the build when HOME is
// not the passwd home of the RUN's user or USERNAME is not the configured
// name. The generated steps and plugin scripts rely on both, and neither can
// be put back after an ENV, ARG or FROM in a fragment. Each fragment is
// checked in a root RUN and in a user RUN: an ENV HOME matches at most one of
// the two passwd homes. The message names the fragment only when there is
// one.
//
//nolint:lll // shell RUN lines cannot be wrapped without changing semantics.
func buildFragmentCheck(c fragmentCheck, step, username string) string {
	where := "before " + step
	homeHint := c.homeHint
	userHint := c.userHint
	if c.present {
		where = "after [dockerfile]." + c.fragment + ", " + where
		homeHint = `Do not set HOME there (ENV or ARG); write paths as /home/\${USERNAME}.`
		userHint = "Remove any ENV or ARG USERNAME and any FROM from [dockerfile]." + c.fragment +
			", and build with ./.devcontainer/manage.sh build."
	}
	return `home_want="$(getent passwd "$(id -u)" | cut -d: -f6)" && \
    if [ "$HOME" != "$home_want" ]; then echo "cocoon: HOME is '$HOME' ` + where + `, not '$home_want' (the passwd home). ` + homeHint + `" >&2; exit 1; fi && \
    if [ "${USERNAME}" != "` + username + `" ]; then echo "cocoon: USERNAME is '${USERNAME}' ` + where + `, not '` + username + `'. ` + userHint + `" >&2; exit 1; fi && \
    `
}

// buildSudoPasswordSetup returns the RUN that rewrites the sudoers entry to
// require a password and the ENV that tells the entrypoint to set one, or ""
// when password sudo is off. The base user-creation RUN wrote the passwordless
// entry; this overwrites it as the FINAL root step (after every plugin
// install), because some installers (e.g. aws-cli, aws-sam-cli) call `sudo` as
// the unprivileged user during the build. The image carries no password: the
// account stays locked, as useradd leaves it, until the entrypoint sets one.
func buildSudoPasswordSetup(ctx *generate.WorkspaceContext) string {
	if !ctx.PasswordSudoEnabled() {
		return ""
	}
	return `# Require a password for sudo. Emitted last (after every plugin install) so
# build-time sudo stays passwordless for installers that call it. The image holds
# no password: docker-entrypoint.sh sets it at each start, and until then the
# account is locked, so sudo refuses.
RUN echo "${USERNAME} ALL=(ALL) ALL" > /etc/sudoers.d/${USERNAME} && \
    chmod 0440 /etc/sudoers.d/${USERNAME}
ENV COCOON_SUDO=` + config.SudoModePassword
}

// pickRepoDir falls back to filepath.Base(WorkspaceRoot). Tests pass an
// explicit override so the snapshot does not depend on the checkout name.
func pickRepoDir(override, root string) string {
	if override != "" {
		return override
	}
	return filepath.Base(root)
}

// cocoonEntrypointPaths returns the resolved container workspace path and the
// bind-mount paths at or under the user's home, the workspace first. docker-entrypoint.sh
// stats the workspace to detect the host uid/gid, and must never chown a bind
// mount (that rewrites ownership on the host). The nesting branch mirrors
// compose.workspaceBindMount: only a cwd-only mount (IsNestedMount) nests the
// workspace under <dir>/<service> (ctx.ServiceName()), so any parent mount
// ("..", "../..", …) stays flat at <dir>.
func cocoonEntrypointPaths(ctx *generate.WorkspaceContext) (workspace string, bindPaths []string) {
	user := ctx.Username()
	home := "/home/" + user
	workspace = home + "/" + ctx.WS.Workspace.DirOrDefault()
	if ctx.WS.Workspace.IsNestedMount() {
		workspace += "/" + ctx.ServiceName()
	}
	paths := []string{workspace}
	for _, m := range ctx.HomeFileMounts() {
		paths = append(paths, ctx.ContainerPath(m.Target))
	}
	for _, m := range ctx.Mounts() {
		if t := ctx.ContainerPath(m.Target); t == home || strings.HasPrefix(t, home+"/") {
			paths = append(paths, t)
		}
	}
	return workspace, paths
}

// userDirTargets returns the dirs the user-dirs RUN must own: the [volumes]
// paths and the parent of each bind mount below the home. Docker creates a
// mount point's missing parents root-owned, and without a uid remap nothing
// re-owns them (lair#101). Each path is written as /home/${USERNAME}/… so
// expandUserDirs owns its whole chain too; config validation keeps [volumes]
// below the home.
func userDirTargets(ctx *generate.WorkspaceContext, bindPaths []string) []string {
	home := "/home/" + ctx.Username()
	toArg := func(p string) string { return "/home/${USERNAME}" + p[len(home):] }
	vols := ctx.CustomVolumes()
	out := make([]string, 0, len(vols)+len(bindPaths))
	for _, k := range slices.Sorted(maps.Keys(vols)) {
		out = append(out, toArg(ctx.ContainerPath(vols[k])))
	}
	for _, p := range bindPaths {
		if dir := path.Dir(p); strings.HasPrefix(dir, home+"/") {
			out = append(out, toArg(dir))
		}
	}
	return out
}

// dropSeen returns pkgs with any entry already present in seen removed, and
// registers each kept package into seen (so duplicates within pkgs collapse
// too). aptSections composes the per-layer seen set that decides what each apt
// layer drops — see there.
func dropSeen(pkgs []string, seen map[string]struct{}) []string {
	out := make([]string, 0, len(pkgs))
	for _, p := range pkgs {
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}

// bashCompletionLoaded returns a pattern for a non-comment line of a bash rc
// file that sources one of files (a regexp alternation), as the .bashrc in the
// /etc/skel of every supported image does.
func bashCompletionLoaded(files string) string {
	return `^[^#]*(^|[;&|[:space:]])(\.|source)[[:space:]]+"?(` + files + `)("|;|[[:space:]]|$)`
}

// buildShellCompletionInit wires shell completion into the rc-file. For bash
// it appends only when the rc file does not load bash-completion yet.
func buildShellCompletionInit(shell, rcFile string, setup osSetup) string {
	switch shell {
	case "bash":
		rc := `"$HOME/` + rcFile + `"`
		return "# Enable bash completion unless the rc file (e.g. the skel copy) already does\n" +
			"RUN grep -Eq '" + bashCompletionLoaded(setup.bashCompletionSource) + "' " + rc + " || { \\\n" +
			"    echo 'if [ -f /usr/share/bash-completion/bash_completion ]; then' >> " + rc + " && \\\n" +
			"    echo '  . /usr/share/bash-completion/bash_completion' >> " + rc + " && \\\n" +
			"    echo 'fi' >> " + rc + "; }"
	case "zsh":
		rc := `"$HOME/` + rcFile + `"`
		if !setup.zshAutosuggestions {
			return "# Enable zsh completion\n" +
				"RUN echo 'autoload -Uz compinit && compinit' >> " + rc
		}
		return "# Enable zsh completion + autosuggestions\n" +
			"RUN echo 'autoload -Uz compinit && compinit' >> " + rc + " && \\\n" +
			"    echo 'source /usr/share/zsh-autosuggestions/zsh-autosuggestions.zsh 2>/dev/null || true' >> " + rc
	}
	return ""
}

// buildShellHistoryInit returns the commands of the RUN that configures shell
// history; each shell uses a separate state file.
func buildShellHistoryInit(shell, rcFile string) string {
	switch shell {
	case "bash":
		rc := `"$HOME/` + rcFile + `"`
		return "echo 'export HISTFILE=~/.local/state/.bash_history_docker' >> " + rc + " && \\\n" +
			"    echo 'export HISTSIZE=10000' >> " + rc + " && \\\n" +
			"    echo 'export HISTFILESIZE=20000' >> " + rc + " && \\\n" +
			"    mkdir -p ~/.local/state && touch ~/.local/state/.bash_history_docker"
	case "zsh":
		rc := `"$HOME/` + rcFile + `"`
		return "echo 'export HISTFILE=~/.local/state/.zsh_history_docker' >> " + rc + " && \\\n" +
			"    echo 'export HISTSIZE=10000' >> " + rc + " && \\\n" +
			"    echo 'export SAVEHIST=20000' >> " + rc + " && \\\n" +
			"    mkdir -p ~/.local/state && touch ~/.local/state/.zsh_history_docker"
	}
	return "true"
}

// buildContainerEnv renders [container.env] as one ENV instruction with
// sorted keys. It sits after the plugin installs so a PATH append lands
// behind the plugins' PATH, and before the cocoon-path RUN so login shells
// keep it. Values were validated to need no escaping inside double quotes.
func buildContainerEnv(env map[string]string) string {
	if len(env) == 0 {
		return ""
	}
	lines := make([]string, 0, len(env))
	for _, k := range slices.Sorted(maps.Keys(env)) {
		lines = append(lines, fmt.Sprintf(`%s="%s"`, k, env[k]))
	}
	return "# [container.env]\nENV " + strings.Join(lines, " \\\n    ")
}

// buildSkelCopies emits COPY directives that land under /etc/skel; the
// subsequent `useradd -m` copies and chowns them to the new user (no
// explicit chown needed). Inserted between pre_user_setup and useradd
// while the build is still executing as root.
func buildSkelCopies(ctx *generate.WorkspaceContext) string {
	entries := ctx.SkelEntries()
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("# Dotfiles seeded into the new user's home via /etc/skel\n")
	for i, e := range entries {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "COPY %s /etc/skel/%s", e.Source, e.Target)
	}
	return b.String()
}

func buildDockerfileHooks(ctx *generate.WorkspaceContext, warnings *warn.Sink) (preUser, postPlugins string) {
	wrap := func(content, label string) string {
		text := strings.TrimSpace(content)
		if text == "" {
			return ""
		}
		warnings.Warn(warn.DockerfileVerbatim, label)
		return fmt.Sprintf("# === user-defined dockerfile.%s (from your config) ===\n%s\n# === end dockerfile.%s ===",
			label, text, label)
	}
	return wrap(ctx.DockerfilePreUserSetup(), "pre_user_setup"),
		wrap(ctx.DockerfilePostPlugins(), "post_plugins")
}

// pluginPathRC is pluginPathScript over the enabled plugins' dirs with
// ${USERNAME} replaced by the user name, as the rc runs after that build
// ARG is gone.
func pluginPathRC(
	ctx *generate.WorkspaceContext, plugins map[string]*plugin.Plugin, enabled []string,
) (rcLine, file, script string) {
	dirs := pluginPathDirs(plugins, pluginInstallOrder(plugins, enabled))
	for i, d := range dirs {
		dirs[i] = ctx.ExpandUsername(d)
	}
	return pluginPathScript(dirs)
}
