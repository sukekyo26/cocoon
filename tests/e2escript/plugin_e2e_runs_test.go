package e2escript_test

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const pluginE2EWorkflowPath = ".github/workflows/plugin-e2e.yml"

// buildStepRun returns the run of the plugin-e2e.yml build step that calls
// e2e/docker-roundtrip.sh.
func buildStepRun(t *testing.T) string {
	t.Helper()
	return workflowStepRun(t, pluginE2EWorkflowPath, "build", "e2e/docker-roundtrip.sh")
}

// workflowStepRun returns the run of the step that has marker in it, of job in
// the workflow file at workflow.
func workflowStepRun(t *testing.T, workflow, job, marker string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(repoRoot(t), workflow))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs map[string]struct {
			Steps []struct {
				Run string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(body, &wf); err != nil {
		t.Fatal(err)
	}
	j, ok := wf.Jobs[job]
	if !ok {
		t.Fatalf("%s has no %s job", workflow, job)
	}
	for _, s := range j.Steps {
		if strings.Contains(s.Run, marker) {
			return s.Run
		}
	}
	t.Fatalf("no %s step of %s runs %s", job, workflow, marker)
	return ""
}

// runBuildStep runs script, a build step's run, for plugin on image and arch in a tree
// whose e2e/docker-roundtrip.sh records the environment of each call. It
// returns the records, one per call, and the step's output and error.
func runBuildStep(t *testing.T, script, image, arch, plugin string) ([]string, string, error) {
	t.Helper()
	root := writeTree(t, map[string]string{
		"e2e/docker-roundtrip.sh": `printf '%s %s only=%s scripts=%s\n' "$PIN_MODE" "$LOGIN_SHELL" "${PLUGIN_PACKAGES_ONLY:-}" "${PLUGIN_SCRIPTS:-}" >>"$GITHUB_WORKSPACE/calls"` + "\n",
		"e2e/arm64-pin-only.txt":  "# latest does not install on arm64\npinonly\n",
		"step.sh":                 script,
	})
	cmd := exec.CommandContext(t.Context(), "bash", filepath.Join(root, "step.sh")) //nolint:gosec // the repo's own workflow step
	cmd.Env = []string{"GITHUB_WORKSPACE=" + root, "IMAGE=" + image, "ARCH=" + arch, "PLUGIN=" + plugin, "PATH=" + os.Getenv("PATH")}
	out, err := combinedOutput(cmd)
	calls, rerr := os.ReadFile(filepath.Join(root, "calls"))
	if rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
		t.Fatal(rerr)
	}
	return strings.Split(strings.TrimSuffix(string(calls), "\n"), "\n"), string(out), err
}

// TestPluginE2EBuildRuns pins the docker-roundtrip.sh runs each plugin-e2e.yml
// build job makes: on debian amd64 the latest bash run builds the inline
// Dockerfile and the latest zsh run leaves out the default package categories;
// arm64 leaves out the inline run, and builds only the pin for an
// arm64-pin-only plugin; amazonlinux leaves out the latest bash run.
func TestPluginE2EBuildRuns(t *testing.T) {
	t.Parallel()
	script := buildStepRun(t)
	cases := []struct {
		image, arch, plugin string
		want                []string
	}{
		{"debian", "amd64", "helm", []string{
			"pinned bash only= scripts=",
			"latest bash only= scripts=inline",
			"latest zsh only=1 scripts=",
		}},
		{"debian", "amd64", "pinonly", []string{
			"pinned bash only= scripts=",
			"latest bash only= scripts=inline",
			"latest zsh only=1 scripts=",
		}},
		{"amazonlinux", "amd64", "helm", []string{
			"pinned bash only= scripts=",
			"latest zsh only=1 scripts=",
		}},
		{"debian", "arm64", "helm", []string{
			"pinned bash only= scripts=",
			"latest bash only=1 scripts=",
		}},
		{"debian", "arm64", "pinonly", []string{
			"pinned bash only= scripts=",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.image+"/"+tc.arch+"/"+tc.plugin, func(t *testing.T) {
			t.Parallel()
			got, out, err := runBuildStep(t, script, tc.image, tc.arch, tc.plugin)
			if err != nil {
				t.Fatalf("build step: %v\n%s", err, out)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("docker-roundtrip.sh calls =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

// TestPluginE2EBuildRunsUnknownOption pins that a mistyped run option stops
// the build step before its first build, instead of building that run
// without it.
func TestPluginE2EBuildRunsUnknownOption(t *testing.T) {
	t.Parallel()
	const run, typo = `"latest bash inline" "latest zsh plugin-packages-only"`, `"latest bash inline" "latest zsh plugin-packages-onl"`
	script := buildStepRun(t)
	if n := strings.Count(script, run); n != 1 {
		t.Fatalf("the build step has %s %d times, want once", run, n)
	}
	got, out, err := runBuildStep(t, strings.Replace(script, run, typo, 1), "debian", "amd64", "helm")
	if err == nil {
		t.Fatalf("build step with %s succeeded, want it to fail\n%s", typo, out)
	}
	if !strings.Contains(out, "unknown run option: plugin-packages-onl") {
		t.Errorf("output does not name the option:\n%s", out)
	}
	if !slices.Equal(got, []string{""}) {
		t.Errorf("docker-roundtrip.sh ran before the check: %q", got)
	}
}
