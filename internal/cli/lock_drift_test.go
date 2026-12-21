package cli_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli"
	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

const (
	driftHexA = "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2"
	driftHexB = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
)

// driftSourcedTOML resolves a per-arch checksum, so a lock entry for it must
// carry both; it declares one [plugins.options] knob.
const driftSourcedTOML = `[metadata]
name = "demo"
description = "lock drift fixture"
url = "https://example.test"

[install]
requires_root = false
default_method = "binary"

[install.methods.binary]
description = "binary download"

[install.extra_versions]
build_tools = { env = "DEMO_BUILD_TOOLS", default = "35.0.0" }

[version]
version_capable = true

[version.source.latest]
type = "github-release"
repo = "acme/demo"

[version.source.checksum]
type = "sidecar"
asset_url = "https://dl.acme.test/demo-${version}-${arch}.bin"
suffix = ".sha256"

[version.source.arch]
amd64 = "amd64"
arm64 = "arm64"
`

// driftSourcelessTOML is version_capable with no [version.source]: its
// "latest" cannot be locked.
const driftSourcelessTOML = `[metadata]
name = "nosrc"
description = "lock drift fixture"
url = "https://example.test"

[install]
requires_root = false
default_method = "binary"

[install.methods.binary]
description = "binary download"

[version]
version_capable = true
`

// driftNotVersionCapableTOML cannot be locked at all.
const driftNotVersionCapableTOML = `[metadata]
name = "novc"
description = "lock drift fixture"
url = "https://example.test"

[install]
requires_root = false
default_method = "binary"

[install.methods.binary]
description = "binary download"
`

func driftEntry(id, requested, version string) lockfile.LockPlugin {
	return lockfile.LockPlugin{
		ID: id, Requested: requested, Version: version, ChecksumAMD64: driftHexA, ChecksumARM64: driftHexB,
		ChecksumSourceHash: driftSourceHash(),
	}
}

// driftSourceHash is the checksum source digest of driftSourcedTOML.
func driftSourceHash() string {
	src := &plugin.VersionSource{
		Checksum: plugin.ChecksumSpec{
			Type: "sidecar", AssetURL: "https://dl.acme.test/demo-${version}-${arch}.bin", Suffix: ".sha256",
		},
		Arch: map[string]string{"amd64": "amd64", "arm64": "arm64"},
	}
	return src.ChecksumSourceHash()
}

// driftLock is a lock whose inputs_hash matches its own entries, as
// `cocoon lock` writes it for the config the entries were resolved from.
func driftLock(entries ...lockfile.LockPlugin) *lockfile.Lock {
	req := make(map[string]string, len(entries))
	for _, e := range entries {
		req[e.ID] = e.Requested
	}
	return &lockfile.Lock{LockVersion: lockfile.Version, InputsHash: lockfile.ComputeInputsHash(req), Plugins: entries}
}

// seedDriftProject writes cocoon.toml (enable + extra TOML), the project-layer
// fixture plugins and an isolated HOME, then chdirs into the project.
func seedDriftProject(t *testing.T, enable, extra string) string {
	t.Helper()
	proj := t.TempDir()
	t.Setenv("HOME", filepath.Join(proj, "home"))
	for _, k := range []string{"COCOON_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		t.Setenv(k, "")
	}
	t.Setenv("COCOON_LANG", "en")
	ws := "[container]\nservice_name = \"dev\"\nusername = \"dev\"\nimage = \"ubuntu\"\nimage_version = \"24.04\"\n\n" +
		"[plugins]\nenable = [" + enable + "]\n" + extra
	writeDriftFile(t, filepath.Join(proj, "cocoon.toml"), ws)
	for id, body := range map[string]string{
		"demo": driftSourcedTOML, "demo2": driftSourcedTOML, "nosrc": driftSourcelessTOML, "novc": driftNotVersionCapableTOML,
	} {
		dir := filepath.Join(proj, ".cocoon", "plugins", id)
		writeDriftFile(t, filepath.Join(dir, "plugin.toml"), body)
		writeDriftFile(t, filepath.Join(dir, "install.binary.sh"), "#!/usr/bin/env bash\necho "+id+"\n")
	}
	t.Chdir(proj)
	return proj
}

func writeDriftFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func runDriftCmd(args ...string) error {
	var stdout, stderr bytes.Buffer
	return cli.New("dev", &stdout, &stderr).Execute(args)
}

// TestLockDrift_EntryPointsAgree pins that cocoon gen, cocoon gen --locked and
// cocoon lock --check judge a cocoon.lock against the config file the same way:
// on any drift all three stop with the same out-of-date error naming
// `cocoon lock`, on a lock they cannot read with the same failure, and gen
// writes nothing. Without a lock, plain gen still
// runs while the other two report the lock missing.
//
//nolint:paralleltest // t.Setenv/t.Chdir.
func TestLockDrift_EntryPointsAgree(t *testing.T) {
	synced := driftLock(driftEntry("demo", "=1.2.3", "1.2.3"))
	cases := []struct {
		name, enable, extra string
		lock                *lockfile.Lock // nil: no lock file (unless raw is set)
		raw                 string         // written verbatim instead of lock
		want                string         // "" means all three pass
		genPasses           bool           // plain gen passes while the other two stop
		noRelock            bool           // the message asks for an upgrade, not cocoon lock
		unreadable          bool           // a lock cocoon cannot read: a failure, not out of date
	}{
		{name: "in_sync", enable: `"demo=1.2.3"`, lock: synced},
		{name: "pin_to_other_pin", enable: `"demo=2.0.0"`, lock: synced, want: `entry for "demo" requests "=1.2.3" but the config file asks "=2.0.0"`},
		{name: "pin_to_latest", enable: `"demo"`, lock: synced, want: `entry for "demo" requests "=1.2.3" but the config file asks "latest"`},
		{
			name: "latest_to_pin", enable: `"demo=1.0.0"`, lock: driftLock(driftEntry("demo", "latest", "1.2.3")),
			want: `entry for "demo" requests "latest" but the config file asks "=1.0.0"`,
		},
		{
			name: "stale_options", enable: `"demo=1.2.3"`, extra: "\n[plugins.options]\ndemo = { build_tools = \"36.0.0\" }\n",
			lock: func() *lockfile.Lock {
				e := driftEntry("demo", "=1.2.3", "1.2.3")
				e.Extra = map[string]string{"build_tools": "35.0.0"}
				return driftLock(e)
			}(),
			want: `entry for "demo" has stale [plugins.options] settings`,
		},
		{name: "plugin_added", enable: `"demo=1.2.3", "demo2"`, lock: synced, want: `has no entry for "demo2"`},
		{
			name: "plugin_removed", enable: `"demo=1.2.3"`,
			lock: driftLock(driftEntry("demo", "=1.2.3", "1.2.3"), driftEntry("demo2", "latest", "1.2.3")), want: "is out of date",
		},
		{name: "no_lockable_plugin_left", enable: "", lock: synced, want: "is out of date"},
		{name: "sourceless_unpinned", enable: `"nosrc"`, lock: driftLock(driftEntry("nosrc", "=1.0.0", "1.0.0")), want: "is out of date"},
		{name: "no_longer_version_capable", enable: `"novc"`, lock: driftLock(driftEntry("novc", "=1.0.0", "1.0.0")), want: "is out of date"},
		{
			name: "foreign_entry", enable: `"demo=1.2.3"`,
			lock: func() *lockfile.Lock {
				l := driftLock(driftEntry("demo", "=1.2.3", "1.2.3"))
				l.Plugins = append(l.Plugins, driftEntry("zz", "latest", "9"))
				return l
			}(),
			want: "is out of date",
		},
		{
			name: "checksum_missing", enable: `"demo=1.2.3"`,
			lock: func() *lockfile.Lock {
				e := driftEntry("demo", "=1.2.3", "1.2.3")
				e.ChecksumARM64 = ""
				return driftLock(e)
			}(),
			want: `entry for "demo" has no checksum for arm64`,
		},
		{
			name: "checksum_source_changed", enable: `"demo=1.2.3"`,
			lock: func() *lockfile.Lock {
				e := driftEntry("demo", "=1.2.3", "1.2.3")
				e.ChecksumSourceHash = "old"
				return driftLock(e)
			}(),
			want: `entry for "demo" has no record of its checksum source, or one that differs from what the plugin declares now`,
		},
		{
			name: "checksum_source_not_recorded", enable: `"demo=1.2.3"`,
			lock: func() *lockfile.Lock {
				e := driftEntry("demo", "=1.2.3", "1.2.3")
				e.ChecksumSourceHash = ""
				return driftLock(e)
			}(),
			want: `entry for "demo" has no record of its checksum source, or one that differs from what the plugin declares now`,
		},
		{
			name: "inputs_hash_tampered", enable: `"demo=1.2.3"`,
			lock: func() *lockfile.Lock {
				l := driftLock(driftEntry("demo", "=1.2.3", "1.2.3"))
				l.InputsHash = "x"
				return l
			}(),
			want: "is out of date",
		},
		{
			name: "newer_lock_version", enable: `"demo=1.2.3"`, raw: "lock_version = 99\ninputs_hash = 'x'\n",
			want: "was written by a newer cocoon", noRelock: true, unreadable: true,
		},
		{name: "no_lock_version", enable: `"demo=1.2.3"`, raw: "inputs_hash = 'x'\n", want: "missing lock_version); run `cocoon lock` to regenerate it", unreadable: true},
		{name: "broken_toml", enable: `"demo=1.2.3"`, raw: "garbage =\n", want: "is malformed", unreadable: true},
		{name: "lock_missing", enable: `"demo=1.2.3"`, want: "cocoon.lock is missing", genPasses: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proj := seedDriftProject(t, tc.enable, tc.extra)
			lockPath := filepath.Join(proj, "cocoon.lock")
			switch {
			case tc.raw != "":
				writeDriftFile(t, lockPath, tc.raw)
			case tc.lock != nil:
				if err := lockfile.Save(lockPath, tc.lock); err != nil {
					t.Fatal(err)
				}
			}
			var msgs []string
			for _, args := range [][]string{{"gen"}, {"gen", "--locked"}, {"lock", "--check"}} {
				if err := os.RemoveAll(filepath.Join(proj, ".devcontainer")); err != nil {
					t.Fatal(err)
				}
				err := runDriftCmd(args...)
				name := strings.Join(args, " ")
				passes := tc.want == "" || (tc.genPasses && name == "gen")
				if passes {
					if err != nil {
						t.Fatalf("%s: unexpected error: %v", name, err)
					}
					continue
				}
				wantClass := clihelpers.ErrOutOfDate
				if tc.unreadable {
					wantClass = clihelpers.ErrFailure
				}
				if !errors.Is(err, wantClass) {
					t.Fatalf("%s: err = %v, want %v", name, err, wantClass)
				}
				if !strings.Contains(err.Error(), tc.want) {
					t.Errorf("%s: err = %q, want it to contain %q", name, err.Error(), tc.want)
				}
				if n := strings.Count(err.Error(), "cocoon lock"); n != map[bool]int{true: 0, false: 1}[tc.noRelock] {
					t.Errorf("%s: err = %q names cocoon lock %d times", name, err.Error(), n)
				}
				msgs = append(msgs, err.Error())
				if strings.HasPrefix(name, "gen") {
					if _, statErr := os.Stat(filepath.Join(proj, ".devcontainer")); !os.IsNotExist(statErr) {
						t.Errorf("%s must not write .devcontainer/ when it stops (stat err = %v)", name, statErr)
					}
				}
			}
			for _, m := range msgs[min(1, len(msgs)):] {
				if m != msgs[0] {
					t.Errorf("entry points disagree:\n%q\n%q", msgs[0], m)
				}
			}
		})
	}
}

