// Package plugin owns the plugin.toml schema, its loader, and the volume
// helpers consumed by the dockerfile/compose generators.
package plugin

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"slices"
)

// Plugin mirrors the plugin.toml manifest under plugins/<id>/plugin.toml.
type Plugin struct {
	Metadata Metadata `toml:"metadata"`
	Apt      *Apt     `toml:"apt,omitempty"`
	Dnf      *Dnf     `toml:"dnf,omitempty"`
	Install  Install  `toml:"install"`
	Version  Version  `toml:"version"`
}

// Metadata mirrors plugin.toml [metadata].
type Metadata struct {
	Name        string `toml:"name"`
	Description string `toml:"description"`
	URL         string `toml:"url"`
	// Arches lists the architectures the plugin installs on. Nil (the key
	// absent) means every architecture in [AllArches].
	Arches []string `toml:"arches,omitempty"`
}

// Architecture names a plugin can declare in [metadata].arches, also the
// order [Plugin.ChecksumArches] returns them in.
const (
	ArchAMD64 = "amd64"
	ArchARM64 = "arm64"
)

// AllArches returns every architecture cocoon builds for.
func AllArches() []string { return []string{ArchAMD64, ArchARM64} }

// ChecksumArches returns the architectures whose $CHECKSUM_<ARCH> the
// plugin's install step verifies with: the declared [metadata].arches in
// [AllArches] order, or every architecture when none are declared.
func (p *Plugin) ChecksumArches() []string {
	if p.Metadata.Arches == nil {
		return AllArches()
	}
	out := make([]string, 0, len(p.Metadata.Arches))
	for _, a := range AllArches() {
		if slices.Contains(p.Metadata.Arches, a) {
			out = append(out, a)
		}
	}
	return out
}

// Apt mirrors plugin.toml [apt].
type Apt struct {
	Packages []string `toml:"packages"`
}

// Dnf mirrors plugin.toml [dnf]: what [apt] is to the apt images, for the dnf
// ones. An empty Packages states that the plugin needs none there.
type Dnf struct {
	Packages []string `toml:"packages"`
}

// Install mirrors plugin.toml [install].
//
// Methods and DefaultMethod are required for any plugin loaded via the
// public Load / LoadEnabledFromFS entry points: the loader's
// validateMethodScripts rejects an empty Methods map. Each declared method
// must have a matching install.<name>.sh on disk. ResolveMethod refuses a
// *Plugin built in code without them, so generation fails on one. The
// active method is selected at install time via the
// config file's [plugins.methods] map; absent overrides fall back
// to DefaultMethod.
type Install struct {
	RequiresRoot bool              `toml:"requires_root"`
	Env          map[string]string `toml:"env,omitempty"`
	// Path lists the directories the plugin adds to PATH. cocoon owns their
	// order: behind the image's PATH in ENV, in front in interactive shells.
	Path    []string `toml:"path,omitempty"`
	Volumes []string `toml:"volumes,omitempty"`
	// RefreshVolumes names the Volumes entries, or dirs right below them, whose
	// image-provided files docker-entrypoint.sh copies into the named volume
	// once per image build.
	RefreshVolumes []string                    `toml:"refresh_volumes,omitempty"`
	DefaultMethod  string                      `toml:"default_method,omitempty"`
	Methods        map[string]InstallMethod    `toml:"methods,omitempty"`
	ExtraVersions  map[string]ExtraVersionSpec `toml:"extra_versions,omitempty"`
}

// InstallMethod mirrors plugin.toml [install.methods.<name>]. The
// script file lives at <plugin-dir>/install.<name>.sh.
type InstallMethod struct {
	Description string `toml:"description"`
}

