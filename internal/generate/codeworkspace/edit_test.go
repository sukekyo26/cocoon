package codeworkspace_test

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/generate/codeworkspace"
	"github.com/sukekyo26/cocoon/internal/i18n"
)

func mustParse(t *testing.T, src string) *codeworkspace.File {
	t.Helper()
	f, err := codeworkspace.Parse([]byte(src))
	if err != nil {
		t.Fatalf("Parse: %v\n%s", err, src)
	}
	return f
}

func drop(positions ...int) codeworkspace.Change {
	c := codeworkspace.Change{Drop: map[int]bool{}}
	for _, i := range positions {
		c.Drop[i] = true
	}
	return c
}

func adding(c codeworkspace.Change, paths ...string) codeworkspace.Change {
	for _, p := range paths {
		c.Add = append(c.Add, codeworkspace.Entry{Name: strings.TrimPrefix(p, "../"), Path: p})
	}
	return c
}

const edited = `{
  // work "folders": []
  "folders": [
    { "path": "." }, // this one
    { "name": "Docs, old] // x", "path": "../docs", "extra": 1 },
    // { "path": "../old" },
    { "uri": "vscode-remote://ssh/x" } /* far */
  ],
  "settings": {
    "a": "// not a comment, ]\",",
    "editor.tabSize": 2, // mine
  },
}
`

