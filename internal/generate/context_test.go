package generate_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

//go:fix inline
func ptr[T any](v T) *T { return new(v) }

// TestPluginVersionOverrides_NeverNil pins the documented "never returns nil"
// contract on the nil-WS path and the nil-Versions-map path (a Workspace built
// without config.LoadWorkspace leaves Plugins.Versions nil).
func TestPluginVersionOverrides_NeverNil(t *testing.T) {
	t.Parallel()
	if got := (&generate.WorkspaceContext{}).PluginVersionOverrides(); got == nil {
		t.Error("nil WS: PluginVersionOverrides returned nil, want non-nil")
	}
	if got := (&generate.WorkspaceContext{WS: &config.Workspace{}}).PluginVersionOverrides(); got == nil {
		t.Error("nil Versions map: PluginVersionOverrides returned nil, want non-nil")
	}
}

func TestWorkspaceContext_NilSafe(t *testing.T) {
	t.Parallel()
	c := &generate.WorkspaceContext{}
	if got := c.EnabledPlugins(); got == nil || len(got) != 0 {
		t.Errorf("EnabledPlugins should be empty non-nil slice, got %v", got)
	}
	if c.ServiceName() != "dev" {
		t.Errorf("ServiceName = %q, want \"dev\"", c.ServiceName())
	}
	if c.Username() != "developer" {
		t.Errorf("Username = %q, want \"developer\"", c.Username())
	}
	if got := c.ComposeForwardPorts(); got != nil {
		t.Errorf("ComposeForwardPorts should be nil, got %v", got)
	}
	if got := c.DevcontainerForwardPorts(); got != nil {
		t.Errorf("DevcontainerForwardPorts should be nil when [ports] is absent, got %v", got)
	}
	if c.Resources() != nil {
		t.Error("Resources should be nil")
	}
	if c.LocaleLang() != "" {
		t.Error("LocaleLang should be empty")
	}
	if c.LocaleTimezone() != "" {
		t.Error("LocaleTimezone should be empty")
	}
	if got := c.UserEnv(); len(got) != 0 {
		t.Errorf("UserEnv = %v, want empty", got)
	}
	if got := c.Mounts(); got == nil || len(got) != 0 {
		t.Errorf("Mounts should be empty non-nil slice, got %v", got)
	}
	if got := c.CustomVolumes(); len(got) != 0 {
		t.Errorf("CustomVolumes = %v, want empty", got)
	}
	if got := c.AptExtraPackages(); got == nil || len(got) != 0 {
		t.Errorf("AptExtraPackages should be empty non-nil slice, got %v", got)
	}
	if c.DockerfilePreUserSetup() != "" {
		t.Error("DockerfilePreUserSetup should be empty")
	}
	if c.DockerfilePostPlugins() != "" {
		t.Error("DockerfilePostPlugins should be empty")
	}
	if got := c.PluginVersionOverrides(); len(got) != 0 {
		t.Errorf("PluginVersionOverrides = %v, want empty", got)
	}
	if got := c.Sidecars(); len(got) != 0 {
		t.Errorf("Sidecars = %v, want empty", got)
	}
	if got := c.SidecarNames(); len(got) != 0 {
		t.Errorf("SidecarNames = %v, want empty", got)
	}
	if got := c.DevcontainerOverrides(); len(got) != 0 {
		t.Errorf("DevcontainerOverrides = %v, want empty", got)
	}
}

