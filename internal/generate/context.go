package generate

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// ErrInvalidLocale is returned (wrapped) by LocaleSedScript when a locale
// name from the config file contains characters that cannot safely be
// embedded into the generated /etc/locale.gen sed script. Callers can
// identify it with errors.Is.
var ErrInvalidLocale = errors.New("invalid locale name")

// WorkspaceContext is a normalized read-only view over the config file that
// generator subpackages consume.
type WorkspaceContext struct {
	WS *config.Workspace
	// PluginsFS lets generators read install scripts directly so the catalog
	// can be embedded, on-disk, or LayeredFS-merged transparently.
	PluginsFS fs.FS
	// ProjectDir holds the project root (config.ProjectRoot of the config file).
	// envfile derives COMPOSE_PROJECT_NAME from its name as docker compose
	// does, and fails when nothing of the name fits a project name.
	ProjectDir string
	// ConfigPath is the config file the context was loaded from; it names the
	// file in errors about its entries. May be empty for older callers.
	ConfigPath string
	// BuildContextDir is the docker build context: the directory the generated
	// .devcontainer/ lands in (gen --output, else ProjectDir), which the
	// Dockerfile's COPY lines read from. Empty skips checks that read it.
	BuildContextDir string
	// Plugins is iterated in WS.Plugins.Enable order so generators emit
	// deterministic output.
	Plugins map[string]*plugin.Plugin
	// Lock is the parsed cocoon.lock, or nil when no lock file is present.
	// EffectivePluginVersions overlays it so a locked plugin bakes its
	// resolved version + checksums into the Dockerfile.
	Lock *lockfile.Lock
	// SharedImageRef is [container].shared_image with the tag cocoon gave it
	// (compose.SharedImageRef). Empty without shared_image.
	SharedImageRef string
	// Warnings collects non-fatal diagnostics (e.g. a volume listed twice) as
	// structured codes for the CLI boundary to localize. Nil drops them.
	Warnings *warn.Sink
}

// EnabledPlugins returns the enable list, never nil.
func (c *WorkspaceContext) EnabledPlugins() []string {
	if c.WS == nil || c.WS.Plugins.Enable == nil {
		return []string{}
	}
	return c.WS.Plugins.Enable
}

// ServiceName defaults to "dev" when unset.
func (c *WorkspaceContext) ServiceName() string {
	if c.WS == nil || c.WS.Container.ServiceName == "" {
		return "dev"
	}
	return c.WS.Container.ServiceName
}

// Username defaults to "developer" when unset.
func (c *WorkspaceContext) Username() string {
	if c.WS == nil || c.WS.Container.Username == "" {
		return "developer"
	}
	return c.WS.Container.Username
}

// ExpandUsername replaces the `${USERNAME}` placeholder of a container path
// with Username(), so the generated files carry the literal user name and a
// shell USERNAME cannot override it through compose interpolation.
func (c *WorkspaceContext) ExpandUsername(p string) string {
	return config.ExpandUsername(p, c.Username())
}

// ContainerPath expands ${USERNAME} and cleans a container path the way
// Docker Compose compares mount targets (trailing /, /./ and .. segments), so
// two spellings of one place compare equal.
func (c *WorkspaceContext) ContainerPath(p string) string {
	return path.Clean(c.ExpandUsername(p))
}

// ComposeForwardPorts returns nil when [ports] is absent or empty.
func (c *WorkspaceContext) ComposeForwardPorts() []config.ComposePort {
	if c.WS == nil || c.WS.Ports == nil {
		return nil
	}
	return config.ComposePortEntries(c.WS.Ports.Forward)
}

// DevcontainerForwardPorts returns nil when [ports] is absent so the
// generator can omit the key entirely rather than baking in a default the
// user never asked for. Entries that cannot reduce to a single TCP integer
// (ranges, mode=host, protocol=udp) are skipped with one warning per skip
// to c.Warnings.
func (c *WorkspaceContext) DevcontainerForwardPorts() []int {
	if c.WS == nil || c.WS.Ports == nil {
		return nil
	}
	return config.DevcontainerPortEntries(c.WS.Ports.Forward, c.Warnings)
}

// ErrNoSharedImageRef is returned for a context that has
// [container].shared_image but no SharedImageRef.
var ErrNoSharedImageRef = errors.New("shared_image is set but its tag was not computed")

