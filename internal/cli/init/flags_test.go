//nolint:testpackage // exercises unexported applyFlags / applyDefaults helpers.
package initcli

import (
	"errors"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/config"
)

func TestApplyFlags_AllValid(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	flags := initFlags{
		AutoYes: true, ServiceName: "myapp", Username: "dev",
		Image: "ubuntu", ImageVersion: "24.04", MountRoot: "..",
		Devcontainer: false, DevcontainerSet: true,
		PackageCategories: "text-editors,build", Force: false,
	}
	ans, err := applyFlags(&flags, plugins)
	if err != nil {
		t.Fatalf("applyFlags: %v", err)
	}
	if ans.ServiceName != "myapp" {
		t.Errorf("ServiceName = %q", ans.ServiceName)
	}
	if ans.Username != "dev" {
		t.Errorf("Username = %q", ans.Username)
	}
	if ans.Image != "ubuntu" || !ans.ImageSet {
		t.Errorf("Image = %q ImageSet=%v", ans.Image, ans.ImageSet)
	}
	if ans.ImageVersion != "24.04" || !ans.ImageVersionSet {
		t.Errorf("ImageVersion = %q ImageVersionSet=%v", ans.ImageVersion, ans.ImageVersionSet)
	}
	if ans.MountRoot != ".." || !ans.MountRootSet {
		t.Errorf("MountRoot = %q MountRootSet=%v", ans.MountRoot, ans.MountRootSet)
	}
	if ans.Devcontainer || !ans.DevcontainerSet {
		t.Errorf("Devcontainer=%v DevcontainerSet=%v", ans.Devcontainer, ans.DevcontainerSet)
	}
	if !ans.PackageCategoriesSet || len(ans.PackageCategories) != 2 {
		t.Errorf("PackageCategories=%v PackageCategoriesSet=%v", ans.PackageCategories, ans.PackageCategoriesSet)
	}
}

func TestApplyFlags_UnsetLeavesZero(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	ans, err := applyFlags(&initFlags{}, plugins)
	if err != nil {
		t.Fatalf("applyFlags: %v", err)
	}
	if ans.ServiceName != "" || ans.Username != "" || ans.ImageSet || ans.ImageVersionSet ||
		ans.MountRootSet || ans.DevcontainerSet || ans.PackageCategoriesSet {
		t.Errorf("expected fully zero answers, got %+v", ans)
	}
}

func TestApplyFlags_InvalidServiceName(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	for _, bad := range []string{"BAD", "with space", "1leading", "_under", "s"} {
		_, err := applyFlags(&initFlags{ServiceName: bad}, plugins)
		if !errors.Is(err, clihelpers.ErrUsage) {
			t.Errorf("%q → expected ErrUsage, got %v", bad, err)
		}
	}
}

func TestApplyFlags_InvalidUsername(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	for _, bad := range []string{"BAD", "with space", "1leading"} {
		_, err := applyFlags(&initFlags{Username: bad}, plugins)
		if !errors.Is(err, clihelpers.ErrUsage) {
			t.Errorf("%q → expected ErrUsage, got %v", bad, err)
		}
	}
}

func TestApplyFlags_InvalidImage(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	_, err := applyFlags(&initFlags{Image: "alpine"}, plugins)
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Errorf("expected ErrUsage for unknown --image, got %v", err)
	}
}

func TestApplyFlags_ImageVersionWithoutImage(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	_, err := applyFlags(&initFlags{ImageVersion: "24.04"}, plugins)
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Errorf("--image-version without --image should be ErrUsage, got %v", err)
	}
}

// TestApplyFlags_ImageVersionBadFormat: spaces, slashes, colons must be
// rejected at the flag layer so the user sees a clear error before
// `cocoon gen` runs.
func TestApplyFlags_ImageVersionBadFormat(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	for _, bad := range []string{"with space", "ubuntu/22.04", "node:24", "tab\there", ""} {
		if bad == "" {
			continue // empty means "flag not set", which is allowed
		}
		_, err := applyFlags(&initFlags{Image: "ubuntu", ImageVersion: bad}, plugins)
		if !errors.Is(err, clihelpers.ErrUsage) {
			t.Errorf("bad image-version %q should be ErrUsage, got %v", bad, err)
		}
	}
}

