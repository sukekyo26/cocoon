package e2escript_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/sukekyo26/cocoon/internal/config"
)

const (
	e2eWorkflowPath  = ".github/workflows/e2e.yml"
	e2eDetectPath    = "e2e/e2e-detect.sh"
	changedFilesPath = "e2e/changed-files.sh"
)

// osLegs and languageLegs are the legs of e2e.yml with every value they give
// the matrix: one left out is empty there, and its leg passes without testing
// what it is for.
func osLegs() []map[string]any {
	return []map[string]any{
		{"label": "amd64 / ubuntu", "runs-on": "ubuntu-latest", "image": "ubuntu", "image-version": "26.04", "scan-image": true},
		{"label": "amd64 / debian", "runs-on": "ubuntu-latest", "image": "debian", "image-version": "12", "scan-image": true, "user-sections": "1"},
		{"label": "amd64 / amazonlinux", "runs-on": "ubuntu-latest", "image": "amazonlinux", "image-version": "2023", "scan-image": true},
		{"label": "arm64 / amazonlinux", "runs-on": "ubuntu-24.04-arm", "image": "amazonlinux", "image-version": "2023"},
		{"label": "amd64 / ubuntu / sudo=none", "runs-on": "ubuntu-latest", "image": "ubuntu", "image-version": "26.04", "sudo-mode": "none", "pre-home": "1"},
		{"label": "amd64 / ubuntu / sudo=password", "runs-on": "ubuntu-latest", "image": "ubuntu", "image-version": "26.04", "sudo-mode": "password"},
		{"label": "arm64 / ubuntu / sudo=password", "runs-on": "ubuntu-24.04-arm", "image": "ubuntu", "image-version": "26.04", "sudo-mode": "password"},
	}
}

func languageLegs() []map[string]any {
	return []map[string]any{
		{"label": "amd64 / node", "runs-on": "ubuntu-latest", "image": "node", "image-version": "26-bookworm-slim", "scan-image": true},
		{"label": "amd64 / python", "runs-on": "ubuntu-latest", "image": "python", "image-version": "3.14-slim-bookworm", "scan-image": true},
		{"label": "amd64 / golang", "runs-on": "ubuntu-latest", "image": "golang", "image-version": "1.26-bookworm", "scan-image": true},
		{"label": "amd64 / rust", "runs-on": "ubuntu-latest", "image": "rust", "image-version": "1.96-bookworm", "scan-image": true},
	}
}

