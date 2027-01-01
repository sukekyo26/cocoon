// Package config loads, validates and re-emits the config file and plugin.toml.
//
// Optional sections are modelled as pointers so a missing section can be
// distinguished from an empty one.
package config

import "time"

// Workspace mirrors the config file.
type Workspace struct {
	Workspace     *WorkspaceSpec            `toml:"workspace,omitempty"`
	Container     ContainerSpec             `toml:"container"`
	Plugins       PluginsSpec               `toml:"plugins"`
	Ports         *PortsSpec                `toml:"ports,omitempty"`
	Apt           *AptSpec                  `toml:"apt,omitempty"`
	Dnf           *DnfSpec                  `toml:"dnf,omitempty"`
	Volumes       map[string]string         `toml:"volumes,omitempty"`
	Env           map[string]string         `toml:"env,omitempty"`
	Mounts        []Mount                   `toml:"mounts,omitempty"`
	HomeFiles     *HomeFilesSpec            `toml:"home_files,omitempty"`
	Locale        *LocaleSpec               `toml:"locale,omitempty"`
	Certificates  *CertificatesSpec         `toml:"certificates,omitempty"`
	Dockerfile    *DockerfileSpec           `toml:"dockerfile,omitempty"`
	Services      map[string]SidecarService `toml:"services,omitempty"`
	Devcontainer  Devcontainer              `toml:"devcontainer,omitempty"`
	CodeWorkspace *CodeWorkspaceSpec        `toml:"code_workspace,omitempty"`
	Lockfile      *LockFileSpec             `toml:"lockfile,omitempty"`
}

func (w *Workspace) HasDevcontainer() bool { return len(w.Devcontainer) > 0 }

// DefaultLockFileName is the lock file's basename when [lockfile].name is
// unset. It lives here (not in internal/lockfile) so the schema accessor can
// reference it without the import cycle that internal/lockfile → config
// already establishes.
const DefaultLockFileName = "cocoon.lock"

// DefaultConfigFileName is the config file's basename: the one Discover looks
// for and `cocoon init` writes.
const DefaultConfigFileName = "cocoon.toml"

// LockFileSpec models the optional [lockfile] section.
type LockFileSpec struct {
	// Name overrides the lock file's basename (written next to the discovered config file).
	// Pointer distinguishes "field omitted" (default DefaultLockFileName) from
	// an explicit value.
	Name *string `toml:"name,omitempty"`
	// MinReleaseAgeDays is how many days ago a version must have been published
	// for `cocoon lock` to take it for "latest"; nil is no limit.
	MinReleaseAgeDays *int `toml:"min_release_age_days,omitempty"`
}

// MinReleaseAge is safe on a nil receiver and is 0 when there is no limit.
func (l *LockFileSpec) MinReleaseAge() time.Duration {
	if l == nil || l.MinReleaseAgeDays == nil {
		return 0
	}
	return time.Duration(*l.MinReleaseAgeDays) * 24 * time.Hour
}

// NameOrDefault is safe on a nil receiver and defaults to DefaultLockFileName.
func (l *LockFileSpec) NameOrDefault() string {
	if l == nil || l.Name == nil || *l.Name == "" {
		return DefaultLockFileName
	}
	return *l.Name
}

// WorkspaceSpec models the optional [workspace] section. Defaults apply when
// the section is missing or fields are zero.
type WorkspaceSpec struct {
	// MountRoot selects which slice of the host filesystem is bind-mounted
	// into the container under /home/<user>/<dir> (a cwd-only "." mount nests
	// the project at <dir>/<service> — see IsNestedMount / HostMountPath).
	//
	//   "."     — mount the project directory itself (default).
	//   ".."    — mount the parent directory so sibling repos are visible.
	//   "../.." — mount an ancestor N levels up; any chain of ".." segments
	//             is accepted to reach a higher "fat workspace" root.
	//
	// IsValidMountRoot is the single gate: empty, ".", or a chain of ".."
	// segments. The `cocoon init` picker offers "."/".." plus a free-text
	// entry for deeper chains, and the loader enforces the same constraint.
	MountRoot string `toml:"mount_root,omitempty"`

	// Dir overrides the in-container workdir parent directory under
	// /home/<user>/. Empty falls back to "workspace". Multi-segment paths
	// (e.g. "work/myproject") are accepted so callers can match a host
	// path layout that tools like AWS SAM expect. Validated by
	// RelPathProblem.
	Dir string `toml:"dir,omitempty"`

	// DevContainer toggles emission of .devcontainer/devcontainer.json.
	// Pointer so the loader can distinguish "field omitted" (defaults true)
	// from an explicit `devcontainer = false`.
	DevContainer *bool `toml:"devcontainer,omitempty"`

	// PluginScripts is where `cocoon gen` puts the plugin install scripts:
	// PluginScriptsFiles (the default when empty) or PluginScriptsInline.
	PluginScripts string `toml:"plugin_scripts,omitempty"`
}