// ExtraVersionSpec mirrors plugin.toml [install.extra_versions.<key>].
// It declares one user-overridable subcomponent version: the config file
// can write `<key> = "..."` inside [plugins.options].<id> and the value
// is exported into the install script as the env variable named in Env.
// Default is used when the config-file override is absent. Env is always
// required; Default is required unless List is set (an empty Default would
// otherwise make the install script unstable across invocations).
//
// List marks the knob as a list of whitespace-free tokens rather than a
// single version string: the config file may then write an array
// (`<key> = ["a", "b"]`), which is joined with one space before it reaches
// Env, and Default may be empty to mean "nothing extra" (e.g. android-sdk's
// extra_packages).
type ExtraVersionSpec struct {
	Env     string `toml:"env"`
	Default string `toml:"default"`
	List    bool   `toml:"list,omitempty"`
}

// Verification methods for [version].verify.
const (
	// VerifyChecksum verifies downloads against $CHECKSUM_AMD64 /
	// $CHECKSUM_ARM64 recorded in cocoon.lock.
	VerifyChecksum = "checksum"
	// VerifyPGP verifies downloads in-script against a bundled signing
	// key; it takes no per-workspace checksum.
	VerifyPGP = "pgp"
)

// Version mirrors plugin.toml [version].
type Version struct {
	VersionCapable bool           `toml:"version_capable"`
	Verify         string         `toml:"verify,omitempty"`
	Source         *VersionSource `toml:"source,omitempty"`
	// UpstreamChecksum is set by a plugin whose [version.source] cannot
	// resolve a checksum but whose install script, when $CHECKSUM_<arch> is
	// empty, verifies the download against the checksum the upstream
	// publishes for the release and fails if it cannot get one. A pointer so
	// validation can tell an explicit false from an absent key.
	// LIMIT: one flag per plugin, not per method. Split it per method if a
	// plugin ever mixes a self-verifying method with a skipping one.
	UpstreamChecksum *bool `toml:"upstream_checksum,omitempty"`
	// SharedChecksum is set by a plugin whose install script downloads the
	// same file on every architecture, so one checksum verifies them all:
	// cocoon gen copies a lone $CHECKSUM_<arch> into the other.
	SharedChecksum *bool `toml:"shared_checksum,omitempty"`
}

// VerifiesUpstreamChecksum reports whether the plugin declared
// upstream_checksum = true.
func (v Version) VerifiesUpstreamChecksum() bool {
	return v.UpstreamChecksum != nil && *v.UpstreamChecksum
}

// SharesChecksum reports whether the plugin declared shared_checksum = true.
func (v Version) SharesChecksum() bool {
	return v.SharedChecksum != nil && *v.SharedChecksum
}

// VerifiesByChecksum reports whether the plugin's install script verifies
// downloads against $CHECKSUM_AMD64 / $CHECKSUM_ARM64 (recorded in
// cocoon.lock by `cocoon lock`). An empty Verify defaults to the checksum
// mechanism; VerifyPGP plugins verify in-script against a bundled signing
// key and take no checksum.
func (v Version) VerifiesByChecksum() bool {
	return v.Verify == "" || v.Verify == VerifyChecksum
}

// VersionSource declares how `cocoon lock` discovers the latest version of a
// version_capable plugin and where it fetches the per-arch SHA256 checksum.
// The two axes are independent: Latest answers "what is the newest version",
// Checksum answers "what is the SHA256 of the <version>/<arch> artifact". A
// plugin with no Source or no Latest cannot resolve "latest" (the user must pin
// an exact version), and one with no Source records no checksum. Checksum.AssetURL and the
// ManifestURL of a shasums-file may use ${version} and ${arch}
// placeholders, any other URL is used as written; ${arch} is substituted via the Arch map (e.g. node needs
// x64/arm64, just needs x86_64/aarch64). ${version} is always the clean
// version with no leading "v"; templates spell out a literal "v${version}"
// where the upstream tag carries one.
type VersionSource struct {
	Latest   LatestSpec        `toml:"latest"`
	Releases ReleasesSpec      `toml:"releases,omitempty"`
	Checksum ChecksumSpec      `toml:"checksum"`
	Arch     map[string]string `toml:"arch,omitempty"`
}

