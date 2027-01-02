// Package site_test checks the data of the documentation site (site/*/*.yaml)
// against cocoon itself: both languages hold the same page, and every example
// on it is one that cocoon gen takes. TestPages checks the drawn pages.
package site_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/sukekyo26/cocoon/internal/aliasbundles"
	"github.com/sukekyo26/cocoon/internal/packagecategories"
)

const siteDir = "../../site"

var bin string // the cocoon binary under test

func TestMain(m *testing.M) {
	code, err := setup(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, "site:", err)
		os.Exit(1)
	}
	os.Exit(code)
}

func setup(m *testing.M) (int, error) {
	dir, err := os.MkdirTemp("", "cocoon-site-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(dir)
	bin = filepath.Join(dir, "cocoon")
	build := exec.CommandContext(context.Background(), "go", "build", "-o", bin, "./cmd/cocoon")
	build.Dir = filepath.Join("..", "..")
	if out, err := build.CombinedOutput(); err != nil {
		return 0, fmt.Errorf("go build: %w\n%s", err, out)
	}
	return m.Run(), nil
}

// pageNames returns the names of a language's data files, without ".yaml".
func pageNames(t *testing.T, lang string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(siteDir, lang, "*.yaml"))
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for i, f := range files {
		files[i] = strings.TrimSuffix(filepath.Base(f), ".yaml")
	}
	return files
}

func readPage(t *testing.T, lang, name string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(siteDir, lang, name+".yaml"))
	require.NoError(t, err)
	var page map[string]any
	require.NoError(t, yaml.Unmarshal(b, &page))
	return page
}

func TestLanguagesMatch(t *testing.T) {
	t.Parallel()
	names := pageNames(t, "ja")
	require.Equal(t, names, pageNames(t, "en"), "a page is in one language only")
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ja, en := readPage(t, "ja", name), readPage(t, "en", name)
			assert.Equal(t, "ja", ja["lang"])
			assert.Equal(t, "en", en["lang"])
			delete(ja, "lang")
			delete(en, "lang")
			assert.Equal(t, []any{map[string]any{"lang": "en", "title": "English", "dir": "../en"}}, takeLanguages(t, ja))
			assert.Equal(t, []any{map[string]any{"lang": "ja", "title": "日本語", "dir": "../ja"}}, takeLanguages(t, en))
			compare(t, name, ja, en)
		})
	}
}

// takeLanguages removes from page its links to the other languages, which
// differ by language, and returns them.
func takeLanguages(t *testing.T, page map[string]any) any {
	t.Helper()
	site, ok := page["site"].(map[string]any)
	require.True(t, ok, "the page has no site:")
	languages := site["languages"]
	delete(site, "languages")
	return languages
}

var japanese = regexp.MustCompile(`[\p{Hiragana}\p{Katakana}\p{Han}・、（）]`)

// compare reports where en is not a translation of ja: another shape, or
// another value where ja holds no Japanese to translate.
func compare(t *testing.T, at string, ja, en any) {
	t.Helper()
	switch ja := ja.(type) {
	case map[string]any:
		en, ok := en.(map[string]any)
		if !ok {
			t.Errorf("%s: ja is a mapping, en is not", at)
			return
		}
		for k, v := range ja {
			if e, ok := en[k]; ok {
				compare(t, at+"/"+k, v, e)
			} else {
				t.Errorf("%s/%s: only in ja", at, k)
			}
		}
		for k := range en {
			if _, ok := ja[k]; !ok {
				t.Errorf("%s/%s: only in en", at, k)
			}
		}
	case []any:
		en, ok := en.([]any)
		if !ok || len(ja) != len(en) {
			t.Errorf("%s: ja has %d items, en has %d (or is no list)", at, len(ja), len(en))
			return
		}
		for i := range ja {
			compare(t, fmt.Sprintf("%s/%d", at, i), ja[i], en[i])
		}
	default:
		if s, ok := ja.(string); ok && japanese.MatchString(s) {
			e, ok := en.(string)
			if !ok || strings.Count(s, "](") != strings.Count(e, "](") {
				t.Errorf("%s: ja and en hold another number of links\nja: %v\nen: %v", at, ja, en)
			}
			return
		}
		if ja != en {
			t.Errorf("%s: ja %v, en %v", at, ja, en)
		}
	}
}

