package plugin_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// runVerifyStep runs a catalog install script as arch with fake dpkg, curl
// (succeeds without writing anything) and sha256sum (logs what it is asked to
// check, then fails so set -e stops the script before it touches anything
// else). It returns the sha256sum input.
func runVerifyStep(t *testing.T, id, arch string, env ...string) string {
	t.Helper()
	bin, home := t.TempDir(), t.TempDir()
	shaLog := filepath.Join(home, "sha256sum.log")
	fakes := map[string]string{
		"dpkg":      "#!/bin/sh\necho " + arch + "\n",
		"curl":      "#!/bin/sh\nexit 0\n",
		"sha256sum": "#!/bin/sh\ncat >>\"$SHA_LOG\"\nexit 1\n",
	}
	for name, body := range fakes {
		require.NoError(t, os.WriteFile(filepath.Join(bin, name), []byte(body), 0o700)) //nolint:gosec // test fake must be executable
	}
	script := filepath.Join(repoRoot(t), "internal", "plugin", "catalog", id, "install.archive.sh")
	cmd := exec.CommandContext(t.Context(), "bash", script) //nolint:gosec // repo-internal script
	cmd.Env = append([]string{"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + home, "SHA_LOG=" + shaLog}, env...)
	out, err := cmd.CombinedOutput()
	require.Error(t, err, "the fake sha256sum must stop the script; output:\n%s", out)
	body, err := os.ReadFile(shaLog) //nolint:gosec // test temp file
	require.NoError(t, err, "sha256sum never ran; output:\n%s", out)
	return string(body)
}

// TestSharedChecksumScriptsVerifyWithOwnArch pins that the install scripts of
// the shared_checksum plugins verify with their own architecture's
// $CHECKSUM_<ARCH>: cocoon gen fills both, so the script must not pick the
// other one.
func TestSharedChecksumScriptsVerifyWithOwnArch(t *testing.T) {
	t.Parallel()
	amd64, arm64 := strings.Repeat("a", 64), strings.Repeat("b", 64)
	sums := []string{"CHECKSUM_AMD64=" + amd64, "CHECKSUM_ARM64=" + arm64}
	cases := []struct {
		id, file string
		env      []string
	}{
		{"android-sdk", "/tmp/android-cmdline-tools.zip", []string{
			"COCOON_INSTALL_METHOD=archive", "PIN=14742923",
			"ANDROID_SDK_API_LEVEL=35", "ANDROID_SDK_BUILD_TOOLS=35.0.0", "ANDROID_SDK_EXTRA_PACKAGES=",
		}},
		{"nerd-fonts", "/tmp/Meslo.tar.xz", []string{"COCOON_INSTALL_METHOD=archive", "PIN=3.5.1"}},
	}
	for _, tc := range cases {
		for arch, want := range map[string]string{"amd64": amd64, "arm64": arm64} {
			t.Run(tc.id+"/"+arch, func(t *testing.T) {
				t.Parallel()
				got := runVerifyStep(t, tc.id, arch, append(append([]string{}, tc.env...), sums...)...)
				require.Equal(t, want+"  "+tc.file+"\n", got)
			})
		}
	}
}