// The values of [workspace].plugin_scripts.
const (
	PluginScriptsFiles  = "files"  // .devcontainer/plugins/, which the Dockerfile copies
	PluginScriptsInline = "inline" // in the Dockerfile itself
)

// InlinePluginScripts is safe on a nil receiver and defaults to false.
func (w *WorkspaceSpec) InlinePluginScripts() bool {
	return w != nil && w.PluginScripts == PluginScriptsInline
}

func (w *WorkspaceSpec) MountRootOrDefault() string {
	if w == nil || w.MountRoot == "" {
		return "."
	}
	return w.MountRoot
}

// IsNestedMount reports whether only the project directory is bind-mounted
// (mount_root "."), in which case the host source already carries the project
// basename and the container path nests it under <dir>/<service>. Any parent
// mount ("..", "../..", …) maps the host directory flat onto <dir>.
func (w *WorkspaceSpec) IsNestedMount() bool {
	return w.MountRootOrDefault() == "."
}

// HostMountPath returns the bind-mount source path relative to the generated
// compose file, which lives in .devcontainer/. Compose resolves relative bind
// paths against the compose file's directory, so reaching the project root
// (mount_root ".") takes one ".." and every extra ancestor level adds another:
// "." → "..", ".." → "../..", "../.." → "../../..".
func (w *WorkspaceSpec) HostMountPath() string {
	mr := w.MountRootOrDefault()
	if mr == "." {
		return ".."
	}
	return "../" + mr
}

func (w *WorkspaceSpec) DirOrDefault() string {
	if w == nil || w.Dir == "" {
		return "workspace"
	}
	return w.Dir
}

// DevContainerOrDefault is true unless explicitly set false.
func (w *WorkspaceSpec) DevContainerOrDefault() bool {
	if w == nil || w.DevContainer == nil {
		return true
	}
	return *w.DevContainer
}

// ContainerSpec models the [container] section. Image is the canonical
// DockerHub image name pulled verbatim into the FROM line; ImageVersion is
// the image-specific tag. The closed image set lives in SupportedImages;
// each row lists the tags suggested for it. Using canonical names means
// a reader can recreate the FROM line from the config file alone — no alias
// resolution required.
type ContainerSpec struct {
	ServiceName  string `toml:"service_name"`
	Username     string `toml:"username"`
	Image        string `toml:"image"`
	ImageVersion string `toml:"image_version"`

	// SharedImage names the image the team shares in a registry, without a tag:
	// cocoon adds the tag. The container then starts from that image, and is
	// built locally only when the registry does not have the tag yet. nil or
	// unset builds locally.
	SharedImage *string `toml:"shared_image,omitempty"`

	Resources *Resources          `toml:"resources,omitempty"`
	Shell     *ContainerShellSpec `toml:"shell,omitempty"`
	// Env becomes one Dockerfile ENV, seen by every process in the image
	// (root and docker exec included), unlike Shell.Env which only the
	// interactive shell rc reads.
	Env          map[string]string `toml:"env,omitempty"`
	Hosts        map[string]string `toml:"hosts,omitempty"`
	DNS          *DNSSpec          `toml:"dns,omitempty"`
	Sysctls      map[string]any    `toml:"sysctls,omitempty"`
	Capabilities *CapabilitiesSpec `toml:"capabilities,omitempty"`
	SecurityOpt  *SecurityOptSpec  `toml:"security_opt,omitempty"`
	Sudo         *SudoSpec         `toml:"sudo,omitempty"`
	Skel         []SkelEntry       `toml:"skel,omitempty"`

	// GroupAdd lists supplementary groups the container user joins. A name or
	// a numeric GID goes to Compose `group_add:`; "device:<path>" names a
	// container path of Devices, whose GID docker-entrypoint.sh reads at start.
	GroupAdd []string `toml:"group_add,omitempty"`
	// Devices maps host devices into the container as Compose `devices:`
	// entries (`HOST:CONTAINER[:rwm]`).
	Devices []string `toml:"devices,omitempty"`
	// IPC sets the container's IPC namespace mode (Compose `ipc:`), e.g.
	// "host" for ML workloads that need a large shared-memory segment.
	IPC *string `toml:"ipc,omitempty"`
	// Gpus requests GPU access (Compose `gpus:`). Only the literal "all" is
	// supported; the per-device list form is not yet exposed.
	Gpus *string `toml:"gpus,omitempty"`

	// DockerSocket opts in to bind-mounting /var/run/docker.sock so DinD
	// workflows can reach the host daemon. When true the generators add the
	// bind mount; docker-entrypoint.sh reconciles the container user's group
	// membership to the socket's GID at container start. Pointer so the
	// loader can distinguish "field omitted" (default false) from an explicit
	// `docker_socket = false`.
	DockerSocket *bool `toml:"docker_socket,omitempty"`
}

