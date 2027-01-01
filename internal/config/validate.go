package config

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// ServiceNamePattern is the shape of `[container] service_name`. Two characters
// at least: it becomes the compose container_name, which compose refuses at one.
const ServiceNamePattern = `^[a-z][a-z0-9_-]+$`

var (
	rxServiceName  = regexp.MustCompile(ServiceNamePattern)
	rxSidecarName  = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	rxUsername     = regexp.MustCompile(`^[a-z_][a-z0-9_-]*$`)
	rxPluginID     = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	rxPluginMethod = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	rxEnvKey       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	rxShellEnvKey  = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
	rxAliasKey     = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_-]*$`)
	// [container.env] values: $HOME / $USER are empty while the image
	// builds; ~ is never expanded by ENV; a PATH must keep $PATH.
	rxEnvRuntimeVar = regexp.MustCompile(`\$\{?(?:HOME|USER)\b`)
	rxEnvTilde      = regexp.MustCompile(`(?:^|:)~`)
	rxEnvPathRef    = regexp.MustCompile(`\$\{?PATH\b`)
	// The ${...} forms the Dockerfile ENV documents; anything else (an
	// unclosed brace, ${1}, ${X#y}) fails the build with "unsupported modifier".
	rxEnvBraceRef = regexp.MustCompile(`^\$\{[A-Za-z_][A-Za-z0-9_]*(?::[-+][^}]*)?\}`)
	// rxPathSegment: a segment of a relative path (RelPathProblem). The path
	// goes unquoted into the Dockerfile COPY line, the docker-compose volume
	// spec and the initializeCommand host shell, where $, wildcards, quotes,
	// whitespace, ~ and : change its meaning. Whitelist > blacklist.
	rxPathSegment  = regexp.MustCompile(`^[A-Za-z0-9._+-]+$`)
	rxLang         = regexp.MustCompile(`^[a-z]{2,3}_[A-Z]{2}\.UTF-8$`)
	rxAbsolutePath = regexp.MustCompile(`^/`)
	// rxContainerPathSegment: a container path goes unquoted into the
	// generated Dockerfile RUN and ENV lines and the docker-compose volume
	// spec, where a quote, backtick, `$`, `:`, `;`, whitespace or newline
	// changes its meaning. Whitelist > blacklist.
	rxContainerPathSegment = regexp.MustCompile(`^(?:\$\{USERNAME\}|[A-Za-z0-9._+-])+$`)
	// A [volumes] key goes bare in front of the compose short volume syntax,
	// where a leading . makes it a host path. The volume Docker creates is
	// <project>_<service>_<key>, so a leading _ or - is fine.
	rxVolumeKey = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]*$`)
	// A sidecar volume is named <sidecar>_<key>, so its key may start with a dot.
	rxSidecarVolumeKey = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	// rxHostname matches an RFC 1123-style hostname: dot-joined labels,
	// each label 1+ alnum chars (hyphen allowed inside but not at the
	// start/end). Underscores and consecutive dots (a..b) are rejected.
	rxHostnameLabel = `[a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?`
	rxHostname      = regexp.MustCompile(
		`^(?:` + rxHostnameLabel + `)(?:\.(?:` + rxHostnameLabel + `))*$`)
	rxSysctlKey  = regexp.MustCompile(`^[a-z][a-z0-9._-]*$`)
	rxCapability = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
	// rxGroupName matches a Linux group name (lowercase, optional trailing $
	// for the useradd convention); rxGID matches a bare numeric GID. A
	// group_add entry must satisfy one of the two.
	rxGroupName   = regexp.MustCompile(`^[a-z_][a-z0-9_-]*\$?$`)
	rxGID         = regexp.MustCompile(`^[0-9]+$`)
	rxDevicePerms = regexp.MustCompile(`^[rwm]+$`)
	// rxContainerName matches the syntactic shape of a Docker container
	// name or ID (Docker's restricted-name pattern). Used to reject a
	// malformed `ipc = "container:<name>"` target at validation time
	// rather than letting whitespace/newlines reach the generated Compose
	// file and fail at `docker compose` time.
	rxContainerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]+$`)
	rxAptName       = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	rxAptSuite      = regexp.MustCompile(`^[a-z][a-z0-9._-]*$`)
	rxAptComponent  = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	rxAptArch       = regexp.MustCompile(`^(amd64|arm64|i386|armhf|ppc64el|s390x)$`)
	// rxAptPackage is one apt-get install argument: a Debian Policy package
	// name, an optional :arch, then an optional =version or /release.
	rxAptPackage = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]+(:[a-z0-9-]+)?(=[0-9][A-Za-z0-9.+~:-]*|/[A-Za-z0-9.+_-]+)?$`)
	// rxDnfPackage is one dnf install argument: a package name with optional
	// version, release and architecture. No leading "-" (an option), "@" (a
	// group), "/" (a file or URL, which would skip the signature check) or glob.
	rxDnfPackage = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.+~^:-]*$`)
	// rxImageVersion bounds image_version to the Docker tag character set
	// minus the colon and the registry-path slash, both of which would let
	// a user smuggle a second `<image>:<tag>` segment past the FROM
	// template and break the generated Dockerfile. Per the Docker
	// reference spec a tag is alnum / underscore / period / hyphen with
	// the first character restricted to alnum or underscore (a leading
	// period or hyphen is forbidden because it collides with the digest
	// separator and POSIX option syntax respectively). The regex mirrors
	// that contract so tags like `_internal` or `2.7.14` are accepted and
	// `.hidden` / `-foo` / `library/node` / `node:24` are rejected.
	rxImageVersion = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
	// rxSharedImage is Docker's image name: an optional registry host (a port
	// only before a slash), then lowercase path parts. A tag or a digest does
	// not match. Compose would read a "$", which does not match either.
	rxSharedImage = regexp.MustCompile(`^([a-z0-9]+([.-]+[a-z0-9]+)*(:[0-9]+)?/)?` +
		`[a-z0-9]+(([._]|__|-+)[a-z0-9]+)*(/[a-z0-9]+(([._]|__|-+)[a-z0-9]+)*)*$`)
	// rxSha256 bounds a manual [plugins.options] checksum to exactly 64
	// lowercase hex characters (a raw sha256 digest), matching the form
	// cocoon.lock records and sha256sum -c expects.
	rxSha256 = regexp.MustCompile(`^[a-f0-9]{64}$`)
	// rxCodeWorkspaceName validates [code_workspace].name: a single portable
	// filename segment used verbatim as the output file basename
	// (<name>.code-workspace). Slash, backslash, colon, and whitespace are
	// rejected so the name cannot escape the project directory or break
	// filesystem semantics. "." and ".." pass the charset regex (both
	// consist of allowed chars) but would produce a broken output path, so
	// IsValidCodeWorkspaceName / CodeWorkspaceSpec.validate strip them with
	// an explicit per-string check.
	rxCodeWorkspaceName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// portMin and portMax bound ports forwarded into the dev container.
const (
	portMin = 1
	portMax = 65535
)

// IsValidPluginID lets scaffolders reject bad ids before files are written,
// mirroring the [plugins].enable regex.
func IsValidPluginID(id string) bool {
	return rxPluginID.MatchString(id)
}

// IsValidWorkspaceDir lets `cocoon init` reject bad [workspace].dir input
// before the toml is written, by the rule WorkspaceSpec.validate applies.
func IsValidWorkspaceDir(s string) bool {
	return RelPathProblem(s) == ""
}

// IsValidMountRoot reports whether s is an accepted [workspace].mount_root:
// empty (defaults to "."), ".", or a chain of one-or-more ".." segments
// ("..", "../..", "../../..", …). Absolute paths, named segments, and any
// mix of "."/".." are rejected so the generated bind mount stays a pure
// ancestor of the project directory. Shared by WorkspaceSpec.validate and
// the `cocoon init` --mount-root flag / prompt so all three reject the same
// inputs.
func IsValidMountRoot(s string) bool {
	if s == "" || s == "." {
		return true
	}
	for seg := range strings.SplitSeq(s, "/") {
		if seg != ".." {
			return false
		}
	}
	return true
}

// IsValidCodeWorkspaceName lets `cocoon gen workspace --name` reject bad
// input before the output path is computed. Mirrors
// CodeWorkspaceSpec.validate's two-step check (charset + "not `.` or `..`").
func IsValidCodeWorkspaceName(s string) bool {
	if !rxCodeWorkspaceName.MatchString(s) {
		return false
	}
	return s != "." && s != ".."
}

// Accumulator collects FieldError rows scoped under a base path. The zero
// value is usable; NewAccumulator is just a convenience constructor.
type Accumulator struct {
	base []string
	errs *[]FieldError
}

func NewAccumulator() *Accumulator {
	errs := make([]FieldError, 0)
	return &Accumulator{base: nil, errs: &errs}
}

// ensure lazily allocates the shared error slice so a zero-value
// Accumulator (one not built via NewAccumulator) does not nil-panic on
// first use. At allocates before handing the pointer to a child, so the
// parent and every child created via At share one slice.
func (a *Accumulator) ensure() {
	if a.errs == nil {
		errs := make([]FieldError, 0)
		a.errs = &errs
	}
}

// At returns a child Accumulator whose collected errors are prefixed with
// seg; the shared error slice is carried over so child writes are visible
// to the parent.
func (a *Accumulator) At(seg ...string) *Accumulator {
	a.ensure()
	out := make([]string, 0, len(a.base)+len(seg))
	out = append(out, a.base...)
	out = append(out, seg...)
	return &Accumulator{base: out, errs: a.errs}
}

// AddCode records a localizable validation failure: an i18n catalog key plus
// render-time args, located at base+seg. The message is rendered in the active
// language at the CLI boundary (config.ValidationError.Localize).
func (a *Accumulator) AddCode(code string, args []any, seg ...string) {
	a.ensure()
	*a.errs = append(*a.errs, FieldError{Loc: a.loc(seg), Code: code, Args: args})
}

// loc builds the absolute location path base+seg.
func (a *Accumulator) loc(seg []string) []string {
	loc := make([]string, 0, len(a.base)+len(seg))
	loc = append(loc, a.base...)
	loc = append(loc, seg...)
	return loc
}

// Errors returns the FieldError rows collected so far across this
// Accumulator and every child created via At.
func (a *Accumulator) Errors() []FieldError {
	if a.errs == nil {
		return nil
	}
	return *a.errs
}

// Validate runs every cross-field check on the workspace. On failure the
// returned error is a *ValidationError with Path = path.
func (w *Workspace) Validate(path string) error {
	a := NewAccumulator()
	w.runValidate(a)
	errs := a.Errors()
	if len(errs) == 0 {
		return nil
	}
	return &ValidationError{Path: path, Errors: errs}
}

// validateVolumes checks each [volumes] value: a container path below the
// home, as a named volume takes the image's files only while it is empty. A
// path error or an invalid username (already reported) skips the home check.
func (w *Workspace) validateVolumes(a *Accumulator) {
	user := w.Container.Username
	userOK := rxUsername.MatchString(user)
	for _, k := range slices.Sorted(maps.Keys(w.Volumes)) {
		v := w.Volumes[k]
		if code := ContainerPathProblem(v); code != "" {
			a.AddCode(code, []any{v}, k)
			continue
		}
		if userOK && !BelowHome(v, user) {
			a.AddCode("err_field_volume_outside_home", []any{v, user}, k)
		}
	}
}

// ExpandUsername replaces the ${USERNAME} placeholder of a container path with
// user. Other forms (`$USERNAME`, `${USERNAME:-x}`) are left as written.
func ExpandUsername(p, user string) string {
	return strings.ReplaceAll(p, "${USERNAME}", user)
}

// BelowHome reports whether container path p, with ${USERNAME} expanded to
// user and cleaned, is a dir below /home/<user> (not the home itself).
func BelowHome(p, user string) bool {
	return strings.HasPrefix(path.Clean(ExpandUsername(p, user)), "/home/"+user+"/")
}

// ContainerPathProblem returns the error code of the first rule a container
// path breaks, or "" when it keeps them all: absolute, one / between
// segments (a single trailing / is fine), each segment of
// rxContainerPathSegment, and no "." or ".." segment (the place it leads to
// is not the one it reads as).
// The code's message takes the path as its one argument.
func ContainerPathProblem(p string) string {
	if !strings.HasPrefix(p, "/") {
		return "err_field_container_path_absolute"
	}
	return [...]string{
		segOK:      "",
		segEmpty:   "err_field_container_path_empty_segment",
		segCharset: "err_field_container_path_charset",
		segDot:     "err_field_container_path_dot_segment",
	}[firstSegFault(strings.TrimSuffix(p[1:], "/"), rxContainerPathSegment)]
}

// RelPathProblem returns the error code of the first rule a relative path
// breaks, or "" when it keeps them all: not empty, no leading /, one /
// between segments (no trailing /), each segment of rxPathSegment, and no
// "." or ".." segment. The code's message takes the path as its one argument.
func RelPathProblem(p string) string {
	switch {
	case p == "":
		return "err_field_rel_path_empty"
	case strings.HasPrefix(p, "/"):
		return "err_field_rel_path_absolute"
	}
	return [...]string{
		segOK:      "",
		segEmpty:   "err_field_rel_path_empty_segment",
		segCharset: "err_field_rel_path_charset",
		segDot:     "err_field_rel_path_dot_segment",
	}[firstSegFault(p, rxPathSegment)]
}

type segFault int

const (
	segOK segFault = iota
	segEmpty
	segCharset
	segDot
)

// firstSegFault reports the first fault among the /-joined segments of rel,
// checked in the order empty, charset, then "." / "..".
func firstSegFault(rel string, rx *regexp.Regexp) segFault {
	for seg := range strings.SplitSeq(rel, "/") {
		switch {
		case seg == "":
			return segEmpty
		case !rx.MatchString(seg):
			return segCharset
		case seg == "." || seg == "..":
			return segDot
		}
	}
	return segOK
}

func checkContainerPath(a *Accumulator, p string, seg ...string) {
	if code := ContainerPathProblem(p); code != "" {
		a.AddCode(code, []any{p}, seg...)
	}
}

func checkRelPath(a *Accumulator, p string, seg ...string) {
	if code := RelPathProblem(p); code != "" {
		a.AddCode(code, []any{p}, seg...)
	}
}

func (w *Workspace) runValidate(a *Accumulator) {
	if w.Workspace != nil {
		w.Workspace.validate(a.At("workspace"))
	}
	w.Container.validate(a.At("container"))
	w.Plugins.validate(a.At("plugins"))
	w.validateImagePluginConflict(a.At("container"))
	w.validatePasswordSudoVsNoNewPrivileges(a.At("container", "sudo"))
	w.validateSharedImageVsCertificates(a.At("container"))
	w.validateDevcontainerDisabled(a.At("workspace"))
	// With devcontainer = false the whole table is refused already.
	if w.Workspace.DevContainerOrDefault() {
		w.Devcontainer.validate(a.At("devcontainer"))
	}
	if w.Container.IPC != nil {
		w.validateContainerIPC(a.At("container", "ipc"))
	}
	if w.Ports != nil {
		w.Ports.validate(a.At("ports"))
	}
	CheckContainerEnvKeys(a.At("env"), tableEnv, w.Env, rxEnvKey)
	w.validatePackageSections(a)
	if w.Locale != nil {
		w.Locale.validate(a.At("locale"))
	}
	if w.Certificates != nil {
		w.Certificates.validate(a.At("certificates"))
	}
	CheckMapKeys(a.At("volumes"), w.Volumes, rxVolumeKey)
	w.validateVolumes(a.At("volumes"))
	for i, m := range w.Mounts {
		m.validate(a.At("mounts", strconv.Itoa(i)))
	}
	if w.HomeFiles != nil {
		w.HomeFiles.validate(a.At("home_files"))
	}
	w.validateServices(a)
	if w.CodeWorkspace != nil {
		w.CodeWorkspace.validate(a.At("code_workspace"))
	}
	if w.Lockfile != nil {
		w.Lockfile.validate(a.At("lockfile"))
	}
}

const (
	maxReleaseAgeDays = 365
	lockFileSuffix    = ".lock"
)

// validate checks [lockfile].name is a single safe basename. An unset or empty
// name defaults to DefaultLockFileName (matching [workspace].dir's "empty =
// default" policy), so only a non-empty value is checked. The charset reuses
// rxCodeWorkspaceName (no slash, so the lock always lands beside the config
// file and cannot traverse out); "." / ".." are rejected explicitly; and the
// name must end in ".lock" in any letter case, so the lock never lands on the
// config file or another file cocoon keeps beside it (a .code-workspace,
// .cocoon, .devcontainer). Case is ignored because a file system that ignores
// case (the macOS default) makes "Cocoon.toml" the config file, and the answer
// must not depend on the host, so gen --check and lock agree everywhere.
//
// min_release_age_days has a maximum so that a typo is noticed.
func (l *LockFileSpec) validate(a *Accumulator) {
	if d := l.MinReleaseAgeDays; d != nil && (*d < 1 || *d > maxReleaseAgeDays) {
		a.AddCode("err_field_lockfile_min_age_range", []any{maxReleaseAgeDays, *d}, "min_release_age_days")
	}
	if l.Name == nil || *l.Name == "" {
		return
	}
	name := *l.Name
	switch {
	case !rxCodeWorkspaceName.MatchString(name):
		a.AddCode("err_field_lockfile_name_charset", nil, "name")
	case name == "." || name == "..":
		a.AddCode("err_field_name_dot_dotdot", nil, "name")
	case !strings.HasSuffix(strings.ToLower(name), lockFileSuffix):
		a.AddCode("err_field_lockfile_name_suffix", nil, "name")
	}
}

// validate checks [code_workspace] structurally. Path-level semantics — "~"
// expansion against $HOME, "~user" rejection, relativization against the
// project directory — are enforced by the generator in
// internal/generate/codeworkspace. The generator does NOT stat each path
// (cocoon is a pure generator and a path that does not exist yet on the
// current host is still a legal entry), so validation here only ensures the
// config file can be safely consumed.
func (c *CodeWorkspaceSpec) validate(a *Accumulator) {
	if c.Name != "" {
		switch {
		case !rxCodeWorkspaceName.MatchString(c.Name):
			a.AddCode("err_field_code_workspace_name_charset", nil, "name")
		case c.Name == "." || c.Name == "..":
			a.AddCode("err_field_name_dot_dotdot", nil, "name")
		}
	}
	for i, f := range c.Folders {
		idx := strconv.Itoa(i)
		if f.Path == "" {
			a.At("folders", idx).AddCode("err_field_path_empty", nil, "path")
		}
	}
}

func (w *WorkspaceSpec) validate(a *Accumulator) {
	if !IsValidMountRoot(w.MountRoot) {
		a.AddCode("err_field_mount_root_invalid", nil, "mount_root")
	}
	if w.Dir != "" {
		checkRelPath(a, w.Dir, "dir")
	}
	switch w.PluginScripts {
	case "", PluginScriptsFiles, PluginScriptsInline:
	default:
		a.AddCode("err_field_plugin_scripts_invalid",
			[]any{PluginScriptsFiles, PluginScriptsInline, w.PluginScripts}, "plugin_scripts")
	}
}

func (c *ContainerSpec) validate(a *Accumulator) {
	if !rxServiceName.MatchString(c.ServiceName) {
		a.AddCode("err_field_service_name_pattern", []any{rxServiceName.String()}, "service_name")
	}
	if !rxUsername.MatchString(c.Username) {
		a.AddCode("err_field_username_pattern", []any{rxUsername.String()}, "username")
	}
	validateImage(a, c.Image, c.ImageVersion)
	if c.SharedImage != nil && !rxSharedImage.MatchString(*c.SharedImage) {
		a.AddCode("err_field_shared_image_name", []any{*c.SharedImage}, "shared_image")
	}
	if c.Shell != nil {
		c.Shell.validate(a.At("shell"))
	}
	validateContainerEnv(a.At("env"), c.Env)
	validateExtraHosts(a.At("hosts"), c.Hosts)
	if c.DNS != nil {
		c.DNS.validate(a.At("dns"))
	}
	validateSysctls(a.At("sysctls"), c.Sysctls)
	if c.Capabilities != nil {
		c.Capabilities.validate(a.At("capabilities"))
	}
	if c.SecurityOpt != nil {
		c.SecurityOpt.validate(a.At("security_opt"))
	}
	if c.Sudo != nil {
		c.Sudo.validate(a.At("sudo"))
	}
	validateSkel(a.At("skel"), c.Skel)
	validateGroupAdd(a.At("group_add"), c.GroupAdd, c.Devices)
	validateDevices(a.At("devices"), c.Devices)
	if c.Gpus != nil {
		validateGpus(a.At("gpus"), *c.Gpus)
	}
	if c.Resources != nil {
		c.Resources.validate(a.At("resources"))
	}
}

// validateGroupAdd accepts a group name (rxGroupName) or a numeric GID. A
// name must resolve in the image's /etc/group at runtime; a numeric GID is
// passed straight through as a supplemental GID and needs no matching entry.
// Only the syntactic shape is checked here. A "device:<path>" entry must name a
// container path of devices or one below it; whether it is a node or a directory
// is known only in the running container, where docker-entrypoint.sh checks it.
func validateGroupAdd(a *Accumulator, groups, devices []string) {
	if HasDuplicates(groups) {
		a.AddCode("err_field_duplicate_entries", nil)
	}
	for i, g := range groups {
		idx := strconv.Itoa(i)
		switch {
		case g == "":
			a.AddCode("err_field_must_not_be_empty", nil, idx)
		case strings.HasPrefix(g, groupAddDevicePrefix):
			devPath := strings.TrimPrefix(g, groupAddDevicePrefix)
			if code := ContainerPathProblem(devPath); code != "" {
				a.AddCode(code, []any{devPath}, idx)
			} else if !mappedByDevices(path.Clean(devPath), devices) {
				a.AddCode("err_field_group_add_device_not_mapped", []any{devPath}, idx)
			}
		case !rxGroupName.MatchString(g) && !rxGID.MatchString(g):
			a.AddCode("err_field_group_add_name_or_gid", []any{rxGroupName.String()}, idx)
		}
	}
}

const groupAddDevicePrefix = "device:"

// GroupAddDevicePath returns the cleaned container path of a "device:<path>"
// group_add entry, or false for a group name or GID. The path keeps
// ContainerPathProblem's rules once the config passed validation.
func GroupAddDevicePath(entry string) (string, bool) {
	p, ok := strings.CutPrefix(entry, groupAddDevicePrefix)
	if !ok {
		return "", false
	}
	return path.Clean(p), true
}

// mappedByDevices reports whether p is the container path of a devices entry or
// below one: a mapped directory such as /dev/dri brings its nodes.
func mappedByDevices(p string, devices []string) bool {
	return slices.ContainsFunc(devices, func(d string) bool {
		parts := strings.Split(d, ":")
		if len(parts) < 2 {
			return false
		}
		target := path.Clean(parts[1])
		return p == target || strings.HasPrefix(p, target+"/")
	})
}

// validateDevices checks Compose `devices:` entries of the form
// HOST:CONTAINER[:rwm]. Both paths must be absolute; CDI device syntax is
// not supported.
func validateDevices(a *Accumulator, devices []string) {
	if HasDuplicates(devices) {
		a.AddCode("err_field_duplicate_entries", nil)
	}
	for i, d := range devices {
		idx := strconv.Itoa(i)
		parts := strings.Split(d, ":")
		if len(parts) < 2 || len(parts) > 3 {
			a.AddCode("err_field_device_format", nil, idx)
			continue
		}
		if !rxAbsolutePath.MatchString(parts[0]) {
			a.AddCode("err_field_device_host_absolute", nil, idx)
		}
		if !rxAbsolutePath.MatchString(parts[1]) {
			a.AddCode("err_field_device_container_absolute", nil, idx)
		}
		if len(parts) == 3 && !rxDevicePerms.MatchString(parts[2]) {
			a.AddCode("err_field_device_cgroup_perms", nil, idx)
		}
	}
}

// validateContainerIPC checks [container].ipc. Bare Compose modes are taken
// as-is. container:<name> names an external container left to the runtime, so
// only its syntactic shape is checked (rxContainerName). service:<name> must
// resolve to the main service or a defined sidecar (mirroring the depends_on
// undefined-sidecar check) so a typo fails here rather than at
// `docker compose` time.
func (w *Workspace) validateContainerIPC(a *Accumulator) {
	ipc := *w.Container.IPC
	modes := []string{"none", "host", "private", "shareable"}
	if slices.Contains(modes, ipc) {
		return
	}
	if name, ok := strings.CutPrefix(ipc, "container:"); ok {
		switch {
		case name == "":
			a.AddCode("err_field_ipc_container_requires_name", nil)
		case !rxContainerName.MatchString(name):
			a.AddCode("err_field_ipc_container_invalid_name", []any{name, rxContainerName.String()})
		}
		return
	}
	if name, ok := strings.CutPrefix(ipc, "service:"); ok {
		if name == "" {
			a.AddCode("err_field_ipc_service_requires_name", nil)
			return
		}
		if _, defined := w.Services[name]; !defined && name != w.Container.ServiceName {
			a.AddCode("err_field_ipc_service_undefined", []any{name, name})
		}
		return
	}
	a.AddCode("err_field_ipc_oneof", []any{strings.Join(modes, ", ")})
}

// validateGpus currently accepts only the literal "all"; the per-device
// list form (driver/count) is not yet exposed.
func validateGpus(a *Accumulator, gpus string) {
	if gpus != "all" {
		a.AddCode("err_field_gpus_all_only", nil)
	}
}

// validateSkel leaves existence of Source to docker build (COPY surfaces a
// clean "file not found" error).
func validateSkel(a *Accumulator, entries []SkelEntry) {
	seenSrc := map[string]int{}
	seenTgt := map[string]int{}
	for i, e := range entries {
		idx := strconv.Itoa(i)
		checkSkelPath(a.At(idx, "source"), e.Source)
		if strings.HasSuffix(e.Target, "/") {
			a.AddCode("err_field_skel_target_trailing_slash", nil, idx, "target")
		} else {
			checkSkelPath(a.At(idx, "target"), e.Target)
		}
		if prev, dup := seenSrc[e.Source]; dup && e.Source != "" {
			a.AddCode("err_field_skel_source_duplicates", []any{prev}, idx, "source")
		} else if e.Source != "" {
			seenSrc[e.Source] = i
		}
		if prev, dup := seenTgt[e.Target]; dup && e.Target != "" {
			a.AddCode("err_field_skel_target_duplicates", []any{prev}, idx, "target")
		} else if e.Target != "" {
			seenTgt[e.Target] = i
		}
	}
}

// validateImage rejects [container].image outside SupportedImages and
// [container].image_version that fails rxImageVersion. image_version is
// intentionally NOT restricted to the image's Tags — that list is a
// curated suggestion list (the picker defaults) but users may pin any
// patch / new-minor tag upstream publishes without waiting for a cocoon
// release, except for an image with a Release (see Image.AcceptsTag). The
// regex excludes colon and slash that would let a malformed tag smuggle a
// second `<image>:<tag>` segment past the FROM template.
func validateImage(a *Accumulator, image, imageVersion string) {
	if image == "" {
		a.AddCode("err_field_image_required_oneof", []any{strings.Join(SupportedImageNames(), ", ")}, "image")
		return
	}
	supported, known := FindImage(image)
	if !known {
		a.AddCode("err_field_image_oneof_got", []any{strings.Join(SupportedImageNames(), ", "), image}, "image")
		return
	}
	if imageVersion == "" {
		a.AddCode(
			"err_field_image_version_required",
			[]any{image, strings.Join(supported.Tags, ", ")},
			"image_version",
		)
		return
	}
	if !rxImageVersion.MatchString(imageVersion) {
		a.AddCode(
			"err_field_image_version_pattern",
			[]any{imageVersion, rxImageVersion.String(), supported.Tags[0]},
			"image_version",
		)
		return
	}
	if !supported.AcceptsTag(imageVersion) {
		a.AddCode("err_field_image_version_release",
			[]any{image, supported.Release, supported.Release, imageVersion}, "image_version")
	}
}

// validatePackageSections checks [apt] and [dnf], and refuses the one the
// image's package manager does not read.
func (w *Workspace) validatePackageSections(a *Accumulator) {
	image, known := FindImage(w.Container.Image)
	if w.Apt != nil {
		if known && image.Family != FamilyApt {
			a.AddCode("err_field_apt_wrong_image", []any{image.Name}, "apt")
		} else {
			w.Apt.validate(a.At("apt"))
		}
	}
	if w.Dnf != nil {
		if known && image.Family != FamilyDnf {
			a.AddCode("err_field_dnf_wrong_image", []any{image.Name}, "dnf")
		} else {
			w.Dnf.validate(a.At("dnf"))
		}
	}
}

// validateImagePluginConflict rejects an image with its ProvidesPlugin, where
// the base toolchain would be overwritten or shadowed by the plugin (wasting
// docker-build time for no benefit). Other combinations coexist cleanly.
func (w *Workspace) validateImagePluginConflict(a *Accumulator) {
	image, _ := FindImage(w.Container.Image)
	pluginID := image.ProvidesPlugin
	if pluginID == "" || !slices.Contains(w.Plugins.Enable, pluginID) {
		return
	}
	a.AddCode(
		"err_field_image_plugin_conflict",
		[]any{w.Container.Image, pluginID, pluginID, pluginID},
		"image",
	)
}

// validateSharedImageVsCertificates rejects a shared image with
// [certificates]: that bakes each host's own CA files into the image, and an
// image built elsewhere would lack them without a word.
func (w *Workspace) validateSharedImageVsCertificates(a *Accumulator) {
	if w.Container.SharedImage != nil && w.Certificates.EnableOrDefault() {
		a.AddCode("err_field_shared_image_vs_certificates", nil, "shared_image")
	}
}

// validateDevcontainerDisabled refuses [devcontainer] settings with
// devcontainer = false, which writes no devcontainer.json to merge them into.
func (w *Workspace) validateDevcontainerDisabled(a *Accumulator) {
	if !w.Workspace.DevContainerOrDefault() && w.HasDevcontainer() {
		a.AddCode("err_field_devcontainer_disabled", nil, "devcontainer")
	}
}

// validatePasswordSudoVsNoNewPrivileges rejects combining password sudo with
// no_new_privileges: the latter blocks setuid escalation kernel-side, so the
// sudo password could never be used. They are mutually exclusive.
func (w *Workspace) validatePasswordSudoVsNoNewPrivileges(a *Accumulator) {
	if w.Container.Sudo.SudoModeOrDefault() != SudoModePassword {
		return
	}
	so := w.Container.SecurityOpt
	if so != nil && so.NoNewPrivileges != nil && *so.NoNewPrivileges {
		a.AddCode(
			"err_field_password_sudo_vs_nnp",
			nil,
			"mode",
		)
	}
}

// checkSkelPath adds the leading - rule to RelPathProblem: COPY would read
// such an argument as a flag.
func checkSkelPath(a *Accumulator, p string) {
	switch {
	case RelPathProblem(p) != "":
		checkRelPath(a, p)
	case strings.HasPrefix(p, "-"):
		a.AddCode("err_field_skel_path_dash", nil)
	}
}

// UnsafeExtraVersionRune reports the first rune in s that would break or
// alter the generated Dockerfile RUN-prefix `KEY="..."` env pair if the
// value were interpolated verbatim:
//
//   - `"` would close the env value early and turn the rest into
//     garbage tokens.
//   - `\` is the shell's escape character inside double quotes.
//   - `\n` / `\r` terminate the RUN line.
//   - `$` triggers parameter / command substitution
//     (`$VAR`, `${VAR}`, `$(...)`), which would silently change the
//     value seen by the install script (or execute commands at build
//     time) instead of passing the literal version string through.
//   - backtick triggers legacy command substitution with the same
//     concern.
//
// Returns (false, 0) when the value is safe to embed.
//
// Both the plugin-author-side default (plugin.toml's
// [install.extra_versions].<key>.default) and the user-side override
// (the config file's [plugins.options].<id>.<key>) are checked through
// this helper so the failure surfaces at decode/validate time, not at
// docker build.
func UnsafeExtraVersionRune(s string) (bool, rune) {
	for _, r := range s {
		switch r {
		case '"', '\\', '\n', '\r', '$', '`':
			return true, r
		}
	}
	return false, 0
}

