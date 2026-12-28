//nolint:testpackage // white-box tests for unexported validators and prompter.
package plugincli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/huh/v2"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

func TestValidateNameInput(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		in      string
		wantErr error
	}{
		{"empty", "", errInputRequired},
		{"whitespace_only", "   \t  ", errInputRequired},
		{"normal", "GitHub CLI", nil},
		{"single_char", "x", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := validateNameInput(tc.in)
			if !errors.Is(got, tc.wantErr) {
				t.Errorf("validateNameInput(%q) = %v, want %v", tc.in, got, tc.wantErr)
			}
		})
	}
}

func TestValidateDescriptionInput(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		in      string
		wantErr error
	}{
		{"empty", "", errInputRequired},
		{"whitespace_only", "   ", errInputRequired},
		{"plain_text", "Just a description", nil},
		{"with_url_still_ok", "GitHub CLI (https://cli.github.com)", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := validateDescriptionInput(tc.in)
			if !errors.Is(got, tc.wantErr) {
				t.Errorf("validateDescriptionInput(%q) = %v, want %v", tc.in, got, tc.wantErr)
			}
		})
	}
}

func TestValidateURLInput(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		in      string
		wantErr error
	}{
		{"empty", "", errInputRequired},
		{"whitespace_only", "   ", errInputRequired},
		{"missing_scheme", "github.com/cli/cli", errInvalidURL},
		{"http_not_https", "http://example.com", errInvalidURL},
		{"contains_space", "https://example.com /a", errInvalidURL},
		{"contains_newline", "https://example.com\n", errInvalidURL},
		{"valid_https", "https://github.com/owner/repo", nil},
		{"valid_with_path", "https://www.google.com/chrome/", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := validateURLInput(tc.in)
			if !errors.Is(got, tc.wantErr) {
				t.Errorf("validateURLInput(%q) = %v, want %v", tc.in, got, tc.wantErr)
			}
		})
	}
}

func TestApplyPickedTemplate(t *testing.T) {
	t.Parallel()
	t.Run("non_empty_overwrites", func(t *testing.T) {
		t.Parallel()
		opts := &scaffoldOpts{template: tmplInstaller}
		applyPickedTemplate(opts, string(tmplBinary))
		if opts.template != tmplBinary {
			t.Errorf("template = %q, want %q", opts.template, tmplBinary)
		}
	})
	t.Run("empty_preserves_existing", func(t *testing.T) {
		t.Parallel()
		opts := &scaffoldOpts{template: tmplApt}
		applyPickedTemplate(opts, "")
		if opts.template != tmplApt {
			t.Errorf("template = %q, want %q (unchanged)", opts.template, tmplApt)
		}
	})
}

// fakePrompter is a deterministic prompter for promptMissing tests. It records
// the groups it was called with and returns onRunErr.
type fakePrompter struct {
	calls    int
	groupCnt int
	onRunErr error
}

func (f *fakePrompter) Run(groups []*huh.Group) error {
	f.calls++
	f.groupCnt = len(groups)
	return f.onRunErr
}

func TestPromptMissing_AllSetSkipsForm(t *testing.T) {
	t.Parallel()
	opts := &scaffoldOpts{
		setName:            true,
		setDescription:     true,
		setURL:             true,
		setRequiresRoot:    true,
		setVersionCapable:  true,
		setTemplate:        true,
		setWithInstallUser: true,
		template:           tmplInstaller,
	}
	p := &fakePrompter{}
	cat := i18n.New(i18n.Detect())
	if err := promptMissing(opts, cat, p); err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if p.calls != 1 {
		t.Errorf("prompter.Run called %d times, want 1 (with empty groups)", p.calls)
	}
	if p.groupCnt != 0 {
		t.Errorf("groupCnt = %d, want 0 — every setX is true so no groups should be appended", p.groupCnt)
	}
}

func TestPromptMissing_NoneSetBuildsAllGroups(t *testing.T) {
	t.Parallel()
	opts := &scaffoldOpts{template: tmplInstaller}
	p := &fakePrompter{}
	cat := i18n.New(i18n.Detect())
	if err := promptMissing(opts, cat, p); err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	const wantGroups = 7
	if p.groupCnt != wantGroups {
		t.Errorf("groupCnt = %d, want %d (name, desc, url, requires-root, version-capable, template, with-install-user)",
			p.groupCnt, wantGroups)
	}
}

