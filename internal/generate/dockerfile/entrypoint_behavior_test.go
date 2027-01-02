package dockerfile_test

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sukekyo26/cocoon/internal/generate/dockerfile"
	"github.com/sukekyo26/cocoon/internal/generate/stubtest"
)

// The entrypoint runs as root and calls usermod / groupmod / setpriv etc.,
// none of which work (or are safe) in a unit-test process. These tests run
// the embedded script as a subprocess with PATH pointing only at a stub
// directory, so every external command is a logging shim under our control.
// Each stub appends "<name>\t<args>" to $STUB_LOG; assertions read that log.
//
// What only e2e (e2e/docker-roundtrip.sh) can prove — that the real
// usermod/setpriv produce the expected uid/gid and privilege drop — is left
// to e2e. These unit tests pin the branching: which commands run, with which
// arguments, under which inputs.
//
// The script's /var/run/docker.sock is replaced by a path under our control, so
// the docker-socket branch runs only when a test asks for it.

type entrypointRun struct {
	exitCode    int
	stderr      string
	log         string
	loginEnvDir string
}

// runEntrypoint executes the embedded entrypoint with a stubbed PATH.
// env supplies HOST_UID/HOST_GID/COCOON_BIND_PATHS etc. omitSetpriv drops
// the setpriv stub so `command -v setpriv` fails.
func runEntrypoint(t *testing.T, env map[string]string, omitSetpriv bool) entrypointRun {
	t.Helper()
	return runEntrypointWith(t, entrypointOpts{env: env, omitSetpriv: omitSetpriv, asUser: false, home: "", mounts: nil, mountinfo: "", chownFails: false, loginEnvDir: "", groups: nil, secret: nil, secretDir: false, secretMounts: nil, failSudo: ""})
}

// runEntrypointAsUser runs the unprivileged re-entry (bare `id -u` reports
// 1000) with HOME=home, so the image-sync loop copies real files.
func runEntrypointAsUser(t *testing.T, home string) entrypointRun {
	t.Helper()
	return runEntrypointWith(t, entrypointOpts{env: nil, omitSetpriv: false, asUser: true, home: home, mounts: nil, mountinfo: "", chownFails: false, loginEnvDir: "", groups: nil, secret: nil, secretDir: false, secretMounts: nil, failSudo: ""})
}

type entrypointOpts struct {
	env         map[string]string
	omitSetpriv bool
	asUser      bool
	home        string
	// mounts are the mount points the fake /proc/self/mountinfo lists, as the
	// kernel escapes them. mountinfo, when set, is the path cat is given
	// instead (a missing path makes cat fail).
	mounts     []string
	mountinfo  string
	chownFails bool
	// loginEnvDir replaces /run/cocoon, where the root path saves the
	// environment for login shells; empty means a new dir under t.TempDir().
	loginEnvDir string
	// groups fakes the socket, the devices' GIDs and /etc/group; nil means no
	// socket and an /etc/group without groups.
	groups *fakeGroups
	// secret is the content of the sudo password file; nil means no file.
	secret *string
	// secretDir makes the sudo password file a directory.
	secretDir bool
	// secretMounts are lines of the fake mountinfo; SECRET stands for the
	// path the entrypoint reads the password file at.
	secretMounts []string
	// failSudo names a command (usermod or chpasswd) that fails when the
	// password is locked or set.
	failSudo string
}

// fakeGroups stands for what the entrypoint reads and writes to add the user to
// groups. The files outlive a run, so a second run with the same value is a
// container restart.
type fakeGroups struct {
	// sock is the docker socket's path; empty means none.
	sock string
	// gids maps the socket's and the devices' paths to their GIDs. stat fails
	// for a path with an empty GID.
	gids map[string]string
	// groupFile holds name:x:gid lines; memberFile the GIDs the user joined.
	groupFile, memberFile string
	// fail names a command (groupadd or usermod -aG) that fails for the group
	// failGroup.
	fail, failGroup string
}

// dockerSockPath is the socket the entrypoint looks for.
const dockerSockPath = "/var/run/docker.sock"

