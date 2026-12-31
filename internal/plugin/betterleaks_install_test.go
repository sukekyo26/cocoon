package plugin_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestBetterleaksStopsUnverified pins that a tarball with no matching checksum
// stops before it is unpacked. tar is a stub: the real one would write to
// /usr/local/bin if the check were lost.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestBetterleaksStopsUnverified(t *testing.T) {
	const release = "https://github.com/betterleaks/betterleaks/releases/download/v1.3.0/"
	tarball, sum := writeTarball(t, t.TempDir(), "betterleaks", "betterleaks")
	name := strings.ReplaceAll(releaseTarball(t, "betterleaks", "amd64"), "${version}", "1.3.0")
	otherArch := strings.ReplaceAll(releaseTarball(t, "betterleaks", "arm64"), "${version}", "1.3.0")
	sums := filepath.Join(t.TempDir(), "checksums.txt")
	require.NoError(t, os.WriteFile(sums, []byte(sum+"  "+otherArch+"\n"), 0o600))
	stubs := map[string]string{"curl": releaseFakeCurl, "tar": "#!/bin/sh\necho unpacked >&2\nexit 99\n"}
	cases := []struct {
		name, passed, stderr string
		urls                 []string
	}{
		{"passed-mismatch", strings.Repeat("0", 64), "did NOT match", []string{release + name}},
		{"manifest-without-asset", "", "betterleaks: " + name + " not found in checksums file\n", []string{release + name, release + "checksums.txt"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := runCatalogScript(t, "betterleaks", "binary", "amd64", stubs, map[string]string{
				"PIN": "1.3.0", "FAKE_TARBALL": tarball, "FAKE_SUMS": sums, "CHECKSUM_AMD64": tc.passed,
			})
			require.Equalf(t, 1, r.exit, "stderr: %s", r.stderr)
			require.Contains(t, r.stderr, tc.stderr)
			require.NotContains(t, r.stderr, "unpacked")
			require.Equal(t, tc.urls, r.urls)
		})
	}
}