func TestPromptMissing_PrompterErrorPropagates(t *testing.T) {
	t.Parallel()
	opts := &scaffoldOpts{template: tmplInstaller}
	want := errors.New("prompter exploded")
	p := &fakePrompter{onRunErr: want}
	cat := i18n.New(i18n.Detect())
	err := promptMissing(opts, cat, p)
	if !errors.Is(err, want) {
		t.Errorf("err = %v, want errors.Is(err, %q)", err, want)
	}
}

func TestPromptMissing_CanceledPropagates(t *testing.T) {
	t.Parallel()
	opts := &scaffoldOpts{template: tmplInstaller}
	p := &fakePrompter{onRunErr: clihelpers.ErrCanceled}
	cat := i18n.New(i18n.Detect())
	err := promptMissing(opts, cat, p)
	if !errors.Is(err, clihelpers.ErrCanceled) {
		t.Errorf("err = %v, want errors.Is(err, clihelpers.ErrCanceled)", err)
	}
}

// TestInstallUserPromptDescription_ContainsUsageGuidance pins down that
// the scaffold's `Also generate install_user.sh?` prompt carries a
// description explaining when the file is needed. Authors who hit the
// prompt without prior context need enough cues (root + user phrasing,
// rc-file editing, a concrete example) to make a sensible choice
// without leaving the wizard. Both EN and JA catalogs must carry the
// same guidance.
func TestInstallUserPromptDescription_ContainsUsageGuidance(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		lang i18n.Lang
		want []string
	}{
		{
			name: "en",
			lang: i18n.LangEN,
			want: []string{"requires_root", "USERNAME", "starship", "~/.bashrc"},
		},
		{
			name: "ja",
			lang: i18n.LangJA,
			want: []string{"requires_root", "USERNAME", "starship", "~/.bashrc"},
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cat := i18n.New(tc.lang)
			got := cat.Msg("plugin_scaffold_prompt_user_hook_desc")
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("description missing %q\n--- got ---\n%s", want, got)
				}
			}
		})
	}
}

func TestDirExists(t *testing.T) {
	t.Parallel()
	t.Run("existing_dir", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		got, err := dirExists(dir)
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		if !got {
			t.Errorf("dirExists(%q) = false, want true", dir)
		}
	})
	t.Run("nonexistent", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "does-not-exist")
		got, err := dirExists(path)
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		if got {
			t.Errorf("dirExists(%q) = true, want false", path)
		}
	})
	t.Run("path_is_file_not_dir", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		filePath := filepath.Join(dir, "regular-file")
		if err := os.WriteFile(filePath, []byte("hi"), 0o600); err != nil {
			t.Fatalf("write fixture: %v", err)
		}
		got, err := dirExists(filePath)
		if err == nil {
			t.Errorf("expected error when path is a file; got (exists=%v, err=nil)", got)
		}
		if !errors.Is(err, errPathNotADir) {
			t.Errorf("err = %v, want errors.Is(err, errPathNotADir)", err)
		}
	})
}

// TestHuhPrompterRunEmptyGroups pins the short-circuit: with no groups to
// show, Run returns nil without constructing a form (which would block on
// a TTY in tests).
func TestHuhPrompterRunEmptyGroups(t *testing.T) {
	t.Parallel()
	if err := (huhPrompter{}).Run(nil); err != nil {
		t.Errorf("Run(nil) = %v, want nil", err)
	}
	if err := (huhPrompter{}).Run([]*huh.Group{}); err != nil {
		t.Errorf("Run(empty slice) = %v, want nil", err)
	}
}

// TestRenderAndWrite_RenderError pins that a failing render triggers
// cleanup, returns ErrFailure (so the caller aborts the scaffold), and
// names the artifact so the failure stays diagnosable.
func TestRenderAndWrite_RenderError(t *testing.T) {
	t.Parallel()
	var cleaned bool
	_, err := renderAndWrite(t.TempDir(), "plugin.toml", 0o644,
		func() (string, error) { return "", errors.New("boom") },
		func() { cleaned = true })
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("err = %v, want ErrFailure", err)
	}
	if !strings.Contains(err.Error(), "plugin.toml") {
		t.Errorf("err should name the artifact: %v", err)
	}
	if !cleaned {
		t.Error("cleanup was not called on render error")
	}
}

