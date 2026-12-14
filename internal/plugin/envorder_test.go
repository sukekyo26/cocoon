package plugin_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/pelletier/go-toml/v2/unstable"

	"github.com/sukekyo26/cocoon/internal/plugin"
)

func TestEnvKeyOrder(t *testing.T) {
	t.Parallel()
	ba := []string{"B", "A"}
	cases := []struct {
		name string
		toml string
		want []string
	}{
		{"header", "[install]\nrequires_root = true\n\n[install.env]\nB = \"2\"\nA = \"1\"\n", ba},
		{"header-trailing-comment", "[install.env] # note\nB = \"2\"\nA = \"1\"\n", ba},
		{"header-spaced", "[ install . env ]\nB = \"2\"\nA = \"1\"\n", ba},
		{"quoted-key", "[install.env]\n\"B\" = \"2\"\n'A' = \"1\"\n", ba},
		{"inline", "[install]\nenv = { B = \"2\", A = \"1\" }\n", ba},
		{"dotted-under-install", "[install]\nenv.B = \"2\"\nenv . A = \"1\"\n", ba},
		{"dotted-top-level", "install.env.B = \"2\"\ninstall.env.A = \"1\"\n", ba},
		{"nested-inline", "install = { env = { B = \"2\", A = \"1\" } }\n", ba},
		{"crlf", "[install.env]\r\nB = \"2\"\r\nA = \"1\"\r\n", ba},
		{"upper-case-header-not-counted", "[INSTALL.ENV]\nB = \"2\"\nA = \"1\"\n", nil},
		{"mixed-case-dotted-not-counted", "[Install]\nEnv.B = \"2\"\nenv.A = \"1\"\n", nil},
		{"key-case-kept", "[install.env]\nb = \"2\"\nA = \"1\"\n", []string{"b", "A"}},
		{"case-variant-table-not-counted", "[install.env]\nA = \"1\"\n[install.ENV]\nA = \"2\"\n", []string{"A"}},
		{
			"other-env-keys-ignored",
			"[install.methods.binary]\nenv = \"z\"\n" +
				"[install.extra_versions]\napi_level = { env = \"X\", default = \"35\" }\n" +
				"[[install.list]]\nA = \"1\"\n" +
				"[install.env]\nB = \"2\"\n",
			[]string{"B"},
		},
		{"array-table-resets", "[install.env]\nB = \"2\"\n[[x]]\nA = \"1\"\n", []string{"B"}},
		{"array-table-named-install-env", "[[install.env]]\nA = \"1\"\n", nil},
		{"env-table-outside-install", "[other.env]\nA = \"1\"\n[install.env]\nB = \"2\"\n", []string{"B"}},
		{"no-env", "[install]\nrequires_root = true\n", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := plugin.EnvKeyOrder([]byte(tc.toml))
			if err != nil {
				t.Fatalf("EnvKeyOrder: %v", err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("EnvKeyOrder = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestEnvKeyOrderRejectsInvalidTOML(t *testing.T) {
	t.Parallel()
	_, err := plugin.EnvKeyOrder([]byte("[install.env\nA = \"1\"\n"))
	if _, ok := errors.AsType[*unstable.ParserError](err); !ok {
		t.Fatalf("err = %v, want *unstable.ParserError", err)
	}
}