func TestWorkspaceContext_PopulatedAccessors(t *testing.T) {
	t.Parallel()
	ws := &config.Workspace{
		Container: config.ContainerSpec{
			ServiceName: "myapp", Username: "alice", Image: "ubuntu", ImageVersion: "24.04",
			Resources: &config.Resources{Memory: new("8g")},
		},
		Plugins: config.PluginsSpec{
			Enable: []string{"go", "node"},
			Versions: map[string]config.PluginVersionOverride{
				"go": {Pin: "1.22.0"},
			},
		},
		Ports: &config.PortsSpec{Forward: []any{
			"8080:8080",
			"127.0.0.1:9090:9090/tcp",
			map[string]any{"target": int64(5432), "mode": "host"},
			"3000-3005:3000-3005",
		}},
		Apt:     &config.AptSpec{Packages: []string{"jq", "curl"}},
		Volumes: map[string]string{"cache": "/var/cache"},
		Env:     map[string]string{"FOO": "bar", "BAZ": "qux"},
		Mounts: []config.Mount{
			{Source: "/host", Target: "/cont", Readonly: false},
		},
		Locale: &config.LocaleSpec{
			Lang:     new("ja_JP.UTF-8"),
			Timezone: new("Asia/Tokyo"),
		},
		Dockerfile: &config.DockerfileSpec{
			PreUserSetup: new("RUN echo pre"),
			PostPlugins:  new("RUN echo post"),
		},
		Services: map[string]config.SidecarService{
			"db":    {Image: "postgres"},
			"cache": {Image: "redis"},
		},
		Devcontainer: config.Devcontainer{"customizations": map[string]any{}},
	}
	c := &generate.WorkspaceContext{WS: ws}

	if got := c.EnabledPlugins(); strings.Join(got, ",") != "go,node" {
		t.Errorf("EnabledPlugins = %v", got)
	}
	if c.ServiceName() != "myapp" {
		t.Errorf("ServiceName = %q", c.ServiceName())
	}
	if c.Username() != "alice" {
		t.Errorf("Username = %q", c.Username())
	}
	if got := c.ComposeForwardPorts(); len(got) != 4 {
		t.Errorf("ComposeForwardPorts len = %d, want 4 (got %v)", len(got), got)
	} else {
		if got[0].Short != "8080:8080" {
			t.Errorf("[0].Short = %q", got[0].Short)
		}
		if !got[2].IsLong() {
			t.Errorf("[2] should be long form")
		}
		if got[2].Long["target"] != 5432 || got[2].Long["mode"] != "host" {
			t.Errorf("[2].Long = %v", got[2].Long)
		}
	}
	// Devcontainer must skip the host-mode entry and the port range, keeping
	// only the two single-port entries (8080, 9090).
	if got := c.DevcontainerForwardPorts(); len(got) != 2 || got[0] != 8080 || got[1] != 9090 {
		t.Errorf("DevcontainerForwardPorts = %v, want [8080 9090]", got)
	}
	if r := c.Resources(); r == nil || r.Memory == nil || *r.Memory != "8g" {
		t.Errorf("Resources = %+v", r)
	}
	if c.LocaleLang() != "ja_JP.UTF-8" {
		t.Errorf("LocaleLang = %q", c.LocaleLang())
	}
	if c.LocaleTimezone() != "Asia/Tokyo" {
		t.Errorf("LocaleTimezone = %q", c.LocaleTimezone())
	}
	if got := c.UserEnv(); got["FOO"] != "bar" || got["BAZ"] != "qux" {
		t.Errorf("UserEnv = %v", got)
	}
	if got := c.Mounts(); len(got) != 1 || got[0].Source != "/host" {
		t.Errorf("Mounts = %v", got)
	}
	if got := c.CustomVolumes(); got["cache"] != "/var/cache" {
		t.Errorf("CustomVolumes = %v", got)
	}
	if got := c.AptExtraPackages(); strings.Join(got, ",") != "jq,curl" {
		t.Errorf("AptExtraPackages = %v", got)
	}
	if c.DockerfilePreUserSetup() != "RUN echo pre" {
		t.Errorf("DockerfilePreUserSetup = %q", c.DockerfilePreUserSetup())
	}
	if c.DockerfilePostPlugins() != "RUN echo post" {
		t.Errorf("DockerfilePostPlugins = %q", c.DockerfilePostPlugins())
	}
	if got := c.PluginVersionOverrides(); got["go"].Pin != "1.22.0" {
		t.Errorf("PluginVersionOverrides = %+v", got)
	}
	if got := c.Sidecars(); len(got) != 2 {
		t.Errorf("Sidecars = %v", got)
	}
	if got := c.SidecarNames(); strings.Join(got, ",") != "cache,db" {
		t.Errorf("SidecarNames = %v, want sorted [cache db]", got)
	}
	got := c.DevcontainerOverrides()
	if _, ok := got["customizations"]; !ok {
		t.Errorf("DevcontainerOverrides missing customizations: %v", got)
	}
}