func (s *SecurityOptSpec) validate(a *Accumulator) {
	if s.Seccomp != nil && *s.Seccomp == "" {
		a.AddCode("err_field_seccomp_empty", nil, "seccomp")
	}
	if s.AppArmor != nil && *s.AppArmor == "" {
		a.AddCode("err_field_apparmor_empty", nil, "apparmor")
	}
}

func (s *SudoSpec) validate(a *Accumulator) {
	if s.Mode == nil {
		return
	}
	// An explicit `mode = ""` is rejected, not silently defaulted: it is almost
	// always a typo, and the omitted-vs-explicit distinction the pointer buys is
	// only meaningful if explicit values are validated. Mirrors SecurityOptSpec's
	// "must not be empty (omit the key …)" handling.
	switch *s.Mode {
	case SudoModeNoPasswd, SudoModePassword:
	default:
		a.AddCode(
			"err_field_sudo_mode_oneof",
			[]any{SudoModeNoPasswd, SudoModePassword},
			"mode",
		)
	}
}

// entrypointRequiredCaps lists the capabilities docker-entrypoint.sh needs
// at container start: CHOWN to re-own the home subtree, SETUID/SETGID to
// drop privileges via setpriv. Dropping any of them (or ALL) strands the
// container as root, so reject the drop at generation time. Keys are bare
// names; a leading CAP_ is stripped before lookup since Docker accepts both
// "CHOWN" and "CAP_CHOWN".
var entrypointRequiredCaps = map[string]struct{}{
	"ALL": {}, "CHOWN": {}, "SETUID": {}, "SETGID": {},
}