func TestFile_Edit(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, src string
		change    codeworkspace.Change
		want      string
	}{
		{"nothing", edited, codeworkspace.Change{}, edited},
		{
			"drop one in the middle and add one", edited, adding(drop(1), "../web"),
			strings.NewReplacer(
				"    { \"name\": \"Docs, old] // x\", \"path\": \"../docs\", \"extra\": 1 },\n", "",
				"ssh/x\" } /* far */\n", "ssh/x\" }, /* far */\n    {\n      \"name\": \"web\",\n      \"path\": \"../web\"\n    }\n",
			).Replace(edited),
		},
		{
			"drop the last one", "{\n  \"folders\": [\n    { \"path\": \"a\" }, // a\n    { \"path\": \"b\" }\n  ]\n}",
			drop(1), "{\n  \"folders\": [\n    { \"path\": \"a\" } // a\n  ]\n}",
		},
		{
			"drop the first one", "{\n  \"folders\": [\n    { \"path\": \"a\" },\n    { \"path\": \"b\" }\n  ]\n}\n\n",
			drop(0), "{\n  \"folders\": [\n    { \"path\": \"b\" }\n  ]\n}\n\n",
		},
		{
			"drop all and add one", "{\n  \"folders\": [\n    { \"path\": \"a\" },\n    { \"path\": \"b\" }\n  ]\n}\n",
			adding(drop(0, 1), "c"), "{\n  \"folders\": [\n    {\n      \"name\": \"c\",\n      \"path\": \"c\"\n    }\n  ]\n}\n",
		},
		{
			"a comma after the last one stays the style", "{\n  \"folders\": [\n    { \"path\": \"a\" },\n    { \"path\": \"b\" },\n  ],\n}\n",
			adding(drop(1), "c"), "{\n  \"folders\": [\n    { \"path\": \"a\" },\n    {\n      \"name\": \"c\",\n      \"path\": \"c\"\n    },\n  ],\n}\n",
		},
		{
			"tabs, CRLF and a byte order mark", "\xef\xbb\xbf{\r\n\t\"folders\": [\r\n\t\t{ \"path\": \"a\" }\r\n\t]\r\n}\r\n",
			adding(drop(), "b"), "\xef\xbb\xbf{\r\n\t\"folders\": [\r\n\t\t{ \"path\": \"a\" },\r\n\t\t{\r\n\t\t\t\"name\": \"b\",\r\n\t\t\t\"path\": \"b\"\r\n\t\t}\r\n\t]\r\n}\r\n",
		},
		{
			"all on one line", `{"folders":[{"path":"a"},{"path":"b"}],"x":1}`,
			adding(drop(0), "c"), "{\"folders\":[{\"path\":\"b\"},\n  {\n    \"name\": \"c\",\n    \"path\": \"c\"\n  }\n],\"x\":1}",
		},
		{
			"an empty list", "{\n  \"folders\": []\n}\n",
			adding(drop(), "a"), "{\n  \"folders\": [\n    {\n      \"name\": \"a\",\n      \"path\": \"a\"\n    }\n  ]\n}\n",
		},
		{
			"no list", "{\n    // mine\n    \"settings\": {}\n}\n",
			adding(drop(), "a"), "{\n    \"folders\": [\n        {\n            \"name\": \"a\",\n            \"path\": \"a\"\n        }\n    ],\n    // mine\n    \"settings\": {}\n}\n",
		},
		{
			"an empty object", "{ }\n",
			adding(drop(), "a"), "{\n  \"folders\": [\n    {\n      \"name\": \"a\",\n      \"path\": \"a\"\n    }\n  ]\n }\n",
		},
		{
			"a key in another case is another key", "{\n  \"Folders\": [1],\n  \"folders\": [\n    { \"path\": \"a\", \"Path\": 1 }\n  ]\n}\n",
			codeworkspace.Change{Replace: map[int]codeworkspace.Entry{0: {Name: "A", Path: "a"}}},
			"{\n  \"Folders\": [1],\n  \"folders\": [\n    {\n      \"name\": \"A\",\n      \"path\": \"a\"\n    }\n  ]\n}\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := mustParse(t, tc.src).Edit(tc.change)
			if err != nil {
				t.Fatalf("Edit: %v", err)
			}
			if string(got) != tc.want {
				t.Errorf("Edit =\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

func TestParse_Entries(t *testing.T) {
	t.Parallel()
	got := mustParse(t, edited).Entries()
	want := []codeworkspace.Entry{
		{Path: "."}, {Name: "Docs, old] // x", Path: "../docs"}, {URI: "vscode-remote://ssh/x"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("Entries = %+v, want %+v", got, want)
	}
}

// TestParse_Refuses pins every form Parse cannot edit without a guess, and the
// line or the folder that the error names.
func TestParse_Refuses(t *testing.T) {
	t.Parallel()
	const (
		syntax = "cannot be read as JSON near line "
		folder = "folder number "
	)
	cases := []struct{ name, src, want string }{
		{"empty", "", syntax + "1"},
		{"space alone", " \n\n", syntax + "1"},
		{"a comment alone", "// x\n", syntax + "1"},
		{"no comma", "{\n  \"a\": 1\n  \"folders\": []\n}", syntax + "3"},
		{"not closed", "{\n  \"folders\": [\n", syntax + "2"},
		{"a comment not closed", "{\n /* x\n}", syntax + "2"},
		{"a string not closed", "{\n \"x", syntax + "2"},
		{"something after the end", "{}\nx", syntax + "2"},
		{"a comma without a value", `{"folders": [ , ]}`, syntax + "1"},
		{"two commas", `{"folders": [{"path":"a"},,]}`, syntax + "1"},
		{"a comma alone in an object", "{ , }", syntax + "1"},
		{"a list outside", "[]", "outermost value is not { }"},
		{"null", "null", "outermost value is not { }"},
		{"folders twice", `{"folders": [], "folders": []}`, `"folders" twice`},
		{"folders null", `{"folders": null}`, "not a list"},
		{"folders an object", `{"folders": {}}`, "not a list"},
		{"a folder null", `{"folders": [{"path": "a"}, null]}`, folder + "2"},
		{"a folder a string", `{"folders": ["a"]}`, folder + "1"},
		{"a path not a string", `{"folders": [{"path": 1}]}`, folder + "1"},
		{"a path null", `{"folders": [{"path": null}]}`, folder + "1"},
		{"a name not a string", `{"folders": [{"path": "a", "name": []}]}`, folder + "1"},
		{"neither a path nor a uri", `{"folders": [{"Path": "a"}]}`, folder + "1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := codeworkspace.Parse([]byte(tc.src))
			if _, ok := errors.AsType[*codeworkspace.FileError](err); !ok {
				t.Fatalf("Parse = %v, want a *FileError", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Parse = %q, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestFileError_Localize(t *testing.T) {
	t.Parallel()
	_, err := codeworkspace.Parse([]byte("{\n"))
	fe, ok := errors.AsType[*codeworkspace.FileError](err)
	if !ok {
		t.Fatalf("Parse = %v, want a *FileError", err)
	}
	if got := fe.Localize(i18n.New(i18n.LangJA)); !strings.Contains(got, "1 行目") {
		t.Errorf("Localize = %q, want Japanese", got)
	}
}

// TestFile_Edit_Random edits files built at random from a fixed seed. Each
// result must read back as the folders asked for, have the bytes outside
// "folders" as they were, and keep each comment that is not inside a folder.
func TestFile_Edit_Random(t *testing.T) {
	t.Parallel()
	//nolint:gosec // a fixed seed, to run the same files each time
	r := rand.New(rand.NewPCG(397, 1))
	for n := range 20000 {
		before, list, after, comments, count := randomFile(r)
		src := before + list + after
		f := mustParse(t, src)
		entries := f.Entries()
		if len(entries) != count {
			t.Fatalf("file %d: %d folders, want %d\n%s", n, len(entries), count, src)
		}
		change := codeworkspace.Change{Drop: map[int]bool{}, Replace: map[int]codeworkspace.Entry{}}
		want := make([]codeworkspace.Entry, 0, len(entries)+2)
		for i, e := range entries {
			switch r.IntN(4) {
			case 0:
				change.Drop[i] = true
				continue
			case 1:
				e = codeworkspace.Entry{Name: fmt.Sprintf("new, ]%d", i), Path: e.Path}
				change.Replace[i] = e
			}
			want = append(want, e)
		}
		for i := range r.IntN(3) {
			e := codeworkspace.Entry{Name: fmt.Sprintf("// add%d", i), Path: fmt.Sprintf("../add%d", i)}
			change.Add, want = append(change.Add, e), append(want, e)
		}
		out, err := f.Edit(change)
		if err != nil {
			t.Fatalf("file %d: Edit: %v\n%s\n%+v", n, err, src, change)
		}
		if got := mustParse(t, string(out)).Entries(); !slices.Equal(got, want) {
			t.Fatalf("file %d: folders %+v, want %+v\n%s\n---\n%s", n, got, want, src, out)
		}
		if !bytes.HasPrefix(out, []byte(before)) || !bytes.HasSuffix(out, []byte(after)) {
			t.Fatalf("file %d: the bytes outside folders changed\n%s\n---\n%s", n, src, out)
		}
		for _, c := range comments {
			if !bytes.Contains(out, []byte(c)) {
				t.Fatalf("file %d: the comment %q is gone\n%s\n---\n%s", n, c, src, out)
			}
		}
	}
}

// randomFile returns a file as what is before the value of "folders", that
// value and what is after it, with the comments between its folders and their
// number.
func randomFile(r *rand.Rand) (before, list, after string, comments []string, count int) {
	newline := []string{"\n", "\r\n"}[r.IntN(2)]
	gap := func(inList bool) string {
		var b strings.Builder
		for range r.IntN(4) {
			switch k := r.IntN(7); k {
			case 0, 1:
				comment := fmt.Sprintf("/* c%d ], \" */", len(comments))
				if k == 1 {
					comment = fmt.Sprintf("// c%d }, {", len(comments))
				}
				if inList {
					comments = append(comments, comment)
				}
				b.WriteString(comment)
				if k == 1 {
					b.WriteString(newline)
				}
			case 2:
				b.WriteString("\t")
			case 3:
				b.WriteString("  ")
			default:
				b.WriteString(newline)
				b.WriteString("  ")
			}
		}
		return b.String()
	}
	out := func() string { return gap(false) }
	comma := func() string { return []string{"", ","}[r.IntN(2)] }
	if r.IntN(4) == 0 {
		before = "\xef\xbb\xbf"
	}
	before += out() + "{" + out()
	if r.IntN(2) == 0 {
		before += `"Folders": [ "//", "\"]" ]` + out() + "," + out()
	}
	before += `"folders"` + out() + ":" + out()
	var items strings.Builder
	count = r.IntN(5)
	for i := range count {
		fmt.Fprintf(&items, `%s{ "path": "../f%d" /* in */, "x": [{}, "]"]%s}%s`, gap(true), i, comma(), gap(true))
		if i < count-1 || r.IntN(2) == 0 {
			items.WriteString(",")
		}
	}
	list = "[" + items.String() + gap(true) + "]"
	after = out()
	if r.IntN(2) == 0 {
		after += "," + out() + `"settings": { "a": "/*" }` + out()
	}
	after += comma() + out() + "}" + out()
	return before, list, after, comments, count
}
