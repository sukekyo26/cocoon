package e2escript_test

import (
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// runNonInteractivePathCheck runs e2e/check-noninteractive-path.sh with a
// fake bash that prints loginPath for -lic and cPath otherwise, and a fake sh
// that prints shPath, each between the script's markers. The image PATH is
// the fakes' dir followed by imageDirs, and the base image PATH passed is the
// fakes' dir followed by baseDirs ("" passes no base at all). skelRC is the base
// image's skel .bashrc.
func runNonInteractivePathCheck(t *testing.T, skelRC, baseDirs, imageDirs, loginPath, cPath, shPath string) (int, string) {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	script := filepath.Join(filepath.Dir(thisFile), "..", "..", "e2e", "check-noninteractive-path.sh")
	bashPath, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	fakes := t.TempDir()
	marked := func(p string) string {
		if p == "" {
			return "exit 1"
		}
		return "printf '\\nnoise\\n@@%s@@\\n' '" + p + "'"
	}
	bash := "#!/bin/sh\nif [ \"$1\" = -lic ]; then " + marked(loginPath) + "; else " + marked(cPath) + "; fi\n"
	sh := "#!/bin/sh\n" + marked(shPath) + "\n"
	for name, body := range map[string]string{"bash": bash, "sh": sh} {
		writeFake(t, filepath.Join(fakes, name), body)
	}
	skel := t.TempDir()
	writeFake(t, filepath.Join(skel, ".bashrc"), skelRC)
	args := []string{script, "bash"}
	if baseDirs != "" {
		args = append(args, fakes+":"+baseDirs)
	}
	cmd := exec.CommandContext(t.Context(), bashPath, args...)
	cmd.Env = []string{"PATH=" + fakes + ":" + imageDirs, "SKEL_DIR=" + skel}
	cmd.Stdin = strings.NewReader("")
	outB, err := combinedOutput(cmd)
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, string(outB)
	case errors.As(err, &exit):
		return exit.ExitCode(), string(outB)
	default:
		t.Fatalf("run check script: %v", err)
		return 0, ""
	}
}

func TestCheckNonInteractivePath(t *testing.T) {
	t.Parallel()
	const (
		sys    = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
		npm    = "/home/dev/.npm-global/bin"
		after  = sys + ":" + npm
		before = npm + ":" + sys
	)
	cases := []struct {
		name, base, image, login, c, sh string
		want                            int
		wantOut                         string
	}{
		{"appended", sys, after, npm + ":" + sys + ":/usr/games:" + npm, after, after, 0, ""},
		{"no-home-dirs", sys, sys, sys + ":/usr/games", sys, sys, 0, ""},
		{"games-only-in-login", sys, after, sys + ":/usr/local/games:" + npm, after, after, 0, ""},
		{"bash-c-misses", sys, after, before, sys, after, 1, "bash -c misses " + npm},
		{"sh-c-misses", sys, after, before, after, sys, 1, "sh -c misses " + npm},
		{"exec-misses", sys, sys, before, before, before, 1, "docker exec misses " + npm},
		{"home-before-system", sys, before, before, before, before, 1, "does not start with the base image's"},
		{
			"user-local-dir-before-system", sys, "/usr/local/node/bin:" + sys, sys, "/usr/local/node/bin:" + sys,
			"/usr/local/node/bin:" + sys, 1, "does not start with the base image's",
		},
		{"base-is-a-dir-prefix-only", sys, sys + "x:/opt", sys, sys + "x:/opt", sys + "x:/opt", 1, "does not start"},
		{"other-base", "/usr/bin", "/usr/bin:" + npm + ":/opt/x", npm, npm, npm, 0, ""},
		{"no-base", "", after, after, after, after, 2, "no base image PATH given"},
		{"login-prints-nothing", sys, after, "", after, after, 2, "printed no PATH"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			code, out := runNonInteractivePathCheck(t, "", tc.base, tc.image, tc.login, tc.c, tc.sh)
			if code != tc.want {
				t.Errorf("exit = %d, want %d\n%s", code, tc.want, out)
			}
			if tc.wantOut != "" && !strings.Contains(out, tc.wantOut) {
				t.Errorf("output lacks %q:\n%s", tc.wantOut, out)
			}
		})
	}
}

// TestCheckNonInteractivePath_SkelDirs pins that a home dir the base image's
// own skel .bashrc adds is not reported, while any other still is.
func TestCheckNonInteractivePath_SkelDirs(t *testing.T) {
	t.Parallel()
	const (
		sys   = "/usr/local/bin:/usr/bin:/bin"
		local = "/home/dev/.local/bin"
		cargo = "/home/dev/.cargo/bin"
		skel  = "PATH=" + local + ":$PATH\n"
	)
	cases := []struct {
		name, skelRC, login string
		want                int
		wantOut             string
	}{
		{"skel-dir", skel, local + ":" + sys, 0, ""},
		{"skel-dir-and-another", skel, local + ":" + sys + ":" + cargo, 1, "bash -c misses " + cargo + "\n"},
		{"not-in-skel", "", local + ":" + sys, 1, "bash -c misses " + local + "\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			code, out := runNonInteractivePathCheck(t, tc.skelRC, sys, sys, tc.login, sys, sys)
			if code != tc.want || !strings.Contains(out, tc.wantOut) {
				t.Errorf("exit = %d, want %d with %q\n%s", code, tc.want, tc.wantOut, out)
			}
		})
	}
}
