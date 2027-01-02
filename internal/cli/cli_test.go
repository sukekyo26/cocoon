package cli_test

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli"
	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/i18n"
)

func TestExecuteVersion(t *testing.T) {
	t.Parallel()

	cases := []string{"version", "--version", "-v"}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			app := cli.New("1.2.3", &stdout, &stderr)
			if err := app.Execute([]string{name}); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := strings.TrimSpace(stdout.String()); got != "1.2.3" {
				t.Fatalf("stdout = %q, want %q", got, "1.2.3")
			}
			if stderr.Len() != 0 {
				t.Fatalf("stderr = %q, want empty", stderr.String())
			}
		})
	}
}

func TestExecuteUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"help"}, {"--help"}, {"-h"}} {
		t.Run(strings.Join(append([]string{"args"}, args...), "_"), func(t *testing.T) {
			// Pin English so the banner check is stable on hosts where
			// LANG / LC_ALL select a non-English catalog.
			for _, k := range []string{"COCOON_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
				t.Setenv(k, "")
			}
			t.Setenv("COCOON_LANG", "en")
			var stdout, stderr bytes.Buffer
			app := cli.New("dev", &stdout, &stderr)
			if err := app.Execute(args); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !strings.Contains(stdout.String(), "cocoon — project-aware container workspace generator") {
				t.Fatalf("usage banner missing in stdout: %q", stdout.String())
			}
		})
	}
}

func TestExecuteUnknownCommand(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer
	app := cli.New("dev", &stdout, &stderr)
	err := app.Execute([]string{"bogus"})
	if err == nil {
		t.Fatal("expected error for unknown command, got nil")
	}
	if !strings.Contains(err.Error(), "unknown subcommand \"bogus\" for `cocoon`") {
		t.Fatalf("unexpected error text: %v", err)
	}
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("err = %v, want ErrUsage", err)
	}
}

// TestExecuteSubcommandDispatch routes `help` into every subcommand so the
// switch arms in (*App).Execute are all exercised. Subcommand-specific
// behaviour is owned by their own _test.go files; here we only verify that
// the dispatch wiring reaches each one.
func TestExecuteSubcommandDispatch(t *testing.T) {
	t.Parallel()
	subs := []string{
		// Generator commands.
		"init", "gen", "self-update", "sudo-password",
		// Noun groups
		"plugin",
	}
	for _, sub := range subs {
		t.Run(sub, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			app := cli.New("dev", &stdout, &stderr)
			// `help` is accepted by every subcommand and returns nil.
			err := app.Execute([]string{sub, "help"})
			if err != nil {
				// Some subcommands (e.g. verify-image) require positional
				// args even for help-like behaviour; they may return a
				// usage error. We still consider the dispatch covered.
				if !strings.Contains(err.Error(), "usage") &&
					!strings.Contains(err.Error(), "Usage") {
					t.Errorf("unexpected error from `%s help`: %v", sub, err)
				}
			}
		})
	}
}

// TestHelpFlagChecksArgsFirst: a word --help or --version would hide is the
// usage error the same words give without the flag; too few words still get
// the help.
func TestHelpFlagChecksArgsFirst(t *testing.T) {
	t.Parallel()
	en, ja := i18n.New(i18n.LangEN), i18n.New(i18n.LangJA)
	run := func(args []string) (string, error) {
		var stdout bytes.Buffer
		err := cli.New("dev", &stdout, io.Discard).Execute(args)
		return stdout.String(), err
	}
	rejected := [][]string{
		{"gne", "--help"},
		{"gne", "-h"},
		{"--help", "gne"},
		{"gen", "x", "--help"},
		{"gen", "--help", "x"},
		{"plugin", "nope", "--help"},
		{"completion", "nope", "--help"},
		{"completion", "bash", "x", "--help"},
		{"help", "gne", "--help"},
		{"plugin", "show", "a", "b", "--help"},
		{"--version", "nope"},
		{"-v", "nope"},
	}
	for _, args := range rejected {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			out, err := run(args)
			if !errors.Is(err, clihelpers.ErrUsage) {
				t.Fatalf("err = %v, want ErrUsage", err)
			}
			if out != "" {
				t.Errorf("printed %q, want nothing", out)
			}
			bare := slices.DeleteFunc(slices.Clone(args), func(a string) bool {
				return a == "--help" || a == "-h" || a == "--version" || a == "-v"
			})
			_, want := run(bare)
			var got, wantLoc i18n.Localizer
			if !errors.As(err, &got) || !errors.As(want, &wantLoc) {
				t.Fatalf("err = %v, without the flag %v: want i18n.Localizers", err, want)
			}
			for _, cat := range []*i18n.Catalog{en, ja} {
				if g, w := got.Localize(cat), wantLoc.Localize(cat); g != w {
					t.Errorf("error %q, want %q as %q gives", g, w, bare)
				}
			}
		})
	}
	accepted := [][]string{
		{"--help"},
		{"--version"},
		{"plugin", "show", "--help"},
		{"plugin", "show", "a", "--help"},
		{"plugin", "pin", "go", "--help"},
		{"plugin", "scaffold", "a", "b", "--help"},
	}
	for _, args := range accepted {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			out, err := run(args)
			if err != nil || out == "" {
				t.Errorf("printed %q with err = %v, want the help or version and nil", out, err)
			}
		})
	}
}
