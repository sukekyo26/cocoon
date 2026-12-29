//nolint:testpackage // exercises unexported path-fix formatters and field builders.
package initcli

import (
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/i18n"
)

// TestImageDescNamesEveryPluginProvidingImage keeps the init_desc_image
// sentence about disabled plugins in step with the ProvidesPlugin of
// config.SupportedImages, because that sentence names the images by hand.
func TestImageDescNamesEveryPluginProvidingImage(t *testing.T) {
	t.Parallel()
	for _, lang := range []i18n.Lang{i18n.LangEN, i18n.LangJA} {
		desc := i18n.New(lang).Msg("init_desc_image")
		var pluginSentences []string
		for _, s := range strings.FieldsFunc(desc, func(r rune) bool { return r == '.' || r == '。' }) {
			if strings.Contains(s, "cocoon") {
				pluginSentences = append(pluginSentences, s)
			}
		}
		if len(pluginSentences) != 1 {
			t.Fatalf("%v: want exactly one sentence mentioning the cocoon plugin, got %q", lang, pluginSentences)
		}
		for _, image := range config.SupportedImages {
			if image.ProvidesPlugin != "" && !strings.Contains(pluginSentences[0], image.Name) {
				t.Errorf("%v: %q does not name image %q, which provides a plugin", lang, pluginSentences[0], image.Name)
			}
		}
	}
}

// TestImageVersionDescMatchesTheScreen keeps init_desc_image_version_static to
// what selectOrInputField does: Tab submits, and other tags go in the last row.
func TestImageVersionDescMatchesTheScreen(t *testing.T) {
	t.Parallel()
	for _, lang := range []i18n.Lang{i18n.LangEN, i18n.LangJA} {
		cat := i18n.New(lang)
		desc := cat.Msg("init_desc_image_version_static")
		if row := cat.Msg("init_option_other_manual_input"); !strings.Contains(desc, row) {
			t.Errorf("%v: %q does not name the row %q", lang, desc, row)
		}
		if strings.Contains(desc, "Tab") {
			t.Errorf("%v: %q offers Tab, which submits the current row", lang, desc)
		}
	}
}

// TestJapaneseConfirmDescNamesTheButton keeps the descriptions that tell which
// button to pick to the label the button has.
func TestJapaneseConfirmDescNamesTheButton(t *testing.T) {
	t.Parallel()
	cat := i18n.New(i18n.LangJA)
	button := "「" + cat.Msg("init_confirm_yes") + "」"
	for _, key := range []string{"init_desc_devcontainer", "init_desc_certificates"} {
		if desc := cat.Msg(key); !strings.Contains(desc, button) {
			t.Errorf("%s: %q does not name the button %s", key, desc, button)
		}
	}
}

// TestSudoDescRecommendsOnlyNoneForUntrustedCode pins the advice of
// init_desc_sudo: code in the container can read the password of password mode.
func TestSudoDescRecommendsOnlyNoneForUntrustedCode(t *testing.T) {
	t.Parallel()
	for _, lang := range []i18n.Lang{i18n.LangEN, i18n.LangJA} {
		desc := i18n.New(lang).Msg("init_desc_sudo")
		sentences := strings.FieldsFunc(desc, func(r rune) bool { return r == '.' || r == '。' })
		advice := sentences[len(sentences)-1]
		if !strings.Contains(advice, "AI") || !strings.Contains(advice, "none") || strings.Contains(advice, "password") {
			t.Errorf("%v: the last sentence must recommend only none for AI agents, got %q", lang, advice)
		}
	}
}