func (cs *CapabilitiesSpec) validate(a *Accumulator) {
	cs.validateCommon(a)
	for i, c := range cs.Drop {
		if _, required := entrypointRequiredCaps[strings.TrimPrefix(c, "CAP_")]; required {
			a.AddCode("err_field_cap_required_drop", []any{c}, "drop", strconv.Itoa(i))
		}
	}
}

// validateCommon checks capability-name syntax, duplicates, and add/drop
// conflicts — the rules that hold for any container. The main container layers
// an entrypoint-required-drop check on top (see validate); sidecars run their
// own image without cocoon's entrypoint, so they call this directly.
func (cs *CapabilitiesSpec) validateCommon(a *Accumulator) {
	checkCapList(a.At("add"), cs.Add)
	checkCapList(a.At("drop"), cs.Drop)
	addSet := make(map[string]struct{}, len(cs.Add))
	for _, c := range cs.Add {
		addSet[c] = struct{}{}
	}
	for _, c := range cs.Drop {
		if _, conflict := addSet[c]; conflict {
			a.AddCode("err_field_cap_add_drop_conflict", []any{c})
			break
		}
	}
}

func checkCapList(a *Accumulator, caps []string) {
	if HasDuplicates(caps) {
		a.AddCode("err_field_duplicate_entries", nil)
	}
	for i, c := range caps {
		if !rxCapability.MatchString(c) {
			a.AddCode("err_field_capability_pattern", []any{rxCapability.String()}, strconv.Itoa(i))
		}
	}
}

