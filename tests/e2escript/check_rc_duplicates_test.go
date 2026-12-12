// Package e2escript_test runs e2e/check-rc-duplicates.sh against fixture home
// and skel directories. Only bash is exercised: CI runners have no zsh or fish.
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

func checkScript(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Join(filepath.Dir(thisFile), "..", "..", "e2e", "check-rc-duplicates.sh")
}

// runCheck writes the fixture files (path relative to HOME or SKEL_DIR) and
// returns the script's exit code and combined output.
func runCheck(t *testing.T, shell string, home, skel map[string]string) (int, string) {
	t.Helper()
	homeDir, skelDir := t.TempDir(), t.TempDir()
	for dir, files := range map[string]map[string]string{homeDir: home, skelDir: skel} {
		for name, body := range files {
			p := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	cmd := exec.CommandContext(t.Context(), "bash", checkScript(t), shell) //nolint:gosec // repo-internal script and a test-chosen shell name
	cmd.Env = []string{"HOME=" + homeDir, "SKEL_DIR=" + skelDir, "PATH=" + os.Getenv("PATH")}
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, string(out)
	case errors.As(err, &exit):
		return exit.ExitCode(), string(out)
	default:
		t.Fatalf("run check script: %v", err)
		return 0, ""
	}
}

const debianSkelTerm = "case \"$TERM\" in\n    xterm-color|*-256color) color_prompt=yes;;\nesac\n" +
	"case \"$TERM\" in\nxterm*|rxvt*)\n    PS1=\"x\"\n    ;;\nesac\n"

func TestCheckRCDuplicates(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		home, skel map[string]string
		wantExit   int
		wantOut    []string
	}{
		{
			name:     "skel-own-duplicate-only",
			home:     map[string]string{".bashrc": debianSkelTerm},
			skel:     map[string]string{".bashrc": debianSkelTerm},
			wantExit: 0,
		},
		{
			name:     "added-block-shares-syntax-lines-with-skel",
			home:     map[string]string{".bashrc": "if [ -n a ]; then\n  A=1\nfi\nif [ -n b ]; then\n  B=1\nfi\n"},
			skel:     map[string]string{".bashrc": "if [ -n a ]; then\n  A=1\nfi\n"},
			wantExit: 0,
		},
		{
			name:     "same-setting-twice",
			home:     map[string]string{".bashrc": "export FOO=1\nalias ll='ls -l'\n  export FOO=1\n"},
			wantExit: 1,
			wantOut:  []string{"same line 2 times (skel has 0): export FOO=1", "at ~/.bashrc:1", "at ~/.bashrc:3"},
		},
		{
			name:     "line-with-backslashes-twice",
			home:     map[string]string{".bashrc": `PS1='\[\033[01;32m\]\u\$ '` + "\n" + `PS1='\[\033[01;32m\]\u\$ '` + "\n"},
			wantExit: 1,
			wantOut:  []string{`same line 2 times (skel has 0): PS1='\[\033[01;32m\]\u\$ '`},
		},
		{
			name:     "skel-line-added-again",
			home:     map[string]string{".bashrc": ". /usr/share/bash-completion/bash_completion\n. /usr/share/bash-completion/bash_completion\n"},
			skel:     map[string]string{".bashrc": ". /usr/share/bash-completion/bash_completion\n"},
			wantExit: 1,
			wantOut:  []string{"same line 2 times (skel has 1)"},
		},
		{
			name:     "same-path-dir-written-differently",
			home:     map[string]string{".bashrc": "export PATH=\"/opt/x/bin:$PATH\"\nPATH=/opt/x/bin:$PATH\n"},
			wantExit: 1,
			wantOut:  []string{"PATH holds /opt/x/bin twice"},
		},
		{
			name: "self-deduping-source-twice",
			home: map[string]string{
				"env":     "case \":$PATH:\" in *:/opt/y:*) ;; *) PATH=/opt/y:$PATH ;; esac\n",
				".bashrc": ". \"$HOME/env\"\n. \"$HOME/env\"\n",
			},
			wantExit: 1,
			wantOut:  []string{"same line 2 times (skel has 0): . \"$HOME/env\""},
		},
		{
			name:     "comment-and-blank-lines-repeat",
			home:     map[string]string{".bashrc": "# note\n\n# note\n\n"},
			wantExit: 0,
		},
		{
			name: "login-profile-adds-the-same-dir",
			home: map[string]string{
				".bashrc":  "export PATH=\"$HOME/.local/bin:$PATH\"\n",
				".profile": "PATH=\"$HOME/.local/bin:$PATH\"\n. \"$HOME/.bashrc\"\n",
			},
			wantExit: 0,
		},
		{
			name:     "starting-path-dir-added",
			home:     map[string]string{".bashrc": "export PATH=\"/usr/bin:$PATH\"\n"},
			wantExit: 0,
		},
		{
			name:     "no-rc-file",
			wantExit: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			exit, out := runCheck(t, "bash", tc.home, tc.skel)
			if exit != tc.wantExit {
				t.Fatalf("exit = %d, want %d\n%s", exit, tc.wantExit, out)
			}
			for _, want := range tc.wantOut {
				if !strings.Contains(out, want) {
					t.Errorf("output missing %q:\n%s", want, out)
				}
			}
		})
	}
}

func TestCheckRCDuplicatesRejectsUnknownShell(t *testing.T) {
	t.Parallel()
	exit, out := runCheck(t, "tcsh", nil, nil)
	if exit != 2 || !strings.Contains(out, "unknown shell 'tcsh'") {
		t.Errorf("exit = %d, output %q; want 2 and the unknown-shell message", exit, out)
	}
}
