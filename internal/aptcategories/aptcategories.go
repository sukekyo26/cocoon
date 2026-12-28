// Package aptcategories defines the curated package groups offered by
// `cocoon init`'s interactive bootstrap. Categories are presented as a
// multi-select; selected categories are expanded into [apt] or [dnf] packages
// in the generated cocoon.toml.
package aptcategories

import (
	"strings"

	"github.com/sukekyo26/cocoon/internal/config"
)

// AptCategory bundles packages into one multi-select checkbox.
type AptCategory struct {
	ID          string
	Label       string
	Description string
	Packages    []string
	// DnfPackages are the same tools by their dnf names. Those an image's
	// repositories lack (config.Image.Missing) are listed too, and left out
	// for that image.
	DnfPackages []string
	// Default pre-checks the box in `cocoon init`'s multi-select.
	Default bool
}

// AptCategories is the curated list `cocoon init` shows; slice order = UI order.
var AptCategories = []AptCategory{
	{
		ID:    "agent",
		Label: "AI agent essentials",
		// One-click bundle for AI-agent workflows: jq/yq parse tool output,
		// ripgrep/fd-find search the tree, tree gives a quick layout, and a
		// plain system python3 (+pip/venv) stays on $PATH for one-liners —
		// separate from the python image base and the uv plugin (no
		// `uv run python` wrapping, no specific image required). ripgrep,
		// fd-find, and tree also live in search / utilities; ExpandAptCategories
		// dedupes, so selecting agent alongside them is idempotent.
		Description: "jq, yq, ripgrep, fd-find, tree, python3 (+pip/venv)",
		Packages: []string{
			"jq",
			"yq",
			"ripgrep",
			"fd-find",
			"tree",
			"python3",
			"python3-pip",
			"python3-venv",
		},
		DnfPackages: []string{"jq", "yq", "ripgrep", "fd-find", "tree", "python3", "python3-pip"},
		Default:     false,
	},
	{
		ID:          "text-editors",
		Label:       "Text editors",
		Description: "vim, nano",
		Packages:    []string{"vim", "nano"},
		// vim-minimal has vi, which git opens when no editor is set.
		DnfPackages: []string{"vim-enhanced", "vim-minimal", "nano"},
		Default:     true,
	},
	{
		ID:          "vcs",
		Label:       "Version control & SSH",
		Description: "git, openssh-client, gnupg",
		Packages:    []string{"git", "openssh-client", "gnupg"},
		// pinentry asks for gpg's passphrase; gnupg2 only recommends it.
		DnfPackages: []string{"git", "openssh-clients", "gnupg2", "pinentry"},
		Default:     true,
	},
	{
		ID:          "utilities",
		Label:       "General utilities",
		Description: "tree, less, rsync, file, bc, wget, gettext-base, uuid-runtime",
		Packages: []string{
			"tree",
			"less",
			"rsync",
			"file",
			"bc",
			"wget",
			"gettext-base",
			"uuid-runtime",
		},
		DnfPackages: []string{"tree", "less", "rsync", "file", "bc", "wget", "gettext", "util-linux"},
		Default:     true,
	},
	{
		ID:          "compression",
		Label:       "Compression",
		Description: "zip, unzip, xz-utils, tar, gzip, bzip2",
		Packages:    []string{"zip", "unzip", "xz-utils", "tar", "gzip", "bzip2"},
		DnfPackages: []string{"zip", "unzip", "xz", "tar", "gzip", "bzip2"},
		Default:     true,
	},
	{
		ID:          "build",
		Label:       "Build essentials",
		Description: "build-essential, pkg-config, make, patch",
		Packages:    []string{"build-essential", "pkg-config", "make", "patch"},
		DnfPackages: []string{"gcc", "gcc-c++", "make", "pkgconf-pkg-config", "patch"},
		Default:     true,
	},
	{
		ID:          "search",
		Label:       "Search & navigation",
		Description: "fzf, ripgrep, bat, fd-find",
		Packages:    []string{"fzf", "ripgrep", "bat", "fd-find"},
		DnfPackages: []string{"fzf", "ripgrep", "bat", "fd-find"},
		Default:     false,
	},
	{
		ID:          "network",
		Label:       "Network tools",
		Description: "netcat-openbsd, dnsutils, traceroute, iproute2, iputils-ping, net-tools",
		Packages: []string{
			"netcat-openbsd",
			"dnsutils",
			"traceroute",
			"iproute2",
			"iputils-ping",
			"net-tools",
		},
		DnfPackages: []string{"nmap-ncat", "bind-utils", "traceroute", "iproute", "iputils", "net-tools"},
		Default:     false,
	},
	{
		ID:          "monitoring",
		Label:       "System monitoring",
		Description: "htop, iotop, ncdu, procps",
		Packages:    []string{"htop", "iotop", "ncdu", "procps"},
		DnfPackages: []string{"htop", "iotop", "ncdu", "procps-ng"},
		Default:     false,
	},
	{
		ID:    "dev-tools",
		Label: "Developer tools",
		// git-lfs: large-file storage (ML models, media, HF / Civitai assets).
		// strace: trace syscalls of a stuck process inside the container.
		// tmux: terminal multiplexer so long-running builds / training survive
		// a `docker exec` disconnect and pane splits let you watch logs and a
		// server side-by-side.
		Description: "git-lfs, strace, tmux",
		Packages:    []string{"git-lfs", "strace", "tmux"},
		DnfPackages: []string{"git-lfs", "strace", "tmux"},
		Default:     false,
	},
}

// PackagesOn returns the category's packages by the names image installs them
// with, without those its repositories lack.
func (c AptCategory) PackagesOn(image config.Image) []string {
	if image.Family != config.FamilyDnf {
		return c.Packages
	}
	var out []string
	for _, pkg := range c.DnfPackages {
		if !image.Lacks(pkg) {
			out = append(out, pkg)
		}
	}
	return out
}

// DescriptionOn returns what the multi-select shows beside the label on image.
func (c AptCategory) DescriptionOn(image config.Image) string {
	if image.Family != config.FamilyDnf {
		return c.Description
	}
	return strings.Join(c.PackagesOn(image), ", ")
}

// AptCategoryByID returns nil when id is not in AptCategories.
func AptCategoryByID(id string) *AptCategory {
	for i := range AptCategories {
		if AptCategories[i].ID == id {
			return &AptCategories[i]
		}
	}
	return nil
}

// DefaultAptCategoryIDs preserves catalog order.
func DefaultAptCategoryIDs() []string {
	var ids []string
	for _, c := range AptCategories {
		if c.Default {
			ids = append(ids, c.ID)
		}
	}
	return ids
}

// ExpandAptCategories returns the packages of the categories on image. It
// dedupes packages and skips unknown IDs.
func ExpandAptCategories(ids []string, image config.Image) []string {
	seen := make(map[string]struct{})
	var pkgs []string
	for _, id := range ids {
		cat := AptCategoryByID(id)
		if cat == nil {
			continue
		}
		for _, pkg := range cat.PackagesOn(image) {
			if _, ok := seen[pkg]; ok {
				continue
			}
			seen[pkg] = struct{}{}
			pkgs = append(pkgs, pkg)
		}
	}
	return pkgs
}
