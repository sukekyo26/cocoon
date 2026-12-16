package plugin_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// formCase is one cocoon.toml layout run through UpsertPinAndMethod for
// lazygit=0.44.1 (and method, when set). want is the exact file afterwards;
// wantErr instead means the call must fail with that sentinel, wantNameCase
// with config.CheckNameCase's error naming that fix, and wantGen with the
// error cocoon gen's decode gives for the file, in English and Japanese;
// either way the file must stay byte-for-byte unchanged.
type formCase struct {
	name         string
	seed         string
	method       string
	want         string
	wantErr      error
	wantNameCase string
	wantGen      bool
}

func runFormCases(t *testing.T, cases []formCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "cocoon.toml")
			if err := os.WriteFile(path, []byte(tc.seed), 0o600); err != nil {
				t.Fatalf("seed: %v", err)
			}
			err := plugin.UpsertPinAndMethod(path, "lazygit", "=0.44.1", tc.method)
			got, rerr := os.ReadFile(path) //nolint:gosec // tmp path under t.TempDir
			if rerr != nil {
				t.Fatalf("read: %v", rerr)
			}
			if tc.wantErr != nil || tc.wantNameCase != "" || tc.wantGen {
				if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				if tc.wantNameCase != "" {
					if _, ok := errors.AsType[*config.ValidationError](err); !ok || !strings.Contains(err.Error(), tc.wantNameCase) {
						t.Fatalf("err = %v, want a *config.ValidationError naming %s", err, tc.wantNameCase)
					}
				}
				if tc.wantGen {
					assertGenDecodeError(t, path, []byte(tc.seed), err)
				}
				if string(got) != tc.seed {
					t.Errorf("file changed despite refusal\n--- got ---\n%q\n--- seed ---\n%q", got, tc.seed)
				}
				return
			}
			if err != nil {
				t.Fatalf("UpsertPinAndMethod: %v", err)
			}
			if string(got) != tc.want {
				t.Errorf("mismatch\n--- got ---\n%q\n--- want ---\n%q", got, tc.want)
			}
			var v map[string]any
			if uerr := toml.Unmarshal(got, &v); uerr != nil {
				t.Errorf("result is not valid TOML: %v", uerr)
			}
		})
	}
}

// assertGenDecodeError checks err is the *config.ValidationError cocoon gen's
// decode gives for body, rendered the same in English and Japanese.
func assertGenDecodeError(t *testing.T, path string, body []byte, err error) {
	t.Helper()
	got, ok := errors.AsType[*config.ValidationError](err)
	if !ok {
		t.Fatalf("err = %v (%T), want a *config.ValidationError", err, err)
	}
	want := config.StrictUnmarshal(path, body, &config.Workspace{})
	if want == nil {
		t.Fatalf("gen's decode accepts the file; the case does not test a refusal")
	}
	for _, cat := range []*i18n.Catalog{i18n.English(), i18n.New(i18n.LangJA)} {
		w, _ := errors.AsType[*config.ValidationError](want)
		if g, ww := got.Localize(cat), w.Localize(cat); g != ww {
			t.Errorf("err = %q, want gen's %q", g, ww)
		}
	}
}

