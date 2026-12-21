package gencli_test

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
)

// genWithin runs gen with args and fails the test when it does not return in
// time: a read that waits on a named pipe never does.
func genWithin(t *testing.T, args ...string) error {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, _, err := runGenArgs(t, args...)
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("gen did not return: it waits on the named pipe")
		return nil
	}
}

// releaseWriter opens the named pipe p to read for a moment, so a writer
// blocked opening it goes on and ends.
func releaseWriter(p string) {
	if r, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0); err == nil {
		_ = r.Close()
	}
}

// TestGen_WorkspaceFlagNotAConfigFile pins that a --workspace value that is
// not a regular file is a usage error naming --workspace, and that gen
// neither waits on nor reads a named pipe, with something writing to it or
// not.
func TestGen_WorkspaceFlagNotAConfigFile(t *testing.T) {
	for _, shape := range []string{"directory", "named pipe", "named pipe with a writer"} {
		t.Run(shape, func(t *testing.T) {
			work := t.TempDir()
			t.Setenv("HOME", filepath.Join(work, "home"))
			pinEnglish(t)
			t.Chdir(work)
			p := filepath.Join(work, "cfg")
			if shape == "directory" {
				mustDo(t, os.Mkdir(p, 0o755))
			} else if err := syscall.Mkfifo(p, 0o600); err != nil {
				t.Skipf("mkfifo: %v", err)
			}
			if shape == "named pipe with a writer" {
				go func() {
					w, err := os.OpenFile(p, os.O_WRONLY, 0)
					if err != nil {
						return
					}
					defer w.Close()
					if _, err := w.WriteString(minimalWorkspaceTOML); err != nil {
						return
					}
				}()
				t.Cleanup(func() { releaseWriter(p) })
			}
			err := genWithin(t, "--workspace", p, "--output", filepath.Join(work, "out"))
			if !errors.Is(err, clihelpers.ErrUsage) || !strings.Contains(err.Error(), "--workspace") || !strings.Contains(err.Error(), p) {
				t.Fatalf("gen: err = %v, want ErrUsage naming --workspace and %s", err, p)
			}
			if _, statErr := os.Stat(filepath.Join(work, "out")); !errors.Is(statErr, os.ErrNotExist) {
				t.Errorf("gen wrote the output: %v", statErr)
			}
		})
	}
}

// TestGen_WorkspaceFlagFdOfRegularFile pins that a --workspace path that
// leads to a regular file through /proc/self/fd, the form of
// --workspace /dev/stdin < cocoon.toml, passes.
func TestGen_WorkspaceFlagFdOfRegularFile(t *testing.T) {
	work := t.TempDir()
	home := filepath.Join(work, "home")
	mustDo(t, os.Mkdir(home, 0o755))
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)
	cfg := filepath.Join(work, "cocoon.toml")
	mustDo(t, os.WriteFile(cfg, []byte(minimalWorkspaceTOML), 0o600))
	f, err := os.Open(cfg)
	mustDo(t, err)
	t.Cleanup(func() { _ = f.Close() })
	fd := "/proc/self/fd/" + strconv.Itoa(int(f.Fd()))
	if _, err := os.Stat(fd); err != nil {
		t.Skipf("no /proc/self/fd: %v", err)
	}
	out := filepath.Join(work, "out")
	if err := genWithin(t, "--workspace", fd, "--output", out); err != nil {
		t.Fatalf("gen --workspace %s: %v", fd, err)
	}
}

