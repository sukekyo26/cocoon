package e2escript_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const detectPath = "e2e/plugin-e2e-detect.sh"

// detectCatalog is a catalog with each way a plugin can stand to the
// cocoon_rc_add definition: helm and plain do not call it, alpha calls it from
// an install script and beta from install_user.sh (and is arm64-excluded),
// heavy calls it but is excluded from the automatic runs.
func detectCatalog() map[string]string {
	return map[string]string{
		catalogPath + "/helm/install.archive.sh": "#!/bin/sh\necho helm\n",
		catalogPath + "/plain/install.binary.sh": "#!/bin/sh\necho plain\n",
		catalogPath + "/alpha/install.binary.sh": "#!/bin/sh\ncocoon_rc_add 'eval \"$(alpha init)\"'\n",
		catalogPath + "/beta/install_user.sh":    "#!/bin/sh\n  cocoon_rc_add 'eval \"$(beta init)\"'\n",
		catalogPath + "/heavy/install.binary.sh": "#!/bin/sh\ncocoon_rc_add 'export HEAVY=1'\n",
		"e2e/plugin-e2e-exclude.txt":             "# too heavy\nheavy\n",
		"e2e/arm64-exclude.txt":                  "beta\n",
	}
}

// detectTree copies plugin-e2e-detect.sh into a new root next to files.
func detectTree(t *testing.T, files map[string]string) string {
	t.Helper()
	script, err := os.ReadFile(filepath.Join(repoRoot(t), detectPath))
	if err != nil {
		t.Fatal(err)
	}
	all := maps.Clone(files)
	all[detectPath] = string(script)
	return writeTree(t, all)
}

// runDetect runs plugin-e2e-detect.sh under root with changed on stdin and
// returns its exit code, its stdout and its stderr.
func runDetect(t *testing.T, root, event, dispatch, changed string) (int, string, string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "bash", filepath.Join(root, detectPath)) //nolint:gosec // a copy of the repo's own script
	cmd.Env = []string{"EVENT=" + event, "DISPATCH_PLUGIN=" + dispatch, "PATH=" + os.Getenv("PATH")}
	cmd.Stdin = strings.NewReader(changed)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	forkMu.RLock()
	err := cmd.Start()
	forkMu.RUnlock()
	if err == nil {
		err = cmd.Wait()
	}
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, stdout.String(), stderr.String()
	case errors.As(err, &exit):
		return exit.ExitCode(), stdout.String(), stderr.String()
	default:
		t.Fatalf("run plugin-e2e-detect.sh: %v", err)
		return 0, "", ""
	}
}

// detectJobs reads the include= and any= lines of stdout and returns the jobs
// as "<plugin>/<arch>" and any.
func detectJobs(t *testing.T, stdout string) ([]string, string) {
	t.Helper()
	var include, anyJob string
	for line := range strings.Lines(stdout) {
		line = strings.TrimSuffix(line, "\n")
		if v, ok := strings.CutPrefix(line, "include="); ok {
			include = v
		}
		if v, ok := strings.CutPrefix(line, "any="); ok {
			anyJob = v
		}
	}
	var entries []struct{ Plugin, Arch string }
	if err := json.Unmarshal([]byte(include), &entries); err != nil {
		t.Fatalf("include= is not a JSON list: %v\nstdout:\n%s", err, stdout)
	}
	jobs := make([]string, 0, len(entries))
	for _, e := range entries {
		jobs = append(jobs, e.Plugin+"/"+e.Arch)
	}
	return jobs, anyJob
}

