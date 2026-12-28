package e2escript_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/e2edata"
)

const (
	detectPath        = "e2e/plugin-e2e-detect.sh"
	generatorListPath = "e2e/plugin-e2e-generator-files.txt"
)

// generatorReps are the jobs of the plugins detect builds when a generator
// file changed (generator_reps in plugin-e2e-detect.sh), in its sorted order.
var generatorReps = []string{
	"bun/amd64", "bun/arm64", "docker-cli/amd64", "docker-cli/arm64",
	"helm/amd64", "helm/arm64", "node/amd64", "node/arm64",
}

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

// detectTree copies plugin-e2e-detect.sh and the repo's list of generator
// files into a new root next to files.
func detectTree(t *testing.T, files map[string]string) string {
	t.Helper()
	all := maps.Clone(files)
	for _, p := range []string{detectPath, generatorListPath} {
		body, err := os.ReadFile(filepath.Join(repoRoot(t), p))
		if err != nil {
			t.Fatal(err)
		}
		all[p] = string(body)
	}
	return writeTree(t, all)
}

// generatorFiles returns the paths of the repo's list of generator files.
func generatorFiles(t *testing.T) []string {
	t.Helper()
	return e2edata.IDs(t, filepath.Join(repoRoot(t), generatorListPath))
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

// detectJobs reads the include= and any= lines of stdout and returns the debian
// jobs as "<plugin>/<arch>" and any. It fails the test unless each plugin has one
// amazonlinux job too, on amd64.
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
	var entries []struct {
		Plugin, Arch, Image string
		Version             string `json:"image-version"`
		RunsOn              string `json:"runs-on"`
	}
	if err := json.Unmarshal([]byte(include), &entries); err != nil {
		t.Fatalf("include= is not a JSON list: %v\nstdout:\n%s", err, stdout)
	}
	jobs := make([]string, 0, len(entries))
	var plugins, onDnf []string
	runners := map[string]string{"amd64": "ubuntu-latest", "arm64": "ubuntu-24.04-arm"}
	for _, e := range entries {
		if e.RunsOn != runners[e.Arch] {
			t.Errorf("%s on %s runs on %q", e.Plugin, e.Arch, e.RunsOn)
		}
		switch e.Image + ":" + e.Version {
		case "debian:12":
			jobs = append(jobs, e.Plugin+"/"+e.Arch)
			if e.Arch == "amd64" {
				plugins = append(plugins, e.Plugin)
			}
		case "amazonlinux:2023":
			onDnf = append(onDnf, e.Plugin)
			if e.Arch != "amd64" {
				t.Errorf("%s is built on amazonlinux %s", e.Plugin, e.Arch)
			}
		default:
			t.Errorf("%s is built on %s:%s", e.Plugin, e.Image, e.Version)
		}
	}
	if !slices.Equal(onDnf, plugins) {
		t.Errorf("amazonlinux builds %q, debian %q", onDnf, plugins)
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
	type detectCase struct {
		name, event, dispatch string
		tree                  map[string]string
		changed               []string
		want                  []string
		wantStderr            string
	}
	excludedReps := detectCatalog()
	excludedReps["e2e/plugin-e2e-exclude.txt"] = "heavy\nnode\n"
	excludedReps["e2e/arm64-exclude.txt"] = "beta\nbun\n"
	cases := []detectCase{
		{
			name: "rcadd.sh builds the callers", event: "pull_request", changed: []string{rcAdd},
			want: callers, wantStderr: "skipping heavy",
		},
		{
			name: "scripts.go builds the callers and the representatives", event: "pull_request",
			changed: []string{scripts}, want: append(append([]string{}, callers...), generatorReps...),
		},
		{
			name: "a path ending in scripts.go builds the representatives, not the callers", event: "pull_request",
			changed: []string{"internal/generate/pluginscripts.go"}, want: generatorReps,
		},
		{
			name: "a new file in the generator directory builds the representatives", event: "pull_request",
			changed: []string{"internal/generate/dockerfile/userdirs.go"}, want: generatorReps,
		},
		{
			name: "a test file in the generator directory builds nothing", event: "pull_request",
			changed: []string{"internal/generate/dockerfile/plugins_test.go"}, want: []string{},
		},
		{
			name: "a file below the generator directory builds nothing", event: "pull_request",
			changed: []string{"internal/generate/dockerfile/sub/x.go"}, want: []string{},
		},
		{
			name: "a listed path inside another path builds nothing", event: "pull_request",
			changed: []string{"vendor/internal/plugin/method.go", "internal/plugin/method.go.orig"}, want: []string{},
		},
		{
			name: "an unlisted generate or plugin file builds nothing", event: "pull_request",
			changed: []string{"internal/generate/compose/compose.go", "internal/plugin/validate.go"}, want: []string{},
		},
		{
			name: "a generator file and a changed plugin add up", event: "pull_request",
			changed: []string{"internal/generate/dockerfile/plugins.go", catalogPath + "/plain/plugin.toml"},
			want:    append(append([]string{}, generatorReps...), "plain/amd64", "plain/arm64"),
		},
		{
			name: "the exclusion lists apply to the representatives", event: "pull_request", tree: excludedReps,
			changed: []string{"internal/generate/dockerfile/plugins.go"},
			want:    []string{"bun/amd64", "docker-cli/amd64", "docker-cli/arm64", "helm/amd64", "helm/arm64"}, wantStderr: "skipping node",
		},
		{
			name: "the generator list smokes helm", event: "pull_request",
			changed: []string{generatorListPath}, want: []string{"helm/amd64", "helm/arm64"},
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
		{
			name: "dispatch builds a named arm64-excluded plugin on amd64", event: "workflow_dispatch", dispatch: "beta",
			want: []string{"beta/amd64"},
		},
		{
			name: "dispatch without a plugin builds all but heavy", event: "workflow_dispatch",
			want:       []string{"alpha/amd64", "alpha/arm64", "beta/amd64", "helm/amd64", "helm/arm64", "plain/amd64", "plain/arm64"},
			wantStderr: "skipping heavy",
		},
	}
	// Each listed file, the generator directory's files, and a renamed one
	// (git diff lists only its new name).
	paths := generatorFiles(t)
	for _, f := range []string{"plugins.go", "dockerfile.go", "install.go"} {
		paths = append(paths, "internal/generate/dockerfile/"+f)
	}
	generated := make([]detectCase, 0, len(paths))
	for _, p := range paths {
		generated = append(generated, detectCase{
			name: p + " builds the representatives", event: "pull_request", changed: []string{p}, want: generatorReps,
		})
	}
	for _, tc := range slices.Concat(cases, generated) {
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
	type failCase struct {
		name, event, dispatch string
		tree                  map[string]string
		remove                string
		changed               string
		wantStderr            string
	}
	cases := []failCase{
		{name: "unknown event", event: "push", tree: detectCatalog(), wantStderr: "unsupported event: push"},
		{
			name: "unreadable catalog scripts", event: "pull_request", tree: noScripts,
			changed: "internal/generate/dockerfile/rcadd.sh", wantStderr: "could not search",
		},
		{
			name: "no generator list", event: "pull_request", tree: detectCatalog(), remove: generatorListPath,
			changed: "README.md", wantStderr: generatorListPath,
		},
		{
			name: "dispatch names the value shell-quoted", event: "workflow_dispatch", dispatch: "a\nb", tree: detectCatalog(),
			wantStderr: "plugin $'a\\nb' is not",
		},
	}
	// Dispatch names that are not a catalog id: some are a path to a catalog
	// directory all the same, or would break the matrix JSON.
	names := []string{
		"no-such-plugin", "a\"b", "a\nb", "helm\n", " helm", "helm ", "helm/", "../catalog/helm", ".", "..", "*", "hel*",
	}
	notIDs := make([]failCase, 0, len(names))
	for _, name := range names {
		notIDs = append(notIDs, failCase{
			name: "dispatch " + strconv.Quote(name), event: "workflow_dispatch", dispatch: name, tree: detectCatalog(),
			wantStderr: "is not a catalog plugin id; pass the name of a directory in " + catalogPath + "/",
		})
	}
	for _, tc := range slices.Concat(cases, notIDs) {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := detectTree(t, tc.tree)
			if tc.remove != "" {
				if err := os.Remove(filepath.Join(root, tc.remove)); err != nil {
					t.Fatal(err)
				}
			}
			code, stdout, stderr := runDetect(t, root, tc.event, tc.dispatch, tc.changed)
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

// TestPluginE2EGeneratorFilesExist keeps the list of generator files from
// naming a file a rename or a removal took away: detect sees only the new name,
// so a stale entry would let the change build nothing.
func TestPluginE2EGeneratorFilesExist(t *testing.T) {
	t.Parallel()
	inDir := regexp.MustCompile(`^internal/generate/dockerfile/[^/]+$`)
	for _, p := range generatorFiles(t) {
		info, err := os.Stat(filepath.Join(repoRoot(t), p))
		if err != nil || !info.Mode().IsRegular() {
			t.Errorf("%s lists %s, which is not a file in the repo (renamed or removed?): %v", generatorListPath, p, err)
		}
		if strings.HasSuffix(p, "_test.go") {
			t.Errorf("%s lists the test file %s", generatorListPath, p)
		}
		if inDir.MatchString(p) {
			t.Errorf("%s lists %s, which detect already counts as a file directly under internal/generate/dockerfile/",
				generatorListPath, p)
		}
	}
}
