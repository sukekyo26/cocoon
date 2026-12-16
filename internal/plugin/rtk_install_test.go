package plugin_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/generate/stubtest"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// rtkFakeCurl logs each URL it is asked for, answers the releases/latest
// lookup with v1.3.0 and, unless FAKE_CURL_FAIL is set, writes FAKE_TARBALL
// or FAKE_SUMS to its -o target.
const rtkFakeCurl = `#!/usr/bin/env bash
out="" url=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift 2; continue ;;
    https://*) url="$1" ;;
  esac
  shift
done
echo "$url" >>"$CURL_LOG"
case "$url" in
  */releases/latest) printf '%s' "https://github.com/rtk-ai/rtk/releases/tag/v1.3.0"; exit 0 ;;
esac
[ -z "${FAKE_CURL_FAIL:-}" ] || exit 99
case "$url" in
  *.tar.gz) cp "$FAKE_TARBALL" "$out" ;;
  *checksums.txt) cp "$FAKE_SUMS" "$out" ;;
esac
`

type rtkRun struct {
	exit   int
	stderr string
	urls   []string
	home   string
	tmp    string
}

// runRTKScript runs catalog/rtk/install.<method>.sh with fake dpkg and curl
// on PATH. It runs a copy that writes to the run's own tmp instead of /tmp,
// which another go test process on the machine may be using, and fails if the
// rewrite would miss a path.
func runRTKScript(t *testing.T, method, arch string, env map[string]string) rtkRun {
	t.Helper()
	bin, home, tmp := t.TempDir(), t.TempDir(), t.TempDir()
	stubtest.Write(t, bin, map[string]string{"dpkg": "#!/bin/sh\necho " + arch + "\n", "curl": rtkFakeCurl})
	curlLog := filepath.Join(home, "curl.log")
	src := filepath.Join(repoRoot(t), "internal", "plugin", "catalog", "rtk", "install."+method+".sh")
	body, err := os.ReadFile(src) //nolint:gosec // repo-internal script
	require.NoError(t, err)
	hits := strings.Count(string(body), "/tmp/")
	require.Equalf(t, strings.Count(string(body), "/tmp"), hits, "%s has a /tmp path the rewrite misses", src)
	if method == "binary" {
		require.NotZerof(t, hits, "%s has no /tmp/ path to rewrite", src)
	}
	script := filepath.Join(t.TempDir(), filepath.Base(src))
	require.NoError(t, os.WriteFile(script, []byte(strings.ReplaceAll(string(body), "/tmp/", tmp+"/")), 0o600)) //nolint:gosec // test temp file
	cmd := exec.CommandContext(t.Context(), "bash", script)                                                     //nolint:gosec // copy of a repo-internal script
	cmd.Env = []string{
		"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + home, "CURL_LOG=" + curlLog,
		"COCOON_INSTALL_METHOD=" + method, "PIN=", "CHECKSUM_AMD64=", "CHECKSUM_ARM64=",
	}
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err = cmd.Run()
	r := rtkRun{stderr: stderr.String(), home: home, tmp: tmp}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		r.exit = exit.ExitCode()
	default:
		t.Fatalf("run %s: %v", src, err)
	}
	if body, rerr := os.ReadFile(curlLog); rerr == nil { //nolint:gosec // test temp file
		r.urls = strings.Fields(string(body))
	}
	return r
}

func rtkRefusal(version, arch, minVersion string) string {
	return "rtk: version " + version + " has no static (musl) build for " + arch + "; rtk publishes one from " + minVersion + ", " +
		"and its glibc build needs glibc 2.39, newer than Debian 12 and Ubuntu 22.04 ship.\n" +
		"rtk: pin rtk=" + minVersion + " or later. If cocoon.lock holds this version for rtk or rtk=latest, " +
		"delete rtk's [[plugins]] entry in cocoon.lock and run `cocoon lock`.\n"
}

