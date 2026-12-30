package plugin_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/plugin"
)

// cutFakeCurl is a curl that tries FAKE_URL again after a download cut at
// FAKE_CUT bytes: an -o file holds the whole FAKE_BODY, stdout the first part
// and then the whole. With FAKE_ALWAYS_CUT every try is cut: it leaves the first
// part and fails. Without FAKE_BODY, and for any other URL, it fails. Each URL
// is logged.
const cutFakeCurl = `#!/usr/bin/env bash
out="" url=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift ;;
    https://*) url="$1" ;;
  esac
  shift
done
echo "$url" >>"$CURL_LOG"
[ "$url" = "$FAKE_URL" ] && [ -n "${FAKE_BODY:-}" ] || exit 22
if [ -n "${FAKE_ALWAYS_CUT:-}" ]; then
  head -c "$FAKE_CUT" "$FAKE_BODY" >"${out:-/dev/stdout}"
  exit 18
fi
if [ -n "$out" ]; then
  cp "$FAKE_BODY" "$out"
else
  head -c "$FAKE_CUT" "$FAKE_BODY"
  cat "$FAKE_BODY"
fi
`

// ranInstaller stands in for an upstream installer: it logs each run, its
// arguments and what the plugins set for it.
const ranInstaller = `echo run >>"$HOME/ran"
{
  printf '[%s]' "$@"
  echo
  env | grep -E '^(MISE_VERSION|RTK_VERSION|RTK_INSTALL_DIR|UV_NO_MODIFY_PATH|SHELL)=' | sort
  case "$PATH" in "$HOME/.bun/bin:"*) echo bun on PATH ;; esac
} >>"$HOME/ran"
`

// TestInstallersRunOnceAfterCutDownload pins that a download cut midway and
// tried again runs the upstream installer once, with the arguments and the
// environment the plugin gives it, and leaves no file behind. When every try is
// cut, no line of it runs and the build stops.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestInstallersRunOnceAfterCutDownload(t *testing.T) {
	cases := []struct {
		id, pin, url string
		want         []string
	}{
		{"bun", "", "https://bun.sh/install", []string{"[]", "SHELL=zsh", "bun on PATH"}},
		{"bun", "1.3.3", "https://bun.com/install", []string{"[bun-v1.3.3]", "SHELL=zsh", "bun on PATH"}},
		{"claude-code", "", "https://claude.ai/install.sh", []string{"[]"}},
		{"mise", "", "https://mise.run", []string{"[]"}},
		{"mise", "2025.12.0", "https://mise.run", []string{"[]", "MISE_VERSION=v2025.12.0"}},
		{"proto", "", "https://moonrepo.dev/install/proto.sh", []string{"[--no-profile][--yes]"}},
		{"proto", "0.55.0", "https://moonrepo.dev/install/proto.sh", []string{"[0.55.0][--no-profile][--yes]"}},
		{
			"rtk", "", "https://raw.githubusercontent.com/rtk-ai/rtk/refs/heads/master/install.sh",
			[]string{"[]", "RTK_INSTALL_DIR=@HOME@/.local/bin"},
		},
		{
			"rtk", "1.3.0", "https://raw.githubusercontent.com/rtk-ai/rtk/refs/heads/master/install.sh",
			[]string{"[]", "RTK_INSTALL_DIR=@HOME@/.local/bin", "RTK_VERSION=v1.3.0"},
		},
		{
			"rust", "", "https://sh.rustup.rs",
			[]string{"[-y][--default-toolchain][stable][--component][clippy][--component][rustfmt]"},
		},
		{"uv", "", "https://astral.sh/uv/install.sh", []string{"[]", "UV_NO_MODIFY_PATH=1"}},
		{"uv", "0.9.0", "https://astral.sh/uv/0.9.0/install.sh", []string{"[]", "UV_NO_MODIFY_PATH=1"}},
	}
	scripts, err := filepath.Glob(filepath.Join(repoRoot(t), "internal", "plugin", "catalog", "*", "install.installer.sh"))
	require.NoError(t, err)
	covered := map[string]bool{}
	for _, tc := range cases {
		covered[tc.id] = true
		t.Run(tc.id+"/pin="+tc.pin, func(t *testing.T) {
			body := filepath.Join(t.TempDir(), "body")
			require.NoError(t, os.WriteFile(body, []byte(ranInstaller), 0o600))
			stubs := map[string]string{"curl": cutFakeCurl, "cocoon_rc_add": "#!/bin/sh\n"}
			env := map[string]string{
				"PIN": tc.pin, "LOGIN_SHELL": "zsh", "FAKE_URL": tc.url, "FAKE_BODY": body, "FAKE_CUT": "25",
			}
			r := runCatalogScript(t, tc.id, "installer", "amd64", stubs, env)
			require.Zero(t, r.exit, "stderr: %s", r.stderr)
			ran, err := os.ReadFile(filepath.Join(r.home, "ran"))
			require.NoError(t, err)
			want := "run\n" + strings.ReplaceAll(strings.Join(tc.want, "\n"), "@HOME@", r.home) + "\n"
			require.Equal(t, want, string(ran))
			left, err := os.ReadDir(r.tmp)
			require.NoError(t, err)
			require.Empty(t, left)

			env["FAKE_ALWAYS_CUT"] = "1"
			r = runCatalogScript(t, tc.id, "installer", "amd64", stubs, env)
			require.NotZero(t, r.exit)
			require.Equal(t, []string{tc.url}, r.urls)
			require.NoFileExists(t, filepath.Join(r.home, "ran"))
		})
	}
	require.Len(t, covered, len(scripts), "add the new installer plugin to cases")
}

