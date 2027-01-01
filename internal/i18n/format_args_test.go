//nolint:testpackage // reads the private `messages` map.
package i18n

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The checks below compare every message with the values its callers pass, by
// reading the source: the values travel as []any, so go vet cannot.
//
// LIMIT: two verbs of the same kind swapped in one language (%s and %s) pass;
// the source does not say which value is which.
// LIMIT: a value of the wrong type for its verb (%d given a string) passes;
// catching it needs go/types.
// LIMIT: for the keys in uncountedMessages, only the message is checked; when
// the code there passes another number of values, update the entry by hand.

// uncounted is the args of a keyUse whose values the source does not show.
const uncounted = -1

// keyUse is one place in the source that names a message.
type keyUse struct {
	pos  token.Position
	key  string
	args int
}

// uncountedMessages are the messages with placeholders whose values
// scanKeyUses cannot count, and how many values the code passes.
var uncountedMessages = []struct {
	where string
	args  int
	keys  []string
}{
	{"config.ContainerPathProblem, config.RelPathProblem: callers add the path", 1, []string{
		"err_field_container_path_absolute",
		"err_field_container_path_charset",
		"err_field_container_path_dot_segment",
		"err_field_container_path_empty_segment",
		"err_field_rel_path_absolute",
		"err_field_rel_path_charset",
		"err_field_rel_path_dot_segment",
		"err_field_rel_path_empty",
		"err_field_rel_path_empty_segment",
	}},
	{"config.strictMarks: splitDecodeWindow adds the names to offer", 1, []string{
		"err_toml_mark_missing_table",
		"err_toml_mark_unknown_field",
	}},
	{"plugin.NotDirectoryError: picks the key", 3, []string{
		"err_plugin_entry_dir",
		"err_plugin_entry_enable",
		"err_plugin_entry_hides_builtin",
		"err_plugin_entry_hides_user",
	}},
	{"plugin.formCode: checkKV adds the line, the table and the fix", 3, []string{
		"err_pin_form_dotted_key",
		"err_pin_form_inline_table",
	}},
	{"plugin.checkEnableElems: the fix stands between the key and the values", 2, []string{
		"err_pin_form_duplicate_id_line",
	}},
	{"plugin.checkEnableElems: the fix stands between the key and the values", 3, []string{
		"err_pin_form_duplicate_id",
	}},
	{"codeworkspace.FileError.Localize: has the key in a field", 1, []string{
		"code_workspace_bad_folder",
		"code_workspace_syntax",
	}},
	{"gen.folderCandidates: picks the key first", 1, []string{
		"gen_workspace_holds_project",
		"gen_workspace_this_project",
	}},
	{"gen.entryLabel: picks the key first", 2, []string{
		"gen_workspace_folder_at",
		"gen_workspace_folder_missing",
	}},
	{"compose.checkSkelEntry: picks the key first", 3, []string{
		"err_mount_skel_hidden",
		"err_mount_skel_hidden_npmrc",
	}},
	{"compose.clashError: adds the owner", 2, []string{
		"err_volume_key_clash",
		"err_volume_name_clash",
	}},
	{"dockerfile.warnMissingChecksum: passes args...", 5, []string{
		"info_pin_upstream_checksum",
		"warn_pin_no_verify",
	}},
	{"generate.UserOverrideHintArgs: returns the values", 3, []string{
		"lock_user_override_hint",
	}},
	{"fsx.PathError.Localize: builds the key from the kind", 3, []string{
		"path_kind_broken_link",
		"path_kind_is_dir",
		"path_kind_link_loop",
		"path_kind_link_through_file",
		"path_kind_missing",
		"path_kind_not_dir",
		"path_kind_not_regular",
		"path_kind_other",
		"path_kind_read_only",
		"path_kind_too_long",
		"path_kind_unreadable",
		"path_kind_unsearchable",
		"path_kind_unwritable",
	}},
	{"fsx.PathError.Localize: builds the key from the op", 1, []string{
		"path_so_make",
		"path_so_read",
		"path_so_remove",
		"path_so_write",
	}},
	{"fsx.PathError.Localize: builds the key from the op", 2, []string{
		"path_so_make_at",
		"path_so_read_at",
		"path_so_remove_at",
		"path_so_write_at",
	}},
}

