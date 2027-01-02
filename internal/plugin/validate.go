package plugin

import (
	"fmt"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sukekyo26/cocoon/internal/config"
)

var (
	rxEnvKey          = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	rxExtraVersionEnv = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
	// rxHomeVolume: an [install].volumes entry is one dir below the home
	// whose name also names the Docker volume (DeriveVolumeName strips the
	// leading dots), so no + and not dots only.
	rxHomeVolume = regexp.MustCompile(`^/home/\$\{USERNAME\}/\.*[A-Za-z0-9_-][A-Za-z0-9_.-]*$`)
	// rxRefreshVolume: an [install].refresh_volumes entry is such a dir or one right below it.
	rxRefreshVolume       = regexp.MustCompile(`^/home/\$\{USERNAME\}(/\.*[A-Za-z0-9_-][A-Za-z0-9_.-]*){1,2}$`)
	rxPluginURL           = regexp.MustCompile(`^https://[^\s]+$`)
	rxMethodName          = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	rxExtraVersionKey     = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	rxTemplatePlaceholder = regexp.MustCompile(`\$\{[^}]*\}`)
)

// reservedExtraVersionKeys lists the [plugins.options].<id> keys that the
// workspace loader treats specially (checksum_amd64 / checksum_arm64 feed the
// dedicated PluginVersionOverride checksum fields). A
// plugin declaring one of these names under [install.extra_versions] would be
// a silent no-op: the user could never override the value via
// [plugins.options] because the loader never routes a reserved key into Extra.
// Reject the declaration up front so the plugin author sees the conflict
// instead of debugging a "default that never moves".
var reservedExtraVersionKeys = map[string]struct{}{
	"checksum_amd64": {},
	"checksum_arm64": {},
}

// installRunEnvKeys lists the env names buildInstallEnvPairs in
// internal/generate/dockerfile/plugins.go puts in front of every install
// RUN, plus PATH, which cocoon orders from [install].path. Keep it in
// lockstep with buildInstallEnvPairs.
var installRunEnvKeys = map[string]struct{}{
	"PIN":            {},
	"EL_RELEASE":     {},
	"CHECKSUM_AMD64": {},
	"CHECKSUM_ARM64": {},
	"RC_FILE":        {},
	"LOGIN_SHELL":    {},
	"TAR_OPTIONS":    {},
	"CURL_HOME":      {},
	"PATH":           {},
}

// InstallRunEnvKeyReserved reports whether k cannot name an
// [install.extra_versions].<key>.env. It lands in the install RUN's env after
// cocoon's own pairs, so a colliding name would shadow the value cocoon set: the per-RUN names above, and every name
// config.EnvKeyReserved keeps for cocoon and the container user.
func InstallRunEnvKeyReserved(k string) bool {
	_, ok := installRunEnvKeys[k]
	return ok || config.EnvKeyReserved(k)
}

// Validate returns a *config.ValidationError on failure so the CLI's error
// renderer treats it identically to a config-file failure.
func (p *Plugin) Validate(path string) error {
	a := config.NewAccumulator()
	p.runValidate(a)
	errs := a.Errors()
	if len(errs) == 0 {
		return nil
	}
	return &config.ValidationError{Path: path, Errors: errs}
}

func (p *Plugin) runValidate(a *config.Accumulator) {
	p.Metadata.validate(a.At("metadata"))
	p.Install.validate(a.At("install"))
	p.Version.validate(a.At("version"))
	if p.Apt != nil {
		config.ValidateAptPackages(a.At("apt"), p.Apt.Packages)
	}
	if p.Dnf != nil {
		config.ValidateDnfPackages(a.At("dnf"), "packages", p.Dnf.Packages)
	}
}

