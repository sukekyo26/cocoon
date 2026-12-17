package e2escript_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/plugin"
)

const (
	lockResolvePath = "e2e/lock-resolve.sh"
	roundtripPath   = "e2e/docker-roundtrip.sh"
	catalogPath     = "internal/plugin/catalog"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Join(filepath.Dir(thisFile), "..", "..")
}

// runLockResolve runs the lock-resolve.sh under root and returns its exit code
// and combined output. cocoon is the COCOON it gets.
func runLockResolve(t *testing.T, root, cocoon string, args ...string) (int, string) {
	t.Helper()
	argv := append([]string{filepath.Join(root, lockResolvePath)}, args...)
	cmd := exec.CommandContext(t.Context(), "bash", argv...)
	cmd.Env = []string{"COCOON=" + cocoon, "TMPDIR=" + t.TempDir(), "PATH=" + os.Getenv("PATH")}
	out, err := combinedOutput(cmd)
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, string(out)
	case errors.As(err, &exit):
		return exit.ExitCode(), string(out)
	default:
		t.Fatalf("run lock-resolve.sh: %v", err)
		return 0, ""
	}
}

// lockResolveTree copies lock-resolve.sh into a new root, next to a
// docker-roundtrip.sh of the given body and a catalog of manifests by id.
func lockResolveTree(t *testing.T, roundtrip string, manifests map[string]string) string {
	t.Helper()
	script, err := os.ReadFile(filepath.Join(repoRoot(t), lockResolvePath))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{lockResolvePath: string(script), roundtripPath: roundtrip}
	for id, body := range manifests {
		files[filepath.Join(catalogPath, id, "plugin.toml")] = body
	}
	root := t.TempDir()
	for name, body := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// TestLockResolve_ListMatchesCatalog checks the shell's reading of the catalog
// against the manifests as cocoon loads them, so a new plugin cannot be left
// out, and one without a latest cannot come without a pinned version.
func TestLockResolve_ListMatchesCatalog(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	exit, out := runLockResolve(t, root, "", "--list")
	if exit != 0 {
		t.Fatalf("--list: exit = %d\n%s", exit, out)
	}
	var got []string
	for line := range strings.Lines(out) {
		spec, flag, _ := strings.Cut(strings.TrimSpace(line), " ")
		id, version, _ := strings.Cut(spec, "=")
		kind := "pinned"
		switch version {
		case "latest":
			kind = version
		case "":
			t.Errorf("--list gives %s no version", id)
		}
		got = append(got, strings.TrimSpace(id+" "+kind+" "+flag))
	}

	manifests, err := filepath.Glob(filepath.Join(root, catalogPath, "*", "plugin.toml"))
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, path := range manifests {
		p, err := plugin.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		src := p.Version.Source
		if src == nil || (!src.ResolvesLatest() && src.Checksum.Type == "") {
			continue
		}
		entry := filepath.Base(filepath.Dir(path)) + " pinned"
		if src.ResolvesLatest() {
			entry = filepath.Base(filepath.Dir(path)) + " latest"
		}
		if src.Checksum.Type == plugin.ChecksumDownload {
			entry += " --download"
		}
		want = append(want, entry)
	}
	if len(want) == 0 {
		t.Fatal("no catalog plugin declares a version source")
	}
	if !slices.Equal(got, want) {
		t.Errorf("--list = %q\nwant %q", got, want)
	}
}

const (
	latestManifest = "[version]\nversion_capable = true\n[version.source.latest]\ntype = \"text\"\n" +
		"[version.source.checksum]\ntype = \"sidecar\"\n"
	noneManifest     = "[version.source.latest]\ntype = \"text\"\n[version.source.checksum]\ntype = \"none\"\n"
	downloadManifest = "# No [version.source.latest]: not listed\n[version.source.checksum]\ntype = \"download\"\n[metadata]\n"
	listManifest     = "[version.source.checksum]\n# why\ntype = \"json-list\"\n"
	fakePins         = "x=1\npin_entries=(\n  # why\n  dl=7 other=1 # note\n\n  \"listed=2.0\"\n)\n"
)

func TestLockResolve_Versions(t *testing.T) {
	t.Parallel()
	catalog := map[string]string{
		"dl": downloadManifest, "listed": listManifest, "newest": latestManifest, "plain": "[version]\n",
	}
	cases := []struct {
		name      string
		roundtrip string
		args      []string
		wantExit  int
		wantOut   string
	}{
		{"all", fakePins, nil, 0, "dl=7 --download\nlisted=2.0\nnewest=latest\n"},
		{"one-plugin", fakePins, []string{"listed"}, 0, "listed=2.0\n"},
		{"plugin-without-a-source", fakePins, []string{"plain"}, 1, "'plain' is not a catalog plugin that declares"},
		{"unknown-plugin", fakePins, []string{"typo"}, 1, "'typo' is not a catalog plugin that declares"},
		{"no-pinned-version", "pin_entries=(\n  dl=7\n)\n", nil, 1, "add \"listed=<version>\" to pin_entries"},
		{"no-pin-array", "pins=(\n  dl=7\n)\n", nil, 1, "no pin_entries=( array"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := lockResolveTree(t, tc.roundtrip, catalog)
			exit, out := runLockResolve(t, root, "", append([]string{"--list"}, tc.args...)...)
			if exit != tc.wantExit {
				t.Fatalf("exit = %d, want %d\n%s", exit, tc.wantExit, out)
			}
			if tc.wantExit == 0 && out != tc.wantOut || !strings.Contains(out, tc.wantOut) {
				t.Errorf("output = %q, want %q", out, tc.wantOut)
			}
		})
	}
}