// TestLatestAfterCutDownload pins that a version or list download cut midway
// and tried again still gives the right URL to install from, and that the
// script stops before that when the download fails or is empty. The script must
// ask the URL that cocoon lock asks, where plugin.toml names one.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestLatestAfterCutDownload(t *testing.T) {
	terraformLatest, err := os.ReadFile(filepath.Join("testdata", "terraform-latest.json"))
	require.NoError(t, err)
	cases := []struct {
		id, method, url, body, cut, next string
	}{
		{
			"android-sdk", "archive", androidSDKRepoXML,
			repoXML(cmdlineToolsPkg("cmdline-tools;latest", "channel-0", "17093898")), "60", androidSDKZipURL("17093898"),
		},
		{
			"android-studio", "archive", studioListURL, studioList, "60",
			"https://dl.google.com/android/studio/ide-zips/2026.2.2.11/android-studio-rabbit2-patch3-linux.tar.gz",
		},
		{
			"dart", "archive", "https://storage.googleapis.com/dart-archive/channels/stable/release/latest/VERSION",
			"{\n  \"date\": \"2026-12-01\",\n  \"version\": \"3.12.0\"\n}\n", "45",
			"https://storage.googleapis.com/dart-archive/channels/stable/release/3.12.0/sdk/dartsdk-linux-x64-release.zip",
		},
		{
			"flutter", "archive", "https://storage.googleapis.com/flutter_infra_release/releases/releases_linux.json",
			`{"current_release": {"beta": "b1", "stable": "s1"}, "releases": [{"hash": "s1", "version": "3.44.0"}]}`, "40",
			"https://storage.googleapis.com/flutter_infra_release/releases/stable/linux/flutter_linux_3.44.0-stable.tar.xz",
		},
		{
			"go", "archive", "https://go.dev/VERSION?m=text", "go1.26.0\ntime 2026-12-01T00:00:00Z\n", "4",
			"https://dl.google.com/go/go1.26.0.linux-amd64.tar.gz",
		},
		{
			"kubectl", "binary", "https://dl.k8s.io/release/stable.txt", "v1.38.0", "3",
			"https://dl.k8s.io/release/v1.38.0/bin/linux/amd64/kubectl",
		},
		{
			"session-manager-plugin", "apt", "https://s3.amazonaws.com/session-manager-downloads/plugin/latest/VERSION",
			"1.2.835.0\n", "3",
			"https://s3.amazonaws.com/session-manager-downloads/plugin/1.2.835.0/ubuntu_64bit/session-manager-plugin.deb",
		},
		{
			"terraform", "binary", "https://api.releases.hashicorp.com/v1/releases/terraform/latest",
			string(terraformLatest), "45",
			"https://releases.hashicorp.com/terraform/1.17.3/terraform_1.17.3_linux_amd64.zip",
		},
		{
			"zig", "archive", "https://ziglang.org/download/index.json",
			`{"master": {"x86_64-linux": {"tarball": "https://ziglang.org/builds/zig-1.tar.xz", "shasum": "a"}}}`, "30",
			"https://ziglang.org/builds/zig-1.tar.xz",
		},
	}
	stubs := map[string]string{
		"curl": cutFakeCurl,
		"dpkg": "#!/bin/sh\n[ \"$*\" = --print-architecture ] || exit 64\necho amd64\n",
	}
	for _, tc := range cases {
		run := func(t *testing.T, body *string) scriptRun {
			t.Helper()
			env := map[string]string{
				"FAKE_URL": tc.url, "FAKE_CUT": tc.cut,
				"ANDROID_SDK_API_LEVEL": "35", "ANDROID_SDK_BUILD_TOOLS": "35.0.0",
			}
			if body != nil {
				env["FAKE_BODY"] = filepath.Join(t.TempDir(), "body")
				require.NoError(t, os.WriteFile(env["FAKE_BODY"], []byte(*body), 0o600))
			}
			r := runCatalogScript(t, tc.id, tc.method, "amd64", stubs, env)
			require.NotZero(t, r.exit)
			return r
		}
		t.Run(tc.id+"/same URL as cocoon lock", func(t *testing.T) {
			p, err := plugin.Load(filepath.Join("catalog", tc.id, "plugin.toml"))
			require.NoError(t, err)
			if p.Version.Source != nil && p.Version.Source.Latest.URL != "" {
				require.Equal(t, p.Version.Source.Latest.URL, tc.url)
			}
		})
		t.Run(tc.id+"/cut", func(t *testing.T) {
			r := run(t, &tc.body)
			require.Equal(t, []string{tc.url, tc.next}, r.urls, "stderr: %s", r.stderr)
		})
		t.Run(tc.id+"/fails", func(t *testing.T) {
			require.Equal(t, []string{tc.url}, run(t, nil).urls)
		})
		t.Run(tc.id+"/empty", func(t *testing.T) {
			empty := ""
			r := run(t, &empty)
			require.Equal(t, []string{tc.url}, r.urls)
			require.NotEmpty(t, r.stderr, "say why the build stops")
		})
	}
}
