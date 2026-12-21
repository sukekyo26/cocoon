package fsx_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sukekyo26/cocoon/internal/fsx"
)

func chmodT(t *testing.T, p string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(p, 0o755); err != nil {
			t.Error(err)
		}
	})
}

// passes marks a case that wants no error.
const passes fsx.Kind = 255

// TestCheck_ReadDirectory pins that what cocoon reads must be readable when it
// is a directory too: one your user cannot enter is KindUnsearchable, one it
// cannot list KindUnreadable, at that directory. ThereUse, what docker uses,
// asks neither.
func TestCheck_ReadDirectory(t *testing.T) {
	t.Parallel()
	skipRoot(t)
	read := fsx.Target{Want: fsx.WantDir, There: fsx.ThereRead, Missing: fsx.MissingFail}
	either := fsx.Target{Want: fsx.WantEither, There: fsx.ThereRead, Missing: fsx.MissingFail}
	use := fsx.Target{Want: fsx.WantDir, There: fsx.ThereUse, Missing: fsx.MissingFail}
	cases := []struct {
		name string
		mode os.FileMode
		t    fsx.Target
		kind fsx.Kind
	}{
		{"cannot list", 0o300, read, fsx.KindUnreadable},
		{"cannot enter", 0o600, read, fsx.KindUnsearchable},
		{"either, cannot list", 0o300, either, fsx.KindUnreadable},
		{"readable", 0o700, read, passes},
		{"use, cannot list", 0o311, use, passes},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Helper()
			t.Parallel()
			d := filepath.Join(t.TempDir(), "d")
			mkdirT(t, d)
			chmodT(t, d, tc.mode)
			err := fsx.Check(d, tc.t)
			if tc.kind == passes {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}
			wantKind(t, err, tc.kind, d)
		})
	}
	t.Run("either, a named pipe", func(t *testing.T) {
		t.Helper()
		t.Parallel()
		p := filepath.Join(t.TempDir(), "p")
		mkfifoT(t, p)
		wantKind(t, fsx.Check(p, either), fsx.KindNotRegular, p)
	})
}

// TestCheck_KeepLink pins ThereKeep: a link at the path is left as it is and
// must lead somewhere, as docker follows it; where it leads need not be a file
// or reachable by your user, as docker follows it as root.
func TestCheck_KeepLink(t *testing.T) {
	t.Parallel()
	skipRoot(t)
	keep := fsx.Target{Want: fsx.WantFile, There: fsx.ThereKeep, Missing: fsx.MissingCreate}
	cases := []struct {
		name  string
		setup func(t *testing.T, root, p string)
		kind  fsx.Kind // -1 for nil
	}{
		{"broken link", func(t *testing.T, root, p string) {
			t.Helper()
			symlinkT(t, "nowhere", p)
		}, fsx.KindBrokenLink},
		{"loop", func(t *testing.T, root, p string) {
			t.Helper()
			symlinkT(t, "f", p)
		}, fsx.KindLinkLoop},
		{"through a file", func(t *testing.T, root, p string) {
			t.Helper()
			fileT(t, filepath.Join(root, "file"))
			symlinkT(t, filepath.Join(root, "file", "x"), p)
		}, fsx.KindLinkThroughFile},
		{"to a directory", func(t *testing.T, root, p string) {
			t.Helper()
			mkdirT(t, filepath.Join(root, "d"))
			symlinkT(t, filepath.Join(root, "d"), p)
		}, passes},
		{"to a device", func(t *testing.T, root, p string) {
			t.Helper()
			symlinkT(t, os.DevNull, p)
		}, passes},
		{"into a directory your user cannot enter", func(t *testing.T, root, p string) {
			t.Helper()
			fileT(t, filepath.Join(root, "closed", "x"))
			symlinkT(t, filepath.Join(root, "closed", "x"), p)
			chmodT(t, filepath.Join(root, "closed"), 0o000)
		}, passes},
		{"a real directory", func(t *testing.T, root, p string) {
			t.Helper()
			mkdirT(t, p)
		}, fsx.KindIsDir},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Helper()
			t.Parallel()
			root := t.TempDir()
			p := filepath.Join(root, "f")
			tc.setup(t, root, p)
			err := fsx.Check(p, keep)
			if tc.kind == passes {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}
			wantKind(t, err, tc.kind, p)
		})
	}
}

// TestCheckWrite_InPlace pins ThereWrite, a file cocoon writes into where it
// is: one there must let your user write to it (its directory need not), one
// not there needs a directory to make it in, and a broken link at the path is
// not replaced, so it stops.
func TestCheckWrite_InPlace(t *testing.T) {
	t.Parallel()
	skipRoot(t)
	inPlace := fsx.Target{Want: fsx.WantFile, There: fsx.ThereWrite, Missing: fsx.MissingCreate}
	t.Run("read-only file in a writable directory", func(t *testing.T) {
		t.Helper()
		t.Parallel()
		p := filepath.Join(t.TempDir(), "f")
		fileT(t, p)
		chmodT(t, p, 0o444)
		wantKind(t, fsx.CheckWrite(p, inPlace), fsx.KindUnwritable, p)
	})
	t.Run("writable file in a read-only directory", func(t *testing.T) {
		t.Helper()
		t.Parallel()
		d := t.TempDir()
		p := filepath.Join(d, "f")
		fileT(t, p)
		chmodT(t, d, 0o555)
		if err := fsx.CheckWrite(p, inPlace); err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
	})
	t.Run("nothing there, read-only directory", func(t *testing.T) {
		t.Helper()
		t.Parallel()
		d := t.TempDir()
		chmodT(t, d, 0o555)
		wantKind(t, fsx.CheckWrite(filepath.Join(d, "f"), inPlace), fsx.KindUnwritable, d)
	})
	t.Run("broken link", func(t *testing.T) {
		t.Helper()
		t.Parallel()
		p := filepath.Join(t.TempDir(), "f")
		symlinkT(t, "nowhere", p)
		wantKind(t, fsx.Check(p, inPlace), fsx.KindBrokenLink, p)
		wantKind(t, fsx.CheckWrite(p, inPlace), fsx.KindBrokenLink, p)
	})
}
