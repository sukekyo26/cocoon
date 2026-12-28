package shellx_test

import (
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/generate/shellx"
)

func TestShellQuote(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in, want string
	}{
		{"", "''"},
		{"hello", "hello"},
		{"hello_world", "hello_world"},
		{"path/to/file-1.0", "path/to/file-1.0"},
		{"a@b.com", "a@b.com"},
		{"100%", "100%"},
		{"hello world", "'hello world'"},
		{"with 'quote'", `'with '"'"'quote'"'"''`},
		{"$var", "'$var'"},
		{"a&b", "'a&b'"},
		{"line1\nline2", "'line1\nline2'"},
		{"#comment", "'#comment'"},
	}
	for _, tc := range cases {
		got := shellx.ShellQuote(tc.in)
		if got != tc.want {
			t.Errorf("ShellQuote(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestPosixExportValue(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, in, want string
	}{
		{"empty", "", `""`},
		{"safe word", "vim", "vim"},
		{"safe path", "path/to/file-1.0", "path/to/file-1.0"},
		{"safe email", "a@b.com", "a@b.com"},
		{"spaces", "less -R", `"less -R"`},
		// $ is preserved verbatim so the shell expands it at sourcing time.
		{"dollar var", "$HOME", `"$HOME"`},
		{"braced var", "${HOME}", `"${HOME}"`},
		{"dollar in path", "$HOME/.local", `"$HOME/.local"`},
		{"command sub", "$(whoami)", `"$(whoami)"`},
		// Backticks become \` so an accidental command substitution does not fire.
		{"backtick", "`whoami`", "\"\\`whoami\\`\""},
		{"double quote", `a"b`, `"a\"b"`},
		// Standalone \ is doubled so bash reads it back as a literal backslash.
		{"backslash mid", `a\b`, `"a\\b"`},
		{"double backslash", `a\\b`, `"a\\\\b"`},
		{"backslash before quote", `a\"b`, `"a\\\"b"`},
		{"backslash before backtick", "a\\`b", "\"a\\\\\\`b\""},
		{"trailing backslash", `foo\`, `"foo\\"`},
		// \$ stays verbatim so callers can spell a literal $ via `\$RAW`.
		{"escape dollar", `\$RAW`, `"\$RAW"`},
		{"escape dollar in path", `\$HOME/literal`, `"\$HOME/literal"`},
		{"single quote inside", "it's", `"it's"`},
		{"newline", "line1\nline2", "\"line1\nline2\""},
		{"unicode", "日本語", `"日本語"`},
		{"hash", "#comment", `"#comment"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := shellx.PosixExportValue(tc.in)
			if got != tc.want {
				t.Errorf("PosixExportValue(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestPosixExportValuePreservesDollarExpansion(t *testing.T) {
	t.Parallel()
	// Pins the doc claim "$ is left verbatim so the shell expands $VAR / ${VAR}
	// / $(cmd) when the rc file is sourced".
	cases := []string{"$HOME", "${HOME}", "$HOME/.local", "$(whoami)", "a${USER}b"}
	for _, in := range cases {
		got := shellx.PosixExportValue(in)
		if !strings.Contains(got, "$") {
			t.Errorf("PosixExportValue(%q) = %q, $ must be preserved verbatim", in, got)
		}
		if strings.Contains(got, `\$`) {
			t.Errorf("PosixExportValue(%q) = %q, $ must not be escaped", in, got)
		}
	}
}
