package e2escript_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	e2eWorkflowPath  = ".github/workflows/e2e.yml"
	e2eDetectPath    = "e2e/e2e-detect.sh"
	changedFilesPath = "e2e/changed-files.sh"
)

// TestE2EDetect pins which changes run the Docker legs of e2e.yml: all but a
// pull request whose every path is known to be a document.
func TestE2EDetect(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, event, changed string
		want                 string
	}{
		{"documents of every kind", "pull_request", "README.md\ninternal/config/testdata/README.md\ndocs/assets/a.svg\nsite/en/index.yaml\n.floe/repository.yaml\nLICENSE\n", "false"},
		{"one document", "pull_request", "docs/README.ja.md\n", "false"},
		{"no newline at the end", "pull_request", "README.md", "false"},
		{"a non-ASCII document", "pull_request", "docs/é.png\n", "false"},
		{"a document with spaces", "pull_request", "docs/ a b .png\n", "false"},
		{"Go code", "pull_request", "internal/cli/gen/cmd.go\n", "true"},
		{"code first, then a document", "pull_request", "go.mod\nREADME.md\n", "true"},
		{"code last, without a newline", "pull_request", "README.md\ngo.mod", "true"},
		{"the workflow", "pull_request", e2eWorkflowPath + "\n", "true"},
		{"VERSION", "pull_request", "CHANGELOG.md\nVERSION\n", "true"},
		{"a file named like a document directory", "pull_request", "docs.go\n", "true"},
		{"docs below another directory", "pull_request", "internal/docs/x.go\n", "true"},
		{"a directory that ends in docs", "pull_request", "mydocs/x\n", "true"},
		{"a directory that starts with .floe", "pull_request", ".floe2/x\n", "true"},
		{"LICENSE below a directory", "pull_request", "internal/LICENSE\n", "true"},
		{"LICENSE with an extension", "pull_request", "LICENSE.go\n", "true"},
		{".md inside the name", "pull_request", "README.md.sh\n", "true"},
		{"a document git quotes", "pull_request", "\"docs/a\\tb.md\"\n", "true"},
		{"no path", "pull_request", "", "true"},
		{"dispatch", "workflow_dispatch", "", "true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			code, stdout, stderr := runE2EDetect(t, tc.event, tc.changed)
			if want := "run=" + tc.want + "\n"; code != 0 || stdout != want {
				t.Errorf("exit %d, stdout = %q, want 0 and %q\nstderr:\n%s", code, stdout, want, stderr)
			}
		})
	}
}

func TestE2EDetectUnknownEvent(t *testing.T) {
	t.Parallel()
	code, stdout, stderr := runE2EDetect(t, "push", "README.md\n")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "unsupported event: push") {
		t.Errorf("exit %d, stdout = %q, want 1 and nothing\nstderr:\n%s", code, stdout, stderr)
	}
}

func runE2EDetect(t *testing.T, event, changed string) (int, string, string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "bash", filepath.Join(repoRoot(t), e2eDetectPath)) //nolint:gosec // the repo's own script
	cmd.Env = []string{"EVENT=" + event, "PATH=" + os.Getenv("PATH")}
	cmd.Stdin = strings.NewReader(changed)
	return runCommand(t, cmd)
}