// TestGen_SkelSourceStopsBeforeWriting pins that gen and gen --check stop on a
// skel source the image build cannot copy before they write anything: one
// that is not there, and a directory your user cannot enter with a
// [home_files] file below its target, which names the entry, not the raw
// read error of the overlap check.
//
//nolint:paralleltest // sets HOME and the working directory.
func TestGen_SkelSourceStopsBeforeWriting(t *testing.T) {
	for _, check := range []bool{false, true} {
		for _, shape := range []string{"missing", "cannot enter"} {
			t.Run(shape+"/check="+strconv.FormatBool(check), func(t *testing.T) {
				home := filepath.Join(t.TempDir(), "home")
				mustDo(t, os.Mkdir(home, 0o755))
				work := setupPermissionGen(t, skelDirWorkspaceTOML, home)
				if shape == "cannot enter" {
					src := filepath.Join(work, "s", "gh")
					mustDo(t, os.MkdirAll(src, 0o755))
					mustDo(t, os.WriteFile(filepath.Join(src, "hosts.yml"), nil, 0o600))
					chmodRestored(t, src, 0o600)
				}
				var args []string
				if check {
					args = []string{"--check"}
				}
				_, _, err := runGenArgs(t, args...)
				if !errors.Is(err, clihelpers.ErrFailure) || !strings.Contains(err.Error(), "container.skel.0.source: ") {
					t.Fatalf("gen %v: err = %v, want ErrFailure at container.skel.0.source", args, err)
				}
				if strings.Contains(err.Error(), "read the skel source") {
					t.Errorf("gen %v: err = %v, want the entry's text, not the raw read error", args, err)
				}
				assertNoDevcontainer(t, work)
				if _, statErr := os.Lstat(filepath.Join(home, ".config", "gh", "hosts.yml")); !errors.Is(statErr, os.ErrNotExist) {
					t.Errorf("gen %v made the [home_files] file: %v", args, statErr)
				}
			})
		}
	}
}

// TestGen_CertsDirUnreadable pins that a ~/.cocoon/certs your user cannot
// list stops gen before it writes anything, naming the directory.
//
//nolint:paralleltest // sets HOME and the working directory.
func TestGen_CertsDirUnreadable(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	certs := filepath.Join(home, ".cocoon", "certs")
	mustDo(t, os.MkdirAll(certs, 0o755))
	work := setupPermissionGen(t, minimalWorkspaceTOML+"\n[certificates]\nenable = true\n", home)
	chmodRestored(t, certs, 0o300)
	_, _, err := runGenArgs(t)
	if !errors.Is(err, clihelpers.ErrFailure) || !strings.Contains(err.Error(), "Your user cannot read "+certs) {
		t.Fatalf("gen: err = %v, want ErrFailure: your user cannot read %s", err, certs)
	}
	assertNoDevcontainer(t, work)
}

const gitconfigWorkspaceTOML = minimalWorkspaceTOML + "\n[home_files]\nfiles = [\".gitconfig\"]\n"

// TestGen_HomeFileLink pins what gen asks of a [home_files] path that is a
// symbolic link, which it leaves as it is and docker follows as root: one
// that leads nowhere stops gen at the entry, one into a directory your user
// cannot enter passes.
//
//nolint:paralleltest // sets HOME and the working directory.
func TestGen_HomeFileLink(t *testing.T) {
	t.Run("broken link", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), "home")
		mustDo(t, os.Mkdir(home, 0o755))
		work := setupPermissionGen(t, gitconfigWorkspaceTOML, home)
		mustDo(t, os.Symlink("nowhere", filepath.Join(home, ".gitconfig")))
		_, _, err := runGenArgs(t)
		if !errors.Is(err, clihelpers.ErrFailure) || !strings.Contains(err.Error(), "home_files.files.0: ") {
			t.Fatalf("gen: err = %v, want ErrFailure at home_files.files.0", err)
		}
		assertNoDevcontainer(t, work)
	})
	t.Run("link into a directory your user cannot enter", func(t *testing.T) {
		root := t.TempDir()
		home := filepath.Join(root, "home")
		mustDo(t, os.Mkdir(home, 0o755))
		setupPermissionGen(t, gitconfigWorkspaceTOML, home)
		closed := filepath.Join(root, "closed")
		mustDo(t, os.Mkdir(closed, 0o755))
		mustDo(t, os.WriteFile(filepath.Join(closed, "gitconfig"), nil, 0o600))
		mustDo(t, os.Symlink(filepath.Join(closed, "gitconfig"), filepath.Join(home, ".gitconfig")))
		chmodRestored(t, closed, 0o000)
		if _, _, err := runGenArgs(t); err != nil {
			t.Fatalf("gen: %v", err)
		}
	})
}