// SharedImage returns SharedImageRef, "" when [container].shared_image is not
// set, or ErrNoSharedImageRef.
func (c *WorkspaceContext) SharedImage() (string, error) {
	if !c.SharedImageEnabled() {
		return "", nil
	}
	if c.SharedImageRef == "" {
		return "", ErrNoSharedImageRef
	}
	return c.SharedImageRef, nil
}

// SharedImageEnabled reports whether [container].shared_image is set.
func (c *WorkspaceContext) SharedImageEnabled() bool {
	return c.WS != nil && c.WS.Container.SharedImageName() != ""
}

// Resources returns nil when [container.resources] is absent.
func (c *WorkspaceContext) Resources() *config.Resources {
	if c.WS == nil {
		return nil
	}
	return c.WS.Container.Resources
}

// LoginShell defaults to "bash" when [container.shell].default is unset.
func (c *WorkspaceContext) LoginShell() string {
	if c.WS == nil || c.WS.Container.Shell == nil || c.WS.Container.Shell.Default == nil {
		return "bash"
	}
	if v := *c.WS.Container.Shell.Default; v != "" {
		return v
	}
	return "bash"
}

// LoginShellPath returns the absolute binary path used by `useradd -s`.
func (c *WorkspaceContext) LoginShellPath() string {
	switch c.LoginShell() {
	case "zsh":
		return "/usr/bin/zsh"
	default:
		return "/bin/bash"
	}
}

// Image returns the row of the base image, or the zero Image for one cocoon
// does not support (LoadWorkspace refuses those).
func (c *WorkspaceContext) Image() config.Image {
	if c == nil || c.WS == nil {
		return config.Image{} //nolint:exhaustruct_v5 // zero value signals "not supported"
	}
	image, _ := config.FindImage(c.WS.Container.Image)
	return image
}

// LoginShellPackages returns the packages the chosen login shell needs, and
// those of them the image's repositories lack, which are not installed.
func (c *WorkspaceContext) LoginShellPackages() (install, missing []string) {
	pkgs := []string{"bash-completion"}
	if c.LoginShell() == "zsh" {
		pkgs = []string{"zsh", "zsh-autosuggestions"}
	}
	image := c.Image()
	for _, pkg := range pkgs {
		if image.Lacks(pkg) {
			missing = append(missing, pkg)
		} else {
			install = append(install, pkg)
		}
	}
	return install, missing
}

// RCFilePath returns the login shell's rc-file path relative to $HOME (no
// leading "~").
func (c *WorkspaceContext) RCFilePath() string {
	return RCFileFor(c.LoginShell())
}

// RCFileFor returns the rc-file path of shell relative to $HOME; a shell other
// than zsh gets bash's. Every shell's rc sits directly in $HOME: a plugin or
// [volumes] volume would hide a rebuilt rc behind its first copy.
func RCFileFor(shell string) string {
	switch shell {
	case "zsh":
		return ".zshrc"
	default:
		return ".bashrc"
	}
}

// RCFileAbs returns the rc-file path as a $HOME-rooted absolute string.
func (c *WorkspaceContext) RCFileAbs() string {
	return "$HOME/" + c.RCFilePath()
}

// ShellAliases never returns nil.
func (c *WorkspaceContext) ShellAliases() map[string]string {
	if c.WS == nil || c.WS.Container.Shell == nil {
		return map[string]string{}
	}
	return c.WS.Container.Shell.Aliases
}

// ShellEnv never returns nil.
func (c *WorkspaceContext) ShellEnv() map[string]string {
	if c.WS == nil || c.WS.Container.Shell == nil {
		return map[string]string{}
	}
	return c.WS.Container.Shell.Env
}

// ExtraHosts never returns nil.
func (c *WorkspaceContext) ExtraHosts() map[string]string {
	if c.WS == nil || c.WS.Container.Hosts == nil {
		return map[string]string{}
	}
	return c.WS.Container.Hosts
}

// DNSServers never returns nil.
func (c *WorkspaceContext) DNSServers() []string {
	if c.WS == nil || c.WS.Container.DNS == nil || c.WS.Container.DNS.Servers == nil {
		return []string{}
	}
	return c.WS.Container.DNS.Servers
}

// DNSSearch never returns nil.
func (c *WorkspaceContext) DNSSearch() []string {
	if c.WS == nil || c.WS.Container.DNS == nil || c.WS.Container.DNS.Search == nil {
		return []string{}
	}
	return c.WS.Container.DNS.Search
}

// Sysctls never returns nil.
func (c *WorkspaceContext) Sysctls() map[string]any {
	if c.WS == nil || c.WS.Container.Sysctls == nil {
		return map[string]any{}
	}
	return c.WS.Container.Sysctls
}

