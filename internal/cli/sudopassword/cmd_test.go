//nolint:testpackage // replaces the unexported terminal and prompt seams.
package sudopasswordcli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"golang.org/x/crypto/bcrypt"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/sudopass"
)

// setup gives the command a HOME of its own and says whether it runs inside a
// container and reads a terminal. It returns the password file.
func setup(t *testing.T, inContainer, terminal bool) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COCOON_LANG", "en")
	sentinel := filepath.Join(t.TempDir(), "dockerenv")
	if inContainer {
		if err := os.WriteFile(sentinel, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	origSentinel, origTerminal, origField := generate.ContainerSentinelPath, stdinIsTerminal, runField
	generate.ContainerSentinelPath, stdinIsTerminal = sentinel, func() bool { return terminal }
	t.Cleanup(func() {
		generate.ContainerSentinelPath, stdinIsTerminal, runField = origSentinel, origTerminal, origField
	})
	return filepath.Join(home, filepath.FromSlash(sudopass.RelPath))
}

func execute(t *testing.T, stdin string) (out string, err error) {
	t.Helper()
	var buf bytes.Buffer
	cmd := NewCommand(&buf, &buf)
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetArgs(nil)
	err = cmd.Execute()
	return buf.String(), err
}

func wantPassword(t *testing.T, path, password string) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := bcrypt.CompareHashAndPassword(bytes.TrimSpace(body), []byte(password)); err != nil {
		t.Errorf("the file does not hold the hash of %q: %v", password, err)
	}
}

// TestStdin pins that the first line of stdin is the password, spaces kept,
// that one that cannot be used leaves the file as it was, and that the output
// never shows it.
//
//nolint:paralleltest // t.Setenv and package seams
func TestStdin(t *testing.T) {
	path := setup(t, false, false)
	for _, tc := range []struct{ in, want string }{
		{" pw 1 \nsecond\n", " pw 1 "}, {"pw2\r\n", "pw2"}, {"pw3", "pw3"},
	} {
		out, err := execute(t, tc.in)
		if err != nil {
			t.Fatalf("%q: %v", tc.in, err)
		}
		wantPassword(t, path, tc.want)
		if strings.Contains(out, "pw") || !strings.Contains(out, path) || !strings.Contains(out, "until it is started again") {
			t.Errorf("%q: output = %q", tc.in, out)
		}
	}
	for _, in := range []string{"", "\n", "a\rb\n", strings.Repeat("x", 73)} {
		if _, err := execute(t, in); !errors.Is(err, clihelpers.ErrFailure) || !strings.Contains(err.Error(), "nothing was written") {
			t.Errorf("%q: err = %v, want a failure that wrote nothing", in, err)
		}
		wantPassword(t, path, "pw3")
	}
}

// TestPrompt pins that two different answers are asked for again, and that an
// aborted prompt writes nothing.
//
//nolint:paralleltest // t.Setenv and package seams
func TestPrompt(t *testing.T) {
	path := setup(t, false, true)
	answers := []string{"one", "two", "three", "three"}
	runField = func(f huh.Field) error {
		if len(answers) == 0 {
			return clihelpers.CanceledErr()
		}
		f.Focus()
		for _, r := range answers[0] {
			f.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
		answers = answers[1:]
		return nil
	}
	out, err := execute(t, "")
	if err != nil || strings.Count(out, "The two passwords differ") != 1 {
		t.Fatalf("err = %v, output = %q, want one retry", err, out)
	}
	wantPassword(t, path, "three")

	if _, err := execute(t, ""); !errors.Is(err, clihelpers.ErrCanceled) {
		t.Errorf("err = %v, want canceled", err)
	}
	wantPassword(t, path, "three")
}

// TestBlockedPathFailsBeforeAsking pins that a directory at the path stops the
// command before it reads a password.
//
//nolint:paralleltest // t.Setenv and package seams
func TestBlockedPathFailsBeforeAsking(t *testing.T) {
	path := setup(t, false, true)
	runField = func(huh.Field) error {
		t.Error("asked for a password it cannot write")
		return nil
	}
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := execute(t, ""); !errors.Is(err, clihelpers.ErrFailure) || !strings.Contains(err.Error(), path+" is a directory") {
		t.Errorf("err = %v, want one naming %s", err, path)
	}
}

// TestInContainerWarnsBeforeAsking pins the order, and that the closing words
// do not speak of containers that would read this file.
//
//nolint:paralleltest // t.Setenv and package seams
func TestInContainerWarnsBeforeAsking(t *testing.T) {
	setup(t, true, true)
	var buf bytes.Buffer
	runField = func(huh.Field) error {
		if !strings.Contains(buf.String(), "inside a container") {
			t.Error("asked for the password before the warning")
		}
		return clihelpers.CanceledErr()
	}
	cmd := NewCommand(&buf, &buf)
	cmd.SetArgs(nil)
	if err := cmd.Execute(); !errors.Is(err, clihelpers.ErrCanceled) {
		t.Errorf("err = %v, want canceled", err)
	}
	stdinIsTerminal = func() bool { return false }
	out, err := execute(t, "pw\n")
	if err != nil || strings.Contains(out, "started again") {
		t.Errorf("err = %v, output = %q, want no word on a restart", err, out)
	}
}