// TestLockDrift_InSyncLockBakesLockedVersion pins that a lock matching the
// config still drives the Dockerfile: its version and checksums are baked.
//
//nolint:paralleltest // t.Setenv/t.Chdir.
func TestLockDrift_InSyncLockBakesLockedVersion(t *testing.T) {
	proj := seedDriftProject(t, `"demo"`, "")
	if err := lockfile.Save(filepath.Join(proj, "cocoon.lock"), driftLock(driftEntry("demo", "latest", "1.2.3"))); err != nil {
		t.Fatal(err)
	}
	if err := runDriftCmd("gen", "--locked"); err != nil {
		t.Fatalf("gen --locked: %v", err)
	}
	df, err := os.ReadFile(filepath.Join(proj, ".devcontainer", "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`PIN="1.2.3"`, `CHECKSUM_AMD64="` + driftHexA + `"`, `CHECKSUM_ARM64="` + driftHexB + `"`} {
		if !strings.Contains(string(df), want) {
			t.Errorf("Dockerfile missing %s", want)
		}
	}
}

// TestLockDrift_GenPrintsLoaderNoticesBeforeStopping pins that gen and
// gen --check, like lock --check, print the loader's notices (a plugin
// overridden by the project layer explains why the lock no longer matches)
// before they stop, and that neither they nor lock call a plugin an override
// when no lower layer has its id (nosrc, demo2, ...) or the config file does not
// enable it (demo, over a user-layer demo).
//
//nolint:paralleltest // t.Setenv/t.Chdir.
func TestLockDrift_GenPrintsLoaderNoticesBeforeStopping(t *testing.T) {
	proj := seedDriftProject(t, `"novc"`, "")
	home := filepath.Join(proj, "home", ".cocoon", "plugins")
	writeDriftFile(t, filepath.Join(home, "novc", "plugin.toml"), driftNotVersionCapableTOML)
	writeDriftFile(t, filepath.Join(home, "demo", "plugin.toml"), driftSourcedTOML)
	if err := lockfile.Save(filepath.Join(proj, "cocoon.lock"), driftLock(driftEntry("novc", "=1.0.0", "1.0.0"))); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"gen"}, {"gen", "--check"}, {"lock", "--check"}} {
		var stdout, stderr bytes.Buffer
		err := cli.New("dev", &stdout, &stderr).Execute(args)
		if !errors.Is(err, clihelpers.ErrOutOfDate) {
			t.Fatalf("%v: err = %v, want ErrOutOfDate", args, err)
		}
		out := stdout.String() + stderr.String()
		if !strings.Contains(out, "plugin novc overridden by project") {
			t.Errorf("%v: output lacks the override notice:\n%s", args, out)
		}
		if n := strings.Count(out, "overridden by"); n != 1 {
			t.Errorf("%v: %d override notices, want only novc's:\n%s", args, n, out)
		}
	}
	var stdout, stderr bytes.Buffer
	if err := cli.New("dev", &stdout, &stderr).Execute([]string{"lock"}); err != nil {
		t.Fatalf("lock: %v", err)
	}
	out := stdout.String() + stderr.String()
	if !strings.Contains(out, "plugin novc overridden by project") || strings.Count(out, "overridden by") != 1 {
		t.Errorf("lock: want only novc's override notice:\n%s", out)
	}
}