func TestWorkspaceContext_ExpandUsername(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"placeholder", "/home/${USERNAME}/a", "/home/alice/a"},
		{"twice", "/home/${USERNAME}/${USERNAME}", "/home/alice/alice"},
		{"bare_form_kept", "/home/$USERNAME/a", "/home/$USERNAME/a"},
		{"default_form_kept", "/home/${USERNAME:-x}/a", "/home/${USERNAME:-x}/a"},
		{"none", "/data", "/data"},
		{"empty", "", ""},
	}
	c := &generate.WorkspaceContext{WS: &config.Workspace{Container: config.ContainerSpec{Username: "alice"}}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := c.ExpandUsername(tc.in); got != tc.want {
				t.Errorf("ExpandUsername(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestWorkspaceContext_ResolveLocale(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		lang         *string
		wantGenList  string
		wantLang     string
		wantLanguage string
	}{
		{"unset", nil, "en_US.UTF-8", "en_US.UTF-8", "en_US:en"},
		{"en_US.UTF-8", new("en_US.UTF-8"), "en_US.UTF-8", "en_US.UTF-8", "en_US:en"},
		{"ja_JP.UTF-8", new("ja_JP.UTF-8"), "en_US.UTF-8 ja_JP.UTF-8", "ja_JP.UTF-8", "ja_JP:en"},
		{"no_dot", new("ja_JP"), "en_US.UTF-8 ja_JP", "ja_JP", "ja_JP:en"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := &config.Workspace{}
			if tc.lang != nil {
				ws.Locale = &config.LocaleSpec{Lang: tc.lang}
			}
			c := &generate.WorkspaceContext{WS: ws}
			gen, lang, language := c.ResolveLocale()
			if gen != tc.wantGenList || lang != tc.wantLang || language != tc.wantLanguage {
				t.Errorf("got (%q,%q,%q), want (%q,%q,%q)",
					gen, lang, language, tc.wantGenList, tc.wantLang, tc.wantLanguage)
			}
		})
	}
}

func TestWorkspaceContext_LocaleSedScript(t *testing.T) {
	t.Parallel()
	t.Run("valid", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name string
			lang *string
			want string
		}{
			{
				"unset",
				nil,
				`-e 's|^# *(en_US\.UTF-8 UTF-8)$|\1|'`,
			},
			{
				"en_US.UTF-8",
				new("en_US.UTF-8"),
				`-e 's|^# *(en_US\.UTF-8 UTF-8)$|\1|'`,
			},
			{
				"ja_JP.UTF-8",
				new("ja_JP.UTF-8"),
				`-e 's|^# *(en_US\.UTF-8 UTF-8)$|\1|' -e 's|^# *(ja_JP\.UTF-8 UTF-8)$|\1|'`,
			},
			{
				"no_dot",
				new("ja_JP"),
				`-e 's|^# *(en_US\.UTF-8 UTF-8)$|\1|' -e 's|^# *(ja_JP UTF-8)$|\1|'`,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				ws := &config.Workspace{}
				if tc.lang != nil {
					ws.Locale = &config.LocaleSpec{Lang: tc.lang}
				}
				c := &generate.WorkspaceContext{WS: ws}
				got, err := c.LocaleSedScript()
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if got != tc.want {
					t.Errorf("got %q\nwant %q", got, tc.want)
				}
			})
		}
	})
	t.Run("invalid", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name string
			lang string
		}{
			{"pipe", "ja_JP|evil"},
			{"semicolon", "ja_JP;rm"},
			{"command_subst", "$(whoami)"},
			{"slash", "ja_JP/UTF-8"},
			{"backtick", "ja_JP`x`"},
			{"single_quote", "ja_JP'evil"},
			{"non_ascii", "日本語"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				ws := &config.Workspace{Locale: &config.LocaleSpec{Lang: new(tc.lang)}}
				c := &generate.WorkspaceContext{WS: ws}
				got, err := c.LocaleSedScript()
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				if !errors.Is(err, generate.ErrInvalidLocale) {
					t.Errorf("err = %v, want wrap of ErrInvalidLocale", err)
				}
				if got != "" {
					t.Errorf("got = %q, want empty on error", got)
				}
			})
		}
	})
}

