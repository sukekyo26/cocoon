package generatecli_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	generatecli "github.com/sukekyo26/cocoon/internal/cli/generate"
	"github.com/sukekyo26/cocoon/internal/fsx"
)

// TestCheckArtifacts_ContentShapes pins that the comparison is byte for byte
// on an empty body, one without a trailing newline and one ending in blank
// lines: one newline more or less is a difference.
func TestCheckArtifacts_ContentShapes(t *testing.T) {
	t.Parallel()
	for _, body := range []string{"", "one line", "a\n\n\n"} {
		for _, onDisk := range []string{body, body + "\n", body + " "} {
			out := t.TempDir()
			art := generatecli.Artifact{Rel: ".devcontainer/f", Body: body, Mode: 0}
			p := filepath.Join(out, ".devcontainer", "f")
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(onDisk), 0o600); err != nil {
				t.Fatal(err)
			}
			diffs, err := generatecli.CheckArtifacts([]generatecli.Artifact{art}, out)
			if err != nil {
				t.Fatal(err)
			}
			var want []generatecli.Difference
			if onDisk != body {
				want = []generatecli.Difference{{Path: p, Kind: generatecli.DiffChanged}}
			}
			if !slices.Equal(diffs, want) {
				t.Errorf("body %q, on disk %q: diffs = %v, want %v", body, onDisk, diffs, want)
			}
		}
	}
}

// TestCheckArtifacts_StaleMatchesWriteArtifacts pins that CheckArtifacts names
// as stale exactly the scripts WriteArtifacts then deletes, after the
// artifacts in their order.
func TestCheckArtifacts_StaleMatchesWriteArtifacts(t *testing.T) {
	t.Parallel()
	out := t.TempDir()
	seedFiles(t, filepath.Join(out, ".devcontainer", "plugins"), map[string]string{
		"gone/install.binary.sh": marked,
		"gone/install_user.sh":   marked,
		"other/install.apt.sh":   marked,
		"mine/install.binary.sh": "#!/bin/bash\necho mine\n",
		"kept/install.binary.sh": marked,
	})
	arts := []generatecli.Artifact{scriptArt("kept/install.binary.sh"), scriptArt("new/install.binary.sh")}

	diffs, err := generatecli.CheckArtifacts(arts, out)
	if err != nil {
		t.Fatal(err)
	}
	stale := make([]string, 0, len(diffs))
	for _, d := range diffs[1:] {
		if d.Kind != generatecli.DiffStale {
			t.Fatalf("diffs = %v, want the missing script, then the stale ones", diffs)
		}
		stale = append(stale, d.Path)
	}
	if diffs[0] != (generatecli.Difference{Path: filepath.Join(out, ".devcontainer/plugins/new/install.binary.sh"), Kind: generatecli.DiffMissing}) {
		t.Errorf("diffs[0] = %v, want the new script missing", diffs[0])
	}
	removed, err := generatecli.WriteArtifacts(arts, out)
	if err != nil {
		t.Fatal(err)
	}
	if len(stale) != 3 || !slices.Equal(stale, removed) {
		t.Errorf("stale = %v, removed = %v; want the same 3", stale, removed)
	}
}

// TestCheckArtifacts_DoesNotAskForWrite pins that gen --check passes on an
// output directory your user cannot write to (a read-only checkout), where
// WriteArtifacts stops.
func TestCheckArtifacts_DoesNotAskForWrite(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root writes to any directory")
	}
	out := t.TempDir()
	if err := os.Chmod(out, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(out, 0o755); err != nil {
			t.Error(err)
		}
	})
	arts := []generatecli.Artifact{{Rel: ".devcontainer/Dockerfile", Body: "x", Mode: 0}}
	diffs, err := generatecli.CheckArtifacts(arts, out, ".devcontainer/.gitignore")
	if err != nil || len(diffs) != 1 {
		t.Fatalf("CheckArtifacts = %v, %v, want the Dockerfile as new", diffs, err)
	}
	if _, err := generatecli.WriteArtifacts(arts, out); !fsx.Is(err, fsx.KindUnwritable) {
		t.Fatalf("WriteArtifacts = %v, want %s as one your user cannot write to", err, out)
	}
}
