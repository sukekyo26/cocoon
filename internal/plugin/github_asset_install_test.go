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

// TestGitHubAssetNamesTheInstalledFile pins that the asset whose checksum
// cocoon lock records for a github-asset plugin is the file its install script
// downloads, on each architecture.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestGitHubAssetNamesTheInstalledFile(t *testing.T) {
	const version = "1.2.3"
	catalog := filepath.Join(repoRoot(t), "internal", "plugin", "catalog")
	entries, err := os.ReadDir(catalog)
	require.NoError(t, err)
	checked := 0
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(catalog, e.Name(), "plugin.toml")) //nolint:gosec // catalog file
		require.NoError(t, err)
		var p plugin.Plugin
		require.NoError(t, toml.Unmarshal(data, &p))
		src := p.Version.Source
		if src == nil || src.Checksum.Type != plugin.ChecksumGitHubAsset {
			continue
		}
		checked++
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
				out, err := cmd.CombinedOutput()
				require.Error(t, err, "the fake curl must stop the script; output:\n%s", out)
				got, err := os.ReadFile(urls) //nolint:gosec // test temp file
				require.NoError(t, err, "curl never ran; output:\n%s", out)
				asset := strings.NewReplacer("${version}", version, "${arch}", src.Arch[arch]).Replace(src.Checksum.AssetName)
				require.Equal(t, "https://github.com/"+src.Latest.Repo+"/releases/download/"+
					src.Latest.StripPrefix+version+"/"+asset+"\n", string(got))
			})
		}
	}
	require.NotZero(t, checked)
}