// CapAdd never returns nil.
func (c *WorkspaceContext) CapAdd() []string {
	if c.WS == nil || c.WS.Container.Capabilities == nil || c.WS.Container.Capabilities.Add == nil {
		return []string{}
	}
	return c.WS.Container.Capabilities.Add
}

// CapDrop never returns nil.
func (c *WorkspaceContext) CapDrop() []string {
	if c.WS == nil || c.WS.Container.Capabilities == nil || c.WS.Container.Capabilities.Drop == nil {
		return []string{}
	}
	return c.WS.Container.Capabilities.Drop
}

// SkelEntries never returns nil.
func (c *WorkspaceContext) SkelEntries() []config.SkelEntry {
	if c.WS == nil || c.WS.Container.Skel == nil {
		return []config.SkelEntry{}
	}
	return c.WS.Container.Skel
}

// SecurityOptions emits Compose `security_opt:` entries in a fixed order
// (seccomp, apparmor, no-new-privileges) so generated YAML is deterministic.
// Returns nil when the section is absent or empty.
func (c *WorkspaceContext) SecurityOptions() []string {
	if c.WS == nil {
		return nil
	}
	return c.WS.Container.SecurityOpt.ComposeArgs()
}

// GroupAdd returns the group names and GIDs of [container].group_add for
// Compose `group_add:`, without the "device:<path>" entries (GroupAddDevices).
// Never returns nil.
func (c *WorkspaceContext) GroupAdd() []string {
	out := []string{}
	if c.WS == nil {
		return out
	}
	for _, g := range c.WS.Container.GroupAdd {
		if _, isDevice := config.GroupAddDevicePath(g); !isDevice {
			out = append(out, g)
		}
	}
	return out
}

// GroupAddDevices returns the container paths of the "device:<path>" entries of
// [container].group_add. Never returns nil.
func (c *WorkspaceContext) GroupAddDevices() []string {
	out := []string{}
	if c.WS == nil {
		return out
	}
	for _, g := range c.WS.Container.GroupAdd {
		if p, isDevice := config.GroupAddDevicePath(g); isDevice {
			out = append(out, p)
		}
	}
	return out
}

// Devices never returns nil.
func (c *WorkspaceContext) Devices() []string {
	if c.WS == nil || c.WS.Container.Devices == nil {
		return []string{}
	}
	return c.WS.Container.Devices
}

// IPC returns the configured IPC namespace mode or "" when unset.
func (c *WorkspaceContext) IPC() string {
	if c.WS == nil || c.WS.Container.IPC == nil {
		return ""
	}
	return *c.WS.Container.IPC
}

// Gpus returns the configured GPU request or "" when unset.
func (c *WorkspaceContext) Gpus() string {
	if c.WS == nil || c.WS.Container.Gpus == nil {
		return ""
	}
	return *c.WS.Container.Gpus
}

// LocaleLang returns locale.lang or "" if unset.
func (c *WorkspaceContext) LocaleLang() string {
	if c.WS == nil || c.WS.Locale == nil || c.WS.Locale.Lang == nil {
		return ""
	}
	return *c.WS.Locale.Lang
}

// LocaleTimezone returns locale.timezone or "" if unset.
func (c *WorkspaceContext) LocaleTimezone() string {
	if c.WS == nil || c.WS.Locale == nil || c.WS.Locale.Timezone == nil {
		return ""
	}
	return *c.WS.Locale.Timezone
}

// ResolveLocale returns (gen_list, lang, language) used by the Dockerfile
// generator.
func (c *WorkspaceContext) ResolveLocale() (genList, lang, language string) {
	l := c.LocaleLang()
	if l == "" {
		return "en_US.UTF-8", "en_US.UTF-8", "en_US:en"
	}
	base := l
	if i := strings.Index(l, "."); i >= 0 {
		base = l[:i]
	}
	language = base + ":en"
	if l == "en_US.UTF-8" {
		genList = "en_US.UTF-8"
	} else {
		genList = "en_US.UTF-8 " + l
	}
	return genList, l, language
}

