// Package stubtest holds what the tests that stub commands on PATH share.
package stubtest

import (
	"os"

	"github.com/sukekyo26/cocoon/internal/generate/shellx"
)

// Exec returns the sh code with which a stub hands over to the real command
// at path; the caller appends the arguments. It restores the test process's
// PATH first: path may be a wrapper that runs the next command of its name on
// PATH, and with the stub's PATH that is the stub again, without end.
func Exec(path string) string {
	return "PATH=" + shellx.ShellQuote(os.Getenv("PATH")) + " exec " + shellx.ShellQuote(path)
}