// TestInitChoices keeps the tables of what `cocoon init` offers the same as
// the code's, in both languages.
func TestInitChoices(t *testing.T) {
	t.Parallel()
	for lang, installed := range map[string]map[bool]string{
		"ja": {true: "入る", false: "入らない"},
		"en": {true: "Installed", false: "Not installed"},
	} {
		bundles := make([]any, 0, len(aliasbundles.AliasBundles))
		categories := make([]any, 0, len(packagecategories.All))
		for _, b := range aliasbundles.AliasBundles {
			bundles = append(bundles, []any{"`" + b.ID + "`", b.Description})
		}
		for _, c := range packagecategories.All {
			categories = append(categories, []any{"`" + c.ID + "`", c.Description, installed[c.Default]})
		}
		rows := tableRows(readPage(t, lang, "commands"))
		assert.Containsf(t, rows, bundles, "site/%s/commands.yaml: no table holds the alias sets as they are now", lang)
		assert.Containsf(t, rows, categories,
			"site/%s/commands.yaml: no table holds the package categories as they are now", lang)
	}
}

// tableRows returns the rows of each table in v.
func tableRows(v any) []any {
	var out []any
	switch v := v.(type) {
	case []any:
		for _, e := range v {
			out = append(out, tableRows(e)...)
		}
	case map[string]any:
		if rows, ok := v["rows"].([]any); ok && v["columns"] != nil {
			return []any{rows}
		}
		for _, e := range v {
			out = append(out, tableRows(e)...)
		}
	}
	return out
}

// example is a block of TOML shown under a heading.
type example struct{ heading, text string }

func tomlExamples(v any, heading string) []example {
	var out []example
	switch v := v.(type) {
	case []any:
		for _, e := range v {
			out = append(out, tomlExamples(e, heading)...)
		}
	case map[string]any:
		if h, ok := v["heading"].(string); ok {
			heading = h
		}
		if text, ok := v["text"].(string); ok && v["lang"] == "toml" {
			return []example{{heading, text}}
		}
		for _, e := range v {
			out = append(out, tomlExamples(e, heading)...)
		}
	}
	return out
}

// commented is a setting an example shows commented out, for the reader to
// uncomment, or a line of a list or a multi-line string in one.
var commented = regexp.MustCompile(`(?m)^(\s*)# ([a-z_]+ = |"|RUN )`)

// placeholders are what an example leaves to the reader.
var placeholders = strings.NewReplacer(
	"<owner>/<name>", "acme/app",
	"<64-hex>", strings.Repeat("a", 64),
	"<version>-<codename>", "2026.1.4.8-quail4",
)

// TestExamples runs cocoon gen on every TOML example, as shown and with its
// commented settings on. It reads one language: TestLanguagesMatch tells an
// example that differs in the other, unless Japanese stands in its comments.
func TestExamples(t *testing.T) {
	t.Parallel()
	ran := map[string]int{}
	for _, name := range pageNames(t, "ja") {
		for i, ex := range tomlExamples(readPage(t, "ja", name)["sections"], "") {
			text := placeholders.Replace(ex.text)
			texts := map[string]string{"shown": text}
			if on := commented.ReplaceAllString(text, "$1$2"); on != text {
				texts["uncommented"] = on
			}
			for form, text := range texts {
				var doc map[string]any
				require.NoErrorf(t, toml.Unmarshal([]byte(text), &doc), "%s: %s", ex.heading, text)
				kind := exampleKind(name, doc)
				ran[kind]++
				t.Run(fmt.Sprintf("%s/%s/%d/%s", name, ex.heading, i, form), func(t *testing.T) {
					t.Parallel()
					switch kind {
					case "config":
						genConfig(t, text, doc)
					case "plugin":
						genPlugin(t, text, doc)
					}
				})
			}
		}
	}
	assert.Positive(t, ran["config"], "no cocoon.toml example was found")
	assert.Positive(t, ran["plugin"], "no plugin.toml example was found")
}

// exampleKind tells the file an example is of. [apt] and [dnf] are in both
// cocoon.toml and plugin.toml, so the page decides those.
func exampleKind(page string, doc map[string]any) string {
	has := func(k string) bool { _, ok := doc[k]; return ok }
	switch {
	case has("lock_version"):
		return "lock"
	case page == "plugins" && !has("plugins") && !has("container"):
		return "plugin"
	default:
		return "config"
	}
}

func table(doc map[string]any, keys ...string) map[string]any {
	for _, k := range keys {
		sub, ok := doc[k].(map[string]any)
		if !ok {
			return nil
		}
		doc = sub
	}
	return doc
}

