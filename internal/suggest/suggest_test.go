package suggest_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/suggest"
)

func TestNear(t *testing.T) {
	t.Parallel()
	ids := []string{"zig", "node", "go", "terraform", "docker-cli", "docker-buildx", "claude-code", "uv", "kubectl", "golangci-lint"}
	cases := []struct {
		name, written string
		want          suggest.Hint
	}{
		{name: "swapped", written: "terrafrom", want: suggest.Hint{"terraform"}},
		{name: "swapped in four letters", written: "ndoe", want: suggest.Hint{"node"}},
		{name: "dropped", written: "dockercli", want: suggest.Hint{"docker-cli"}},
		{name: "added", written: "gpo", want: suggest.Hint{"go"}},
		{name: "changed", written: "kubectx", want: suggest.Hint{"kubectl"}},
		{name: "two edits in six letters", written: "nodejs", want: suggest.Hint{"node"}},
		{name: "two edits in five letters", written: "nodjs", want: nil},
		{name: "three edits in seven letters", written: "terrfoo", want: nil},
		{name: "two letters", written: "gh", want: nil},
		{name: "one letter", written: "g", want: nil},
		{name: "empty", written: "", want: nil},
		{name: "prefix far away", written: "docker", want: nil},
		{name: "golnag is far from go", written: "golnag", want: nil},
		{name: "letters, not bytes", written: "あい", want: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, suggest.Near(tc.written, ids))
		})
	}
}

// TestNear_ClosestOnly pins that names equally close all come, sorted, and that
// a closer one leaves the others out, whatever their order.
func TestNear_ClosestOnly(t *testing.T) {
	t.Parallel()
	require.Equal(t, suggest.Hint{"cat", "cut"}, suggest.Near("cot", []string{"dog", "cut", "cat"}))
	for _, names := range [][]string{{"volume", "volxxes"}, {"volxxes", "volume"}} {
		require.Equal(t, suggest.Hint{"volume"}, suggest.Near("volumes", names))
	}
	require.Nil(t, suggest.Near("volumes", nil))
}

func TestHint_Localize(t *testing.T) {
	t.Parallel()
	ja := i18n.New(i18n.LangJA)
	require.Empty(t, suggest.Hint(nil).Localize(ja))
	require.Equal(t, ` (did you mean "go"?)`, suggest.Hint{"go"}.Localize(i18n.English()))
	require.Equal(t, ` (did you mean "cat", "cut"?)`, suggest.Hint{"cat", "cut"}.Localize(i18n.English()))
	require.Equal(t, `（もしかして "cat", "cut"）`, suggest.Hint{"cat", "cut"}.Localize(ja))
}