// TestApplyFlags_ImageVersionAcceptsOffWhitelist: any tag matching
// rxImageVersionInput is accepted even when not in the image's Tags.
// This lets users pin patch tags or new minors without waiting for a release.
func TestApplyFlags_ImageVersionAcceptsOffWhitelist(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	for _, tag := range []string{"1.26.4-bookworm", "26-bookworm-slim", "edge"} {
		ans, err := applyFlags(&initFlags{Image: "golang", ImageVersion: tag}, plugins)
		if err != nil {
			t.Errorf("off-whitelist tag %q should be accepted, got %v", tag, err)
			continue
		}
		if ans.ImageVersion != tag || !ans.ImageVersionSet {
			t.Errorf("got %+v", ans)
		}
	}
}

// TestApplyFlags_ImageVersionOfUnsupportedRelease pins that a tag cocoon gen
// would refuse is a usage error of init already.
func TestApplyFlags_ImageVersionOfUnsupportedRelease(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	for tag, ok := range map[string]bool{"2023": true, "2023.12.20261219.0": true, "2": false, "latest": false, "2023-minimal": false} {
		_, err := applyFlags(&initFlags{Image: "amazonlinux", ImageVersion: tag}, plugins)
		if ok && err != nil {
			t.Errorf("%q: %v", tag, err)
		}
		if !ok && !errors.Is(err, clihelpers.ErrUsage) {
			t.Errorf("%q: err = %v, want ErrUsage", tag, err)
		}
	}
}

func TestApplyFlags_ImageVersionWhitelistedPair(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	ans, err := applyFlags(&initFlags{Image: "debian", ImageVersion: "13"}, plugins)
	if err != nil {
		t.Fatalf("applyFlags: %v", err)
	}
	if ans.ImageVersion != "13" || !ans.ImageVersionSet {
		t.Errorf("got %+v", ans)
	}
}

func TestApplyFlags_InvalidMountRoot(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	for _, mountRoot := range []string{"/abs", "../foo", "foo", "./..", "..."} {
		_, err := applyFlags(&initFlags{MountRoot: mountRoot}, plugins)
		if !errors.Is(err, clihelpers.ErrUsage) {
			t.Errorf("--mount-root %q: expected ErrUsage, got %v", mountRoot, err)
		}
	}
}

func TestApplyFlags_MountRootAccepted(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	for _, mountRoot := range []string{".", "..", "../..", "../../.."} {
		ans, err := applyFlags(&initFlags{MountRoot: mountRoot}, plugins)
		if err != nil {
			t.Errorf("--mount-root %q rejected: %v", mountRoot, err)
			continue
		}
		if ans.MountRoot != mountRoot || !ans.MountRootSet {
			t.Errorf("MountRoot = %q MountRootSet=%v want %q true", ans.MountRoot, ans.MountRootSet, mountRoot)
		}
	}
}

func TestApplyFlags_DirAccepted(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	for _, dir := range []string{"workspace", "myapp", "work/myapp", "a/b/c"} {
		ans, err := applyFlags(&initFlags{Dir: dir}, plugins)
		if err != nil {
			t.Errorf("--dir %q rejected: %v", dir, err)
			continue
		}
		if ans.Dir != dir || !ans.DirSet {
			t.Errorf("Dir = %q DirSet=%v want %q true", ans.Dir, ans.DirSet, dir)
		}
	}
}

func TestApplyFlags_DirRejected(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	for _, dir := range []string{"/abs", "trail/", "a/../b", "a b", ".."} {
		_, err := applyFlags(&initFlags{Dir: dir}, plugins)
		if !errors.Is(err, clihelpers.ErrUsage) {
			t.Errorf("--dir %q: expected ErrUsage, got %v", dir, err)
		}
	}
}