// validateSysctls accepts numeric or string values (Compose v3 forwards both
// transparently). Anything else is rejected so users notice typos before
// docker compose up complains.
func validateSysctls(a *Accumulator, sysctls map[string]any) {
	for _, key := range slices.Sorted(maps.Keys(sysctls)) {
		val := sysctls[key]
		if !rxSysctlKey.MatchString(key) {
			a.AddCode("err_field_sysctl_key_pattern", []any{rxSysctlKey.String()}, key)
			continue
		}
		switch val.(type) {
		case int64, int, string:
			// ok
		default:
			a.AddCode("err_field_sysctl_value_type", []any{val}, key)
		}
	}
}

func (d *DNSSpec) validate(a *Accumulator) {
	if HasDuplicates(d.Servers) {
		a.AddCode("err_field_servers_duplicate_entries", nil, "servers")
	}
	for i, ip := range d.Servers {
		if net.ParseIP(ip) == nil {
			a.AddCode("err_field_invalid_ip", []any{ip}, "servers", strconv.Itoa(i))
		}
	}
	if HasDuplicates(d.Search) {
		a.AddCode("err_field_search_duplicate_entries", nil, "search")
	}
	for i, dom := range d.Search {
		if !rxHostname.MatchString(dom) {
			a.AddCode("err_field_search_domain_pattern", []any{rxHostname.String()}, "search", strconv.Itoa(i))
		}
	}
}