func TestPluginE2EDetect(t *testing.T) {
	t.Parallel()
	const (
		rcAdd   = "internal/generate/dockerfile/rcadd.sh"
		scripts = "internal/generate/dockerfile/scripts.go"
	)
	callers := []string{"alpha/amd64", "alpha/arm64", "beta/amd64"}
	onlyHeavyCalls := detectCatalog()
	delete(onlyHeavyCalls, catalogPath+"/alpha/install.binary.sh")
	delete(onlyHeavyCalls, catalogPath+"/beta/install_user.sh")
	cases := []struct {
		name, event, dispatch string
		tree                  map[string]string
		changed               []string
		want                  []string
		wantStderr            string
	}{
		{
			name: "rcadd.sh builds the callers", event: "pull_request", changed: []string{rcAdd},
			want: callers, wantStderr: "skipping heavy",
		},
		{name: "scripts.go builds the callers", event: "pull_request", changed: []string{scripts}, want: callers},
		{
			name: "other generator file builds nothing", event: "pull_request",
			changed: []string{"internal/generate/dockerfile/plugins.go"}, want: []string{},
		},
		{
			name: "a path ending in scripts.go builds nothing", event: "pull_request",
			changed: []string{"internal/generate/pluginscripts.go"}, want: []string{},
		},
		{
			name: "a path that only starts with a definition builds nothing", event: "pull_request",
			changed: []string{scripts + ".orig"}, want: []string{},
		},
		{
			name: "a path that only ends with a definition builds nothing", event: "pull_request",
			changed: []string{"vendor/" + rcAdd}, want: []string{},
		},
		{
			name: "a changed caller is built once", event: "pull_request",
			changed: []string{catalogPath + "/alpha/plugin.toml", rcAdd}, want: callers,
		},
		{
			name: "changed plugins and callers add up", event: "pull_request",
			changed: []string{catalogPath + "/plain/plugin.toml", rcAdd},
			want:    append(append([]string{}, callers...), "plain/amd64", "plain/arm64"),
		},
		{
			name: "no caller left smokes helm", event: "pull_request", tree: onlyHeavyCalls,
			changed: []string{rcAdd}, want: []string{"helm/amd64", "helm/arm64"},
		},
		{
			name: "detect script smokes helm", event: "pull_request",
			changed: []string{detectPath}, want: []string{"helm/amd64", "helm/arm64"},
		},
		{
			name: "unrelated change builds nothing", event: "pull_request",
			changed: []string{"README.md"}, want: []string{},
		},
		{
			name: "schedule builds all but heavy", event: "schedule",
			want: []string{"alpha/amd64", "alpha/arm64", "beta/amd64", "helm/amd64", "helm/arm64", "plain/amd64", "plain/arm64"},
		},
		{
			name: "dispatch builds a named heavy plugin", event: "workflow_dispatch", dispatch: "heavy",
			want: []string{"heavy/amd64", "heavy/arm64"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tree := tc.tree
			if tree == nil {
				tree = detectCatalog()
			}
			root := detectTree(t, tree)
			changed := strings.Join(tc.changed, "\n")
			code, stdout, stderr := runDetect(t, root, tc.event, tc.dispatch, changed)
			if code != 0 {
				t.Fatalf("exit %d\nstderr:\n%s", code, stderr)
			}
			jobs, anyJob := detectJobs(t, stdout)
			if strings.Join(jobs, " ") != strings.Join(tc.want, " ") {
				t.Errorf("jobs = %q, want %q\nstderr:\n%s", jobs, tc.want, stderr)
			}
			if wantAny := map[bool]string{true: "true", false: "false"}[len(tc.want) > 0]; anyJob != wantAny {
				t.Errorf("any = %q, want %q", anyJob, wantAny)
			}
			if !strings.Contains(stderr, tc.wantStderr) {
				t.Errorf("stderr does not have %q:\n%s", tc.wantStderr, stderr)
			}
		})
	}
}

func TestPluginE2EDetectFails(t *testing.T) {
	t.Parallel()
	noScripts := map[string]string{
		catalogPath + "/helm/plugin.toml": "",
		"e2e/plugin-e2e-exclude.txt":      "",
		"e2e/arm64-exclude.txt":           "",
	}
	cases := []struct {
		name, event string
		tree        map[string]string
		changed     string
		wantStderr  string
	}{
		{name: "unknown event", event: "push", tree: detectCatalog(), wantStderr: "unsupported event: push"},
		{
			name: "unreadable catalog scripts", event: "pull_request", tree: noScripts,
			changed: "internal/generate/dockerfile/rcadd.sh", wantStderr: "could not search",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			code, stdout, stderr := runDetect(t, detectTree(t, tc.tree), tc.event, "", tc.changed)
			if code != 1 {
				t.Fatalf("exit %d, want 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
			if strings.Contains(stdout, "include=") {
				t.Errorf("printed a matrix on failure:\n%s", stdout)
			}
			if !strings.Contains(stderr, tc.wantStderr) {
				t.Errorf("stderr does not have %q:\n%s", tc.wantStderr, stderr)
			}
		})
	}
}
