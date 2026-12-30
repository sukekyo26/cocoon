package config

import (
	"sort"
	"strings"

	"github.com/sukekyo26/cocoon/internal/i18n"
)

// FieldError represents a single field-level validation failure: a dotted
// location path (e.g. "container.username") and a localizable i18n Code
// (+ Args), set via Accumulator.AddCode or, for TOML decode errors, by
// StrictUnmarshal. The empty Loc is rendered as "(root)".
type FieldError struct {
	Loc  []string
	Code string // i18n catalog key
	Args []any  // render-time args for Code
}

// Localize renders the field message in cat's language. Pass i18n.English()
// for the English form.
func (e FieldError) Localize(cat *i18n.Catalog) string {
	return cat.Msg(e.Code, e.Args...)
}

func (e FieldError) LocString() string {
	parts := make([]string, 0, len(e.Loc))
	for _, p := range e.Loc {
		if p != "" && p != "__root__" {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return "(root)"
	}
	return strings.Join(parts, ".")
}

// ValidationError aggregates one or more FieldError values for a single TOML
// file. The path is preserved so CLI subcommands can format errors as
// "ERROR: <path>: <loc>: <msg>".
type ValidationError struct {
	Path   string
	Errors []FieldError
}

// Error renders every failure in English. Localize renders the same text in a
// chosen language.
func (e *ValidationError) Error() string {
	return e.Localize(i18n.English())
}

// Localize renders the failures in cat's language: one on the line of the path,
// more than one each on a line of its own under their count. It satisfies
// i18n.Localizer so the CLI boundary localizes the config file validation errors.
func (e *ValidationError) Localize(cat *i18n.Catalog) string {
	if len(e.Errors) == 0 {
		return cat.Msg("err_validation_failed", e.Path)
	}
	lines := make([]string, len(e.Errors))
	for i, fe := range e.Errors {
		lines[i] = fe.LocString() + ": " + fe.Localize(cat)
	}
	if len(lines) == 1 {
		return e.Path + ": " + lines[0]
	}
	return e.Path + ": " + cat.Msg("err_validation_count", len(lines)) + "\n  " + strings.Join(lines, "\n  ")
}

// Sort returns a copy of e with errors sorted lexicographically by location
// for deterministic output.
func (e *ValidationError) Sort() *ValidationError {
	out := make([]FieldError, len(e.Errors))
	copy(out, e.Errors)
	sort.SliceStable(out, func(i, j int) bool {
		return strings.Join(out[i].Loc, ".") < strings.Join(out[j].Loc, ".")
	})
	return &ValidationError{Path: e.Path, Errors: out}
}