func (v *Version) validate(a *config.Accumulator) {
	switch v.Verify {
	case "", VerifyChecksum, VerifyPGP:
	default:
		a.AddCode("err_pval_verify_oneof", []any{v.Verify, VerifyChecksum, VerifyPGP}, "verify")
	}
	if v.Verify != "" && !v.VersionCapable {
		a.AddCode("err_pval_verify_needs_capable", nil, "verify")
	}
	if v.Source != nil {
		if !v.VersionCapable {
			a.AddCode("err_pval_source_needs_capable", nil, "source")
		}
		v.Source.validate(a.At("source"), v.Verify)
	}
	if v.UpstreamChecksum != nil {
		switch {
		case !v.VersionCapable:
			a.AddCode("err_pval_upstream_checksum_needs_capable", nil, "upstream_checksum")
		case v.Verify == VerifyPGP:
			a.AddCode("err_pval_upstream_checksum_for_pgp", nil, "upstream_checksum")
		case v.Source.ResolvesChecksum():
			a.AddCode("err_pval_upstream_checksum_with_source", nil, "upstream_checksum")
		}
	}
	if v.SharedChecksum != nil {
		switch {
		case !v.VersionCapable:
			a.AddCode("err_pval_shared_checksum_needs_capable", nil, "shared_checksum")
		case v.Verify == VerifyPGP:
			a.AddCode("err_pval_shared_checksum_for_pgp", nil, "shared_checksum")
		case v.Source != nil && v.Source.usesArch():
			a.AddCode("err_pval_shared_checksum_with_arch_source", nil, "shared_checksum")
		}
	}
}

func (s *VersionSource) validate(a *config.Accumulator, verify string) {
	// A source may leave out latest, but not be empty of both.
	if s.ResolvesLatest() || !s.ResolvesChecksum() {
		s.Latest.validate(a.At("latest"))
	}
	s.validateReleases(a.At("releases"))
	s.Checksum.validate(a.At("checksum"), verify)
	if s.Checksum.Type == ChecksumGitHubAsset && s.Latest.Type != LatestGitHubRelease {
		a.AddCode("err_pval_checksum_github_needs_latest", nil, "checksum", "type")
	}
	if s.Latest.Type == LatestJSONList {
		switch {
		case s.Checksum.Type != ChecksumJSONList:
			a.AddCode("err_pval_latest_list_needs_checksum", nil, "latest", "type")
		case len(s.Checksum.AssetPaths) > 1, slices.ContainsFunc(s.Checksum.AssetPaths, hasArch):
			a.AddCode("err_pval_latest_list_asset_paths", nil, "checksum", "asset_paths")
		}
	}
	if s.Latest.Type == LatestSDKRepository && !s.sdkFileHasVersion() {
		a.AddCode("err_pval_latest_sdk_needs_asset_url", nil, "checksum", "asset_url")
	}
	if s.usesArch() && len(s.Arch) == 0 {
		a.AddCode("err_pval_arch_required", nil, "arch")
	}
}

// sdkFileHasVersion reports whether checksum.asset_url tells where the version is
// in the name of the file, which is the same on every architecture.
func (s *VersionSource) sdkFileHasVersion() bool {
	fromAssetURL := s.Checksum.Type == ChecksumSidecar || s.Checksum.Type == ChecksumDownload
	return fromAssetURL && !hasArch(s.Checksum.AssetURL) &&
		strings.Count(path.Base(s.Checksum.AssetURL), "${version}") == 1
}

func (s *VersionSource) validateReleases(a *config.Accumulator) {
	if s.Releases == (ReleasesSpec{}) { //nolint:exhaustruct_v5 // the zero value is an absent table
		return
	}
	if (s.Releases.Repo == "") == (s.Releases.ListURL == "") {
		a.AddCode("err_pval_releases_one_source", nil)
	}
	if s.Releases.ListURL != "" {
		validateSourceURL(a, s.Releases.ListURL, "list_url", notExpanded)
		// The types that validate asset_url and download from it.
		fromAssetURL := s.Checksum.Type == ChecksumSidecar || s.Checksum.Type == ChecksumDownload
		if !fromAssetURL || !strings.Contains(s.Checksum.AssetURL, "${version}") {
			a.AddCode("err_pval_releases_list_needs_asset_url", nil, "list_url")
		}
	} else if s.Releases.StripSuffix != "" {
		a.AddCode("err_pval_releases_suffix_needs_list", nil, "strip_suffix")
	}
	if s.Latest.Type != LatestText && s.Latest.Type != LatestJSONField {
		a.AddCode("err_pval_releases_latest_type", []any{LatestText, LatestJSONField})
	}
}