// TestFormatPathFixEntries pins the [container.shell.env] preview layout:
// a 2-space indent, keys left-padded to the widest entry, and the value
// quoted with %q. Empty input yields an empty string (no header line).
func TestFormatPathFixEntries(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		entries []pathFixEnvEntry
		want    string
	}{
		{name: "empty", entries: nil, want: ""},
		{
			name:    "single entry needs no padding",
			entries: []pathFixEnvEntry{{Key: "PATH", Value: "$HOME/.local/bin:$PATH"}},
			want:    `  PATH = "$HOME/.local/bin:$PATH"`,
		},
		{
			name: "multi aligns keys to the widest",
			entries: []pathFixEnvEntry{
				{Key: "NPM_CONFIG_PREFIX", Value: "$HOME/.npm-global"},
				{Key: "PATH", Value: "$HOME/.npm-global/bin:$PATH"},
			},
			// PATH (4) is padded to NPM_CONFIG_PREFIX's width (17) → 13 spaces.
			want: "  NPM_CONFIG_PREFIX = \"$HOME/.npm-global\"\n" +
				"  PATH" + strings.Repeat(" ", 13) + " = \"$HOME/.npm-global/bin:$PATH\"",
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := formatPathFixEntries(tc.entries); got != tc.want {
				t.Errorf("formatPathFixEntries:\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}

// TestFormatPathFixVolumes mirrors TestFormatPathFixEntries for the
// [volumes] section so the two preview blocks line up visually.
func TestFormatPathFixVolumes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		volumes []pathFixVolume
		want    string
	}{
		{name: "empty", volumes: nil, want: ""},
		{
			name:    "single entry needs no padding",
			volumes: []pathFixVolume{{Name: "go", Path: "/home/${USERNAME}/go"}},
			want:    `  go = "/home/${USERNAME}/go"`,
		},
		{
			name: "multi aligns names to the widest",
			volumes: []pathFixVolume{
				{Name: "npm-global", Path: "/home/${USERNAME}/.npm-global"},
				{Name: "npm", Path: "/home/${USERNAME}/.npm"},
			},
			// npm (3) is padded to npm-global's width (10) → 7 spaces.
			want: "  npm-global = \"/home/${USERNAME}/.npm-global\"\n" +
				"  npm" + strings.Repeat(" ", 7) + " = \"/home/${USERNAME}/.npm\"",
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := formatPathFixVolumes(tc.volumes); got != tc.want {
				t.Errorf("formatPathFixVolumes:\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}

// TestFormatPathFixPreview covers both structural branches: an image with
// volumes emits the [volumes] block after the two env tables, while an
// image without volumes (python's shape) omits it entirely.
func TestFormatPathFixPreview(t *testing.T) {
	t.Parallel()

	t.Run("with volumes", func(t *testing.T) {
		t.Parallel()
		fix := imagePathFix{
			Entries: []pathFixEnvEntry{{Key: "PATH", Value: "$HOME/go/bin:$PATH"}},
			ContainerEnv: []pathFixEnvEntry{
				{Key: "GOPATH", Value: "/home/${USERNAME}/go"},
				{Key: "PATH", Value: "$PATH:/home/${USERNAME}/go/bin"},
			},
			Volumes: []pathFixVolume{{Name: "go", Path: "/home/${USERNAME}/go"}},
			Command: "go install <pkg>@latest",
		}
		want := "  [container.shell.env]\n" +
			`  PATH = "$HOME/go/bin:$PATH"` +
			"\n\n  [container.env]\n" +
			`  GOPATH = "/home/${USERNAME}/go"` + "\n" +
			`  PATH   = "$PATH:/home/${USERNAME}/go/bin"` +
			"\n\n  [volumes]\n" +
			`  go = "/home/${USERNAME}/go"`
		if got := formatPathFixPreview(fix); got != want {
			t.Errorf("formatPathFixPreview (with volumes):\n got %q\nwant %q", got, want)
		}
	})

	t.Run("without volumes omits the [volumes] block", func(t *testing.T) {
		t.Parallel()
		fix := imagePathFix{
			Entries:      []pathFixEnvEntry{{Key: "PATH", Value: "$HOME/.local/bin:$PATH"}},
			ContainerEnv: []pathFixEnvEntry{{Key: "PATH", Value: "$PATH:/home/${USERNAME}/.local/bin"}},
			Volumes:      nil,
			Command:      "pip install --user <pkg>",
		}
		got := formatPathFixPreview(fix)
		want := "  [container.shell.env]\n" + `  PATH = "$HOME/.local/bin:$PATH"` +
			"\n\n  [container.env]\n" + `  PATH = "$PATH:/home/${USERNAME}/.local/bin"`
		if got != want {
			t.Errorf("formatPathFixPreview (no volumes):\n got %q\nwant %q", got, want)
		}
		if strings.Contains(got, "[volumes]") {
			t.Errorf("preview emitted a [volumes] block for a volume-less fix: %q", got)
		}
	})
}

// TestValidateSudoPassword pins the prompt's accept/reject contract: a blank
// or whitespace-only value is rejected as empty, a value containing a newline
// or carriage return is rejected as multiline (the entrypoint reads only the first
// .env.local line), and an ordinary single-line value — including the `:`/`=`
// chars the entrypoint tolerates — is accepted. The returned message distinguishes
// the two rejection reasons.
func TestValidateSudoPassword(t *testing.T) {
	t.Parallel()
	cat := i18n.New(i18n.LangEN)
	empty := cat.Msg("init_err_sudo_password_empty")
	multiline := cat.Msg("init_err_sudo_password_multiline")
	cases := []struct {
		name    string
		input   string
		wantMsg string // "" = accept (nil error)
	}{
		{"valid simple", "s3cr3t", ""},
		{"valid with colon and equals", "p@ss:w=rd/x", ""},
		{"valid with internal spaces", "two words", ""},
		{"empty", "", empty},
		{"spaces only", "   ", empty},
		{"newline only trims to empty", "\n", empty},
		{"embedded LF", "line1\nline2", multiline},
		{"trailing LF", "pw\n", multiline},
		{"leading LF with content", "\npw", multiline},
		{"internal CR", "pw\rmore", multiline},
		{"CRLF with content", "pw\r\n", multiline},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateSudoPassword(cat, tc.input)
			switch {
			case tc.wantMsg == "":
				if err != nil {
					t.Errorf("validateSudoPassword(%q) = %v, want nil", tc.input, err)
				}
			case err == nil:
				t.Errorf("validateSudoPassword(%q) = nil, want %q", tc.input, tc.wantMsg)
			case err.Error() != tc.wantMsg:
				t.Errorf("validateSudoPassword(%q) = %q, want %q", tc.input, err.Error(), tc.wantMsg)
			}
		})
	}
}

// TestImagePathFixConfirm_BuildsForFixImages is a construction smoke test:
// huh.Confirm exposes no stable getter for its title/description, so this
// only confirms the builder returns a non-nil field for every fixable
// image. It also exercises formatPathFixPreview (spliced into the
// description) for both the with-volumes and volume-less shapes.
func TestImagePathFixConfirm_BuildsForFixImages(t *testing.T) {
	t.Parallel()
	cat := i18n.New(i18n.LangEN)
	for _, image := range []string{"node", "python", "golang", "rust"} {
		image := image
		t.Run(image, func(t *testing.T) {
			t.Parallel()
			var target bool
			if c := imagePathFixConfirm(cat, image, &target); c == nil {
				t.Fatalf("imagePathFixConfirm(%q) returned nil", image)
			}
		})
	}
}
