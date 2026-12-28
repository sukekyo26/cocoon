package config

// Image is one base container image the generator can build a Dockerfile for.
type Image struct {
	// Name is the canonical DockerHub image name, exactly what appears in the
	// FROM line, so users can read the config file and know which image is
	// pulled.
	Name string

	// Tags are the tags `cocoon init` suggests; the first is its default. They
	// are **not a closed set**: validateImage accepts any tag that matches
	// rxImageVersion, so users can pin a tag the day upstream publishes it
	// (e.g. golang:1.26.4-bookworm).
	Tags []string

	// AptArchives are the archive URL prefixes [apt.mirror] rewrites, in the
	// order they are applied: a URL comes before any URL that is its prefix.
	AptArchives []string

	// ProvidesPlugin is the id of the plugin that installs the toolchain the
	// image already ships, or "". Validation rejects a config that enables
	// both.
	ProvidesPlugin string
}

var (
	// debian-security comes first: rewriting its prefix first would leave a
	// "<mirror>-security" URL.
	debianArchives = []string{
		"http://deb.debian.org/debian-security",
		"http://deb.debian.org/debian",
	}
	ubuntuArchives = []string{
		"http://archive.ubuntu.com/ubuntu/",
		"http://security.ubuntu.com/ubuntu/",
		"http://ports.ubuntu.com/ubuntu-ports/",
	}
)

// SupportedImages is the closed set of base images: validation, the
// interactive picker and the Dockerfile generator all key off this table.
//
// The order is the order every list of images is shown in. The first entry
// is the image `cocoon init` defaults to, so its picker opens on the top row.
//
// Why a listed plugin conflicts with its image:
//
//   - go on golang: the plugin runs `tar -C /usr/local -xzf go.tar.gz`, which
//     overwrites the /usr/local/go the image ships, making the base layer dead
//     weight.
//   - rust on rust: the plugin installs a second toolchain under ~/.cargo next
//     to the image's /usr/local/cargo, and which one runs depends on the shell
//     (interactive shells put the plugin's first).
//   - node on node: the plugin extracts a second node into /usr/local/node next
//     to the image's /usr/local/bin/node, with the same split by shell.
var SupportedImages = []Image{
	{Name: "debian", Tags: []string{"12", "13"}, AptArchives: debianArchives, ProvidesPlugin: ""},
	{Name: "ubuntu", Tags: []string{"26.04", "24.04", "22.04"}, AptArchives: ubuntuArchives, ProvidesPlugin: ""},
	{
		Name: "node",
		// Both the current and the LTS major line, hence four entries.
		Tags:           []string{"26-bookworm-slim", "26-trixie-slim", "24-bookworm-slim", "24-trixie-slim"},
		AptArchives:    debianArchives,
		ProvidesPlugin: "node",
	},
	{
		Name:           "python",
		Tags:           []string{"3.14-slim-bookworm", "3.14-slim-trixie"},
		AptArchives:    debianArchives,
		ProvidesPlugin: "",
	},
	{Name: "golang", Tags: []string{"1.26-bookworm", "1.26-trixie"}, AptArchives: debianArchives, ProvidesPlugin: "go"},
	{Name: "rust", Tags: []string{"1.96-bookworm", "1.96-trixie"}, AptArchives: debianArchives, ProvidesPlugin: "rust"},
}

// SupportedImageNames returns the names in SupportedImages, in its order.
func SupportedImageNames() []string {
	names := make([]string, len(SupportedImages))
	for i, image := range SupportedImages {
		names[i] = image.Name
	}
	return names
}

// FindImage returns the SupportedImages row named name, or a zero Image and
// false.
func FindImage(name string) (Image, bool) {
	for _, image := range SupportedImages {
		if image.Name == name {
			return image, true
		}
	}
	var none Image
	return none, false
}