// usesArch looks only at the fields the resolver expands: ${arch} in any other
// is a mistake of its own, not a file per architecture.
func (s *VersionSource) usesArch() bool {
	return hasArch(s.Checksum.AssetURL) ||
		(s.Checksum.Type != ChecksumJSONList && hasArch(s.Checksum.ManifestURL)) ||
		hasArch(s.Checksum.AssetName) ||
		slices.ContainsFunc(s.Checksum.AssetPaths, hasArch)
}

func hasArch(tmpl string) bool { return strings.Contains(tmpl, "${arch}") }

func (l *LatestSpec) validate(a *config.Accumulator) {
	if l.DateField != "" && l.Type != LatestJSONList {
		a.AddCode("err_pval_latest_date_field_type", nil, "date_field")
	}
	switch l.Type {
	case LatestGitHubRelease:
		if l.Repo == "" {
			a.AddCode("err_pval_latest_repo_required", nil, "repo")
		}
	case LatestText, LatestTab:
		validateSourceURL(a, l.URL, "url", notExpanded)
	case LatestJSONField, LatestSDKRepository:
		validateSourceURL(a, l.URL, "url", notExpanded)
		if l.Field == "" {
			a.AddCode("err_pval_latest_field_required", []any{l.Type}, "field")
		}
	case LatestJSONList:
		l.validateJSONList(a)
	case "":
		a.AddCode("err_pval_latest_type_required", nil, "type")
	default:
		a.AddCode("err_pval_latest_type_oneof",
			[]any{
				l.Type, LatestGitHubRelease, LatestText, LatestJSONField, LatestTab, LatestJSONList, LatestSDKRepository,
			}, "type")
	}
}

func (l *LatestSpec) validateJSONList(a *config.Accumulator) {
	if l.VersionField == "" {
		a.AddCode("err_pval_field_required", nil, "version_field")
	}
	if l.ChannelField == "" {
		a.AddCode("err_pval_field_required", nil, "channel_field")
	}
	if len(l.Channels) == 0 {
		a.AddCode("err_pval_field_required", nil, "channels")
	}
	for i, c := range l.Channels {
		if c == "" {
			a.At("channels").AddCode("err_pval_field_required", nil, strconv.Itoa(i))
		}
	}
}

func (c *ChecksumSpec) validate(a *config.Accumulator, verify string) {
	switch c.Type {
	case ChecksumNone:
	case ChecksumSidecar:
		validateSourceURL(a, c.AssetURL, "asset_url", expandedVersionArch)
		validatePlaceholders(a, c.Suffix, "suffix", notExpanded)
	case ChecksumShasumsFile:
		validateSourceURL(a, c.ManifestURL, "manifest_url", expandedVersionArch)
		c.validateAssetName(a)
	case ChecksumGitHubAsset:
		c.validateAssetName(a)
	case ChecksumDownload:
		validateSourceURL(a, c.AssetURL, "asset_url", expandedVersionArch)
	case ChecksumJSONList:
		c.validateJSONList(a)
	case "":
		a.AddCode("err_pval_checksum_type_required", nil, "type")
	default:
		a.AddCode("err_pval_checksum_type_oneof",
			[]any{
				c.Type, ChecksumNone, ChecksumSidecar, ChecksumShasumsFile, ChecksumGitHubAsset, ChecksumDownload, ChecksumJSONList,
			}, "type")
	}
	if c.Type != "" && c.Type != ChecksumNone && verify == VerifyPGP {
		a.AddCode("err_pval_checksum_none_for_pgp", nil, "type")
	}
}

// validateAssetName checks asset_name, which the resolver expands and matches
// against the names the upstream lists, so a typo'd placeholder must fail here.
func (c *ChecksumSpec) validateAssetName(a *config.Accumulator) {
	if c.AssetName == "" {
		a.AddCode("err_pval_checksum_asset_required", []any{c.Type}, "asset_name")
		return
	}
	validatePlaceholders(a, c.AssetName, "asset_name", expandedVersionArch)
}

