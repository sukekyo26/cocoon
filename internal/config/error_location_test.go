package config_test

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/i18n"
)

// TestValidationError_NamesLocationOnce pins that a field error is rendered
// with its location once, from the Accumulator, and that the message itself
// formats cleanly (no `%!` verbs) in both catalogs.
func TestValidationError_NamesLocationOnce(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		body   string
		wantEN string
		wantJA string
	}{
		{
			name:   "map key pattern",
			body:   pluginsTestWorkspace("[env]\n\"BAD-KEY\" = \"x\""),
			wantEN: `env.BAD-KEY: key does not match pattern "^[A-Za-z_][A-Za-z0-9_]*$"`,
			wantJA: `env.BAD-KEY: キーがパターン "^[A-Za-z_][A-Za-z0-9_]*$" に一致しません`,
		},
		{
			name:   "container env key pattern",
			body:   pluginsTestWorkspace("[container.env]\n\"BAD-KEY\" = \"x\""),
			wantEN: `container.env.BAD-KEY: key does not match pattern "^[A-Za-z_][A-Za-z0-9_]*$"`,
			wantJA: `container.env.BAD-KEY: キーがパターン "^[A-Za-z_][A-Za-z0-9_]*$" に一致しません`,
		},
		{
			name:   "skel path relative",
			body:   pluginsTestWorkspace("[[container.skel]]\nsource = \"/abs\"\ntarget = \".x\""),
			wantEN: `container.skel.0.source: "/abs" is not a relative path: drop the leading / (for example .config/tool.toml)`,
			wantJA: `container.skel.0.source: "/abs" は相対パスではありません。先頭の / を外してください（例: .config/tool.toml）`,
		},
		{
			name:   "port must be integer",
			body:   pluginsTestWorkspace("[ports]\nforward = [{ target = \"x\" }]"),
			wantEN: "ports.forward.0.target: must be an integer",
			wantJA: "ports.forward.0.target: 整数である必要があります",
		},
		{
			name:   "sidecar port long form",
			body:   pluginsTestWorkspace("[services.db]\nimage = \"redis\"\nports = [{ target = \"x\" }]"),
			wantEN: "services.db.ports.0.target: must be an integer",
			wantJA: "services.db.ports.0.target: 整数である必要があります",
		},
		{
			name:   "sidecar command type",
			body:   pluginsTestWorkspace("[services.db]\nimage = \"redis\"\ncommand = true"),
			wantEN: "services.db.command: must be a string or an array of strings (got bool)",
			wantJA: "services.db.command: 文字列または文字列の配列である必要があります (bool が指定されました)",
		},
		{
			name:   "sidecar command item type",
			body:   pluginsTestWorkspace("[services.db]\nimage = \"redis\"\ncommand = [\"sleep\", 10]"),
			wantEN: "services.db.command.1: must be a string (got int64)",
			wantJA: "services.db.command.1: 文字列である必要があります (int64 が指定されました)",
		},
		{
			name:   "sidecar healthcheck value type",
			body:   pluginsTestWorkspace("[services.db]\nimage = \"redis\"\nhealthcheck = { interval = 10:00:00 }"),
			wantEN: "services.db.healthcheck.interval: must be a string, number, boolean, array or table (got toml.LocalTime)",
			wantJA: "services.db.healthcheck.interval: 文字列・数・真偽値・配列・テーブルのいずれかである必要があります (toml.LocalTime が指定されました)",
		},
		{
			name: "options extra value unsafe",
			body: pluginsTestWorkspace("[plugins]\nenable = [\"android-sdk=14742923\"]\n\n" +
				"[plugins.options]\nandroid-sdk = { platform = \"$x\" }"),
			wantEN: `plugins.options.android-sdk.platform: contains unsafe character '$'`,
			wantJA: `plugins.options.android-sdk.platform: 安全でない文字 '$' が含まれています`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tmp := t.TempDir() + "/ws.toml"
			require.NoError(t, os.WriteFile(tmp, []byte(tc.body), 0o600))
			_, err := config.LoadWorkspace(tmp)
			var ve *config.ValidationError
			require.ErrorAs(t, err, &ve)
			for _, c := range []struct {
				cat  *i18n.Catalog
				want string
			}{{i18n.New(i18n.LangEN), tc.wantEN}, {i18n.New(i18n.LangJA), tc.wantJA}} {
				got := strings.TrimPrefix(ve.Localize(c.cat), tmp+": ")
				require.NotContains(t, got, "%!")
				require.True(t, strings.HasPrefix(got, c.want), "got  %q\nwant prefix %q", got, c.want)
			}
		})
	}
}
