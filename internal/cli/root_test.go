// In-package test so that the unexported shouldSkipUpdateCheck helper
// can be exercised without exporting it.
package cli //nolint:testpackage // unexported skip-policy helper

import (
	"bytes"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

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
	walkCommands(root, func(c *cobra.Command) {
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
	})
	for _, want := range []string{"cocoon lock", "cocoon plugin pin", "cocoon completion bash", "cocoon help", "cocoon gen help", "cocoon completion help"} {
		if !seen[want] {
			t.Errorf("walk did not reach %s", want)
		}
	}
}

// TestEveryLeafTakesHelpWord walks every leaf, cobra's completion shells
// included, so a leaf the hidden help alias misses fails here. A leaf is
// picked by HasAvailableSubCommands: the alias is a hidden subcommand.
func TestEveryLeafTakesHelpWord(t *testing.T) {
	t.Parallel()
	var leaves []string
	walkCommands(newRootCommand("dev", io.Discard, io.Discard), func(c *cobra.Command) {
		if !c.Hidden && c.Name() != "help" && !c.HasAvailableSubCommands() {
			leaves = append(leaves, c.CommandPath())
		}
	})
	for _, want := range []string{"cocoon lock", "cocoon completion bash", "cocoon completion zsh", "cocoon completion fish", "cocoon completion powershell"} {
		if !slices.Contains(leaves, want) {
			t.Errorf("walk did not reach %s", want)
		}
	}
	run := func(args []string) string {
		var out bytes.Buffer
		root := newRootCommand("dev", &out, io.Discard)
		root.SetArgs(args)
		if err := execute(root); err != nil {
			t.Errorf("%q: err = %v, want nil", args, err)
		}
		return out.String()
	}
	for _, path := range leaves {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			words := strings.Fields(path)[1:]
			got := run(append(slices.Clone(words), "help"))
			want := run(append(slices.Clone(words), "--help"))
			if want == "" || got != want {
				t.Errorf("%s help printed %q, want the --help output %q", path, got, want)
			}
		})
	}
}

// TestEveryCommandRejectsExtraWordWithHelp gives every command that takes no
// words one, next to --help, so a command whose --help still hides it (a help
// function set below the root, or a run that skips execute) fails here.
func TestEveryCommandRejectsExtraWordWithHelp(t *testing.T) {
	t.Parallel()
	var paths []string
	walkCommands(newRootCommand("dev", io.Discard, io.Discard), func(c *cobra.Command) {
		if c.Args != nil && c.Args(c, nil) == nil && c.Args(c, []string{"cocoon-no-such-word"}) != nil {
			paths = append(paths, c.CommandPath())
		}
	})
	for _, want := range []string{"cocoon", "cocoon completion bash", "cocoon help", "cocoon lock help"} {
		if !slices.Contains(paths, want) {
			t.Errorf("walk did not reach %s", want)
		}
	}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			root := newRootCommand("dev", &out, io.Discard)
			root.SetArgs(append(strings.Fields(path)[1:], "cocoon-no-such-word", "--help"))
			if err := execute(root); !errors.Is(err, clihelpers.ErrUsage) {
				t.Errorf("err = %v, want ErrUsage", err)
			}
			if out.Len() != 0 {
				t.Errorf("printed %q, want nothing", out.String())
			}
		})
	}
}

// walkCommands calls fn on c and then on every command under it.
func walkCommands(c *cobra.Command, fn func(*cobra.Command)) {
	fn(c)
	for _, child := range c.Commands() {
		walkCommands(child, fn)
	}
}

// TestEveryHelpTextIsLocalized walks the whole tree, cobra's completion and
// help commands and the hidden help aliases included, in en and ja, so a
// Short, Long or flag usage that cobra adds (or a key missing from the ja
// table) and that stays the same in both languages fails here.
//
//nolint:paralleltest // t.Setenv pins the language newRootCommand detects.
func TestEveryHelpTextIsLocalized(t *testing.T) {
	texts := func(lang string) map[string]string {
		for _, k := range []string{"WORKSPACE_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
			t.Setenv(k, "")
		}
		t.Setenv("WORKSPACE_LANG", lang)
		out := map[string]string{}
		walkCommands(newRootCommand("dev", io.Discard, io.Discard), func(c *cobra.Command) {
			path := c.CommandPath()
			out[path+" Short"] = c.Short
			out[path+" Long"] = c.Long
			c.Flags().VisitAll(func(f *pflag.Flag) {
				out[path+" --"+f.Name] = f.Usage
			})
		})
		return out
	}
	en, ja := texts("en"), texts("ja")
	for _, want := range []string{"cocoon completion zsh Long", "cocoon completion fish --no-descriptions", "cocoon help Short", "cocoon --version", "cocoon lock help --help"} {
		if _, ok := en[want]; !ok {
			t.Errorf("walk did not reach %s", want)
		}
	}
	for key, msgEN := range en {
		msgJA, ok := ja[key]
		switch {
		case !ok:
			t.Errorf("%s exists in en but not in ja", key)
		case msgEN != "" && msgEN == msgJA:
			t.Errorf("%s is the same in en and ja: %q", key, msgEN)
		}
	}
}

