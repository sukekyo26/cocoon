package codeworkspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/sukekyo26/cocoon/internal/i18n"
)

const foldersKey = "folders"

// FileError says why Parse cannot read a file, in the language of the catalog.
type FileError struct {
	key string // i18n key
	n   int    // the line, or the position in folders, that the message names; 0: none
}

func (e *FileError) Error() string { return e.Localize(i18n.English()) }

// Localize is the message in the language of cat.
func (e *FileError) Localize(cat *i18n.Catalog) string {
	if e.n == 0 {
		return cat.Msg(e.key)
	}
	return cat.Msg(e.key, e.n)
}

// ErrEdit is an edit whose result is not the file that was asked for. It is a
// bug of Edit; the caller must not write the result.
var ErrEdit = errors.New("the edited file does not read back as expected")

// File is a .code-workspace file that is there, with where its folders are.
type File struct {
	src      []byte
	commas   []byte // src with its comments blanked: where the commas are
	at       int    // just after the "{" of the file
	empty    bool   // the file has no key
	has      bool   // the file has the key "folders"
	array    span   // the value of "folders", "[" and "]" included
	elements []span // the items of "folders"
	entries  []Entry
}

// span is a half-open range of bytes.
type span struct{ from, to int }

// Parse reads src, JSON with comments and with a comma after the last item or
// key, as VS Code reads it. Keys are matched in their exact case. An error is a
// *FileError.
func Parse(src []byte) (*File, error) {
	commas, clean := blank(src)
	var whole json.RawMessage
	if err := json.Unmarshal(clean, &whole); err != nil {
		return nil, &FileError{key: "code_workspace_syntax", n: errorLine(src, err)}
	}
	f := &File{
		src: src, commas: commas, at: bytes.IndexByte(clean, '{') + 1, empty: true, has: false,
		array: span{0, 0}, elements: nil, entries: nil,
	}
	if first := bytes.TrimLeft(clean, " \t\r\n"); first[0] != '{' {
		return nil, &FileError{key: "code_workspace_not_object", n: 0}
	}
	err := eachMember(clean, func(key string, value span) error {
		f.empty = false
		if key != foldersKey {
			return nil
		}
		if f.has {
			return &FileError{key: "code_workspace_folders_twice", n: 0}
		}
		f.has, f.array = true, value
		return f.readFolders(clean)
	})
	if err != nil {
		return nil, err
	}
	return f, nil
}

// Entries are the folders of the file, in its order.
func (f *File) Entries() []Entry { return slices.Clone(f.entries) }

func (f *File) readFolders(clean []byte) error {
	if clean[f.array.from] != '[' {
		return &FileError{key: "code_workspace_folders_not_list", n: 0}
	}
	d := json.NewDecoder(bytes.NewReader(clean[f.array.from:f.array.to]))
	if _, err := d.Token(); err != nil {
		return err //nolint:wrapcheck // unreachable: the file was read whole before
	}
	for d.More() {
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil {
			return err //nolint:wrapcheck // unreachable: the file was read whole before
		}
		to := f.array.from + int(d.InputOffset())
		entry, ok := readEntry(raw)
		if !ok {
			return &FileError{key: "code_workspace_bad_folder", n: len(f.entries) + 1}
		}
		f.elements = append(f.elements, span{to - len(raw), to})
		f.entries = append(f.entries, entry)
	}
	return nil
}

// readEntry reads one item of folders, and is false for one that is not an
// object, has a name, path or uri that is not a string, or has neither a path
// nor a uri.
func readEntry(raw []byte) (Entry, bool) {
	var e Entry
	if raw[0] != '{' {
		return e, false
	}
	located := false
	err := eachMember(raw, func(key string, value span) error {
		var into *string
		switch key {
		case "name":
			into = &e.Name
		case "path":
			into, located = &e.Path, true
		case "uri":
			into, located = &e.URI, true
		default:
			return nil
		}
		if raw[value.from] != '"' {
			return ErrEdit // any error: the caller only asks whether there is one
		}
		return json.Unmarshal(raw[value.from:value.to], into)
	})
	return e, err == nil && located
}