// TestChangedFiles pins the paths changed-files.sh prints for a pull request: a
// non-ASCII one as it is (git quotes it by default), a moved file under both
// names, and none that only the base branch changed.
func TestChangedFiles(t *testing.T) {
	t.Parallel()
	const (
		nonASCII = "internal/generate/dockerfile/é.go"
		code     = "internal/moved.go"
		document = "docs/moved.md"
	)
	script, err := os.ReadFile(filepath.Join(repoRoot(t), changedFilesPath))
	if err != nil {
		t.Fatal(err)
	}
	root := writeTree(t, map[string]string{
		changedFilesPath: string(script),
		nonASCII:         "base\n",
		code:             strings.Repeat("the same text\n", 20),
		"README.md":      "base\n",
	})
	// The git config of the machine running the test must not set
	// core.quotePath or diff.renames.
	env := []string{
		"HOME=" + t.TempDir(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
		"PATH=" + os.Getenv("PATH"),
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir, cmd.Env = root, env
		out, err := combinedOutput(cmd)
		if err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}
	put := func(path string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(path)), []byte("changed\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "base")
	git("add", "-A")
	git("commit", "-qm", "start")
	git("switch", "-qc", "pr")
	put(nonASCII)
	if err := os.Mkdir(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	git("mv", code, document)
	git("add", "-A")
	git("commit", "-qm", "pr")
	head := git("rev-parse", "HEAD")
	git("switch", "-q", "base")
	put("README.md")
	git("commit", "-qam", "base goes on")
	base := git("rev-parse", "HEAD")

	for _, tc := range []struct {
		name, event, base string
		wantOK            bool
		want              []string
	}{
		{"pull request", "pull_request", base, true, []string{document, nonASCII, code}},
		{"another event", "workflow_dispatch", "", true, nil},
		{"a commit git does not have", "pull_request", strings.Repeat("1", 40), false, nil},
		{"no base", "pull_request", "", false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.CommandContext(t.Context(), "bash", filepath.Join(root, changedFilesPath)) //nolint:gosec // a copy of the repo's own script
			cmd.Env = slices.Concat(env, []string{"EVENT=" + tc.event, "BASE_SHA=" + tc.base, "HEAD_SHA=" + head})
			exit, stdout, stderr := runCommand(t, cmd)
			if (exit == 0) != tc.wantOK {
				t.Fatalf("exit %d, want ok = %v\nstderr:\n%s", exit, tc.wantOK, stderr)
			}
			if got := strings.Fields(stdout); !slices.Equal(got, tc.want) {
				t.Errorf("paths = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestDetectSteps pins the detect step of both workflows: it hands the detect
// script what changed-files.sh prints, and fails when changed-files.sh fails
// after a part of the paths, which may all be documents.
func TestDetectSteps(t *testing.T) {
	t.Parallel()
	for workflow, script := range map[string]string{e2eWorkflowPath: e2eDetectPath, pluginE2EWorkflowPath: detectPath} {
		for _, exit := range []string{"0", "1"} {
			t.Run(filepath.Base(workflow)+"/changed-files exit "+exit, func(t *testing.T) {
				t.Parallel()
				root := writeTree(t, map[string]string{
					changedFilesPath: "echo README.md\nexit " + exit + "\n",
					script:           "sed 's/^/got=/'\n",
					"step.sh":        workflowStepRun(t, workflow, "detect", script),
				})
				output := filepath.Join(root, "output")
				cmd := exec.CommandContext(t.Context(), "bash", "-e", "step.sh")
				cmd.Dir = root
				cmd.Env = []string{"GITHUB_OUTPUT=" + output, "PATH=" + os.Getenv("PATH")}
				code, _, stderr := runCommand(t, cmd)
				if (code == 0) != (exit == "0") {
					t.Fatalf("the step exits %d when changed-files.sh exits %s\n%s", code, exit, stderr)
				}
				got, err := os.ReadFile(output)
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != "got=README.md\n" {
					t.Errorf("GITHUB_OUTPUT = %q", got)
				}
			})
		}
	}
}

// TestResultSteps pins the required check of both workflows: it passes only
// when detect succeeded and the jobs it chose succeeded, or were skipped as it
// chose none.
func TestResultSteps(t *testing.T) {
	t.Parallel()
	results := []string{"success", "failure", "cancelled", "skipped"}
	for _, wf := range []struct{ path, chosen, jobs string }{
		{e2eWorkflowPath, "RUN", "LEGS_RESULT"},
		{pluginE2EWorkflowPath, "ANY", "BUILD_RESULT"},
	} {
		script := workflowStepRun(t, wf.path, "result", "$DETECT_RESULT")
		for _, detect := range results {
			for _, chosen := range []string{"true", "false", ""} {
				for _, jobs := range results {
					state := detect + ":" + chosen + ":" + jobs
					t.Run(filepath.Base(wf.path)+"/"+state, func(t *testing.T) {
						t.Parallel()
						cmd := exec.CommandContext(t.Context(), "bash", "-ec", script)
						cmd.Env = []string{"DETECT_RESULT=" + detect, wf.chosen + "=" + chosen, wf.jobs + "=" + jobs, "PATH=" + os.Getenv("PATH")}
						code, stdout, stderr := runCommand(t, cmd)
						want := state == "success:true:success" || state == "success:false:skipped"
						if (code == 0) != want {
							t.Errorf("exit %d, want pass = %v\n%s%s", code, want, stdout, stderr)
						}
					})
				}
			}
		}
	}
}
