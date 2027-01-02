package config

import (
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/suggest"
)

// tomlWindow is one go-toml-style context window around a key: the source
// lines with the key underlined, and a mark after the underline rendered in
// the reader's language.
type tomlWindow struct {
	head string // the lines up to the underline, and the underline and a space
	tail string // "\n" and the lines after the underline, or ""
	code string // catalog key of the mark; "" renders head and tail as written
	args []any
}

func (w tomlWindow) render(cat *i18n.Catalog) string {
	if w.code == "" {
		return w.head + w.tail
	}
	return w.head + cat.Msg(w.code, w.args...) + w.tail
}

// tomlWindows is the body of an "unknown fields" error, an i18n.Localizer
// separating the windows as go-toml's StrictMissingError.String() does.
type tomlWindows []tomlWindow

func (ws tomlWindows) Localize(cat *i18n.Catalog) string {
	parts := make([]string, len(ws))
	for i, w := range ws {
		parts[i] = w.render(cat)
	}
	return strings.Join(parts, "\n---\n")
}

// strictMarks maps the marks go-toml's strict mode writes after the underline
// to their catalog keys.
var strictMarks = map[string]string{
	"missing table": "err_toml_mark_missing_table",
	"unknown field": "err_toml_mark_unknown_field",
}

// strictWindows gives each mark the names w found near the key at its place.
func strictWindows(strict *toml.StrictMissingError, w *nameWalker) tomlWindows {
	ws := make(tomlWindows, len(strict.Errors))
	for i := range strict.Errors {
		e := &strict.Errors[i]
		ws[i] = splitDecodeWindow(e.String(), strings.TrimPrefix(e.Error(), "toml: "), w.hintAt(e.Position()))
	}
	return ws
}

// splitDecodeWindow cuts go-toml's window text human at the mark after its
// underline, the one line with no line number before its "|". A text without
// that line, or whose mark strictMarks does not know, is kept whole (English).
func splitDecodeWindow(human, mark string, hint suggest.Hint) tomlWindow {
	whole := tomlWindow{head: human, tail: "", code: "", args: nil}
	code, ok := strictMarks[mark]
	if !ok {
		return whole
	}
	for start := 0; start < len(human); {
		line, _, _ := strings.Cut(human[start:], "\n")
		end := start + len(line)
		if strings.HasPrefix(strings.TrimLeft(line, " "), "|") {
			if !strings.HasSuffix(line, " "+mark) {
				return whole
			}
			return tomlWindow{head: human[:end-len(mark)], tail: human[end:], code: code, args: []any{hint}}
		}
		start = end + 1
	}
	return whole
}