// validateExtraHosts enforces hostname keys plus IP-or-"host-gateway" values.
// Empty maps are skipped so the generator can omit extra_hosts entirely.
func validateExtraHosts(a *Accumulator, hosts map[string]string) {
	for _, host := range slices.Sorted(maps.Keys(hosts)) {
		addr := hosts[host]
		if !rxHostname.MatchString(host) {
			a.AddCode("err_field_hostname_pattern", []any{rxHostname.String()}, host)
			continue
		}
		if addr == "host-gateway" {
			continue
		}
		if net.ParseIP(addr) == nil {
			a.AddCode("err_field_host_addr_invalid", []any{addr}, host)
		}
	}
}

func (s *ContainerShellSpec) validate(a *Accumulator) {
	if s.Default != nil {
		v := *s.Default
		// "" is treated as bash by the generator; anything else must be in
		// the SupportedShells closed set.
		if v != "" && !slices.Contains(SupportedShells, v) {
			a.AddCode("err_field_shell_default_oneof", []any{strings.Join(SupportedShells, `", "`)}, "default")
		}
	}
	CheckMapKeys(a.At("aliases"), s.Aliases, rxAliasKey)
	CheckContainerEnvKeys(a.At("env"), tableShellEnv, s.Env, rxShellEnvKey)
	// Values flow verbatim into the Dockerfile heredoc that writes the shell
	// rc (shellrc.RenderDockerfileBlock). $ / backtick stay legal so $HOME and
	// $(cmd) expand, but an embedded newline would let the value forge a
	// heredoc terminator and inject a top-level RUN directive.
	const shellValueHazard = "a newline would let the value escape the Dockerfile heredoc that writes the shell rc"
	CheckMapValues(a.At("aliases"), s.Aliases, "\n\r", shellValueHazard)
	CheckMapValues(a.At("env"), s.Env, "\n\r", shellValueHazard)
}

// EnvKeyReserved reports whether k is a name cocoon or the container user
// sets, which no table that becomes the container's environment may set:
// HOME and USER belong to the container user, and COCOON_*, USERNAME and
// CONTAINER_SERVICE_NAME are set by cocoon. USERNAME is also the Dockerfile
// ARG that the USER, WORKDIR and RUN steps after an ENV line read, and an ENV
// of the same name would win over it.
func EnvKeyReserved(k string) bool {
	return k == "HOME" || k == "USER" || k == "USERNAME" || k == "CONTAINER_SERVICE_NAME" ||
		strings.HasPrefix(k, "COCOON_")
}

// EnvKeyCompose reports whether docker compose reads k from its environment
// (COMPOSE_*): a value set in the container reaches every docker compose run
// there, and another project started from inside would take it as its own.
func EnvKeyCompose(k string) bool {
	return strings.HasPrefix(k, "COMPOSE_")
}

// envKeyLocale reports whether k is a name [locale] sets for the whole
// container: TZ, or a name libc picks the language from.
func envKeyLocale(k string) bool {
	return k == "TZ" || k == "LANG" || k == "LANGUAGE" || strings.HasPrefix(k, "LC_")
}

// The tables containerEnvKeyIssue treats apart from the others.
const (
	tableEnv      = "[env]"
	tableShellEnv = "[container.shell.env]"
)

