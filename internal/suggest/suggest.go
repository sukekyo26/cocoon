// Package suggest finds the names a mistyped one may stand for.
package suggest

import (
	"slices"
	"strconv"
	"strings"

	"github.com/sukekyo26/cocoon/internal/i18n"
)

// Hint is the names an error offers in place of the one written. It renders as
// " (did you mean …?)", to follow the text it belongs to, and as "" when empty.
type Hint []string

// Localize implements i18n.Localizer.
func (h Hint) Localize(cat *i18n.Catalog) string {
	if len(h) == 0 {
		return ""
	}
	quoted := make([]string, len(h))
	for i, name := range h {
		quoted[i] = strconv.Quote(name)
	}
	return cat.Msg("err_hint_did_you_mean", strings.Join(quoted, ", "))
}

// Near returns the names closest to written, sorted, when they are at most a
// third of its length (rounded down) edits away. An edit adds, drops or changes
// one letter, or swaps two next to each other.
func Near(written string, names []string) Hint {
	word := []rune(written)
	best := len(word) / 3
	var near Hint
	for _, name := range names {
		d := distance(word, []rune(name))
		if d == 0 || d > best {
			continue
		}
		if d < best {
			best, near = d, nil
		}
		near = append(near, name)
	}
	slices.Sort(near)
	return near
}

// distance is the optimal string alignment distance of a and b.
func distance(a, b []rune) int {
	d := make([][]int, len(a)+1)
	for i := range d {
		d[i] = make([]int, len(b)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(a); i++ {
		for j := 1; j <= len(b); j++ {
			change := d[i-1][j-1]
			if a[i-1] != b[j-1] {
				change++
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, change)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(a)][len(b)]
}