// TestEveryFlagErrorIsLocalized feeds every command a flag error of each kind
// pflag returns, and one for each of its flags, so a command or a flag type
// whose parse error would print pflag's English in both languages fails here.
// Each run builds its own tree: parsing marks flags as changed.
func TestEveryFlagErrorIsLocalized(t *testing.T) {
	t.Parallel()
	type flagCase struct {
		args []string
		flag string // the flag as the message must name it
	}
	var cases []flagCase
	kinds := map[string]int{}
	seen := map[string]bool{}
	walkCommands(newRootCommand("dev", io.Discard, io.Discard), func(c *cobra.Command) {
		seen[c.CommandPath()] = true
		c.InitDefaultHelpFlag()
		if c.Flags().ShorthandLookup("Z") != nil {
			t.Fatalf("%s defines -Z, which this test uses as an unknown flag", c.CommandPath())
		}
		words := strings.Fields(c.CommandPath())[1:]
		add := func(kind, flag string, args ...string) {
			kinds[kind]++
			cases = append(cases, flagCase{args: append(slices.Clone(words), args...), flag: flag})
		}
		add("unknown", "--cocoon-no-such-flag", "--cocoon-no-such-flag")
		add("unknown short", "-Z", "-Z")
		add("unknown in group", "-Zq", "-Zq")
		add("bad syntax", "---x", "---x")
		c.Flags().VisitAll(func(f *pflag.Flag) {
			switch f.Value.Type() {
			case "bool":
				add("bool value", "--"+f.Name, "--"+f.Name+"=maybe")
			case "string", "stringArray":
				add("needs value", "--"+f.Name, "--"+f.Name)
			default:
				t.Errorf("%s --%s is a %s flag: give clihelpers.FlagError a message for its bad values",
					c.CommandPath(), f.Name, f.Value.Type())
			}
		})
	})
	for _, kind := range []string{"unknown", "unknown short", "unknown in group", "bad syntax", "bool value", "needs value"} {
		if kinds[kind] == 0 {
			t.Errorf("no %s case was tried", kind)
		}
	}
	for _, want := range []string{"cocoon", "cocoon lock", "cocoon completion bash", "cocoon help", "cocoon lock help"} {
		if !seen[want] {
			t.Errorf("walk did not reach %s", want)
		}
	}
	en, ja := i18n.New(i18n.LangEN), i18n.New(i18n.LangJA)
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			t.Parallel()
			root := newRootCommand("dev", io.Discard, io.Discard)
			root.SetArgs(tc.args)
			_, err := root.ExecuteC()
			if !errors.Is(err, clihelpers.ErrUsage) {
				t.Fatalf("err = %v, want ErrUsage", err)
			}
			var loc i18n.Localizer
			if !errors.As(err, &loc) {
				t.Fatalf("err = %v, want an i18n.Localizer", err)
			}
			msgEN, msgJA := loc.Localize(en), loc.Localize(ja)
			if msgEN == msgJA {
				t.Errorf("%q is the same in en and ja", msgEN)
			}
			for _, msg := range []string{msgEN, msgJA} {
				if !strings.Contains(msg, tc.flag) || strings.Contains(msg, "-"+tc.flag) {
					t.Errorf("%q does not name the flag as %s", msg, tc.flag)
				}
			}
		})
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
func TestShouldSkipUpdateCheck_VersionFlag(t *testing.T) {
	t.Setenv("COCOON_NO_UPDATE_CHECK", "")
	cmd := newRootCommand("9.9.9", io.Discard, io.Discard)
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
	cmd := newRootCommand("9.9.9", io.Discard, io.Discard)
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

// TestPluginScaffoldHasNoDefaultFlag pins that --default is gone with
// [metadata].default: it is an unknown flag, a usage error.
func TestPluginScaffoldHasNoDefaultFlag(t *testing.T) {
	t.Parallel()
	root := newRootCommand("dev", io.Discard, io.Discard)
	root.SetArgs([]string{
		"plugin", "scaffold", "demo", "--plugins-dir", t.TempDir(), "--non-interactive",
		"--name", "x", "--description", "x", "--url", "https://x.example.com", "--default",
	})
	err := root.Execute()
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("err = %v, want ErrUsage", err)
	}
	if !strings.Contains(err.Error(), "--default") {
		t.Errorf("err does not name --default: %v", err)
	}
}

// TestInitHasNoNegatedToggleFlags pins that the --no-x forms are gone:
// --devcontainer=false and the like say "off", and --no-x is an unknown flag.
func TestInitHasNoNegatedToggleFlags(t *testing.T) {
	t.Parallel()
	for _, flag := range []string{"--no-devcontainer", "--no-certificates", "--no-image-path-fix"} {
		t.Run(flag, func(t *testing.T) {
			t.Parallel()
			root := newRootCommand("dev", io.Discard, io.Discard)
			root.SetArgs([]string{"init", "--yes", flag})
			err := root.Execute()
			if !errors.Is(err, clihelpers.ErrUsage) {
				t.Fatalf("err = %v, want ErrUsage", err)
			}
			if !strings.Contains(err.Error(), flag) {
				t.Errorf("err does not name %s: %v", flag, err)
			}
		})
	}
}
