package gencli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
)

// startDevcontainerKeys writes a cocoon.toml ending in extra in a fresh project
// with an isolated HOME, and returns the project directory.
func startDevcontainerKeys(t *testing.T, extra string) string {
	t.Helper()
	work := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	pinEnglish(t)
	t.Chdir(work)
	body := minimalWorkspaceTOML + "\n[code_workspace]\nfolders = [{ path = \".\" }]\n" + extra
	require.NoError(t, os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(body), 0o600))
	return work
}

// TestGen_DevcontainerRefusedKeys pins that gen, gen --check and gen workspace
// stop on each refused [devcontainer] key, before writing anything.
//
//nolint:paralleltest // startDevcontainerKeys uses t.Setenv + t.Chdir
func TestGen_DevcontainerRefusedKeys(t *testing.T) {
	cases := []struct{ name, extra, want string }{
		{"settings", "\n[devcontainer.customizations.settings]\n", "as devcontainer.customizations.vscode.settings."},
		{"extensions", "\n[devcontainer.customizations]\nextensions = [\"a.b\"]\n", "as devcontainer.customizations.vscode.extensions."},
		{"devPort", "\n[devcontainer.customizations]\ndevPort = 1\n", "as devcontainer.customizations.vscode.devPort."},
		{"mcp", "\n[devcontainer.customizations.mcp]\n", "as devcontainer.customizations.vscode.mcp."},
		{"image", "\n[devcontainer]\nimage = \"node:22\"\n", "use image and image_version in [container]"},
		{"build", "\n[devcontainer.build]\ntarget = \"dev\"\n", "in [dockerfile]"},
		{"dockerFile", "\n[devcontainer]\ndockerFile = \"Dockerfile\"\n", "in [dockerfile]"},
	}
	for _, tc := range cases {
		for _, args := range [][]string{nil, {"--check"}, {"workspace"}} {
			t.Run(strings.Join(append([]string{tc.name, "gen"}, args...), " "), func(t *testing.T) {
				work := startDevcontainerKeys(t, tc.extra)
				_, _, err := runGenArgs(t, args...)
				require.ErrorIs(t, err, clihelpers.ErrFailure)
				require.Contains(t, err.Error(), tc.want)
				entries, readErr := os.ReadDir(work)
				require.NoError(t, readErr)
				require.Len(t, entries, 1, "wrote files although the config file is refused")
			})
		}
	}
}

// TestGen_DevcontainerKeyWarnings pins that gen warns and still writes, that
// gen --check warns too, and that gen workspace, which writes no
// devcontainer.json, does not.
//
//nolint:paralleltest // startDevcontainerKeys uses t.Setenv + t.Chdir
func TestGen_DevcontainerKeyWarnings(t *testing.T) {
	work := startDevcontainerKeys(t, "\n[devcontainer]\nforwardPort = [3000]\nrunArgs = []\nsettings = {}\n")
	wants := []string{
		"devcontainer.forwardPort is not a devcontainer.json key that cocoon knows (did you mean \"forwardPorts\"?)",
		"devcontainer.runArgs has no effect",
		"Move it to devcontainer.customizations.vscode.settings.",
	}
	for _, args := range [][]string{nil, {"--check"}} {
		_, stderr, err := runGenArgs(t, args...)
		require.NoError(t, err)
		for _, want := range wants {
			require.Equal(t, 1, strings.Count(stderr, want), "%v: %q in\n%s", args, want, stderr)
		}
	}
	data, err := os.ReadFile(devPath(work, "devcontainer.json"))
	require.NoError(t, err)
	require.Contains(t, string(data), "\"forwardPort\"")

	_, stderr, err := runGenArgs(t, "workspace")
	require.NoError(t, err)
	require.NotContains(t, stderr, "devcontainer.")
}
