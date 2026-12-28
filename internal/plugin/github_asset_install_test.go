package plugin_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/generate/stubtest"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// TestChecksumSourceNamesTheInstalledFile pins that the file whose checksum
// cocoon lock records for a github-asset or download plugin is the one its
// install script downloads, on each architecture.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestChecksumSourceNamesTheInstalledFile(t *testing.T) {
	const version = "1.2.3"
	catalog := filepath.Join(repoRoot(t), "internal", "plugin", "catalog")
	entries, err := os.ReadDir(catalog)
	require.NoError(t, err)
	checked := map[string]int{}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(catalog, e.Name(), "plugin.toml"))
		require.NoError(t, err)
		var p plugin.Plugin
		require.NoError(t, toml.Unmarshal(data, &p))
		src := p.Version.Source
		if src == nil {
			continue
		}
		var tmpl string
		switch src.Checksum.Type {
		case plugin.ChecksumGitHubAsset:
			tmpl = "https://github.com/" + src.Latest.Repo + "/releases/download/" +
				src.Latest.StripPrefix + version + "/" + src.Checksum.AssetName
		case plugin.ChecksumDownload:
			tmpl = src.Checksum.AssetURL
		default:
			continue
		}
		checked[src.Checksum.Type]++
		for _, arch := range p.ChecksumArches() {
			t.Run(e.Name()+"/"+arch, func(t *testing.T) {
				bin, home := t.TempDir(), t.TempDir()
				urls := filepath.Join(home, "urls")
				stubtest.Write(t, bin, map[string]string{
					"dpkg": "#!/bin/sh\necho " + arch + "\n",
					"curl": "#!/bin/sh\nfor a; do case \"$a\" in https://*) echo \"$a\" >>\"$URLS\" ;; esac; done\nexit 1\n",
				})
				//nolint:gosec // repo-internal script
				cmd := exec.CommandContext(t.Context(), "bash", filepath.Join(catalog, e.Name(), "install."+p.Install.DefaultMethod+".sh"))
				cmd.Dir = home
				cmd.Env = []string{
					"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + home, "URLS=" + urls, "PIN=" + version,
					"CHECKSUM_AMD64=", "CHECKSUM_ARM64=",
				}
				for _, extra := range p.Install.ExtraVersions {
					cmd.Env = append(cmd.Env, extra.Env+"="+extra.Default)
				}
				out, err := cmd.CombinedOutput()
				require.Error(t, err, "the fake curl must stop the script; output:\n%s", out)
				got, err := os.ReadFile(urls)
				require.NoError(t, err, "curl never ran; output:\n%s", out)
				want := strings.NewReplacer("${version}", version, "${arch}", src.Arch[arch]).Replace(tmpl)
				require.Equal(t, want+"\n", string(got))
			})
		}
	}
	require.NotZero(t, checked[plugin.ChecksumGitHubAsset])
	require.NotZero(t, checked[plugin.ChecksumDownload])
}

// TestJSONListNamesTheInstalledFile is TestChecksumSourceNamesTheInstalledFile
// for a json-list plugin, whose script may ask the upstream before the download:
// the fake curl answers a .json with listBody and stops at any other file.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestJSONListNamesTheInstalledFile(t *testing.T) {
	const version = "1.2.3-code"
	listBody := map[string]string{
		"android-studio": "",
		"flutter":        "",
		"zig": `{"` + version + `":{"x86_64-linux":{"tarball":"https://h.test/download/` + version + `/zig-x86_64-linux-` + version + `.tar.xz"},` +
			`"aarch64-linux":{"tarball":"https://h.test/download/` + version + `/zig-aarch64-linux-` + version + `.tar.xz"}}}`,
	}
	catalog := filepath.Join(repoRoot(t), "internal", "plugin", "catalog")
	entries, err := os.ReadDir(catalog)
	require.NoError(t, err)
	checked := 0
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(catalog, e.Name(), "plugin.toml"))
		require.NoError(t, err)
		var p plugin.Plugin
		require.NoError(t, toml.Unmarshal(data, &p))
		src := p.Version.Source
		if src == nil || src.Checksum.Type != plugin.ChecksumJSONList {
			continue
		}
		checked++
		body, ok := listBody[e.Name()]
		require.True(t, ok, "add %s to listBody", e.Name())
		for _, arch := range p.ChecksumArches() {
			t.Run(e.Name()+"/"+arch, func(t *testing.T) {
				bin, home := t.TempDir(), t.TempDir()
				urls := filepath.Join(home, "urls")
				stubtest.Write(t, bin, map[string]string{
					"dpkg": "#!/bin/sh\necho " + arch + "\n",
					"curl": "#!/bin/sh\nurl= out= prev=\nfor a; do case \"$a\" in https://*) url=$a ;; esac; [ \"$prev\" != -o ] || out=$a; prev=$a; done\n" +
						"case \"$url\" in *.json) printf '%s' \"$LIST\" >\"$out\"; exit 0 ;; esac\necho \"$url\" >\"$URLS\"\nexit 1\n",
				})
				script := scriptWithTmp(t, e.Name(), p.Install.DefaultMethod, t.TempDir())
				cmd := exec.CommandContext(t.Context(), "bash", script)
				cmd.Dir = home
				sum := strings.Repeat("a", 64)
				cmd.Env = []string{
					"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + home, "URLS=" + urls, "LIST=" + body, "PIN=" + version,
					"CHECKSUM_AMD64=" + sum, "CHECKSUM_ARM64=" + sum,
				}
				out, err := cmd.CombinedOutput()
				require.Error(t, err, "the fake curl must stop the script; output:\n%s", out)
				got, err := os.ReadFile(urls)
				require.NoError(t, err, "nothing was downloaded; output:\n%s", out)
				want := strings.NewReplacer("${version}", version, "${arch}", src.Arch[arch],
					"${version_before_dash}", "1.2.3", "${version_after_dash}", "code").Replace(src.Checksum.AssetPaths[0])
				require.True(t, strings.HasSuffix(string(got), "/"+want+"\n"), "downloads %s, want .../%s", got, want)
			})
		}
	}
	require.Equal(t, len(listBody), checked)
}
