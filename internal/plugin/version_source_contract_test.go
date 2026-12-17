package plugin_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// noLatestPlugins are version_capable plugins that intentionally ship no
// [version.source.latest] because their upstream exposes no machine-readable "latest"
// cocoon can resolve to a reproducible version: aws-cli's download URL is an
// unversioned alias, android-sdk's build number is only in the SDK repository
// XML (no [version.source.latest] type reads it), android-studio's version/codename
// are only on an HTML page, flutter keys releases by commit hash, and zig's only floating key is the
// rolling "master" dev build. `cocoon lock` does not error on "latest" for
// these — it skips them (records no lock entry) and `cocoon gen` installs the
// latest at build time, non-reproducibly (warned by UnlockedLatestPlugins).
// Their install scripts must resolve the latest from an empty $PIN. Pin an
// exact version to make them reproducible.
var noLatestPlugins = map[string]bool{
	"aws-cli":        true,
	"android-sdk":    true,
	"android-studio": true,
	"flutter":        true,
	"zig":            true,
}

// noReleaseDatePlugins resolve a latest whose publication date cocoon cannot
// read yet, so under [lockfile].min_release_age_days `cocoon lock` stops.
var noReleaseDatePlugins = map[string]bool{"go": true, "dart": true}

// TestCatalog_VersionSourceCoverage asserts that every version_capable catalog
// plugin either declares a valid [version.source] with a latest (so `cocoon
// lock` can resolve "latest" + checksums) or is in noLatestPlugins. This is
// the lockstep guard that a new version_capable plugin cannot silently ship
// without a resolution path.
func TestCatalog_VersionSourceCoverage(t *testing.T) {
	t.Parallel()
	entries, err := os.ReadDir("catalog")
	require.NoError(t, err)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		id := e.Name()
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join("catalog", id, "plugin.toml")
			data, rerr := os.ReadFile(path)
			require.NoError(t, rerr)
			// Strict-decode exactly as production plugin loading does
			// (config.StrictUnmarshal rejects unknown fields), so a misspelled
			// key in a catalog plugin.toml fails this contract instead of being
			// silently ignored here but rejected at runtime.
			var p plugin.Plugin
			require.NoError(t, config.StrictUnmarshal(path, data, &p))

			switch {
			case !p.Version.VersionCapable:
				require.Nil(t, p.Version.Source, "%s is not version_capable but declares [version.source]", id)
			default:
				require.Equalf(t, !noLatestPlugins[id], p.Version.Source.ResolvesLatest(),
					"version_capable plugin %q must declare [version.source.latest] or be in noLatestPlugins, not both", id)
				if src := p.Version.Source; src.ResolvesLatest() {
					dated := src.Latest.Type == plugin.LatestGitHubRelease || src.Latest.Type == plugin.LatestTab ||
						src.Releases.Repo != ""
					require.Equalf(t, !noReleaseDatePlugins[id], dated,
						"plugin %q must tell when a version was published ([version.source.releases]) or be in noReleaseDatePlugins, not both", id)
				}
				// p.Validate covers the source schema (kinds, https URLs, arch map).
				require.NoErrorf(t, p.Validate(path), "%s [version.source] is invalid", id)
			}
		})
	}
}
