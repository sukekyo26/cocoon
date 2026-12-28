package packagecategories_test

import (
	"reflect"
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/packagecategories"
)

var debianImage, _ = config.FindImage("debian")

func TestByID(t *testing.T) {
	t.Parallel()

	if got := packagecategories.ByID("text-editors"); got == nil || got.ID != "text-editors" {
		t.Fatalf("text-editors lookup failed: %#v", got)
	}
	if got := packagecategories.ByID("vcs"); got == nil || got.ID != "vcs" {
		t.Fatalf("vcs lookup failed: %#v", got)
	}
	if got := packagecategories.ByID("utilities"); got == nil || got.ID != "utilities" {
		t.Fatalf("utilities lookup failed: %#v", got)
	}
	if got := packagecategories.ByID("does-not-exist"); got != nil {
		t.Fatalf("expected nil for unknown id, got %#v", got)
	}
}

func TestDefaultIDs(t *testing.T) {
	t.Parallel()

	got := packagecategories.DefaultIDs()
	want := []string{"text-editors", "vcs", "utilities", "compression", "build"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("default ids: got %v, want %v", got, want)
	}
}

func TestExpandDeduplicates(t *testing.T) {
	t.Parallel()

	got := packagecategories.Expand([]string{"text-editors", "text-editors", "compression"}, debianImage)
	want := []string{"vim", "nano", "zip", "unzip", "xz-utils", "tar", "gzip", "bzip2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expanded packages: got %v, want %v", got, want)
	}
}

func TestExpandIgnoresUnknown(t *testing.T) {
	t.Parallel()

	got := packagecategories.Expand([]string{"text-editors", "does-not-exist"}, debianImage)
	want := []string{"vim", "nano"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expanded packages: got %v, want %v", got, want)
	}
}

func TestExpandNewCategories(t *testing.T) {
	t.Parallel()

	// Pin the contents of vcs / utilities so future drift is caught at CI
	// rather than at `apt-get install` time inside a built image.
	got := packagecategories.Expand([]string{"vcs", "utilities"}, debianImage)
	want := []string{
		"git", "openssh-client", "gnupg",
		"tree", "less", "rsync", "file", "bc", "wget", "gettext-base", "uuid-runtime",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("vcs+utilities packages: got %v, want %v", got, want)
	}
}

func TestExpandDevTools(t *testing.T) {
	t.Parallel()

	// dev-tools is default OFF; pin its package list so a silent reorder /
	// addition is caught at CI rather than at `apt-get install` time.
	got := packagecategories.Expand([]string{"dev-tools"}, debianImage)
	want := []string{"git-lfs", "strace", "tmux"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("dev-tools packages: got %v, want %v", got, want)
	}
	// Sanity: dev-tools must NOT be in the default-on set.
	for _, id := range packagecategories.DefaultIDs() {
		if id == "dev-tools" {
			t.Fatal("dev-tools is in DefaultIDs but must be default OFF")
		}
	}
}

func TestExpandAgent(t *testing.T) {
	t.Parallel()

	// agent is the AI-agent bundle (default OFF); pin its package list and
	// order so a silent change is caught at CI rather than at `apt-get install`
	// time inside a built image.
	got := packagecategories.Expand([]string{"agent"}, debianImage)
	want := []string{
		"jq", "yq", "ripgrep", "fd-find", "tree",
		"python3", "python3-pip", "python3-venv",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("agent packages: got %v, want %v", got, want)
	}
	// Sanity: agent must NOT be in the default-on set (opt-in only).
	for _, id := range packagecategories.DefaultIDs() {
		if id == "agent" {
			t.Fatal("agent is in DefaultIDs but must be default OFF")
		}
	}
}

func TestExpandAgentDedupesWithNeighbors(t *testing.T) {
	t.Parallel()

	// agent overlaps search (ripgrep, fd-find) and utilities (tree). The doc
	// claim is that selecting agent alongside them is idempotent: each shared
	// package appears exactly once, in first-seen order.
	got := packagecategories.Expand([]string{"agent", "search", "utilities"}, debianImage)
	want := []string{
		"jq", "yq", "ripgrep", "fd-find", "tree",
		"python3", "python3-pip", "python3-venv",
		"fzf", "bat",
		"less", "rsync", "file", "bc", "wget", "gettext-base", "uuid-runtime",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("agent+search+utilities packages: got %v, want %v", got, want)
	}
}

// TestPackagesOn pins that each category gives an image the names of its own
// package manager, leaving out what the image's repositories lack.
func TestPackagesOn(t *testing.T) {
	t.Parallel()
	al, _ := config.FindImage("amazonlinux")
	for _, c := range packagecategories.All {
		if len(c.PackagesOn(debianImage)) == 0 || len(c.PackagesOn(al)) == 0 {
			t.Errorf("category %s has no package on one of the images", c.ID)
		}
		for _, pkg := range c.PackagesOn(al) {
			if al.Lacks(pkg) {
				t.Errorf("category %s asks amazonlinux for %s, which it lacks", c.ID, pkg)
			}
		}
	}
	got := packagecategories.Expand([]string{"text-editors", "compression"}, al)
	want := []string{"vim-enhanced", "vim-minimal", "nano", "zip", "unzip", "xz", "tar", "gzip", "bzip2"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("expanded packages: got %v, want %v", got, want)
	}
}
