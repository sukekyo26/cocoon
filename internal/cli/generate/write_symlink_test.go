package generatecli_test

import (
	"os"
	"path/filepath"
	"testing"

	generatecli "github.com/sukekyo26/cocoon/internal/cli/generate"
)

// TestWriteArtifacts_ReplacesSymlink pins that gen never writes through a
// symlink among its artifacts: a repository can carry one that leads to any
// file of the user's, such as a shell rc file.
func TestWriteArtifacts_ReplacesSymlink(t *testing.T) {
	t.Parallel()
	outside := filepath.Join(t.TempDir(), "rc")
	if err := os.WriteFile(outside, []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	script := filepath.Join(out, ".devcontainer", "manage.sh")
	if err := os.Mkdir(filepath.Dir(script), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, script); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}

	arts := []generatecli.Artifact{{Rel: ".devcontainer/manage.sh", Body: "generated\n", Mode: 0o755}}
	if err := generatecli.WriteArtifacts(arts, out); err != nil {
		t.Fatalf("WriteArtifacts: %v", err)
	}

	for path, want := range map[string]struct {
		body string
		mode os.FileMode
	}{
		outside: {"mine\n", 0o600},
		script:  {"generated\n", 0o755},
	} {
		got, err := os.ReadFile(path) //nolint:gosec // tmp under t.TempDir
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want.body || info.Mode() != want.mode {
			t.Errorf("%s = %q %v, want %q %v", path, got, info.Mode(), want.body, want.mode)
		}
	}
}
