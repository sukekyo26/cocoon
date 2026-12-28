package config_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
)

// TestSupportedImages_EveryColumn pins the columns whose zero value would pass
// unnoticed: without AptArchives [apt.mirror] is dropped without a word, and
// without ProvidesPlugin the image can be combined with a plugin that installs
// its toolchain again; Family and Missing decide which packages are asked for,
// and ELRelease which rpms docker-cli and gcloud install.
// A new image needs a row here too.
func TestSupportedImages_EveryColumn(t *testing.T) {
	t.Parallel()

	debian := []string{"http://deb.debian.org/debian-security", "http://deb.debian.org/debian"}
	ubuntu := []string{
		"http://archive.ubuntu.com/ubuntu/",
		"http://security.ubuntu.com/ubuntu/",
		"http://ports.ubuntu.com/ubuntu-ports/",
	}
	noAL2023 := []string{"bat", "fd-find", "fzf", "ncdu", "zsh-autosuggestions"}
	want := map[string]struct {
		family   config.Family
		release  string
		el       string
		missing  []string
		archives []string
		plugin   string
	}{
		"debian":      {config.FamilyApt, "", "", nil, debian, ""},
		"ubuntu":      {config.FamilyApt, "", "", nil, ubuntu, ""},
		"amazonlinux": {config.FamilyDnf, "2023", "9", noAL2023, nil, ""},
		"node":        {config.FamilyApt, "", "", nil, debian, "node"},
		"python":      {config.FamilyApt, "", "", nil, debian, ""},
		"golang":      {config.FamilyApt, "", "", nil, debian, "go"},
		"rust":        {config.FamilyApt, "", "", nil, debian, "rust"},
	}

	for _, image := range config.SupportedImages {
		w, ok := want[image.Name]
		require.Truef(t, ok, "SupportedImages has %q, which this test does not list", image.Name)
		require.NotEmptyf(t, image.Tags, "%s: Tags", image.Name)
		require.Equalf(t, w.family, image.Family, "%s: Family", image.Name)
		require.Equalf(t, w.release, image.Release, "%s: Release", image.Name)
		require.Equalf(t, w.el, image.ELRelease, "%s: ELRelease", image.Name)
		require.Equalf(t, w.missing, image.Missing, "%s: Missing", image.Name)
		for _, tag := range image.Tags {
			require.Truef(t, image.AcceptsTag(tag), "%s: AcceptsTag refuses its own tag %q", image.Name, tag)
		}
		require.Equalf(t, w.archives, image.AptArchives, "%s: AptArchives", image.Name)
		require.Equalf(t, w.plugin, image.ProvidesPlugin, "%s: ProvidesPlugin", image.Name)

		found, ok := config.FindImage(image.Name)
		require.True(t, ok)
		require.Equalf(t, image, found, "FindImage(%q) returned another row", image.Name)
	}
	require.Len(t, config.SupportedImages, len(want), "this test lists an image SupportedImages does not have")
}

func TestSupportedImageNames_KeepsTableOrder(t *testing.T) {
	t.Parallel()
	require.Equal(t,
		[]string{"debian", "ubuntu", "amazonlinux", "node", "python", "golang", "rust"},
		config.SupportedImageNames())
}

func TestFindImage_Unsupported(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"", "alpine", "Debian", "debian:12"} {
		image, ok := config.FindImage(name)
		require.Falsef(t, ok, "FindImage(%q)", name)
		require.Emptyf(t, image, "FindImage(%q)", name)
	}
}