// LocaleSedScript returns the `sed -E` expression arguments that
// uncomment each locale produced by ResolveLocale in /etc/locale.gen.
// Output is shell-ready, e.g.
//
//	-e 's|^# *(en_US\.UTF-8 UTF-8)$|\1|' -e 's|^# *(ja_JP\.UTF-8 UTF-8)$|\1|'
//
// The pattern anchors on a leading `#` so already-uncommented lines pass
// through untouched, and the `.` in each locale is escaped before being
// embedded in the regex. Locale names containing shell or sed
// metacharacters, whitespace, or non-ASCII bytes are rejected with an
// error wrapping ErrInvalidLocale; callers can identify it via
// errors.Is.
func (c *WorkspaceContext) LocaleSedScript() (string, error) {
	genList, _, _ := c.ResolveLocale()
	locales := strings.Fields(genList)
	args := make([]string, 0, len(locales))
	for _, loc := range locales {
		if err := validateLocaleName(loc); err != nil {
			return "", err
		}
		escaped := strings.ReplaceAll(loc, ".", `\.`)
		args = append(args, fmt.Sprintf(`-e 's|^# *(%s UTF-8)$|\1|'`, escaped))
	}
	return strings.Join(args, " "), nil
}

// LocaleLanguages returns the languages ("en", "ja") of the locales
// ResolveLocale lists, each once. A locale name is checked as in
// LocaleSedScript.
func (c *WorkspaceContext) LocaleLanguages() ([]string, error) {
	genList, _, _ := c.ResolveLocale()
	var out []string
	for _, loc := range strings.Fields(genList) {
		if err := validateLocaleName(loc); err != nil {
			return nil, err
		}
		language, _, ok := strings.Cut(loc, "_")
		if ok && !slices.Contains(out, language) {
			out = append(out, language)
		}
	}
	return out, nil
}

// validateLocaleName accepts the conservative POSIX-style locale name
// charset [A-Za-z0-9_.@-] and rejects everything else (shell
// metacharacters, whitespace, quote marks, non-ASCII bytes). Returning
// an ErrInvalidLocale-wrapped error keeps the generated sed script free
// of injection vectors. config.LocaleSpec.validate already enforces a
// stricter regex for config-file input; this check is the
// defence-in-depth gate at the generator boundary for callers that
// construct WorkspaceContext directly.
func validateLocaleName(name string) error {
	if name == "" {
		return fmt.Errorf("%w: %q", ErrInvalidLocale, name)
	}
	for i := 0; i < len(name); i++ {
		b := name[i]
		switch {
		case b >= 'A' && b <= 'Z':
		case b >= 'a' && b <= 'z':
		case b >= '0' && b <= '9':
		case b == '_' || b == '.' || b == '-' || b == '@':
		default:
			return fmt.Errorf("%w: %q", ErrInvalidLocale, name)
		}
	}
	return nil
}

// UserEnv never returns nil.
func (c *WorkspaceContext) UserEnv() map[string]string {
	if c.WS == nil || c.WS.Env == nil {
		return map[string]string{}
	}
	return c.WS.Env
}

// BuildEnvironment emits CONTAINER_SERVICE_NAME first (the literal service
// name, never ${…}: compose lets a shell variable win over .env, and every
// cocoon container exports this one), then the [env] entries in sorted key
// order, then TZ from [locale].timezone when set. Config validation refuses TZ
// in [env], so TZ never appears twice.
func (c *WorkspaceContext) BuildEnvironment() []string {
	out := []string{"CONTAINER_SERVICE_NAME=" + c.ServiceName()}
	if devices := c.GroupAddDevices(); len(devices) > 0 {
		// Here, not a Dockerfile ENV: that one sits before the plugin installs,
		// so adding a device would rebuild them all.
		out = append(out, "COCOON_GROUP_DEVICES="+strings.Join(devices, ":"))
	}
	envMap := c.UserEnv()
	for _, k := range c.envOrder() {
		out = append(out, k+"="+envMap[k])
	}
	if tz := c.LocaleTimezone(); tz != "" {
		out = append(out, "TZ="+tz)
	}
	return out
}

// pelletier/go-toml decodes tables into Go maps which lose insertion order,
// so sorting alphabetically is the stable choice that yields deterministic
// output.
func (c *WorkspaceContext) envOrder() []string {
	m := c.UserEnv()
	keys := slices.Sorted(maps.Keys(m))
	return keys
}

// Mounts never returns nil.
func (c *WorkspaceContext) Mounts() []config.Mount {
	if c.WS == nil || c.WS.Mounts == nil {
		return []config.Mount{}
	}
	return c.WS.Mounts
}

// HasHomeFiles gates the host-side touch + initializeCommand emission.
func (c *WorkspaceContext) HasHomeFiles() bool {
	return c.WS != nil && c.WS.HomeFiles != nil && len(c.WS.HomeFiles.Files) > 0
}