// TestE2EDetect pins which changes run which Docker legs of e2e.yml: none for a
// pull request whose every path is known to be a document, else those of the
// OS images, and those of the language images too for a pull request into main
// or one that may change what only they test.
func TestE2EDetect(t *testing.T) {
	t.Parallel()
	var (
		none   = []map[string]any{}
		common = osLegs()
		all    = slices.Concat(osLegs(), languageLegs())
	)
	for _, tc := range []struct {
		name, event, base, changed string
		want                       []map[string]any
	}{
		{"documents of every kind", "pull_request", "develop", "README.md\ninternal/config/testdata/README.md\ndocs/assets/a.svg\nsite/en/index.yaml\n.floe/repository.yaml\nLICENSE\n", none},
		{"one document", "pull_request", "develop", "docs/README.ja.md\n", none},
		{"no newline at the end", "pull_request", "develop", "README.md", none},
		{"a non-ASCII document", "pull_request", "develop", "docs/é.png\n", none},
		{"a document with spaces", "pull_request", "develop", "docs/ a b .png\n", none},
		{"documents into main", "pull_request", "main", "README.md\n", none},
		{"a document in e2e", "pull_request", "develop", "e2e/README.md\n", none},
		{"Go code", "pull_request", "develop", "internal/cli/gen/cmd.go\n", common},
		{"code first, then a document", "pull_request", "develop", "go.mod\nREADME.md\n", common},
		{"code last, without a newline", "pull_request", "develop", "README.md\ngo.mod", common},
		{"VERSION", "pull_request", "develop", "CHANGELOG.md\nVERSION\n", common},
		{"a file named like a document directory", "pull_request", "develop", "docs.go\n", common},
		{"docs below another directory", "pull_request", "develop", "internal/docs/x.go\n", common},
		{"a directory that ends in docs", "pull_request", "develop", "mydocs/x\n", common},
		{"a directory that starts with .floe", "pull_request", "develop", ".floe2/x\n", common},
		{"LICENSE below a directory", "pull_request", "develop", "internal/LICENSE\n", common},
		{"LICENSE with an extension", "pull_request", "develop", "LICENSE.go\n", common},
		{".md inside the name", "pull_request", "develop", "README.md.sh\n", common},
		{"code into an epic branch", "pull_request", "epic/x", "go.mod\n", common},
		{"a base that starts with main", "pull_request", "main2", "go.mod\n", common},
		{"the test of a language file", "pull_request", "develop", "internal/config/images_test.go\n", common},
		{"a directory that starts with e2e", "pull_request", "develop", "e2e2/x\n", common},
		{"e2e below another directory", "pull_request", "develop", "internal/e2e/x.go\n", common},
		{"another workflow", "pull_request", "develop", ".github/workflows/ci.yml\n", common},
		{"code into main", "pull_request", "main", "go.mod\n", all},
		{"the image table", "pull_request", "develop", "internal/config/images.go\n", all},
		{"the PATH fix", "pull_request", "develop", "internal/cli/init/image_path_fix.go\n", all},
		{"what writes the PATH fix", "pull_request", "develop", "internal/cli/init/render.go\n", all},
		{"the workflow", "pull_request", "develop", e2eWorkflowPath + "\n", all},
		{"an E2E script, without a newline", "pull_request", "develop", "e2e/docker-roundtrip.sh", all},
		{"an E2E script between others", "pull_request", "develop", "go.mod\ne2e/check-npm-prefix.sh\nREADME.md\n", all},
		{"a path git quotes", "pull_request", "develop", "\"docs/a\\tb.md\"\n", all},
		{"no path", "pull_request", "develop", "", all},
		{"dispatch", "workflow_dispatch", "", "", all},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := e2eLegs(t, tc.event, tc.base, tc.changed); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("legs = %v\nwant %v", got, tc.want)
			}
		})
	}
}

// e2eLegs returns the legs e2e-detect.sh picks. It fails the test unless the
// script says run=false when it picks none, and run=true else.
func e2eLegs(t *testing.T, event, base, changed string) []map[string]any {
	t.Helper()
	code, stdout, stderr := runE2EDetect(t, event, base, changed)
	if code != 0 {
		t.Fatalf("exit %d\nstderr:\n%s", code, stderr)
	}
	run, include, _ := strings.Cut(stdout, "\ninclude=")
	var legs []map[string]any
	if err := json.Unmarshal([]byte(include), &legs); err != nil {
		t.Fatalf("include= is not a JSON list: %v\nstdout:\n%s", err, stdout)
	}
	if want := "run=" + strconv.FormatBool(len(legs) > 0); run != want {
		t.Fatalf("stdout = %q, want %s for %d leg(s)", stdout, want, len(legs))
	}
	return legs
}

// TestE2EDetectFails pins what stops detect, and with it the required check,
// instead of running fewer legs.
func TestE2EDetectFails(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, event, base, want string }{
		{"unknown event", "push", "develop", "unsupported event: push"},
		{"no event", "", "develop", "EVENT must be"},
		{"pull request without its base", "pull_request", "", "BASE_REF must be"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			code, stdout, stderr := runE2EDetect(t, tc.event, tc.base, "go.mod\n")
			if code == 0 || stdout != "" || !strings.Contains(stderr, tc.want) {
				t.Errorf("exit %d, stdout = %q, want a failure, nothing and %q\nstderr:\n%s", code, stdout, tc.want, stderr)
			}
		})
	}
}

// TestE2ELegsCoverSupportedImages keeps a leg on amd64 for each base image, at
// the tag cocoon init picks.
func TestE2ELegsCoverSupportedImages(t *testing.T) {
	t.Parallel()
	legs := e2eLegs(t, "workflow_dispatch", "", "")
	for _, image := range config.SupportedImages {
		if !slices.ContainsFunc(legs, func(leg map[string]any) bool {
			return leg["image"] == image.Name && leg["image-version"] == image.Tags[0] && leg["runs-on"] == "ubuntu-latest"
		}) {
			t.Errorf("no amd64 leg builds %s:%s; add or update it in %s, and in the lists of this file", image.Name, image.Tags[0], e2eDetectPath)
		}
	}
}

