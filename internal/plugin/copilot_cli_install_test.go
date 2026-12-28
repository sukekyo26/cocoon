package plugin_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestCopilotCLIInstallsOnlyVerified pins that copilot is placed only after
// its tarball matched a checksum: the one cocoon passed in, without asking for
// SHA256SUMS.txt, else the one SHA256SUMS.txt lists. Everything else stops
// with nothing placed, a SHA256SUMS.txt that cannot be fetched included.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestCopilotCLIInstallsOnlyVerified(t *testing.T) {
	const release = "https://github.com/github/copilot-cli/releases/download/v1.3.0/"
	tarball, sum := writeTarball(t, t.TempDir(), "copilot", "copilot")
	wrong := strings.Repeat("0", 64)
	cases := []struct {
		name, pin, passed string
		sums              string // the SHA256SUMS.txt body, NAME being the tarball; "" = 404
		stderr            string // "" = installs
	}{
		{name: "manifest-match", pin: "1.3.0", sums: sum + "  NAME\n"},
		{name: "latest-manifest-match", sums: sum + "  NAME\n"},
		{name: "manifest-binary-marker", pin: "1.3.0", sums: wrong + "  other.tar.gz\n" + sum + " *NAME\n"},
		{name: "manifest-mismatch", pin: "1.3.0", sums: wrong + "  NAME\n", stderr: "did NOT match"},
		{name: "manifest-without-tarball", pin: "1.3.0", sums: sum + "  other.tar.gz\n", stderr: "copilot-cli: NAME not found in SHA256SUMS.txt\n"},
		{
			name: "manifest-404", pin: "1.3.0",
			stderr: "copilot-cli: could not download " + release + "SHA256SUMS.txt, so NAME cannot be verified.\n" +
				"copilot-cli: if the network failed, build again. Versions older than 0.0.370 have no SHA256SUMS.txt: " +
				"pin copilot-cli=0.0.370 or later.\n",
		},
		{name: "passed-match", pin: "1.3.0", passed: sum},
		{name: "passed-mismatch", pin: "1.3.0", passed: wrong, sums: sum + "  NAME\n", stderr: "did NOT match"},
	}
	for arch, checksumVar := range map[string]string{"amd64": "CHECKSUM_AMD64", "arm64": "CHECKSUM_ARM64"} {
		name := releaseTarball(t, "copilot-cli", arch)
		for _, tc := range cases {
			t.Run(arch+"/"+tc.name, func(t *testing.T) {
				env := map[string]string{"LC_ALL": "C", "PIN": tc.pin, "FAKE_TARBALL": tarball, checksumVar: tc.passed}
				if tc.sums != "" {
					sums := filepath.Join(t.TempDir(), "SHA256SUMS.txt")
					require.NoError(t, os.WriteFile(sums, []byte(strings.ReplaceAll(tc.sums, "NAME", name)), 0o600))
					env["FAKE_SUMS"] = sums
				}
				r := runTarballScript(t, "copilot-cli", "binary", arch, env)

				var urls []string
				if tc.pin == "" {
					urls = append(urls, "https://github.com/github/copilot-cli/releases/latest")
				}
				urls = append(urls, release+name)
				if tc.passed == "" {
					urls = append(urls, release+"SHA256SUMS.txt")
				}
				require.Equal(t, urls, r.urls)

				placed := filepath.Join(r.home, ".local", "bin", "copilot")
				if tc.stderr != "" {
					require.Equalf(t, 1, r.exit, "stderr: %s", r.stderr)
					require.Contains(t, r.stderr, strings.ReplaceAll(tc.stderr, "NAME", name))
					require.NoFileExists(t, placed)
					return
				}
				require.Zerof(t, r.exit, "stderr: %s", r.stderr)
				info, err := os.Stat(placed)
				require.NoError(t, err)
				require.Equal(t, os.FileMode(0o755), info.Mode().Perm())
			})
		}
	}
}

// TestCopilotCLIRefusesOtherArches pins that an architecture upstream has no
// build for stops before any download instead of getting the amd64 build.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestCopilotCLIRefusesOtherArches(t *testing.T) {
	r := runTarballScript(t, "copilot-cli", "binary", "armhf", map[string]string{"PIN": "1.3.0"})
	require.Equal(t, 1, r.exit)
	require.Equal(t, "copilot-cli: unsupported architecture: armhf\n", r.stderr)
	require.Empty(t, r.urls)
}