func (c *ChecksumSpec) validateJSONList(a *config.Accumulator) {
	validateSourceURL(a, c.ManifestURL, "manifest_url", notExpanded)
	if len(c.AssetPaths) == 0 {
		a.AddCode("err_pval_field_required", nil, "asset_paths")
	}
	for i, p := range c.AssetPaths {
		at := a.At("asset_paths")
		if p == "" {
			at.AddCode("err_pval_field_required", nil, strconv.Itoa(i))
			continue
		}
		validatePlaceholders(at, p, strconv.Itoa(i), expandedVersionParts)
	}
	if c.AssetField == "" {
		a.AddCode("err_pval_field_required", nil, "asset_field")
	}
	if c.ChecksumField == "" {
		a.AddCode("err_pval_field_required", nil, "checksum_field")
	}
}

// What the resolver expands in a field of [version.source].
var (
	expandedVersionArch  = []string{"${version}", "${arch}"}
	expandedVersionParts = append(slices.Clone(expandedVersionArch), "${version_before_dash}", "${version_after_dash}")
	// notExpanded is for a field the resolver uses as written.
	notExpanded []string
)

// validatePlaceholders rejects any ${...} not in expanded, so a mistake fails at
// plugin.toml load instead of with a confusing lock-time fetch / not-found. A
// field that is notExpanded gets one error for all of them.
func validatePlaceholders(a *config.Accumulator, raw, field string, expanded []string) {
	found := rxTemplatePlaceholder.FindAllString(raw, -1)
	if len(expanded) == 0 {
		if len(found) > 0 {
			a.AddCode("err_pval_placeholder_not_expanded", []any{strings.Join(found, ", ")}, field)
		}
		return
	}
	for _, ph := range found {
		if !slices.Contains(expanded, ph) {
			a.AddCode("err_pval_unknown_placeholder", []any{ph, strings.Join(expanded, ", ")}, field)
		}
	}
}

// validateSourceURL checks a source URL: every ${...} placeholder must be in
// expanded, and after stripping them the https-only / no-whitespace contract
// must hold for the literal parts a third-party plugin.toml supplies.
// Untrusted-input gate per defensive-coding §5.
func validateSourceURL(a *config.Accumulator, raw, field string, expanded []string) {
	if raw == "" {
		a.AddCode("err_pval_field_required", nil, field)
		return
	}
	validatePlaceholders(a, raw, field, expanded)
	stripped := rxTemplatePlaceholder.ReplaceAllString(raw, "x")
	if !rxPluginURL.MatchString(stripped) {
		a.AddCode("err_pval_field_https", nil, field)
	}
}

func (m *Metadata) validate(a *config.Accumulator) {
	if m.Name == "" {
		a.AddCode("err_pval_field_required", nil, "name")
	} else if i := strings.IndexFunc(m.Name, unicode.IsControl); i >= 0 {
		// The name lands in a Dockerfile comment, where a newline starts an
		// instruction, and in messages on the terminal.
		r, _ := utf8.DecodeRuneInString(m.Name[i:])
		a.AddCode("err_pval_name_control", []any{r}, "name")
	}
	if m.Description == "" {
		a.AddCode("err_pval_field_required", nil, "description")
	}
	if m.URL == "" {
		a.AddCode("err_pval_field_required", nil, "url")
	} else if !rxPluginURL.MatchString(m.URL) {
		a.AddCode("err_pval_field_https", nil, "url")
	}
	m.validateArches(a)
}

// validateArches checks [metadata].arches. An absent key (nil) is valid and
// means every architecture; a written but empty list is a mistake.
func (m *Metadata) validateArches(a *config.Accumulator) {
	if m.Arches == nil {
		return
	}
	if len(m.Arches) == 0 {
		a.AddCode("err_pval_arches_empty", nil, "arches")
		return
	}
	for _, arch := range m.Arches {
		if !slices.Contains(AllArches(), arch) {
			a.AddCode("err_pval_arches_value", []any{arch, ArchAMD64, ArchARM64}, "arches")
		}
	}
	if config.HasDuplicates(m.Arches) {
		a.AddCode("err_pval_duplicate_entries", nil, "arches")
	}
}

