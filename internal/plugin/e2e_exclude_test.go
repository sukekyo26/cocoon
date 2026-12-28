package plugin_test

import (
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/e2edata"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// The e2e data files shared with docker-roundtrip.sh, plugin-e2e-detect.sh
// and plugin-e2e.yml.
// Relative to this package dir (the go test cwd) the repo root is two
// levels up.
const (
	arm64ExcludePath     = "../../e2e/arm64-exclude.txt"
	arm64PinOnlyPath     = "../../e2e/arm64-pin-only.txt"
	pluginE2EExcludePath = "../../e2e/plugin-e2e-exclude.txt"
	dockerRoundtripPath  = "../../e2e/docker-roundtrip.sh"
)

// catalogIDs enumerates the embedded catalog's top-level plugin ids.
func catalogIDs(t *testing.T) map[string]bool {
	t.Helper()
	catalogFS, err := plugin.CatalogFS()
	require.NoError(t, err)
	entries, err := fs.ReadDir(catalogFS, ".")
	require.NoError(t, err)
	ids := make(map[string]bool, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			ids[e.Name()] = true
		}
	}
	return ids
}

// e2eExcludeLists are the shared exclude files: arm64-exclude.txt drops
// arm64-unsafe plugins from arm64 e2e (plugin-e2e-detect.sh's arm64 matrix and
// docker-roundtrip.sh arm64-full); arm64-pin-only.txt drops the arm64 latest
// run of plugins whose latest does not install on arm64;
// plugin-e2e-exclude.txt drops too-heavy plugins from the automatic runs
// plugin-e2e-detect.sh picks.
var e2eExcludeLists = []string{arm64ExcludePath, arm64PinOnlyPath, pluginE2EExcludePath}

// TestE2EExcludeIDsExist guards that every id in each exclude file is a real
// embedded catalog plugin, so a renamed/removed plugin cannot leave a stale
// exclude that silently drops a different plugin from e2e.
func TestE2EExcludeIDsExist(t *testing.T) {
	t.Parallel()
	ids := catalogIDs(t)
	require.NotEmpty(t, ids, "embedded catalog enumerated empty")
	for _, path := range e2eExcludeLists {
		exclude := e2edata.IDs(t, path)
		for _, id := range exclude {
			require.Truef(t, ids[id], "%s id %q is not a catalog plugin", path, id)
		}
	}
}

// TestE2EExcludeNoDuplicates guards each exclude file against duplicate ids
// that would mask a typo.
func TestE2EExcludeNoDuplicates(t *testing.T) {
	t.Parallel()
	for _, path := range e2eExcludeLists {
		seen := make(map[string]bool)
		for _, id := range e2edata.IDs(t, path) {
			require.Falsef(t, seen[id], "duplicate id %q in %s", id, path)
			seen[id] = true
		}
	}
}

// TestArm64ExcludeMatchesAmd64OnlyPlugins guards that arm64-exclude.txt lists
// exactly the catalog plugins whose [metadata].arches leaves out arm64, so the
// two places that say "amd64 only" cannot drift and a plugin that installs on
// arm64 cannot be left out of its e2e.
func TestArm64ExcludeMatchesAmd64OnlyPlugins(t *testing.T) {
	t.Parallel()
	catalogFS, err := plugin.CatalogFS()
	require.NoError(t, err)
	ids := slices.Sorted(maps.Keys(catalogIDs(t)))
	plugins, err := plugin.LoadEnabledFromFS(catalogFS, ids, "", "")
	require.NoError(t, err)
	require.Len(t, plugins, len(ids))
	excluded := e2edata.IDs(t, arm64ExcludePath)
	for _, id := range ids {
		if slices.Contains(plugins[id].ChecksumArches(), plugin.ArchARM64) {
			require.NotContainsf(t, excluded, id,
				"%s installs on arm64; remove it from %s, or set [metadata].arches = [\"amd64\"] if it does not", id, arm64ExcludePath)
		} else {
			require.Containsf(t, excluded, id,
				"%s declares no arm64 in [metadata].arches; add it to %s", id, arm64ExcludePath)
		}
	}
}

// TestArm64PinOnlyIDsArePinned guards that every plugin plugin-e2e.yml builds
// only pinned on arm64 has a pin in pin_entries; without one its "pinned"
// run floats to latest, which these plugins cannot install on arm64.
func TestArm64PinOnlyIDsArePinned(t *testing.T) {
	t.Parallel()
	pinned := make(map[string]bool)
	for _, pin := range e2edata.PinEntries(t, dockerRoundtripPath) {
		id, _, _ := strings.Cut(pin, "=")
		pinned[id] = true
	}
	for _, id := range e2edata.IDs(t, arm64PinOnlyPath) {
		require.Truef(t, pinned[id], "%s lists %q, which has no pin in %s pin_entries", arm64PinOnlyPath, id, dockerRoundtripPath)
	}
}
