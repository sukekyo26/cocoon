package gencli_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeCommand puts an executable called name first in PATH that records its
// arguments, one per line, and returns the file it records them in.
func fakeCommand(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" >'" + argsFile + "'\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil { //nolint:gosec // must be executable
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return argsFile
}

// paste runs line in sh at the test's cwd, as a user pasting it would, and
// returns the arguments the command faked by fakeCommand last received.
func paste(t *testing.T, line, argsFile string) []string {
	t.Helper()
	if out, err := exec.CommandContext(t.Context(), "sh", "-c", line).CombinedOutput(); err != nil { //nolint:gosec // the hint under test
		t.Fatalf("pasting %q: %v\n%s", line, err, out)
	}
	raw, err := os.ReadFile(argsFile) //nolint:gosec // under t.TempDir
	if err != nil {
		t.Fatalf("pasting %q did not reach the fake command: %v", line, err)
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
}

// TestGen_NextStepsRunFromCwd pins that the manage.sh lines name the script gen
// wrote, from wherever gen ran, and that the pasted up line reaches docker
// compose with that directory's compose file and .env.
func TestGen_NextStepsRunFromCwd(t *testing.T) {
	cases := []struct {
		name, config, cwd string
		args              []string
		out, want         string // <root> stands for the test's root
	}{
		{"project root", "p/cocoon.toml", "p", nil, "p", "./.devcontainer/manage.sh"},
		{"subdirectory", "p/cocoon.toml", "p/sub", nil, "p", "<root>/p/.devcontainer/manage.sh"},
		{"in .devcontainer", "p/cocoon.toml", "p/.devcontainer", nil, "p", "./manage.sh"},
		{"config in .cocoon", "p/.cocoon/cocoon.toml", "p/.cocoon", nil, "p", "<root>/p/.devcontainer/manage.sh"},
		{"--workspace", "p/cocoon.toml", ".", []string{"--workspace", "p/cocoon.toml"}, "p", "./p/.devcontainer/manage.sh"},
		{"--output with a space inside cwd", "p/cocoon.toml", "p", []string{"--output", "in side"}, "p/in side", "'./in side/.devcontainer/manage.sh'"},
		{"--output with a space outside cwd", "p/cocoon.toml", "p", []string{"--output", "../sp ace"}, "sp ace", "'<root>/sp ace/.devcontainer/manage.sh'"},
	}
	for _, lang := range []string{"en", "ja"} {
		for _, tc := range cases {
			t.Run(lang+"/"+tc.name, func(t *testing.T) {
				root, err := filepath.EvalSymlinks(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				t.Setenv("HOME", filepath.Join(root, "home"))
				t.Setenv("WORKSPACE_LANG", lang)
				config := filepath.Join(root, tc.config)
				for _, d := range []string{filepath.Dir(config), filepath.Join(root, tc.cwd)} {
					if err := os.MkdirAll(d, 0o755); err != nil { //nolint:gosec // under t.TempDir
						t.Fatal(err)
					}
				}
				if err := os.WriteFile(config, []byte(minimalWorkspaceTOML), 0o600); err != nil {
					t.Fatal(err)
				}

				stdout := runGenIn(t, filepath.Join(root, tc.cwd), tc.args...)

				manage := strings.ReplaceAll(tc.want, "<root>", root)
				up := manage + " up"
				for _, want := range []string{"\n  " + up + "\n", "\n  " + manage + " -h "} {
					if !strings.Contains(stdout, want) {
						t.Fatalf("stdout missing %q\n--- got ---\n%s", want, stdout)
					}
				}
				args := paste(t, up, fakeCommand(t, "docker"))
				devDir := filepath.Join(root, tc.out, ".devcontainer")
				for _, want := range []string{filepath.Join(devDir, "docker-compose.yml"), filepath.Join(devDir, ".env"), "up"} {
					if !slices.Contains(args, want) {
						t.Errorf("docker args = %q, missing %q", args, want)
					}
				}
			})
		}
	}
}

// TestGenWorkspace_NextStepQuotesPath pins that the pasted `code` line opens
// the written file as one argument when its path holds a space.
func TestGenWorkspace_NextStepQuotesPath(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(root, "home"))
	pinEnglish(t)
	if err := os.WriteFile(filepath.Join(root, "cocoon.toml"), []byte(minimalWorkspaceTOML), 0o600); err != nil {
		t.Fatal(err)
	}

	stdout := runGenIn(t, root, "workspace", "--name", "stack", "--folder", ".", "--output", "sp ace")

	line := "code './sp ace/stack.code-workspace'"
	if !strings.Contains(stdout, line+"\n") {
		t.Fatalf("stdout missing %q\n--- got ---\n%s", line, stdout)
	}
	args := paste(t, line, fakeCommand(t, "code"))
	if want := []string{"./sp ace/stack.code-workspace"}; !slices.Equal(args, want) {
		t.Errorf("code args = %q, want %q", args, want)
	}
}