func TestWorkspaceContext_BuildEnvironment(t *testing.T) {
	t.Parallel()
	t.Run("inserts_TZ_when_locale_set", func(t *testing.T) {
		t.Parallel()
		ws := &config.Workspace{
			Container: config.ContainerSpec{ServiceName: "svc"},
			Locale:    &config.LocaleSpec{Timezone: new("Asia/Tokyo")},
			Env:       map[string]string{"FOO": "bar"},
		}
		c := &generate.WorkspaceContext{WS: ws}
		got := c.BuildEnvironment()
		if got[0] != "CONTAINER_SERVICE_NAME=svc" {
			t.Errorf("got[0] = %q", got[0])
		}
		joined := strings.Join(got, ",")
		if !strings.Contains(joined, "TZ=Asia/Tokyo") {
			t.Errorf("missing [locale] TZ: %v", got)
		}
		if !strings.Contains(joined, "FOO=bar") {
			t.Errorf("missing user env: %v", got)
		}
	})
	t.Run("service_name_then_sorted_env_then_TZ", func(t *testing.T) {
		t.Parallel()
		ws := &config.Workspace{
			Container: config.ContainerSpec{ServiceName: "svc"},
			Locale:    &config.LocaleSpec{Timezone: new("Asia/Tokyo")},
			Env:       map[string]string{"ZED": "1", "FOO": "bar"},
		}
		got := (&generate.WorkspaceContext{WS: ws}).BuildEnvironment()
		want := []string{"CONTAINER_SERVICE_NAME=svc", "FOO=bar", "ZED=1", "TZ=Asia/Tokyo"}
		if !slices.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})
	t.Run("no_timezone_no_TZ", func(t *testing.T) {
		t.Parallel()
		ws := &config.Workspace{
			Container: config.ContainerSpec{ServiceName: "svc"},
			Locale:    &config.LocaleSpec{Lang: new("ja_JP.UTF-8")},
			Env:       map[string]string{"FOO": "bar"},
		}
		got := (&generate.WorkspaceContext{WS: ws}).BuildEnvironment()
		want := []string{"CONTAINER_SERVICE_NAME=svc", "FOO=bar"}
		if !slices.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})
}

func TestWorkspaceContext_HomeFileMounts(t *testing.T) {
	t.Parallel()
	t.Run("nil_when_unset", func(t *testing.T) {
		t.Parallel()
		c := &generate.WorkspaceContext{WS: &config.Workspace{}}
		if got := c.HomeFileMounts(); got != nil {
			t.Errorf("expected nil, got %v", got)
		}
	})
	t.Run("emits_home_interpolation", func(t *testing.T) {
		t.Parallel()
		ws := &config.Workspace{
			HomeFiles: &config.HomeFilesSpec{
				Files: []string{".claude.json", ".gemini/oauth_creds.json"},
			},
		}
		c := &generate.WorkspaceContext{WS: ws}
		got := c.HomeFileMounts()
		if len(got) != 2 {
			t.Fatalf("expected 2 mounts, got %d", len(got))
		}
		const prefix = "${HOME:?HOME must be set on the host}"
		if got[0].Source != prefix+"/.claude.json" {
			t.Errorf("source[0] = %q, want %q", got[0].Source, prefix+"/.claude.json")
		}
		if got[0].Target != "/home/${USERNAME}/.claude.json" {
			t.Errorf("target[0] = %q", got[0].Target)
		}
		if got[1].Source != prefix+"/.gemini/oauth_creds.json" {
			t.Errorf("source[1] = %q", got[1].Source)
		}
		if got[1].Readonly {
			t.Error("home_files mounts must be RW")
		}
	})
	t.Run("preserves_order", func(t *testing.T) {
		t.Parallel()
		ws := &config.Workspace{
			HomeFiles: &config.HomeFilesSpec{
				Files: []string{".z", ".a", "deep/nested/file.json"},
			},
		}
		c := &generate.WorkspaceContext{WS: ws}
		got := c.HomeFileMounts()
		if len(got) != 3 {
			t.Fatalf("expected 3 mounts, got %d", len(got))
		}
		for i, want := range []string{".z", ".a", "deep/nested/file.json"} {
			if !strings.HasSuffix(got[i].Source, "/"+want) {
				t.Errorf("got[%d].Source = %q, want suffix /%s", i, got[i].Source, want)
			}
			if got[i].Target != "/home/${USERNAME}/"+want {
				t.Errorf("got[%d].Target = %q", i, got[i].Target)
			}
		}
	})
}