// eachMember calls visit with each key of the JSON object in doc and the range
// of its value, a key written twice both times.
func eachMember(doc []byte, visit func(key string, value span) error) error {
	d := json.NewDecoder(bytes.NewReader(doc))
	if _, err := d.Token(); err != nil {
		return err //nolint:wrapcheck // unreachable: doc was read whole before
	}
	for d.More() {
		token, err := d.Token()
		if err != nil {
			return err //nolint:wrapcheck // unreachable, as above
		}
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil {
			return err //nolint:wrapcheck // unreachable, as above
		}
		key, _ := token.(string) //nolint:errcheck // a key is always a string
		to := int(d.InputOffset())
		if err := visit(key, span{to - len(raw), to}); err != nil {
			return err
		}
	}
	return nil
}

func errorLine(src []byte, err error) int {
	offset := int64(len(bytes.TrimRight(src, " \t\r\n"))) // where a file that ends too early ends
	if se, ok := errors.AsType[*json.SyntaxError](err); ok && se.Offset > 0 {
		offset = min(se.Offset-1, offset)
	}
	return 1 + bytes.Count(src[:offset], []byte("\n"))
}

// blank returns two copies of src of the same length, so that a position in
// one is the position in all three: commas has spaces for a byte order mark and
// for comments, and clean also for a comma after the last item or key.
func blank(src []byte) (commas, clean []byte) {
	commas = bytes.Clone(src)
	if bytes.HasPrefix(commas, []byte("\xef\xbb\xbf")) {
		copy(commas, "   ")
	}
	var trailing []int
	comma := -1         // the comma after a value, when nothing but space and comments follow it yet
	afterValue := false // what ended last is a value, so a comma may follow
	for i := 0; i < len(commas); i++ {
		switch c := commas[i]; c {
		case ' ', '\t', '\r', '\n':
		case '"':
			i = stringEnd(commas, i)
			comma, afterValue = -1, true
		case '/':
			end := commentEnd(commas, i)
			if end < 0 {
				return commas, commas // not a comment: the decoder refuses it
			}
			blankLines(commas[i:end])
			i = end - 1
		case ',':
			comma = -1
			if afterValue {
				comma = i
			}
			afterValue = false
		case ']', '}':
			if comma >= 0 {
				trailing = append(trailing, comma)
			}
			comma, afterValue = -1, true
		default:
			comma, afterValue = -1, c != '[' && c != '{' && c != ':'
		}
	}
	clean = bytes.Clone(commas)
	for _, i := range trailing {
		clean[i] = ' '
	}
	return commas, clean
}

// blankLines makes all but the line ends of b spaces.
func blankLines(b []byte) {
	for i, c := range b {
		if c != '\n' && c != '\r' {
			b[i] = ' '
		}
	}
}

// stringEnd is the position of the quote that closes the string opened at i,
// or the last position when none does.
func stringEnd(b []byte, i int) int {
	for i++; i < len(b) && b[i] != '"'; i++ {
		if b[i] == '\\' {
			i++
		}
	}
	return min(i, len(b)-1)
}

// commentEnd is the position after the comment that starts at i, or -1 when
// none does or it is not closed.
func commentEnd(b []byte, i int) int {
	rest := b[i:]
	switch {
	case bytes.HasPrefix(rest, []byte("//")):
		if n := bytes.IndexAny(rest, "\r\n"); n >= 0 {
			return i + n
		}
		return len(b)
	case bytes.HasPrefix(rest, []byte("/*")):
		if n := bytes.Index(rest[2:], []byte("*/")); n >= 0 {
			return i + 2 + n + 2
		}
	}
	return -1
}

