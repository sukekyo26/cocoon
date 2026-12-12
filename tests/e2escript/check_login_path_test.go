package e2escript_test

import (
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// runLoginPathCheck runs e2e/check-login-path.sh with fake bash, sh and su
// that print loginPath, shPath and suPath (exit 1 when empty), and returns the
// exit code and output. The image PATH is the fakes' dir followed by
// imageDirs; FAKES in the printed paths stands for that dir. A non-empty
// suUser is passed as the script's second argument.
func runLoginPathCheck(t *testing.T, shell, suUser, imageDirs, loginPath, shPath, suPath string) (int, string) {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	script := filepath.Join(filepath.Dir(thisFile), "..", "..", "e2e", "check-login-path.sh")
	bashPath, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	fakes := t.TempDir()
	for name, out := range map[string]string{"bash": loginPath, "sh": shPath, "su": suPath} {
		out = strings.ReplaceAll(out, "FAKES", fakes)
		body := "#!/bin/sh\n[ -n '" + out + "' ] || exit 1\nprintf %s '" + out + "'\n"
		writeFake(t, filepath.Join(fakes, name), body)
	}
	args := []string{script, shell}
	if suUser != "" {
		args = append(args, suUser)
	}
	cmd := exec.CommandContext(t.Context(), bashPath, args...) //nolint:gosec // repo-internal script and test-chosen args
	cmd.Env = []string{"PATH=" + fakes + ":" + imageDirs}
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

func TestCheckLoginPath(t *testing.T) {
	t.Parallel()
	const image = "/home/dev/.bun/bin:/usr/local/sbin:/usr/bin:/bin"
	cases := []struct {
		name, shell, suUser, login, sh, su string
		want                               int
		wantOut                            string
	}{
		{"all-kept", "bash", "", "FAKES:" + image + ":/usr/games", "FAKES:/extra:" + image, "", 0, ""},
		{"login-drops", "bash", "", "FAKES:/usr/bin:/bin", "FAKES:" + image, "", 1, "bash -lc drops /home/dev/.bun/bin /usr/local/sbin"},
		{"sh-drops", "bash", "", "FAKES:" + image, "FAKES:/usr/bin:/bin:/usr/local/sbin", "", 1, "sh -lc drops /home/dev/.bun/bin"},
		{"login-fails", "bash", "", "", "FAKES:" + image, "", 2, ""},
		{"unknown-shell", "tcsh", "", "FAKES:" + image, "FAKES:" + image, "", 2, "unknown shell 'tcsh'"},
		// The su mode checks su - only: a login shell that drops dirs is not run.
		{"su-kept", "zsh", "dev", "", "", "FAKES:" + image, 0, ""},
		{"su-drops", "fish", "dev", "", "", "FAKES:/usr/bin:/bin", 1, "su - dev -c drops /home/dev/.bun/bin /usr/local/sbin"},
		{"su-fails", "bash", "dev", "FAKES:" + image, "FAKES:" + image, "", 2, ""},
		{"su-unknown-shell", "tcsh", "dev", "", "", "FAKES:" + image, 2, "unknown shell 'tcsh'"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			code, out := runLoginPathCheck(t, tc.shell, tc.suUser, image, tc.login, tc.sh, tc.su)
			if code != tc.want {
				t.Errorf("exit = %d, want %d\n%s", code, tc.want, out)
			}
			if tc.wantOut != "" && !strings.Contains(out, tc.wantOut) {
				t.Errorf("output lacks %q:\n%s", tc.wantOut, out)
			}
		})
	}
}