// genConfig adds to a cocoon.toml example the required keys it leaves out.
func genConfig(t *testing.T, text string, doc map[string]any) {
	t.Helper()
	required := [][2]string{{"service_name", "app"}, {"username", "dev"}, {"image", "debian"}, {"image_version", "12"}}
	if _, ok := doc["dnf"]; ok {
		required[2][1], required[3][1] = "amazonlinux", "2023"
	}
	var missing strings.Builder
	container := table(doc, "container")
	for _, kv := range required {
		if _, ok := container[kv[0]]; !ok {
			fmt.Fprintf(&missing, "%s = %q\n", kv[0], kv[1])
		}
	}
	const header = "[container]\n"
	if strings.HasPrefix(text, header) || strings.Contains(text, "\n"+header) {
		text = strings.Replace(text, header, header+missing.String(), 1)
	} else {
		text = header + missing.String() + text
	}
	if _, ok := table(doc, "plugins")["enable"]; !ok {
		// A setting of a plugin that is not enabled is refused.
		var ids []string
		for _, k := range []string{"methods", "options"} {
			for id := range table(doc, "plugins", k) {
				ids = append(ids, fmt.Sprintf("%q", id))
			}
		}
		if len(ids) > 0 {
			text += "\n[plugins]\nenable = [" + strings.Join(ids, ", ") + "]\n"
		}
	}
	files := map[string]string{"cocoon.toml": text, ".cocoon/skel/example.bashrc": "# x\n"}
	runCocoon(t, files, []string{"gen"})
}

// genPlugin adds to a plugin.toml example the required tables it leaves out,
// and enables the plugin.
func genPlugin(t *testing.T, text string, doc map[string]any) {
	t.Helper()
	var rest strings.Builder
	add := func(missing bool, s string) {
		if missing {
			fmt.Fprintf(&rest, "\n%s\n", s)
		}
	}
	install, version, source := table(doc, "install"), table(doc, "version"), table(doc, "version", "source")
	add(doc["metadata"] == nil, "[metadata]\nname = \"M\"\ndescription = \"d\"\nurl = \"https://example.com\"")
	method, ok := install["default_method"].(string)
	methods := table(install, "methods")
	if !ok {
		method = "binary"
		for m := range methods {
			method = m
		}
		add(true, "[install]\nrequires_root = true\ndefault_method = \""+method+"\"")
	}
	add(methods == nil, "[install.methods."+method+"]\ndescription = \"x\"")
	add(version["version_capable"] == nil, "[version]\nversion_capable = true")
	if source["releases"] != nil {
		add(source["latest"] == nil, "[version.source.latest]\ntype = \"text\"\nurl = \"https://example.com/v\"")
		add(source["checksum"] == nil, "[version.source.checksum]\ntype = \"none\"")
	}
	add(source["latest"] == nil && source["releases"] == nil,
		"[version.source.latest]\ntype = \"github-release\"\nrepo = \"o/r\"")
	add(source["checksum"] == nil && source["releases"] == nil,
		"[version.source.checksum]\ntype = \"github-asset\"\nasset_name = \"m-${arch}\"")
	add(source["arch"] == nil, "[version.source.arch]\namd64 = \"x\"\narm64 = \"y\"")

	const dir = ".cocoon/plugins/mytool/"
	files := map[string]string{
		dir + "plugin.toml":               text + rest.String(),
		dir + "install." + method + ".sh": "#!/usr/bin/env bash\ntrue\n",
		"cocoon.toml": "[container]\nservice_name = \"app\"\nusername = \"dev\"\nimage = \"debian\"\n" +
			"image_version = \"12\"\n\n[plugins]\nenable = [\"mytool\"]\n",
	}
	for m := range methods {
		files[dir+"install."+m+".sh"] = "#!/usr/bin/env bash\ntrue\n"
	}
	runCocoon(t, files, []string{"gen"})
}

// runCocoon writes a project and runs cocoon in it once for each args.
func runCocoon(t *testing.T, files map[string]string, args ...[]string) {
	t.Helper()
	home := t.TempDir()
	project := filepath.Join(home, "project")
	require.NoError(t, os.MkdirAll(filepath.Join(project, ".git"), 0o755))
	for name, text := range files {
		path := filepath.Join(project, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
	}
	for _, a := range args {
		cmd := exec.CommandContext(t.Context(), bin, a...)
		cmd.Dir = project
		cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "COCOON_LANG=en"}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("cocoon %s: %v\n%s", strings.Join(a, " "), err, out)
			for name, text := range files {
				if strings.HasSuffix(name, ".toml") {
					t.Logf("%s:\n%s", name, text)
				}
			}
			return
		}
	}
}