// containerEnvKeyIssue returns the code and args of the first rule k breaks as
// a key of table, a table that becomes the container's environment, or "" when
// it breaks none. A key of the wrong shape gets only the shape error.
// [container.shell.env] may set the [locale] names: it changes only the user's
// shells, so it is where one overrides them. PATH is refused in [env] alone:
// compose expands a $PATH there to the host's, so no value keeps the image's.
func containerEnvKeyIssue(k, table string, rx *regexp.Regexp) (string, []any) {
	switch {
	case !rx.MatchString(k):
		return "err_field_map_key_pattern", []any{rx.String()}
	case EnvKeyReserved(k):
		return "err_field_env_key_reserved", []any{k, table}
	case EnvKeyCompose(k):
		return "err_field_env_key_compose", []any{k, table}
	case table != tableShellEnv && envKeyLocale(k):
		return "err_field_env_key_locale", []any{k, table}
	case table == tableEnv && k == "PATH":
		return "err_field_env_path", nil
	}
	return "", nil
}

// CheckContainerEnvKeys records one error per key of env, a table that
// becomes the container's environment ([env], [container.env],
// [container.shell.env], a plugin's [install.env]), in sorted key order: a key
// not matching rx, a name cocoon or the container user sets, a COMPOSE_* name,
// a name [locale] sets (not in [container.shell.env]), or PATH in [env].
func CheckContainerEnvKeys(a *Accumulator, table string, env map[string]string, rx *regexp.Regexp) {
	for _, k := range slices.Sorted(maps.Keys(env)) {
		if code, args := containerEnvKeyIssue(k, table, rx); code != "" {
			a.AddCode(code, args, k)
		}
	}
}

// validateContainerEnv checks [container.env], whose values land quoted in a
// Dockerfile ENV: the build expands $VAR / ${VAR} from earlier ENV and ARG
// only, and runs no command. One error per key, keys in sorted order.
func validateContainerEnv(a *Accumulator, env map[string]string) {
	const hazard = "the value is written inside a double-quoted Dockerfile ENV, and the build rejects control characters"
	for _, k := range slices.Sorted(maps.Keys(env)) {
		if code, args := containerEnvKeyIssue(k, "[container.env]", rxEnvKey); code != "" {
			a.AddCode(code, args, k)
			continue
		}
		v := env[k]
		bad := strings.IndexFunc(v, envUnsafeRune)
		switch {
		case bad >= 0:
			a.AddCode("err_field_map_value_unsafe_char", []any{rune(v[bad]), hazard}, k)
		case rxEnvRuntimeVar.MatchString(v):
			a.AddCode("err_field_container_env_value_runtime_var", []any{rxEnvRuntimeVar.FindString(v)}, k)
		case strings.Contains(v, "$(") || strings.Contains(v, "`"):
			a.AddCode("err_field_container_env_value_command", nil, k)
		case rxEnvTilde.MatchString(v):
			a.AddCode("err_field_container_env_value_tilde", nil, k)
		case !envBraceRefsWellFormed(v):
			a.AddCode("err_field_container_env_value_brace", nil, k)
		case k == "PATH" && !rxEnvPathRef.MatchString(v):
			a.AddCode("err_field_container_env_path_replaces", nil, k)
		}
	}
}

// envUnsafeRune matches what would break the quoted ENV line or the build:
// quote, backslash, DEL and every C0 control character except tab.
func envUnsafeRune(r rune) bool {
	return r == '"' || r == '\\' || r == 0x7f || (r < 0x20 && r != '\t')
}

// envBraceRefsWellFormed reports whether every "${" in v starts a
// ${NAME}, ${NAME:-word} or ${NAME:+word}.
func envBraceRefsWellFormed(v string) bool {
	for i := strings.Index(v, "${"); i >= 0; {
		if !rxEnvBraceRef.MatchString(v[i:]) {
			return false
		}
		next := strings.Index(v[i+2:], "${")
		if next < 0 {
			break
		}
		i += 2 + next
	}
	return true
}

// VersionSpecLatest is the requested value cocoon.lock records for a
// [plugins].enable element written without a version ("<id>"). The config file
// does not accept it as a version; CLI inputs read the word as "do not pin"
// (IsLatestWord).
const VersionSpecLatest = "latest"

// Version sentinels. ParseVersion wraps these with the offending input so
// callers (the config loader, cocoon plugin pin, cocoon init) can classify a
// bad version via errors.Is.
var (
	// ErrVersionSpecEmpty is returned for an empty version.
	ErrVersionSpecEmpty = errors.New("the version is empty")
	// ErrVersionSpecSpace is returned for a version holding a space.
	ErrVersionSpecSpace = errors.New("the version holds a space")
	// ErrVersionSpecLatest is returned for "latest" (any case) and "*".
	ErrVersionSpecLatest = errors.New("not a version")
	// ErrVersionSpecEquals is returned for a version that starts with "=".
	ErrVersionSpecEquals = errors.New(`the version starts with "="`)
	// ErrVersionSpecRange is returned for a range operator (>=, <=, >, <, ^,
	// ~, !=); cocoon pins one exact version.
	ErrVersionSpecRange = errors.New("version ranges are not supported")
	// ErrVersionSpecCharset is returned when the version falls outside the
	// accepted tag charset (rxImageVersion).
	ErrVersionSpecCharset = errors.New("version contains unsupported characters")
)

// IsLatestWord reports whether s is the word "latest" in any case. Only CLI
// inputs (cocoon plugin pin, cocoon init) read it, as "do not pin"; the config
// file spells that as a bare "<id>".
func IsLatestWord(s string) bool {
	return strings.EqualFold(s, VersionSpecLatest)
}

// VersionReasonKey maps a ParseVersion error to the catalog key of its reason,
// a statement of what is wrong that a CLI message wraps with its own advice.
func VersionReasonKey(err error) string {
	switch {
	case errors.Is(err, ErrVersionSpecSpace):
		return "version_reason_space"
	case errors.Is(err, ErrVersionSpecEmpty):
		return "version_reason_empty"
	case errors.Is(err, ErrVersionSpecLatest):
		return "version_reason_latest"
	case errors.Is(err, ErrVersionSpecEquals):
		return "version_reason_equals"
	case errors.Is(err, ErrVersionSpecRange):
		return "version_reason_range"
	default:
		return "version_reason_charset"
	}
}

// ParseVersion parses the bare version of one "<id>=<version>" enable element,
// or of a CLI version argument, into an exact-pin PluginVersionOverride (Spec
// "=<version>", Pin "<version>"; Extra and checksums are left zero for the
// caller to fill). A space, an empty version, "latest" (any case), "*", a
// leading "=", a range operator or a character outside rxImageVersion is
// rejected with a wrapped sentinel.
func ParseVersion(v string) (PluginVersionOverride, error) {
	var sentinel error
	switch rest := strings.TrimLeft(v, "="); {
	case strings.IndexFunc(v, unicode.IsSpace) >= 0:
		sentinel = ErrVersionSpecSpace
	case v == "":
		sentinel = ErrVersionSpecEmpty
	case IsLatestWord(rest) || rest == "*":
		sentinel = ErrVersionSpecLatest
	case rest != v:
		sentinel = ErrVersionSpecEquals
	case hasRangeOperator(v):
		sentinel = ErrVersionSpecRange
	case !rxImageVersion.MatchString(v):
		sentinel = ErrVersionSpecCharset
	default:
		return PluginVersionOverride{Spec: "=" + v, Pin: v}, nil //nolint:exhaustruct_v5 // checksums/extra filled by caller
	}
	return PluginVersionOverride{}, fmt.Errorf("%q: %w", v, sentinel)
}

// hasRangeOperator reports whether t begins with a version-range operator
// cocoon deliberately does not support (it pins one exact version).
func hasRangeOperator(t string) bool {
	if t == "" {
		return false // t[0] below would panic on ""; callers already exclude it
	}
	if strings.HasPrefix(t, "!=") {
		return true
	}
	switch t[0] {
	case '>', '<', '^', '~':
		return true
	default:
		return false
	}
}

