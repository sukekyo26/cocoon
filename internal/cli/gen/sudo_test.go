package gencli_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/generate"
)

const sudoHash = "$2a$12$abcdefghijklmnopqrstuvABCDEFGHIJKLMNOPQRSTUVWXYZ01234"

// setupPasswordSudo writes a password-sudo project at <root>/home/work/p, with
// mountRoot and extra TOML, and returns <root>/home (HOME) and the project.
func setupPasswordSudo(t *testing.T, mountRoot, extra string) (home, project string) {
	t.Helper()
	// Symlinks out of the way: macOS's temp directory is behind one.
	root, err := filepath.EvalSymlinks(t.TempDir())
	mustDo(t, err)
	home = filepath.Join(root, "home")
	project = filepath.Join(home, "work", "p")
	mustDo(t, os.MkdirAll(project, 0o755))
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(project)
	body := strings.Replace(minimalWorkspaceTOML, `mount_root = "."`, "mount_root = \""+mountRoot+"\"", 1) +
		"\n[container.sudo]\nmode = \"password\"\n" + extra
	mustDo(t, os.WriteFile("cocoon.toml", []byte(body), 0o600))
	setInContainer(t, false)
	return home, project
}

func setInContainer(t *testing.T, in bool) {
	t.Helper()
	orig := generate.ContainerSentinelPath
	t.Cleanup(func() { generate.ContainerSentinelPath = orig })
	generate.ContainerSentinelPath = filepath.Join(t.TempDir(), "dockerenv")
	if in {
		mustDo(t, os.WriteFile(generate.ContainerSentinelPath, nil, 0o600))
	}
}

// TestGen_PasswordFileWarnings pins what gen says of each password file, and
// that it says nothing inside a container, whose HOME is not the host's.
//
//nolint:paralleltest // t.Setenv + t.Chdir
func TestGen_PasswordFileWarnings(t *testing.T) {
	text := func(s string) *string { return &s }
	for _, tc := range []struct {
		name string
		body *string
		want string // "" for no warning
	}{
		{"missing", nil, "there is no password yet"},
		{"a hash", text(sudoHash + "\n"), ""},
		{"a password in plain text", text("hunter2\n"), "Do not write the password there yourself"},
		{"empty", text(""), "does not hold the hash"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, _ := setupPasswordSudo(t, ".", "")
			if tc.body != nil {
				mustDo(t, os.MkdirAll(filepath.Join(home, ".cocoon"), 0o700))
				mustDo(t, os.WriteFile(filepath.Join(home, ".cocoon", "sudo-password"), []byte(*tc.body), 0o600))
			}
			_, stderr, err := runGenArgs(t)
			mustDo(t, err)
			if tc.want == "" && strings.Contains(stderr, "password sudo") || !strings.Contains(stderr, tc.want) {
				t.Errorf("stderr = %q, want %q", stderr, tc.want)
			}
			if strings.Contains(stderr, "hunter2") {
				t.Errorf("stderr shows the file's content: %q", stderr)
			}
			setInContainer(t, true)
			if _, stderr, err = runGenArgs(t); err != nil || strings.Contains(stderr, "password sudo") {
				t.Errorf("in a container: err = %v, stderr = %q", err, stderr)
			}
		})
	}
}

// TestGen_VisiblePasswordFileStops pins that gen writes nothing and names the
// setting where a mount shows the container ~/.cocoon/sudo-password.
//
//nolint:paralleltest // t.Setenv + t.Chdir
func TestGen_VisiblePasswordFileStops(t *testing.T) {
	mount := func(source string) string {
		return "\n[[mounts]]\nsource = \"" + source + "\"\ntarget = \"/m\"\nreadonly = true\n"
	}
	sidecar := "\n[services.db]\nimage = \"postgres:17\"\n[[services.db.mounts]]\nsource = \"~\"\ntarget = \"/m\"\n"
	for _, tc := range []struct{ name, mountRoot, extra, loc string }{
		{"the project alone", ".", "", ""},
		{"~/work", "..", "", ""},
		{"home by mount_root", "../..", "", "workspace.mount_root"},
		{"home by ~", ".", mount("~"), "mounts.0.source"},
		{"by ${HOME}", ".", mount("${HOME}/.cocoon"), "mounts.0.source"},
		{"by ${HOME:?}", ".", mount("${HOME:?no home}/.cocoon/sudo-password"), "mounts.0.source"},
		{"by a path from .devcontainer", ".", mount("../../../.cocoon"), "mounts.0.source"},
		{"beside the file", ".", mount("~/.cocoon/certs"), ""},
		{"a sidecar", ".", sidecar, "services.db.mounts.0.source"},
		{"a link in [home_files]", ".", "\n[home_files]\nfiles = [\".pw\"]\n", "home_files.files.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, project := setupPasswordSudo(t, tc.mountRoot, tc.extra)
			mustDo(t, os.Mkdir(filepath.Join(home, ".cocoon"), 0o700))
			mustDo(t, os.WriteFile(filepath.Join(home, ".cocoon", "sudo-password"), []byte(sudoHash), 0o600))
			mustDo(t, os.Symlink(".cocoon/sudo-password", filepath.Join(home, ".pw")))
			_, _, err := runGenArgs(t)
			if tc.loc == "" {
				mustDo(t, err)
				return
			}
			if !errors.Is(err, clihelpers.ErrFailure) || !strings.Contains(err.Error(), tc.loc) ||
				!strings.Contains(err.Error(), filepath.Join(home, ".cocoon", "sudo-password")) {
				t.Fatalf("err = %v, want a failure at %s naming the password file", err, tc.loc)
			}
			if _, statErr := os.Lstat(filepath.Join(project, ".devcontainer")); !os.IsNotExist(statErr) {
				t.Errorf(".devcontainer was written (lstat err = %v)", statErr)
			}
			setInContainer(t, true)
			if _, _, err := runGenArgs(t); err != nil {
				t.Errorf("in a container: %v", err)
			}
		})
	}
}

// TestGen_KeepsTheOldPasswordFiles pins that gen and gen --check leave the
// plain-text file of older versions and the .gitignore line that keeps it out
// of git as they are: without the line, the password would be committed.
//
//nolint:paralleltest // t.Setenv + t.Chdir
func TestGen_KeepsTheOldPasswordFiles(t *testing.T) {
	setupPasswordSudo(t, ".", "")
	old := map[string]string{".env.local": "SUDO_PASSWORD=x\n", ".gitignore": "# cocoon\n.env.local\n"}
	mustDo(t, os.Mkdir(".devcontainer", 0o755))
	for name, body := range old {
		mustDo(t, os.WriteFile(filepath.Join(".devcontainer", name), []byte(body), 0o600))
	}
	_, _, err := runGenArgs(t)
	mustDo(t, err)
	if _, _, err := runGenArgs(t, "--check"); err != nil {
		t.Errorf("gen --check: %v", err)
	}
	for name, want := range old {
		if got, err := os.ReadFile(filepath.Join(".devcontainer", name)); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v, want it unchanged", name, got, err)
		}
	}
}

// TestGen_WritesNoGitignore pins that a new project gets neither file.
//
//nolint:paralleltest // t.Setenv + t.Chdir
func TestGen_WritesNoGitignore(t *testing.T) {
	setupPasswordSudo(t, ".", "")
	_, _, err := runGenArgs(t)
	mustDo(t, err)
	for _, name := range []string{".env.local", ".gitignore"} {
		if _, err := os.Lstat(filepath.Join(".devcontainer", name)); !os.IsNotExist(err) {
			t.Errorf("%s: lstat err = %v, want none", name, err)
		}
	}
}
