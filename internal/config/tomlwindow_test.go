//nolint:testpackage // splitDecodeWindow is unexported; its fallback is reachable only with a text go-toml does not write.
package config

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/i18n"
)

// TestSplitDecodeWindowKeepsUnknownShapesWhole pins the fallback: a window
// whose underline cannot be found, or whose mark is not one go-toml's strict
// mode writes, is rendered as go-toml wrote it, in every language.
func TestSplitDecodeWindowKeepsUnknownShapesWhole(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, human, mark string
	}{
		{name: "no-underline", human: "1| bogus = 1\n2| x = 2", mark: "unknown field"},
		{name: "unknown-mark", human: "1| bogus = 1\n | ~~~~~ something else", mark: "something else"},
		{name: "mark-not-on-underline", human: "1| bogus = 1\n | ~~~~~ missing table", mark: "unknown field"},
		{name: "empty", human: "", mark: "unknown field"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := splitDecodeWindow(tc.human, tc.mark, nil)
			require.Empty(t, w.code)
			require.Equal(t, tc.human, w.render(i18n.New(i18n.LangJA)))
			require.Equal(t, tc.human, w.render(i18n.English()))
		})
	}
}

// TestSplitDecodeWindowCutsAtTheUnderline pins that only the mark after the
// underline is translated, even when a source line ends with the same words.
func TestSplitDecodeWindowCutsAtTheUnderline(t *testing.T) {
	t.Parallel()
	human := "1| # unknown field\n2| bogus = 1\n | ~~~~~ unknown field\n3| x = 2"
	w := splitDecodeWindow(human, "unknown field", nil)
	require.Equal(t, "1| # unknown field\n2| bogus = 1\n | ~~~~~ ", w.head)
	require.Equal(t, "\n3| x = 2", w.tail)
	require.Equal(t, human, w.render(i18n.English()))
	require.Equal(t, "1| # unknown field\n2| bogus = 1\n | ~~~~~ このキーは使えません\n3| x = 2",
		w.render(i18n.New(i18n.LangJA)))
}
