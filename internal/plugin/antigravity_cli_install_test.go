package plugin_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestAntigravityCLIInstall pins that agy is placed when its tarball matches
// the checksum cocoon passed in, is not when it differs, and that a build with
// no checksum warns. The latest tag goes into the URL as it is: upstream's
// have no "v" to strip.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestAntigravityCLIInstall(t *testing.T) {
	const repo = "https://github.com/google-antigravity/antigravity-cli/releases/"
	const skipped = "SHA256 verification skipped for Antigravity CLI"
	tarball, sum := writeTarball(t, t.TempDir(), "antigravity", "antigravity")
	cases := []struct {
		name, pin, passed string
		stderr            string
		placed            bool
	}{
		{name: "match", pin: "1.3.0", passed: sum, placed: true},
		{name: "mismatch", pin: "1.3.0", passed: strings.Repeat("0", 64), stderr: "did NOT match"},
		{name: "latest-without-checksum", stderr: skipped, placed: true},
	}
	for arch, checksumVar := range map[string]string{"amd64": "CHECKSUM_AMD64", "arm64": "CHECKSUM_ARM64"} {
		name := releaseTarball(t, "antigravity-cli", arch)
		for _, tc := range cases {
			t.Run(arch+"/"+tc.name, func(t *testing.T) {
				r := runTarballScript(t, "antigravity-cli", "binary", arch, map[string]string{
					"LC_ALL": "C", "PIN": tc.pin, "FAKE_TARBALL": tarball, checksumVar: tc.passed,
				})
				urls := []string{repo + "download/1.3.0/" + name}
				if tc.pin == "" {
					urls = []string{repo + "latest", repo + "download/v1.3.0/" + name}
				}
				require.Equal(t, urls, r.urls)
				require.Contains(t, r.stderr, tc.stderr)
				agy := filepath.Join(r.home, ".local", "bin", "agy")
				if !tc.placed {
					require.Equal(t, 1, r.exit)
					require.NoFileExists(t, agy)
					return
				}
				require.Zerof(t, r.exit, "stderr: %s", r.stderr)
				if tc.stderr == "" {
					require.NotContains(t, r.stderr, skipped)
				}
				info, err := os.Stat(agy)
				require.NoError(t, err)
				require.Equal(t, os.FileMode(0o755), info.Mode().Perm())
			})
		}
	}
}
