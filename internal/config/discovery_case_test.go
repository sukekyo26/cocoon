package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx/fsxtest"
)

// skipIfIgnoresCase skips a test that needs two directories whose names
// differ only in letter case.
func skipIfIgnoresCase(t *testing.T, dir string) {
	t.Helper()
	mustWrite(t, filepath.Join(dir, "caseprobe"), "")
	if _, err := os.Stat(filepath.Join(dir, "CASEPROBE")); err == nil {
		t.Skip("the file system ignores letter case")
	}
}

// seedTree makes files under root (a trailing "/" makes a directory) and the
// symbolic links in links (name -> target, both in root).
func seedTree(t *testing.T, root string, files []string, links [][2]string) {
	t.Helper()
	for _, f := range files {
		p := filepath.Join(root, filepath.FromSlash(f))
		if strings.HasSuffix(f, "/") {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		mustWrite(t, p, "")
	}
	for _, l := range links {
		fsxtest.LinkOtherCase(t, root, l[1], l[0])
	}
}

// TestDiscover_DotCocoonOtherCase pins that a directory spelled .cocoon in
// other letter case is skipped like .cocoon when the file system says it is
// that directory (a host that ignores case, here a symbolic link), and only
// then: a separate .COCOON and a link with another name stay as they were.
func TestDiscover_DotCocoonOtherCase(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		files    []string
		links    [][2]string // name -> target
		cwd      string
		want     string // relative to root; "" = not found
		wantTwo  bool
		separate bool // needs .COCOON and .cocoon apart
	}{
		{name: "cwd .COCOON", files: []string{".cocoon/cocoon.toml"}, links: [][2]string{{".COCOON", ".cocoon"}}, cwd: ".COCOON", want: ".cocoon/cocoon.toml"},
		{name: "cwd .Cocoon", files: []string{".cocoon/workspace.toml"}, links: [][2]string{{".Cocoon", ".cocoon"}}, cwd: ".Cocoon", want: ".cocoon/workspace.toml"},
		{name: "cwd .COCOON/plugins", files: []string{".cocoon/cocoon.toml", ".cocoon/plugins/"}, links: [][2]string{{".COCOON", ".cocoon"}}, cwd: ".COCOON/plugins", want: ".cocoon/cocoon.toml"},
		{name: "both, cwd .COCOON", files: []string{"cocoon.toml", ".cocoon/cocoon.toml"}, links: [][2]string{{".COCOON", ".cocoon"}}, cwd: ".COCOON", wantTwo: true},
		{name: ".cocoon a link to .COCOON, cwd .COCOON", files: []string{".COCOON/cocoon.toml"}, links: [][2]string{{".cocoon", ".COCOON"}}, cwd: ".COCOON", want: ".cocoon/cocoon.toml"},
		{name: "link of another name to .cocoon", files: []string{".cocoon/cocoon.toml"}, links: [][2]string{{"cfg", ".cocoon"}}, cwd: "cfg", want: "cfg/cocoon.toml"},
		{name: "separate .COCOON beside .cocoon", files: []string{".COCOON/cocoon.toml", ".cocoon/"}, cwd: ".COCOON", want: ".COCOON/cocoon.toml", separate: true},
		{name: "separate .COCOON, no .cocoon", files: []string{".COCOON/cocoon.toml"}, cwd: ".COCOON", want: ".COCOON/cocoon.toml", separate: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			if tc.separate {
				skipIfIgnoresCase(t, root)
			}
			seedTree(t, root, tc.files, tc.links)
			got, err := config.Discover(filepath.Join(root, filepath.FromSlash(tc.cwd)))
			if tc.wantTwo {
				if !errors.Is(err, config.ErrTwoConfigs) {
					t.Fatalf("err = %v (got %q), want ErrTwoConfigs", err, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if want := filepath.Join(root, filepath.FromSlash(tc.want)); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}

// TestProjectRoot_DotCocoonOtherCase pins that ProjectRoot takes a config
// file's directory for .cocoon when the file system says it is that
// directory, and keeps the directory otherwise (also when nothing is there).
func TestProjectRoot_DotCocoonOtherCase(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		files    []string
		links    [][2]string
		want     string // relative to root
		separate bool
	}{
		{name: ".COCOON a link to .cocoon", files: []string{".cocoon/"}, links: [][2]string{{".COCOON", ".cocoon"}}, want: "."},
		{name: ".cocoon a link to .COCOON", files: []string{".COCOON/"}, links: [][2]string{{".cocoon", ".COCOON"}}, want: "."},
		{name: "separate .COCOON beside .cocoon", files: []string{".COCOON/", ".cocoon/"}, want: ".COCOON", separate: true},
		{name: "nothing there", want: ".COCOON"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			if tc.separate {
				skipIfIgnoresCase(t, root)
			}
			seedTree(t, root, tc.files, tc.links)
			want := filepath.Join(root, filepath.FromSlash(tc.want))
			if got := config.ProjectRoot(filepath.Join(root, ".COCOON", "cocoon.toml")); got != want {
				t.Errorf("ProjectRoot = %q, want %q", got, want)
			}
		})
	}
}

// TestDiscover_StopsAtHomeInOtherCase pins that the walk stops at $HOME
// reached in other letter case, either way round, instead of finding a
// config file above it.
func TestDiscover_StopsAtHomeInOtherCase(t *testing.T) {
	cases := []struct{ name, home, cwd string }{
		{name: "cwd through HOME, $HOME home", home: "home", cwd: "HOME/x"},
		{name: "cwd through home, $HOME HOME", home: "HOME", cwd: "home/x"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			seedTree(t, base, []string{"cocoon.toml", "home/x/"}, [][2]string{{"HOME", "home"}})
			t.Setenv("HOME", filepath.Join(base, tc.home))
			got, err := config.Discover(filepath.Join(base, filepath.FromSlash(tc.cwd)))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != "" {
				t.Fatalf("got %q, want \"\" (stopped at $HOME)", got)
			}
		})
	}
}

// TestDiscover_HomeSpelling pins that the walk stops at $HOME written with a
// trailing "/", "//" or "/./", and that a relative or empty $HOME is no
// boundary (the config file above is found), with the working directory under
// the $HOME that a relative one names.
//
//nolint:paralleltest // t.Setenv / t.Chdir.
func TestDiscover_HomeSpelling(t *testing.T) {
	cases := []struct {
		name, home string // "<B>" stands for the base directory
		found      bool
	}{
		{name: "plain", home: "<B>/home"},
		{name: "trailing /", home: "<B>/home/"},
		{name: "trailing //", home: "<B>/home//"},
		{name: "trailing /./", home: "<B>/home/./"},
		{name: "relative", home: "..", found: true},
		{name: "empty", home: "", found: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			seedTree(t, base, []string{"cocoon.toml", "home/x/"}, nil)
			cwd := filepath.Join(base, "home", "x")
			t.Chdir(cwd)
			t.Setenv("HOME", strings.ReplaceAll(tc.home, "<B>", base))
			got, err := config.Discover(cwd)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			want := ""
			if tc.found {
				want = filepath.Join(base, "cocoon.toml")
			}
			if got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}
