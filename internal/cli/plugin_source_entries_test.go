package cli_test

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli"
)

// TestPluginSourcePlaceholder_EntryPoints pins that gen and lock both stop on a
// placeholder in a URL cocoon lock would fetch as written.
func TestPluginSourcePlaceholder_EntryPoints(t *testing.T) {
	for _, command := range []string{"gen", "lock"} {
		t.Run(command, func(t *testing.T) {
			proj := t.TempDir()
			t.Setenv("HOME", filepath.Join(proj, "home"))
			pinMountEntryEnglish(t)
			writeDriftFile(t, filepath.Join(proj, "cocoon.toml"), mountEntryBase+"\n[plugins]\nenable = [\"px=1.0.0\"]\n")
			dir := filepath.Join(proj, ".cocoon", "plugins", "px")
			writeDriftFile(t, filepath.Join(dir, "plugin.toml"),
				"[metadata]\nname = \"px\"\ndescription = \"cell\"\nurl = \"https://example.com\"\n\n"+
					"[install]\nrequires_root = false\ndefault_method = \"archive\"\n\n[install.methods.archive]\ndescription = \"cell\"\n\n"+
					"[version]\nversion_capable = true\n\n[version.source.checksum]\ntype = \"json-list\"\n"+
					"manifest_url = \"https://example.com/${version}/list.json\"\nasset_paths = [\"x-${version}.tgz\"]\n"+
					"asset_field = \"file\"\nchecksum_field = \"sum\"\n")
			writeDriftFile(t, filepath.Join(dir, "install.archive.sh"), "#!/usr/bin/env bash\n")
			t.Chdir(proj)
			var stdout, stderr bytes.Buffer
			err := cli.New("dev", &stdout, &stderr).Execute([]string{command})
			if got := mountEntryCode(err); got != "err_pval_placeholder_not_expanded" {
				t.Errorf("got %q (err = %v), want err_pval_placeholder_not_expanded", got, err)
			}
		})
	}
}
