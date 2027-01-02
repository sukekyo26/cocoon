package clihelpers

import (
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/mattn/go-isatty"
)

// stdinIsTerminal and openTTY are what the prompt library looks at; tests
// replace them.
var (
	stdinIsTerminal = func() bool { return isatty.IsTerminal(os.Stdin.Fd()) }
	openTTY         = tea.OpenTTY
)

// StdinIsTerminal reports whether stdin is a terminal.
func StdinIsTerminal() bool { return stdinIsTerminal() }

// EnsurePromptable returns a usage error with the message key when a prompt
// would have no terminal to read the answer from, and nil when it has one.
// It checks what huh and bubbletea read: with TERM=dumb exactly, huh's
// accessible mode reads os.Stdin, so stdin must be a terminal; otherwise
// bubbletea reads stdin when it is a terminal and opens the controlling
// terminal (tea.OpenTTY) when it is not.
func EnsurePromptable(key string) error {
	if stdinIsTerminal() {
		return nil
	}
	if os.Getenv("TERM") != "dumb" {
		if in, out, err := openTTY(); err == nil {
			_ = in.Close() //nolint:errcheck // opened only to see whether it opens
			if out != in {
				_ = out.Close() //nolint:errcheck // opened only to see whether it opens
			}
			return nil
		}
	}
	return UsageErr(key)
}