// rtkTarball returns the tarball name the lock records a checksum for, so
// the script and [version.source.arch] are checked against each other.
func rtkTarball(t *testing.T, arch string) string {
	t.Helper()
	p, err := plugin.Load(filepath.Join(repoRoot(t), "internal", "plugin", "catalog", "rtk", "plugin.toml"))
	require.NoError(t, err)
	target, ok := p.Version.Source.Arch[arch]
	require.Truef(t, ok, "rtk plugin.toml has no [version.source.arch] %s", arch)
	return "rtk-" + target + ".tar.gz"
}

// TestRTKRefusesVersionsWithoutMuslBuild pins that both methods stop a
// version older than the arch's first upstream musl build (amd64 0.23.0,
// arm64 1.2.0) before any download, with the same message, and let every
// other version through, latest included.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestRTKRefusesVersionsWithoutMuslBuild(t *testing.T) {
	minVersion := map[string]string{"amd64": "0.23.0", "arm64": "1.2.0"}
	cases := []struct {
		method, arch, pin string
		refuse            bool
	}{
		{"binary", "arm64", "0.42.4", true},
		{"binary", "arm64", "1.1.9", true},
		{"binary", "arm64", "1.2", true},
		{"binary", "arm64", "1.2.0", false},
		{"binary", "arm64", "1.10.0", false},
		{"binary", "arm64", "v1.2.0", false},
		{"binary", "arm64", "", false},
		{"binary", "amd64", "0.9.0", true},
		{"binary", "amd64", "0.22.2", true},
		{"binary", "amd64", "0.23", true},
		{"binary", "amd64", "0.23.0", false},
		{"binary", "amd64", "0.42.4", false},
		{"binary", "amd64", "", false},
		{"installer", "arm64", "0.42.4", true},
		{"installer", "arm64", "1.1.9", true},
		{"installer", "arm64", "1.2", true},
		{"installer", "arm64", "1.2.0", false},
		{"installer", "arm64", "1.10.0", false},
		{"installer", "arm64", "", false},
		{"installer", "amd64", "0.9.0", true},
		{"installer", "amd64", "0.22.2", true},
		{"installer", "amd64", "0.23", true},
		{"installer", "amd64", "0.23.0", false},
		{"installer", "amd64", "0.42.4", false},
		{"installer", "amd64", "", false},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%s/%s/%q", tc.method, tc.arch, tc.pin), func(t *testing.T) {
			r := runRTKScript(t, tc.method, tc.arch, map[string]string{"PIN": tc.pin, "FAKE_CURL_FAIL": "1"})
			require.NotZero(t, r.exit)
			if tc.refuse {
				require.Equal(t, 1, r.exit)
				require.Equal(t, rtkRefusal(tc.pin, tc.arch, minVersion[tc.arch]), r.stderr)
				require.Empty(t, r.urls, "refused before any download")
				return
			}
			require.NotEmpty(t, r.urls, "went on to download")
			if tc.method == "binary" {
				version := tc.pin
				if version == "" {
					version = "1.3.0"
				}
				tarballURL := r.urls[len(r.urls)-1]
				require.Truef(t, strings.HasSuffix(tarballURL, "/v"+version+"/"+rtkTarball(t, tc.arch)), "url %s", tarballURL)
			}
		})
	}
}

// writeRTKTarball writes a tarball holding the named files at its root
// (rtk executable, the rest 0644) and returns its path and sha256.
func writeRTKTarball(t *testing.T, dir string, names ...string) (string, string) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte("#!/bin/sh\n")
	for _, name := range names {
		mode := int64(0o644)
		if name == "rtk" {
			mode = 0o755
		}
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(body))}))
		_, err := tw.Write(body)
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	path := filepath.Join(dir, strings.Join(names, "_")+".tar.gz")
	require.NoError(t, os.WriteFile(path, buf.Bytes(), 0o600))
	sum := sha256.Sum256(buf.Bytes())
	return path, hex.EncodeToString(sum[:])
}