// TestUpsertPinEnableForms pins how --write treats each way TOML can write
// [plugins].enable: a [plugins] table header is rewritten element by element
// (comments, order and layout kept), and every other form is refused.
func TestUpsertPinEnableForms(t *testing.T) {
	t.Parallel()
	runFormCases(t, []formCase{
		{name: "header_single_line", seed: "[plugins]\nenable = [\"lazygit\"]\n", want: "[plugins]\nenable = [\"lazygit=0.44.1\"]\n"},
		{
			name: "comments_in_array_kept",
			seed: "[plugins]\nenable = [\n    \"lazygit\", # keep\n    # \"go\",\n]\n",
			want: "[plugins]\nenable = [\n    \"lazygit=0.44.1\", # keep\n    # \"go\",\n]\n",
		},
		{
			name: "bracket_in_comment",
			seed: "[plugins]\nenable = [\n    \"lazygit\", # see [docs]\n    \"jq\",\n]\n",
			want: "[plugins]\nenable = [\n    \"lazygit=0.44.1\", # see [docs]\n    \"jq\",\n]\n",
		},
		{name: "literal_string_kept", seed: "[plugins]\nenable = ['jq', \"lazygit\"]\n", want: "[plugins]\nenable = ['jq', \"lazygit=0.44.1\"]\n"},
		{name: "multiline_string_element", seed: "[plugins]\nenable = [\"\"\"lazygit\"\"\", \"jq\"]\n", want: "[plugins]\nenable = [\"lazygit=0.44.1\", \"jq\"]\n"},
		{name: "header_with_spaces", seed: "[ plugins ]\nenable = [\"lazygit\"]\n", want: "[ plugins ]\nenable = [\"lazygit=0.44.1\"]\n"},
		{name: "header_quoted", seed: "[\"plugins\"]\nenable = [\"lazygit\"]\n", want: "[\"plugins\"]\nenable = [\"lazygit=0.44.1\"]\n"},
		{name: "key_quoted", seed: "[plugins]\n\"enable\" = [\"lazygit\"]\n", want: "[plugins]\n\"enable\" = [\"lazygit=0.44.1\"]\n"},
		{name: "empty_array", seed: "[plugins]\nenable = []\n", want: "[plugins]\nenable = [\"lazygit=0.44.1\"]\n"},
		{name: "trailing_comments_kept", seed: "[plugins] # mine\nenable = [\"lazygit\"] # trailing\n", want: "[plugins] # mine\nenable = [\"lazygit=0.44.1\"] # trailing\n"},
		{
			name: "super_table_after_sub_table",
			seed: "[plugins.methods]\nlazygit = \"binary\"\n\n[plugins]\nenable = [\"lazygit\"]\n",
			want: "[plugins.methods]\nlazygit = \"binary\"\n\n[plugins]\nenable = [\"lazygit=0.44.1\"]\n",
		},
		{
			name: "crlf_insert",
			seed: "[plugins]\r\nenable = [\r\n    \"jq\",\r\n]\r\n",
			want: "[plugins]\r\nenable = [\r\n    \"jq\",\r\n    \"lazygit=0.44.1\",\r\n]\r\n",
		},
		{
			name: "bracket_on_last_element_line",
			seed: "[plugins]\noptions = {}\nenable = [\n  \"jq\",\n  \"lazygit\"]\n",
			want: "[plugins]\noptions = {}\nenable = [\n  \"jq\",\n  \"lazygit=0.44.1\"]\n",
		},
		{
			name: "no_plugins_table",
			seed: "[container]\nimage = \"ubuntu\"\n",
			want: "[container]\nimage = \"ubuntu\"\n\n[plugins]\nenable = [\n    \"lazygit=0.44.1\",\n]\n",
		},
		{
			name: "plugins_without_enable",
			seed: "[plugins]\nmethods = { }\n",
			want: "[plugins]\nenable = [\n    \"lazygit=0.44.1\",\n]\nmethods = { }\n",
		},
		{name: "refuse_upper_case_names", seed: "[Plugins]\nEnable = [\"lazygit\"]\n", wantNameCase: `write "plugins"`},
		{
			name: "header_at_eof_without_newline",
			seed: "[container]\nimage = \"u\"\n[plugins]",
			want: "[container]\nimage = \"u\"\n[plugins]\nenable = [\n    \"lazygit=0.44.1\",\n]",
		},
		{
			name: "append_after_comma_and_comment",
			seed: "[plugins]\nenable = [\n  \"jq\", # c\n]\n",
			want: "[plugins]\nenable = [\n  \"jq\", # c\n  \"lazygit=0.44.1\",\n]\n",
		},
		{
			name: "append_without_comma",
			seed: "[plugins]\nenable = [\n  \"jq\" # c\n]\n",
			want: "[plugins]\nenable = [\n  \"jq\", # c\n  \"lazygit=0.44.1\",\n]\n",
		},
		{name: "append_single_line", seed: "[plugins]\nenable = [\"jq\"] # t\n", want: "[plugins]\nenable = [\"jq\", \"lazygit=0.44.1\"] # t\n"},
		{
			name: "append_bracket_on_last_line",
			seed: "[plugins]\nenable = [\n  \"a\",\n  \"jq\"]\n",
			want: "[plugins]\nenable = [\n  \"a\",\n  \"jq\", \"lazygit=0.44.1\"]\n",
		},
		{
			name: "append_to_empty_array_with_comment",
			seed: "[plugins]\nenable = [\n  # \"go\",\n]\n",
			want: "[plugins]\nenable = [\"lazygit=0.44.1\"\n  # \"go\",\n]\n",
		},
		{
			name: "append_comma_on_next_line",
			seed: "[plugins]\nenable = [\n  \"jq\"\n  ,\n]\n",
			want: "[plugins]\nenable = [\n  \"jq\"\n  ,\n  \"lazygit=0.44.1\",\n]\n",
		},
		{
			name: "append_comma_and_bracket_on_next_line",
			seed: "[plugins]\nenable = [\n  \"jq\"\n  ,]\n",
			want: "[plugins]\nenable = [\n  \"jq\"\n  , \"lazygit=0.44.1\"]\n",
		},
		{name: "empty_array_comment_after_bracket", seed: "[plugins]\nenable = [ # c\n]\n", want: "[plugins]\nenable = [\"lazygit=0.44.1\" # c\n]\n"},
		{
			name: "methods_inline_untouched_without_method",
			seed: "[plugins]\nenable = [\"lazygit\"]\nmethods = { lazygit = \"binary\" }\n",
			want: "[plugins]\nenable = [\"lazygit=0.44.1\"]\nmethods = { lazygit = \"binary\" }\n",
		},
		{name: "refuse_inline_plugins", seed: "plugins = { enable = [\"lazygit\"] }\n", wantErr: plugin.ErrPinUnsupportedForm},
		{name: "refuse_dotted_plugins", seed: "plugins.enable = [\"lazygit\"]\n", wantErr: plugin.ErrPinUnsupportedForm},
		{
			name:    "refuse_dotted_plugins_with_methods_header",
			seed:    "plugins.enable = [\"lazygit\"]\n\n[plugins.methods]\nlazygit = \"binary\"\n",
			wantErr: plugin.ErrPinUnsupportedForm,
		},
		{name: "refuse_array_table", seed: "[[plugins]]\nenable = [\"lazygit\"]\n", wantGen: true},
		{name: "refuse_enable_sub_table", seed: "[plugins]\n\n[plugins.enable]\nx = \"lazygit\"\n", wantGen: true},
		{name: "refuse_enable_not_array", seed: "[plugins]\nenable = \"lazygit\"\n", wantGen: true},
		{name: "refuse_non_string_element", seed: "[plugins]\nenable = [\"lazygit\", 1]\n", wantGen: true},
		{name: "refuse_duplicate_id", seed: "[plugins]\nenable = [\"lazygit\", \"lazygit=0.40.0\"]\n", wantErr: plugin.ErrPinUnsupportedForm},
		{name: "refuse_two_spellings_of_plugins", seed: "[Plugins]\nenable = [\"jq\"]\n\n[plugins]\nenable = [\"lazygit\"]\n", wantNameCase: `write "plugins"`},
		{name: "refuse_two_spellings_of_enable", seed: "[plugins]\nenable = [\"jq\"]\nEnable = [\"lazygit\"]\n", wantNameCase: `write "enable"`},
		{name: "refuse_invalid_toml", seed: "[plugins]\nenable = [\"lazygit\"\n", wantGen: true},
		{name: "refuse_table_defined_twice", seed: "[plugins]\nenable = [\"lazygit\"]\n\n[plugins]\nenable = [\"jq\"]\n", wantGen: true},
		{name: "refuse_bom", seed: "\xef\xbb\xbf[plugins]\nenable = [\"lazygit\"]\n", wantGen: true},
		{name: "refuse_legacy_versions_inline", seed: "[plugins]\nenable = [\"go\"]\nversions = { go = \"=1.22.5\" }\n", wantGen: true},
		{
			name:         "refuse_upper_case_deeper_header",
			seed:         "[Plugins.options.x]\na = \"1\"\n",
			wantNameCase: `write "plugins"`,
		},
		{
			name:         "refuse_upper_case_methods_without_method",
			seed:         "[plugins]\nenable = [\"lazygit\"]\n\n[plugins.Methods.x]\na = \"1\"\n",
			wantNameCase: `write "methods"`,
		},
		{
			name:         "refuse_two_spellings_in_deeper_headers",
			seed:         "[Plugins.options.a]\nx = \"1\"\n\n[plugins.options.b]\nx = \"1\"\n",
			wantNameCase: `write "plugins"`,
		},
		{
			// LIMIT in verifyPinEdit: nan never equals itself, so the read-back
			// refuses the file. Pins that the read-back runs on every write.
			name:    "read_back_refuses_nan",
			seed:    "[plugins]\nenable = [\"lazygit\"]\n\n[plugins.options]\nlazygit = { x = nan }\n",
			wantErr: plugin.ErrPinWriteVerify,
		},
		{name: "refuse_legacy_versions_dotted", seed: "[plugins]\nenable = [\"go\"]\nversions.go = \"=1.22.5\"\n", wantGen: true},
		// Versions is toml:"-", so CheckNameCase leaves it to the decoder,
		// which refuses it as an unknown field, as gen does.
		{name: "refuse_upper_case_versions", seed: "[plugins]\nenable = [\"lazygit\"]\n\n[plugins.Versions]\ngo = \"=1.22.5\"\n", wantGen: true},
	})
}