func (i *Install) validate(a *config.Accumulator) {
	if i.Env != nil {
		config.CheckContainerEnvKeys(a.At("env"), "[install.env]", i.Env, rxEnvKey)
		// Values are interpolated unquoted into a Dockerfile `ENV K="v"` line
		// (dockerfile/plugins.go). $ stays legal so earlier ENV/ARG vars
		// expand, but a newline or double-quote would break out of the line
		// and inject a new directive.
		config.CheckMapValues(a.At("env"), i.Env, "\n\r\"",
			"a newline or double-quote would let the value escape the generated Dockerfile ENV line")
		if v, ok := i.Env["PATH"]; ok {
			a.AddCode("err_pval_env_path", []any{pathMigration(v, i.Env)}, "env", "PATH")
		}
	}
	i.validatePath(a)
	if config.HasDuplicates(i.Volumes) {
		a.AddCode("err_pval_duplicate_entries", nil, "volumes")
	}
	for idx, v := range i.Volumes {
		if config.ContainerPathProblem(v) != "" || !rxHomeVolume.MatchString(v) {
			a.AddCode("err_pval_volume_pattern", []any{v}, "volumes", strconv.Itoa(idx))
		}
	}
	i.validateRefreshVolumes(a)
	i.validateMethods(a)
	i.validateExtraVersions(a)
}

// validatePath keeps [install].path entries container paths
// (config.ContainerPathProblem: ${USERNAME} is the only variable, as rc files
// read them at runtime where only the generator's substitution exists)
// without a trailing "/", which would defeat the generator's exact-match
// dedupe as "." / ".." segments would.
func (i *Install) validatePath(a *config.Accumulator) {
	if config.HasDuplicates(i.Path) {
		a.AddCode("err_pval_duplicate_entries", nil, "path")
	}
	for idx, p := range i.Path {
		if config.ContainerPathProblem(p) != "" || strings.HasSuffix(p, "/") {
			a.AddCode("err_pval_path_pattern", []any{p}, "path", strconv.Itoa(idx))
		}
	}
}

// pathMigration renders the [install].path line that replaces an
// [install.env] PATH value: its dirs minus $PATH, with the plugin's own
// env variables substituted so the author sees absolute paths where they
// can be had. Unknown variables stay as written for the author to resolve.
func pathMigration(value string, env map[string]string) string {
	var dirs []string
	for d := range strings.SplitSeq(value, ":") {
		if d == "" || d == "$PATH" || d == "${PATH}" {
			continue
		}
		d = os.Expand(d, func(k string) string {
			if v, ok := env[k]; ok && k != "PATH" {
				return v
			}
			return "${" + k + "}"
		})
		dirs = append(dirs, fmt.Sprintf("%q", d))
	}
	return "path = [" + strings.Join(dirs, ", ") + "]"
}

// refreshVolumeReservedNames are home entries a refresh volume must not be:
// "." and ".." escape the home dir in the generated snapshot paths, and
// .image-sync is where the image keeps the snapshots the entrypoint extracts.
var refreshVolumeReservedNames = map[string]struct{}{
	".":           {},
	"..":          {},
	".image-sync": {},
}

// validateRefreshVolumes keeps each refresh_volumes entry one of volumes or a
// dir right below one (the snapshot RUN would leave a dir between them to
// root), whose names are safe to splice unquoted into the generated Dockerfile
// RUN.
func (i *Install) validateRefreshVolumes(a *config.Accumulator) {
	if config.HasDuplicates(i.RefreshVolumes) {
		a.AddCode("err_pval_duplicate_entries", nil, "refresh_volumes")
	}
	for idx, v := range i.RefreshVolumes {
		loc := strconv.Itoa(idx)
		name, _, _ := strings.Cut(strings.TrimPrefix(v, "/home/${USERNAME}/"), "/")
		if _, reserved := refreshVolumeReservedNames[name]; reserved || !rxRefreshVolume.MatchString(v) {
			a.AddCode("err_pval_refresh_volume_pattern", []any{v, rxRefreshVolume.String()}, "refresh_volumes", loc)
			continue
		}
		if !slices.ContainsFunc(i.Volumes, func(vol string) bool { return v == vol || strings.HasPrefix(v, vol+"/") }) {
			a.AddCode("err_pval_refresh_volume_not_declared", []any{v}, "refresh_volumes", loc)
		}
	}
}

func (i *Install) validateExtraVersions(a *config.Accumulator) {
	if len(i.ExtraVersions) == 0 {
		return
	}
	// Sort keys so the errors read the same on every run.
	keys := slices.Sorted(maps.Keys(i.ExtraVersions))
	seenEnv := make(map[string]string, len(keys))
	for _, k := range keys {
		validateOneExtraVersion(a, k, i.ExtraVersions[k], seenEnv)
	}
}