// TestMessagePlaceholdersMatchInBothLanguages pins that the n-th value is
// written with the same verb in English and Japanese. The order in the
// sentence may differ when the placeholders are numbered (%[2]s).
func TestMessagePlaceholdersMatchInBothLanguages(t *testing.T) {
	t.Parallel()
	for key, en := range messages[LangEN] {
		ja, ok := messages[LangJA][key]
		if !ok {
			continue // TestUserFacingKeyParityInBothLanguages reports it.
		}
		if e, j := placeholders(en), placeholders(ja); !maps.Equal(e, j) {
			t.Errorf("%s: en and ja format their values differently (value index:verb): en %v, ja %v", key, e, j)
		}
	}
}

// TestMessageArgsMatchPlaceholders pins that every message gets the values its
// placeholders need: either the source shows how many are passed, or the
// message is in uncountedMessages.
func TestMessageArgsMatchPlaceholders(t *testing.T) {
	t.Parallel()
	fset, files, consts := parseSources(t)
	uses := scanKeyUses(fset, files, consts, messages[LangEN])
	if len(uses) == 0 {
		t.Fatal("no message key found in the source; check the paths in parseSources")
	}
	used := make(map[string]bool)
	needEntry := make(map[string]string)
	for _, u := range uses {
		used[u.key] = true
		if u.args == uncounted {
			needEntry[u.key] = u.pos.String()
			continue
		}
		checkArgs(t, u.pos.String(), u.key, u.args)
	}
	for key := range messages[LangEN] {
		if !used[key] {
			needEntry[key] = "no place in the source names it; the key is built, or the message is unused"
		}
	}
	maps.DeleteFunc(needEntry, func(key, _ string) bool { return len(placeholders(messages[LangEN][key])) == 0 })

	listed := make(map[string]bool)
	for _, g := range uncountedMessages {
		for _, key := range g.keys {
			listed[key] = true
			if _, ok := needEntry[key]; !ok {
				t.Errorf("%s: remove it from uncountedMessages; its values are counted now, or it takes none", key)
				continue
			}
			checkArgs(t, g.where, key, g.args)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(needEntry)) {
		if !listed[key] {
			t.Errorf("%s: cannot count the values passed (%s); pass them right after the key, "+
				"add the helper to valuesFollowKey, or list the key in uncountedMessages", key, needEntry[key])
		}
	}
}

func checkArgs(t *testing.T, where, key string, args int) {
	t.Helper()
	for _, lang := range []Lang{LangEN, LangJA} {
		if tmpl := messages[lang][key]; !takesArgs(tmpl, args) {
			t.Errorf("%s: %s (%s) does not fit the %d value(s) passed: %q", where, key, lang, args, tmpl)
		}
	}
}

// probe is a value that records the verbs it is formatted with.
type probe struct {
	index int
	verbs map[int]string
}

func (p probe) Format(_ fmt.State, verb rune) { p.verbs[p.index] += string(verb) }

// formatProbes formats tmpl with n probes and returns the text and the verbs
// by value index.
func formatProbes(tmpl string, n int) (string, map[int]string) {
	verbs := make(map[int]string)
	args := make([]any, n)
	for i := range args {
		args[i] = probe{index: i, verbs: verbs}
	}
	return fmt.Sprintf(tmpl, args...), verbs
}

// placeholders returns the verbs tmpl writes each value with, by value index.
func placeholders(tmpl string) map[int]string {
	const maxArgs = 16
	for n := 0; ; n++ {
		out, verbs := formatProbes(tmpl, n)
		if n == maxArgs || !strings.Contains(out, "(MISSING)") && !strings.Contains(out, "(BADINDEX)") {
			return verbs
		}
	}
}

// takesArgs reports whether Catalog.Msg renders tmpl cleanly with n values.
// With none it returns tmpl as it is, so no placeholder or %% may be left.
func takesArgs(tmpl string, n int) bool {
	if n == 0 {
		return len(placeholders(tmpl)) == 0 && !strings.Contains(tmpl, "%%")
	}
	out, _ := formatProbes(tmpl, n)
	return !strings.Contains(out, "%!")
}

// parseSources parses the non-test Go files that can name a message. Left out
// are the message tables and internal/warn/codes.go, which only declares keys:
// its constants are resolved where they are used.
func parseSources(t *testing.T) (*token.FileSet, []*ast.File, map[string]string) {
	t.Helper()
	fset := token.NewFileSet()
	var files []*ast.File
	consts := make(map[string]string)
	for _, root := range []string{"../../cmd", "../../internal"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") ||
				strings.HasPrefix(d.Name(), "messages_") {
				return nil
			}
			f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			maps.Copy(consts, stringConsts(f))
			if !strings.HasSuffix(filepath.ToSlash(path), "internal/warn/codes.go") {
				files = append(files, f)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return fset, files, consts
}

// stringConsts returns the string literals f gives to names in const and var
// declarations, by name.
func stringConsts(f *ast.File) map[string]string {
	consts := make(map[string]string)
	ast.Inspect(f, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for i, v := range spec.Values {
			if s, isString := stringLit(v); isString {
				consts[spec.Names[i].Name] = s
			}
		}
		return true
	})
	return consts
}

func stringLit(n ast.Node) (string, bool) {
	lit, ok := n.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

// scanKeyUses finds every place in files that names a key of table, as a
// literal or by a constant of consts, and counts the values passed with it.
func scanKeyUses(fset *token.FileSet, files []*ast.File, consts, table map[string]string) []keyUse {
	var uses []keyUse
	for _, f := range files {
		var path []ast.Node // from the file down to the node visited
		ast.Inspect(f, func(n ast.Node) bool {
			if n == nil {
				path = path[:len(path)-1]
				return true
			}
			path = append(path, n)
			key, ok := stringLit(n)
			if id, isIdent := n.(*ast.Ident); isIdent {
				key, ok = consts[id.Name]
			}
			if _, isKey := table[key]; !ok || !isKey {
				return true
			}
			up := path
			if sel, isSel := parent(up).(*ast.SelectorExpr); isSel && sel.Sel == n {
				up = up[:len(up)-1] // warn.PortSkip: the selector is the key
			}
			if _, isDecl := parent(up).(*ast.ValueSpec); !isDecl {
				uses = append(uses, keyUse{pos: fset.Position(n.Pos()), key: key, args: countArgs(up)})
			}
			return true
		})
	}
	return uses
}

func parent(path []ast.Node) ast.Node {
	if len(path) < 2 {
		return nil
	}
	return path[len(path)-2]
}

// valuesFollowKey are the functions that take the key and then its values.
var valuesFollowKey = []string{
	"Msg",
	"UsageErr", "OutOfDateErr", "FailureErr", "UsageWrap", "FailureWrap", "L",
	"Warn", "Info", "Reason",
	"decodeError", "fieldError", "invalid", "window",
}

// countArgs returns how many values are passed with the key at the end of
// path, or uncounted.
func countArgs(path []ast.Node) int {
	key := path[len(path)-1]
	switch p := parent(path).(type) {
	case *ast.CallExpr:
		return countCallArgs(p, key, path)
	case *ast.ReturnStmt: // return "key", []any{…}
		if i := indexNode(p.Results, key); i >= 0 && i+1 < len(p.Results) {
			return countList(p.Results[i+1])
		}
	case *ast.KeyValueExpr: // T{Code: "key", Args: []any{…}}
		if lit, ok := parent(path[:len(path)-1]).(*ast.CompositeLit); ok && isIdent(p.Key, "Code") {
			for _, elt := range lit.Elts {
				if kv, isKV := elt.(*ast.KeyValueExpr); isKV && isIdent(kv.Key, "Args") {
					return countList(kv.Value)
				}
			}
		}
	}
	return uncounted
}

func countCallArgs(call *ast.CallExpr, key ast.Node, path []ast.Node) int {
	i := indexNode(call.Args, key)
	if i < 0 || call.Ellipsis.IsValid() {
		return uncounted
	}
	name := funcName(call)
	if name == "AddCode" {
		return countList(call.Args[i+1])
	}
	if !slices.Contains(valuesFollowKey, name) {
		return uncounted
	}
	n := len(call.Args) - i - 1
	// fmt.Sprintf(cat.Msg("key"), …) formats the message outside Msg.
	outer, ok := parent(path[:len(path)-1]).(*ast.CallExpr)
	if n == 0 && name == "Msg" && ok && funcName(outer) == "Sprintf" && outer.Args[0] == call {
		if outer.Ellipsis.IsValid() {
			return uncounted
		}
		return len(outer.Args) - 1
	}
	return n
}

// countList returns the length of a []any{…} literal, 0 for nil, or uncounted.
func countList(e ast.Expr) int {
	if isIdent(e, "nil") {
		return 0
	}
	if lit, ok := e.(*ast.CompositeLit); ok {
		if _, isArray := lit.Type.(*ast.ArrayType); isArray {
			return len(lit.Elts)
		}
	}
	return uncounted
}

func indexNode(exprs []ast.Expr, n ast.Node) int {
	return slices.IndexFunc(exprs, func(e ast.Expr) bool { return e == n })
}

func isIdent(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

func funcName(call *ast.CallExpr) string {
	switch f := call.Fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

func TestScanKeyUses(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, body string
		want       []int
	}{
		{"msg", `cat.Msg("k", a, b)`, []int{2}},
		{"msg_no_values", `cat.Msg("k")`, []int{0}},
		{"key_after_other_args", `UsageWrap(err, "k", a)`, []int{1}},
		{"constant", `warn.Reason(pkg.Key, a)`, []int{1}},
		{"local_constant", `sink.Warn(Key, a, b, c)`, []int{3}},
		{"sprintf_outside", `fmt.Sprintf(cat.Msg("k"), a, b)`, []int{2}},
		{"nested_in_values", `UsageErr("k", L("k", a, b))`, []int{1, 2}},
		{"add_code", `a.AddCode("k", []any{x, y}, "loc")`, []int{2}},
		{"add_code_nil", `a.AddCode("k", nil, "loc")`, []int{0}},
		{"return_list", `func() (string, []any) { return "k", []any{a} }()`, []int{1}},
		{"code_args_fields", `f(T{Code: "k", Args: []any{a, b}})`, []int{2}},
		{"spread", `cat.Msg("k", args...)`, []int{uncounted}},
		{"spread_outside", `fmt.Sprintf(cat.Msg("k"), args...)`, []int{uncounted}},
		{"unknown_function", `helper("k", a)`, []int{uncounted}},
		{"add_code_variable", `a.AddCode("k", args, "loc")`, []int{uncounted}},
		{"return_key_only", `func() string { return "k" }()`, []int{uncounted}},
		{"variable", `func() { code := "k"; use(code) }()`, []int{uncounted}},
		{"code_without_args", `f(T{Code: "k"})`, []int{uncounted}},
		{"other_string", `cat.Msg("other", a)`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fset := token.NewFileSet()
			src := "package p\n\nconst Key = \"k\"\n\nfunc _() { " + tc.body + " }\n"
			f, err := parser.ParseFile(fset, "p.go", src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			var got []int
			for _, u := range scanKeyUses(fset, []*ast.File{f}, stringConsts(f), map[string]string{"k": ""}) {
				got = append(got, u.args)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("values counted in %s = %v, want %v", tc.body, got, tc.want)
			}
		})
	}
}

func TestTakesArgs(t *testing.T) {
	t.Parallel()
	cases := []struct {
		tmpl string
		n    int
		want bool
	}{
		{"plain", 0, true},
		{"plain", 1, false},
		{"%s and %q", 2, true},
		{"%s and %q", 1, false},
		{"%s and %q", 3, false},
		{"%s", 0, false},
		{"100%%", 0, false},
		{"%d%%", 1, true},
		{"%[2]s of %[1]q", 2, true},
		{"%[2]s of %[1]q", 1, false},
		{"%[2]s", 4, true}, // fmt reports no extra value when they are numbered
	}
	for _, tc := range cases {
		if got := takesArgs(tc.tmpl, tc.n); got != tc.want {
			t.Errorf("takesArgs(%q, %d) = %v, want %v", tc.tmpl, tc.n, got, tc.want)
		}
	}
}

func TestPlaceholdersGoByValueNotByOrder(t *testing.T) {
	t.Parallel()
	numbered := placeholders("%[2]s hides %[1]q")
	if want := map[int]string{0: "q", 1: "s"}; !maps.Equal(numbered, want) {
		t.Errorf("placeholders = %v, want %v", numbered, want)
	}
	if swapped := placeholders("%s hides %q"); maps.Equal(numbered, swapped) {
		t.Errorf("placeholders of the unnumbered order = %v, want another than the numbered one", swapped)
	}
}
