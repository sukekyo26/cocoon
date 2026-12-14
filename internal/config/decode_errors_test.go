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
	"使えないキーまたはテーブルがあります: ", "unknown fields: ",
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
	return "p.toml: (root): unknown fields: " + strict.String()
}

// TestStrictUnmarshal_LocalizesUnknownFields pins that the windows of unknown
// keys and tables read in English exactly as go-toml writes them, and in
// Japanese with only the head and the marks translated.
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
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var ws config.Workspace
			err := config.StrictUnmarshal("p.toml", []byte(tc.doc), &ws)
			var verr *config.ValidationError
			require.ErrorAs(t, err, &verr)
			require.Equal(t, goTomlUnknownFields(t, tc.doc), verr.Error())
			ja := verr.Localize(i18n.New(i18n.LangJA))
			require.Contains(t, ja, "使えないキーまたはテーブルがあります: ")
			require.Contains(t, ja, tc.jaMark)
			require.Equal(t, verr.Error(), jaToEnglish.Replace(ja))
		})
	}
}

// TestStrictUnmarshal_LocalizesNameCase pins the same for a table spelled in
// another case, which CheckNameCase reports before go-toml decodes.
func TestStrictUnmarshal_LocalizesNameCase(t *testing.T) {
	t.Parallel()
	var ws config.Workspace
	err := config.StrictUnmarshal("p.toml", []byte("[CONTAINER]\nimage = \"u\"\n"), &ws)
	var verr *config.ValidationError
	require.ErrorAs(t, err, &verr)
	want := "p.toml: (root): unknown fields: 1| [CONTAINER]\n" +
		" |  ~~~~~~~~~ unknown field; names are case-sensitive: write \"container\"\n" +
		"2| image = \"u\""
	require.Equal(t, want, verr.Error())
	ja := verr.Localize(i18n.New(i18n.LangJA))
	require.Contains(t, ja, "~~~~~~~~~ このキーは使えません。名前は大文字と小文字を区別します: \"container\" と書いてください\n2| ")
	require.Equal(t, want, jaToEnglish.Replace(ja))
}

// TestStrictUnmarshal_LocalizesMigrationsAndSyntax pins the migration hints
// and the syntax / type errors: English as before, Japanese translated.
func TestStrictUnmarshal_LocalizesMigrationsAndSyntax(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, doc, en, ja string
	}{
		{
			name: "legacy-shell",
			doc:  "[shell]\naliases = { ll = \"ls -l\" }\n",
			en: "p.toml: (root): top-level [shell] section was removed in v8.0.0; " +
				"move \"aliases\" / \"env\" under [container.shell] and " +
				"optionally set [container.shell].default = \"bash\"|\"zsh\"|\"fish\". " +
				"See CHANGELOG.md for the migration diff.",
			ja: "p.toml: (root): 最上位の [shell] セクションは v8.0.0 で廃止されました。",
		},
		{
			name: "legacy-plugin-versions",
			doc:  "[plugins.versions]\ngo = \"1.23.4\"\n",
			en: "p.toml: (root): [plugins.versions] was removed; pin versions in the enable array " +
				"(enable = [ \"go=1.23.4\", \"node=latest\" ]) and move any extra knobs " +
				"(e.g. android-sdk's api_level) to [plugins.options]. " +
				"See CHANGELOG.md for the migration diff.",
			ja: "p.toml: (root): [plugins.versions] は廃止されました。",
		},
		{
			name: "both-legacy-names-plugin-versions",
			doc:  "[shell]\nenv = {}\n[plugins.versions]\ngo = \"1\"\n",
			en:   "p.toml: (root): [plugins.versions] was removed;",
			ja:   "p.toml: (root): [plugins.versions] は廃止されました。",
		},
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