// TestLockDrift_LeftoverNotEnabledNamesNoUserLayer pins that an entry left over
// for a plugin the config file does not enable is only out of date: its
// user-layer directory is not loaded, so gen, gen --locked and lock --check do
// not say the plugin is loaded from it.
//
//nolint:paralleltest // t.Setenv/t.Chdir.
func TestLockDrift_LeftoverNotEnabledNamesNoUserLayer(t *testing.T) {
	proj := seedDriftProject(t, "", "")
	userDir := filepath.Join(proj, "home", ".cocoon", "plugins", "gone")
	writeDriftFile(t, filepath.Join(userDir, "plugin.toml"), driftSourcedTOML)
	writeDriftFile(t, filepath.Join(userDir, "install.binary.sh"), "#!/usr/bin/env bash\necho gone\n")
	if err := lockfile.Save(filepath.Join(proj, "cocoon.lock"), driftLock(driftEntry("gone", "latest", "1.0.0"))); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"gen"}, {"gen", "--locked"}, {"lock", "--check"}} {
		var stdout, stderr bytes.Buffer
		err := cli.New("dev", &stdout, &stderr).Execute(args)
		if !errors.Is(err, clihelpers.ErrOutOfDate) {
			t.Fatalf("%v: err = %v, want ErrOutOfDate", args, err)
		}
		all := stdout.String() + stderr.String() + err.Error()
		if !strings.Contains(err.Error(), "is out of date") || strings.Contains(all, "is loaded from") {
			t.Errorf("%v: want only the drift, not the user layer:\n%s", args, all)
		}
	}
}

