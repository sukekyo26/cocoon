// In-package test so that the unexported shouldSkipUpdateCheck helper
// can be exercised without exporting it.
package cli //nolint:testpackage // unexported skip-policy helper

import (
	"bytes"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/i18n"
)

// TestEveryCommandChecksArgsWithLocalizedError walks the whole tree, cobra's
// completion and help commands and the hidden help aliases included, so a new
// command that keeps cobra.NoArgs / ExactArgs (English only), sets no Args at
// all, or has no Run (cobra then prints help without calling Args) fails here.
func TestEveryCommandChecksArgsWithLocalizedError(t *testing.T) {
	t.Parallel()
	root := newRootCommand("dev", io.Discard, io.Discard)
	en, ja := i18n.New(i18n.LangEN), i18n.New(i18n.LangJA)
	seen := map[string]bool{}
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		path := c.CommandPath()
		seen[path] = true
		if !c.Runnable() {
			t.Errorf("%s has no Run, so cobra prints its help and never checks its args", path)
		}
		switch {
		case c.Args != nil:
			for _, args := range [][]string{nil, {"x", "x", "x", "x", "x"}} {
				err := c.Args(c, args)
				if err == nil {
					continue
				}
				if !errors.Is(err, clihelpers.ErrUsage) {
					t.Errorf("%s with %d args: err = %v, want ErrUsage", path, len(args), err)
				}
				var loc i18n.Localizer
				if !errors.As(err, &loc) {
					t.Errorf("%s with %d args: err = %v, want an i18n.Localizer", path, len(args), err)
					continue
				}
				if msg := loc.Localize(en); msg == loc.Localize(ja) {
					t.Errorf("%s with %d args: %q is the same in en and ja; use clihelpers.NoArgs or ExactArgs",
						path, len(args), msg)
				}
			}
		case path != "cocoon plugin scaffold":
			t.Errorf("%s has no Args, so it accepts any argument; set clihelpers.NoArgs or ExactArgs", path)
		}
		for _, child := range c.Commands() {
			walk(child)
		}
	}
	walk(root)
	for _, want := range []string{"cocoon lock", "cocoon plugin pin", "cocoon completion bash", "cocoon help", "cocoon gen help", "cocoon completion help"} {
		if !seen[want] {
			t.Errorf("walk did not reach %s", want)
		}
	}
}

func TestShouldSkipUpdateCheck_EnvOptOut(t *testing.T) {
	t.Setenv("COCOON_NO_UPDATE_CHECK", "1")
	cmd := &cobra.Command{Use: "gen"}
	if !shouldSkipUpdateCheck(cmd, os.Stderr) {
		t.Error("expected skip when COCOON_NO_UPDATE_CHECK=1")
	}
}

func TestShouldSkipUpdateCheck_BuiltinSubcommands(t *testing.T) {
	t.Setenv("COCOON_NO_UPDATE_CHECK", "")
	for _, name := range []string{"version", "self-update", "help"} { //nolint:paralleltest // t.Setenv in parent
		t.Run(name, func(t *testing.T) {
			cmd := &cobra.Command{Use: name}
			if !shouldSkipUpdateCheck(cmd, os.Stderr) {
				t.Errorf("%s: expected skip", name)
			}
		})
	}
}

func TestShouldSkipUpdateCheck_NonTTYStderr(t *testing.T) {
	t.Setenv("COCOON_NO_UPDATE_CHECK", "")
	cmd := &cobra.Command{Use: "gen"}
	var buf bytes.Buffer
	if !shouldSkipUpdateCheck(cmd, &buf) {
		t.Error("expected skip for non-*os.File stderr")
	}
}

// `cocoon --version` parses on the root command (cmd.Name() == "cocoon")
// so the subcommand-name switch alone does not skip it. The flag-changed
// branch must catch it instead.
// `cocoon --version` parses on the root command (cmd.Name() == "cocoon")
// so the subcommand-name switch alone does not skip it. The flag-changed
// branch must catch it instead. InitDefaultVersionFlag mirrors what
// cobra runs internally when Execute encounters a command with Version
// set; ParseFlags alone would not register it.
func TestShouldSkipUpdateCheck_VersionFlag(t *testing.T) {
	t.Setenv("COCOON_NO_UPDATE_CHECK", "")
	cmd := &cobra.Command{Use: "cocoon", Version: "9.9.9"}
	cmd.InitDefaultVersionFlag()
	if err := cmd.ParseFlags([]string{"--version"}); err != nil {
		t.Fatalf("ParseFlags: %v", err)
	}
	if !shouldSkipUpdateCheck(cmd, os.Stderr) {
		t.Error("expected skip when --version is set on the root command")
	}
}

// Sanity check: a command with the version flag registered but not
// toggled (plain `cocoon` invocation) must not get caught by the
// flag-changed branch — otherwise the notifier never fires at all.
func TestShouldSkipUpdateCheck_RootNoVersionFlag(t *testing.T) {
	t.Setenv("COCOON_NO_UPDATE_CHECK", "")
	cmd := &cobra.Command{Use: "cocoon", Version: "9.9.9"}
	cmd.InitDefaultVersionFlag()
	if err := cmd.ParseFlags(nil); err != nil {
		t.Fatalf("ParseFlags: %v", err)
	}
	// stderr is *os.File here. Under a non-TTY (CI runs) the non-TTY
	// guard would short-circuit before reaching the flag-changed
	// branch, so only assert the flag branch when stderr is a TTY.
	if isatty.IsTerminal(os.Stderr.Fd()) && shouldSkipUpdateCheck(cmd, os.Stderr) {
		t.Error("expected no skip for plain `cocoon` without --version under a TTY")
	}
}
