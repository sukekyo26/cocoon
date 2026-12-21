package gencli_test

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	gencli "github.com/sukekyo26/cocoon/internal/cli/gen"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx/fsxtest"
)

// dotCocoonLayoutTOML enables a project-layer plugin and sets the entries read
// relative to the project root (skel, code_workspace folders, a relative mount).
var dotCocoonLayoutTOML = strings.Replace(minimalWorkspaceTOML, "enable = []", `enable = ["linked"]`, 1) + `
[[container.skel]]
source = ".cocoon/skel/demo.rc"
target = ".demo.rc"

[[mounts]]
source = "./data"
target = "/data"

[code_workspace]
folders = [{ path = "." }, { path = "../sib" }]
`

// seedDotCocoonLayout writes the same config under root, in root/cocoon.toml or
// root/.cocoon/cocoon.toml, plus the project-layer plugin and the skel file.
func seedDotCocoonLayout(t *testing.T, root string, inDotCocoon bool) {
	t.Helper()
	plug := filepath.Join(root, ".cocoon", "plugins", "linked")
	if err := os.MkdirAll(plug, 0o755); err != nil {
		t.Fatal(err)
	}
	toml := "[metadata]\nname = \"linked\"\ndescription = \"x\"\nurl = \"https://example.test\"\ndefault = false\n\n" +
		"[install]\nrequires_root = false\ndefault_method = \"binary\"\n\n" +
		"[install.methods.binary]\ndescription = \"x\"\n\n[version]\nversion_capable = false\n"
	files := map[string]string{
		filepath.Join(plug, "plugin.toml"):                toml,
		filepath.Join(plug, "install.binary.sh"):          "echo linked-plugin-marker\n",
		filepath.Join(root, ".cocoon", "skel", "demo.rc"): "export DEMO=1\n",
		filepath.Join(root, ".cocoon", "cocoon.toml"):     dotCocoonLayoutTOML,
	}
	if !inDotCocoon {
		delete(files, filepath.Join(root, ".cocoon", "cocoon.toml"))
		files[filepath.Join(root, "cocoon.toml")] = dotCocoonLayoutTOML
	}
	for p, body := range files {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// runGenIn runs `cocoon gen args...` in cwd and returns its stdout.
func runGenIn(t *testing.T, cwd string, args ...string) string {
	t.Helper()
	t.Chdir(cwd)
	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("gen %v in %s: %v\n%s%s", args, cwd, err, stdout.String(), stderr.String())
	}
	return stdout.String()
}

// readTree maps each regular file under dir to its content, keyed by its path
// relative to dir.
func readTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := os.ReadFile(p) //nolint:gosec // under t.TempDir
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		out[rel] = string(body)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) == 0 {
		t.Fatalf("no files under %s", dir)
	}
	return out
}

func assertSameTree(t *testing.T, want, got string) {
	t.Helper()
	w, g := readTree(t, want), readTree(t, got)
	for rel, body := range w {
		if g[rel] != body {
			t.Errorf("%s differs from %s\n--- want ---\n%s\n--- got ---\n%s", filepath.Join(got, rel), filepath.Join(want, rel), body, g[rel])
		}
	}
	for rel := range g {
		if _, ok := w[rel]; !ok {
			t.Errorf("extra file %s", filepath.Join(got, rel))
		}
	}
}