// Change is what Edit does to the folders of a file. Drop and Replace are by
// the position in Entries.
type Change struct {
	Drop    map[int]bool
	Replace map[int]Entry // written anew at the same place
	Add     []Entry       // after the others
}

// Edit returns the file with c done. Every byte outside "folders" stays as it
// is, and in it every folder c does not name and every comment that is not
// inside the { } of a folder dropped or replaced. Without a change it returns
// the file as it is.
func (f *File) Edit(c Change) ([]byte, error) {
	if len(c.Drop) == 0 && len(c.Replace) == 0 && len(c.Add) == 0 {
		return bytes.Clone(f.src), nil
	}
	base := f
	if !f.has {
		var err error
		if base, err = f.withEmptyFolders(); err != nil {
			return nil, err
		}
	}
	out, err := base.dropAndReplace(c)
	if err != nil {
		return nil, err
	}
	if len(c.Add) > 0 {
		next, perr := Parse(out)
		if perr != nil {
			return nil, ErrEdit
		}
		if out, err = next.add(c.Add); err != nil {
			return nil, err
		}
	}
	return out, base.verify(out, c)
}

// verify checks that out has the folders c asks for, and the bytes of f
// outside them.
func (f *File) verify(out []byte, c Change) error {
	got, err := Parse(out)
	if err != nil {
		return ErrEdit
	}
	var want []Entry
	for i, e := range f.entries {
		if r, ok := c.Replace[i]; ok {
			e = r
		}
		if !c.Drop[i] {
			want = append(want, e)
		}
	}
	want = append(want, c.Add...)
	if !slices.Equal(got.entries, want) ||
		!bytes.Equal(out[:got.array.from], f.src[:f.array.from]) ||
		!bytes.Equal(out[got.array.to:], f.src[f.array.to:]) {
		return ErrEdit
	}
	return nil
}

// withEmptyFolders is f with "folders": [] as its first key.
func (f *File) withEmptyFolders() (*File, error) {
	newline := f.newline()
	rest := f.src[f.at:]
	indent := "  "
	if start := len(rest) - len(bytes.TrimLeft(rest, " \t\r\n")); !f.empty {
		if i := bytes.LastIndexByte(rest[:start], '\n'); i >= 0 {
			indent = string(rest[i+1 : start])
		}
	}
	text := newline + indent + `"folders": []`
	if !f.empty {
		text += ","
	}
	if end := bytes.LastIndexByte(f.commas, '}'); f.empty && !bytes.Contains(f.src[f.at:end], []byte("\n")) {
		text += newline // "}" is on the line of "{"
	}
	out := splice(f.src, []cut{{span{f.at, f.at}, text}})
	next, err := Parse(out)
	if err != nil || !next.has || len(next.entries) != 0 ||
		!bytes.Equal(slices.Delete(bytes.Clone(out), f.at, f.at+len(text)), f.src) {
		return nil, ErrEdit
	}
	return next, nil
}

func (f *File) dropAndReplace(c Change) ([]byte, error) {
	var cuts []cut
	last := -1 // the last folder that stays
	for i, e := range f.elements {
		if c.Drop[i] {
			cuts = append(cuts, f.dropCuts(i)...)
			continue
		}
		last = i
		if r, ok := c.Replace[i]; ok {
			indent := f.lineIndent(e.from)
			body, err := render(r, indent, f.indentUnit())
			if err != nil {
				return nil, err
			}
			cuts = append(cuts, cut{e, f.withNewlines(body)})
		}
	}
	if n := len(f.elements); last >= 0 && last < n-1 && f.comma(n-1) < 0 {
		// The folder now last had a comma for the next one.
		i := f.comma(last)
		cuts = append(cuts, cut{span{i, i + 1}, ""})
	}
	return splice(f.src, cuts), nil
}

