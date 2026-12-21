//nolint:testpackage // replaces the unexported terminal checks of EnsurePromptable.
package clihelpers

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// TestEnsurePromptable pins what a prompt needs, as huh and bubbletea read it:
// a terminal on stdin, or else (outside TERM=dumb, which reads stdin only) a
// controlling terminal to open, which it closes again.
func TestEnsurePromptable(t *testing.T) {
	cases := []struct {
		name     string
		term     string
		stdinTTY bool
		ttyOpens bool
		wantErr  bool
	}{
		{name: "stdin terminal", term: "xterm", stdinTTY: true},
		{name: "controlling terminal", term: "xterm", ttyOpens: true},
		{name: "no terminal", term: "xterm", wantErr: true},
		{name: "dumb with stdin terminal", term: "dumb", stdinTTY: true},
		{name: "dumb reads stdin only", term: "dumb", ttyOpens: true, wantErr: true},
		{name: "empty TERM opens terminal", term: "", ttyOpens: true},
		{name: "dumb prefix is not dumb", term: "dumb-ish", ttyOpens: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TERM", tc.term)
			t.Setenv("COCOON_LANG", "en")
			origStdin, origOpen := stdinIsTerminal, openTTY
			t.Cleanup(func() { stdinIsTerminal, openTTY = origStdin, origOpen })
			stdinIsTerminal = func() bool { return tc.stdinTTY }
			var opened *os.File
			openTTY = func() (*os.File, *os.File, error) {
				if !tc.ttyOpens {
					return nil, nil, errors.New("open /dev/tty: no such device or address")
				}
				r, w, err := os.Pipe()
				if err != nil {
					t.Fatalf("os.Pipe: %v", err)
				}
				t.Cleanup(func() { _ = w.Close() })
				opened = r
				return r, r, nil
			}

			err := EnsurePromptable("err_init_no_tty")
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("EnsurePromptable = %v, want nil", err)
				}
				if opened != nil {
					if _, statErr := opened.Stat(); statErr == nil {
						t.Error("the opened terminal should be closed again")
					}
				}
				return
			}
			if !errors.Is(err, ErrUsage) {
				t.Fatalf("EnsurePromptable = %v, want ErrUsage", err)
			}
			if !strings.Contains(err.Error(), "no terminal to read the answers from") {
				t.Errorf("error should say there is no terminal: %v", err)
			}
		})
	}
}
