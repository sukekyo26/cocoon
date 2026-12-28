package dockerfile_test

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// loginEnvDirLine is the entrypoint line naming where the root path saves the
// environment for login shells; the tests point it at a temp dir.
const loginEnvDirLine = "dir=/run/cocoon\n"

// chownsOutside returns the logged chown calls that do not touch dir.
func chownsOutside(log, dir string) []string {
	var out []string
	for _, args := range logArgs(log, "chown") {
		if !strings.Contains(args, dir) {
			out = append(out, args)
		}
	}
	return out
}

// loginEnvInput is the container environment the login-env tests start the
// entrypoint with: values the sh file must quote, names it must leave out,
// and one name that is not a shell name.
var loginEnvInput = map[string]string{
	"QUOTE":    "it's a \"x\" $HOME ` $(id)",
	"NL":       "a\nb",
	"TRAIL":    "v \t",
	"EMPTY":    "",
	"ALREADY":  "image",
	"NOEXP":    "container",
	"USER":     "root",
	"TERM":     "xterm",
	"BAD-NAME": "x",
}

// wantLoginEnv is what the saved file must hold for loginEnvInput: every
// variable the entrypoint started with but PATH, HOME and the session's own,
// plus extra (HOST_UID and the like the test passed too).
func wantLoginEnv(extra map[string]string) map[string]string {
	want := map[string]string{}
	for k, v := range loginEnvInput {
		switch k {
		case "USER", "TERM", "BAD-NAME":
		default:
			want[k] = v
		}
	}
	maps.Copy(want, extra)
	return want
}

// loginEnvName matches the start of a line write_login_env writes.
var loginEnvName = regexp.MustCompile(`(?m)^\(export ([A-Za-z_][A-Za-z0-9_]*)=`)

// sourceLoginEnv returns the environment of a sh started with env that sets
// NOEXP unexported and then sources the saved file at p.
func sourceLoginEnv(t *testing.T, p string, env ...string) map[string]string {
	t.Helper()
	shPath, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not on PATH")
	}
	envPath, err := exec.LookPath("env")
	if err != nil {
		t.Skip("env not on PATH")
	}
	const probe = `NOEXP=mine
. "$1"
exec "$2" -0
`
	c := exec.CommandContext(t.Context(), shPath, "-c", probe, "sh", p, envPath)
	c.Env = append([]string{"PATH=/probe"}, env...)
	out, err := c.Output()
	if err != nil {
		t.Fatalf("source: %v", err)
	}
	got := map[string]string{}
	for kv := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		k, v, _ := strings.Cut(kv, "=")
		got[k] = v
	}
	return got
}

// readLoginEnv returns what the saved file at p sets: every name one of its
// lines exports, and every variable sourcing it adds to an empty environment.
func readLoginEnv(t *testing.T, p string) map[string]string {
	t.Helper()
	got := sourceLoginEnv(t, p)
	names := map[string]bool{}
	for _, m := range loginEnvName.FindAllStringSubmatch(readFile(t, p), -1) {
		if names[m[1]] {
			t.Errorf("%s has %s twice", p, m[1])
		}
		names[m[1]] = true
	}
	// The probe and sh set these themselves.
	for _, n := range []string{"PATH", "PWD", "OLDPWD", "SHLVL", "_"} {
		if !names[n] {
			delete(got, n)
		}
	}
	return got
}

