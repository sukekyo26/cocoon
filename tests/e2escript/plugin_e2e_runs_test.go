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
	body, err := os.ReadFile(filepath.Join(repoRoot(t), pluginE2EWorkflowPath))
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
	build, ok := wf.Jobs["build"]
	if !ok {
		t.Fatalf("%s has no build job", pluginE2EWorkflowPath)
	}
	for _, s := range build.Steps {
		if strings.Contains(s.Run, "e2e/docker-roundtrip.sh") {
			return s.Run
		}
	}
	t.Fatalf("no build step of %s runs e2e/docker-roundtrip.sh", pluginE2EWorkflowPath)
	return ""
}

// runBuildStep runs script, a build step's run, for plugin on arch in a tree
// whose e2e/docker-roundtrip.sh records the environment of each call. It
// returns the records, one per call, and the step's output and error.
func runBuildStep(t *testing.T, script, arch, plugin string) ([]string, string, error) {
	t.Helper()
	root := writeTree(t, map[string]string{
		"e2e/docker-roundtrip.sh": `printf '%s %s apt=%s scripts=%s\n' "$PIN_MODE" "$LOGIN_SHELL" "${PLUGIN_APT_ONLY:-}" "${PLUGIN_SCRIPTS:-}" >>"$GITHUB_WORKSPACE/calls"` + "\n",
		"e2e/arm64-pin-only.txt":  "# latest does not install on arm64\npinonly\n",
		"step.sh":                 script,
	})
	cmd := exec.CommandContext(t.Context(), "bash", filepath.Join(root, "step.sh")) //nolint:gosec // the repo's own workflow step
	cmd.Env = []string{"GITHUB_WORKSPACE=" + root, "ARCH=" + arch, "PLUGIN=" + plugin, "PATH=" + os.Getenv("PATH")}
	out, err := combinedOutput(cmd)
	calls, rerr := os.ReadFile(filepath.Join(root, "calls"))
	if rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
		t.Fatal(rerr)
	}
	return strings.Split(strings.TrimSuffix(string(calls), "\n"), "\n"), string(out), err
}

// TestPluginE2EBuildRuns pins the docker-roundtrip.sh runs each plugin-e2e.yml
// build job makes: on amd64 the latest bash run builds the inline Dockerfile
// and the latest zsh run leaves out the default apt categories; arm64 leaves
// out the inline run, and builds only the pin for an arm64-pin-only plugin.
func TestPluginE2EBuildRuns(t *testing.T) {
	t.Parallel()
	script := buildStepRun(t)
	cases := []struct {
		arch, plugin string
		want         []string
	}{
		{"amd64", "helm", []string{
			"pinned bash apt= scripts=",
			"latest bash apt= scripts=inline",
			"latest zsh apt=1 scripts=",
			"latest fish apt= scripts=",
		}},
		{"amd64", "pinonly", []string{
			"pinned bash apt= scripts=",
			"latest bash apt= scripts=inline",
			"latest zsh apt=1 scripts=",
			"latest fish apt= scripts=",
		}},
		{"arm64", "helm", []string{
			"pinned bash apt= scripts=",
			"latest bash apt=1 scripts=",
		}},
		{"arm64", "pinonly", []string{
			"pinned bash apt= scripts=",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.arch+"/"+tc.plugin, func(t *testing.T) {
			t.Parallel()
			got, out, err := runBuildStep(t, script, tc.arch, tc.plugin)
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
	const run, typo = `"latest fish"`, `"latest fish inlin"`
	script := buildStepRun(t)
	if n := strings.Count(script, run); n != 1 {
		t.Fatalf("the build step has %s %d times, want once", run, n)
	}
	got, out, err := runBuildStep(t, strings.Replace(script, run, typo, 1), "amd64", "helm")
	if err == nil {
		t.Fatalf("build step with %s succeeded, want it to fail\n%s", typo, out)
	}
	if !strings.Contains(out, "unknown run option: inlin") {
		t.Errorf("output does not name the option:\n%s", out)
	}
	if !slices.Equal(got, []string{""}) {
		t.Errorf("docker-roundtrip.sh ran before the check: %q", got)
	}
}
