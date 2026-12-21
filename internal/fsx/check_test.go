package fsx_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sukekyo26/cocoon/internal/fsx"
)

// targetCase builds a tree under root and names the path to check and where
// the *fsx.PathError it wants points (want "" for nil).
type targetCase struct {
	name  string
	setup func(t *testing.T, root string)
	path  string
	want  string
}

func mkdirT(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func fileT(t *testing.T, p string) {
	t.Helper()
	mkdirT(t, filepath.Dir(p))
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func symlinkT(t *testing.T, oldname, newname string) {
	t.Helper()
	mkdirT(t, filepath.Dir(newname))
	if err := os.Symlink(oldname, newname); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
}

func runTargetCases(t *testing.T, cases []targetCase, check func(path string) error) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			if tc.setup != nil {
				tc.setup(t, root)
			}
			err := check(filepath.Join(root, tc.path))
			if tc.want == "" {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}
			var pe *fsx.PathError
			if !errors.As(err, &pe) {
				t.Fatalf("err = %v, want *fsx.PathError", err)
			}
			if want := filepath.Join(root, tc.want); pe.At != want {
				t.Errorf("At = %s (%v), want %s", pe.At, pe.Kind, want)
			}
		})
	}
}

// TestCheck_FileTargets pins where a file cannot be written: a directory at
// the path (through a symlink only with ThereOverwrite), a symlink through a
// file at the path that cocoon would follow, or a non-directory at the nearest
// path above it that exists.
func TestCheck_FileTargets(t *testing.T) {
	t.Parallel()
	dirLink := func(t *testing.T, root string) {
		t.Helper()
		mkdirT(t, filepath.Join(root, "d"))
		symlinkT(t, filepath.Join(root, "d"), filepath.Join(root, "a", "f"))
	}
	common := []targetCase{
		{name: "missing", path: "a/f"},
		{name: "missing under missing directories", path: "a/b/c/f"},
		{name: "regular file", setup: func(t *testing.T, r string) { t.Helper(); fileT(t, filepath.Join(r, "a", "f")) }, path: "a/f"},
		{name: "directory", setup: func(t *testing.T, r string) { t.Helper(); mkdirT(t, filepath.Join(r, "a", "f")) }, path: "a/f", want: "a/f"},
		{name: "parent is a file", setup: func(t *testing.T, r string) { t.Helper(); fileT(t, filepath.Join(r, "a")) }, path: "a/f", want: "a"},
		{name: "grandparent is a file", setup: func(t *testing.T, r string) { t.Helper(); fileT(t, filepath.Join(r, "a")) }, path: "a/b/f", want: "a"},
		{name: "file above a missing directory", setup: func(t *testing.T, r string) { t.Helper(); fileT(t, filepath.Join(r, "a", "b")) }, path: "a/b/c/f", want: "a/b"},
		{name: "parent is a dangling symlink", setup: func(t *testing.T, r string) {
			t.Helper()
			symlinkT(t, filepath.Join(r, "gone"), filepath.Join(r, "a"))
		}, path: "a/f", want: "a"},
		{name: "parent is a symlink to a file", setup: func(t *testing.T, r string) {
			t.Helper()
			fileT(t, filepath.Join(r, "g"))
			symlinkT(t, filepath.Join(r, "g"), filepath.Join(r, "a"))
		}, path: "a/f", want: "a"},
		{name: "parent is a symlink to a directory", setup: func(t *testing.T, r string) {
			t.Helper()
			mkdirT(t, filepath.Join(r, "d"))
			symlinkT(t, filepath.Join(r, "d"), filepath.Join(r, "a"))
		}, path: "a/f"},
		{name: "dangling symlink at the path", setup: func(t *testing.T, r string) {
			t.Helper()
			symlinkT(t, filepath.Join(r, "gone"), filepath.Join(r, "a", "f"))
		}, path: "a/f"},
	}
	throughFile := func(t *testing.T, r string) {
		t.Helper()
		fileT(t, filepath.Join(r, "g"))
		symlinkT(t, filepath.Join(r, "g", "x"), filepath.Join(r, "a", "f"))
	}
	check := func(there fsx.IfThere) func(string) error {
		return func(p string) error {
			return fsx.Check(p, fsx.Target{Want: fsx.WantFile, There: there, Missing: fsx.MissingCreate})
		}
	}
	t.Run("replace", func(t *testing.T) {
		t.Parallel()
		cases := append([]targetCase{
			{name: "symlink to a directory", setup: dirLink, path: "a/f"},
			{name: "symlink through a file at the path", setup: throughFile, path: "a/f"},
		}, common...)
		runTargetCases(t, cases, check(fsx.ThereReplace))
	})
	t.Run("overwrite", func(t *testing.T) {
		t.Parallel()
		cases := append([]targetCase{
			{name: "symlink to a directory", setup: dirLink, path: "a/f", want: "a/f"},
			{name: "symlink through a file at the path", setup: throughFile, path: "a/f", want: "a/f"},
		}, common...)
		runTargetCases(t, cases, check(fsx.ThereOverwrite))
	})
}

