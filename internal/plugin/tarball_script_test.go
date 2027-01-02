package plugin_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/generate/stubtest"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// releaseFakeCurl logs each URL it is asked for, answers the releases/latest
// lookup with v1.3.0 and, unless FAKE_CURL_FAIL is set, writes FAKE_TARBALL
// or FAKE_SUMS to its -o target. FAKE_SUMS answers only a URL that ends in its
// own file name; every other file fails as a 404.
const releaseFakeCurl = `#!/usr/bin/env bash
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
  */releases/latest) printf '%s' "${url%latest}tag/v1.3.0"; exit 0 ;;
esac
[ -z "${FAKE_CURL_FAIL:-}" ] || exit 99
case "$url" in
  *.tar.gz) src="${FAKE_TARBALL:-}" ;;
  */"${FAKE_SUMS##*/}") src="$FAKE_SUMS" ;;
  *) src="" ;;
esac
[ -n "$src" ] || exit 22
cp "$src" "$out"
`

type scriptRun struct {
	exit   int
	stderr string
	urls   []string
	home   string
	tmp    string
}

// scriptWithTmp returns a copy of catalog/<id>/install.<method>.sh that writes
// to tmp instead of /tmp, which another go test process on the machine may be
// using, and fails if the rewrite would miss a path. A script that runs mktemp
// needs TMPDIR as well.
func scriptWithTmp(t *testing.T, id, method, tmp string) string {
	t.Helper()
	src := filepath.Join(repoRoot(t), "internal", "plugin", "catalog", id, "install."+method+".sh")
	body, err := os.ReadFile(src)
	require.NoError(t, err)
	// fnm's rc line has this one, which the script itself does not write to.
	// codex's own ~/.codex/tmp is not the system's /tmp.
	paths := strings.NewReplacer("XDG_RUNTIME_DIR=/tmp ", "", "/.codex/tmp\"", "").Replace(string(body))
	require.Equalf(t, strings.Count(paths, "/tmp"), strings.Count(paths, "/tmp/"),
		"%s has a /tmp path the rewrite misses", src)
	script := filepath.Join(t.TempDir(), filepath.Base(src))
	require.NoError(t, os.WriteFile(script, []byte(strings.ReplaceAll(string(body), "/tmp/", tmp+"/")), 0o600)) //nolint:gosec // test temp file
	return script
}

// fakeUname returns a uname stub whose -m names the CPU as Linux does: x86_64
// for amd64, aarch64 for arm64, and any other arch as given.
func fakeUname(arch string) string {
	machine := arch
	switch arch {
	case "amd64":
		machine = "x86_64"
	case "arm64":
		machine = "aarch64"
	}
	return "#!/bin/sh\n[ \"$*\" = -m ] || exit 64\necho " + machine + "\n"
}

// runTarballScript runs catalog/<id>/install.<method>.sh with releaseFakeCurl.
func runTarballScript(t *testing.T, id, method, arch string, env map[string]string) scriptRun {
	t.Helper()
	return runCatalogScript(t, id, method, arch, map[string]string{"curl": releaseFakeCurl}, env)
}

// runCatalogScript runs scriptWithTmp's copy with a fake uname and stubs, a
// curl among them, on PATH.
func runCatalogScript(t *testing.T, id, method, arch string, stubs, env map[string]string) scriptRun {
	t.Helper()
	bin, home, tmp := t.TempDir(), t.TempDir(), t.TempDir()
	stubtest.Write(t, bin, map[string]string{"uname": fakeUname(arch)})
	stubtest.Write(t, bin, stubs)
	curlLog := filepath.Join(home, "curl.log")
	script := scriptWithTmp(t, id, method, tmp)
	cmd := exec.CommandContext(t.Context(), "bash", script)
	cmd.Env = []string{
		"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + home, "TMPDIR=" + tmp, "CURL_LOG=" + curlLog,
		"COCOON_INSTALL_METHOD=" + method, "PIN=", "CHECKSUM_AMD64=", "CHECKSUM_ARM64=",
	}
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	r := scriptRun{stderr: stderr.String(), home: home, tmp: tmp}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		r.exit = exit.ExitCode()
	default:
		t.Fatalf("run %s: %v", script, err)
	}
	if body, rerr := os.ReadFile(curlLog); rerr == nil {
		r.urls = strings.Fields(string(body))
	}
	return r
}

// releaseTarball returns the tarball name the lock records a checksum for, so
// the script and [version.source] are checked against each other.
func releaseTarball(t *testing.T, id, arch string) string {
	t.Helper()
	p, err := plugin.Load(filepath.Join(repoRoot(t), "internal", "plugin", "catalog", id, "plugin.toml"))
	require.NoError(t, err)
	target, ok := p.Version.Source.Arch[arch]
	require.Truef(t, ok, "%s plugin.toml has no [version.source.arch] %s", id, arch)
	name := p.Version.Source.Checksum.AssetName
	require.Containsf(t, name, "${arch}", "%s asset_name", id)
	return strings.ReplaceAll(name, "${arch}", target)
}

// writeTarball writes a tarball holding the named files at its root (exe
// executable, the rest 0644) and returns its path and sha256.
func writeTarball(t *testing.T, dir, exe string, names ...string) (string, string) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte("#!/bin/sh\n")
	for _, name := range names {
		mode := int64(0o644)
		if name == exe {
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
