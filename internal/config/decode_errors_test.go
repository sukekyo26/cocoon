package config_test

import (
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/i18n"
)

// jaToEnglish maps the Japanese decode texts back to English, so a Japanese
// rendering that differs from the English one only in these texts is shown to
// keep the line windows as they were.
var jaToEnglish = strings.NewReplacer(
	"使えないキーまたはテーブルがあります:\n", "unknown fields:\n",
	"（もしかして ", " (did you mean ", "）", "?)",
	"このテーブルは使えません", "missing table",
	"このキーは使えません。名前は大文字と小文字を区別します: \"container\" と書いてください",
	"unknown field; names are case-sensitive: write \"container\"",
	"このキーは使えません", "unknown field",
)

// goTomlUnknownFields is the English text go-toml itself gives for doc.
func goTomlUnknownFields(t *testing.T, doc string) string {
	t.Helper()
	var ws config.Workspace
	dec := toml.NewDecoder(strings.NewReader(doc))
	dec.DisallowUnknownFields()
	var strict *toml.StrictMissingError
	require.ErrorAs(t, dec.Decode(&ws), &strict)
	return "p.toml: (root): unknown fields:\n" + strict.String()
}

// TestStrictUnmarshal_LocalizesUnknownFields pins that the windows of unknown
// keys and tables read in English exactly as go-toml writes them but for the
// names offered, and in Japanese with only the head and the marks translated.
func TestStrictUnmarshal_LocalizesUnknownFields(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, doc, jaMark string
	}{
		{name: "missing-table", doc: "[container]\nimage = \"u\"\n\n[containr]\nx = 1\n", jaMark: "~~~~~~~~ このテーブルは使えません"},
		{name: "unknown-key", doc: "[container]\nimage = \"u\"\nimagee = \"x\"\n", jaMark: "~~~~~~ このキーは使えません"},
		{name: "first-line", doc: "bogus = 1\n[container]\nimage = \"u\"\n", jaMark: "~~~~~ このキーは使えません"},
		{name: "last-line-no-newline", doc: "[container]\nimage = \"u\"\nbogus = 1", jaMark: "~~~~~ このキーは使えません"},
		{name: "tab", doc: "[container]\n\tbogus = 1\n", jaMark: "~~~~~ このキーは使えません"},
		{name: "crlf", doc: "[container]\r\nimage = \"u\"\r\nbogus = 1\r\n", jaMark: "~~~~~ このキーは使えません"},
		{name: "two-digit-lines", doc: "[container]\n" + strings.Repeat("# c\n", 9) + "bogus = 1\n", jaMark: "~~~~~ このキーは使えません"},
		{name: "dotted-key", doc: "a.b.c = 1\n", jaMark: "~~~~~ このキーは使えません"},
		{name: "array-table", doc: "[[nope]]\nz = 1\n", jaMark: "~~~~ このテーブルは使えません"},
		{name: "inline-table", doc: "container = { image = \"u\", bogus = 1 }\n", jaMark: "~~~~~ このキーは使えません"},
		{name: "two-windows", doc: "bogus = 1\n[containr]\n", jaMark: "\n---\n"},
		{name: "old-top-level-shell", doc: "[shell]\naliases = { ll = \"ls -l\" }\n", jaMark: "このテーブルは使えません"},
		{name: "old-plugins-versions", doc: "[plugins.versions]\ngo = \"1.23.4\"\n", jaMark: "このテーブルは使えません"},
		{name: "old-container-os", doc: "[container]\nos = \"debian\"\nos_version = \"12\"\n", jaMark: "~~ このキーは使えません"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var ws config.Workspace
			err := config.StrictUnmarshal("p.toml", []byte(tc.doc), &ws)
			var verr *config.ValidationError
			require.ErrorAs(t, err, &verr)
			require.Equal(t, goTomlUnknownFields(t, tc.doc), rxHint.ReplaceAllString(verr.Error(), ""))
			ja := verr.Localize(i18n.New(i18n.LangJA))
			require.Contains(t, ja, "使えないキーまたはテーブルがあります:\n")
			require.Contains(t, ja, tc.jaMark)
			require.Equal(t, verr.Error(), jaToEnglish.Replace(ja))
		})
	}
}

// TestStrictUnmarshal_LocalizesNameCase pins the same for a table spelled in
// another case, which cocoon reports before go-toml decodes.
func TestStrictUnmarshal_LocalizesNameCase(t *testing.T) {
	t.Parallel()
	var ws config.Workspace
	err := config.StrictUnmarshal("p.toml", []byte("[CONTAINER]\nimage = \"u\"\n"), &ws)
	var verr *config.ValidationError
	require.ErrorAs(t, err, &verr)
	want := "p.toml: (root): unknown fields:\n1| [CONTAINER]\n" +
		" |  ~~~~~~~~~ unknown field; names are case-sensitive: write \"container\"\n" +
		"2| image = \"u\""
	require.Equal(t, want, verr.Error())
	ja := verr.Localize(i18n.New(i18n.LangJA))
	require.Contains(t, ja, "~~~~~~~~~ このキーは使えません。名前は大文字と小文字を区別します: \"container\" と書いてください\n2| ")
	require.Equal(t, want, jaToEnglish.Replace(ja))
}

// TestStrictUnmarshal_LocalizesSyntax pins the syntax / type errors: English
// as before, Japanese translated.
func TestStrictUnmarshal_LocalizesSyntax(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, doc, en, ja string
	}{
		{
			name: "syntax",
			doc:  "[container]\nimage = \"u\n",
			en:   "p.toml: (root): toml decode error at 2:11: toml: basic strings cannot have new lines",
			ja:   "p.toml: (root): TOML として読めません (2 行 11 列): toml: basic strings cannot have new lines",
		},
		{
			name: "type",
			doc:  "[container]\nimage = 3\n",
			en:   "p.toml: (root): toml decode error at 2:9: toml: cannot decode TOML integer into struct field config.ContainerSpec.Image of type string",
			ja:   "p.toml: (root): TOML として読めません (2 行 9 列): toml: cannot decode TOML integer",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var ws config.Workspace
			err := config.StrictUnmarshal("p.toml", []byte(tc.doc), &ws)
			var verr *config.ValidationError
			require.ErrorAs(t, err, &verr)
			require.True(t, strings.HasPrefix(verr.Error(), tc.en), "en = %q", verr.Error())
			require.True(t, strings.HasPrefix(verr.Localize(i18n.New(i18n.LangJA)), tc.ja),
				"ja = %q", verr.Localize(i18n.New(i18n.LangJA)))
		})
	}
}
