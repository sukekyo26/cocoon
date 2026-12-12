package dockerfile_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/warn"
)

const completionBlock = "if [ -f /usr/share/bash-completion/bash_completion ]; then\n" +
	"  . /usr/share/bash-completion/bash_completion\n" +
	"fi\n"

// bashCompletionRun returns the shell command of the generated
// "Enable bash completion" RUN instruction, without the RUN keyword.
func bashCompletionRun(t *testing.T) string {
	t.Helper()
	got := generateForDedup(t, "bash", nil, warn.New())
	_, after, ok := strings.Cut(got, "# Enable bash completion")
	if !ok {
		t.Fatal("bash Dockerfile has no bash completion RUN")
	}
	var b strings.Builder
	for i, line := range strings.Split(after, "\n")[1:] {
		if i == 0 {
			line = strings.TrimPrefix(line, "RUN ")
		}
		b.WriteString(line)
		b.WriteByte('\n')
		if !strings.HasSuffix(line, `\`) {
			break
		}
	}
	return b.String()
}

// runCompletion runs cmd with HOME set to a directory whose .bashrc holds rc
// and returns the .bashrc afterwards.
func runCompletion(t *testing.T, cmd, rc string, times int) string {
	t.Helper()
	home := t.TempDir()
	rcPath := filepath.Join(home, ".bashrc")
	if err := os.WriteFile(rcPath, []byte(rc), 0o600); err != nil {
		t.Fatal(err)
	}
	for range times {
		c := exec.CommandContext(t.Context(), "sh", "-c", cmd)
		c.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("run: %v\n%s", err, out)
		}
	}
	got, err := os.ReadFile(rcPath)
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

//nolint:paralleltest // generateFixture loads the shared snapshot fixture
func TestGenerate_BashCompletionAppendedOnlyWhenNotLoaded(t *testing.T) {
	cmd := bashCompletionRun(t)
	cases := []struct {
		name   string
		rc     string
		append bool
	}{
		{"debian-ubuntu-skel", "if ! shopt -oq posix; then\n  if [ -f /usr/share/bash-completion/bash_completion ]; then\n    . /usr/share/bash-completion/bash_completion\n  elif [ -f /etc/bash_completion ]; then\n    . /etc/bash_completion\n  fi\nfi\n", false},
		{"source-keyword", "source /usr/share/bash-completion/bash_completion\n", false},
		{"one-liner-after-test", "[ -f /usr/share/bash-completion/bash_completion ] && . /usr/share/bash-completion/bash_completion\n", false},
		{"double-quoted-path", ". \"/usr/share/bash-completion/bash_completion\"\n", false},
		{"etc-bash-completion", ". /etc/bash_completion\n", false},
		{"no-trailing-newline", ". /usr/share/bash-completion/bash_completion", false},
		{"commented-out", "#    . /usr/share/bash-completion/bash_completion\n", true},
		{"single-completion-file", ". /etc/bash_completion.d/git\n", true},
		{"after-inline-comment", "echo hi # . /usr/share/bash-completion/bash_completion\n", true},
		{"empty", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runCompletion(t, cmd, tc.rc, 1)
			want := tc.rc
			if tc.append {
				want += completionBlock
			}
			if got != want {
				t.Errorf(".bashrc after the RUN:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

//nolint:paralleltest // generateFixture loads the shared snapshot fixture
func TestGenerate_BashCompletionRunIsIdempotent(t *testing.T) {
	got := runCompletion(t, bashCompletionRun(t), "", 2)
	if got != completionBlock {
		t.Errorf(".bashrc after two runs:\n%s\nwant one block:\n%s", got, completionBlock)
	}
}