// TestEntrypoint_LoginEnvSaved pins what the root path saves for login
// shells: the container's environment read from /proc/self/environ (not
// through cat, whose stub prints mountinfo), in a 0600 file owned by the
// uid/gid the user has after the remap, chowned only after usermod, in a dir
// that stays root's with mode 0711.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_LoginEnvSaved(t *testing.T) {
	cases := []struct {
		name  string
		env   map[string]string
		owner string
	}{
		{name: "remap", env: map[string]string{"HOST_UID": "1234", "HOST_GID": "2345"}, owner: "1234:2345"},
		{name: "no-remap", env: map[string]string{}, owner: "1000:1000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := maps.Clone(loginEnvInput)
			maps.Copy(env, tc.env)
			r := runEntrypointWith(t, entrypointOpts{
				env: env, omitSetpriv: false, asUser: false, home: "", mounts: nil,
				mountinfo: "", chownFails: false, loginEnvDir: "", groups: nil,
			})
			if r.exitCode != 0 || r.stderr != "" {
				t.Fatalf("exit = %d, stderr = %q, want 0 and empty", r.exitCode, r.stderr)
			}
			dir := r.loginEnvDir
			got := readLoginEnv(t, filepath.Join(dir, "login-env.sh"))
			// STUB_LOG is the harness's own variable, under a temp dir.
			if got["STUB_LOG"] == "" {
				t.Error("login-env.sh has no STUB_LOG")
			}
			delete(got, "STUB_LOG")
			if want := wantLoginEnv(tc.env); !maps.Equal(got, want) {
				t.Errorf("login-env.sh sets %q\nwant %q", got, want)
			}
			for p, mode := range map[string]os.FileMode{dir: 0o711, dir + "/login-env.sh": 0o600} {
				fi, err := os.Stat(p)
				if err != nil {
					t.Fatal(err)
				}
				if fi.Mode().Perm() != mode {
					t.Errorf("%s mode = %o, want %o", p, fi.Mode().Perm(), mode)
				}
			}
			left, err := filepath.Glob(filepath.Join(dir, ".login-env*"))
			if err != nil {
				t.Fatal(err)
			}
			if len(left) != 0 {
				t.Errorf("temp files left: %q", left)
			}
			chowns := slices.DeleteFunc(logArgs(r.log, "chown"), func(a string) bool { return !strings.Contains(a, dir) })
			if len(chowns) != 2 || chowns[0] != "-h 0:0 "+dir ||
				!strings.HasPrefix(chowns[1], "-h "+tc.owner+" "+dir+"/.login-env.sh.") ||
				len(strings.Fields(chowns[1])) != 3 {
				t.Errorf("chown calls on %s = %q, want the dir to root, then only the temp file to %s", dir, chowns, tc.owner)
			}
			if tc.env["HOST_UID"] != "" {
				lines := strings.Split(r.log, "\n")
				remap := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "usermod\t-o -u") })
				saved := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "chown\t-h "+tc.owner+" "+dir+"/") })
				if remap < 0 || saved < remap {
					t.Errorf("usermod at log line %d, file chowned at %d; want the chown after usermod\nlog:\n%s", remap, saved, r.log)
				}
			}
		})
	}
}

// TestEntrypoint_LoginEnvRestored pins how a login shell reads the saved sh
// file: every variable gets the saved value as it was and is exported, also
// over a value the shell had (PAM's LANG on Ubuntu, bash's unexported
// HOSTNAME). PATH, HOME and the session's own are not in the file.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_LoginEnvRestored(t *testing.T) {
	r := runEntrypoint(t, loginEnvInput, false)
	if r.exitCode != 0 || r.stderr != "" {
		t.Fatalf("exit = %d, stderr = %q, want 0 and empty", r.exitCode, r.stderr)
	}
	got := sourceLoginEnv(t, filepath.Join(r.loginEnvDir, "login-env.sh"), "ALREADY=user")
	for k, v := range map[string]string{
		"QUOTE": loginEnvInput["QUOTE"], "NL": "a\nb", "TRAIL": "v \t", "EMPTY": "",
		"ALREADY": "image", "NOEXP": "container", "PATH": "/probe",
	} {
		if g, ok := got[k]; !ok || g != v {
			t.Errorf("%s = %q (set %v), want %q", k, g, ok, v)
		}
	}
	for _, k := range []string{"HOME", "USER", "TERM", "BAD-NAME"} {
		if g, ok := got[k]; ok {
			t.Errorf("%s = %q, want it left out", k, g)
		}
	}
}

// TestEntrypoint_LoginEnvSkipsShellOwned pins that a saved name the login
// shell owns (bash's UID and PPID are readonly; zsh stops reading the file on
// them) is left as the shell has it, with no error, and the lines
// after it still run.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_LoginEnvSkipsShellOwned(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not on PATH")
	}
	r := runEntrypoint(t, map[string]string{"UID": "5", "PPID": "7", "ZZ_AFTER": "set"}, false)
	if r.exitCode != 0 || r.stderr != "" {
		t.Fatalf("exit = %d, stderr = %q, want 0 and empty", r.exitCode, r.stderr)
	}
	const probe = `. "$1"
printf '%s %s\n' "$UID" "$ZZ_AFTER"
`
	c := exec.CommandContext(t.Context(), bash, "-c", probe, "bash", filepath.Join(r.loginEnvDir, "login-env.sh"))
	c.Env = []string{"PATH=/probe"}
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("source: %v\n%s", err, out)
	}
	if want := strconv.Itoa(os.Getuid()) + " set\n"; string(out) != want {
		t.Errorf("got %q, want %q (no error, the shell's UID, the later line run)", out, want)
	}
}