// HomeFilesEntries never returns nil.
func (c *WorkspaceContext) HomeFilesEntries() []string {
	if !c.HasHomeFiles() {
		return []string{}
	}
	return c.WS.HomeFiles.Files
}

// HomeFileMounts keeps Source paths as Compose interpolation
// (${HOME:?…}/<rel>) so the generated docker-compose.yml works when
// `cocoon gen` ran in one environment (e.g. inside a container) and
// `docker compose up` runs in another (the Docker host).
func (c *WorkspaceContext) HomeFileMounts() []config.Mount {
	if !c.HasHomeFiles() {
		return nil
	}
	out := make([]config.Mount, 0, len(c.WS.HomeFiles.Files))
	for _, rel := range c.WS.HomeFiles.Files {
		out = append(out, config.Mount{
			Source:   HomeFilesHostPathPrefix + "/" + rel,
			Target:   "/home/${USERNAME}/" + rel,
			Readonly: false,
		})
	}
	return out
}

// CustomVolumes never returns nil.
func (c *WorkspaceContext) CustomVolumes() map[string]string {
	if c.WS == nil || c.WS.Volumes == nil {
		return map[string]string{}
	}
	return c.WS.Volumes
}

// AptExtraPackages never returns nil.
func (c *WorkspaceContext) AptExtraPackages() []string {
	if c.WS == nil || c.WS.Apt == nil || c.WS.Apt.Packages == nil {
		return []string{}
	}
	return c.WS.Apt.Packages
}

// AptMirrorURL returns "" when unset.
func (c *WorkspaceContext) AptMirrorURL() string {
	if c.WS == nil || c.WS.Apt == nil || c.WS.Apt.Mirror == nil {
		return ""
	}
	return c.WS.Apt.Mirror.URL
}

// AptProxy returns nil when unset.
func (c *WorkspaceContext) AptProxy() *config.AptProxy {
	if c.WS == nil || c.WS.Apt == nil {
		return nil
	}
	return c.WS.Apt.Proxy
}

// AptSources never returns nil.
func (c *WorkspaceContext) AptSources() []config.AptSource {
	if c.WS == nil || c.WS.Apt == nil || c.WS.Apt.Sources == nil {
		return []config.AptSource{}
	}
	return c.WS.Apt.Sources
}

// Dnf returns [dnf], the zero value when it is absent.
func (c *WorkspaceContext) Dnf() config.DnfSpec {
	if c.WS == nil || c.WS.Dnf == nil {
		return config.DnfSpec{} //nolint:exhaustruct_v5 // zero value signals "absent"
	}
	return *c.WS.Dnf
}

// CertificatesEnabled gates all cert-related generator output.
func (c *WorkspaceContext) CertificatesEnabled() bool {
	if c == nil || c.WS == nil {
		return false
	}
	return c.WS.Certificates.EnableOrDefault()
}

// SudoMode returns the [container.sudo] mode, defaulting to "nopasswd".
func (c *WorkspaceContext) SudoMode() string {
	if c == nil || c.WS == nil {
		return config.SudoModeNoPasswd
	}
	return c.WS.Container.Sudo.SudoModeOrDefault()
}

// PasswordSudoEnabled gates all password-sudo generator output (the
// compose secret, the sudoers-tightening RUN, SUDO_MODE in .env, the
// initializeCommand check, the .gitignore artifact, the gen warning).
func (c *WorkspaceContext) PasswordSudoEnabled() bool {
	return c.SudoMode() == config.SudoModePassword
}

// DockerfilePreUserSetup returns "" when unset.
func (c *WorkspaceContext) DockerfilePreUserSetup() string {
	if c.WS == nil || c.WS.Dockerfile == nil || c.WS.Dockerfile.PreUserSetup == nil {
		return ""
	}
	return *c.WS.Dockerfile.PreUserSetup
}

// DockerfilePostPlugins returns "" when unset.
func (c *WorkspaceContext) DockerfilePostPlugins() string {
	if c.WS == nil || c.WS.Dockerfile == nil || c.WS.Dockerfile.PostPlugins == nil {
		return ""
	}
	return *c.WS.Dockerfile.PostPlugins
}

// PluginVersionOverrides never returns nil (a Workspace built without
// config.LoadWorkspace can leave Plugins.Versions nil, so guard it here too).
func (c *WorkspaceContext) PluginVersionOverrides() map[string]config.PluginVersionOverride {
	if c.WS == nil || c.WS.Plugins.Versions == nil {
		return map[string]config.PluginVersionOverride{}
	}
	return c.WS.Plugins.Versions
}