func runEntrypointWith(t *testing.T, o entrypointOpts) entrypointRun {
	t.Helper()
	bashPath, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not on PATH")
	}
	realCmd := map[string]string{}
	for _, name := range []string{"cut", "tar", "mkdir", "cat", "mktemp", "mv", "rm", "chmod"} {
		p, lookErr := exec.LookPath(name)
		if lookErr != nil {
			t.Skip(name + " not on PATH")
		}
		realCmd[name] = stubtest.Exec(p)
	}
	bareUID := "0"
	if o.asUser {
		bareUID = "1000"
	}
	home := o.home
	if home == "" {
		home = "/home/developer"
	}

	stubDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "calls.log")
	mountinfo := o.mountinfo
	if mountinfo == "" {
		mountinfo = writeMountinfo(t, o.mounts)
	}
	chownBody := ""
	if o.chownFails {
		chownBody = "exit 1"
	}

	groups := fakeGroups{sock: "", gids: nil, groupFile: os.DevNull, memberFile: os.DevNull, fail: "", failGroup: ""}
	if o.groups != nil {
		groups = *o.groups
	}
	if groups.sock == "" {
		groups.sock = filepath.Join(t.TempDir(), "no-docker.sock")
	}
	var statBody strings.Builder
	statBody.WriteString("case \"$3\" in\n")
	for p, gid := range groups.gids {
		if gid == "" {
			fmt.Fprintf(&statBody, "'%s') echo \"stat: cannot stat '$3'\" >&2; exit 1 ;;\n", p)
		} else {
			fmt.Fprintf(&statBody, "'%s') echo %s ;;\n", p, gid)
		}
	}
	statBody.WriteString("*) echo 1000 ;;\nesac")
	failBody := func(name, group string) string {
		if groups.fail != name {
			return ""
		}
		return "if [ \"" + group + "\" = '" + groups.failGroup + "' ]; then echo '" + name + ": failed' >&2; exit 10; fi\n"
	}

	// bodies run after the per-stub log line. id reports root for the bare
	// `id -u` (so the script takes the root path) unless asUser, and 1000 for
	// the user lookups; getent yields a passwd line so $user_home resolves;
	// cut, tar and mkdir delegate to the real binaries so `getent | cut` and
	// the image-sync copy work under PATH=stubDir. cat ignores its argument and
	// prints the fake mountinfo with the real cat, so its escapes reach the
	// script as the kernel writes them.
	//nolint:gosec // G101: stub scripts, not credentials
	bodies := map[string]string{
		"id": "if [ \"$1\" = \"-u\" ] && [ -z \"$2\" ]; then echo " + bareUID + "; exit 0; fi\n" +
			"if [ \"$1\" = \"-u\" ]; then echo 1000; exit 0; fi\n" +
			"if [ \"$1\" = \"-g\" ]; then echo 1000; exit 0; fi\n" +
			"if [ \"$1\" = \"-G\" ]; then printf 1000; while read -r g; do printf ' %s' \"$g\"; done <'" + groups.memberFile + "'; echo; exit 0; fi\necho 0",
		"getent": "if [ \"$1\" = \"passwd\" ]; then echo \"developer:x:1000:1000::" + home + ":/bin/bash\"; fi\n" +
			"if [ \"$1\" = \"group\" ]; then while IFS=: read -r n x g; do [ \"$g\" != \"$2\" ] || echo \"$n:$x:$g:\"; done <'" + groups.groupFile + "'; fi",
		"stat":   statBody.String(),
		"cut":    realCmd["cut"] + " \"$@\"",
		"tar":    realCmd["tar"] + " \"$@\"",
		"mkdir":  realCmd["mkdir"] + " \"$@\"",
		"mktemp": realCmd["mktemp"] + " \"$@\"",
		"mv":     realCmd["mv"] + " \"$@\"",
		"rm":     realCmd["rm"] + " \"$@\"",
		"chmod":  realCmd["chmod"] + " \"$@\"",
		"cat":    realCmd["cat"] + " '" + mountinfo + "'",
		"usermod": "if [ \"$1\" = \"-aG\" ]; then\n" + failBody("usermod", "$2") +
			"while IFS=: read -r n _ g; do [ \"$n\" != \"$2\" ] || echo \"$g\" >>'" + groups.memberFile + "'; done <'" + groups.groupFile + "'\nfi",
		"chpasswd": "while IFS= read -r l; do printf 'chpasswd-stdin\\t%s\\n' \"$l\" >>\"$STUB_LOG\"; done",
		"groupmod": "",
		"groupadd": failBody("groupadd", "$4") + "while IFS=: read -r n _; do if [ \"$n\" = \"$4\" ]; then echo \"groupadd: group '$4' already exists\" >&2; exit 9; fi; done <'" + groups.groupFile + "'\n" +
			"echo \"$4:x:$3\" >>'" + groups.groupFile + "'",
		"chown":   chownBody,
		"find":    "",
		"setpriv": "",
	}
	for name, body := range bodies {
		if name == "setpriv" && o.omitSetpriv {
			continue
		}
		script := "#!/bin/sh\nprintf '%s\\t%s\\n' '" + name + "' \"$*\" >> \"$STUB_LOG\"\n"
		if body != "" {
			script += body + "\n"
		}
		if name == o.failSudo {
			script += "echo '" + name + ": failed' >&2; exit 1\n"
		}
		script += "exit 0\n"
		if writeErr := os.WriteFile(filepath.Join(stubDir, name), []byte(script), 0o700); writeErr != nil { //nolint:gosec // test stub must be executable
			t.Fatalf("write stub %s: %v", name, writeErr)
		}
	}

	scriptPath := filepath.Join(t.TempDir(), "docker-entrypoint.sh")
	loginEnvDir := o.loginEnvDir
	if loginEnvDir == "" {
		loginEnvDir = filepath.Join(t.TempDir(), "run-cocoon")
	}
	script := dockerfile.EntrypointScript()
	if n := strings.Count(script, loginEnvDirLine); n != 1 {
		t.Fatalf("%q appears %d times in the entrypoint, want 1; refusing to run it", loginEnvDirLine, n)
	}
	script = strings.Replace(script, loginEnvDirLine, "dir='"+loginEnvDir+"'\n", 1)
	if !strings.Contains(script, "[ -S "+dockerSockPath+" ]") {
		t.Fatalf("the entrypoint no longer looks for %s; point the fake socket at the new check", dockerSockPath)
	}
	script = strings.ReplaceAll(script, dockerSockPath, groups.sock)
	const secretPath = "/run/secrets/sudo_password" //nolint:gosec // G101: a path, not a credential
	if n := strings.Count(script, secretPath); n != 1 {
		t.Fatalf("%s appears %d times in the entrypoint, want 1", secretPath, n)
	}
	secret := filepath.Join(t.TempDir(), "sudo_password")
	if o.secret != nil {
		if writeErr := os.WriteFile(secret, []byte(*o.secret), 0o600); writeErr != nil {
			t.Fatalf("write secret: %v", writeErr)
		}
	}
	if o.secretDir {
		if mkErr := os.Mkdir(secret, 0o700); mkErr != nil {
			t.Fatalf("mkdir secret: %v", mkErr)
		}
	}
	script = strings.Replace(script, secretPath, "'"+secret+"'", 1)
	if len(o.secretMounts) > 0 {
		lines := strings.ReplaceAll(strings.Join(o.secretMounts, "\n")+"\n", "SECRET", secret)
		if writeErr := os.WriteFile(mountinfo, []byte(lines), 0o600); writeErr != nil {
			t.Fatalf("write mountinfo: %v", writeErr)
		}
	}
	if writeErr := os.WriteFile(scriptPath, []byte(script), 0o600); writeErr != nil {
		t.Fatalf("write entrypoint: %v", writeErr)
	}

	cmd := exec.CommandContext(t.Context(), bashPath, scriptPath, "/bin/true")
	cmd.Env = []string{
		"PATH=" + stubDir,
		"STUB_LOG=" + logPath,
		"HOME=" + home,
	}
	for k, v := range o.env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr

	exitCode := 0
	if runErr := cmd.Run(); runErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(runErr, &exitErr) {
			t.Fatalf("run entrypoint: %v\nstderr: %s", runErr, stderr.String())
		}
		exitCode = exitErr.ExitCode()
	}
	logBytes, _ := os.ReadFile(logPath) //nolint:errcheck // absent log => empty string is a valid assertion target
	return entrypointRun{exitCode: exitCode, stderr: stderr.String(), log: string(logBytes), loginEnvDir: loginEnvDir}
}

// logHasArgs reports whether any logged invocation of cmd contains argSub.
func logHasArgs(log, cmd, argSub string) bool {
	for line := range strings.SplitSeq(log, "\n") {
		name, args, ok := strings.Cut(line, "\t")
		if ok && name == cmd && strings.Contains(args, argSub) {
			return true
		}
	}
	return false
}

// logHasCmd reports whether cmd was invoked at all.
func logHasCmd(log, cmd string) bool {
	for line := range strings.SplitSeq(log, "\n") {
		if name, _, ok := strings.Cut(line, "\t"); ok && name == cmd {
			return true
		}
	}
	return false
}

// TestEntrypoint_RemapAppliesUserAndGroup pins that when the target uid/gid
// (from HOST_UID/HOST_GID) differ from the build-time ids, the script remaps
// both with the non-unique `-o` flag, sweeps ownership via find, and drops
// privileges via setpriv.
//
//nolint:paralleltest // subprocess + PATH stubs, kept serial for clarity
func TestEntrypoint_RemapAppliesUserAndGroup(t *testing.T) {
	r := runEntrypoint(t, map[string]string{"HOST_UID": "1500", "HOST_GID": "1600"}, false)
	if r.exitCode != 0 {
		t.Fatalf("exit = %d, want 0\nstderr: %s\nlog:\n%s", r.exitCode, r.stderr, r.log)
	}
	if !logHasArgs(r.log, "groupmod", "-o -g 1600 developer") {
		t.Errorf("groupmod not called with the remapped gid\nlog:\n%s", r.log)
	}
	if !logHasArgs(r.log, "usermod", "-o -u 1500 developer") {
		t.Errorf("usermod not called with the remapped uid\nlog:\n%s", r.log)
	}
	if !logHasCmd(r.log, "find") {
		t.Errorf("ownership sweep (find) not run after remap\nlog:\n%s", r.log)
	}
	if !logHasCmd(r.log, "setpriv") {
		t.Errorf("setpriv (privilege drop) not invoked\nlog:\n%s", r.log)
	}
}

