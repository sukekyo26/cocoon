package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx"
)

// wrongPlace makes a config place at p hold something other than a regular
// file your user can read, by shape, and returns the kind discovery names.
var wrongPlaces = []struct {
	name string
	make func(t *testing.T, p string)
	kind fsx.Kind
}{
	{"directory", func(t *testing.T, p string) { t.Helper(); mkdirAllT(t, p) }, fsx.KindIsDir},
	{"broken link", func(t *testing.T, p string) { t.Helper(); mustSymlink(t, "nowhere", p) }, fsx.KindBrokenLink},
	{"loop", func(t *testing.T, p string) { t.Helper(); mustSymlink(t, filepath.Base(p), p) }, fsx.KindLinkLoop},
	{"named pipe", func(t *testing.T, p string) {
		t.Helper()
		if err := syscall.Mkfifo(p, 0o600); err != nil {
			t.Skipf("mkfifo: %v", err)
		}
	}, fsx.KindNotRegular},
	{"unreadable", func(t *testing.T, p string) {
		t.Helper()
		if os.Geteuid() == 0 {
			t.Skip("root reads any file")
		}
		mustWrite(t, p, "")
		if err := os.Chmod(p, 0o200); err != nil {
			t.Fatal(err)
		}
	}, fsx.KindUnreadable},
}

func mkdirAllT(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func wantPlaceErr(t *testing.T, err error, kind fsx.Kind, at string) {
	t.Helper()
	var pe *fsx.PathError
	if !errors.As(err, &pe) || pe.Kind != kind || pe.At != at || pe.Role != fsx.RoleConfig {
		t.Fatalf("err = %#v, want %v at %s as the config file", err, kind, at)
	}
}

// TestDiscover_WrongPlaceStops pins that each of the two config places in a
// walked directory must hold nothing or a regular file your user can read:
// any other shape stops discovery there, naming it, also when another place
// of the same directory holds a good config file.
func TestDiscover_WrongPlaceStops(t *testing.T) {
	t.Parallel()
	places := []struct{ wrong, good string }{
		{"cocoon.toml", ".cocoon/cocoon.toml"},
		{".cocoon/cocoon.toml", "cocoon.toml"},
	}
	for _, pl := range places {
		for _, shape := range wrongPlaces {
			t.Run(pl.wrong+"/"+shape.name, func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				mkdirAllT(t, filepath.Join(dir, ".cocoon"))
				mustWrite(t, filepath.Join(dir, pl.good), "")
				p := filepath.Join(dir, pl.wrong)
				shape.make(t, p)
				_, err := config.Discover(dir)
				wantPlaceErr(t, err, shape.kind, p)
			})
		}
	}
}

// TestDiscover_WrongPlaceAboveStops pins that the walk stops at a wrong place
// in a directory above too: below a good config file's directory (a wrong
// place in the subdirectory) and with no config file at all below it, but not
// beyond a .git boundary, which the walk does not cross.
func TestDiscover_WrongPlaceAboveStops(t *testing.T) {
	t.Parallel()
	t.Run("wrong place in a subdirectory, good config above", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		mustWrite(t, filepath.Join(dir, "cocoon.toml"), "")
		sub := filepath.Join(dir, "sub")
		mkdirAllT(t, filepath.Join(sub, "cocoon.toml"))
		_, err := config.Discover(sub)
		wantPlaceErr(t, err, fsx.KindIsDir, filepath.Join(sub, "cocoon.toml"))
	})
	t.Run("no config below, wrong place above", func(t *testing.T) {
		t.Parallel()
		outer := t.TempDir()
		mkdirAllT(t, filepath.Join(outer, "cocoon.toml"))
		proj := filepath.Join(outer, "proj")
		mkdirAllT(t, proj)
		_, err := config.Discover(proj)
		wantPlaceErr(t, err, fsx.KindIsDir, filepath.Join(outer, "cocoon.toml"))
	})
	t.Run("wrong place beyond a .git boundary", func(t *testing.T) {
		t.Parallel()
		outer := t.TempDir()
		mkdirAllT(t, filepath.Join(outer, "cocoon.toml"))
		proj := filepath.Join(outer, "proj")
		mkdirAllT(t, filepath.Join(proj, ".git"))
		got, err := config.Discover(proj)
		if err != nil || got != "" {
			t.Fatalf("Discover = %q, %v, want nothing found", got, err)
		}
	})
}

// TestDiscover_WorkspaceTomlIsNoPlace pins that workspace.toml, the name of
// older versions, is not a config place: whatever shape it has, here or in
// .cocoon/, discovery passes it over and returns the cocoon.toml beside it.
func TestDiscover_WorkspaceTomlIsNoPlace(t *testing.T) {
	t.Parallel()
	for _, rel := range []string{"workspace.toml", ".cocoon/workspace.toml"} {
		for _, shape := range wrongPlaces {
			t.Run(rel+"/"+shape.name, func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				mkdirAllT(t, filepath.Join(dir, ".cocoon"))
				mustWrite(t, filepath.Join(dir, "cocoon.toml"), "")
				shape.make(t, filepath.Join(dir, filepath.FromSlash(rel)))
				got, err := config.Discover(dir)
				if err != nil || got != filepath.Join(dir, "cocoon.toml") {
					t.Fatalf("Discover = %q, %v, want the cocoon.toml", got, err)
				}
			})
		}
	}
}
