package plugin_test

import (
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/plugin"
)

// The e2e data files shared with docker-roundtrip.sh / plugin-e2e.yml.
// Relative to this package dir (the go test cwd) the repo root is two
// levels up.
const (
	arm64ExcludePath     = "../../e2e/arm64-exclude.txt"
	arm64PinOnlyPath     = "../../e2e/arm64-pin-only.txt"
	pluginE2EExcludePath = "../../e2e/plugin-e2e-exclude.txt"
	dockerRoundtripPath  = "../../e2e/docker-roundtrip.sh"
)

// readE2EIDList parses a shared id list the same way the shell consumers
// do: one plugin id per line, skipping blanks and #-comments. The TrimSpace
// mirrors the scripts' trimming reader — keep them in lockstep so a stray
// surrounding space can't pass this guard yet fail to match at runtime.
// CRLF is rejected: TrimSpace would drop the '\r', but the shell's default
// IFS keeps it and the id never matches.
func readE2EIDList(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NotContainsf(t, string(data), "\r", "%s has CRLF line endings; save it with LF", path)
	var ids []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		ids = append(ids, line)
	}
	return ids
}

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
// arm64-unsafe plugins from arm64 e2e (plugin-e2e.yml's arm64 matrix and
// docker-roundtrip.sh arm64-full); arm64-pin-only.txt drops the arm64 latest
// run of plugins whose latest does not install on arm64;
// plugin-e2e-exclude.txt drops too-heavy plugins from plugin-e2e.yml's
// automatic runs.
//
//nolint:gochecknoglobals // table shared by the guards below.
var e2eExcludeLists = []string{arm64ExcludePath, arm64PinOnlyPath, pluginE2EExcludePath}

// TestE2EExcludeIDsExist guards that every id in each exclude file is a real
// embedded catalog plugin, so a renamed/removed plugin cannot leave a stale
// exclude that silently drops a different plugin from e2e.
func TestE2EExcludeIDsExist(t *testing.T) {
	t.Parallel()
	ids := catalogIDs(t)
	require.NotEmpty(t, ids, "embedded catalog enumerated empty")
	for _, path := range e2eExcludeLists {
		exclude := readE2EIDList(t, path)
		require.NotEmptyf(t, exclude, "%s parsed empty — path or format drift", path)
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
		for _, id := range readE2EIDList(t, path) {
			require.Falsef(t, seen[id], "duplicate id %q in %s", id, path)
			seen[id] = true
		}
	}
}

// TestArm64ExcludeCoversAmd64OnlyPlugins guards that every catalog plugin
// whose [metadata].arches leaves out arm64 is also in arm64-exclude.txt, so
// the two places that say "amd64 only" cannot drift. The reverse does not
// hold: some listed plugins support arm64 but are excluded for other reasons.
func TestArm64ExcludeCoversAmd64OnlyPlugins(t *testing.T) {
	t.Parallel()
	catalogFS, err := plugin.CatalogFS()
	require.NoError(t, err)
	ids := slices.Sorted(maps.Keys(catalogIDs(t)))
	plugins, err := plugin.LoadEnabledFromFS(catalogFS, ids, nil, "")
	require.NoError(t, err)
	require.Len(t, plugins, len(ids))
	excluded := readE2EIDList(t, arm64ExcludePath)
	for _, id := range ids {
		if !slices.Contains(plugins[id].ChecksumArches(), plugin.ArchARM64) {
			require.Containsf(t, excluded, id,
				"%s declares no arm64 in [metadata].arches; add it to %s", id, arm64ExcludePath)
		}
	}
}

// pinEntryIDs reads the plugin ids of docker-roundtrip.sh's pin_entries array.
func pinEntryIDs(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(dockerRoundtripPath)
	require.NoError(t, err)
	_, rest, found := strings.Cut(string(data), "\npin_entries=(\n")
	require.Truef(t, found, "%s has no pin_entries=( array", dockerRoundtripPath)
	body, _, found := strings.Cut(rest, "\n)\n")
	require.Truef(t, found, "%s pin_entries array is not closed", dockerRoundtripPath)
	var ids []string
	for line := range strings.SplitSeq(body, "\n") {
		id, _, _ := strings.Cut(strings.TrimSpace(line), "=")
		if id != "" && !strings.HasPrefix(id, "#") {
			ids = append(ids, id)
		}
	}
	return ids
}

// TestArm64PinOnlyIDsArePinned guards that every plugin plugin-e2e.yml builds
// only pinned on arm64 has a pin in pin_entries; without one its "pinned"
// run floats to latest, which these plugins cannot install on arm64.
func TestArm64PinOnlyIDsArePinned(t *testing.T) {
	t.Parallel()
	pinned := pinEntryIDs(t)
	require.NotEmpty(t, pinned, "pin_entries parsed empty — format drift")
	for _, id := range readE2EIDList(t, arm64PinOnlyPath) {
		require.Containsf(t, pinned, id, "%s lists %q, which has no pin in %s pin_entries", arm64PinOnlyPath, id, dockerRoundtripPath)
	}
}