// TestEntrypoint_LoginEnvIgnoresLeftovers pins that whatever the last start
// (or the user) left in the dir is deleted, not written through: a symlink to
// a dir or a file gets nothing, and the saved file is a new regular file.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_LoginEnvIgnoresLeftovers(t *testing.T) {
	for _, target := range []string{"victim-dir", "victim"} {
		t.Run(target, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "run-cocoon")
			outside := t.TempDir()
			writeTree(t, outside, map[string]string{"victim": "keep\n"})
			writeTree(t, dir, map[string]string{"stray": "x"})
			if err := os.Mkdir(filepath.Join(outside, "victim-dir"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(outside, target), filepath.Join(dir, "login-env.sh")); err != nil {
				t.Fatal(err)
			}
			r := runEntrypointWith(t, entrypointOpts{
				env: map[string]string{"FRESH": "1"}, omitSetpriv: false, asUser: false, home: "", mounts: nil,
				mountinfo: "", chownFails: false, loginEnvDir: dir, groups: nil,
			})
			if r.exitCode != 0 || r.stderr != "" {
				t.Fatalf("exit = %d, stderr = %q, want 0 and empty", r.exitCode, r.stderr)
			}
			if got := readFile(t, filepath.Join(outside, "victim")); got != "keep\n" {
				t.Errorf("symlinked file rewritten: %q", got)
			}
			if left, err := os.ReadDir(filepath.Join(outside, "victim-dir")); err != nil || len(left) != 0 {
				t.Errorf("symlinked dir got %v (err %v), want it empty", left, err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 || entries[0].Name() != "login-env.sh" || !entries[0].Type().IsRegular() {
				t.Errorf("dir holds %v, want only login-env.sh, a regular file", entries)
			}
			if got := readFile(t, filepath.Join(dir, "login-env.sh")); !strings.Contains(got, "export FRESH='1'\n") {
				t.Errorf("login-env.sh:\n%s", got)
			}
			fi, err := os.Stat(dir)
			if err != nil {
				t.Fatal(err)
			}
			if fi.Mode().Perm() != 0o711 {
				t.Errorf("dir mode = %o, want 711", fi.Mode().Perm())
			}
		})
	}
}

// TestEntrypoint_LoginEnvFailureWarnsAndStarts pins that a dir that cannot
// be made, or a failed chown, only warns: the container still starts.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_LoginEnvFailureWarnsAndStarts(t *testing.T) {
	notDir := filepath.Join(t.TempDir(), "file")
	writeTree(t, filepath.Dir(notDir), map[string]string{"file": ""})
	cases := []struct {
		name       string
		dir        string
		chownFails bool
	}{
		{name: "dir-not-made", dir: filepath.Join(notDir, "run-cocoon"), chownFails: false},
		{name: "chown-fails", dir: "", chownFails: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := runEntrypointWith(t, entrypointOpts{
				env: nil, omitSetpriv: false, asUser: false, home: "", mounts: nil,
				mountinfo: "", chownFails: tc.chownFails, loginEnvDir: tc.dir, groups: nil,
			})
			if r.exitCode != 0 {
				t.Fatalf("exit = %d, want 0\nstderr: %s", r.exitCode, r.stderr)
			}
			if !strings.Contains(r.stderr, "could not save the container's environment for login shells") {
				t.Errorf("stderr missing the warning:\n%s", r.stderr)
			}
			if !logHasCmd(r.log, "setpriv") {
				t.Errorf("setpriv not reached\nlog:\n%s", r.log)
			}
			if _, err := os.Stat(filepath.Join(r.loginEnvDir, "login-env.sh")); err == nil {
				t.Error("login-env.sh written despite the failure")
			}
		})
	}
}