// TestRTKChecksumMismatchHint pins that only a mismatch against the arm64
// checksum cocoon passed in (possibly a glibc-build value from an older
// cocoon.lock) adds the hint, and that a match still installs.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestRTKChecksumMismatchHint(t *testing.T) {
	dir := t.TempDir()
	tarball, sum := writeRTKTarball(t, dir, "rtk")
	wrong := strings.Repeat("0", 64)
	hint := "rtk: if cocoon.lock was written before rtk moved to the static (musl) build on arm64"
	cases := []struct {
		name, arch, checksumVar, checksum, sums string
		exit                                    int
		hint                                    bool
	}{
		{name: "arm64-passed-mismatch", arch: "arm64", checksumVar: "CHECKSUM_ARM64", checksum: wrong, exit: 1, hint: true},
		{name: "amd64-passed-mismatch", arch: "amd64", checksumVar: "CHECKSUM_AMD64", checksum: wrong, exit: 1},
		{name: "arm64-manifest-mismatch", arch: "arm64", sums: wrong, exit: 1},
		{name: "arm64-passed-match", arch: "arm64", checksumVar: "CHECKSUM_ARM64", checksum: sum},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			name := rtkTarball(t, tc.arch)
			sums := filepath.Join(t.TempDir(), "checksums.txt")
			require.NoError(t, os.WriteFile(sums, []byte(tc.sums+"  "+name+"\n"), 0o600))
			env := map[string]string{"PIN": "1.3.0", "FAKE_TARBALL": tarball, "FAKE_SUMS": sums}
			if tc.checksumVar != "" {
				env[tc.checksumVar] = tc.checksum
			}
			r := runRTKScript(t, "binary", tc.arch, env)
			require.Equalf(t, tc.exit, r.exit, "stderr: %s", r.stderr)
			require.Equal(t, tc.hint, strings.Contains(r.stderr, hint), "stderr: %s", r.stderr)
			if tc.hint {
				require.Contains(t, r.stderr, "rtk: "+filepath.Join(r.tmp, name)+" does not match the arm64 checksum cocoon passed in.\n")
			}
		})
	}
}

// TestRTKBinaryInstallsOnlyTheBinary pins that the binary method puts only
// rtk in ~/.local/bin, whether the tarball carries LICENSE files (1.0.0 on)
// or rtk alone, and stops without placing files when rtk is missing.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestRTKBinaryInstallsOnlyTheBinary(t *testing.T) {
	cases := []struct {
		name    string
		members []string
		ok      bool
	}{
		{"with-licenses", []string{"rtk", "LICENSE", "LICENSE-ENGINE"}, true},
		{"rtk-only", []string{"rtk"}, true},
		{"no-rtk", []string{"LICENSE", "LICENSE-ENGINE"}, false},
	}
	for _, arch := range []string{"amd64", "arm64"} {
		for _, tc := range cases {
			t.Run(arch+"/"+tc.name, func(t *testing.T) {
				tarball, sum := writeRTKTarball(t, t.TempDir(), tc.members...)
				name := rtkTarball(t, arch)
				sums := filepath.Join(t.TempDir(), "checksums.txt")
				require.NoError(t, os.WriteFile(sums, []byte(sum+"  "+name+"\n"), 0o600))
				r := runRTKScript(t, "binary", arch, map[string]string{"PIN": "1.3.0", "FAKE_TARBALL": tarball, "FAKE_SUMS": sums})
				entries, err := os.ReadDir(filepath.Join(r.home, ".local", "bin"))
				require.NoError(t, err)
				if !tc.ok {
					require.NotZero(t, r.exit)
					require.Empty(t, entries)
					return
				}
				require.Zerof(t, r.exit, "stderr: %s", r.stderr)
				require.Len(t, entries, 1)
				require.Equal(t, "rtk", entries[0].Name())
				info, err := entries[0].Info()
				require.NoError(t, err)
				require.Equal(t, os.FileMode(0o755), info.Mode().Perm())
			})
		}
	}
}