func (p *PluginsSpec) validate(a *Accumulator) {
	if HasDuplicates(p.Enable) {
		a.AddCode("err_field_plugins_enable_duplicate_entries", nil, "enable")
	}
	// Enable entries and the [plugins.options] table are parsed in
	// materializePlugins before validate runs, so Enable holds clean ids here.
	// This is the one place [plugins.methods] and [plugins.options] keys are
	// checked against those ids. Ids are sorted so the errors read the same on
	// every run (map iteration is randomised).
	enabled := make(map[string]struct{}, len(p.Enable))
	for _, id := range p.Enable {
		enabled[id] = struct{}{}
	}
	for _, id := range slices.Sorted(maps.Keys(p.Methods)) {
		method := p.Methods[id]
		if !rxPluginID.MatchString(id) {
			a.AddCode("err_field_plugin_id_pattern", []any{rxPluginID.String()}, "methods", id)
		} else if _, ok := enabled[id]; !ok {
			a.AddCode("err_field_plugins_not_enabled", []any{id}, "methods", id)
		}
		if !rxPluginMethod.MatchString(method) {
			a.AddCode("err_field_plugin_method_pattern", []any{rxPluginMethod.String()}, "methods", id)
		}
	}
	// Versions is seeded from enable and [plugins.options], so a key missing
	// from Enable can only come from [plugins.options].
	for _, id := range slices.Sorted(maps.Keys(p.Versions)) {
		if _, ok := enabled[id]; !ok {
			a.AddCode("err_field_plugins_not_enabled", []any{id}, "options", id)
		}
	}
}

func (p *PortsSpec) validate(a *Accumulator) {
	validateComposePorts(a.At("forward"), p.Forward)
}

func (s *AptSpec) validate(a *Accumulator) {
	if s.Mirror != nil {
		s.Mirror.validate(a.At("mirror"))
	}
	if s.Proxy != nil {
		s.Proxy.validate(a.At("proxy"))
	}
	ValidateAptPackages(a, s.Packages)
	seenNames := map[string]int{}
	for i, src := range s.Sources {
		idx := strconv.Itoa(i)
		src.validate(a.At("sources", idx), i, seenNames)
	}
}

// SplitAptAlternatives splits one [apt].packages entry on "|" into its
// candidates, trimming surrounding whitespace. An entry without "|" yields a
// single candidate.
func SplitAptAlternatives(entry string) []string {
	cands := strings.Split(entry, "|")
	for i, c := range cands {
		cands[i] = strings.TrimSpace(c)
	}
	return cands
}

// ValidateAptPackages checks every candidate of every [apt].packages entry
// against rxAptPackage. The values are interpolated into a generated RUN, so
// this is also the injection gate for both cocoon.toml and plugin.toml.
func ValidateAptPackages(a *Accumulator, pkgs []string) {
	for i, entry := range pkgs {
		idx := strconv.Itoa(i)
		for _, c := range SplitAptAlternatives(entry) {
			if c == "" {
				a.AddCode("err_field_apt_package_empty_alternative", []any{entry}, "packages", idx)
				break
			}
			if !rxAptPackage.MatchString(c) {
				a.AddCode("err_field_apt_package_pattern", []any{c, entry}, "packages", idx)
				break
			}
		}
	}
}

func (m *AptMirror) validate(a *Accumulator) {
	switch {
	case !isHTTPURL(m.URL):
		a.AddCode("err_field_url_http_scheme", nil, "url")
	case containsUnsafeForSed(m.URL):
		a.AddCode("err_field_apt_mirror_url_unsafe_sed", nil, "url")
	}
}

// containsUnsafeForSed rejects bytes that would break the generated
// `sed 's|FROM|TO|g'` pattern (single quote ends the arg; `|` ends the
// s-command; `&` is a backreference; `\` escapes) or Dockerfile parsing
// (whitespace splits tokens, control chars inject directives).
func containsUnsafeForSed(s string) bool {
	for _, r := range s {
		if r <= 0x20 || r == 0x7f {
			return true
		}
		switch r {
		case '\'', '|', '&', '\\':
			return true
		}
	}
	return false
}

func (p *AptProxy) validate(a *Accumulator) {
	if p.HTTP != nil && !isHTTPURL(*p.HTTP) {
		a.AddCode("err_field_apt_proxy_http_scheme", nil, "http")
	}
	if p.HTTPS != nil && !isHTTPURL(*p.HTTPS) {
		a.AddCode("err_field_apt_proxy_https_scheme", nil, "https")
	}
}

func (src *AptSource) validate(a *Accumulator, i int, seen map[string]int) {
	switch {
	case !rxAptName.MatchString(src.Name):
		a.AddCode("err_field_apt_name_pattern", []any{rxAptName.String()}, "name")
	default:
		if prev, dup := seen[src.Name]; dup {
			a.AddCode("err_field_apt_source_name_duplicates", []any{prev}, "name")
		} else {
			seen[src.Name] = i
		}
	}
	if !rxAptSuite.MatchString(src.Suite) {
		a.AddCode("err_field_apt_suite_pattern", []any{rxAptSuite.String()}, "suite")
	}
	if len(src.Components) == 0 {
		a.AddCode("err_field_components_empty", nil, "components")
	}
	for ci, comp := range src.Components {
		if !rxAptComponent.MatchString(comp) {
			a.AddCode("err_field_apt_component_pattern", []any{rxAptComponent.String()},
				"components", strconv.Itoa(ci))
		}
	}
	if !isHTTPURL(src.URL) {
		a.AddCode("err_field_url_http_scheme", nil, "url")
	}
	if !isHTTPURL(src.KeyURL) {
		a.AddCode("err_field_key_url_http_scheme", nil, "key_url")
	}
	if src.Arch != nil && !rxAptArch.MatchString(*src.Arch) {
		a.AddCode("err_field_apt_arch", nil, "arch")
	}
}

func (s *DnfSpec) validate(a *Accumulator) {
	ValidateDnfPackages(a, "packages", s.Packages)
	ValidateDnfPackages(a, "repo_packages", s.RepoPackages)
	if s.Proxy != nil {
		checkDnfURL(a, *s.Proxy, "err_field_dnf_proxy_scheme", "proxy")
	}
	seen := map[string]int{}
	for i, repo := range s.Repos {
		repo.validate(a.At("repos", strconv.Itoa(i)), i, seen)
	}
}

// ValidateDnfPackages checks every entry of a list of dnf packages against
// rxDnfPackage. Like ValidateAptPackages it is the injection gate for both the
// config file and plugin.toml.
func ValidateDnfPackages(a *Accumulator, key string, pkgs []string) {
	for i, pkg := range pkgs {
		if !rxDnfPackage.MatchString(pkg) {
			a.AddCode("err_field_dnf_package_pattern", []any{pkg}, key, strconv.Itoa(i))
		}
	}
}

func (r *DnfRepo) validate(a *Accumulator, i int, seen map[string]int) {
	if !rxAptName.MatchString(r.Name) {
		a.AddCode("err_field_apt_name_pattern", []any{rxAptName.String()}, "name")
	} else if prev, dup := seen[r.Name]; dup {
		a.AddCode("err_field_apt_source_name_duplicates", []any{prev}, "name")
	} else {
		seen[r.Name] = i
	}
	checkDnfURL(a, r.URL, "err_field_url_http_scheme", "url")
	checkDnfURL(a, r.KeyURL, "err_field_dnf_key_url", "key_url")
}

// checkDnfURL checks a URL that goes into a dnf configuration file, where a
// line break would start another setting, gpgcheck=0 included.
func checkDnfURL(a *Accumulator, url, schemeCode, key string) {
	switch {
	case !isHTTPURL(url):
		a.AddCode(schemeCode, nil, key)
	case strings.ContainsFunc(url, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }):
		a.AddCode("err_field_dnf_url_space", []any{key}, key)
	}
}

