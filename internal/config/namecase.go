package config

import (
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2/unstable"
)

// CheckNameCase rejects table and key names that reach a struct field of v's
// type only because go-toml matches field names case-insensitively ([CONTAINER],
// Image, [install.ENV]): TOML keeps them apart, but the decoder would fold them
// onto one field and keep the later value. Keys inside maps are user-chosen
// names and pass as written. A document that does not parse returns nil, so
// the decoder reports the syntax error. The error is a *ValidationError in the
// same "unknown fields" form as the decoder's.
func CheckNameCase(path string, data []byte, v any) error {
	w := nameCaseWalker{
		data: data, fields: map[reflect.Type]structNames{},
		lines: nil, starts: nil, misses: nil, parseErr: false,
	}
	w.walk(reflect.TypeOf(v))
	if w.parseErr || len(w.misses) == 0 {
		return nil
	}
	return &ValidationError{
		Path: path,
		Errors: []FieldError{{
			Loc:     nil,
			Code:    "",
			Args:    nil,
			Message: "unknown fields: " + strings.Join(w.misses, "\n---\n"),
		}},
	}
}

// structNames mirrors go-toml's field plan: the exact names, and the
// strings.ToLower-folded names mapped back to the exact one.
type structNames struct {
	exact map[string]reflect.Type
	fold  map[string]string
}

type nameCaseWalker struct {
	data     []byte
	lines    []string // split on the first miss, "\r" trimmed
	starts   []int    // byte offset of each line in data
	fields   map[reflect.Type]structNames
	misses   []string
	parseErr bool
}

func (w *nameCaseWalker) walk(root reflect.Type) {
	var p unstable.Parser
	p.Reset(w.data)
	table := root
	for p.NextExpression() {
		expr := p.Expression()
		switch expr.Kind {
		case unstable.Table, unstable.ArrayTable:
			table = w.keyPath(root, expr.Key())
		case unstable.KeyValue:
			w.keyValue(table, expr)
		default:
		}
	}
	w.parseErr = p.Error() != nil
}

func (w *nameCaseWalker) keyValue(t reflect.Type, kv *unstable.Node) {
	w.value(w.keyPath(t, kv.Key()), kv.Value())
}

func (w *nameCaseWalker) value(t reflect.Type, v *unstable.Node) {
	if t == nil {
		return
	}
	switch v.Kind {
	case unstable.InlineTable:
		for it := v.Children(); it.Next(); {
			w.keyValue(t, it.Node())
		}
	case unstable.Array:
		for it := v.Children(); it.Next(); {
			w.value(t, it.Node())
		}
	default:
	}
}

// keyPath follows the dotted key from t and returns the type it reaches, or
// nil where the walk stops (a scalar, an any, or a name no field folds to,
// which the decoder reports itself).
func (w *nameCaseWalker) keyPath(t reflect.Type, it unstable.Iterator) reflect.Type {
	for it.Next() {
		if t == nil {
			return nil
		}
		t = w.step(t, it.Node())
	}
	return t
}

func (w *nameCaseWalker) step(t reflect.Type, key *unstable.Node) reflect.Type {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Map:
		return t.Elem()
	case reflect.Struct:
		names := w.names(t)
		name := string(key.Data)
		if ft, ok := names.exact[name]; ok {
			return ft
		}
		want, ok := names.fold[strings.ToLower(name)]
		if !ok {
			return nil
		}
		msg := fmt.Sprintf("unknown field; names are case-sensitive: write %q", want)
		w.misses = append(w.misses, w.context(key.Raw, msg))
		return names.exact[want]
	default:
		return nil
	}
}

func (w *nameCaseWalker) names(t reflect.Type) structNames {
	if n, ok := w.fields[t]; ok {
		return n
	}
	n := structNames{exact: map[string]reflect.Type{}, fold: map[string]string{}}
	addStructNames(n, t, map[reflect.Type]bool{})
	w.fields[t] = n
	return n
}

// addStructNames follows go-toml's addFields: toml:"-" and unexported fields
// are skipped, untagged embedded structs are flattened after the regular
// fields, and the first field to claim a name wins.
func addStructNames(n structNames, t reflect.Type, visited map[reflect.Type]bool) {
	if visited[t] {
		return
	}
	visited[t] = true
	defer delete(visited, t)
	var embedded []reflect.Type
	for f := range t.Fields() {
		name, embed, ok := tomlFieldName(f)
		switch {
		case embed != nil:
			embedded = append(embedded, embed)
		case ok:
			if _, seen := n.exact[name]; !seen {
				n.exact[name] = f.Type
			}
			if _, seen := n.fold[strings.ToLower(name)]; !seen {
				n.fold[strings.ToLower(name)] = name
			}
		default:
		}
	}
	for _, ft := range embedded {
		addStructNames(n, ft, visited)
	}
}

// tomlFieldName returns the name go-toml decodes f under, or the struct type
// to flatten for an untagged embedded struct; ok is false for a skipped field.
func tomlFieldName(f reflect.StructField) (name string, embed reflect.Type, ok bool) {
	tag, tagged := f.Tag.Lookup("toml")
	if tagged && tag == "-" {
		return "", nil, false
	}
	name, _, _ = strings.Cut(tag, ",")
	if f.Anonymous {
		ft := f.Type
		if ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if ft.Kind() != reflect.Struct {
			return "", nil, false
		}
		if name == "" {
			return "", ft, false
		}
	} else if !f.IsExported() {
		return "", nil, false
	}
	if name == "" {
		name = f.Name
	}
	return name, nil, true
}

// context renders the decoder's error layout: up to 3 lines around the key
// with the key underlined and msg after it.
func (w *nameCaseWalker) context(r unstable.Range, msg string) string {
	if w.lines == nil {
		w.lines = strings.Split(string(w.data), "\n")
		w.starts = make([]int, len(w.lines))
		for i := 1; i < len(w.lines); i++ {
			w.starts[i] = w.starts[i-1] + len(w.lines[i-1]) + 1
		}
		for i, l := range w.lines {
			w.lines[i] = strings.TrimSuffix(l, "\r")
		}
	}
	lines := w.lines
	off := int(r.Offset)
	errIdx := sort.SearchInts(w.starts, off+1) - 1
	col := off - w.starts[errIdx] + 1
	const window = 3
	first := max(errIdx-window, 0)
	last := min(errIdx+window, len(lines)-1)
	for first < errIdx && lines[first] == "" {
		first++
	}
	for last > errIdx && lines[last] == "" {
		last--
	}
	width := len(strconv.Itoa(last + 1))
	var b strings.Builder
	writeLine := func(i int) {
		fmt.Fprintf(&b, "%*d|", width, i+1)
		if lines[i] != "" {
			b.WriteByte(' ')
			b.WriteString(lines[i])
		}
		b.WriteByte('\n')
	}
	for i := first; i <= errIdx; i++ {
		writeLine(i)
	}
	tildes := max(min(int(r.Length), len(lines[errIdx])-col+1), 1)
	fmt.Fprintf(&b, "%s| %s%s %s\n",
		strings.Repeat(" ", width), strings.Repeat(" ", col-1), strings.Repeat("~", tildes), msg)
	for i := errIdx + 1; i <= last; i++ {
		writeLine(i)
	}
	return strings.TrimSuffix(b.String(), "\n")
}