// TestEntrypoint_RootlessGuardSkipsRemap pins the rootless / Docker-Desktop
// guard: a target uid or gid of 0 (workspace owned by root) must NOT remap
// the user to uid 0, which would alias it to root.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_RootlessGuardSkipsRemap(t *testing.T) {
	r := runEntrypoint(t, map[string]string{"HOST_UID": "0", "HOST_GID": "0"}, false)
	if r.exitCode != 0 {
		t.Fatalf("exit = %d, want 0\nstderr: %s", r.exitCode, r.stderr)
	}
	if logHasCmd(r.log, "groupmod") {
		t.Errorf("groupmod ran despite the uid/gid-0 rootless guard\nlog:\n%s", r.log)
	}
	if logHasArgs(r.log, "usermod", "-o -u") {
		t.Errorf("usermod remap ran despite the uid/gid-0 rootless guard\nlog:\n%s", r.log)
	}
	if logHasCmd(r.log, "find") {
		t.Errorf("ownership sweep ran despite no remap\nlog:\n%s", r.log)
	}
}

// TestEntrypoint_NoRemapWhenIdsMatch pins the no-op guard: when the target
// ids already equal the build-time ids, neither usermod/groupmod nor the
// chown sweep run, but privileges are still dropped.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_NoRemapWhenIdsMatch(t *testing.T) {
	r := runEntrypoint(t, map[string]string{"HOST_UID": "1000", "HOST_GID": "1000"}, false)
	if r.exitCode != 0 {
		t.Fatalf("exit = %d, want 0\nstderr: %s", r.exitCode, r.stderr)
	}
	if logHasCmd(r.log, "groupmod") || logHasArgs(r.log, "usermod", "-o -u") {
		t.Errorf("remap ran even though target ids match build-time ids\nlog:\n%s", r.log)
	}
	if logHasCmd(r.log, "find") {
		t.Errorf("ownership sweep ran even though ids match\nlog:\n%s", r.log)
	}
	if !logHasCmd(r.log, "setpriv") {
		t.Errorf("setpriv must still run on the no-remap path\nlog:\n%s", r.log)
	}
}

// TestEntrypoint_ChownSweepPrunesBindPaths pins that the chown sweep builds
// a find prune expression from COCOON_BIND_PATHS so bind-mounted host paths
// are not re-owned.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_ChownSweepPrunesBindPaths(t *testing.T) {
	r := runEntrypoint(t, map[string]string{
		"HOST_UID":          "1500",
		"HOST_GID":          "1500",
		"COCOON_BIND_PATHS": "/foo:/bar",
	}, false)
	if r.exitCode != 0 {
		t.Fatalf("exit = %d, want 0\nstderr: %s", r.exitCode, r.stderr)
	}
	if !logHasArgs(r.log, "find", "-path /foo -prune -o -path /bar -prune -o") {
		t.Errorf("find prune expression not built from COCOON_BIND_PATHS\nlog:\n%s", r.log)
	}
	if !logHasArgs(r.log, "find", "-path /home/developer/.image-sync -prune -o") {
		t.Errorf("chown sweep does not prune ~/.image-sync\nlog:\n%s", r.log)
	}
}

// TestEntrypoint_SetprivMissingFailsClosed pins the fail-closed guard: if
// setpriv is absent the script must exit non-zero rather than silently
// continuing as root.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_SetprivMissingFailsClosed(t *testing.T) {
	r := runEntrypoint(t, map[string]string{"HOST_UID": "1000", "HOST_GID": "1000"}, true)
	if r.exitCode != 1 {
		t.Fatalf("exit = %d, want 1 (setpriv missing must fail closed)\nstderr: %s", r.exitCode, r.stderr)
	}
	if !strings.Contains(r.stderr, "setpriv not found") {
		t.Errorf("stderr = %q, want a 'setpriv not found' message", r.stderr)
	}
}

// TestEntrypoint_DockerSockGroup starts a container with each socket GID in
// turn, keeping /etc/group between starts as docker restart does. Each start
// must add the user to the group with the socket's GID of now.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_DockerSockGroup(t *testing.T) {
	cases := []struct {
		name       string
		gids       []string
		wantJoined string
		wantGroups string
	}{
		{"new group", []string{"989"}, "host-989", "sudo:x:27\nhost-989:x:989\n"},
		{"restart with the same gid", []string{"989", "989"}, "host-989", "sudo:x:27\nhost-989:x:989\n"},
		{"restart after the gid changed", []string{"989", "988"}, "host-988", "sudo:x:27\nhost-989:x:989\nhost-988:x:988\n"},
		{"group the image has", []string{"27"}, "sudo", "sudo:x:27\n"},
		{"gid 0 is skipped", []string{"0"}, "", "sudo:x:27\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Not t.TempDir: its long path can pass the 108-byte limit of a
			// socket's name.
			dir, err := os.MkdirTemp("", "sock") //nolint:usetesting // see above
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			sockPath := filepath.Join(dir, "s")
			var lc net.ListenConfig
			l, err := lc.Listen(t.Context(), "unix", sockPath)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = l.Close() })
			groupFile := filepath.Join(dir, "group")
			writeTree(t, dir, map[string]string{"group": "sudo:x:27\n", "members": ""})

			var r entrypointRun
			for _, gid := range tc.gids {
				r = runEntrypointWith(t, entrypointOpts{
					env: nil, omitSetpriv: false, asUser: false, home: "", mounts: nil,
					mountinfo: "", chownFails: false, loginEnvDir: "",
					groups: &fakeGroups{
						sock: sockPath, gids: map[string]string{sockPath: gid},
						groupFile: groupFile, memberFile: filepath.Join(dir, "members"), fail: "", failGroup: "",
					},
				})
				if r.exitCode != 0 {
					t.Fatalf("gid %s: exit = %d, want 0\nstderr: %s", gid, r.exitCode, r.stderr)
				}
			}
			if tc.wantJoined == "" {
				if logHasArgs(r.log, "usermod", "-aG") {
					t.Errorf("usermod -aG ran, want no group added\nlog:\n%s", r.log)
				}
			} else if !logHasArgs(r.log, "usermod", "-aG "+tc.wantJoined+" developer") {
				t.Errorf("the last start did not add the user to %s\nlog:\n%s", tc.wantJoined, r.log)
			}
			got, err := os.ReadFile(groupFile)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.wantGroups {
				t.Errorf("groups after the last start =\n%swant\n%s", got, tc.wantGroups)
			}
		})
	}
}

