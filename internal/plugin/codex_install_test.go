package plugin_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// fakeCodex answers doctor as codex does: it knows OpenAI's layout by the real
// path it runs from, exits 1 without a sign-in and leaves ~/.codex/tmp behind.
const fakeCodex = `#!/bin/sh
mkdir -p "$HOME/.codex/tmp"
action="manual or unknown"
case "$(readlink -f "$0")" in
  "$(readlink -f "$HOME")"/.codex/packages/standalone/releases/*/bin/codex) action="standalone installer" ;;
esac
printf '{\n  "update action": "%s",\n}\n' "$action"
exit 1
`

// writeCodexPackage returns the path and the sha256 of a release package whose
// bin/codex is body.
func writeCodexPackage(t *testing.T, body string) (string, string) {
	t.Helper()
	src, out := t.TempDir(), filepath.Join(t.TempDir(), "codex.tar.gz")
	require.NoError(t, os.MkdirAll(filepath.Join(src, "bin"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(src, "bin", "codex"), []byte(body), 0o755)) //nolint:gosec // an executable
	b, err := exec.CommandContext(t.Context(), "tar", "-czf", out, "-C", src, "bin").CombinedOutput()
	require.NoError(t, err, string(b))
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	sum := sha256.Sum256(data)
	return out, hex.EncodeToString(sum[:])
}

const codexUpdateWarning = "does not see itself as installed by OpenAI's installer"

// TestCodexInstallLayout pins the layout codex update needs, for a pinned
// version checked by cocoon.lock's checksum and for the latest one checked by
// the release's own list, and that the script's run of codex leaves no files.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestCodexInstallLayout(t *testing.T) {
	tarball, sum := writeCodexPackage(t, fakeCodex)
	curl := strings.Replace(releaseFakeCurl, "tag/v1.3.0", "tag/rust-v1.3.0", 1)
	targets := map[string]string{"amd64": "x86_64-unknown-linux-musl", "arm64": "aarch64-unknown-linux-musl"}
	for arch, target := range targets {
		for _, pin := range []string{"0.180.0", ""} {
			t.Run(arch+"/"+pin, func(t *testing.T) {
				version := pin
				env := map[string]string{"PIN": pin, "FAKE_TARBALL": tarball}
				if pin == "" {
					version = "1.3.0"
					sums := filepath.Join(t.TempDir(), "codex-package_SHA256SUMS")
					list := strings.Repeat("0", 64) + "  other.tar.gz\n" + sum + "  " + releaseTarball(t, "codex", arch) + "\n"
					require.NoError(t, os.WriteFile(sums, []byte(list), 0o600))
					env["FAKE_SUMS"] = sums
				} else {
					env["CHECKSUM_"+strings.ToUpper(arch)] = sum
				}
				r := runCatalogScript(t, "codex", "archive", arch, map[string]string{"curl": curl}, env)
				require.Zero(t, r.exit, r.stderr)
				require.NotContains(t, r.stderr, codexUpdateWarning)
				require.Contains(t, r.urls,
					"https://github.com/openai/codex/releases/download/rust-v"+version+"/"+releaseTarball(t, "codex", arch))

				standalone := filepath.Join(r.home, ".codex", "packages", "standalone")
				release := filepath.Join(standalone, "releases", version+"-"+target)
				for link, want := range map[string]string{
					filepath.Join(standalone, "current"):            release,
					filepath.Join(r.home, ".local", "bin", "codex"): filepath.Join(standalone, "current", "bin", "codex"),
					filepath.Join(release, "codex"):                 "bin/codex",
				} {
					got, err := os.Readlink(link)
					require.NoError(t, err)
					require.Equal(t, want, got)
				}
				require.NoDirExists(t, filepath.Join(r.home, ".codex", "tmp"))
				left, err := os.ReadDir(r.tmp)
				require.NoError(t, err)
				require.Empty(t, left)
			})
		}
	}
}

// TestCodexInstallStops pins that nothing is unpacked from a package that does
// not match its checksum, is not in the release's list or is not there, and
// that the message says what to do.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestCodexInstallStops(t *testing.T) {
	tarball, _ := writeCodexPackage(t, fakeCodex)
	wrong := strings.Repeat("0", 64)
	cases := []struct {
		name, arch, checksum, sums, tarball, stderr string
	}{
		{name: "lock-checksum-differs", arch: "amd64", checksum: wrong, tarball: tarball, stderr: "did NOT match"},
		{name: "list-checksum-differs", arch: "amd64", sums: wrong + "  codex-package-x86_64-unknown-linux-musl.tar.gz\n", tarball: tarball, stderr: "did NOT match"},
		{name: "not-in-list", arch: "amd64", sums: wrong + "  codex-package-x86_64-unknown-linux-musl.tar.gz.sig\n", tarball: tarball, stderr: "not found in codex-package_SHA256SUMS"},
		{name: "no-package", arch: "amd64", checksum: wrong, stderr: "the package exists from 0.133.0 on"},
		{name: "unknown-cpu", arch: "riscv64", tarball: tarball, stderr: "unsupported architecture: riscv64"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sums := filepath.Join(t.TempDir(), "codex-package_SHA256SUMS")
			require.NoError(t, os.WriteFile(sums, []byte(tc.sums), 0o600))
			r := runTarballScript(t, "codex", "archive", tc.arch, map[string]string{
				"PIN": "0.180.0", "CHECKSUM_AMD64": tc.checksum, "FAKE_TARBALL": tc.tarball, "FAKE_SUMS": sums, "LC_ALL": "C",
			})
			require.NotZero(t, r.exit)
			require.Contains(t, r.stderr, tc.stderr)
			require.NoDirExists(t, filepath.Join(r.home, ".codex"))
			require.NoDirExists(t, filepath.Join(r.home, ".local"))
		})
	}
}

// TestCodexInstallWarnsWhenUpdateWouldNotWork pins that a codex that does not
// know the layout, or cannot say, warns and still installs.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestCodexInstallWarnsWhenUpdateWouldNotWork(t *testing.T) {
	for name, body := range map[string]string{
		"other-answer": "#!/bin/sh\necho '\"update action\": \"manual or unknown\"'\n",
		"no-answer":    "#!/bin/sh\nexit 1\n",
	} {
		t.Run(name, func(t *testing.T) {
			tarball, sum := writeCodexPackage(t, body)
			r := runTarballScript(t, "codex", "archive", "amd64",
				map[string]string{"PIN": "0.180.0", "CHECKSUM_AMD64": sum, "FAKE_TARBALL": tarball})
			require.Zero(t, r.exit, r.stderr)
			require.Contains(t, r.stderr, "WARNING: codex 0.180.0 "+codexUpdateWarning)
			require.FileExists(t, filepath.Join(r.home, ".local", "bin", "codex"))
		})
	}
}