// TestUpsertPinMethodForms is the [plugins].methods half: --method rewrites a
// [plugins.methods] table header (keeping comments) and refuses every other
// form.
func TestUpsertPinMethodForms(t *testing.T) {
	t.Parallel()
	const enable = "[plugins]\nenable = [\"lazygit\"]\n\n"
	const pinned = "[plugins]\nenable = [\"lazygit=0.44.1\"]\n\n"
	runFormCases(t, []formCase{
		{name: "header_replace", method: "binary", seed: enable + "[plugins.methods]\nlazygit = \"gh\"\n", want: pinned + "[plugins.methods]\nlazygit = \"binary\"\n"},
		{name: "trailing_comment_kept", method: "binary", seed: enable + "[plugins.methods]\nlazygit = \"gh\" # chosen\n", want: pinned + "[plugins.methods]\nlazygit = \"binary\" # chosen\n"},
		{name: "absent", method: "binary", seed: "[plugins]\nenable = [\"lazygit\"]\n", want: "[plugins]\nenable = [\"lazygit=0.44.1\"]\n\n[plugins.methods]\nlazygit = \"binary\"\n"},
		{name: "other_id_only", method: "binary", seed: enable + "[plugins.methods]\njq = \"binary\"\n", want: pinned + "[plugins.methods]\njq = \"binary\"\nlazygit = \"binary\"\n"},
		{
			name: "empty_header_before_options", method: "binary",
			seed: enable + "[plugins.methods]\n\n[plugins.options.lazygit]\nx = \"1\"\n",
			want: pinned + "[plugins.methods]\nlazygit = \"binary\"\n\n[plugins.options.lazygit]\nx = \"1\"\n",
		},
		{name: "key_quoted", method: "binary", seed: enable + "[plugins.methods]\n\"lazygit\" = \"gh\"\n", want: pinned + "[plugins.methods]\nlazygit = \"binary\"\n"},
		{name: "header_with_spaces", method: "binary", seed: enable + "[ plugins.methods ]\nlazygit = \"gh\"\n", want: pinned + "[ plugins.methods ]\nlazygit = \"binary\"\n"},
		{
			name: "after_multiline_string_at_eof", method: "binary",
			seed: enable + "[plugins.methods]\njq = \"\"\"binary\"\"\"",
			want: pinned + "[plugins.methods]\njq = \"\"\"binary\"\"\"\nlazygit = \"binary\"",
		},
		{name: "refuse_upper_case_plugins", method: "binary", seed: "[Plugins]\nenable = [\"lazygit\"]\n", wantNameCase: `write "plugins"`},
		{name: "refuse_upper_case_methods_header_only", method: "binary", seed: "[Plugins.methods]\njq = \"binary\"\n", wantNameCase: `write "plugins"`},
		{name: "refuse_upper_case_options_header_only", method: "binary", seed: "[Plugins.options.x]\na = \"1\"\n", wantNameCase: `write "plugins"`},
		{name: "refuse_deeper_methods_header", method: "binary", seed: enable + "[plugins.Methods.x]\na = \"1\"\n", wantNameCase: `write "methods"`},
		{name: "refuse_inline", method: "binary", seed: "[plugins]\nenable = [\"lazygit\"]\nmethods = { lazygit = \"binary\" }\n", wantErr: plugin.ErrPinUnsupportedForm},
		{name: "refuse_dotted", method: "binary", seed: "[plugins]\nenable = [\"lazygit\"]\nmethods.lazygit = \"binary\"\n", wantErr: plugin.ErrPinUnsupportedForm},
		{name: "refuse_dotted_other_id", method: "binary", seed: "[plugins]\nenable = [\"lazygit\"]\nmethods.jq = \"binary\"\n", wantErr: plugin.ErrPinUnsupportedForm},
		{name: "refuse_root_dotted", method: "binary", seed: "plugins.enable = [\"lazygit\"]\nplugins.methods.lazygit = \"binary\"\n", wantErr: plugin.ErrPinUnsupportedForm},
		{
			name: "refuse_inline_plugins", method: "binary",
			seed:    "plugins = { enable = [\"lazygit\"], methods = { lazygit = \"binary\" } }\n",
			wantErr: plugin.ErrPinUnsupportedForm,
		},
		{name: "refuse_array_table", method: "binary", seed: enable + "[[plugins.methods]]\nlazygit = \"binary\"\n", wantGen: true},
		{name: "refuse_sub_table", method: "binary", seed: enable + "[plugins.methods.lazygit]\nx = \"binary\"\n", wantGen: true},
		{name: "refuse_value_not_string", method: "binary", seed: enable + "[plugins.methods]\nlazygit = 1\n", wantGen: true},
	})
}
