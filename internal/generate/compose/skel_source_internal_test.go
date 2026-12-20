package compose

import (
	"os"
	"path/filepath"
	"testing"
)

// TestReadSkelSource_Shapes pins what a path inside a skel source reads as:
// absent when nothing is there, also under a file, under a symbolic link to a
// file and under a broken symbolic link; a file and a directory as themselves.
func TestReadSkelSource_Shapes(t *testing.T) {
	t.Parallel()
	build := t.TempDir()
	src := filepath.Join(build, "skel")
	if err := os.MkdirAll(filepath.Join(src, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "f"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for link, to := range map[string]string{"lf": "f", "lb": "gone"} {
		if err := os.Symlink(to, filepath.Join(src, link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		rel  string
		want skelPath
	}{
		{"nope", skelAbsent},
		{"f/x", skelAbsent},
		{"lf/x", skelAbsent},
		{"lb/x", skelAbsent},
		{"f", skelFile},
		{"d", skelDir},
	} {
		if got, err := readSkelSource(build, "skel", tc.rel); err != nil || got != tc.want {
			t.Errorf("%s: got %v, %v; want %v and no error", tc.rel, got, err, tc.want)
		}
	}
}