// TestApplyFlags_Devcontainer pins that the typed value is taken, false
// included, and that an untyped flag leaves the answer for the prompt.
func TestApplyFlags_Devcontainer(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	ans, err := applyFlags(&initFlags{Devcontainer: true, DevcontainerSet: true}, plugins)
	if err != nil || !ans.Devcontainer || !ans.DevcontainerSet {
		t.Errorf("--devcontainer should set true: %v %+v", err, ans)
	}
	ans, err = applyFlags(&initFlags{Devcontainer: false, DevcontainerSet: true}, plugins)
	if err != nil || ans.Devcontainer || !ans.DevcontainerSet {
		t.Errorf("--devcontainer=false should set false: %v %+v", err, ans)
	}
	ans, err = applyFlags(&initFlags{}, plugins)
	if err != nil || ans.DevcontainerSet {
		t.Errorf("an untyped --devcontainer should leave the answer unset: %v %+v", err, ans)
	}
}

func TestApplyFlags_Sudo(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	// Each valid --sudo value flows into Sudo/SudoSet; an unknown value is a
	// usage error (runInit surfaces it before any cocoon.toml is written).
	for _, mode := range []string{"nopasswd", "password", "none"} {
		ans, err := applyFlags(&initFlags{Sudo: mode}, plugins)
		if err != nil || ans.Sudo != mode || !ans.SudoSet {
			t.Errorf("--sudo %q should set Sudo=%q SudoSet=true: %v %+v", mode, mode, err, ans)
		}
	}
	if _, err := applyFlags(&initFlags{Sudo: "bogus"}, plugins); !errors.Is(err, clihelpers.ErrUsage) {
		t.Errorf("--sudo bogus should be ErrUsage, got %v", err)
	}
}

func TestApplyFlags_UnknownPackageCategory(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	_, err := applyFlags(&initFlags{PackageCategories: "text-editors,not-a-real-category"}, plugins)
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Errorf("expected ErrUsage for unknown package category, got %v", err)
	}
}

func TestApplyFlags_PackageCategoriesWhitespace(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	ans, err := applyFlags(&initFlags{PackageCategories: " text-editors , build , "}, plugins)
	if err != nil {
		t.Fatalf("applyFlags: %v", err)
	}
	if len(ans.PackageCategories) != 2 || ans.PackageCategories[0] != "text-editors" || ans.PackageCategories[1] != "build" {
		t.Errorf("got %v", ans.PackageCategories)
	}
}

func TestApplyFlags_ShellValid(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	for _, sh := range []string{"bash", "zsh"} {
		ans, err := applyFlags(&initFlags{Shell: sh}, plugins)
		if err != nil {
			t.Errorf("--shell %q: %v", sh, err)
			continue
		}
		if ans.Shell != sh || !ans.ShellSet {
			t.Errorf("--shell %q: ans.Shell=%q ShellSet=%v", sh, ans.Shell, ans.ShellSet)
		}
	}
}

func TestApplyFlags_InvalidShell(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	for _, bad := range []string{"csh", "tcsh", "sh", "BASH", "fish"} {
		_, err := applyFlags(&initFlags{Shell: bad}, plugins)
		if !errors.Is(err, clihelpers.ErrUsage) {
			t.Errorf("--shell %q: expected ErrUsage, got %v", bad, err)
		}
	}
}

func TestApplyDefaults_RequiresServiceName(t *testing.T) {
	t.Parallel()
	_, err := applyDefaults(initAnswers{Username: "dev"})
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Errorf("--yes without service_name should be ErrUsage, got %v", err)
	}
}

func TestApplyDefaults_RequiresUsername(t *testing.T) {
	t.Parallel()
	_, err := applyDefaults(initAnswers{ServiceName: "svc"})
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Errorf("--yes without username should be ErrUsage, got %v", err)
	}
}