// TestRenderAndWrite_WriteError pins the write-failure branch: the target
// directory does not exist, so the atomic write cannot create its temp
// file. cleanup must still run, the error must be ErrFailure, and the
// destination path must survive (fsx errors only name their temp file).
func TestRenderAndWrite_WriteError(t *testing.T) {
	t.Parallel()
	var cleaned bool
	missingDir := filepath.Join(t.TempDir(), "does-not-exist")
	_, err := renderAndWrite(missingDir, "plugin.toml", 0o644,
		func() (string, error) { return "body", nil },
		func() { cleaned = true })
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("err = %v, want ErrFailure", err)
	}
	if !strings.Contains(err.Error(), "plugin.toml") {
		t.Errorf("err should name the destination path: %v", err)
	}
	if !cleaned {
		t.Error("cleanup was not called on write error")
	}
}

// TestRenderPluginTOML_LoadsAndDeclaresUpstreamChecksum pins that every
// scaffolded plugin.toml passes plugin.Load, and that only the version-capable
// binary and archive templates (whose install scripts verify against the
// upstream checksum) declare upstream_checksum = true.
func TestRenderPluginTOML_LoadsAndDeclaresUpstreamChecksum(t *testing.T) {
	t.Parallel()
	for _, tk := range []templateKind{tmplInstaller, tmplBinary, tmplApt, tmplDnf, tmplArchive} {
		for _, capable := range []bool{false, true} {
			want := capable && (tk == tmplBinary || tk == tmplArchive)
			t.Run(fmt.Sprintf("%s/capable=%t", tk, capable), func(t *testing.T) {
				t.Parallel()
				d := scaffoldData{
					ID: "demo", Name: "Demo", Description: "Demo", URL: "https://example.com/demo",
					VersionCapable: capable, Template: tk, MethodDesc: methodDescription(tk),
				}
				out, err := renderPluginTOML(d)
				if err != nil {
					t.Fatalf("render plugin.toml: %v", err)
				}
				script, err := renderInstallSh(d)
				if err != nil {
					t.Fatalf("render install script: %v", err)
				}
				dir := t.TempDir()
				path := filepath.Join(dir, "plugin.toml")
				if err = os.WriteFile(path, []byte(out), 0o600); err != nil {
					t.Fatalf("write: %v", err)
				}
				if err = os.WriteFile(filepath.Join(dir, installScriptName(tk)), []byte(script), 0o600); err != nil {
					t.Fatalf("write: %v", err)
				}
				p, err := plugin.Load(path)
				if err != nil {
					t.Fatalf("plugin.Load: %v\n%s", err, out)
				}
				if got := p.Version.VerifiesUpstreamChecksum(); got != want {
					t.Errorf("VerifiesUpstreamChecksum = %t, want %t\n%s", got, want, out)
				}
			})
		}
	}
}

// TestScaffold_NoTerminalStops pins that plugin scaffold without
// --non-interactive and without a terminal stops before its first prompt with
// a usage error naming the flags to pass, and writes nothing.
func TestScaffold_NoTerminalStops(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	t.Setenv("HOME", t.TempDir())
	work := t.TempDir()
	t.Chdir(work)
	orig := ensurePromptable
	ensurePromptable = func(key string) error { return clihelpers.UsageErr(key) }
	t.Cleanup(func() { ensurePromptable = orig })

	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{"scaffold", "myp", "--plugins-dir", filepath.Join(work, "plugins")})
	err := cmd.Execute()
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("plugin scaffold err = %v, want ErrUsage", err)
	}
	if !strings.Contains(err.Error(), "Run cocoon plugin scaffold with --non-interactive, --name, --description and --url") {
		t.Errorf("error should name the flags to pass: %v", err)
	}
	entries, readErr := os.ReadDir(work)
	if readErr != nil {
		t.Fatalf("read work dir: %v", readErr)
	}
	if len(entries) != 0 {
		t.Errorf("scaffold should write nothing, got %v", entries)
	}
}
