package config_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
)

// TestSupportedImages_EveryColumn pins the columns whose zero value would pass
// unnoticed: without AptArchives [apt.mirror] is dropped without a word, and
// without ProvidesPlugin the image can be combined with a plugin that installs
// its toolchain again. A new image needs a row here too.
func TestSupportedImages_EveryColumn(t *testing.T) {
	t.Parallel()

	debian := []string{"http://deb.debian.org/debian-security", "http://deb.debian.org/debian"}
	ubuntu := []string{
		"http://archive.ubuntu.com/ubuntu/",
		"http://security.ubuntu.com/ubuntu/",
		"http://ports.ubuntu.com/ubuntu-ports/",
	}
	want := map[string]struct {
		archives []string
		plugin   string
	}{
		"debian": {debian, ""},
		"ubuntu": {ubuntu, ""},
		"node":   {debian, "node"},
		"python": {debian, ""},
		"golang": {debian, "go"},
		"rust":   {debian, "rust"},
	}

	require.Len(t, config.SupportedImages, len(want))
	for _, image := range config.SupportedImages {
		w, ok := want[image.Name]
		require.Truef(t, ok, "SupportedImages has %q, which this test does not list", image.Name)
		require.NotEmptyf(t, image.Tags, "%s: Tags", image.Name)
		require.Equalf(t, w.archives, image.AptArchives, "%s: AptArchives", image.Name)
		require.Equalf(t, w.plugin, image.ProvidesPlugin, "%s: ProvidesPlugin", image.Name)

		found, ok := config.FindImage(image.Name)
		require.True(t, ok)
		require.Equalf(t, image, found, "FindImage(%q) returned another row", image.Name)
	}
}

func TestSupportedImageNames_KeepsTableOrder(t *testing.T) {
	t.Parallel()
	require.Equal(t,
		[]string{"debian", "ubuntu", "node", "python", "golang", "rust"},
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