// ResolvesLatest reports whether `cocoon lock` can discover the newest version of
// the plugin: the source, which may be nil, declares [version.source.latest].
func (s *VersionSource) ResolvesLatest() bool {
	return s != nil && !reflect.ValueOf(s.Latest).IsZero() // the zero value is an absent table
}

// ResolvesChecksum reports whether `cocoon lock` can fetch a per-arch checksum
// for the plugin (any source kind but "none"). A nil source or a "none"
// checksum kind means it cannot.
func (s *VersionSource) ResolvesChecksum() bool {
	return s != nil && s.Checksum.Type != "" && s.Checksum.Type != ChecksumNone
}

// ChecksPin reports whether `cocoon lock` asks GitHub if a pinned version
// exists: the versions are GitHub releases, and there is no checksum to fetch,
// which would tell. Releases.Repo does not count, as such an upstream can offer a
// version days before its GitHub release.
func (s *VersionSource) ChecksPin() bool {
	return s != nil && !s.ResolvesChecksum() && s.Latest.Type == LatestGitHubRelease
}

// ChecksumSourceHash returns the SHA256 of where `cocoon lock` fetches the
// checksums from ([version.source.checksum] and [version.source.arch], and for
// github-asset the repository and tag prefix), or "" when the source resolves no
// checksum. cocoon.lock records it per entry, so an
// entry whose source changed since it was locked is stale. The digest is taken
// over a fixed JSON shape (empty values left out), not over the structs, so a
// field added to or renamed in them does not change every lock.
func (s *VersionSource) ChecksumSourceHash() string {
	if !s.ResolvesChecksum() {
		return ""
	}
	key := struct {
		Type        string            `json:"type"`
		AssetURL    string            `json:"asset_url,omitempty"`
		Suffix      string            `json:"suffix,omitempty"`
		ManifestURL string            `json:"manifest_url,omitempty"`
		AssetName   string            `json:"asset_name,omitempty"`
		Arch        map[string]string `json:"arch,omitempty"`
		Repo        string            `json:"repo,omitempty"`
		TagPrefix   string            `json:"tag_prefix,omitempty"`
		AssetPaths  []string          `json:"asset_paths,omitempty"`
		AssetField  string            `json:"asset_field,omitempty"`
		SumField    string            `json:"checksum_field,omitempty"`
	}{
		s.Checksum.Type, s.Checksum.AssetURL, s.Checksum.Suffix, s.Checksum.ManifestURL, s.Checksum.AssetName, s.Arch,
		"", "",
		s.Checksum.AssetPaths, s.Checksum.AssetField, s.Checksum.ChecksumField,
	}
	if s.Checksum.Type == ChecksumGitHubAsset {
		key.Repo, key.TagPrefix = s.Latest.Repo, s.Latest.StripPrefix
	}
	data, _ := json.Marshal(key) //nolint:errcheck // strings and a string map always marshal
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Latest-discovery kinds for [version.source.latest].type.
const (
	// LatestGitHubRelease reads tag_name from the GitHub releases/latest API
	// for Repo (e.g. "casey/just").
	LatestGitHubRelease = "github-release"
	// LatestText GETs URL and takes the first line (e.g. go.dev/VERSION).
	LatestText = "text"
	// LatestJSONField GETs URL, decodes JSON, and reads the dotted Field
	// (e.g. "version" of HashiCorp's releases API).
	LatestJSONField = "json-field"
	// LatestTab GETs a TSV index (Node's dist/index.tab); with LTSOnly it
	// takes the first row whose LTS column is non-"-".
	LatestTab = "tab"
	// LatestJSONList reads the list of a json-list Checksum. Among the objects
	// with both VersionField and ChannelField, at any depth, it takes the highest
	// version in one of Channels. The Checksum has one AssetPaths entry, which
	// gives the codename of a "<version>-<codename>" version.
	LatestJSONList = "json-list"
	// LatestSDKRepository GETs URL, the XML list of Android SDK packages, and
	// takes the version in the file name of the stable package whose path is
	// Field, such as "cmdline-tools;latest". Checksum.AssetURL tells where the
	// version is in the name. The older versions are the stable packages of the
	// same kind (the path up to ";"), dated by Last-Modified of their files.
	LatestSDKRepository = "sdk-repository"
)

// LatestSpec mirrors [version.source.latest].
type LatestSpec struct {
	Type        string `toml:"type"`
	URL         string `toml:"url,omitempty"`
	Repo        string `toml:"repo,omitempty"`
	StripPrefix string `toml:"strip_prefix,omitempty"`
	Field       string `toml:"field,omitempty"`
	LTSOnly     bool   `toml:"lts_only,omitempty"`

	VersionField string   `toml:"version_field,omitempty"`
	ChannelField string   `toml:"channel_field,omitempty"`
	Channels     []string `toml:"channels,omitempty"`
	// DateField is when a release of a LatestJSONList was published, such as
	// "December 7, 2026" or "2026-12-10T23:52:27Z". It is read only under [lockfile].min_release_age_days.
	DateField string `toml:"date_field,omitempty"`
}

// ReleasesSpec mirrors [version.source.releases]: where to read which versions
// there are and when they were published, for a Latest that gives only the newest
// version (text and json-field). It is read only under
// [lockfile].min_release_age_days. One of Repo and ListURL is set.
type ReleasesSpec struct {
	// Repo is a GitHub repository; the tag of a release is StripPrefix followed
	// by the version.
	Repo string `toml:"repo,omitempty"`
	// ListURL is a JSON document with every version as a string, at any depth,
	// between StripPrefix and StripSuffix. A version was published when its files
	// at Checksum.AssetURL last changed (Last-Modified).
	ListURL     string `toml:"list_url,omitempty"`
	StripPrefix string `toml:"strip_prefix,omitempty"`
	StripSuffix string `toml:"strip_suffix,omitempty"`
}

// Checksum-fetch kinds for [version.source.checksum].type.
const (
	// ChecksumNone records no checksum (pgp plugins, or | bash installers
	// whose per-arch artifact hash cocoon cannot fetch independently).
	ChecksumNone = "none"
	// ChecksumSidecar GETs AssetURL+Suffix; the body is a bare hash
	// (e.g. go's .sha256 sidecar).
	ChecksumSidecar = "sidecar"
	// ChecksumShasumsFile GETs ManifestURL (one SHASUMS-style file) and finds
	// the line whose filename field matches AssetName.
	ChecksumShasumsFile = "shasums-file"
	// ChecksumGitHubAsset reads the SHA256 the GitHub Releases API reports for
	// the asset named AssetName. The repository and the tag come from a
	// github-release Latest: Repo, and StripPrefix followed by the version.
	ChecksumGitHubAsset = "github-asset"
	// ChecksumDownload is for a file whose upstream publishes no SHA256
	// anywhere: `cocoon lock --download` computes it from the file at AssetURL.
	ChecksumDownload = "download"
	// ChecksumJSONList GETs ManifestURL (one JSON document listing every release)
	// and takes ChecksumField of the first object whose AssetField is, or ends in
	// "/" and, one of AssetPaths.
	ChecksumJSONList = "json-list"
)

// ChecksumSpec mirrors [version.source.checksum].
type ChecksumSpec struct {
	Type        string `toml:"type"`
	AssetURL    string `toml:"asset_url,omitempty"`
	Suffix      string `toml:"suffix,omitempty"`
	ManifestURL string `toml:"manifest_url,omitempty"`
	AssetName   string `toml:"asset_name,omitempty"`
	// AssetPaths may also use ${version_before_dash} and ${version_after_dash},
	// the parts of a "<version>-<codename>" pin around its first "-".
	AssetPaths    []string `toml:"asset_paths,omitempty"`
	AssetField    string   `toml:"asset_field,omitempty"`
	ChecksumField string   `toml:"checksum_field,omitempty"`
}