// TestEntrypoint_DeviceGroups covers the group_add "device:<path>" entries. The
// devices are nodes every Linux has; stat gives them the GIDs of the case.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_DeviceGroups(t *testing.T) {
	const (
		null, zero, random = "/dev/null", "/dev/zero", "/dev/random"
		image              = "sudo:x:27\nvideo:x:44\nhost-500:x:500\n"
	)
	dir := t.TempDir()
	cases := []struct {
		name    string
		devices []string
		gids    map[string]string
		// members are the GIDs the user has besides its own before the start.
		members         string
		fail, failGroup string
		starts          int
		wantMembers     string
		wantGroups      string
		// wantWarn lists, in order, a part of each stderr line of the last
		// start that the entrypoint itself wrote.
		wantWarn []string
	}{
		{
			name: "none", devices: nil, gids: nil, members: "", fail: "", failGroup: "", starts: 1,
			wantMembers: "", wantGroups: image, wantWarn: nil,
		},
		{
			name: "no group has the gid", devices: []string{null}, gids: map[string]string{null: "993"},
			members: "", fail: "", failGroup: "", starts: 1,
			wantMembers: "993\n", wantGroups: image + "host-993:x:993\n", wantWarn: nil,
		},
		{
			name: "two devices share a gid", devices: []string{null, zero}, gids: map[string]string{null: "993", zero: "993"},
			members: "", fail: "", failGroup: "", starts: 1,
			wantMembers: "993\n", wantGroups: image + "host-993:x:993\n", wantWarn: nil,
		},
		{
			name: "restart", devices: []string{null, zero}, gids: map[string]string{null: "993", zero: "44"},
			members: "", fail: "", failGroup: "", starts: 2,
			wantMembers: "993\n44\n", wantGroups: image + "host-993:x:993\n", wantWarn: nil,
		},
		{
			name: "a group of the image has the gid", devices: []string{null}, gids: map[string]string{null: "44"},
			members: "", fail: "", failGroup: "", starts: 1,
			wantMembers: "44\n", wantGroups: image,
			wantWarn: []string{"device:/dev/null: its GID 44 is the group video"},
		},
		{
			name: "the user is in that group already", devices: []string{null}, gids: map[string]string{null: "27"},
			members: "27\n", fail: "", failGroup: "", starts: 1,
			wantMembers: "27\n", wantGroups: image, wantWarn: nil,
		},
		{
			name: "the user's own group", devices: []string{null}, gids: map[string]string{null: "1000"},
			members: "", fail: "", failGroup: "", starts: 1,
			wantMembers: "", wantGroups: image, wantWarn: nil,
		},
		{
			name:    "a skipped entry does not stop the next",
			devices: []string{dir, "/dev/cocoon-missing", null, zero, random},
			gids:    map[string]string{null: "0", zero: "65534", random: "993"},
			members: "", fail: "", failGroup: "", starts: 1,
			wantMembers: "993\n", wantGroups: image + "host-993:x:993\n",
			wantWarn: []string{
				"device:" + dir + ": not a device node",
				"device:/dev/cocoon-missing: not a device node",
				"device:/dev/null: its GID is 0",
				"device:/dev/zero: its GID is 65534",
			},
		},
		{
			name: "stat fails", devices: []string{null, zero}, gids: map[string]string{null: "", zero: "993"},
			members: "", fail: "", failGroup: "", starts: 1,
			wantMembers: "993\n", wantGroups: image + "host-993:x:993\n",
			wantWarn: []string{"device:/dev/null: could not read its GID"},
		},
		{
			name: "groupadd fails", devices: []string{null, zero}, gids: map[string]string{null: "992", zero: "993"},
			members: "", fail: "groupadd", failGroup: "host-992", starts: 1,
			wantMembers: "993\n", wantGroups: image + "host-993:x:993\n",
			wantWarn: []string{"device:/dev/null: could not add the user to GID 992"},
		},
		{
			name: "usermod fails", devices: []string{null, zero}, gids: map[string]string{null: "44", zero: "993"},
			members: "", fail: "usermod", failGroup: "video", starts: 1,
			wantMembers: "993\n", wantGroups: image + "host-993:x:993\n",
			wantWarn: []string{"device:/dev/null: could not add the user to GID 44"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := t.TempDir()
			writeTree(t, state, map[string]string{"group": image, "members": tc.members})
			groups := &fakeGroups{
				sock: "", gids: tc.gids,
				groupFile: filepath.Join(state, "group"), memberFile: filepath.Join(state, "members"),
				fail: tc.fail, failGroup: tc.failGroup,
			}
			var r entrypointRun
			for range tc.starts {
				r = runEntrypointWith(t, entrypointOpts{
					env:         map[string]string{"COCOON_GROUP_DEVICES": strings.Join(tc.devices, ":")},
					omitSetpriv: false, asUser: false, home: "", mounts: nil,
					mountinfo: "", chownFails: false, loginEnvDir: "", groups: groups,
				})
				if r.exitCode != 0 || !logHasCmd(r.log, "setpriv") {
					t.Fatalf("exit = %d, want the container to start\nstderr: %s\nlog:\n%s", r.exitCode, r.stderr, r.log)
				}
			}

			for name, want := range map[string]string{"group": tc.wantGroups, "members": tc.wantMembers} {
				got, err := os.ReadFile(filepath.Join(state, name))
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != want {
					t.Errorf("%s =\n%swant\n%s", name, got, want)
				}
			}
			var warned []string
			for line := range strings.Lines(r.stderr) {
				if strings.HasPrefix(line, "docker-entrypoint.sh: ") {
					warned = append(warned, line)
				}
			}
			if !slices.EqualFunc(warned, tc.wantWarn, strings.Contains) {
				t.Errorf("warnings = %q, want lines with %q", warned, tc.wantWarn)
			}
		})
	}
}

// writeTree creates each path (relative to root) with its content.
func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// packSnapshots turns each ~/.image-sync/files/<name>/ tree written by
// writeTree into the <name>.tar the image ships, keeping modes.
func packSnapshots(t *testing.T, home string) {
	t.Helper()
	files := filepath.Join(home, ".image-sync", "files")
	entries, err := os.ReadDir(files)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(files, e.Name())
		out, tarErr := exec.CommandContext(t.Context(), "tar", "-C", dir, "-cf", dir+".tar", ".").CombinedOutput()
		if tarErr != nil {
			t.Fatalf("pack %s: %v\n%s", dir, tarErr, out)
		}
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			t.Fatal(rmErr)
		}
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return string(b)
}