func TestApplyDefaults_FillsMissingDefaults(t *testing.T) {
	t.Parallel()
	ans, err := applyDefaults(initAnswers{ServiceName: "svc", Username: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	if ans.Image != "debian" || !ans.ImageSet {
		t.Errorf("Image default = %q ImageSet=%v", ans.Image, ans.ImageSet)
	}
	if ans.ImageVersion != "12" || !ans.ImageVersionSet {
		t.Errorf("ImageVersion default = %q", ans.ImageVersion)
	}
	if ans.MountRoot != "." || !ans.MountRootSet {
		t.Errorf("MountRoot default = %q", ans.MountRoot)
	}
	if !ans.Devcontainer || !ans.DevcontainerSet {
		t.Errorf("Devcontainer default = %v", ans.Devcontainer)
	}
	if !ans.PackageCategoriesSet || len(ans.PackageCategories) == 0 {
		t.Errorf("PackageCategories default empty: %v", ans.PackageCategories)
	}
	if ans.Shell != "bash" || !ans.ShellSet {
		t.Errorf("Shell default = %q ShellSet=%v", ans.Shell, ans.ShellSet)
	}
	if ans.Sudo != config.SudoModeNoPasswd || !ans.SudoSet {
		t.Errorf("Sudo default = %q SudoSet=%v (want nopasswd/true)", ans.Sudo, ans.SudoSet)
	}
}

// TestApplyImagePathFixFlags_RequiresImage pins the upfront gate: the
// fix is image-specific, so passing the flag without --image must
// surface as a usage error that names the missing requirement instead
// of falling through to imagePathFixApplies("") and reporting the
// confusing "--image=\"\" has no fix". Mirrors --image-version's
// "requires --image" dependency.
func TestApplyImagePathFixFlags_RequiresImage(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	for _, flag := range []struct {
		name    string
		mutate  func(*initFlags)
		needles []string
	}{
		{
			name:    "--image-path-fix",
			mutate:  func(f *initFlags) { f.ImagePathFix, f.ImagePathFixSet = true, true },
			needles: []string{"--image-path-fix", "requires --image"},
		},
		{
			name:    "--image-path-fix=false",
			mutate:  func(f *initFlags) { f.ImagePathFixSet = true },
			needles: []string{"--image-path-fix=false", "requires --image"},
		},
	} {
		t.Run(flag.name, func(t *testing.T) {
			t.Parallel()
			f := &initFlags{}
			flag.mutate(f)
			_, err := applyFlags(f, plugins)
			if !errors.Is(err, clihelpers.ErrUsage) {
				t.Fatalf("want ErrUsage, got %v", err)
			}
			for _, needle := range flag.needles {
				if !strings.Contains(err.Error(), needle) {
					t.Errorf("error %q should mention %q", err, needle)
				}
			}
		})
	}
}

// TestApplyImagePathFixFlags_RejectsNonApplicableImage pins the gate
// that prevents --image-path-fix (true or false) from being a
// silent no-op against images that have no fix entry (ubuntu, debian).
// A scripted invocation with a typo'd image name surfaces as ErrUsage
// instead of writing an inconsistent cocoon.toml.
func TestApplyImagePathFixFlags_RejectsNonApplicableImage(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	for _, image := range []string{"ubuntu", "debian"} {
		_, err := applyFlags(&initFlags{Image: image, ImagePathFix: true, ImagePathFixSet: true}, plugins)
		if !errors.Is(err, clihelpers.ErrUsage) {
			t.Errorf("--image=%s --image-path-fix: want ErrUsage, got %v", image, err)
		}
		_, err = applyFlags(&initFlags{Image: image, ImagePathFixSet: true}, plugins)
		if !errors.Is(err, clihelpers.ErrUsage) {
			t.Errorf("--image=%s --image-path-fix=false: want ErrUsage, got %v", image, err)
		}
	}
}

// TestApplyImagePathFixFlags_AcceptsLanguageImages pins that each
// language image in imagePathFixes accepts both flag values and
// produces the right (ImagePathFix, ImagePathFixSet) tuple.
func TestApplyImagePathFixFlags_AcceptsLanguageImages(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	for _, image := range []string{"node", "python", "golang", "rust"} {
		ans, err := applyFlags(&initFlags{Image: image, ImagePathFix: true, ImagePathFixSet: true}, plugins)
		if err != nil {
			t.Errorf("--image=%s --image-path-fix: %v", image, err)
		}
		if !ans.ImagePathFix || !ans.ImagePathFixSet {
			t.Errorf("--image=%s --image-path-fix: got fix=%v set=%v",
				image, ans.ImagePathFix, ans.ImagePathFixSet)
		}
		ans, err = applyFlags(&initFlags{Image: image, ImagePathFixSet: true}, plugins)
		if err != nil {
			t.Errorf("--image=%s --image-path-fix=false: %v", image, err)
		}
		if ans.ImagePathFix || !ans.ImagePathFixSet {
			t.Errorf("--image=%s --image-path-fix=false: got fix=%v set=%v",
				image, ans.ImagePathFix, ans.ImagePathFixSet)
		}
	}
}

// TestApplyDefaults_ImagePathFix_DefaultsOnForLanguageImages pins the
// --yes contract: language images get ImagePathFix=true (so scripts get
// the safe-by-default behavior the interactive prompt offers), and
// ubuntu/debian stay false.
func TestApplyDefaults_ImagePathFix_DefaultsOnForLanguageImages(t *testing.T) {
	t.Parallel()
	cases := []struct {
		image string
		want  bool
	}{
		{"ubuntu", false},
		{"debian", false},
		{"node", true},
		{"python", true},
		{"golang", true},
		{"rust", true},
	}
	for _, tc := range cases {
		t.Run(tc.image, func(t *testing.T) {
			t.Parallel()
			in := initAnswers{
				ServiceName: "svc", Username: "dev",
				Image: tc.image, ImageSet: true,
			}
			ans, err := applyDefaults(in)
			if err != nil {
				t.Fatalf("applyDefaults: %v", err)
			}
			if ans.ImagePathFix != tc.want || !ans.ImagePathFixSet {
				t.Errorf("--yes --image=%s: got fix=%v set=%v, want fix=%v",
					tc.image, ans.ImagePathFix, ans.ImagePathFixSet, tc.want)
			}
		})
	}
}

// TestApplyDefaults_ImagePathFix_PreservesExplicitOptOut pins that an
// answer pre-populated by --image-path-fix=false is not overridden by the
// default-on behavior, so applyDefaults' "fill missing" contract holds
// for this field too.
func TestApplyDefaults_ImagePathFix_PreservesExplicitOptOut(t *testing.T) {
	t.Parallel()
	in := initAnswers{
		ServiceName: "svc", Username: "dev",
		Image: "node", ImageSet: true,
		ImagePathFix: false, ImagePathFixSet: true,
	}
	ans, err := applyDefaults(in)
	if err != nil {
		t.Fatalf("applyDefaults: %v", err)
	}
	if ans.ImagePathFix {
		t.Errorf("explicit opt-out (false) must persist: got %v", ans.ImagePathFix)
	}
}

func TestApplyDefaults_PreservesExplicitSettings(t *testing.T) {
	t.Parallel()
	in := initAnswers{
		ServiceName: "svc",
		Username:    "dev",
		Image:       "debian", ImageSet: true,
		ImageVersion: "13", ImageVersionSet: true,
		MountRoot: "..", MountRootSet: true,
		Devcontainer: false, DevcontainerSet: true,
		PackageCategories: []string{"text-editors"}, PackageCategoriesSet: true,
	}
	ans, err := applyDefaults(in)
	if err != nil {
		t.Fatal(err)
	}
	if ans.Image != "debian" || ans.ImageVersion != "13" || ans.MountRoot != ".." ||
		ans.Devcontainer || len(ans.PackageCategories) != 1 {
		t.Errorf("explicit values not preserved: %+v", ans)
	}
}

func TestDefaultImageVersion(t *testing.T) {
	t.Parallel()
	if got := defaultImageVersion("ubuntu"); got != "26.04" {
		t.Errorf("ubuntu default = %q, want 26.04", got)
	}
	if got := defaultImageVersion("debian"); got != "12" {
		t.Errorf("debian default = %q, want 12", got)
	}
	if got := defaultImageVersion("alpine"); got != "" {
		t.Errorf("unknown OS default should be \"\", got %q", got)
	}
}
