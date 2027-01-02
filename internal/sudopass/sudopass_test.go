package sudopass_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/dockerfile"
	"github.com/sukekyo26/cocoon/internal/sudopass"
)

const hash = "$2a$12$abcdefghijklmnopqrstuvABCDEFGHIJKLMNOPQRSTUVWXYZ01234"

func TestProblem(t *testing.T) {
	t.Parallel()
	const (
		empty     = "sudo_password_err_empty"
		multiline = "sudo_password_err_multiline"
		tooLong   = "sudo_password_err_too_long"
	)
	for in, want := range map[string]string{
		"s3cr3t": "", "p@ss:w=rd/x": "", " two words ": "",
		"": empty, "   ": empty, "\n": empty,
		"a\nb": multiline, "pw\n": multiline, "pw\rmore": multiline, "a\x00b": multiline,
		strings.Repeat("x", 72): "", strings.Repeat("x", 73): tooLong,
		strings.Repeat("あ", 24): "", strings.Repeat("あ", 25): tooLong, // 3 bytes each
	} {
		if got := sudopass.Problem(in); got != want {
			t.Errorf("Problem(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()
	for body, ok := range map[string]bool{
		hash: true, hash + "\n": true, hash + "\n\n": true,
		"": false, "\n" + hash: false, hash + "\r\n": false, hash + "\n" + hash + "\n": false,
		"plain password\n": false, "SUDO_PASSWORD=x\n": false, hash + "x": false, "root:" + hash: false,
		"$6$salt$" + strings.Repeat("a", 86): false,
	} {
		p := filepath.Join(t.TempDir(), "f")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := sudopass.Check(p); (err == nil) != ok || !ok && !errors.Is(err, sudopass.ErrNotHash) {
			t.Errorf("Check of %q = %v, want ok %v", body, err, ok)
		}
	}
	if err := sudopass.Check(filepath.Join(t.TempDir(), "none")); !fsx.Is(err, fsx.KindMissing) {
		t.Errorf("Check of no file = %v, want missing", err)
	}
}

// TestScriptsTakeTheSameHash pins that manage.sh and the entrypoint, static
// files, accept what Check accepts.
func TestScriptsTakeTheSameHash(t *testing.T) {
	t.Parallel()
	want := "local re='" + sudopass.HashPattern + "'"
	for name, script := range map[string]string{"manage.sh": generate.ManageScript(), "entrypoint": dockerfile.EntrypointScript()} {
		if !strings.Contains(script, want) {
			t.Errorf("%s does not hold %s", name, want)
		}
	}
}

// TestWrite pins that the file holds a hash of the password and never the
// password, for the user alone, in a directory made for the user alone.
func TestWrite(t *testing.T) {
	t.Parallel()
	const password = " p@s:w=rd " //nolint:gosec // G101: a test value
	p := filepath.Join(t.TempDir(), ".cocoon", "sudo-password")
	if err := sudopass.Write(p, password); err != nil {
		t.Fatal(err)
	}
	if err := sudopass.Check(p); err != nil {
		t.Errorf("Check of what Write wrote: %v", err)
	}
	body, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := bcrypt.CompareHashAndPassword(body[:len(body)-1], []byte(password)); err != nil {
		t.Errorf("the hash does not match the password: %v", err)
	}
	for path, want := range map[string]os.FileMode{p: 0o600, filepath.Dir(p): 0o700} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: mode %v (%v), want %o", path, info.Mode().Perm(), err, want)
		}
	}
}

// TestWrite_ReplacesALink pins that a symlink at the path becomes a file, so
// the hash does not go into the repository the link leads to, and that the
// mode of a ~/.cocoon already there stays.
func TestWrite_ReplacesALink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	dotfile, p := filepath.Join(dir, "dotfile"), filepath.Join(dir, ".cocoon", "sudo-password")
	if err := os.WriteFile(dotfile, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dotfile, p); err != nil {
		t.Fatal(err)
	}
	if err := sudopass.Write(p, "pw"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(p); err != nil || !info.Mode().IsRegular() {
		t.Errorf("the link was not replaced: %v, %v", info, err)
	}
	if body, err := os.ReadFile(dotfile); err != nil || string(body) != "mine" {
		t.Errorf("the link's target = %q, %v, want it unchanged", body, err)
	}
	if info, err := os.Stat(filepath.Dir(p)); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("the directory's mode changed: %v, %v", info, err)
	}
}

// TestVisibleThrough builds each layout under a HOME and asks whether a mount
// of source shows the container the password file.
func TestVisibleThrough(t *testing.T) {
	t.Parallel()
	link := func(t *testing.T, to, at string) {
		t.Helper()
		if err := os.Symlink(to, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name   string
		noFile bool // ~/.cocoon does not exist yet
		setup  func(t *testing.T, home string)
		source string // under home
		want   bool
	}{
		{"home", false, nil, ".", true},
		{"a directory above home", false, nil, "..", true},
		{"~/.cocoon", false, nil, ".cocoon", true},
		{"the file itself", false, nil, ".cocoon/sudo-password", true},
		{"home, before the file is there", true, nil, ".", true},
		{"~/.cocoon, before it is there", true, nil, ".cocoon", true},
		{"beside it", false, nil, ".cocoon/certs", false},
		{"a name that starts the same", false, nil, ".cocoon-x", false},
		{"a project", false, nil, "work/app", false},
		{"a link to home", false, func(t *testing.T, home string) {
			t.Helper()
			link(t, home, filepath.Join(home, "work", "l"))
		}, "work/l", true},
		{"~/.cocoon leads into the mount", true, func(t *testing.T, home string) {
			t.Helper()
			link(t, "work/app", filepath.Join(home, ".cocoon"))
		}, "work", true},
		{"~/.cocoon leads out of the mounted home", true, func(t *testing.T, home string) {
			t.Helper()
			link(t, filepath.Dir(home), filepath.Join(home, ".cocoon"))
		}, ".", true},
		{"a link on the way is in the mount", true, func(t *testing.T, home string) {
			t.Helper()
			link(t, "work/hop", filepath.Join(home, ".cocoon"))
			link(t, "../other", filepath.Join(home, "work", "hop"))
		}, "work", true},
		{"a hard link to the file", false, func(t *testing.T, home string) {
			t.Helper()
			if err := os.Link(filepath.Join(home, ".cocoon", "sudo-password"), filepath.Join(home, "work", "h")); err != nil {
				t.Skip(err)
			}
		}, "work/h", true},
		{"a link loop", true, func(t *testing.T, home string) {
			t.Helper()
			link(t, ".cocoon", filepath.Join(home, ".cocoon"))
		}, "work", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			home := filepath.Join(t.TempDir(), "h")
			for _, d := range []string{"work/app", "other"} {
				if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			file := filepath.Join(home, ".cocoon", "sudo-password")
			if !tc.noFile {
				if err := os.MkdirAll(filepath.Join(home, ".cocoon", "certs"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(hash), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.setup != nil {
				tc.setup(t, home)
			}
			if got := sudopass.VisibleThrough(filepath.Join(home, tc.source), file); got != tc.want {
				t.Errorf("VisibleThrough(%s) = %v, want %v", tc.source, got, tc.want)
			}
		})
	}
}