// TestEntrypoint_ImageSync pins the unprivileged re-entry's refresh of
// named volumes from the ~/.image-sync snapshots: copy only when the volume's
// stamp differs, overwrite image files, keep the user's own files, and write
// the stamp after the copy.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_ImageSync(t *testing.T) {
	cases := []struct {
		name      string
		files     map[string]string
		wantFiles map[string]string
	}{
		{
			name: "stamp-differs-copies-and-keeps-user-files",
			files: map[string]string{
				".image-sync/files/.bun/bin/bun": "new",
				".image-sync/stamps/.bun":        "s2\n",
				".bun/bin/bun":                   "old",
				".bun/install/global/pkg":        "mine",
				".bun/.cocoon-image-stamp":       "s1\n",
			},
			wantFiles: map[string]string{
				".bun/bin/bun":             "new",
				".bun/install/global/pkg":  "mine",
				".bun/.cocoon-image-stamp": "s2\n",
			},
		},
		{
			name: "stamp-matches-copies-nothing",
			files: map[string]string{
				".image-sync/files/.bun/bin/bun": "new",
				".image-sync/stamps/.bun":        "s2\n",
				".bun/bin/bun":                   "upgraded-by-user",
				".bun/.cocoon-image-stamp":       "s2\n",
			},
			wantFiles: map[string]string{".bun/bin/bun": "upgraded-by-user"},
		},
		{
			name: "volume-without-stamp-copies",
			files: map[string]string{
				".image-sync/files/.local/bin/tool": "new",
				".image-sync/stamps/.local":         "s2\n",
				".local/bin/tool":                   "old",
			},
			wantFiles: map[string]string{
				".local/bin/tool":            "new",
				".local/.cocoon-image-stamp": "s2\n",
			},
		},
		{
			name: "name-without-leading-dot",
			files: map[string]string{
				".image-sync/files/go/bin/tool": "new",
				".image-sync/stamps/go":         "s2\n",
			},
			wantFiles: map[string]string{
				"go/bin/tool":            "new",
				"go/.cocoon-image-stamp": "s2\n",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			writeTree(t, home, tc.files)
			packSnapshots(t, home)
			r := runEntrypointAsUser(t, home)
			if r.exitCode != 0 || r.stderr != "" {
				t.Fatalf("exit = %d, stderr = %q, want 0 and empty", r.exitCode, r.stderr)
			}
			for rel, want := range tc.wantFiles {
				if got := readFile(t, filepath.Join(home, rel)); got != want {
					t.Errorf("%s = %q, want %q", rel, got, want)
				}
			}
		})
	}
}

// TestEntrypoint_ImageSyncAbsentIsNoop pins that an image without
// ~/.image-sync starts normally and copies nothing.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_ImageSyncAbsentIsNoop(t *testing.T) {
	r := runEntrypointAsUser(t, t.TempDir())
	if r.exitCode != 0 || r.stderr != "" {
		t.Fatalf("exit = %d, stderr = %q, want 0 and empty", r.exitCode, r.stderr)
	}
	if logHasCmd(r.log, "tar") {
		t.Errorf("tar ran without ~/.image-sync\nlog:\n%s", r.log)
	}
}

// TestEntrypoint_ImageSyncFutureMtimeIsQuiet pins that a snapshot whose
// mtimes are ahead of the clock (built on a machine whose clock is ahead)
// extracts without tar's "time stamp in the future" warning, and still
// keeps the snapshot's modes and mtimes, overwrites image files and keeps
// the user's files.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_ImageSyncFutureMtimeIsQuiet(t *testing.T) {
	home := t.TempDir()
	writeTree(t, home, map[string]string{
		".image-sync/files/.bun/bin/bun": "new",
		".image-sync/files/.bun/secret":  "image",
		".image-sync/stamps/.bun":        "s2\n",
		".bun/bin/bun":                   "old",
		".bun/mine":                      "mine",
		".bun/.cocoon-image-stamp":       "s1\n",
	})
	snap := filepath.Join(home, ".image-sync", "files", ".bun")
	if err := os.Chmod(filepath.Join(snap, "bin", "bun"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(snap, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Hour).Truncate(time.Second)
	for _, rel := range []string{"bin/bun", "secret", "bin", "."} {
		if err := os.Chtimes(filepath.Join(snap, rel), future, future); err != nil {
			t.Fatal(err)
		}
	}
	packSnapshots(t, home)
	r := runEntrypointAsUser(t, home)
	if r.exitCode != 0 || r.stderr != "" {
		t.Fatalf("exit = %d, stderr = %q, want 0 and empty", r.exitCode, r.stderr)
	}
	for rel, want := range map[string]string{".bun/bin/bun": "new", ".bun/secret": "image", ".bun/mine": "mine"} {
		if got := readFile(t, filepath.Join(home, rel)); got != want {
			t.Errorf("%s = %q, want %q", rel, got, want)
		}
	}
	for rel, perm := range map[string]fs.FileMode{".bun/bin/bun": 0o755, ".bun/secret": 0o600, ".bun/bin": 0o700} {
		fi, err := os.Stat(filepath.Join(home, rel))
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != perm || !fi.ModTime().Equal(future) {
			t.Errorf("%s: mode %v mtime %v, want %v %v (the snapshot's)", rel, fi.Mode().Perm(), fi.ModTime(), perm, future)
		}
	}
}

// TestEntrypoint_ImageSyncReplacesSymlink pins that a symlink in the volume
// is replaced by the image file, and the link's target outside the volume is
// left untouched.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_ImageSyncReplacesSymlink(t *testing.T) {
	home := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside")
	writeTree(t, home, map[string]string{
		".image-sync/files/.proto/bin/proto": "new",
		".image-sync/stamps/.proto":          "s2\n",
	})
	packSnapshots(t, home)
	writeTree(t, filepath.Dir(outside), map[string]string{"outside": "keep"})
	if err := os.MkdirAll(filepath.Join(home, ".proto", "bin"), 0o750); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, ".proto", "bin", "proto")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	r := runEntrypointAsUser(t, home)
	if r.exitCode != 0 {
		t.Fatalf("exit = %d, stderr = %q", r.exitCode, r.stderr)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Errorf("volume entry is still a symlink (err %v)", err)
	}
	if got := readFile(t, link); got != "new" {
		t.Errorf("volume file = %q, want %q", got, "new")
	}
	if got := readFile(t, outside); got != "keep" {
		t.Errorf("symlink target was overwritten: %q", got)
	}
}

