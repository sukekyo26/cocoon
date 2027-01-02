package plugin_test

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	plugincli "github.com/sukekyo26/cocoon/internal/cli/plugin"
	"github.com/sukekyo26/cocoon/internal/generate/stubtest"
)

// archLine is how an install script finds the CPU architecture. uname is on
// every image, dpkg only on Debian and Ubuntu.
const archLine = `ARCH="$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')"`

// requireArchFromUname fails if script uses dpkg, or calls uname other than in
// archLine. It returns whether the script has archLine.
func requireArchFromUname(t *testing.T, name, script string) bool {
	t.Helper()
	require.NotContainsf(t, script, "dpkg", "%s: only install.apt.sh may use dpkg; find the CPU with %s", name, archLine)
	uses := strings.Count(script, archLine)
	require.Equalf(t, uses, strings.Count(script, "uname"), "%s: call uname only as %s", name, archLine)
	return uses > 0
}

// TestInstallScriptsFindArchWithUname pins that every catalog script other than
// install.apt.sh finds the CPU architecture with archLine.
func TestInstallScriptsFindArchWithUname(t *testing.T) {
	t.Parallel()
	scripts, err := filepath.Glob(filepath.Join(repoRoot(t), "internal", "plugin", "catalog", "*", "install*.sh"))
	require.NoError(t, err)
	found := 0
	for _, s := range scripts {
		if filepath.Base(s) == "install.apt.sh" {
			continue
		}
		b, err := os.ReadFile(s)
		require.NoError(t, err)
		if requireArchFromUname(t, s, string(b)) {
			found++
		}
	}
	require.NotZero(t, found)
}

// TestScaffoldFindsArchWithUname is TestInstallScriptsFindArchWithUname for the
// cocoon plugin scaffold templates that pick a file by architecture.
func TestScaffoldFindsArchWithUname(t *testing.T) {
	t.Parallel()
	for _, method := range []string{"binary", "archive"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			cmd := plugincli.NewCommand(io.Discard, io.Discard)
			cmd.SetArgs([]string{
				"scaffold", "demo", "--plugins-dir", dir, "--name", "Demo", "--description", "Demo plugin",
				"--url", "https://example.com", "--non-interactive", "--template", method, "--version-capable",
			})
			require.NoError(t, cmd.Execute())
			b, err := os.ReadFile(filepath.Join(dir, "demo", "install."+method+".sh"))
			require.NoError(t, err)
			require.True(t, requireArchFromUname(t, method, string(b)))
		})
	}
}

// TestArchLine pins the names archLine gives: those of dpkg on amd64 and arm64,
// and the machine name on any other CPU.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestArchLine(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64", "armv7l", "riscv64"} {
		t.Run(arch, func(t *testing.T) {
			bin := t.TempDir()
			stubtest.Write(t, bin, map[string]string{"uname": fakeUname(arch)})
			cmd := exec.CommandContext(t.Context(), "bash", "-c", archLine+"\necho \"$ARCH\"")
			cmd.Env = []string{"PATH=" + bin + ":" + os.Getenv("PATH")}
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, string(out))
			require.Equal(t, arch+"\n", string(out))
		})
	}
}

// TestInstallScriptsRefuseOtherArches pins that an architecture upstream has no
// build for stops before any download instead of getting the amd64 build.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestInstallScriptsRefuseOtherArches(t *testing.T) {
	flutter := func(arch string) string {
		return "ERROR: Flutter does not publish official Linux/" + arch + " builds.\n" +
			"       Re-run the container under 'docker --platform linux/amd64'\n" +
			"       (Docker Desktop does this automatically on Apple Silicon).\n"
	}
	androidStudio := func(arch string) string {
		return "ERROR: Android Studio for Linux is x86_64 only (this image is " + arch + ").\n" +
			"       Remove android-studio from [plugins].enable on this architecture.\n"
	}
	cases := []struct {
		id, method, arch, stderr string
	}{
		{"android-studio", "archive", "arm64", androidStudio("arm64")},
		{"android-studio", "archive", "armv7l", androidStudio("armv7l")},
		{"antigravity-cli", "binary", "armv7l", "antigravity-cli: unsupported architecture: armv7l\n"},
		{"ast-grep", "binary", "armv7l", "ast-grep: unsupported architecture: armv7l\n"},
		{"betterleaks", "binary", "armv7l", "betterleaks: unsupported architecture: armv7l\n"},
		{"cocoon", "binary", "armv7l", "cocoon plugin: unsupported architecture 'armv7l' — releases have linux-amd64 and linux-arm64 only\n"},
		{"copilot-cli", "binary", "armv7l", "copilot-cli: unsupported architecture: armv7l\n"},
		{"flutter", "archive", "arm64", flutter("arm64")},
		{"flutter", "archive", "armv7l", flutter("armv7l")},
		{"fnm", "binary", "armv7l", "fnm: unsupported architecture: armv7l\n"},
		{"rtk", "binary", "armv7l", "rtk: unsupported architecture: armv7l\n"},
		{"rtk", "installer", "armv7l", "rtk: unsupported architecture: armv7l\n"},
	}
	for _, tc := range cases {
		t.Run(tc.id+"/"+tc.method+"/"+tc.arch, func(t *testing.T) {
			r := runTarballScript(t, tc.id, tc.method, tc.arch, map[string]string{"PIN": "1.3.0"})
			require.Equal(t, 1, r.exit)
			require.Equal(t, tc.stderr, r.stderr)
			require.Empty(t, r.urls)
		})
	}
}