// validateOneExtraVersion runs the per-entry checks: reserved key,
// key shape, env shape, env-name collisions, then Default shape. The
// branches are layered, not fully short-circuiting:
//
//   - A reserved key (checksum_*) returns immediately — no point
//     reporting downstream env/default issues for a name that can never
//     be used.
//   - The key-shape regex check is independent of the env-group checks:
//     a bad key shape records one error and validation continues into
//     the env checks, so a single entry can produce one key-shape error
//     plus one env-group error.
//   - Inside the env group (empty / shape / reserved env / duplicate
//     env) the checks short-circuit on first
//     failure so the user sees one actionable error per env field.
//   - Default checks run only when the env group passed; otherwise the
//     env failure is the actionable one to surface first.
func validateOneExtraVersion(
	a *config.Accumulator,
	k string,
	spec ExtraVersionSpec,
	seenEnv map[string]string,
) {
	if _, reserved := reservedExtraVersionKeys[k]; reserved {
		a.AddCode("err_pval_extra_key_reserved", []any{k}, "extra_versions", k)
		return
	}
	if !rxExtraVersionKey.MatchString(k) {
		a.AddCode("err_pval_extra_key_pattern", []any{rxExtraVersionKey.String()}, "extra_versions", k)
	}
	if !checkExtraVersionEnv(a, k, spec.Env, seenEnv) {
		return
	}
	seenEnv[spec.Env] = k
	checkExtraVersionDefault(a, k, spec)
}

// checkExtraVersionEnv returns true when env passed every shape /
// collision check, so the caller can record it in seenEnv. Returns
// false the moment any failure was recorded.
func checkExtraVersionEnv(
	a *config.Accumulator,
	k, env string,
	seenEnv map[string]string,
) bool {
	switch {
	case env == "":
		a.AddCode("err_pval_field_required", nil, "extra_versions", k, "env")
		return false
	case !rxExtraVersionEnv.MatchString(env):
		a.AddCode("err_pval_env_pattern", []any{rxExtraVersionEnv.String()}, "extra_versions", k, "env")
		return false
	}
	if InstallRunEnvKeyReserved(env) {
		a.AddCode("err_pval_env_reserved", []any{env}, "extra_versions", k, "env")
		return false
	}
	if prev, dup := seenEnv[env]; dup {
		a.AddCode("err_pval_env_dup", []any{env, prev}, "extra_versions", k, "env")
		return false
	}
	return true
}

// checkExtraVersionDefault rejects an empty default or one containing
// runes that would break the Dockerfile RUN-prefix env quoting. A list knob
// is opt-in extra input, so an empty default is meaningful there ("install
// nothing extra") and stays stable across invocations.
func checkExtraVersionDefault(a *config.Accumulator, k string, spec ExtraVersionSpec) {
	def := spec.Default
	if def == "" {
		if !spec.List {
			a.AddCode("err_pval_default_required", nil, "extra_versions", k, "default")
		}
		return
	}
	if bad, r := config.UnsafeExtraVersionRune(def); bad {
		a.AddCode("err_field_extra_version_unsafe", []any{r}, "extra_versions", k, "default")
	}
}

func (i *Install) validateMethods(a *config.Accumulator) {
	if len(i.Methods) == 0 {
		if i.DefaultMethod != "" {
			a.AddCode("err_pval_default_method_needs_methods", nil, "default_method")
		}
		return
	}
	if i.DefaultMethod == "" {
		a.AddCode("err_pval_default_method_required", nil, "default_method")
	} else if _, ok := i.Methods[i.DefaultMethod]; !ok {
		a.AddCode("err_pval_default_method_undeclared", []any{i.DefaultMethod}, "default_method")
	}
	// Sort method names so the errors read the same on every run (map
	// iteration is randomised).
	names := slices.Sorted(maps.Keys(i.Methods))
	for _, name := range names {
		m := i.Methods[name]
		if !rxMethodName.MatchString(name) {
			a.AddCode("err_pval_method_name_pattern", []any{rxMethodName.String()}, "methods", name)
		}
		if m.Description == "" {
			a.AddCode("err_pval_field_required", nil, "methods", name, "description")
		}
	}
}