// TestEntrypoint_ImageSyncFailureWarnsAndStarts pins that a failed copy does
// not stop the container: it warns with the next step, leaves that volume's
// stamp stale so the next start retries, and still refreshes other volumes.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_ImageSyncFailureWarnsAndStarts(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads files regardless of mode")
	}
	home := t.TempDir()
	writeTree(t, home, map[string]string{
		".image-sync/files/.bun/bin/bun": "new",
		".image-sync/stamps/.bun":        "s2\n",
		".bun/.cocoon-image-stamp":       "s1\n",
		".image-sync/files/.fonts/a.ttf": "font",
		".image-sync/stamps/.fonts":      "s2\n",
	})
	packSnapshots(t, home)
	unreadable := filepath.Join(home, ".image-sync", "files", ".bun.tar")
	if err := os.Chmod(unreadable, 0o000); err != nil {
		t.Fatal(err)
	}
	r := runEntrypointAsUser(t, home)
	if r.exitCode != 0 {
		t.Fatalf("exit = %d, want 0 (a failed copy must not stop the container)\nstderr: %s", r.exitCode, r.stderr)
	}
	for _, want := range []string{"could not refresh ~/.bun", "restart the container", "manage.sh clean volumes"} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("stderr missing %q:\n%s", want, r.stderr)
		}
	}
	if got := readFile(t, filepath.Join(home, ".bun", ".cocoon-image-stamp")); got != "s1\n" {
		t.Errorf("stamp after a failed copy = %q, want the old %q", got, "s1\n")
	}
	if got := readFile(t, filepath.Join(home, ".fonts", "a.ttf")); got != "font" {
		t.Errorf("other volume not refreshed after one failed: %q", got)
	}

	// The next start retries; once the cause is fixed the copy goes through.
	r = runEntrypointAsUser(t, home)
	if !strings.Contains(r.stderr, "could not refresh ~/.bun") {
		t.Errorf("second start with the cause unfixed did not retry:\n%s", r.stderr)
	}
	if err := os.Chmod(unreadable, 0o644); err != nil {
		t.Fatal(err)
	}
	r = runEntrypointAsUser(t, home)
	if r.exitCode != 0 || r.stderr != "" {
		t.Fatalf("start after the fix: exit = %d, stderr = %q", r.exitCode, r.stderr)
	}
	if got := readFile(t, filepath.Join(home, ".bun", "bin", "bun")); got != "new" {
		t.Errorf("bun after the fix = %q, want %q", got, "new")
	}
	if got := readFile(t, filepath.Join(home, ".bun", ".cocoon-image-stamp")); got != "s2\n" {
		t.Errorf("stamp after the fix = %q, want %q", got, "s2\n")
	}
}

// TestEntrypoint_ImageSyncReplacesDirSymlink pins that a symlink in the volume
// where the snapshot has a directory is replaced by a directory, so the copy
// never writes into the link's target outside the volume.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_ImageSyncReplacesDirSymlink(t *testing.T) {
	home := t.TempDir()
	outside := t.TempDir()
	writeTree(t, home, map[string]string{
		".image-sync/files/.proto/bin/proto": "new",
		".image-sync/stamps/.proto":          "s2\n",
	})
	packSnapshots(t, home)
	writeTree(t, outside, map[string]string{"proto": "keep"})
	if err := os.MkdirAll(filepath.Join(home, ".proto"), 0o750); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, ".proto", "bin")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	r := runEntrypointAsUser(t, home)
	if r.exitCode != 0 || r.stderr != "" {
		t.Fatalf("exit = %d, stderr = %q, want 0 and empty", r.exitCode, r.stderr)
	}
	if fi, err := os.Lstat(link); err != nil || !fi.IsDir() {
		t.Errorf("volume entry is not a directory (err %v)", err)
	}
	if got := readFile(t, filepath.Join(link, "proto")); got != "new" {
		t.Errorf("volume file = %q, want %q", got, "new")
	}
	if got := readFile(t, filepath.Join(outside, "proto")); got != "keep" {
		t.Errorf("symlink target was overwritten: %q", got)
	}
}

// TestEntrypoint_ImageSyncTruncatedSnapshotKeepsStamp pins that a copy that
// fails part way (a truncated snapshot) warns and leaves the volume's stamp
// stale, so the next start copies again.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_ImageSyncTruncatedSnapshotKeepsStamp(t *testing.T) {
	home := t.TempDir()
	writeTree(t, home, map[string]string{
		".image-sync/files/.bun/a": "first",
		".image-sync/files/.bun/b": strings.Repeat("x", 64*1024),
		".image-sync/stamps/.bun":  "s2\n",
		".bun/.cocoon-image-stamp": "s1\n",
	})
	packSnapshots(t, home)
	snap := filepath.Join(home, ".image-sync", "files", ".bun.tar")
	fi, err := os.Stat(snap)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(snap, fi.Size()/2); err != nil {
		t.Fatal(err)
	}
	r := runEntrypointAsUser(t, home)
	if r.exitCode != 0 {
		t.Fatalf("exit = %d, want 0\nstderr: %s", r.exitCode, r.stderr)
	}
	if !strings.Contains(r.stderr, "could not refresh ~/.bun") {
		t.Errorf("stderr missing the warning:\n%s", r.stderr)
	}
	if got := readFile(t, filepath.Join(home, ".bun", ".cocoon-image-stamp")); got != "s1\n" {
		t.Errorf("stamp after a partial copy = %q, want the old %q", got, "s1\n")
	}
}