// TestLockDrift_UserOverrideNamed pins that when a user-layer plugin makes the
// lock drift (here: a sourceless "latest" the lock still records), gen,
// gen --locked and lock --check name the override and the project-layer
// directory to move it to, and that plain lock names it once next to its skip
// line while lock --check names it only in the error.
//
//nolint:paralleltest // t.Setenv/t.Chdir.
func TestLockDrift_UserOverrideNamed(t *testing.T) {
	proj := seedDriftProject(t, `"uo"`, "")
	userDir := filepath.Join(proj, "home", ".cocoon", "plugins", "uo")
	writeDriftFile(t, filepath.Join(userDir, "plugin.toml"), driftSourcelessTOML)
	writeDriftFile(t, filepath.Join(userDir, "install.binary.sh"), "#!/usr/bin/env bash\necho uo\n")
	projectDir := filepath.Join(proj, ".cocoon", "plugins", "uo")
	hint := `plugin "uo" is loaded from ` + userDir + " (the user layer, not committed)"
	moveTo := "move the directory to " + projectDir
	lockPath := filepath.Join(proj, "cocoon.lock")
	if err := lockfile.Save(lockPath, driftLock(driftEntry("uo", "latest", "1.0.0"))); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"gen"}, {"gen", "--locked"}, {"lock", "--check"}} {
		var stdout, stderr bytes.Buffer
		err := cli.New("dev", &stdout, &stderr).Execute(args)
		if !errors.Is(err, clihelpers.ErrOutOfDate) {
			t.Fatalf("%v: err = %v, want ErrOutOfDate", args, err)
		}
		msg := err.Error()
		if !strings.Contains(msg, "is out of date") || !strings.Contains(msg, hint) || !strings.Contains(msg, moveTo) {
			t.Errorf("%v: err = %q, want the drift, %q and %q", args, msg, hint, moveTo)
		}
		if n := strings.Count(stdout.String()+stderr.String()+msg, hint); n != 1 {
			t.Errorf("%v: the override is named %d times, want once", args, n)
		}
	}
	var stdout, stderr bytes.Buffer
	if err := cli.New("dev", &stdout, &stderr).Execute([]string{"lock"}); err != nil {
		t.Fatalf("lock: %v", err)
	}
	out := stdout.String() + stderr.String()
	if strings.Count(out, hint) != 1 || !strings.Contains(out, moveTo) {
		t.Errorf("lock output names the override %d times, want once with %q:\n%s", strings.Count(out, hint), moveTo, out)
	}
}
