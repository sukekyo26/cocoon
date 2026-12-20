package generatecli_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	generatecli "github.com/sukekyo26/cocoon/internal/cli/generate"
)

const gitignoreRel = ".devcontainer/.gitignore"

// TestCheckTargets_Blocked pins that WriteArtifacts and CheckArtifacts stop
// with the same error, before anything is written, where an artifact or one
// of others cannot be written: a directory at its path, or something other
// than a directory at outDir or .devcontainer.
func TestCheckTargets_Blocked(t *testing.T) {
	t.Parallel()
	const (
		isDir     = " is a directory, not a file. So cocoon cannot write"
		notDir    = " is not a directory. So cocoon cannot write"
		badLink   = " is a symbolic link to "
		scriptDir = " is a symbolic link or a file, and cocoon gen needs a directory of its own"
	)
	symlink := func(t *testing.T, oldname, newname string) {
		t.Helper()
		if err := os.Symlink(oldname, newname); err != nil {
			t.Skipf("symlink not supported: %v", err)
		}
	}
	cases := []struct {
		name    string
		scripts bool
		setup   func(t *testing.T, root, out string)
		bad     string
		want    string
	}{
		{"directory at the second artifact", false, func(t *testing.T, _, out string) {
			t.Helper()
			mustMkdir(t, filepath.Join(out, ".devcontainer", "Dockerfile", "sub"))
		}, ".devcontainer/Dockerfile", isDir},
		{"directory at a plugin script", true, func(t *testing.T, _, out string) {
			t.Helper()
			mustMkdir(t, filepath.Join(out, ".devcontainer", "plugins", "go", "install.apt.sh"))
		}, ".devcontainer/plugins/go/install.apt.sh", isDir},
		{"directory at others", false, func(t *testing.T, _, out string) {
			t.Helper()
			mustMkdir(t, filepath.Join(out, ".devcontainer", ".gitignore"))
		}, gitignoreRel, isDir},
		{"others is a symlink to a directory", false, func(t *testing.T, root, out string) {
			t.Helper()
			mustMkdir(t, filepath.Join(root, "g"))
			mustMkdir(t, filepath.Join(out, ".devcontainer"))
			symlink(t, filepath.Join(root, "g"), filepath.Join(out, ".devcontainer", ".gitignore"))
		}, gitignoreRel, isDir},
		{".devcontainer/plugins is a file", true, func(t *testing.T, _, out string) {
			t.Helper()
			seedFiles(t, out, map[string]string{".devcontainer/plugins": "x"})
		}, ".devcontainer/plugins", scriptDir},
		{".devcontainer is a file", false, func(t *testing.T, _, out string) {
			t.Helper()
			seedFiles(t, out, map[string]string{".devcontainer": "x"})
		}, ".devcontainer", notDir},
		{".devcontainer is a file, with scripts", true, func(t *testing.T, _, out string) {
			t.Helper()
			seedFiles(t, out, map[string]string{".devcontainer": "x"})
		}, ".devcontainer", notDir},
		{".devcontainer is a symlink to a file", true, func(t *testing.T, root, out string) {
			t.Helper()
			seedFiles(t, root, map[string]string{"f": "x"})
			mustMkdir(t, out)
			symlink(t, filepath.Join(root, "f"), filepath.Join(out, ".devcontainer"))
		}, ".devcontainer", badLink},
		{".devcontainer is a dangling symlink", true, func(t *testing.T, root, out string) {
			t.Helper()
			mustMkdir(t, out)
			symlink(t, filepath.Join(root, "gone"), filepath.Join(out, ".devcontainer"))
		}, ".devcontainer", badLink},
		{"outDir is a file", true, func(t *testing.T, root, _ string) {
			t.Helper()
			seedFiles(t, root, map[string]string{"out": "x"})
		}, "", notDir},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			out := filepath.Join(root, "out")
			tc.setup(t, root, out)
			arts := []generatecli.Artifact{
				{Rel: ".devcontainer/docker-compose.yml", Body: "x", Mode: 0},
				{Rel: ".devcontainer/Dockerfile", Body: "x", Mode: 0},
			}
			if tc.scripts {
				arts = append(arts, scriptArt("go/install.apt.sh"))
			}
			before := tree(t, root)

			_, writeErr := generatecli.WriteArtifacts(arts, out, gitignoreRel)
			_, checkErr := generatecli.CheckArtifacts(arts, out, gitignoreRel)

			bad := filepath.Join(out, filepath.FromSlash(tc.bad))
			for name, err := range map[string]error{"WriteArtifacts": writeErr, "CheckArtifacts": checkErr} {
				if !errors.Is(err, clihelpers.ErrFailure) || errors.Is(err, clihelpers.ErrUsage) {
					t.Fatalf("%s err = %v, want ErrFailure", name, err)
				}
				advice := "Remove or rename"
				switch tc.want {
				case scriptDir:
					advice = "move it away"
				case badLink:
					advice = "Fix the link"
				}
				if !strings.HasPrefix(err.Error(), bad+tc.want) || !strings.Contains(err.Error(), advice) {
					t.Errorf("%s err = %q, want %q… saying to %s", name, err, bad+tc.want, advice)
				}
			}
			if writeErr.Error() != checkErr.Error() {
				t.Errorf("errors differ:\nwrite: %v\ncheck: %v", writeErr, checkErr)
			}
			if got := tree(t, root); !slices.Equal(got, before) {
				t.Errorf("wrote before failing: %q, had %q", got, before)
			}
		})
	}
}

// TestWriteArtifacts_FollowsSymlinkedDevcontainer pins that a .devcontainer
// symlink to a directory is written through, as before: only the plugin
// scripts directory refuses a symlink.
func TestWriteArtifacts_FollowsSymlinkedDevcontainer(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dest, out := filepath.Join(root, "dest"), filepath.Join(root, "out")
	mustMkdir(t, dest)
	mustMkdir(t, out)
	if err := os.Symlink(dest, filepath.Join(out, ".devcontainer")); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	arts := []generatecli.Artifact{{Rel: ".devcontainer/Dockerfile", Body: "x", Mode: 0}}
	if _, err := generatecli.CheckArtifacts(arts, out, gitignoreRel); err != nil {
		t.Fatalf("CheckArtifacts: %v", err)
	}
	if _, err := generatecli.WriteArtifacts(arts, out, gitignoreRel); err != nil {
		t.Fatalf("WriteArtifacts: %v", err)
	}
	if got := tree(t, dest); !slices.Equal(got, []string{"Dockerfile"}) {
		t.Errorf("behind the symlink = %q, want only Dockerfile (others are not written)", got)
	}
}

func mustMkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}