// dropCuts removes folder i and its comma, with the whole line when nothing
// else is on it.
func (f *File) dropCuts(i int) []cut {
	e := f.elements[i]
	var cuts []cut
	if comma := f.comma(i); comma >= 0 {
		if len(bytes.TrimSpace(f.src[e.to:comma])) == 0 {
			e.to = comma + 1
		} else { // a comment is between them, and stays
			cuts = append(cuts, cut{span{comma, comma + 1}, ""})
		}
	}
	start := bytes.LastIndexByte(f.src[:e.from], '\n') + 1
	length := bytes.IndexByte(f.src[e.to:], '\n')
	if length >= 0 && len(bytes.TrimSpace(f.src[start:e.from])) == 0 &&
		len(bytes.TrimSpace(f.src[e.to:e.to+length])) == 0 {
		e = span{start, e.to + length + 1}
	}
	return append(cuts, cut{e, ""})
}

// add puts entries after the last folder, in the line ends and the indent of
// the file.
func (f *File) add(entries []Entry) ([]byte, error) {
	var cuts []cut
	newline, closing := f.newline(), f.lineIndent(f.array.from)
	indent, trailing := closing+f.indentUnit(), false
	if n := len(f.elements); n > 0 {
		e := f.elements[0]
		if own := f.lineIndent(e.from); len(bytes.TrimSpace(f.lineBefore(e.from))) == 0 {
			indent = own
		}
		trailing = f.comma(n-1) >= 0
		if !trailing {
			to := f.elements[n-1].to
			cuts = append(cuts, cut{span{to, to}, ","})
		}
	}
	var text strings.Builder
	for i, e := range entries {
		body, err := render(e, indent, f.indentUnit())
		if err != nil {
			return nil, err
		}
		text.WriteString(newline)
		text.WriteString(indent)
		text.WriteString(f.withNewlines(body))
		if trailing || i < len(entries)-1 {
			text.WriteByte(',')
		}
	}
	end := f.array.to - 1
	at := f.array.from + len(bytes.TrimRight(f.src[f.array.from:end], " \t\r\n"))
	if !bytes.Contains(f.src[at:end], []byte("\n")) { // "]" is on the line of what is before it
		text.WriteString(newline)
		text.WriteString(closing)
		return splice(f.src, append(cuts, cut{span{at, end}, text.String()})), nil
	}
	return splice(f.src, append(cuts, cut{span{at, at}, text.String()})), nil
}

// comma is the position of the comma after folder i, or -1.
func (f *File) comma(i int) int {
	from, to := f.elements[i].to, f.array.to
	if i+1 < len(f.elements) {
		to = f.elements[i+1].from
	}
	if n := bytes.IndexByte(f.commas[from:to], ','); n >= 0 {
		return from + n
	}
	return -1
}

func (f *File) newline() string {
	if i := bytes.IndexByte(f.src, '\n'); i > 0 && f.src[i-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}

func (f *File) withNewlines(body []byte) string {
	return strings.ReplaceAll(string(body), "\n", f.newline())
}

// indentUnit is one level of indent: that of the key "folders".
func (f *File) indentUnit() string {
	if unit := f.lineIndent(f.array.from); unit != "" {
		return unit
	}
	return "  "
}

// lineBefore is what is before i on its line.
func (f *File) lineBefore(i int) []byte {
	return f.src[bytes.LastIndexByte(f.src[:i], '\n')+1 : i]
}

// lineIndent is the space the line of i starts with.
func (f *File) lineIndent(i int) string {
	line := f.lineBefore(i)
	return string(line[:len(line)-len(bytes.TrimLeft(line, " \t"))])
}

// cut replaces a range by text.
type cut struct {
	span
	text string
}

// splice does cuts, which do not overlap, on a copy of src.
func splice(src []byte, cuts []cut) []byte {
	slices.SortStableFunc(cuts, func(a, b cut) int { return a.from - b.from })
	var out []byte
	pos := 0
	for _, c := range cuts {
		out = append(append(out, src[pos:c.from]...), c.text...)
		pos = c.to
	}
	return append(out, src[pos:]...)
}
