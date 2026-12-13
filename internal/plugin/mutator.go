package plugin

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"

	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/i18n"
)

// ErrPinLineEmptyID is returned by UpsertPinAndMethod when called with an empty id.
var ErrPinLineEmptyID = errors.New("UpsertPinAndMethod: empty id")

// ErrPinLineEmptyRef is returned by UpsertPinAndMethod when called with an empty spec.
var ErrPinLineEmptyRef = errors.New("UpsertPinAndMethod: empty spec")

// ErrPinInvalidTOML is returned when the config file does not decode as TOML
// (syntax errors, a table or key defined twice, a byte order mark). The file
// is not modified.
var ErrPinInvalidTOML = errors.New("the config file is not valid TOML")

// ErrPinUnsupportedForm is returned when the config file writes [plugins],
// its enable array or [plugins.methods] in a form --write does not rewrite.
// The error text names the key, the line and the form to rewrite it to; the
// file is not modified.
var ErrPinUnsupportedForm = errors.New("cannot rewrite the config file")

// ErrPinWriteVerify is returned when the rewritten file does not read back as
// the original with only the pinned values changed. It marks a bug in the
// mutator, not in the user's file; nothing is written.
var ErrPinWriteVerify = errors.New(
	"cocoon could not rewrite the config file safely and left it unchanged; edit it by hand and report this as a bug")

// ErrLegacyPluginVersions is returned when the config file still carries a
// [plugins.versions] table, in any TOML form. cocoon now pins versions inline
// in the enable array, so the mutator refuses rather than leave a stale table
// cocoon gen would reject.
var ErrLegacyPluginVersions = errors.New(
	"the config file has a [plugins.versions] section; cocoon now pins versions in the enable array " +
		`(enable = [ "go=1.23.4" ]) and puts extra knobs in [plugins.options]. ` +
		"Migrate it before invoking --write")

