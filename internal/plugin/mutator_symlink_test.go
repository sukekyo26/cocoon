package plugin_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	symlinkSeed = "[plugins]\nenable = [\"go\"]\n"
	symlinkWant = "[plugins]\nenable = [\"go=1.22.0\"]\n"
)

func mustSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
}

// symlinkDirs returns <tmp>/real holding c.toml (mode 0600) and an empty
// <tmp>/ws to link from.
func symlinkDirs(t *testing.T) (realDir, wsDir string) {
	t.Helper()
	root := t.TempDir()
	realDir, wsDir = filepath.Join(root, "real"), filepath.Join(root, "ws")
	for _, d := range []string{realDir, wsDir} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(realDir, "c.toml"), []byte(symlinkSeed), 0o600); err != nil {
		t.Fatal(err)
	}
	return realDir, wsDir
}

func assertLink(t *testing.T, link, want string) {
	t.Helper()
	got, err := os.Readlink(link)
	if err != nil {
		t.Fatalf("%s is no longer a symlink: %v", link, err)
	}
	if got != want {
		t.Errorf("%s -> %q, want %q", link, got, want)
	}
}

func assertFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path) //nolint:gosec // tmp under t.TempDir
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s = %q, want %q", path, got, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("%s mode = %o, want 600", path, info.Mode().Perm())
	}
}

func assertNoTemp(t *testing.T, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		left, err := filepath.Glob(filepath.Join(d, ".cocoon-tmp-*"))
		if err != nil {
			t.Fatal(err)
		}
		if len(left) != 0 {
			t.Errorf("temp files left: %v", left)
		}
	}
}

// TestUpsertPinWritesThroughSymlink pins that a symlinked config file stays a
// symlink and the file it leads to gets the pin and keeps its mode.
func TestUpsertPinWritesThroughSymlink(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		// link creates the links and returns the path to pin and each
		// link with the target it must still have afterwards.
		link func(t *testing.T, realDir, wsDir string) (string, map[string]string)
	}{
		{"relative", func(t *testing.T, _, wsDir string) (string, map[string]string) {
			t.Helper()
			p := filepath.Join(wsDir, "cocoon.toml")
			mustSymlink(t, "../real/c.toml", p)
			return p, map[string]string{p: "../real/c.toml"}
		}},
		{"absolute", func(t *testing.T, realDir, wsDir string) (string, map[string]string) {
			t.Helper()
			p, target := filepath.Join(wsDir, "cocoon.toml"), filepath.Join(realDir, "c.toml")
			mustSymlink(t, target, p)
			return p, map[string]string{p: target}
		}},
		{"chain", func(t *testing.T, realDir, wsDir string) (string, map[string]string) {
			t.Helper()
			p, mid := filepath.Join(wsDir, "cocoon.toml"), filepath.Join(realDir, "mid.toml")
			mustSymlink(t, "c.toml", mid)
			mustSymlink(t, "../real/mid.toml", p)
			return p, map[string]string{p: "../real/mid.toml", mid: "c.toml"}
		}},
		{"parent_directory", func(t *testing.T, _, wsDir string) (string, map[string]string) {
			t.Helper()
			dir := filepath.Join(wsDir, "linked")
			mustSymlink(t, "../real", dir)
			return filepath.Join(dir, "c.toml"), map[string]string{dir: "../real"}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			realDir, wsDir := symlinkDirs(t)
			path, links := tc.link(t, realDir, wsDir)
			if err := upsertPin(path, "go", "=1.22.0"); err != nil {
				t.Fatalf("UpsertPinAndMethod: %v", err)
			}
			for link, target := range links {
				assertLink(t, link, target)
			}
			assertFile(t, filepath.Join(realDir, "c.toml"), symlinkWant)
			assertNoTemp(t, realDir, wsDir)
		})
	}
}

// TestUpsertPinSymlinkTargetDirNotWritable pins that the write fails, naming
// the config file the user has, and changes neither the link nor its target.
func TestUpsertPinSymlinkTargetDirNotWritable(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	realDir, wsDir := symlinkDirs(t)
	path := filepath.Join(wsDir, "cocoon.toml")
	mustSymlink(t, "../real/c.toml", path)
	if err := os.Chmod(realDir, 0o500); err != nil { //nolint:gosec // a directory needs its x bit.
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(realDir, 0o700); err != nil { //nolint:gosec // restore so TempDir can clean up.
			t.Error(err)
		}
	})

	err := upsertPin(path, "go", "=1.22.0")
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("err = %v, want fs.ErrPermission", err)
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("error does not name %s: %v", path, err)
	}
	assertLink(t, path, "../real/c.toml")
	assertFile(t, filepath.Join(realDir, "c.toml"), symlinkSeed)
	assertNoTemp(t, realDir, wsDir)
}