// writeMountinfo writes a fake /proc/self/mountinfo listing each mount point
// in field 5, escaped as the kernel writes it, and returns its path.
func writeMountinfo(t *testing.T, mounts []string) string {
	t.Helper()
	var b strings.Builder
	for i, mp := range mounts {
		fmt.Fprintf(&b, "%d 1 0:%d / %s rw,relatime - ext4 /dev/sda1 rw\n", 100+i, 40+i, mp)
	}
	p := filepath.Join(t.TempDir(), "mountinfo")
	if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestEntrypoint_ImageSyncSkipsMounts pins that the copy leaves out each
// mount point below the volume and what is under it: it neither writes into
// the mount nor touches the mount point's own entry. Only the exact path is
// left out: ./ anchors it, and * in a name is literal. The mountinfo escapes
// (\040 followed by a digit) are decoded before matching.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_ImageSyncSkipsMounts(t *testing.T) {
	home := t.TempDir()
	writeTree(t, home, map[string]string{
		".image-sync/files/.local/share/hd/img.txt": "image",
		".image-sync/files/.local/share/hdx/f":      "image",
		".image-sync/files/.local/x/share/hd/f":     "image",
		".image-sync/files/.local/share/stXr/f":     "image",
		".image-sync/files/.local/share/st*r/f":     "image",
		".image-sync/files/.local/share/file":       "image",
		".image-sync/files/.local/share/v 1/f":      "image",
		".image-sync/stamps/.local":                 "s2\n",
		".local/.cocoon-image-stamp":                "s1\n",
		".local/share/file":                         "mounted",
	})
	packSnapshots(t, home)
	mountDir := filepath.Join(home, ".local", "share", "hd")
	if err := os.MkdirAll(mountDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(mountDir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	if err := os.Chtimes(mountDir, old, old); err != nil {
		t.Fatal(err)
	}
	local := home + "/.local"
	r := runEntrypointWith(t, entrypointOpts{
		env: nil, omitSetpriv: false, asUser: true, home: home,
		mounts: []string{
			local,
			local + "/share/hd",
			local + "/share/st*r",
			local + "/share/file",
			local + "/share/v\\0401",
			home + "/.local2/y/z",
		},
		mountinfo: "", chownFails: false, loginEnvDir: "", groups: nil,
	})
	if r.exitCode != 0 || r.stderr != "" {
		t.Fatalf("exit = %d, stderr = %q, want 0 and empty", r.exitCode, r.stderr)
	}
	for _, rel := range []string{"share/hd/img.txt", "share/st*r", "share/v 1"} {
		if _, err := os.Lstat(filepath.Join(local, rel)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s was written into a mount (err %v)", rel, err)
		}
	}
	if got := readFile(t, filepath.Join(local, "share", "file")); got != "mounted" {
		t.Errorf("file mount = %q, want it untouched", got)
	}
	fi, err := os.Stat(mountDir)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o700 || !fi.ModTime().Equal(old) {
		t.Errorf("mount point entry changed: mode %v mtime %v, want 0700 %v", fi.Mode().Perm(), fi.ModTime(), old)
	}
	for _, rel := range []string{"share/hdx/f", "x/share/hd/f", "share/stXr/f"} {
		if got := readFile(t, filepath.Join(local, rel)); got != "image" {
			t.Errorf("%s = %q, want the image's file (only the mount's exact path is left out)", rel, got)
		}
	}
	if got := readFile(t, filepath.Join(local, ".cocoon-image-stamp")); got != "s2\n" {
		t.Errorf("stamp = %q, want %q", got, "s2\n")
	}
}

// TestEntrypoint_ImageSyncMountinfoUnreadable pins that the copy does not
// run when the mounts cannot be read (it could write into one): it warns,
// keeps the stamp stale and still starts.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_ImageSyncMountinfoUnreadable(t *testing.T) {
	home := t.TempDir()
	writeTree(t, home, map[string]string{
		".image-sync/files/.local/bin/tool": "new",
		".image-sync/stamps/.local":         "s2\n",
		".local/.cocoon-image-stamp":        "s1\n",
	})
	packSnapshots(t, home)
	r := runEntrypointWith(t, entrypointOpts{
		env: nil, omitSetpriv: false, asUser: true, home: home,
		mounts: nil, mountinfo: filepath.Join(t.TempDir(), "missing"), chownFails: false, loginEnvDir: "", groups: nil,
	})
	if r.exitCode != 0 {
		t.Fatalf("exit = %d, want 0\nstderr: %s", r.exitCode, r.stderr)
	}
	if !strings.Contains(r.stderr, "could not refresh ~/.local") {
		t.Errorf("stderr missing the warning:\n%s", r.stderr)
	}
	if _, err := os.Lstat(filepath.Join(home, ".local", "bin", "tool")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("snapshot extracted without reading the mounts (err %v)", err)
	}
	if got := readFile(t, filepath.Join(home, ".local", ".cocoon-image-stamp")); got != "s1\n" {
		t.Errorf("stamp = %q, want the old %q", got, "s1\n")
	}
}

// logArgs returns the arguments of each logged invocation of cmd.
func logArgs(log, cmd string) []string {
	var out []string
	for line := range strings.SplitSeq(log, "\n") {
		if name, args, ok := strings.Cut(line, "\t"); ok && name == cmd {
			out = append(out, args)
		}
	}
	return out
}

// TestEntrypoint_ChownsMountParents pins that the root path gives the user
// the dirs between each outermost mount below a synced volume and the volume:
// not the volume, not the mount point, not dirs inside a nested mount, and
// nothing for a mount under a dir that only shares the volume's prefix.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_ChownsMountParents(t *testing.T) {
	home := t.TempDir()
	writeTree(t, home, map[string]string{".image-sync/stamps/.local": "s2\n"})
	local := home + "/.local"
	r := runEntrypointWith(t, entrypointOpts{
		env: nil, omitSetpriv: false, asUser: false, home: home,
		mounts: []string{
			local,
			local + "/share/x/hd",
			local + "/share/x/hd/in/y",
			home + "/.local2/y/z",
		},
		mountinfo: "", chownFails: false, loginEnvDir: "", groups: nil,
	})
	if r.exitCode != 0 || r.stderr != "" {
		t.Fatalf("exit = %d, stderr = %q, want 0 and empty", r.exitCode, r.stderr)
	}
	want := []string{"-h 1000:1000 " + local + "/share/x", "-h 1000:1000 " + local + "/share"}
	if got := chownsOutside(r.log, r.loginEnvDir); !slices.Equal(got, want) {
		t.Errorf("chown calls = %q, want %q", got, want)
	}
}

// TestEntrypoint_ChownsNestedSyncDir pins that a synced dir below a volume is
// given to the user when Docker may have made it for a mount inside it, with
// its parents up to the volume, and is left alone when nothing is mounted in
// it or it is a mount itself.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_ChownsNestedSyncDir(t *testing.T) {
	cases := []struct {
		name, stamp  string
		mounts, want []string
	}{
		{"mount-in-dir", ".codex+packages", []string{".codex", ".codex/packages/x/y"}, []string{".codex/packages/x", ".codex/packages"}},
		{"mount-right-below", ".codex+packages", []string{".codex", ".codex/packages/x"}, []string{".codex/packages"}},
		{"two-below-the-volume", ".c+a+b", []string{".c", ".c/a/b/x"}, []string{".c/a/b", ".c/a"}},
		{"volume-halfway", ".c+a+b", []string{".c", ".c/a", ".c/a/b/x"}, []string{".c/a/b"}},
		{"dir-is-a-mount", ".codex+packages", []string{".codex", ".codex/packages", ".codex/packages/x"}, nil},
		{"mount-beside", ".codex+packages", []string{".codex", ".codex/skills/x"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			writeTree(t, home, map[string]string{".image-sync/stamps/" + tc.stamp: "s2\n"})
			var mounts, want []string
			for _, m := range tc.mounts {
				mounts = append(mounts, home+"/"+m)
			}
			for _, w := range tc.want {
				want = append(want, "-h 1000:1000 "+home+"/"+w)
			}
			r := runEntrypointWith(t, entrypointOpts{
				env: nil, omitSetpriv: false, asUser: false, home: home,
				mounts: mounts, mountinfo: "", chownFails: false, loginEnvDir: "", groups: nil,
			})
			if r.exitCode != 0 || r.stderr != "" {
				t.Fatalf("exit = %d, stderr = %q, want 0 and empty", r.exitCode, r.stderr)
			}
			if got := chownsOutside(r.log, r.loginEnvDir); !slices.Equal(got, want) {
				t.Errorf("chown calls = %q, want %q", got, want)
			}
		})
	}
}

// TestEntrypoint_ImageSyncNestedDir pins that a snapshot named with + refreshes
// only the dir below the volume, and that the warning names the real dir.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_ImageSyncNestedDir(t *testing.T) {
	home := t.TempDir()
	writeTree(t, home, map[string]string{
		".image-sync/files/.codex+packages/current": "new",
		".image-sync/stamps/.codex+packages":        "s2\n",
		".codex/config.toml":                        "mine",
	})
	packSnapshots(t, home)
	r := runEntrypointAsUser(t, home)
	if r.exitCode != 0 || r.stderr != "" {
		t.Fatalf("exit = %d, stderr = %q, want 0 and empty", r.exitCode, r.stderr)
	}
	for name, want := range map[string]string{
		".codex/config.toml":                  "mine",
		".codex/packages/current":             "new",
		".codex/packages/.cocoon-image-stamp": "s2\n",
	} {
		if got := readFile(t, filepath.Join(home, name)); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}

	if err := os.Remove(filepath.Join(home, ".image-sync", "files", ".codex+packages.tar")); err != nil {
		t.Fatal(err)
	}
	writeTree(t, home, map[string]string{".image-sync/stamps/.codex+packages": "s3\n"})
	r = runEntrypointAsUser(t, home)
	if !strings.Contains(r.stderr, "could not refresh ~/.codex/packages from") {
		t.Errorf("stderr does not name the dir:\n%s", r.stderr)
	}
}

