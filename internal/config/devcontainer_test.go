package config_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/suggest"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// TestValidate_DevcontainerKeys pins which keys of [devcontainer] are refused,
// whatever their value, and in which order.
func TestValidate_DevcontainerKeys(t *testing.T) {
	t.Parallel()
	const custom = "\n[devcontainer.customizations]\n"
	cases := []struct {
		name, extra string
		want        []string
	}{
		{name: "settings table", extra: "\n[devcontainer.customizations.settings]\n\"editor.tabSize\" = 2\n", want: []string{"devcontainer.customizations.settings"}},
		{name: "settings string", extra: custom + "settings = \"x\"\n", want: []string{"devcontainer.customizations.settings"}},
		{name: "extensions", extra: custom + "extensions = [\"a.b\"]\n", want: []string{"devcontainer.customizations.extensions"}},
		{name: "extensions empty", extra: custom + "extensions = []\n", want: []string{"devcontainer.customizations.extensions"}},
		{name: "devPort", extra: custom + "devPort = 1\n", want: []string{"devcontainer.customizations.devPort"}},
		{name: "mcp", extra: custom + "mcp = {}\n", want: []string{"devcontainer.customizations.mcp"}},
		{name: "image", extra: "\n[devcontainer]\nimage = \"node:22\"\n", want: []string{"devcontainer.image"}},
		{name: "dockerFile", extra: "\n[devcontainer]\ndockerFile = \"Dockerfile\"\n", want: []string{"devcontainer.dockerFile"}},
		{name: "build inline", extra: "\n[devcontainer]\nbuild = { dockerfile = \"Dockerfile\" }\n", want: []string{"devcontainer.build"}},
		{name: "build table without dockerfile", extra: "\n[devcontainer.build]\ntarget = \"dev\"\n", want: []string{"devcontainer.build"}},
		{
			name: "all at once",
			extra: "\n[devcontainer]\nimage = \"a\"\ndockerFile = \"b\"\nbuild = {}\n" +
				custom + "settings = {}\nmcp = {}\nextensions = []\ndevPort = 1\n",
			want: []string{
				"devcontainer.build", "devcontainer.dockerFile", "devcontainer.image",
				"devcontainer.customizations.devPort", "devcontainer.customizations.extensions",
				"devcontainer.customizations.mcp", "devcontainer.customizations.settings",
			},
		},
		{
			name: "devcontainer = false gives its own error only",
			extra: "\n[workspace]\ndevcontainer = false\n\n[devcontainer]\nimage = \"a\"\n" +
				custom + "settings = {}\n",
			want: []string{"workspace.devcontainer"},
		},
		{name: "under vscode", extra: "\n[devcontainer.customizations.vscode]\nsettings = {}\nextensions = []\ndevPort = 1\nmcp = {}\n"},
		{name: "other tools", extra: custom + "codespaces = {}\njetbrains = {}\nvscod = {}\n"},
		{name: "customizations is a string", extra: "\n[devcontainer]\ncustomizations = \"x\"\n"},
		{name: "customizations is an array of tables", extra: "\n[[devcontainer.customizations]]\nsettings = {}\n"},
		{name: "a warning does not refuse", extra: "\n[devcontainer]\nforwardPort = [1]\nrunArgs = []\nsettings = {}\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := loadWS(t, minimalWorkspace()+tc.extra)
			if len(tc.want) == 0 {
				require.NoError(t, err)
				return
			}
			var v *config.ValidationError
			require.ErrorAs(t, err, &v)
			got := make([]string, len(v.Errors))
			for i, e := range v.Errors {
				got[i] = e.LocString()
			}
			require.Equal(t, tc.want, got)
		})
	}
}

// specKeys are the properties of devContainerCommon and composeContainer in
// devContainer.base.schema.json, without "additionalProperties". Written apart
// from the list in the code, so that a key missing there fails the test.
var specKeys = []string{
	// devContainerCommon
	"$schema", "capAdd", "containerEnv", "containerUser", "customizations",
	"features", "forwardPorts", "hostRequirements", "init", "initializeCommand",
	"mounts", "name", "onCreateCommand", "otherPortsAttributes",
	"overrideFeatureInstallOrder", "portsAttributes", "postAttachCommand",
	"postCreateCommand", "postStartCommand", "privileged", "remoteEnv",
	"remoteUser", "secrets", "securityOpt", "updateContentCommand",
	"updateRemoteUserUID", "userEnvProbe", "waitFor",
	// composeContainer
	"dockerComposeFile", "overrideCommand", "runServices", "service",
	"shutdownAction", "workspaceFolder",
}

