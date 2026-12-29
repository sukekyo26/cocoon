//nolint:testpackage // replaces the unexported answers and prompt seams.
package initcli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

const sudoHash = "$2a$12$abcdefghijklmnopqrstuvABCDEFGHIJKLMNOPQRSTUVWXYZ01234"

// setupSudoHome gives init a HOME and a project of its own, on a host or
// inside a container, and returns the password file.
func setupSudoHome(t *testing.T, inContainer bool) string {
	t.Helper()
	pinEnglish(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(t.TempDir())
	orig := generate.ContainerSentinelPath
	t.Cleanup(func() { generate.ContainerSentinelPath = orig })
	generate.ContainerSentinelPath = filepath.Join(home, "dockerenv")
	if inContainer {
		writeFileT(t, generate.ContainerSentinelPath, "")
	}
	return filepath.Join(home, ".cocoon", "sudo-password")
}

// TestPromptSudoPassword_AsksOnlyWhereItCanBeUsed pins that init asks on the
// host while there is no password file, and never over one that is there.
//
//nolint:paralleltest // t.Setenv and package seams
func TestPromptSudoPassword_AsksOnlyWhereItCanBeUsed(t *testing.T) {
	orig := askSudoPassword
	t.Cleanup(func() { askSudoPassword = orig })
	for _, tc := range []struct {
		name, mode, body string
		inContainer      bool
		want             bool
	}{
		{"no file", config.SudoModePassword, "", false, true},
		{"another mode", config.SudoModeNoPasswd, "", false, false},
		{"a hash", config.SudoModePassword, sudoHash, false, false},
		{"something else", config.SudoModePassword, "hunter2", false, false},
		{"in a container", config.SudoModePassword, "", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := setupSudoHome(t, tc.inContainer)
			if tc.body != "" {
				writeFileT(t, path, tc.body)
			}
			asked := false
			askSudoPassword = func(*i18n.Catalog) (string, error) {
				asked = true
				return "pw", nil
			}
			ans := initAnswers{Sudo: tc.mode}
			if err := promptSudoPassword(&ans, i18n.New(i18n.LangEN)); err != nil {
				t.Fatal(err)
			}
			if asked != tc.want || (ans.SudoPassword == "pw") != tc.want {
				t.Errorf("asked = %v, want %v", asked, tc.want)
			}
		})
	}
}

func runSudoInit(t *testing.T) (string, error) {
	t.Helper()
	var out bytes.Buffer
	cmd := NewCommand(&out, &out)
	cmd.SetArgs([]string{
		"--yes", "--service-name", "svc", "--username", "dev",
		"--image", "ubuntu", "--image-version", "24.04", "--sudo", "password",
	})
	err := cmd.Execute()
	return out.String(), err
}

// answerSudoPassword makes init take password as the answer to the prompt.
func answerSudoPassword(t *testing.T, password string) {
	t.Helper()
	orig := collectAnswersFn
	t.Cleanup(func() { collectAnswersFn = orig })
	collectAnswersFn = func(flags *initFlags, cat *i18n.Catalog, plugins map[string]*plugin.Plugin) (initAnswers, error) {
		ans, err := orig(flags, cat, plugins)
		ans.SudoPassword = password
		return ans, err
	}
}

// TestRunInit_WritesTheSudoPassword pins that the answer ends up as a hash in
// HOME and nowhere in the project.
//
//nolint:paralleltest // t.Setenv + t.Chdir
func TestRunInit_WritesTheSudoPassword(t *testing.T) {
	path := setupSudoHome(t, false)
	answerSudoPassword(t, "s3cret-pw")
	out, err := runSudoInit(t)
	if err != nil {
		t.Fatal(err)
	}
	hash := strings.TrimSpace(readFileT(t, path))
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte("s3cret-pw")); err != nil {
		t.Errorf("%s does not hold the hash: %v", path, err)
	}
	if _, err := os.Lstat(".devcontainer"); !os.IsNotExist(err) {
		t.Errorf(".devcontainer: lstat err = %v, want none", err)
	}
	if strings.Contains(out+readFileT(t, "cocoon.toml"), "s3cret-pw") {
		t.Error("the password is in the output or in cocoon.toml")
	}
}

// TestRunInit_SudoPasswordNotAsked pins what init says when it asked for no
// password, and that it leaves the file as it is.
//
//nolint:paralleltest // t.Setenv + t.Chdir
func TestRunInit_SudoPasswordNotAsked(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		inContainer      bool
	}{
		{"no file", "", "does not hold a usable one yet", false},
		{"something else", "hunter2", "does not hold a usable one yet", false},
		{"a hash", sudoHash, "already set", false},
		{"in a container", "", "on the host before you start the container", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := setupSudoHome(t, tc.inContainer)
			if tc.body != "" {
				writeFileT(t, path, tc.body)
			}
			out, err := runSudoInit(t)
			if err != nil || !strings.Contains(out, tc.want) {
				t.Errorf("err = %v, output = %q, want %q", err, out, tc.want)
			}
			if tc.body == "" {
				if _, err := os.Lstat(path); !os.IsNotExist(err) {
					t.Errorf("%s: lstat err = %v, want none", path, err)
				}
			} else if got := readFileT(t, path); got != tc.body {
				t.Errorf("%s = %q, want it unchanged", path, got)
			}
		})
	}
}

// TestRunInit_BlockedSudoPasswordWritesNothing pins that init checks the
// password file before it writes cocoon.toml.
//
//nolint:paralleltest // t.Setenv + t.Chdir
func TestRunInit_BlockedSudoPasswordWritesNothing(t *testing.T) {
	path := setupSudoHome(t, false)
	answerSudoPassword(t, "s3cret-pw")
	writeFileT(t, filepath.Join(path, "sub"), "x")
	if _, err := runSudoInit(t); !errors.Is(err, clihelpers.ErrFailure) || !strings.HasPrefix(err.Error(), path+" is a directory") {
		t.Errorf("err = %v, want one naming %s", err, path)
	}
	if _, err := os.Lstat("cocoon.toml"); !os.IsNotExist(err) {
		t.Errorf("cocoon.toml: lstat err = %v, want none", err)
	}
}