// TestEntrypoint_MountParentsFailureWarnsAndStarts pins that neither an
// unreadable mountinfo nor a failed chown stops the container.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestEntrypoint_MountParentsFailureWarnsAndStarts(t *testing.T) {
	cases := []struct {
		name       string
		mountinfo  string
		chownFails bool
		wantStderr string
	}{
		{name: "chown-fails", mountinfo: "", chownFails: true, wantStderr: "could not chown"},
		{name: "mountinfo-unreadable", mountinfo: "missing", chownFails: false, wantStderr: "could not read the mounts under"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			writeTree(t, home, map[string]string{".image-sync/stamps/.local": "s2\n"})
			mountinfo := tc.mountinfo
			if mountinfo != "" {
				mountinfo = filepath.Join(t.TempDir(), mountinfo)
			}
			r := runEntrypointWith(t, entrypointOpts{
				env: nil, omitSetpriv: false, asUser: false, home: home,
				mounts:    []string{home + "/.local", home + "/.local/share/hd"},
				mountinfo: mountinfo, chownFails: tc.chownFails, loginEnvDir: "", groups: nil,
			})
			if r.exitCode != 0 {
				t.Fatalf("exit = %d, want 0\nstderr: %s", r.exitCode, r.stderr)
			}
			if !strings.Contains(r.stderr, tc.wantStderr) {
				t.Errorf("stderr missing %q:\n%s", tc.wantStderr, r.stderr)
			}
			if !logHasCmd(r.log, "setpriv") {
				t.Errorf("setpriv not reached\nlog:\n%s", r.log)
			}
		})
	}
}

// TestEntrypoint_SudoPassword pins that password sudo locks the account before
// it sets the hash of the file, that nothing but one hash reaches chpasswd, that
// a file the container can also reach through a mount is refused, and that the
// container starts either way.
//
//nolint:paralleltest,gosec // subprocess + PATH stubs; G101: a made-up hash
func TestEntrypoint_SudoPassword(t *testing.T) {
	const (
		hash    = "$2a$12$abcdefghijklmnopqrstuvABCDEFGHIJKLMNOPQRSTUVWXYZ01234"
		set     = "developer:" + hash
		locked  = "usermod\t-p ! developer\n"
		notHash = "does not hold the hash of a password"
		inReach = "is also in reach through /home/developer/workspace"
	)
	text := func(s string) *string { return &s }
	// Lines as Docker makes them for a compose secret and a workspace.
	const secretMount = "778 672 8:48 /home/u/.cocoon/sudo-password SECRET ro,relatime - ext4 /dev/sdd rw"
	workspace := func(dev, root string) []string {
		return []string{
			"774 672 " + dev + " " + root + " /home/developer/workspace rw,relatime - ext4 /dev/sdd rw", secretMount,
		}
	}
	for _, tc := range []struct {
		name      string
		mode      string
		secret    *string
		secretDir bool
		mounts    []string
		failSudo  string
		wantSet   string // the line chpasswd reads; "" means it does not run
		warn      string
	}{
		{"mode off", "", text(hash), false, nil, "", "", ""},
		{"a hash", "password", text(hash + "\n"), false, nil, "", set, ""},
		{"no final newline", "password", text(hash), false, nil, "", set, ""},
		{"no file", "password", nil, false, nil, "", "", "cannot read the sudo password file"},
		{"a directory", "password", nil, true, nil, "", "", "cannot read the sudo password file"},
		{"empty", "password", text(""), false, nil, "", "", notHash},
		{"the line of older versions", "password", text("SUDO_PASSWORD=x\n"), false, nil, "", "", notHash},
		{"a line for root", "password", text(hash + "\nroot:" + hash + "\n"), false, nil, "", "", notHash},
		{"chpasswd fails", "password", text(hash), false, nil, "chpasswd", set, "could not set the sudo password"},
		{"lock fails", "password", text(hash), false, nil, "usermod", set, "sudo may still accept it"},
		{"only the project mounted", "password", text(hash), false, workspace("8:48", "/home/u/work/p"), "", set, ""},
		{"home mounted", "password", text(hash), false, workspace("8:48", "/home/u"), "", "", inReach},
		{"the whole file system mounted", "password", text(hash), false, workspace("8:48", "/"), "", "", inReach},
		{"~/.cocoon mounted", "password", text(hash), false, workspace("8:48", "/home/u/.cocoon"), "", "", inReach},
		{"the file mounted again", "password", text(hash), false, workspace("8:48", "/home/u/.cocoon/sudo-password"), "", "", inReach},
		{"a name that starts the same", "password", text(hash), false, workspace("8:48", "/home/u/.coc"), "", set, ""},
		{"the same path on another device", "password", text(hash), false, workspace("8:16", "/home/u"), "", set, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := runEntrypointWith(t, entrypointOpts{
				env: map[string]string{"COCOON_SUDO": tc.mode}, omitSetpriv: false, asUser: false, home: "", mounts: nil,
				mountinfo: "", chownFails: false, loginEnvDir: "", groups: nil, secret: tc.secret, secretDir: tc.secretDir,
				secretMounts: tc.mounts, failSudo: tc.failSudo,
			})
			if r.exitCode != 0 || !logHasCmd(r.log, "setpriv") {
				t.Fatalf("exit = %d, want 0 and the command run\nstderr: %s\nlog:\n%s", r.exitCode, r.stderr, r.log)
			}
			lockAt := strings.Index(r.log, locked)
			if (lockAt >= 0) != (tc.mode == "password") {
				t.Errorf("lock ran = %v in mode %q\nlog:\n%s", lockAt >= 0, tc.mode, r.log)
			}
			setAt := strings.Index(r.log, "chpasswd-stdin\t"+tc.wantSet+"\n")
			switch {
			case tc.wantSet == "" && logHasCmd(r.log, "chpasswd"):
				t.Errorf("chpasswd ran\nlog:\n%s", r.log)
			case tc.wantSet != "" && (setAt < lockAt || !logHasArgs(r.log, "chpasswd", "-e")):
				t.Errorf("want the lock, then chpasswd -e reading %q\nlog:\n%s", tc.wantSet, r.log)
			}
			if tc.warn == "" && r.stderr != "" || !strings.Contains(r.stderr, tc.warn) {
				t.Errorf("stderr = %q, want %q", r.stderr, tc.warn)
			}
		})
	}
}
