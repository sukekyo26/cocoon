package e2escript_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// runNonInteractivePathCheck runs e2e/check-noninteractive-path.sh with a
// fake bash that prints loginPath for -lic and cPath otherwise, and a fake sh
// that prints shPath, each between the script's markers. The image PATH is
// the fakes' dir followed by imageDirs.
func runNonInteractivePathCheck(t *testing.T, imageDirs, loginPath, cPath, shPath string) (int, string) {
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
		if err = os.WriteFile(filepath.Join(fakes, name), []byte(body), 0o700); err != nil { //nolint:gosec // test fake must be executable
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), bashPath, script, "bash") //nolint:gosec // repo-internal script
	cmd.Env = []string{"PATH=" + fakes + ":" + imageDirs}
	cmd.Stdin = strings.NewReader("")
	outB, err := cmd.CombinedOutput()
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
		name, image, login, c, sh string
		want                      int
		wantOut                   string
	}{
		{"appended", after, npm + ":" + sys + ":/usr/games:" + npm, after, after, 0, ""},
		{"no-home-dirs", sys, sys + ":/usr/games", sys, sys, 0, ""},
		{"games-only-in-login", after, sys + ":/usr/local/games:" + npm, after, after, 0, ""},
		{"bash-c-misses", after, before, sys, after, 1, "bash -c misses " + npm},
		{"sh-c-misses", after, before, after, sys, 1, "sh -c misses " + npm},
		{"exec-misses", sys, before, before, before, 1, "docker exec misses " + npm},
		{"home-before-system", before, before, before, before, 1, "image PATH puts " + npm + " before /usr/local/sbin"},
		{"home-after-system-only", "/usr/bin:" + npm + ":/opt/x", npm, npm, npm, 0, ""},
		{"login-prints-nothing", after, "", after, after, 2, "printed no PATH"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			code, out := runNonInteractivePathCheck(t, tc.image, tc.login, tc.c, tc.sh)
			if code != tc.want {
				t.Errorf("exit = %d, want %d\n%s", code, tc.want, out)
			}
			if tc.wantOut != "" && !strings.Contains(out, tc.wantOut) {
				t.Errorf("output lacks %q:\n%s", tc.wantOut, out)
			}
		})
	}
}
