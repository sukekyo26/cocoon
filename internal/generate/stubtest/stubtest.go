// Package stubtest holds what the tests that stub commands on PATH share.
package stubtest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sukekyo26/cocoon/internal/generate/shellx"
)

// Write writes executable stubs into dir, keyed by command name. A parallel
// test cannot call it: a child that another test forks meanwhile holds the
// write fd until its exec, and running the stub then fails with "text file
// busy".
func Write(t *testing.T, dir string, stubs map[string]string) {
	t.Helper()
	t.Setenv("PATH", os.Getenv("PATH")) // panics in a parallel test
	for name, body := range stubs {
		err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o700) //nolint:gosec // test stub must be executable
		if err != nil {
			t.Fatal(err)
		}
	}
}

// Exec returns the sh code with which a stub hands over to the real command
// at path; the caller appends the arguments. It restores the test process's
// PATH first: path may be a wrapper that runs the next command of its name on
// PATH, and with the stub's PATH that is the stub again, without end.
func Exec(path string) string {
	return "PATH=" + shellx.ShellQuote(os.Getenv("PATH")) + " exec " + shellx.ShellQuote(path)
}
