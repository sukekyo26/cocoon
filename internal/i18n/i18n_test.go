package i18n_test

import (
	"testing"

	"github.com/sukekyo26/cocoon/internal/i18n"
)

func TestDetect(t *testing.T) {
	cases := []struct {
		name string
		envs map[string]string
		want i18n.Lang
	}{
		{name: "default_en", envs: map[string]string{}, want: i18n.LangEN},
		{name: "cocoon_lang_ja", envs: map[string]string{"COCOON_LANG": "ja"}, want: i18n.LangJA},
		{name: "cocoon_lang_en", envs: map[string]string{"COCOON_LANG": "en"}, want: i18n.LangEN},
		{name: "cocoon_lang_over_lang", envs: map[string]string{"COCOON_LANG": "en", "LANG": "ja_JP.UTF-8"}, want: i18n.LangEN},
		{name: "cocoon_lang_unknown_falls_through", envs: map[string]string{"COCOON_LANG": "fr", "LANG": "ja_JP.UTF-8"}, want: i18n.LangJA},
		{name: "workspace_lang_ignored", envs: map[string]string{"WORKSPACE_LANG": "ja"}, want: i18n.LangEN},
		{name: "lc_all_ja", envs: map[string]string{"LC_ALL": "ja_JP.UTF-8"}, want: i18n.LangJA},
		{name: "lang_ja", envs: map[string]string{"LANG": "ja_JP.UTF-8"}, want: i18n.LangJA},
		{name: "lang_en", envs: map[string]string{"LANG": "en_US.UTF-8"}, want: i18n.LangEN},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Cannot t.Parallel() here because t.Setenv requires non-parallel.
			for _, k := range []string{"COCOON_LANG", "WORKSPACE_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
				t.Setenv(k, "")
			}
			for k, v := range tc.envs {
				t.Setenv(k, v)
			}
			if got := i18n.Detect(); got != tc.want {
				t.Fatalf("Detect() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCatalogMsg(t *testing.T) {
	t.Parallel()
	en := i18n.New(i18n.LangEN)
	ja := i18n.New(i18n.LangJA)

	if got := en.Msg("init_prompt_image"); got != "Base image" {
		t.Fatalf("EN init_prompt_image: %q", got)
	}
	if got := ja.Msg("init_prompt_image"); got != "ベースイメージ" {
		t.Fatalf("JA init_prompt_image: %q", got)
	}
	// Format args.
	if got := en.Msg("plugin_scaffold_dir_exists", "my-tool"); got != "my-tool already exists; pass --force to overwrite" {
		t.Fatalf("EN plugin_scaffold_dir_exists: %q", got)
	}
	// Missing key falls back to the key string itself.
	if got := en.Msg("__missing__"); got != "__missing__" {
		t.Fatalf("missing key fallback: %q", got)
	}
}