// DockerSocketEnabled defaults to the secure value (false).
func (c *ContainerSpec) DockerSocketEnabled() bool {
	return c.DockerSocket != nil && *c.DockerSocket
}

// SharedImageName returns the shared_image value, or "" when it is not set.
func (c *ContainerSpec) SharedImageName() string {
	if c.SharedImage == nil {
		return ""
	}
	return *c.SharedImage
}

// SupportedShells is the closed set of login shells `cocoon init` can pick
// and that [container.shell].default validates against. The Dockerfile and
// shellrc generators branch on these.
var SupportedShells = []string{"bash", "zsh"}

// SkelEntry seeds a file from the build context into /etc/skel so useradd -m
// copies it into the new user's home (e.g. .editorconfig / .gitignore_global
// / .tmux.conf).
type SkelEntry struct {
	Source string `toml:"source"`
	Target string `toml:"target"`
}

// SecurityOptSpec mirrors [container.security_opt]. Each field becomes one
// Compose `security_opt:` list entry.
type SecurityOptSpec struct {
	Seccomp         *string `toml:"seccomp,omitempty"`
	AppArmor        *string `toml:"apparmor,omitempty"`
	NoNewPrivileges *bool   `toml:"no_new_privileges,omitempty"`
}

// ComposeArgs renders the security_opt entries in a fixed order (seccomp,
// apparmor, no-new-privileges) so generated YAML is deterministic. Safe on a
// nil receiver; returns nil when nothing is set. Shared by the main container
// (WorkspaceContext.SecurityOptions) and sidecar rendering.
func (s *SecurityOptSpec) ComposeArgs() []string {
	if s == nil {
		return nil
	}
	out := make([]string, 0, 3)
	if s.Seccomp != nil {
		out = append(out, "seccomp="+*s.Seccomp)
	}
	if s.AppArmor != nil {
		out = append(out, "apparmor="+*s.AppArmor)
	}
	if s.NoNewPrivileges != nil && *s.NoNewPrivileges {
		out = append(out, "no-new-privileges:true")
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Sudo mode values for [container.sudo].mode. The set is intentionally just
// two: "nopasswd" (the default, passwordless sudo) and "password" (sudo
// requires a password the entrypoint sets from ~/.cocoon/sudo-password). There is NO
// "none"/"disabled" value — disabling sudo is expressed by
// [container.security_opt] no_new_privileges = true, so encoding "no sudo"
// here too would be two sources of truth for one fact (DRY).
const (
	SudoModeNoPasswd = "nopasswd"
	SudoModePassword = "password"
)

// SudoSpec models [container.sudo]. mode selects the sudoers policy baked into
// the image. When mode = "password" the entrypoint reads the hash of the
// user's password from the host's ~/.cocoon/sudo-password at each start and
// sets it via chpasswd -e; without one it leaves the account locked, so sudo refuses rather than
// degrading to passwordless.
type SudoSpec struct {
	// Pointer distinguishes "field omitted" (default "nopasswd") from an
	// explicit value.
	Mode *string `toml:"mode,omitempty"`
}

// SudoModeOrDefault is safe on a nil receiver and defaults to "nopasswd".
func (s *SudoSpec) SudoModeOrDefault() string {
	if s == nil || s.Mode == nil || *s.Mode == "" {
		return SudoModeNoPasswd
	}
	return *s.Mode
}

// CapabilitiesSpec mirrors [container.capabilities]. Values are bare names
// without the `CAP_` prefix (e.g. "SYS_PTRACE").
type CapabilitiesSpec struct {
	Add  []string `toml:"add,omitempty"`
	Drop []string `toml:"drop,omitempty"`
}

// DNSSpec mirrors [container.dns].
type DNSSpec struct {
	Servers []string `toml:"servers,omitempty"`
	Search  []string `toml:"search,omitempty"`
}

// ContainerShellSpec mirrors [container.shell]. Aliases and Env are written
// into the rc-file at image build time (`export K=V` / `alias k='v'`). No
// host-side companion file is written.
type ContainerShellSpec struct {
	Default *string           `toml:"default,omitempty"`
	Aliases map[string]string `toml:"aliases,omitempty"`
	Env     map[string]string `toml:"env,omitempty"`
}

// Resources models [container.resources].
type Resources struct {
	ShmSize         *string  `toml:"shm_size,omitempty"`
	PidsLimit       *int     `toml:"pids_limit,omitempty"`
	StopGracePeriod *string  `toml:"stop_grace_period,omitempty"`
	CPUs            *float64 `toml:"cpus,omitempty"`
	Memory          *string  `toml:"memory,omitempty"`
	NofileSoft      *int     `toml:"nofile_soft,omitempty"`
	NofileHard      *int     `toml:"nofile_hard,omitempty"`
}

// PluginsSpec models [plugins]. A plugin is enabled (and optionally
// version-pinned) by one entry in the EnableRaw array; install method and
// extra knobs live in the two side tables.
//
// EnableRaw is the TOML-decoded [plugins].enable array. Each element is
// "<id>" (enable, unpinned: the latest, frozen by `cocoon lock`) or
// "<id>=<version>" (exact pin) — uv/pip-style so a plugin is named once, and
// array order is the deterministic install order. LoadWorkspace
// post-processes EnableRaw into Enable (the ordered id list) and seeds the
// matching Versions[id].Spec/Pin.
//
// OptionsRaw is the TOML-decoded [plugins.options] table: per-id inline
// tables carrying a plugin's [install.extra_versions] knobs (e.g. Android
// SDK's api_level / build_tools) and optional manual checksum_amd64 /
// checksum_arm64, which win over those in cocoon.lock.
// It never carries the main version — that is in the enable array. LoadWorkspace
// folds it into Versions[id].Extra / Checksum*.
//
// Methods maps a plugin id to the user-selected install method name (a key
// in that plugin's [install.methods] section); absent entries fall back to
// the plugin's default_method.
//
// Test code that bypasses LoadWorkspace must populate Enable and Versions
// directly (EnableRaw / OptionsRaw are decode-only).
type PluginsSpec struct {
	EnableRaw  []string                         `toml:"enable"`
	OptionsRaw map[string]any                   `toml:"options,omitempty"`
	Methods    map[string]string                `toml:"methods,omitempty"`
	Enable     []string                         `toml:"-"`
	Versions   map[string]PluginVersionOverride `toml:"-"`
}

// PluginVersionOverride models the resolved version inputs for one enabled
// plugin. Spec is the user's version constraint, derived from the
// [plugins].enable entry: "=<version>" (an exact pin), or "" for an element
// without a version (frozen to a concrete version by `cocoon lock`). Pin is
// the concrete version baked into the generated Dockerfile's PIN="..." env —
// the exact version for an "=<version>" Spec and "" otherwise (build-time
// resolution) — and is overwritten by a cocoon.lock entry when one exists.
// ChecksumAmd64 / ChecksumArm64 normally come from cocoon.lock and are nil
// until `cocoon lock` records them; a manual value from [plugins.options] wins
// over the lock's. Extra
// carries any [plugins.options] knobs a plugin opts into via
// [install.extra_versions] (e.g. Android SDK's api_level / build_tools);
// it is nil when no extra keys are set. ExtraArrays is the subset of those
// keys the config file wrote as a TOML array: the array is already joined
// into Extra here, but the plugin manifest is not available at load time, so
// plugin.CheckSettings uses this set to reject an array on a knob the plugin did not
// declare with list = true.
type PluginVersionOverride struct {
	Spec          string
	Pin           string
	ChecksumAmd64 *string
	ChecksumArm64 *string
	Extra         map[string]string
	ExtraArrays   map[string]struct{}
}

// PortsSpec models [ports]. Each Forward entry is either a docker-compose
// short-form string ("3000:3000", "127.0.0.1:5432:5432/tcp",
// "3000-3005:3000-3005") or a long-form table with the keys target,
// published, host_ip, protocol, mode. See ComposePortEntries for the
// normalized representation consumed by generators.
type PortsSpec struct {
	Forward []any `toml:"forward"`
}

// AptSpec models [apt].
type AptSpec struct {
	Packages []string    `toml:"packages,omitempty"`
	Mirror   *AptMirror  `toml:"mirror,omitempty"`
	Proxy    *AptProxy   `toml:"proxy,omitempty"`
	Sources  []AptSource `toml:"sources,omitempty"`
}

// AptMirror rewrites the image's archive URLs (Image.AptArchives) to URL.
type AptMirror struct {
	URL string `toml:"url"`
}

// AptProxy writes /etc/apt/apt.conf.d/95proxy at build time. Either field
// may be omitted.
type AptProxy struct {
	HTTP  *string `toml:"http,omitempty"`
	HTTPS *string `toml:"https,omitempty"`
}

// AptSource declares one third-party apt repository. The generator places
// the GPG key under /etc/apt/keyrings/<Name>.gpg and writes
// /etc/apt/sources.list.d/<Name>.list referring to it via signed-by, before
// the main apt-get update so the repository is visible during install.
type AptSource struct {
	Name       string   `toml:"name"`
	Suite      string   `toml:"suite"`
	Components []string `toml:"components"`
	URL        string   `toml:"url"`
	KeyURL     string   `toml:"key_url"`
	Arch       *string  `toml:"arch,omitempty"`
}

// DnfSpec models [dnf], the packages of an image whose Family is FamilyDnf.
type DnfSpec struct {
	Packages []string `toml:"packages,omitempty"`
	// Proxy is dnf's one proxy setting, for http and https alike.
	Proxy *string `toml:"proxy,omitempty"`
	// RepoPackages are packages that add a repository (e.g. spal-release),
	// installed before Packages.
	RepoPackages []string  `toml:"repo_packages,omitempty"`
	Repos        []DnfRepo `toml:"repos,omitempty"`
}

// DnfRepo declares one third-party dnf repository. Its packages are always
// checked against the key at KeyURL, so a repository without one is refused.
type DnfRepo struct {
	Name   string `toml:"name"`
	URL    string `toml:"url"`
	KeyURL string `toml:"key_url"`
}

// LocaleSpec models [locale].
type LocaleSpec struct {
	Timezone *string `toml:"timezone,omitempty"`
	Lang     *string `toml:"lang,omitempty"`
}

// CertificatesSpec gates TLS certificate auto-bake from ~/.cocoon/certs/.
// See `[certificates]` in site/en/configuration.yaml.
type CertificatesSpec struct {
	// Pointer distinguishes "field omitted" (default false) from explicit
	// `enable = false`.
	Enable *bool `toml:"enable,omitempty"`
}

// EnableOrDefault is safe on a nil receiver and defaults to false.
func (c *CertificatesSpec) EnableOrDefault() bool {
	if c == nil || c.Enable == nil {
		return false
	}
	return *c.Enable
}

// DockerfileSpec models [dockerfile].
type DockerfileSpec struct {
	PreUserSetup *string `toml:"pre_user_setup,omitempty"`
	PostPlugins  *string `toml:"post_plugins,omitempty"`
}

// Mount models one [[mounts]] entry.
type Mount struct {
	Source   string `toml:"source"`
	Target   string `toml:"target"`
	Readonly bool   `toml:"readonly"`
}

// HomeFilesSpec declares single files under $HOME to persist across container
// rebuilds. Each path keeps RelPathProblem's rule (segments of [A-Za-z0-9._+-])
// because it flows verbatim into the generated initializeCommand shell snippet
// (run under /bin/sh), so anything shell-special — $, backticks, ; & | < > * ? !,
// quotes, backslashes, whitespace — would let a repo-provided config file
// inject commands into the host shell. `cocoon gen` and the generated
// devcontainer.json's initializeCommand both touch missing host files
// (0o600, idempotent), because `docker compose up` stops on a missing bind
// source. Use [volumes] for directories and
// [[mounts]] for arbitrary host paths; [home_files] is for single files
// in $HOME that must outlive the container's writable layer.
type HomeFilesSpec struct {
	Files []string `toml:"files"`
}

// SidecarMount models one [[services.<name>.mounts]] entry.
type SidecarMount struct {
	Source   string `toml:"source"`
	Target   string `toml:"target"`
	Readonly bool   `toml:"readonly"`
}

// SidecarRestart enumerates the allowed values for SidecarService.Restart.
type SidecarRestart string

// Sidecar restart policy values (compose v3 subset).
const (
	RestartNo            SidecarRestart = "no"
	RestartAlways        SidecarRestart = "always"
	RestartOnFailure     SidecarRestart = "on-failure"
	RestartUnlessStopped SidecarRestart = "unless-stopped"
)

// HealthcheckSpec models [services.<name>.healthcheck]. Extra keys are
// preserved verbatim.
type HealthcheckSpec map[string]any

// SidecarService models one [services.<name>] table.
type SidecarService struct {
	Image       string            `toml:"image"`
	Ports       []any             `toml:"ports,omitempty"`
	Env         map[string]string `toml:"env,omitempty"`
	Volumes     map[string]string `toml:"volumes,omitempty"`
	Mounts      []SidecarMount    `toml:"mounts,omitempty"`
	Command     any               `toml:"command,omitempty"`
	DependsOn   []string          `toml:"depends_on,omitempty"`
	Healthcheck HealthcheckSpec   `toml:"healthcheck,omitempty"`
	Restart     *SidecarRestart   `toml:"restart,omitempty"`

	// Privileged runs the sidecar in Compose `privileged:` mode. Needed by
	// images that inject host devices or kernel features — e.g. an Android
	// emulator (redroid) that requires /dev/binder.
	Privileged bool `toml:"privileged,omitempty"`
	// Capabilities adds / drops Linux capabilities (Compose `cap_add:` /
	// `cap_drop:`). Same shape as [container.capabilities].
	Capabilities *CapabilitiesSpec `toml:"capabilities,omitempty"`
	// SecurityOpt sets Compose `security_opt:` entries. Same shape as
	// [container.security_opt].
	SecurityOpt *SecurityOptSpec `toml:"security_opt,omitempty"`
	// Devices maps host devices into the sidecar as Compose `devices:` entries
	// (`HOST:CONTAINER[:rwm]`). Same shape as [container].devices.
	Devices []string `toml:"devices,omitempty"`
}

// Devcontainer is a passthrough map merged into devcontainer.json verbatim.
// Validate refuses it with [workspace] devcontainer = false, which writes no
// devcontainer.json, and refuses a few keys; WarnKeys warns about others.
type Devcontainer map[string]any

// CodeWorkspaceSpec models the optional [code_workspace] section consumed by
// `cocoon gen workspace`. Output is a <name>.code-workspace file written at
// the project root (not under .devcontainer/), since VS Code's convention is
// to keep workspace files alongside the project they describe.
//
//   - Name: output file basename (without the .code-workspace extension).
//     Empty falls back to filepath.Base(projectDir).
//   - Folders: inline-table array of {path, name}. name is optional and
//     defaults to the basename of the resolved path. path supports "~"
//     home expansion and is relativized against the directory the
//     .code-workspace file is written to (the project root by
//     default, or `cocoon gen workspace --output <dir>` when set).
//   - Settings: VS Code workspace "settings" object, passed through verbatim
//     as JSON. Empty map is elided from the output.
//   - Extensions.Recommendations: VS Code recommended extension IDs, emitted
//     as `"extensions": { "recommendations": [...] }`. Empty list is elided.
type CodeWorkspaceSpec struct {
	Name       string                `toml:"name,omitempty"`
	Folders    []CodeWorkspaceFolder `toml:"folders,omitempty"`
	Settings   map[string]any        `toml:"settings,omitempty"`
	Extensions *CodeWorkspaceExtSpec `toml:"extensions,omitempty"`
}

// CodeWorkspaceFolder models one [[code_workspace.folders]] inline-table
// entry. Path is required; Name is optional and defaults to the basename of
// the resolved path at generation time.
type CodeWorkspaceFolder struct {
	Path string `toml:"path"`
	Name string `toml:"name,omitempty"`
}

// CodeWorkspaceExtSpec models [code_workspace.extensions]. Only the
// `recommendations` array is supported today; other VS Code extension keys
// (e.g. `unwantedRecommendations`) can be added later if requested.
type CodeWorkspaceExtSpec struct {
	Recommendations []string `toml:"recommendations,omitempty"`
}