// TestCheck_DirTargets pins where a directory cannot be made: something other
// than a directory at the path or at the nearest path above it that exists.
func TestCheck_DirTargets(t *testing.T) {
	t.Parallel()
	runTargetCases(t, []targetCase{
		{name: "missing", path: "a/d"},
		{name: "directory", setup: func(t *testing.T, r string) { t.Helper(); mkdirT(t, filepath.Join(r, "a", "d")) }, path: "a/d"},
		{name: "symlink to a directory", setup: func(t *testing.T, r string) {
			t.Helper()
			mkdirT(t, filepath.Join(r, "x"))
			symlinkT(t, filepath.Join(r, "x"), filepath.Join(r, "a", "d"))
		}, path: "a/d"},
		{name: "file", setup: func(t *testing.T, r string) { t.Helper(); fileT(t, filepath.Join(r, "a", "d")) }, path: "a/d", want: "a/d"},
		{name: "symlink to a file", setup: func(t *testing.T, r string) {
			t.Helper()
			fileT(t, filepath.Join(r, "x"))
			symlinkT(t, filepath.Join(r, "x"), filepath.Join(r, "a", "d"))
		}, path: "a/d", want: "a/d"},
		{name: "dangling symlink", setup: func(t *testing.T, r string) {
			t.Helper()
			symlinkT(t, filepath.Join(r, "gone"), filepath.Join(r, "a", "d"))
		}, path: "a/d", want: "a/d"},
		{name: "parent is a file", setup: func(t *testing.T, r string) { t.Helper(); fileT(t, filepath.Join(r, "a")) }, path: "a/d", want: "a"},
	}, func(p string) error {
		return fsx.Check(p, fsx.Target{Want: fsx.WantDir, There: fsx.ThereRead, Missing: fsx.MissingCreate})
	})
}

// TestCheck_PermissionIsNotFine pins that a permission denied above the path
// is returned as one, not taken as a missing path that can be made.
func TestCheck_PermissionIsNotFine(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root reads any directory")
	}
	root := t.TempDir()
	locked := filepath.Join(root, "locked")
	mkdirT(t, locked)
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(locked, 0o755); err != nil {
			t.Error(err)
		}
	})
	err := fsx.Check(filepath.Join(locked, "f"), fsx.Target{
		Want: fsx.WantFile, There: fsx.ThereReplace, Missing: fsx.MissingCreate,
	})
	if !fsx.Is(err, fsx.KindUnsearchable) || !errors.Is(err, os.ErrPermission) {
		t.Errorf("err = %v, want the locked directory as one that cannot be entered", err)
	}
}

// TestCheckWrite pins where CheckWrite asks for write permission: the nearest
// directory that exists for a path cocoon makes (a broken link at the path
// too), the parent for one it renames over, and nowhere for one it leaves as
// it is. Check alone passes every case, as gen --check does not ask.
func TestCheckWrite(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root writes to any directory")
	}
	file := func(there fsx.IfThere) fsx.Target {
		return fsx.Target{Want: fsx.WantFile, There: there, Missing: fsx.MissingCreate}
	}
	makeDir := fsx.Target{Want: fsx.WantDir, There: fsx.ThereRead, Missing: fsx.MissingCreate}
	existing := func(rel string) func(t *testing.T, r string) {
		return func(t *testing.T, r string) { t.Helper(); fileT(t, filepath.Join(r, rel)) }
	}
	brokenLink := func(rel string) func(t *testing.T, r string) {
		return func(t *testing.T, r string) { t.Helper(); symlinkT(t, filepath.Join(r, "gone"), filepath.Join(r, rel)) }
	}
	for _, tc := range []struct {
		name   string
		setup  func(t *testing.T, root string)
		path   string
		target fsx.Target
		want   string // At, relative to root; "" for nil
	}{
		{name: "made below a missing directory", path: "ro/a/f", target: file(fsx.ThereReplace), want: "ro"},
		{name: "directory made", path: "ro/d", target: makeDir, want: "ro"},
		{name: "renamed over", setup: existing("ro/f"), path: "ro/f", target: file(fsx.ThereReplace), want: "ro"},
		{name: "read and renamed over", setup: existing("ro/f"), path: "ro/f", target: file(fsx.ThereOverwrite), want: "ro"},
		{name: "kept", setup: existing("ro/f"), path: "ro/f", target: file(fsx.ThereKeep)},
		{name: "used", setup: existing("ro/f"), path: "ro/f", target: file(fsx.ThereUse)},
		{name: "broken link at the path", setup: brokenLink("ro/f"), path: "ro/f", target: file(fsx.ThereOverwrite), want: "ro"},
		{name: "broken link in a directory it can write", setup: brokenLink("rw/f"), path: "rw/f", target: file(fsx.ThereOverwrite)},
		{name: "made in a directory it can write", path: "rw/a/f", target: file(fsx.ThereReplace)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			mkdirT(t, filepath.Join(root, "ro"))
			mkdirT(t, filepath.Join(root, "rw"))
			if tc.setup != nil {
				tc.setup(t, root)
			}
			ro := filepath.Join(root, "ro")
			if err := os.Chmod(ro, 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.Chmod(ro, 0o755); err != nil {
					t.Error(err)
				}
			})
			p := filepath.Join(root, tc.path)
			if err := fsx.Check(p, tc.target); err != nil {
				t.Fatalf("Check = %v, want nil", err)
			}
			err := fsx.CheckWrite(p, tc.target)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("CheckWrite = %v, want nil", err)
				}
				return
			}
			var pe *fsx.PathError
			if !errors.As(err, &pe) || pe.Kind != fsx.KindUnwritable || pe.At != filepath.Join(root, tc.want) || pe.Path != p {
				t.Fatalf("CheckWrite = %v, want %s as one your user cannot write to", err, tc.want)
			}
		})
	}
}
