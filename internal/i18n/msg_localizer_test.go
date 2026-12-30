package i18n_test

import (
	"fmt"
	"testing"

	"github.com/sukekyo26/cocoon/internal/i18n"
)

// langError is an error that renders itself per language.
type langError struct{}

func (*langError) Error() string                   { return "english" }
func (*langError) Localize(c *i18n.Catalog) string { return "loc:" + string(c.Lang()) }

// TestMsgLocalizesLocalizerArgs pins that Msg renders an arg that is itself a
// Localizer in the catalog's language, leaves other args as they are, and does
// not dig a Localizer out of a wrapping error (its wrapper's text would be lost).
func TestMsgLocalizesLocalizerArgs(t *testing.T) {
	t.Parallel()
	ja := i18n.New(i18n.LangJA)
	cases := []struct {
		name string
		cat  *i18n.Catalog
		arg  any
		want string
	}{
		{name: "localizer-ja", cat: ja, arg: &langError{}, want: "使えないキーまたはテーブルがあります:\nloc:ja"},
		{name: "localizer-en", cat: i18n.English(), arg: &langError{}, want: "unknown fields:\nloc:en"},
		{name: "plain-string", cat: ja, arg: "x", want: "使えないキーまたはテーブルがあります:\nx"},
		{name: "wrapped", cat: ja, arg: fmt.Errorf("wrap: %w", &langError{}), want: "使えないキーまたはテーブルがあります:\nwrap: english"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.cat.Msg("err_toml_unknown_fields", tc.arg); got != tc.want {
				t.Errorf("Msg = %q, want %q", got, tc.want)
			}
		})
	}
}
