package clihelpers_test

import (
	"errors"
	"io"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/i18n"
)

// An error that is not one of pflag's parse errors stays a usage error and
// keeps its text.
func TestFlagErrorPassesThroughOtherErrors(t *testing.T) {
	t.Parallel()
	cause := errors.New("boom")
	err := clihelpers.FlagError(&cobra.Command{Use: "x"}, cause)
	if !errors.Is(err, clihelpers.ErrUsage) || !errors.Is(err, cause) {
		t.Fatalf("err = %v, want ErrUsage wrapping the cause", err)
	}
	if got := err.Error(); got != "boom" {
		t.Errorf("err = %q, want %q", got, "boom")
	}
}

// A bad value of a flag that is not a bool gets the general message, with the
// flag's own error after it in English.
func TestFlagErrorNamesBadValueOfOtherTypes(t *testing.T) {
	t.Parallel()
	fs := pflag.NewFlagSet("x", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Int("n", 0, "")
	parseErr := fs.Parse([]string{"--n=v"})
	var invalid *pflag.InvalidValueError
	if !errors.As(parseErr, &invalid) {
		t.Fatalf("parse err = %v, want a *pflag.InvalidValueError", parseErr)
	}
	err := clihelpers.FlagError(&cobra.Command{Use: "x"}, parseErr)
	if !errors.Is(err, clihelpers.ErrUsage) || !errors.Is(err, invalid.Unwrap()) {
		t.Fatalf("err = %v, want ErrUsage wrapping the flag's own error", err)
	}
	var loc i18n.Localizer
	if !errors.As(err, &loc) {
		t.Fatalf("err = %v, want an i18n.Localizer", err)
	}
	cause := "must be an integer"
	for _, tc := range []struct {
		lang i18n.Lang
		want string
	}{
		{i18n.LangEN, "invalid value \"v\" for --n of `x`: " + cause},
		{i18n.LangJA, "`x` の --n に \"v\" は使えません: " + cause},
	} {
		if got := loc.Localize(i18n.New(tc.lang)); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.lang, got, tc.want)
		}
	}
}
