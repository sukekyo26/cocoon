//nolint:testpackage // uses the internal seedProject / swapFetcher helpers.
package lockcli

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
)

// TestLock_CheckRefusesNameCase pins that lock --check reports a cocoon.lock
// whose [[plugins]] is spelled [[Plugins]] as malformed, naming the fix,
// instead of reading it as the same table.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_CheckRefusesNameCase(t *testing.T) {
	t.Setenv("WORKSPACE_LANG", "en")
	lockPath := seedProject(t, `"demo"`, map[string]string{"demo": demoPluginTOML})
	swapFetcher(t, demoFetcher())
	_, err := runLockCmd(t)
	require.NoError(t, err)
	body, err := os.ReadFile(lockPath) //nolint:gosec // test path under t.TempDir
	require.NoError(t, err)
	require.Contains(t, string(body), "[[plugins]]")
	//nolint:gosec // test path under t.TempDir
	require.NoError(t, os.WriteFile(lockPath, []byte(strings.Replace(string(body), "[[plugins]]", "[[Plugins]]", 1)), 0o600))

	out, err := runLockCmd(t, "--check")
	require.ErrorIs(t, err, clihelpers.ErrUsage, "out=%s", out)
	require.Contains(t, errOrOut(err, out), "names are case-sensitive: write \"plugins\"")
}
