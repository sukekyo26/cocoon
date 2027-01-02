package e2escript_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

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
	return writeTree(t, files)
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
		"printf \"id = '%s'\\nversion = '1'\\nchecksum_unavailable = ['amd64']\\n\" \"$id\" >cocoon.lock\n")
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

// TestLockResolve_ReleaseDates pins what the lock under min_release_age_days has
// to show. The fake cocoon answers by its days, "" being the lock without them.
func TestLockResolve_ReleaseDates(t *testing.T) {
	t.Parallel()
	ago := func(days int) string { return time.Now().UTC().AddDate(0, 0, -days).Format(time.DateOnly) }
	none := func(days int) string { return "none " + ago(days) }
	cases := []struct {
		name      string
		answers   map[string]string // by days
		wantCalls string
		wantOut   string // "" when the plugin is to pass
	}{
		{"older-version", map[string]string{"": "lock 2", "365": "lock 1"}, "- 365", ""},
		{"none-of-365-days", map[string]string{"": "lock 2", "365": none(10), "11": "lock 1"}, "- 365 11", ""},
		{"published-today", map[string]string{"": "lock 2", "365": none(0), "1": "lock 1"}, "- 365 1", ""},
		{"none-older-at-all", map[string]string{"": "lock 2", "365": none(10), "11": none(10)}, "- 365 11", "= 365, then 11 (the latest is of " + ago(10) + "): none, latest of " + ago(10)},
		{"never-above-365", map[string]string{"": "lock 2", "365": none(365)}, "- 365 365", "= 365, then 365 (the latest is of " + ago(365) + ")"},
		{"still-the-latest", map[string]string{"": "lock 2", "365": none(10), "11": "lock 2"}, "- 365 11", "= 11 chose the latest, 2, of " + ago(10)},
		{"date-unknown", map[string]string{"": "lock 2", "365": "fail unknown date"}, "- 365", "= 365: unknown date"},
		{"lock-without-a-version", map[string]string{"": "lock 2", "365": "true"}, "- 365", "= 365: no version in the lock"},
		{"lock-fails-without-days", map[string]string{"": "fail 404", "365": "lock 1"}, "-", "cocoon lock failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := lockResolveTree(t, fakePins, map[string]string{"p": noneManifest})
			cocoon, calls := filepath.Join(root, "cocoon"), filepath.Join(root, "calls")
			writeFake(t, cocoon, datedCocoon(calls, tc.answers))
			exit, out := runLockResolve(t, root, cocoon)
			if tc.wantOut == "" {
				if exit != 0 || !strings.Contains(out, "chose 1\n") || strings.Contains(out, "::error::") {
					t.Errorf("exit = %d, want 0, version 1 named and no error\n%s", exit, out)
				}
			} else if exit != 1 || !strings.Contains(out, "::error::lock-resolve: p: ") || !strings.Contains(out, tc.wantOut) {
				t.Errorf("exit = %d, want 1 and %q\n%s", exit, tc.wantOut, out)
			}
			got, err := os.ReadFile(calls)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(strings.Fields(string(got)), " "); got != tc.wantCalls {
				t.Errorf("days of the calls = %q, want %q", got, tc.wantCalls)
			}
		})
	}
}

// TestLockResolve_LatestOlderThanTheLimit pins that the list of older versions
// going unread is said, not passed over in silence.
func TestLockResolve_LatestOlderThanTheLimit(t *testing.T) {
	t.Parallel()
	root := lockResolveTree(t, fakePins, map[string]string{"p": noneManifest})
	cocoon := filepath.Join(root, "cocoon")
	writeFake(t, cocoon, datedCocoon(filepath.Join(root, "calls"), map[string]string{"": "lock 2", "365": "lock 2"}))
	exit, out := runLockResolve(t, root, cocoon)
	if exit != 0 || !strings.Contains(out, "only the date of the latest checked") {
		t.Errorf("exit = %d, want 0 and the unread list named\n%s", exit, out)
	}
}

// TestLockResolve_PinnedVersionHasNoDates pins that a plugin without a latest is
// locked once, as min_release_age_days does not apply to it.
func TestLockResolve_PinnedVersionHasNoDates(t *testing.T) {
	t.Parallel()
	pinnedNone := "[version.source.checksum]\ntype = \"none\"\n"
	root := lockResolveTree(t, fakePins, map[string]string{"listed": pinnedNone})
	cocoon, calls := filepath.Join(root, "cocoon"), filepath.Join(root, "calls")
	writeFake(t, cocoon, datedCocoon(calls, map[string]string{"": "lock 2.0"}))
	exit, out := runLockResolve(t, root, cocoon)
	got, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	if exit != 0 || string(got) != "-\n" {
		t.Errorf("exit = %d, calls = %q, want 0 and one lock without days\n%s", exit, got, out)
	}
}

// TestLockResolve_DatesNeedNoDownload pins that --download, whose files can be
// large, is only for the lock whose checksum is checked.
func TestLockResolve_DatesNeedNoDownload(t *testing.T) {
	t.Parallel()
	root := lockResolveTree(t, fakePins, map[string]string{"p": "[version.source.latest]\ntype = \"text\"\n" + downloadManifest})
	cocoon, calls := filepath.Join(root, "cocoon"), filepath.Join(root, "calls")
	sum := strings.Repeat("a", 64)
	writeFake(t, cocoon, "#!/bin/sh\nversion=2\ngrep -q min_release_age_days cocoon.toml && version=1\n"+
		"echo \"$version $*\" >>'"+calls+"'\n"+
		"printf \"id = 'p'\\nversion = '%s'\\nchecksum_amd64 = '"+sum+"'\\n\" \"$version\" >cocoon.lock\n")
	exit, out := runLockResolve(t, root, cocoon)
	got, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	if want := "2 lock --download\n1 lock\n"; exit != 0 || string(got) != want {
		t.Errorf("exit = %d, calls = %q, want 0 and %q\n%s", exit, got, want, out)
	}
}

// datedCocoon is a cocoon that appends its days to the file calls and runs the
// answer for them: "lock <version>", "none <date of the latest>" or "fail <why>".
func datedCocoon(calls string, answers map[string]string) string {
	var arms strings.Builder
	for days, answer := range answers {
		fmt.Fprintf(&arms, "'%s') %s ;;\n", days, answer)
	}
	return "#!/bin/sh\n" +
		"lock() { printf \"id = '%s'\\nversion = '%s'\\n\" \"${PWD##*/}\" \"$1\" >cocoon.lock; }\n" +
		"fail() { printf 'cocoon: %s\\n  advice\\n' \"$*\" >&2; exit 1; }\n" +
		"none() { fail \"none, latest of $1\"; }\n" +
		"days=$(sed -n 's/^min_release_age_days = //p' cocoon.toml)\n" +
		"echo \"${days:--}\" >>'" + calls + "'\n" +
		": >cocoon.lock\ncase \"$days\" in\n" + arms.String() + "*) fail \"asked for $days days\" ;;\nesac\n"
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
	want := "enable = [\"dl=7\"] lock --download\nenable = [\"listed=2.0\"] lock\nenable = [\"newest\"] lock\n"
	if string(got) != want {
		t.Errorf("cocoon calls = %q, want %q", got, want)
	}
}
