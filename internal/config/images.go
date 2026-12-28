package config

import (
	"slices"
	"strings"
)

// Family is the package manager of a base image. It is also the name of the
// config section that lists its packages and of the install method that uses it.
type Family string

// The families of the supported images.
const (
	FamilyApt Family = "apt"
	FamilyDnf Family = "dnf"
)

// Image is one base container image the generator can build a Dockerfile for.
type Image struct {
	// Name is the canonical DockerHub image name, exactly what appears in the
	// FROM line, so users can read the config file and know which image is
	// pulled.
	Name string

	Family Family

	// Tags are the tags `cocoon init` suggests; the first is its default. They
	// are **not a closed set**: validateImage accepts any tag that matches
	// rxImageVersion and that AcceptsTag takes, so users can pin a tag the day
	// upstream publishes it (e.g. golang:1.26.4-bookworm).
	Tags []string

	// Release, when not "", is the only release cocoon supports of an image
	// whose other tags are another OS: AcceptsTag refuses the rest.
	Release string

	// ELRelease is the Enterprise Linux release whose rpms fit a dnf image, for
	// an upstream that publishes none for the image itself.
	ELRelease string

	// Missing are the packages cocoon would install by itself or offer in
	// `cocoon init` that the image's own repositories do not have. A package
	// the user writes is not checked against it: a repository the user adds may
	// have it.
	Missing []string

	// AptArchives are the archive URL prefixes [apt.mirror] rewrites, in the
	// order they are applied: a URL comes before any URL that is its prefix.
	AptArchives []string

	// ProvidesPlugin is the id of the plugin that installs the toolchain the
	// image already ships, or "". Validation rejects a config that enables
	// both.
	ProvidesPlugin string
}

// AcceptsTag reports whether tag is of the release cocoon supports: the release
// itself or a dated build of it. A variant such as 2023.1-minimal is not one, as
// it has no dnf.
func (i Image) AcceptsTag(tag string) bool {
	if i.Release == "" || tag == i.Release {
		return true
	}
	build, ok := strings.CutPrefix(tag, i.Release+".")
	return ok && strings.Trim(build, "0123456789.") == ""
}

// Lacks reports whether pkg is one of the image's Missing packages.
func (i Image) Lacks(pkg string) bool { return slices.Contains(i.Missing, pkg) }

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
	{
		Name:           "debian",
		Family:         FamilyApt,
		Tags:           []string{"12", "13"},
		Release:        "",
		ELRelease:      "",
		Missing:        nil,
		AptArchives:    debianArchives,
		ProvidesPlugin: "",
	},
	{
		Name:           "ubuntu",
		Family:         FamilyApt,
		Tags:           []string{"26.04", "24.04", "22.04"},
		Release:        "",
		ELRelease:      "",
		Missing:        nil,
		AptArchives:    ubuntuArchives,
		ProvidesPlugin: "",
	},
	{
		Name:           "amazonlinux",
		Family:         FamilyDnf,
		Tags:           []string{"2023"},
		Release:        "2023",
		ELRelease:      "9",
		Missing:        []string{"bat", "fd-find", "fzf", "ncdu", "zsh-autosuggestions"},
		AptArchives:    nil,
		ProvidesPlugin: "",
	},
	{
		Name:   "node",
		Family: FamilyApt,
		// Both the current and the LTS major line, hence four entries.
		Tags:           []string{"26-bookworm-slim", "26-trixie-slim", "24-bookworm-slim", "24-trixie-slim"},
		Release:        "",
		ELRelease:      "",
		Missing:        nil,
		AptArchives:    debianArchives,
		ProvidesPlugin: "node",
	},
	{
		Name:           "python",
		Family:         FamilyApt,
		Tags:           []string{"3.14-slim-bookworm", "3.14-slim-trixie"},
		Release:        "",
		ELRelease:      "",
		Missing:        nil,
		AptArchives:    debianArchives,
		ProvidesPlugin: "",
	},
	{
		Name:           "golang",
		Family:         FamilyApt,
		Tags:           []string{"1.26-bookworm", "1.26-trixie"},
		Release:        "",
		ELRelease:      "",
		Missing:        nil,
		AptArchives:    debianArchives,
		ProvidesPlugin: "go",
	},
	{
		Name:           "rust",
		Family:         FamilyApt,
		Tags:           []string{"1.96-bookworm", "1.96-trixie"},
		Release:        "",
		ELRelease:      "",
		Missing:        nil,
		AptArchives:    debianArchives,
		ProvidesPlugin: "rust",
	},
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