func TestWorkspaceContext_GroupAdd(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		groupAdd []string
		want     []string
		devices  []string
	}{
		{"empty", nil, []string{}, []string{}},
		{"single", []string{"audio"}, []string{"audio"}, []string{}},
		{"name-and-gid", []string{"audio", "992"}, []string{"audio", "992"}, []string{}},
		{"only-devices", []string{"device:/dev/kvm"}, []string{}, []string{"/dev/kvm"}},
		{
			"mixed",
			[]string{"device:/dev/kvm", "audio", "device:/dev/dri/renderD128/", "992"},
			[]string{"audio", "992"},
			[]string{"/dev/kvm", "/dev/dri/renderD128"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := &config.Workspace{}
			ws.Container.GroupAdd = tc.groupAdd
			c := &generate.WorkspaceContext{WS: ws}
			got := c.GroupAdd()
			if got == nil {
				t.Fatal("GroupAdd must never return nil")
			}
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Errorf("GroupAdd() = %v, want %v", got, tc.want)
			}
			if dev := c.GroupAddDevices(); dev == nil || !slices.Equal(dev, tc.devices) {
				t.Errorf("GroupAddDevices() = %#v, want %v", dev, tc.devices)
			}
		})
	}
}

func TestWorkspaceContext_DevicesIPCGpus(t *testing.T) {
	t.Parallel()
	ws := &config.Workspace{}
	ws.Container.Devices = []string{"/dev/dri:/dev/dri"}
	ws.Container.IPC = new("host")
	ws.Container.Gpus = new("all")
	c := &generate.WorkspaceContext{WS: ws}
	if got := c.Devices(); len(got) != 1 || got[0] != "/dev/dri:/dev/dri" {
		t.Errorf("Devices() = %v", got)
	}
	if c.IPC() != "host" {
		t.Errorf("IPC() = %q, want host", c.IPC())
	}
	if c.Gpus() != "all" {
		t.Errorf("Gpus() = %q, want all", c.Gpus())
	}

	empty := &generate.WorkspaceContext{WS: &config.Workspace{}}
	if got := empty.Devices(); got == nil || len(got) != 0 {
		t.Errorf("Devices() should be empty non-nil, got %v", got)
	}
	if empty.IPC() != "" || empty.Gpus() != "" {
		t.Errorf("IPC/Gpus should be empty when unset")
	}
}

// TestEffectivePluginVersions_OverlaysLock pins that a cocoon.lock entry
// overlays the workspace constraint: the resolved version + checksum bake into
// the override even when the workspace asked for "latest".
func TestEffectivePluginVersions_OverlaysLock(t *testing.T) {
	t.Parallel()
	c := &generate.WorkspaceContext{
		WS: &config.Workspace{Plugins: config.PluginsSpec{
			Enable:   []string{"go"},
			Versions: map[string]config.PluginVersionOverride{"go": {Spec: "latest"}},
		}},
		Lock: &lockfile.Lock{Plugins: []lockfile.LockPlugin{
			{ID: "go", Requested: "latest", Version: "1.23.4", ChecksumAMD64: "a1b2"},
		}},
	}
	eff := c.EffectivePluginVersions()
	if eff["go"].Pin != "1.23.4" {
		t.Errorf("Pin = %q, want 1.23.4 (lock overlay)", eff["go"].Pin)
	}
	if eff["go"].ChecksumAmd64 == nil || *eff["go"].ChecksumAmd64 != "a1b2" {
		t.Errorf("ChecksumAmd64 = %v, want a1b2", eff["go"].ChecksumAmd64)
	}
}