func TestLockResolve_ChecksTheLock(t *testing.T) {
	t.Parallel()
	sum := strings.Repeat("a", 64)
	entry := "[[plugins]]\nid = 'p'\nversion = '1'\n"
	cases := []struct {
		name     string
		manifest string
		lock     string
		exit     string
		wantExit int
	}{
		{"both-checksums", latestManifest, entry + "checksum_amd64 = '" + sum + "'\nchecksum_arm64 = '" + sum + "'\n", "0", 0},
		{"arm64-only", latestManifest, entry + "checksum_arm64 = '" + sum + "'\n", "0", 0},
		{"unavailable", latestManifest, entry + "checksum_unavailable = ['amd64', 'arm64']\n", "0", 1},
		{"one-arch-unavailable", latestManifest, entry + "checksum_amd64 = '" + sum + "'\nchecksum_unavailable = ['arm64']\n", "0", 1},
		{"no-checksum", latestManifest, entry + "checksum_source_hash = '" + sum + "'\n", "0", 1},
		{"none-type-has-no-checksum", noneManifest, entry, "0", 0},
		{"skipped", noneManifest, "lock_version = 2\n", "0", 1},
		{"lock-fails", latestManifest, entry + "checksum_amd64 = '" + sum + "'\n", "1", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := lockResolveTree(t, fakePins, map[string]string{"p": tc.manifest})
			cocoon := filepath.Join(root, "cocoon")
			writeFake(t, cocoon, "#!/bin/sh\ncat >cocoon.lock <<'EOF'\n"+tc.lock+"EOF\nexit "+tc.exit+"\n")
			if exit, out := runLockResolve(t, root, cocoon); exit != tc.wantExit {
				t.Errorf("exit = %d, want %d\n%s", exit, tc.wantExit, out)
			}
		})
	}
}

// TestLockResolve_GoesOnAfterABadLock pins that a lock that fails the check is
// reported and does not keep the rest from being tried.
func TestLockResolve_GoesOnAfterABadLock(t *testing.T) {
	t.Parallel()
	root := lockResolveTree(t, fakePins, map[string]string{"bad": latestManifest, "good": noneManifest})
	cocoon := filepath.Join(root, "cocoon")
	writeFake(t, cocoon, "#!/bin/sh\nid=$(basename \"$PWD\")\n"+
		"printf \"id = '%s'\\nchecksum_unavailable = ['amd64']\\n\" \"$id\" >cocoon.lock\n")
	exit, out := runLockResolve(t, root, cocoon)
	if exit != 1 {
		t.Errorf("exit = %d, want 1", exit)
	}
	for _, want := range []string{"::error::lock-resolve: bad: the upstream gave no checksum", "ok: good=latest", "1 plugin(s) failed: bad\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

// TestLockResolve_LocksWhatListPrints pins that each plugin is locked at the
// version and with the flag --list prints, and that one failure does not keep
// the rest from being tried.
func TestLockResolve_LocksWhatListPrints(t *testing.T) {
	t.Parallel()
	root := lockResolveTree(t, fakePins, map[string]string{
		"dl": downloadManifest, "listed": listManifest, "newest": latestManifest,
	})
	cocoon, calls := filepath.Join(root, "cocoon"), filepath.Join(root, "calls")
	writeFake(t, cocoon, "#!/bin/sh\necho \"$(grep enable cocoon.toml) $*\" >>'"+calls+"'\nexit 1\n")
	exit, out := runLockResolve(t, root, cocoon)
	if exit != 1 || !strings.Contains(out, "3 plugin(s) failed: dl listed newest") {
		t.Errorf("exit = %d, want 1 and all three named\n%s", exit, out)
	}
	got, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	want := "enable = [\"dl=7\"] lock --download\nenable = [\"listed=2.0\"] lock\nenable = [\"newest=latest\"] lock\n"
	if string(got) != want {
		t.Errorf("cocoon calls = %q, want %q", got, want)
	}
}
