package plugin_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func rtkRefusal(version, arch, minVersion string) string {
	return "rtk: version " + version + " has no static (musl) build for " + arch + "; rtk publishes one from " + minVersion + ", " +
		"and its glibc build needs glibc 2.39, newer than Debian 12 and Ubuntu 22.04 ship.\n" +
		"rtk: pin rtk=" + minVersion + " or later. If cocoon.lock holds this version for rtk, " +
		"delete rtk's [[plugins]] entry in cocoon.lock and run `cocoon lock`.\n"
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
			r := runTarballScript(t, "rtk", tc.method, tc.arch, map[string]string{"PIN": tc.pin, "FAKE_CURL_FAIL": "1"})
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
				require.Truef(t, strings.HasSuffix(tarballURL, "/v"+version+"/"+releaseTarball(t, "rtk", tc.arch)), "url %s", tarballURL)
			}
		})
	}
}

// TestRTKChecksumMismatchHint pins that only a mismatch against the arm64
// checksum cocoon passed in (possibly a glibc-build value from an older
// cocoon.lock) adds the hint, and that a match still installs.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestRTKChecksumMismatchHint(t *testing.T) {
	dir := t.TempDir()
	tarball, sum := writeTarball(t, dir, "rtk", "rtk")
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
			name := releaseTarball(t, "rtk", tc.arch)
			sums := filepath.Join(t.TempDir(), "checksums.txt")
			require.NoError(t, os.WriteFile(sums, []byte(tc.sums+"  "+name+"\n"), 0o600))
			env := map[string]string{"PIN": "1.3.0", "FAKE_TARBALL": tarball, "FAKE_SUMS": sums}
			if tc.checksumVar != "" {
				env[tc.checksumVar] = tc.checksum
			}
			r := runTarballScript(t, "rtk", "binary", tc.arch, env)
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
				tarball, sum := writeTarball(t, t.TempDir(), "rtk", tc.members...)
				name := releaseTarball(t, "rtk", arch)
				sums := filepath.Join(t.TempDir(), "checksums.txt")
				require.NoError(t, os.WriteFile(sums, []byte(sum+"  "+name+"\n"), 0o600))
				r := runTarballScript(t, "rtk", "binary", arch, map[string]string{"PIN": "1.3.0", "FAKE_TARBALL": tarball, "FAKE_SUMS": sums})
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