// UpsertPinAndMethod atomically upserts id's [plugins].enable element
// (<id>=<version> or <id>=latest) and, when method != "", the
// [plugins.methods] <id> = "<method>" key, in one read-modify-write cycle so
// a failure never leaves the pin without its method. Pass method = "" to
// upsert the version alone.
//
// spec is the normalised version constraint ("=<version>" or "latest").
// Only the element and the key are replaced or added: comments, order and
// layout elsewhere in the file are kept. [plugins] and [plugins.methods] must
// each be written as a table header ([plugins], [plugins.methods]); any
// other form returns ErrPinUnsupportedForm, a file that is not valid TOML
// returns ErrPinInvalidTOML, and a [plugins.versions] table returns
// ErrLegacyPluginVersions. The result is read back before it is written
// (ErrPinWriteVerify). In every error case the file is not modified.
func UpsertPinAndMethod(path, id, spec, method string) error {
	if id == "" {
		return ErrPinLineEmptyID
	}
	if spec == "" {
		return ErrPinLineEmptyRef
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat %s: %w", path, err)
	}
	body, err := os.ReadFile(path) //nolint:gosec // caller-provided workspace path
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	out, err := upsertPinBytes(body, id, FormatEnableEntry(id, spec), method)
	if err != nil {
		return err
	}
	if err := fsx.AtomicWriteFile(path, out, info.Mode().Perm()); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// LIMIT: go-toml's decoder is O(n²) in keys (60k keys ≈ 2.8 s a decode, run twice here), as cocoon gen's load is.
func upsertPinBytes(src []byte, id, entry, method string) ([]byte, error) {
	var before map[string]any
	if err := toml.Unmarshal(src, &before); err != nil {
		return nil, invalidTOMLError(err)
	}
	doc, err := scanDoc(src)
	if err != nil {
		return nil, err
	}
	err = doc.check(method != "", id)
	if err != nil {
		return nil, err
	}
	out, err := doc.upsertEnable(id, entry)
	if err != nil {
		return nil, err
	}
	if method != "" {
		doc, err = scanDoc(out)
		if err != nil {
			return nil, err
		}
		out = doc.upsertMethod(id, method)
	}
	if err := verifyPinEdit(before, out, id, entry, method); err != nil {
		return nil, err
	}
	return out, nil
}

func invalidTOMLError(err error) error {
	var derr *toml.DecodeError
	if errors.As(err, &derr) {
		row, col := derr.Position()
		return &PinWriteError{
			Err: ErrPinInvalidTOML, Code: "err_pin_invalid_toml", Args: []any{row, col, derr.Error()}, Fix: "",
		}
	}
	return &PinWriteError{Err: ErrPinInvalidTOML, Code: "err_pin_invalid_toml_nopos", Args: []any{err.Error()}, Fix: ""}
}

func verifyError(detail string) error {
	return &PinWriteError{Err: ErrPinWriteVerify, Code: "err_pin_write_verify", Args: []any{detail}, Fix: ""}
}

// tomlDoc is the part of a parsed config file the mutator needs: every table
// header and key/value with its full key path and byte offsets in src.
type tomlDoc struct {
	src    []byte
	tables []tableHeader
	kvs    []keyValue
}

type tableHeader struct {
	path   []string
	array  bool
	keyEnd int // offset just past the header's last key
}

type keyValue struct {
	table      []string // path of the header above it; nil at the root
	tableIdx   int      // index into tomlDoc.tables; -1 at the root
	key        []string
	start, end int // the whole key = value, without a trailing comment
	keyEnd     int
	kind       unstable.Kind
	str        string
	elems      []arrayElem
}

type arrayElem struct {
	kind       unstable.Kind
	start, end int
	str        string
}

func (kv keyValue) path() []string {
	return append(append([]string(nil), kv.table...), kv.key...)
}

func scanDoc(src []byte) (*tomlDoc, error) {
	doc := &tomlDoc{src: src, tables: nil, kvs: nil}
	var p unstable.Parser
	p.Reset(src)
	var cur []string
	curIdx := -1
	for p.NextExpression() {
		e := p.Expression()
		switch e.Kind {
		case unstable.Table, unstable.ArrayTable:
			path, end := keyPath(e.Key())
			doc.tables = append(doc.tables, tableHeader{path: path, array: e.Kind == unstable.ArrayTable, keyEnd: end})
			cur = path
			curIdx = len(doc.tables) - 1
		case unstable.KeyValue:
			key, end := keyPath(e.Key())
			v := e.Value()
			kv := keyValue{
				table: cur, tableIdx: curIdx, key: key,
				start: int(e.Raw.Offset), end: int(e.Raw.Offset + e.Raw.Length),
				keyEnd: end, kind: v.Kind, str: "", elems: nil,
			}
			switch v.Kind {
			case unstable.String:
				kv.str = string(v.Data)
			case unstable.Array:
				for it := v.Children(); it.Next(); {
					n := it.Node()
					kv.elems = append(kv.elems, arrayElem{
						kind: n.Kind, start: int(n.Raw.Offset), end: int(n.Raw.Offset + n.Raw.Length), str: string(n.Data),
					})
				}
			default:
			}
			doc.kvs = append(doc.kvs, kv)
		default:
		}
	}
	if err := p.Error(); err != nil {
		return nil, invalidTOMLError(err)
	}
	return doc, nil
}

// keyPath returns the parts of a (possibly dotted) key and the offset just
// past its last part.
func keyPath(it unstable.Iterator) ([]string, int) {
	var parts []string
	end := 0
	for it.Next() {
		n := it.Node()
		parts = append(parts, string(n.Data))
		end = int(n.Raw.Offset + n.Raw.Length)
	}
	return parts, end
}

// Table and key names are matched case-insensitively, as the decoder matches
// them to the config struct's fields; ids inside [plugins.methods] are map
// keys and match exactly.
func hasPrefixFold(path []string, prefix ...string) bool {
	if len(path) < len(prefix) {
		return false
	}
	for i, p := range prefix {
		if !strings.EqualFold(path[i], p) {
			return false
		}
	}
	return true
}

func eqFold(path []string, want ...string) bool {
	return len(path) == len(want) && hasPrefixFold(path, want...)
}

func (d *tomlDoc) line(off int) int {
	return bytes.Count(d.src[:off], []byte("\n")) + 1
}

// PinWriteError is a refusal or failure of UpsertPinAndMethod. Code is an
// i18n catalog key rendered with Args; Fix, when set, is the catalog key of
// the sentence that says how to rewrite the file, passed as Code's last
// argument. Err is the sentinel errors.Is matches (ErrPinUnsupportedForm,
// ErrPinInvalidTOML or ErrPinWriteVerify).
type PinWriteError struct {
	Err  error
	Code string
	Args []any
	Fix  string
}

func (e *PinWriteError) Error() string { return e.Localize(i18n.English()) }

func (e *PinWriteError) Unwrap() error { return e.Err }

// Localize renders the message in cat's language.
func (e *PinWriteError) Localize(cat *i18n.Catalog) string {
	args := e.Args
	if e.Fix != "" {
		args = append(append([]any(nil), args...), cat.Msg(e.Fix))
	}
	return cat.Msg(e.Code, args...)
}

func unsupported(code, fix string, args ...any) error {
	return &PinWriteError{Err: ErrPinUnsupportedForm, Code: code, Args: args, Fix: fix}
}

const (
	fixPlugins = "err_pin_fix_plugins"
	fixEnable  = "err_pin_fix_enable"
	fixMethods = "err_pin_fix_methods"
)

// check refuses every layout other than: [plugins] written once as a table
// header (or absent), enable a single array of strings under it with each id
// once, and, when withMethods, [plugins.methods] written once as a table
// header (or absent) whose <id> key, if present, is a string. Line numbers
// are counted only for the error returned.
func (d *tomlDoc) check(withMethods bool, id string) error {
	if err := d.checkLegacy(); err != nil {
		return err
	}
	if err := d.checkSpellings(withMethods); err != nil {
		return err
	}
	if err := d.checkTables(withMethods); err != nil {
		return err
	}
	for _, kv := range d.kvs {
		if err := d.checkKV(kv, withMethods, id); err != nil {
			return err
		}
	}
	return d.checkEnableElems()
}

func (d *tomlDoc) checkTables(withMethods bool) error {
	for _, t := range d.tables {
		switch {
		case t.array && hasPrefixFold(t.path, "plugins") && len(t.path) == 1:
			return unsupported("err_pin_form_array_table", fixPlugins, d.line(t.keyEnd), "[plugins]")
		case hasPrefixFold(t.path, "plugins", "enable"):
			return unsupported("err_pin_form_table_header", fixEnable, d.line(t.keyEnd), "[plugins].enable")
		case withMethods && t.array && eqFold(t.path, "plugins", "methods"):
			return unsupported("err_pin_form_array_table", fixMethods, d.line(t.keyEnd), "[plugins.methods]")
		case withMethods && hasPrefixFold(t.path, "plugins", "methods") && len(t.path) > 2:
			return unsupported("err_pin_form_sub_table", fixMethods, d.line(t.keyEnd), "[plugins.methods]")
		}
	}
	return nil
}

func (d *tomlDoc) checkLegacy() error {
	for _, t := range d.tables {
		if hasPrefixFold(t.path, "plugins", "versions") {
			return ErrLegacyPluginVersions
		}
	}
	for _, kv := range d.kvs {
		if hasPrefixFold(kv.path(), "plugins", "versions") {
			return ErrLegacyPluginVersions
		}
	}
	return nil
}

func (d *tomlDoc) allPaths() [][]string {
	paths := make([][]string, 0, len(d.tables)+len(d.kvs))
	for _, t := range d.tables {
		paths = append(paths, t.path)
	}
	for _, kv := range d.kvs {
		paths = append(paths, kv.path())
	}
	return paths
}

// checkSpellings refuses two spellings of the same name ([Plugins] and
// [plugins], also through deeper headers such as [Plugins.options.a]): TOML
// keeps them apart, but the decoder folds them onto one field and keeps only
// the later one.
func (d *tomlDoc) checkSpellings(withMethods bool) error {
	names := [][]string{{"plugins"}, {"plugins", "enable"}}
	if withMethods {
		names = append(names, []string{"plugins", "methods"})
	}
	paths := d.allPaths()
	for _, name := range names {
		seen := map[string]bool{}
		var spellings []string
		for _, p := range paths {
			if !hasPrefixFold(p, name...) {
				continue
			}
			s := strings.Join(p[:len(name)], ".")
			if !seen[s] {
				seen[s] = true
				spellings = append(spellings, s)
			}
		}
		if len(spellings) > 1 {
			return unsupported("err_pin_form_spellings", "", strings.Join(name, "."), strings.Join(spellings, ", "))
		}
	}
	return nil
}

func (d *tomlDoc) checkKV(kv keyValue, withMethods bool, id string) error {
	full := kv.path()
	switch {
	case len(kv.table) == 0 && hasPrefixFold(full, "plugins"):
		return unsupported(formCode(kv, 1), fixPlugins, d.line(kv.start), "[plugins]")
	case hasPrefixFold(full, "plugins", "enable"):
		if !eqFold(kv.table, "plugins") || len(kv.key) != 1 {
			return unsupported("err_pin_form_dotted_key", fixEnable, d.line(kv.start), "[plugins].enable")
		}
		if kv.kind != unstable.Array {
			return unsupported("err_pin_form_enable_not_array", "", d.line(kv.start))
		}
	case withMethods && hasPrefixFold(full, "plugins", "methods") && !eqFold(kv.table, "plugins", "methods"):
		return unsupported(formCode(kv, 2), fixMethods, d.line(kv.start), "[plugins].methods")
	case withMethods && eqFold(kv.table, "plugins", "methods") && kv.key[0] == id:
		if len(kv.key) != 1 || kv.kind != unstable.String {
			return unsupported("err_pin_form_method_not_string", "", d.line(kv.start), id, id)
		}
	}
	return nil
}

func (d *tomlDoc) checkEnableElems() error {
	kv := d.enableKV()
	if kv == nil {
		return nil
	}
	firstAt := map[string]int{}
	for _, e := range kv.elems {
		if e.kind != unstable.String {
			return unsupported("err_pin_form_enable_not_string", "", d.line(e.start))
		}
		eid := enableEntryID(e.str)
		first, ok := firstAt[eid]
		if !ok {
			firstAt[eid] = e.start
			continue
		}
		l1, l2 := d.line(first), d.line(e.start)
		if l1 == l2 {
			return unsupported("err_pin_form_duplicate_id_line", "", eid, l1)
		}
		return unsupported("err_pin_form_duplicate_id", "", eid, l1, l2)
	}
	return nil
}

// formCode names how kv writes the table at depth n of its path: as an
// inline table when its value is one and its path stops at or above that
// table, else as a dotted key.
func formCode(kv keyValue, n int) string {
	if kv.kind == unstable.InlineTable && len(kv.path()) <= n {
		return "err_pin_form_inline_table"
	}
	return "err_pin_form_dotted_key"
}

func (d *tomlDoc) pluginsHeader() int {
	for i, t := range d.tables {
		if !t.array && eqFold(t.path, "plugins") {
			return i
		}
	}
	return -1
}

func (d *tomlDoc) enableKV() *keyValue {
	for i := range d.kvs {
		if eqFold(d.kvs[i].table, "plugins") && eqFold(d.kvs[i].key, "enable") {
			return &d.kvs[i]
		}
	}
	return nil
}

// pluginsName is the spelling the file uses for [plugins], in a header or
// a deeper header or key ([Plugins.options.x]), so added headers name the
// same table. check has refused two spellings.
func (d *tomlDoc) pluginsName() string {
	for _, p := range d.allPaths() {
		if hasPrefixFold(p, "plugins") {
			return p[0]
		}
	}
	return "plugins"
}

func (d *tomlDoc) upsertEnable(id, entry string) ([]byte, error) {
	lit := fmt.Sprintf("%q", entry)
	kv := d.enableKV()
	switch {
	case kv != nil:
		for _, e := range kv.elems {
			if enableEntryID(e.str) == id {
				return splice(d.src, e.start, e.end, lit), nil
			}
		}
		if len(kv.elems) == 0 {
			open, err := d.openBracket(*kv)
			if err != nil {
				return nil, err
			}
			return splice(d.src, open+1, open+1, lit), nil
		}
		return d.appendElem(kv.elems[len(kv.elems)-1], lit), nil
	case d.pluginsHeader() >= 0:
		return insertLinesAfter(d.src, d.tables[d.pluginsHeader()].keyEnd, formatEnableArray([]string{entry})), nil
	default:
		return appendSection(d.src, append([]string{"[" + d.pluginsName() + "]"}, formatEnableArray([]string{entry})...)), nil
	}
}

// openBracket finds the "[" of kv's array value: the parser gives arrays no
// byte range, so it is the first byte after the key, "=" and blanks.
func (d *tomlDoc) openBracket(kv keyValue) (int, error) {
	i := kv.keyEnd
	for i < kv.end && (d.src[i] == ' ' || d.src[i] == '\t' || d.src[i] == '=') {
		i++
	}
	if i >= kv.end || d.src[i] != '[' {
		return 0, verifyError(fmt.Sprintf("no [ after enable at byte %d", kv.keyEnd))
	}
	return i, nil
}

// appendElem adds lit after the array's last element. After the element come
// only blanks, comments, an optional comma and "]". When nothing but a
// comment follows the comma on its line, lit goes on a line of its own with
// the last element's indent; otherwise it follows the comma on the same line.
func (d *tomlDoc) appendElem(last arrayElem, lit string) []byte {
	src := d.src
	j := skipTrivia(src, last.end)
	p := j + 1
	if src[j] != ',' {
		src = splice(src, last.end, last.end, ",")
		p = last.end + 1
	}
	k := p
	for k < len(src) && (src[k] == ' ' || src[k] == '\t') {
		k++
	}
	if k < len(src) && src[k] == '#' {
		for k < len(src) && src[k] != '\n' && src[k] != '\r' {
			k++
		}
	}
	if k < len(src) && (src[k] == '\n' || src[k] == '\r') {
		next := k + 1
		eol := "\n"
		if src[k] == '\r' {
			next = k + 2
			eol = "\r\n"
		}
		return splice(src, next, next, indentOf(src, last.start)+lit+","+eol)
	}
	return splice(src, p, p, " "+lit)
}

// skipTrivia returns the index of the first byte at or after i that is not a
// blank, a line break or part of a comment.
func skipTrivia(src []byte, i int) int {
	for i < len(src) {
		switch src[i] {
		case ' ', '\t', '\r', '\n':
			i++
		case '#':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		default:
			return i
		}
	}
	return i
}

func indentOf(src []byte, off int) string {
	start := bytes.LastIndexByte(src[:off], '\n') + 1
	end := start
	for end < off && (src[end] == ' ' || src[end] == '\t') {
		end++
	}
	return string(src[start:end])
}

func (d *tomlDoc) upsertMethod(id, method string) []byte {
	line := strings.TrimSuffix(FormatMethodLine(id, method), "\n")
	hdr := -1
	for i, t := range d.tables {
		if !t.array && eqFold(t.path, "plugins", "methods") {
			hdr = i
			break
		}
	}
	if hdr < 0 {
		return appendSection(d.src, []string{"[" + d.pluginsName() + ".methods]", line})
	}
	after := d.tables[hdr].keyEnd
	for _, kv := range d.kvs {
		if kv.tableIdx != hdr {
			continue
		}
		if len(kv.key) == 1 && kv.key[0] == id {
			return splice(d.src, kv.start, kv.end, line)
		}
		after = kv.end
	}
	return insertLinesAfter(d.src, after, []string{line})
}

func splice(src []byte, start, end int, ins string) []byte {
	out := make([]byte, 0, len(src)-(end-start)+len(ins))
	out = append(out, src[:start]...)
	out = append(out, ins...)
	return append(out, src[end:]...)
}

// insertLinesAfter inserts lines after the line holding offset off, using
// that line's line break. At an end of file without one, it adds a line
// break first and leaves the file still without a final one.
func insertLinesAfter(src []byte, off int, lines []string) []byte {
	i := bytes.IndexByte(src[off:], '\n')
	if i < 0 {
		eol := fileEOL(src)
		return splice(src, len(src), len(src), eol+strings.Join(lines, eol))
	}
	at := off + i + 1
	eol := "\n"
	if at >= 2 && src[at-2] == '\r' {
		eol = "\r\n"
	}
	return splice(src, at, at, strings.Join(lines, eol)+eol)
}

// appendSection appends lines as a new table at end of file, after one blank
// line when the file ends with content, keeping the file's final line break
// (or its absence).
func appendSection(src []byte, lines []string) []byte {
	eol := fileEOL(src)
	hadEOL := bytes.HasSuffix(src, []byte("\n"))
	body := strings.TrimSuffix(strings.TrimSuffix(string(src), "\n"), "\r")
	var b strings.Builder
	if body != "" {
		b.WriteString(body)
		b.WriteString(eol)
		last := body[strings.LastIndexByte(body, '\n')+1:]
		if strings.TrimSpace(last) != "" {
			b.WriteString(eol)
		}
	}
	b.WriteString(strings.Join(lines, eol))
	if hadEOL {
		b.WriteString(eol)
	}
	return []byte(b.String())
}

func fileEOL(src []byte) string {
	if i := bytes.IndexByte(src, '\n'); i > 0 && src[i-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}

// verifyPinEdit decodes out and checks it equals before with only
// [plugins].enable's id element and, when method != "", [plugins.methods]
// <id> changed. before is modified.
//
// LIMIT: a NaN anywhere never DeepEquals itself, so such a file always fails; compare NaNs as equal if needed.
func verifyPinEdit(before map[string]any, out []byte, id, entry, method string) error {
	var after map[string]any
	if err := toml.Unmarshal(out, &after); err != nil {
		return verifyError(err.Error())
	}
	plugins := childTable(before, "plugins")
	enKey := foldKey(plugins, "enable")
	var list []any
	if l, ok := plugins[enKey].([]any); ok {
		list = l
	}
	replaced := false
	for i, e := range list {
		if s, ok := e.(string); ok && enableEntryID(s) == id {
			list[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		list = append(list, entry)
	}
	plugins[enKey] = list
	if method != "" {
		childTable(plugins, "methods")[id] = method
	}
	if !reflect.DeepEqual(after, before) {
		return verifyError(fmt.Sprintf("values other than [plugins].enable %q and [plugins.methods] %s changed", entry, id))
	}
	return nil
}

// childTable returns m's table under name (matched case-insensitively),
// creating it when absent.
func childTable(m map[string]any, name string) map[string]any {
	k := foldKey(m, name)
	t, ok := m[k].(map[string]any)
	if !ok {
		t = map[string]any{}
		m[k] = t
	}
	return t
}

func foldKey(m map[string]any, name string) string {
	for k := range m {
		if strings.EqualFold(k, name) {
			return k
		}
	}
	return name
}

// enableEntryID returns the plugin id of one enable-array element (everything
// before the first "=").
func enableEntryID(e string) string {
	e = strings.TrimSpace(e)
	if i := strings.IndexByte(e, '='); i >= 0 {
		return strings.TrimSpace(e[:i])
	}
	return e
}

// formatEnableArray renders the canonical multi-line enable array used when
// the file has none.
func formatEnableArray(elems []string) []string {
	out := make([]string, 0, len(elems)+2)
	out = append(out, "enable = [")
	for _, e := range elems {
		out = append(out, fmt.Sprintf("    %q,", e))
	}
	return append(out, "]")
}