// TestE2EWorkflowReadsLegs pins where e2e.yml puts each value of a leg, by the
// name docker-roundtrip.sh reads: under another name the value is lost, and the
// leg passes without testing what it is for.
func TestE2EWorkflowReadsLegs(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile(filepath.Join(repoRoot(t), e2eWorkflowPath))
	if err != nil {
		t.Fatal(err)
	}
	type step struct {
		If  string            `yaml:"if"`
		Env map[string]string `yaml:"env"`
		Run string            `yaml:"run"`
	}
	var wf struct {
		Jobs map[string]struct {
			Name   string `yaml:"name"`
			RunsOn string `yaml:"runs-on"`
			Steps  []step `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(body, &wf); err != nil {
		t.Fatal(err)
	}
	job := wf.Jobs["docker-roundtrip"]
	stepOf := func(script string) step {
		i := slices.IndexFunc(job.Steps, func(s step) bool { return strings.Contains(s.Run, script) })
		if i < 0 {
			t.Fatalf("no docker-roundtrip step of %s runs %s", e2eWorkflowPath, script)
		}
		return job.Steps[i]
	}
	env := stepOf("e2e/docker-roundtrip.sh").Env
	got := map[string]string{
		"label":         job.Name,
		"runs-on":       job.RunsOn,
		"image":         env["IMAGE"],
		"image-version": env["IMAGE_VERSION"],
		"sudo-mode":     env["SUDO_MODE"],
		"pre-home":      env["PRE_HOME"],
		"user-sections": env["USER_SECTIONS"],
		"scan-image":    "${{ " + stepOf("just trivy-image").If + " }}",
	}
	for key, value := range got {
		if want := "${{ matrix." + key + " }}"; value != want {
			t.Errorf("%s reads %q where %q belongs", e2eWorkflowPath, value, want)
		}
	}
	for _, leg := range e2eLegs(t, "workflow_dispatch", "", "") {
		for key := range leg {
			if _, ok := got[key]; !ok {
				t.Errorf("the leg %s has %s, which this test does not look for in %s", leg["label"], key, e2eWorkflowPath)
			}
		}
	}
}

// TestE2ELanguageFiles pins that a change to any of the language_files of
// e2e-detect.sh runs the language legs, and that each is a file in the repo:
// after a rename or a removal, later changes come under the new name only, so a
// stale entry would leave those legs out.
func TestE2ELanguageFiles(t *testing.T) {
	t.Parallel()
	for _, p := range languageFiles(t) {
		info, err := os.Stat(filepath.Join(repoRoot(t), p))
		if err != nil || !info.Mode().IsRegular() {
			t.Errorf("%s lists %s, which is not a file in the repo (renamed or removed?): %v", e2eDetectPath, p, err)
		}
		if got := len(e2eLegs(t, "pull_request", "develop", p+"\n")); got != len(osLegs())+len(languageLegs()) {
			t.Errorf("a change to %s runs %d leg(s), want all", p, got)
		}
	}
}

// languageFiles returns the language_files of e2e-detect.sh.
func languageFiles(t *testing.T) []string {
	t.Helper()
	script, err := os.ReadFile(filepath.Join(repoRoot(t), e2eDetectPath))
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(script), "\nlanguage_files=(\n")
	list, _, ok := strings.Cut(rest, "\n)\n")
	files := strings.Fields(list)
	if !ok || len(files) == 0 {
		t.Fatalf("%s has no language_files=( ) with one file per line", e2eDetectPath)
	}
	return files
}

func runE2EDetect(t *testing.T, event, base, changed string) (int, string, string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "bash", filepath.Join(repoRoot(t), e2eDetectPath))
	cmd.Env = []string{"EVENT=" + event, "BASE_REF=" + base, "PATH=" + os.Getenv("PATH")}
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
			cmd := exec.CommandContext(t.Context(), "bash", filepath.Join(root, changedFilesPath))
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