func TestDevcontainerWarnKeys_SpecKeysAreQuiet(t *testing.T) {
	t.Parallel()
	d := config.Devcontainer{}
	for _, k := range specKeys {
		d[k] = nil
	}
	sink := warn.New()
	d.WarnKeys(sink)
	require.Empty(t, sink.All())
}

// TestDevcontainerWarnKeys pins the warning of each kind of key, sorted by name.
func TestDevcontainerWarnKeys(t *testing.T) {
	t.Parallel()
	none := suggest.Hint(nil)
	want := []struct {
		code, key string
		arg       any
	}{
		{warn.DevcontainerUnknown, "additionalProperties", none},
		{warn.DevcontainerIgnored, "appPort", "[ports].forward"},
		{warn.DevcontainerMoved, "codespaces", "devcontainer.customizations.codespaces"},
		{warn.DevcontainerUnknown, "context", none},
		{warn.DevcontainerUnknown, "customization", suggest.Hint{"customizations"}},
		{warn.DevcontainerMoved, "devPort", "devcontainer.customizations.vscode.devPort"},
		{warn.DevcontainerMoved, "extensions", "devcontainer.customizations.vscode.extensions"},
		{warn.DevcontainerUnknown, "forwardPort", suggest.Hint{"forwardPorts"}},
		{warn.DevcontainerUnknown, "images", none},
		{warn.DevcontainerIgnored, "runArgs", "[container]"},
		{warn.DevcontainerMoved, "settings", "devcontainer.customizations.vscode.settings"},
		{warn.DevcontainerIgnored, "workspaceMount", "[workspace].mount_root"},
		{warn.DevcontainerUnknown, "workspaceMounts", none},
	}
	d := config.Devcontainer{}
	for _, w := range want {
		d[w.key] = nil
	}
	sink := warn.New()
	d.WarnKeys(sink)
	got := sink.All()
	require.Len(t, got, len(want))
	for i, w := range want {
		require.Equal(t, warn.LevelWarn, got[i].Level, w.key)
		require.Equal(t, w.code, got[i].Code, w.key)
		require.Len(t, got[i].Args, 2, w.key)
		require.Equal(t, w.key, got[i].Args[0])
		if hint, ok := w.arg.(suggest.Hint); ok {
			require.ElementsMatch(t, hint, got[i].Args[1], w.key)
		} else {
			require.Equal(t, w.arg, got[i].Args[1], w.key)
		}
	}
}

// TestDevcontainerKeys_Messages pins that each error says where the setting
// goes, in both languages.
func TestDevcontainerKeys_Messages(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, extra string
		want        []string
	}{
		{"image", "\n[devcontainer]\nimage = \"node:22\"\n", []string{"[container]", "image_version"}},
		{"build", "\n[devcontainer]\nbuild = {}\n", []string{"build", "[container]", "image_version", "[dockerfile]"}},
		{"dockerFile", "\n[devcontainer]\ndockerFile = \"x\"\n", []string{"dockerFile", "[container]", "image_version", "[dockerfile]"}},
		{"mcp", "\n[devcontainer.customizations.mcp]\n", []string{"[devcontainer.customizations.vscode]", "devcontainer.customizations.vscode.mcp"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var v *config.ValidationError
			require.ErrorAs(t, loadWS(t, minimalWorkspace()+tc.extra), &v)
			require.Len(t, v.Errors, 1)
			for _, cat := range []*i18n.Catalog{i18n.English(), i18n.New(i18n.LangJA)} {
				msg := v.Errors[0].Localize(cat)
				require.NotContains(t, msg, "%!")
				for _, want := range tc.want {
					require.Contains(t, msg, want)
				}
			}
		})
	}
}
