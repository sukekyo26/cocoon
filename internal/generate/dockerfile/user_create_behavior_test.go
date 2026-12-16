package dockerfile_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/generate/stubtest"
)

// Two RUNs clear the base image's accounts and groups before the user is
// created: an early one, before pre_user_setup, for the ones named
// ${USERNAME}, and the user-creating RUN for the ones on ${USERNAME} or id 1000
// left after it. These tests cut each part out of the generated Dockerfile and
// run it under sh with a stubbed PATH: getent answers from the given passwd /
// group lines, userdel / groupdel only log. That the real commands remove the
// account is checked by building images.

type userClearRun struct {
	exitCode int
	stderr   string
	log      string
	reached  bool
}

// failing names a stub (userdel or groupdel) that exits 1 after logging.
func runUserClear(t *testing.T, early bool, username, passwd, group, failing string) userClearRun {
	t.Helper()
	got := generateFromSnapshotFixture(t)
	var script string
	if early {
		start := strings.Index(got, "RUN getent passwd \"${USERNAME}\" | sort -u")
		if start < 0 {
			t.Fatalf("early account-clearing RUN not found:\n%s", got)
		}
		start += len("RUN ")
		end := start + strings.Index(got[start:], "\n\n")
		script = got[start:end] + " && echo REACHED-GROUPADD\n"
	} else {
		start := strings.Index(got, "getent passwd \"${USERNAME}\" 1000")
		end := strings.Index(got, "    groupadd -g 1000 ${USERNAME}")
		if start < 0 || end < start {
			t.Fatalf("account-clearing part of the user-creating RUN not found:\n%s", got)
		}
		script = got[start:end] + "    echo REACHED-GROUPADD\n"
	}

	dir := t.TempDir()
	stubDir := filepath.Join(dir, "bin")
	if mkErr := os.Mkdir(stubDir, 0o700); mkErr != nil {
		t.Fatal(mkErr)
	}
	sortPath, err := exec.LookPath("sort")
	if err != nil {
		t.Skipf("sort not found: %v", err)
	}
	shPath, err := exec.LookPath("sh")
	if err != nil {
		t.Skipf("sh not found: %v", err)
	}
	passwdPath := filepath.Join(dir, "passwd")
	groupPath := filepath.Join(dir, "group")
	logPath := filepath.Join(dir, "log")
	for path, body := range map[string]string{passwdPath: passwd, groupPath: group} {
		if writeErr := os.WriteFile(path, []byte(body), 0o600); writeErr != nil {
			t.Fatal(writeErr)
		}
	}
	// getent DB KEY...: print the lines whose name or id is a KEY, as glibc's does.
	getent := "#!/bin/sh\ndb=$1; shift\nif [ \"$db\" = passwd ]; then f=" + passwdPath + "; else f=" + groupPath + "; fi\n" +
		"for key; do while IFS=: read -r n p i rest; do\n" +
		"  if [ \"$n\" = \"$key\" ] || [ \"$i\" = \"$key\" ]; then echo \"$n:$p:$i:$rest\"; fi\n" +
		"done < \"$f\"; done\n"
	stubs := map[string]string{
		"getent":   getent,
		"sort":     "#!/bin/sh\n" + stubtest.Exec(sortPath) + " \"$@\"\n",
		"userdel":  "#!/bin/sh\nprintf 'userdel %s\\n' \"$*\" >> " + logPath + "\n",
		"groupdel": "#!/bin/sh\nprintf 'groupdel %s\\n' \"$*\" >> " + logPath + "\n",
	}
	if failing != "" {
		stubs[failing] += "exit 1\n"
	}
	for name, body := range stubs {
		if writeErr := os.WriteFile(filepath.Join(stubDir, name), []byte(body), 0o700); writeErr != nil { //nolint:gosec // test stub must be executable
			t.Fatal(writeErr)
		}
	}

	cmd := exec.CommandContext(t.Context(), shPath, "-c", script)
	cmd.Env = []string{"PATH=" + stubDir, "USERNAME=" + username}
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	run := userClearRun{exitCode: 0, stderr: "", log: "", reached: false}
	if runErr := cmd.Run(); runErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(runErr, &exitErr) {
			t.Fatalf("run: %v", runErr)
		}
		run.exitCode = exitErr.ExitCode()
	}
	logBytes, err := os.ReadFile(logPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	run.log = string(logBytes)
	run.stderr = stderr.String()
	run.reached = strings.Contains(stdout.String(), "REACHED-GROUPADD")
	return run
}

const (
	sysPasswd = "root:x:0:0:root:/root:/bin/bash\ndaemon:x:1:1:daemon:/usr/sbin:/usr/sbin/nologin\nnobody:x:65534:65534:nobody:/nonexistent:/usr/sbin/nologin\n" //nolint:gosec // passwd-format fixture lines, no credentials
	sysGroup  = "root:x:0:\ndaemon:x:1:\nsudo:x:27:\nusers:x:100:\nnogroup:x:65534:\n"
)