// TestEffectivePluginVersions_LockEmptyChecksumKeepsManual pins the none-type
// escape hatch: a manual [plugins.options] checksum on the base override
// survives a lock entry whose own checksums are empty (the lock resolved the
// version but the upstream publishes no checksum). The overlay replaces a
// checksum only when the lock actually carries one.
func TestEffectivePluginVersions_LockEmptyChecksumKeepsManual(t *testing.T) {
	t.Parallel()
	manual := "deadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef"
	c := &generate.WorkspaceContext{
		WS: &config.Workspace{Plugins: config.PluginsSpec{
			Enable: []string{"codex"},
			Versions: map[string]config.PluginVersionOverride{
				"codex": {Spec: "=0.5.0", Pin: "0.5.0", ChecksumAmd64: &manual},
			},
		}},
		Lock: &lockfile.Lock{Plugins: []lockfile.LockPlugin{
			{ID: "codex", Requested: "=0.5.0", Version: "0.5.0"}, // empty checksums
		}},
	}
	eff := c.EffectivePluginVersions()
	if eff["codex"].ChecksumAmd64 == nil || *eff["codex"].ChecksumAmd64 != manual {
		t.Errorf("manual checksum was wiped by an empty lock checksum: %v", eff["codex"].ChecksumAmd64)
	}
}

// TestEffectivePluginVersions_ManualChecksumWins pins that a [plugins.options]
// checksum wins over the locked one for its architecture only, and for both on a
// plugin that shares its checksum.
func TestEffectivePluginVersions_ManualChecksumWins(t *testing.T) {
	t.Parallel()
	shared := true
	manual := "manual"
	cases := []struct {
		name         string
		plugin       *plugin.Plugin
		amd64, arm64 *string
	}{
		{name: "per_arch", plugin: &plugin.Plugin{}, amd64: &manual, arm64: new("locked-arm64")},
		{name: "shared", plugin: &plugin.Plugin{Version: plugin.Version{SharedChecksum: &shared}}, amd64: &manual},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := &generate.WorkspaceContext{
				WS: &config.Workspace{Plugins: config.PluginsSpec{
					Versions: map[string]config.PluginVersionOverride{"a": {Spec: "=1", Pin: "1", ChecksumAmd64: &manual}},
				}},
				Plugins: map[string]*plugin.Plugin{"a": tc.plugin},
				Lock: &lockfile.Lock{Plugins: []lockfile.LockPlugin{
					{ID: "a", Requested: "=1", Version: "1", ChecksumAMD64: "locked-amd64", ChecksumARM64: "locked-arm64"},
				}},
			}
			got := c.EffectivePluginVersions()["a"]
			require.Equal(t, tc.amd64, got.ChecksumAmd64)
			require.Equal(t, tc.arm64, got.ChecksumArm64)
		})
	}
}

// TestEffectivePluginVersions_LockExtraIsAuthoritative pins that the lock entry
// is authoritative for Extra: it overlays unconditionally, so a stale workspace
// [plugins.options] knob does not leak through when the lock recorded none (and
// the lock's own Extra wins when it has them).
func TestEffectivePluginVersions_LockExtraIsAuthoritative(t *testing.T) {
	t.Parallel()
	// Lock recorded no Extra → the workspace knob must NOT leak through.
	empty := &generate.WorkspaceContext{
		WS: &config.Workspace{Plugins: config.PluginsSpec{
			Enable: []string{"android-sdk"},
			Versions: map[string]config.PluginVersionOverride{
				"android-sdk": {Spec: "=11076708", Pin: "11076708", Extra: map[string]string{"build_tools": "35.0.0"}},
			},
		}},
		Lock: &lockfile.Lock{Plugins: []lockfile.LockPlugin{
			{ID: "android-sdk", Requested: "=11076708", Version: "11076708"}, // no Extra recorded
		}},
	}
	if got := empty.EffectivePluginVersions()["android-sdk"].Extra; len(got) != 0 {
		t.Errorf("stale workspace Extra leaked past an empty lock entry: %v", got)
	}

	// Lock recorded Extra → those values win.
	locked := &generate.WorkspaceContext{
		WS: &config.Workspace{Plugins: config.PluginsSpec{
			Enable: []string{"android-sdk"},
			Versions: map[string]config.PluginVersionOverride{
				"android-sdk": {Spec: "=11076708", Pin: "11076708", Extra: map[string]string{"build_tools": "35.0.0"}},
			},
		}},
		Lock: &lockfile.Lock{Plugins: []lockfile.LockPlugin{
			{ID: "android-sdk", Requested: "=11076708", Version: "11076708", Extra: map[string]string{"build_tools": "34.0.0"}},
		}},
	}
	if got := locked.EffectivePluginVersions()["android-sdk"].Extra["build_tools"]; got != "34.0.0" {
		t.Errorf("lock Extra should win, got build_tools=%q", got)
	}
}

