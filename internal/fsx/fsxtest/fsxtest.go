// Package fsxtest holds the file system helpers that tests in several
// packages share.
package fsxtest

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// LinkOtherCase makes dir/link a symbolic link to target, a name in dir that
// differs from link only in letter case (.COCOON to .cocoon), the closest a
// file system that tells case apart gets to one that ignores it. Where the
// file system ignores case, dir/link already is dir/target and is kept.
func LinkOtherCase(t *testing.T, dir, target, link string) {
	t.Helper()
	if err := os.Symlink(target, filepath.Join(dir, link)); err != nil && !errors.Is(err, fs.ErrExist) {
		t.Fatal(err)
	}
}