// EffectivePluginVersions returns the version overrides that drive the
// generated Dockerfile's PIN / CHECKSUM_* env, with any cocoon.lock entry
// overlaid on the workspace constraint: a locked plugin contributes its
// resolved version and per-arch checksums, so even a "latest" constraint
// bakes a concrete, verified version. A checksum in [plugins.options] wins over
// the locked one. Callers must first check the lock with
// LockDrift: the overlay trusts every entry. Without a lock this equals
// PluginVersionOverrides. Never returns nil.
func (c *WorkspaceContext) EffectivePluginVersions() map[string]config.PluginVersionOverride {
	base := c.PluginVersionOverrides()
	if c.Lock == nil {
		return base
	}
	out := make(map[string]config.PluginVersionOverride, len(base)+len(c.Lock.Plugins))
	for id, ov := range base {
		out[id] = ov
	}
	for _, lp := range c.Lock.Plugins {
		ov := out[lp.ID]
		ov.Pin = lp.Version
		// A [plugins.options] checksum wins over the locked one. On a plugin
		// that shares its checksum it covers both architectures, so the locked
		// one of the other must not be laid beside it.
		p := c.Plugins[lp.ID]
		manual := ov.ChecksumAmd64 != nil || ov.ChecksumArm64 != nil
		if !manual || p == nil || !p.Version.SharesChecksum() {
			if v := lp.ChecksumAMD64; v != "" && ov.ChecksumAmd64 == nil {
				ov.ChecksumAmd64 = &v
			}
			if v := lp.ChecksumARM64; v != "" && ov.ChecksumArm64 == nil {
				ov.ChecksumArm64 = &v
			}
		}
		// Extra is overlaid unconditionally: LockDrift has already matched it
		// against the workspace's [plugins.options] knobs.
		ov.Extra = lp.Extra
		out[lp.ID] = ov
	}
	return out
}

// UnlockedLatestPlugins returns the enabled version_capable plugins that have
// no pinned version and no cocoon.lock entry, so the build will resolve them
// non-reproducibly: lockable ones `cocoon lock` can record, and sourceless ones
// with no [version.source.latest], which it skips (see LockSpecs) until a
// version is pinned. `cocoon gen` warns on these; `cocoon gen --locked` treats
// them as an error. Exact pins are never reported. Each list is in enable order.
func (c *WorkspaceContext) UnlockedLatestPlugins() (lockable, sourceless []string) {
	if c.WS == nil {
		return nil, nil
	}
	for _, id := range c.EnabledPlugins() {
		p, ok := c.Plugins[id]
		if !ok || !p.Version.VersionCapable {
			continue
		}
		ov := c.WS.Plugins.Versions[id]
		if ov.Spec != "" {
			continue // exact pin
		}
		if c.Lock != nil {
			if e, found := c.Lock.Find(id); found && e.Version != "" {
				continue // locked
			}
		}
		if p.Version.Source.ResolvesLatest() {
			lockable = append(lockable, id)
		} else {
			sourceless = append(sourceless, id)
		}
	}
	return lockable, sourceless
}

// PluginMethods returns the user's [plugins.methods] map. Never nil
// (returns an empty map when the workspace has no [plugins.methods]
// table). Keys are plugin ids; values name a method declared in that
// plugin's [install.methods] section. Absent entries fall back to the
// plugin's default_method.
func (c *WorkspaceContext) PluginMethods() map[string]string {
	if c.WS == nil || c.WS.Plugins.Methods == nil {
		return map[string]string{}
	}
	return c.WS.Plugins.Methods
}

// Sidecars never returns nil. Consumers that need deterministic ordering
// should iterate via SidecarNames().
func (c *WorkspaceContext) Sidecars() map[string]config.SidecarService {
	if c.WS == nil || c.WS.Services == nil {
		return map[string]config.SidecarService{}
	}
	return c.WS.Services
}

// SidecarNames returns sidecar service names in alphabetical order.
func (c *WorkspaceContext) SidecarNames() []string {
	m := c.Sidecars()
	keys := slices.Sorted(maps.Keys(m))
	return keys
}

// DevcontainerOverrides returns a shallow copy of the [devcontainer] table.
func (c *WorkspaceContext) DevcontainerOverrides() map[string]any {
	if c.WS == nil || len(c.WS.Devcontainer) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(c.WS.Devcontainer))
	for k, v := range c.WS.Devcontainer {
		out[k] = v
	}
	return out
}