// TestEffectivePluginVersions_NoLockEqualsBase pins that without a lock the
// effective overrides equal the workspace overrides unchanged.
func TestEffectivePluginVersions_NoLockEqualsBase(t *testing.T) {
	t.Parallel()
	c := &generate.WorkspaceContext{
		WS: &config.Workspace{Plugins: config.PluginsSpec{
			Versions: map[string]config.PluginVersionOverride{"go": {Spec: "=1.22.0", Pin: "1.22.0"}},
		}},
	}
	if c.EffectivePluginVersions()["go"].Pin != "1.22.0" {
		t.Errorf("no-lock effective overrides should equal the base override")
	}
}

// TestUnlockedLatestPlugins pins the gen reproducibility gate: only enabled
// version_capable plugins without a pinned version or a lock entry are
// reported, split by whether [version.source.latest] lets cocoon lock record
// them, each in enable order. Exact pins (with or without a source) and
// non-version_capable plugins are excluded; a locked latest is too.
func TestUnlockedLatestPlugins(t *testing.T) {
	t.Parallel()
	sourced := &plugin.Plugin{Version: plugin.Version{
		VersionCapable: true, Source: &plugin.VersionSource{Latest: plugin.LatestSpec{Type: "text"}},
	}}
	sourceless := &plugin.Plugin{Version: plugin.Version{VersionCapable: true}}
	nonVC := &plugin.Plugin{Version: plugin.Version{VersionCapable: false}}
	c := &generate.WorkspaceContext{
		WS: &config.Workspace{Plugins: config.PluginsSpec{
			Enable: []string{"zig", "go", "node", "exact", "exactless", "novc", "aws-cli", "deno"},
			Versions: map[string]config.PluginVersionOverride{
				"exact":     {Spec: "=1.0.0", Pin: "1.0.0"},
				"exactless": {Spec: "=2.0.0", Pin: "2.0.0"},
			},
		}},
		Plugins: map[string]*plugin.Plugin{
			"zig": sourceless, "go": sourced, "node": sourced, "exact": sourced,
			"exactless": sourceless, "novc": nonVC, "aws-cli": sourceless, "deno": sourced,
		},
		Lock: &lockfile.Lock{Plugins: []lockfile.LockPlugin{
			{ID: "go", Requested: "latest", Version: "1.23.4"},
		}},
	}
	lockable, unlockable := c.UnlockedLatestPlugins()
	if !slices.Equal(lockable, []string{"node", "deno"}) {
		t.Errorf("lockable = %v, want [node deno]", lockable)
	}
	if !slices.Equal(unlockable, []string{"zig", "aws-cli"}) {
		t.Errorf("sourceless = %v, want [zig aws-cli]", unlockable)
	}
}

func TestWorkspaceContext_LocaleLanguages(t *testing.T) {
	t.Parallel()
	for lang, want := range map[string][]string{
		"":            {"en"},
		"en_GB.UTF-8": {"en"},
		"ja_JP.UTF-8": {"en", "ja"},
		"C.UTF-8":     {"en"},
	} {
		ws := &config.Workspace{}
		if lang != "" {
			ws.Locale = &config.LocaleSpec{Lang: &lang}
		}
		got, err := (&generate.WorkspaceContext{WS: ws}).LocaleLanguages()
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%q: got %v, %v, want %v", lang, got, err, want)
		}
	}
	bad := "ja_JP;id"
	if _, err := (&generate.WorkspaceContext{WS: &config.Workspace{Locale: &config.LocaleSpec{Lang: &bad}}}).LocaleLanguages(); !errors.Is(err, generate.ErrInvalidLocale) {
		t.Errorf("err = %v, want ErrInvalidLocale", err)
	}
}
