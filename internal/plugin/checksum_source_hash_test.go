package plugin_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/plugin"
)

func sidecarSource() *plugin.VersionSource {
	return &plugin.VersionSource{
		Latest: plugin.LatestSpec{Type: "text", URL: "https://example.test/VERSION"},
		Checksum: plugin.ChecksumSpec{
			Type: "sidecar", AssetURL: "https://dl.example.test/x-${version}-${arch}.tgz", Suffix: ".sha256",
		},
		Arch: map[string]string{"amd64": "amd64", "arm64": "arm64"},
	}
}

// TestChecksumSourceHash_ChangesWithWhereChecksumsComeFrom pins which edits of
// [version.source] make a lock entry stale: every [version.source.checksum]
// field and every [version.source.arch] token, but not [version.source.latest]
// (it picks the version, not where that version's checksum is fetched).
func TestChecksumSourceHash_ChangesWithWhereChecksumsComeFrom(t *testing.T) {
	t.Parallel()
	base := sidecarSource().ChecksumSourceHash()
	require.Len(t, base, 64)
	cases := []struct {
		name    string
		mutate  func(s *plugin.VersionSource)
		changes bool
	}{
		{name: "type", mutate: func(s *plugin.VersionSource) { s.Checksum.Type = "shasums-file" }, changes: true},
		{name: "asset_url", mutate: func(s *plugin.VersionSource) { s.Checksum.AssetURL += "-X" }, changes: true},
		{name: "suffix", mutate: func(s *plugin.VersionSource) { s.Checksum.Suffix = ".sha256sum" }, changes: true},
		{name: "manifest_url", mutate: func(s *plugin.VersionSource) { s.Checksum.ManifestURL = "https://x.test/SHASUMS" }, changes: true},
		{name: "asset_name", mutate: func(s *plugin.VersionSource) { s.Checksum.AssetName = "x.tgz" }, changes: true},
		{name: "asset_paths", mutate: func(s *plugin.VersionSource) { s.Checksum.AssetPaths = []string{"x.tgz"} }, changes: true},
		{name: "asset_field", mutate: func(s *plugin.VersionSource) { s.Checksum.AssetField = "link" }, changes: true},
		{name: "checksum_field", mutate: func(s *plugin.VersionSource) { s.Checksum.ChecksumField = "sum" }, changes: true},
		{name: "arch_token", mutate: func(s *plugin.VersionSource) { s.Arch["arm64"] = "arm64v8" }, changes: true},
		{name: "arch_dropped", mutate: func(s *plugin.VersionSource) { delete(s.Arch, "arm64") }, changes: true},
		{name: "latest_url", mutate: func(s *plugin.VersionSource) { s.Latest.URL += "?m=text" }},
		{name: "latest_type", mutate: func(s *plugin.VersionSource) { s.Latest = plugin.LatestSpec{Type: "github-release", Repo: "a/b"} }},
		{name: "latest_channels", mutate: func(s *plugin.VersionSource) { s.Latest.Channels = []string{"Release"} }},
		{name: "strip_prefix", mutate: func(s *plugin.VersionSource) { s.Latest.StripPrefix = "v" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := sidecarSource()
			tc.mutate(s)
			if tc.changes {
				require.NotEqual(t, base, s.ChecksumSourceHash())
			} else {
				require.Equal(t, base, s.ChecksumSourceHash())
			}
		})
	}
}

// TestChecksumSourceHash_GitHubAssetCoversTheRelease pins that for github-asset
// the repository and the tag prefix, which name the release, count too.
func TestChecksumSourceHash_GitHubAssetCoversTheRelease(t *testing.T) {
	t.Parallel()
	src := func(repo, prefix string) string {
		return (&plugin.VersionSource{
			Latest:   plugin.LatestSpec{Type: "github-release", Repo: repo, StripPrefix: prefix},
			Checksum: plugin.ChecksumSpec{Type: "github-asset", AssetName: "x"},
		}).ChecksumSourceHash()
	}
	base := src("a/b", "v")
	require.Len(t, base, 64)
	require.Equal(t, base, src("a/b", "v"))
	require.NotEqual(t, base, src("a/c", "v"))
	require.NotEqual(t, base, src("a/b", ""))
}

// TestChecksumSourceHash_EmptyWhenNoChecksum pins "" for a source that fetches
// no checksum, so such an entry records none and an entry that recorded one is
// stale once its plugin stops fetching it.
func TestChecksumSourceHash_EmptyWhenNoChecksum(t *testing.T) {
	t.Parallel()
	var none *plugin.VersionSource
	require.Empty(t, none.ChecksumSourceHash(), "nil source")
	s := sidecarSource()
	s.Checksum = plugin.ChecksumSpec{Type: plugin.ChecksumNone}
	require.Empty(t, s.ChecksumSourceHash(), "type none")
	s.Checksum = plugin.ChecksumSpec{}
	require.Empty(t, s.ChecksumSourceHash(), "no checksum table")
}

// TestChecksumSourceHash_NoArchTableEqualsEmpty pins that the digest is over the
// declared values with empty ones left out: an absent [version.source.arch] and
// an empty one are the same source.
func TestChecksumSourceHash_NoArchTableEqualsEmpty(t *testing.T) {
	t.Parallel()
	a, b := sidecarSource(), sidecarSource()
	a.Arch = nil
	b.Arch = map[string]string{}
	require.Equal(t, a.ChecksumSourceHash(), b.ChecksumSourceHash())
}

// TestChecksumSourceHash_PinnedForCatalogGo pins the digest of the embedded go
// plugin, so a change of the digest's input shape (which would make every
// committed cocoon.lock stale) cannot land unnoticed.
func TestChecksumSourceHash_PinnedForCatalogGo(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join("catalog", "go", "plugin.toml"))
	require.NoError(t, err)
	var p plugin.Plugin
	require.NoError(t, toml.Unmarshal(data, &p))
	require.Equal(t, "8df836f70d01b81ff152fa3e3b9cbfdc38169275a2b67b37dd160831ec5ed5e8", p.Version.Source.ChecksumSourceHash())
}