func TestUserCreate_ClearsBaseImageAccountsOnID1000(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		early    bool
		username string
		passwd   string
		group    string
		wantLog  string
	}{
		{
			"same name keeps its home", false, "ubuntu", sysPasswd + "ubuntu:x:1000:1000:Ubuntu:/home/ubuntu:/bin/bash\n", sysGroup + "ubuntu:x:1000:\n",
			"userdel ubuntu\ngroupdel ubuntu\n",
		},
		{
			"other name loses its home", false, "dev", sysPasswd + "ubuntu:x:1000:1000:Ubuntu:/home/ubuntu:/bin/bash\n", sysGroup + "ubuntu:x:1000:\n",
			"userdel -r ubuntu\ngroupdel ubuntu\n",
		},
		{
			"other name whose home is the user's keeps it", false, "dev", sysPasswd + "foo:x:1000:100::/home/dev:/bin/sh\n", sysGroup,
			"userdel foo\n",
		},
		{"other-named group", false, "dev", sysPasswd, sysGroup + "foo:x:1000:\n", "groupdel foo\n"},
		{"same-named group is removed once", false, "dev", sysPasswd, sysGroup + "dev:x:1000:\n", "groupdel dev\n"},
		{"nothing to clear", false, "dev", sysPasswd, sysGroup, ""},
		{
			"early: same name loses its home", true, "ubuntu", sysPasswd + "ubuntu:x:1000:1000:Ubuntu:/home/ubuntu:/bin/bash\n", sysGroup + "ubuntu:x:1000:\n",
			"userdel -r ubuntu\ngroupdel ubuntu\n",
		},
		{"early: other name on 1000 is left to pre_user_setup", true, "dev", sysPasswd + "ubuntu:x:1000:1000:Ubuntu:/home/ubuntu:/bin/bash\n", sysGroup + "ubuntu:x:1000:\n", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			run := runUserClear(t, tc.early, tc.username, tc.passwd, tc.group, "")
			if run.exitCode != 0 || !run.reached {
				t.Fatalf("exit %d, reached groupadd %v, stderr:\n%s", run.exitCode, run.reached, run.stderr)
			}
			if run.log != tc.wantLog {
				t.Errorf("log = %q, want %q", run.log, tc.wantLog)
			}
		})
	}
}

func TestUserCreate_StopsOnNameHeldByAnotherID(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		early    bool
		username string
		passwd   string
		group    string
		wantErr  string
	}{
		{"system user", false, "daemon", sysPasswd, sysGroup, "already has a user 'daemon' (uid 1)"},
		{"root", false, "root", sysPasswd, sysGroup, "already has a user 'root' (uid 0)"},
		{"user on a high id", false, "nobody", sysPasswd, sysGroup, "already has a user 'nobody' (uid 65534)"},
		{"same name on another regular id", false, "dev", sysPasswd + "dev:x:1001:1001::/home/dev:/bin/sh\n", sysGroup, "already has a user 'dev' (uid 1001)"},
		{"system group only", false, "users", sysPasswd, sysGroup, "already has a group 'users' (gid 100)"},
		{"early: system user", true, "daemon", sysPasswd, sysGroup, "already has a user 'daemon' (uid 1)"},
		{"early: system group only", true, "users", sysPasswd, sysGroup, "already has a group 'users' (gid 100)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			run := runUserClear(t, tc.early, tc.username, tc.passwd, tc.group, "")
			if run.exitCode == 0 || run.reached {
				t.Fatalf("exit %d, reached groupadd %v; want the RUN to stop before groupadd", run.exitCode, run.reached)
			}
			for _, want := range []string{tc.wantErr, "Set another username in [container] of cocoon.toml"} {
				if !strings.Contains(run.stderr, want) {
					t.Errorf("stderr lacks %q:\n%s", want, run.stderr)
				}
			}
			if strings.Contains(run.log, " "+tc.username+"\n") {
				t.Errorf("removed %s, which is not on id 1000:\n%s", tc.username, run.log)
			}
		})
	}
}

func TestUserCreate_StopsWhenRemovalFails(t *testing.T) {
	t.Parallel()

	for _, failing := range []string{"userdel", "groupdel"} {
		t.Run(failing, func(t *testing.T) {
			t.Parallel()
			run := runUserClear(t, false, "dev", sysPasswd+"ubuntu:x:1000:1000:Ubuntu:/home/ubuntu:/bin/bash\n", sysGroup+"ubuntu:x:1000:\n", failing)
			if run.exitCode == 0 || run.reached {
				t.Fatalf("exit %d, reached groupadd %v; want the RUN to stop when %s fails", run.exitCode, run.reached, failing)
			}
			if !strings.Contains(run.log, failing+" ") {
				t.Fatalf("%s was not called:\n%s", failing, run.log)
			}
		})
	}
}