func isHTTPURL(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

func (l *LocaleSpec) validate(a *Accumulator) {
	if l.Lang != nil && !rxLang.MatchString(*l.Lang) {
		a.AddCode("err_field_lang_pattern", []any{rxLang.String()}, "lang")
	}
	if l.Timezone != nil {
		if code, args := timezoneIssue(*l.Timezone); code != "" {
			a.AddCode(code, args, "timezone")
		}
	}
}

// No-op hook (only field is enable: bool); kept so future fields slot in
// without re-wiring runValidate.
func (*CertificatesSpec) validate(_ *Accumulator) {}

func (m *Mount) validate(a *Accumulator) {
	validateMount(a, m.Source, m.Target)
}

// validateMount checks a bind mount that goes into the compose short syntax
// "<source>:<target>": a : in source ends the host path early, and a source
// that does not start like a path (/, ., ~, or a ${…} / $NAME the docs let
// compose expand) is read as a volume name. Compose expands before it splits,
// so a : or a start that an expansion brings in is left to the user.
func validateMount(a *Accumulator, source, target string) {
	switch {
	case source == "":
		a.AddCode("err_field_source_empty", nil, "source")
	case colonOutsideInterpolation(source):
		a.AddCode("err_field_mount_source_colon", []any{source}, "source")
	case !strings.ContainsAny(source[:1], "/.~$") || strings.HasPrefix(source, "$$"):
		a.AddCode("err_field_mount_source_not_path", []any{source, source}, "source")
	}
	checkContainerPath(a, target, "target")
}

// colonOutsideInterpolation reports a : that docker compose keeps literally:
// one outside ${…} (nested braces counted) and $NAME. $$ is a literal $, and
// an unclosed ${ is literal text to its end.
func colonOutsideInterpolation(s string) bool {
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == ':':
			return true
		case s[i] != '$' || i+1 == len(s):
		case s[i+1] == '$':
			i++
		case s[i+1] == '{':
			if end := closingBrace(s, i+2); end >= 0 {
				i = end
			}
		default:
			for i+1 < len(s) && isEnvNameByte(s[i+1]) {
				i++
			}
		}
	}
	return false
}

// closingBrace returns the index of the } that closes a ${ whose body starts
// at from, or -1 when it is not closed.
func closingBrace(s string, from int) int {
	depth := 1
	for j := from; j < len(s); j++ {
		switch {
		case s[j] == '{' && s[j-1] == '$':
			depth++
		case s[j] == '}':
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

func isEnvNameByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

func (h *HomeFilesSpec) validate(a *Accumulator) {
	if HasDuplicates(h.Files) {
		a.AddCode("err_field_files_duplicate_entries", nil, "files")
	}
	for i, p := range h.Files {
		idx := strconv.Itoa(i)
		if p != "" && strings.HasSuffix(p, "/") {
			a.AddCode("err_field_home_files_entry_trailing_slash", nil, "files", idx)
			continue
		}
		checkRelPath(a, p, "files", idx)
	}
}

//nolint:gocognit,gocyclo // composed of small per-service checks; splitting hurts readability.
func (w *Workspace) validateServices(a *Accumulator) {
	if len(w.Services) == 0 {
		return
	}
	main := w.Container.ServiceName
	if _, collide := w.Services[main]; collide {
		a.AddCode("err_field_service_name_collides", []any{main, main}, "services")
	}
	for _, name := range slices.Sorted(maps.Keys(w.Services)) {
		spec := w.Services[name]
		scope := a.At("services", name)
		if !rxSidecarName.MatchString(name) {
			a.AddCode("err_field_service_name_pattern_services", []any{rxSidecarName.String()}, "services", name)
		}
		if spec.Image == "" {
			scope.AddCode("err_field_image_empty", nil, "image")
		}
		if spec.Env != nil {
			CheckMapKeys(scope.At("env"), spec.Env, rxEnvKey)
		}
		if HasDuplicates(spec.DependsOn) {
			scope.AddCode("err_field_depends_on_duplicate_entries", nil, "depends_on")
		}
		for _, dep := range spec.DependsOn {
			switch dep {
			case main:
				scope.AddCode("err_field_depends_on_main_service", []any{name, main}, "depends_on")
			case name:
				scope.AddCode("err_field_depends_on_self", []any{name}, "depends_on")
			default:
				if _, ok := w.Services[dep]; !ok {
					scope.AddCode("err_field_depends_on_undefined_sidecar", []any{name, dep, dep}, "depends_on")
				}
			}
		}
		if _, hasLocal := spec.Volumes["local"]; hasLocal {
			scope.AddCode("err_field_volume_reserved_local", []any{name}, "volumes")
		}
		CheckMapKeys(scope.At("volumes"), spec.Volumes, rxSidecarVolumeKey)
		for _, k := range slices.Sorted(maps.Keys(spec.Volumes)) {
			checkContainerPath(scope, spec.Volumes[k], "volumes", k)
		}
		for i, m := range spec.Mounts {
			m.validate(scope.At("mounts", strconv.Itoa(i)))
		}
		validateComposePorts(scope.At("ports"), spec.Ports)
		validateSidecarCommand(scope.At("command"), spec.Command)
		validateHealthcheckValue(scope.At("healthcheck"), map[string]any(spec.Healthcheck))
		if spec.Restart != nil && !validRestart(*spec.Restart) {
			scope.AddCode("err_field_restart_invalid", []any{*spec.Restart}, "restart")
		}
		validateDevices(scope.At("devices"), spec.Devices)
		// validateCommon, not validate: the entrypoint-required-drop check is
		// about cocoon's docker-entrypoint.sh, which sidecars don't run.
		if spec.Capabilities != nil {
			spec.Capabilities.validateCommon(scope.At("capabilities"))
		}
		if spec.SecurityOpt != nil {
			spec.SecurityOpt.validate(scope.At("security_opt"))
		}
	}
}

// validateSidecarCommand accepts what docs promise for [services.<name>].command:
// a string, or an array of strings (empty included: Compose reads [] as "drop
// the image's CMD").
func validateSidecarCommand(a *Accumulator, v any) {
	switch x := v.(type) {
	case nil, string:
	case []any:
		for i, e := range x {
			if _, ok := e.(string); !ok {
				a.AddCode("err_field_command_item_type", []any{e}, strconv.Itoa(i))
			}
		}
	default:
		a.AddCode("err_field_command_type", []any{v})
	}
}

// validateHealthcheckValue walks a [services.<name>.healthcheck] value and
// rejects what has no YAML counterpart (TOML dates and times), which the
// generator would otherwise stringify. Key semantics are left to Compose.
func validateHealthcheckValue(a *Accumulator, v any) {
	switch x := v.(type) {
	case string, bool, int64, float64:
	case []any:
		for i, e := range x {
			validateHealthcheckValue(a.At(strconv.Itoa(i)), e)
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(x)) {
			validateHealthcheckValue(a.At(k), x[k])
		}
	default:
		a.AddCode("err_field_healthcheck_value_type", []any{v})
	}
}

func (sm *SidecarMount) validate(a *Accumulator) {
	validateMount(a, sm.Source, sm.Target)
}

// CheckMapKeys records a FieldError for every key of m that fails rx, in sorted
// order so the errors read the same on every run.
func CheckMapKeys(a *Accumulator, m map[string]string, rx *regexp.Regexp) {
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if !rx.MatchString(k) {
			a.AddCode("err_field_map_key_pattern", []any{rx.String()}, k)
		}
	}
}

// CheckMapValues reports each value in m that contains a rune from unsafe.
// Where CheckMapKeys guards key syntax, this guards the value against runes
// that would break out of the generated artifact the value is interpolated
// into (e.g. a newline forging a Dockerfile heredoc terminator or escaping an
// ENV line). reason explains the hazard in the rejection message. Keys are
// visited in sorted order so the errors read the same on every run.
func CheckMapValues(a *Accumulator, m map[string]string, unsafe, reason string) {
	for _, k := range slices.Sorted(maps.Keys(m)) {
		for _, r := range m[k] {
			if strings.ContainsRune(unsafe, r) {
				a.AddCode("err_field_map_value_unsafe_char", []any{r, reason}, k)
				break
			}
		}
	}
}

// HasDuplicates reports whether items contains any value more than once.
func HasDuplicates[T comparable](items []T) bool {
	seen := make(map[T]struct{}, len(items))
	for _, v := range items {
		if _, dup := seen[v]; dup {
			return true
		}
		seen[v] = struct{}{}
	}
	return false
}

func validRestart(r SidecarRestart) bool {
	switch r {
	case RestartNo, RestartAlways, RestartOnFailure, RestartUnlessStopped:
		return true
	default:
		return false
	}
}