// TestGen_DotCocoonMatchesRootLayout pins that a config in <root>/.cocoon/
// generates byte-for-byte what the same config in <root>/ does: .devcontainer/
// lands in <root> (not .cocoon/), and the project name, project plugin layer,
// skel and mount sources and the .code-workspace all resolve from <root>,
// whether gen finds the config from <root>, from inside .cocoon/ (also spelled
// .COCOON, where the file system says it is .cocoon) or by --workspace, and
// with --output. gen --check then finds .devcontainer/ up to date.
//
//nolint:paralleltest // t.Setenv / t.Chdir.
func TestGen_DotCocoonMatchesRootLayout(t *testing.T) {
	base := t.TempDir()
	t.Setenv("HOME", filepath.Join(base, "home"))
	pinEnglish(t)
	rootForm := filepath.Join(base, "p1", "proj")
	seedDotCocoonLayout(t, rootForm, false)
	runGenIn(t, rootForm)
	runGenIn(t, rootForm, "workspace")
	seedSkelInBuildContext(t, filepath.Join(base, "out1"))
	runGenIn(t, base, "--workspace", filepath.Join(rootForm, "cocoon.toml"), "--output", filepath.Join(base, "out1"))
	if !strings.Contains(readTree(t, filepath.Join(rootForm, ".devcontainer"))[filepath.Join("plugins", "linked", "install.binary.sh")], "linked-plugin-marker") {
		t.Fatal("root form did not pick up the project-layer plugin")
	}

	cases := []struct {
		name string
		cwd  string // relative to the .cocoon form's root
		args []string
	}{
		{name: "cwd root", cwd: "."},
		{name: "cwd .cocoon", cwd: ".cocoon"},
		{name: "cwd .cocoon/plugins", cwd: ".cocoon/plugins"},
		{name: "cwd .COCOON", cwd: ".COCOON"},
		{name: "cwd .COCOON/plugins", cwd: ".COCOON/plugins"},
		{name: "--workspace", cwd: "..", args: []string{"--workspace", "proj/.cocoon/cocoon.toml"}},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := filepath.Join(base, "p2-"+strconv.Itoa(i), "proj")
			seedDotCocoonLayout(t, root, true)
			fsxtest.LinkOtherCase(t, root, ".cocoon", ".COCOON")
			cwd := filepath.Join(root, filepath.FromSlash(tc.cwd))
			runGenIn(t, cwd, tc.args...)
			assertSameTree(t, filepath.Join(rootForm, ".devcontainer"), filepath.Join(root, ".devcontainer"))
			runGenIn(t, cwd, append([]string{"--check"}, tc.args...)...)
			if _, err := os.Stat(filepath.Join(root, ".cocoon", ".devcontainer")); !os.IsNotExist(err) {
				t.Errorf(".cocoon/.devcontainer exists (stat err = %v)", err)
			}
		})
	}

	for i, dot := range []string{".cocoon", ".COCOON"} {
		t.Run("gen workspace from "+dot, func(t *testing.T) {
			root := filepath.Join(base, "p3-"+strconv.Itoa(i), "proj")
			seedDotCocoonLayout(t, root, true)
			fsxtest.LinkOtherCase(t, root, ".cocoon", ".COCOON")
			runGenIn(t, filepath.Join(root, dot), "workspace")
			want, err := os.ReadFile(filepath.Join(rootForm, "proj.code-workspace"))
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(root, "proj.code-workspace"))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(want) {
				t.Errorf("code-workspace differs\n--- want ---\n%s\n--- got ---\n%s", want, got)
			}
		})
	}

	t.Run("--output", func(t *testing.T) {
		root := filepath.Join(base, "p4", "proj")
		seedDotCocoonLayout(t, root, true)
		seedSkelInBuildContext(t, filepath.Join(base, "out2"))
		runGenIn(t, base, "--workspace", filepath.Join(root, ".cocoon", "cocoon.toml"), "--output", filepath.Join(base, "out2"))
		assertSameTree(t, filepath.Join(base, "out1"), filepath.Join(base, "out2"))
	})
}

// TestGen_StopsOnTwoConfigs pins that gen stops (exit 1, nothing written) when
// <root> holds a config both directly and in .cocoon/, naming both, and that
// --workspace naming one of them goes ahead.
func TestGen_StopsOnTwoConfigs(t *testing.T) {
	base := t.TempDir()
	t.Setenv("HOME", filepath.Join(base, "home"))
	pinEnglish(t)
	root := filepath.Join(base, "proj")
	seedDotCocoonLayout(t, root, true)
	if err := os.WriteFile(filepath.Join(root, "cocoon.toml"), []byte(dotCocoonLayoutTOML), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, cwd := range []string{".", ".cocoon"} {
		t.Chdir(filepath.Join(root, cwd))
		var stdout, stderr bytes.Buffer
		err := gencli.NewCommand(&stdout, &stderr).Execute()
		if !errors.Is(err, config.ErrTwoConfigs) || !errors.Is(err, clihelpers.ErrFailure) {
			t.Fatalf("cwd %s: err = %v, want ErrTwoConfigs as ErrFailure", cwd, err)
		}
		for _, p := range []string{filepath.Join(root, "cocoon.toml"), filepath.Join(root, ".cocoon", "cocoon.toml")} {
			if !strings.Contains(err.Error(), p) {
				t.Errorf("err = %q, want it to name %s", err.Error(), p)
			}
		}
		if _, statErr := os.Stat(filepath.Join(root, ".devcontainer")); !os.IsNotExist(statErr) {
			t.Fatalf("cwd %s: .devcontainer written despite the error", cwd)
		}
	}
	runGenIn(t, base, "--workspace", filepath.Join(root, ".cocoon", "cocoon.toml"))
	if _, err := os.Stat(filepath.Join(root, ".devcontainer", "Dockerfile")); err != nil {
		t.Errorf("--workspace naming one config should generate: %v", err)
	}
}

// seedSkelInBuildContext puts the layout's skel source in outDir: with
// --output the image build, and so gen, reads it from there.
func seedSkelInBuildContext(t *testing.T, outDir string) {
	t.Helper()
	p := filepath.Join(outDir, ".cocoon", "skel", "demo.rc")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("export DEMO=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}
