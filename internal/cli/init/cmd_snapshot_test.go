//nolint:testpackage // shares pinEnglish helper with cmd_test.go
package initcli

import (
	"flag"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/e2edata"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite testdata/init/*.cocoon.toml from current init output")

// fullPreset returns the --plugins and --plugin-versions values that
// e2e/docker-roundtrip.sh builds for a full preset: every catalog plugin not in
// exclude, and the pin_entries of those plugins.
func fullPreset(t *testing.T, exclude []string) (plugins, pins string) {
	t.Helper()
	var ids []string
	for _, id := range slices.Sorted(maps.Keys(loadPluginsForTest(t))) {
		if !slices.Contains(exclude, id) {
			ids = append(ids, id)
		}
	}
	var enabledPins []string
	for _, pin := range e2edata.PinEntries(t, "../../../e2e/docker-roundtrip.sh") {
		if id, _, _ := strings.Cut(pin, "="); slices.Contains(ids, id) {
			enabledPins = append(enabledPins, pin)
		}
	}
	return strings.Join(ids, ","), strings.Join(enabledPins, ",")
}

// TestRunInit_Snapshot pins `cocoon init --yes` output across a matrix of
// flag combinations. Re-run with `-update-golden` after intentional writer
// or i18n changes and review the diff before committing.
func TestRunInit_Snapshot(t *testing.T) {
	arm64Exclude := e2edata.IDs(t, "../../../e2e/arm64-exclude.txt")
	amd64Plugins, amd64Pins := fullPreset(t, nil)
	arm64Plugins, arm64Pins := fullPreset(t, arm64Exclude)
	cases := []struct {
		name   string
		golden string
		args   []string
	}{
		{
			name:   "default",
			golden: "default.cocoon.toml",
			args: []string{
				"--yes", "--service-name", "dev", "--username", "dev",
				"--image", "ubuntu", "--image-version", "22.04",
				"--mount-root", ".", "--devcontainer=false",
				"--package-categories", "text-editors,vcs,utilities,compression,build",
			},
		},
		{
			// Same shape as `default` but with --certificates so the live
			// [certificates] enable=true section is emitted instead of the
			// commented template. Pins the opt-in branch end-to-end.
			name:   "default-with-certificates",
			golden: "default-with-certificates.cocoon.toml",
			args: []string{
				"--yes", "--service-name", "dev", "--username", "dev",
				"--image", "ubuntu", "--image-version", "22.04",
				"--mount-root", ".", "--devcontainer=false", "--certificates",
				"--package-categories", "text-editors,vcs,utilities,compression,build",
			},
		},
		{
			// --sudo password emits the live [container.sudo] mode = "password"
			// block; the [container.security_opt] section stays commented.
			name:   "sudo-password",
			golden: "sudo-password.cocoon.toml",
			args: []string{
				"--yes", "--service-name", "dev", "--username", "dev",
				"--image", "ubuntu", "--image-version", "22.04",
				"--mount-root", ".", "--devcontainer=false", "--sudo", "password",
				"--package-categories", "text-editors,vcs,utilities,compression,build",
			},
		},
		{
			// --sudo none emits the live [container.security_opt]
			// no_new_privileges = true block; the [container.sudo] section
			// stays commented.
			name:   "sudo-none",
			golden: "sudo-none.cocoon.toml",
			args: []string{
				"--yes", "--service-name", "dev", "--username", "dev",
				"--image", "ubuntu", "--image-version", "22.04",
				"--mount-root", ".", "--devcontainer=false", "--sudo", "none",
				"--package-categories", "text-editors,vcs,utilities,compression,build",
			},
		},
		{
			name:   "plugins-amd64-full",
			golden: "plugins-amd64-full.cocoon.toml",
			args: []string{
				"--yes", "--service-name", "dev", "--username", "dev",
				"--image", "ubuntu", "--image-version", "22.04",
				"--mount-root", ".", "--devcontainer=false",
				"--package-categories", "text-editors,vcs,utilities,compression,build",
				"--plugins", amd64Plugins, "--plugin-versions", amd64Pins,
				// Mirrors the e2e amd64-full preset's --plugin-methods so the
				// snapshot stays in lockstep with what the real Docker
				// round-trip generates. arm64-full intentionally omits this
				// flag (its e2e counterpart exercises rtk's default installer
				// method).
				"--plugin-methods", "rtk=binary",
			},
		},
		{
			name:   "plugins-arm64-full",
			golden: "plugins-arm64-full.cocoon.toml",
			args: []string{
				"--yes", "--service-name", "dev", "--username", "dev",
				"--image", "ubuntu", "--image-version", "22.04",
				"--mount-root", ".", "--devcontainer=false",
				"--package-categories", "text-editors,vcs,utilities,compression,build",
				"--plugins", arm64Plugins, "--plugin-versions", arm64Pins,
			},
		},
		{
			name:   "plugins-versions-minimal",
			golden: "plugins-versions-minimal.cocoon.toml",
			args: []string{
				"--yes", "--service-name", "dev", "--username", "dev",
				"--image", "ubuntu", "--image-version", "22.04",
				"--mount-root", ".", "--devcontainer=false",
				"--package-categories", "text-editors,vcs,utilities,compression,build",
				"--plugins", "go,uv",
				"--plugin-versions", "go=1.23.4,uv=0.5.7",
			},
		},
		{
			// Pins the active [ports] block path: --ports promotes the
			// commented-out template to a live `forward = [...]` array.
			// Exercises every accepted short-form variant so a regex /
			// validator drift will surface here as a deliberate diff.
			name:   "ports-set",
			golden: "ports-set.cocoon.toml",
			args: []string{
				"--yes", "--service-name", "dev", "--username", "dev",
				"--image", "ubuntu", "--image-version", "22.04",
				"--mount-root", ".", "--devcontainer=false",
				"--package-categories", "text-editors,vcs,utilities,compression,build",
				"--ports",
				"3000,3000-3005,8000:8000,9090-9091:8080-8081,49100:22," +
					"127.0.0.1:8001:8001,127.0.0.1:5000-5010:5000-5010,6060:6060/udp",
			},
		},
		{
			// An image that uses dnf: [dnf] in place of [apt], the packages by
			// their dnf names, and none the image's repositories lack.
			name:   "dnf",
			golden: "dnf.cocoon.toml",
			args: []string{
				"--yes", "--service-name", "dev", "--username", "dev",
				"--image", "amazonlinux", "--image-version", "2023",
				"--mount-root", ".", "--devcontainer=false",
				"--package-categories", "agent,text-editors,vcs,utilities,compression,build,search,network,monitoring,dev-tools",
			},
		},
		{
			// node image with the default-on path fix pins the PATH entry,
			// the [[container.skel]] entry that seeds ~/.npmrc with npm's
			// prefix, and the auto-comments that explain why they exist.
			name:   "image-path-fix-node",
			golden: "image-path-fix-node.cocoon.toml",
			args: []string{
				"--yes", "--service-name", "dev", "--username", "dev",
				"--image", "node", "--image-version", "22-bookworm-slim",
				"--mount-root", ".", "--devcontainer=false",
				"--package-categories", "text-editors,vcs,utilities,compression,build",
			},
		},
		{
			// golang exercises the single-PATH-entry shape so a regression
			// that drops the PATH entry stays caught.
			name:   "image-path-fix-golang",
			golden: "image-path-fix-golang.cocoon.toml",
			args: []string{
				"--yes", "--service-name", "dev", "--username", "dev",
				"--image", "golang", "--image-version", "1.25-bookworm",
				"--mount-root", ".", "--devcontainer=false",
				"--package-categories", "text-editors,vcs,utilities,compression,build",
			},
		},
		{
			// rust exercises CARGO_INSTALL_ROOT in [container.env] so the
			// rustup-safe variant (which leaves CARGO_HOME to the image) cannot
			// silently flip to the CARGO_HOME spelling on a future refactor.
			name:   "image-path-fix-rust",
			golden: "image-path-fix-rust.cocoon.toml",
			args: []string{
				"--yes", "--service-name", "dev", "--username", "dev",
				"--image", "rust", "--image-version", "1.93-bookworm",
				"--mount-root", ".", "--devcontainer=false",
				"--package-categories", "text-editors,vcs,utilities,compression,build",
			},
		},
		{
			// python pins the "env-only, no volumes" asymmetry: $HOME/.local
			// is already covered by the reserved `local:` named volume, so
			// no active [volumes] block is emitted and the commented-out
			// template stays in place.
			name:   "image-path-fix-python",
			golden: "image-path-fix-python.cocoon.toml",
			args: []string{
				"--yes", "--service-name", "dev", "--username", "dev",
				"--image", "python", "--image-version", "3.13-slim-bookworm",
				"--mount-root", ".", "--devcontainer=false",
				"--package-categories", "text-editors,vcs,utilities,compression,build",
			},
		},
		{
			// --image-path-fix=false on node pins the opt-out path so the
			// auto-comment + [container.shell.env] block stays absent when
			// the user opts out explicitly.
			name:   "image-path-fix-disabled",
			golden: "image-path-fix-disabled.cocoon.toml",
			args: []string{
				"--yes", "--service-name", "dev", "--username", "dev",
				"--image", "node", "--image-version", "22-bookworm-slim",
				"--mount-root", ".", "--devcontainer=false", "--image-path-fix=false",
				"--package-categories", "text-editors,vcs,utilities,compression,build",
			},
		},
	}

	// Resolve goldenDir to an absolute path BEFORE t.Chdir below, otherwise
	// "testdata/..." would resolve against the t.TempDir() and the golden
	// would be written into (and read from) the disposable workspace.
	pkgWD, wdErr := os.Getwd()
	if wdErr != nil {
		t.Fatalf("getwd: %v", wdErr)
	}
	goldenDir := filepath.Join(pkgWD, "testdata", "init")

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pinEnglish(t)
			work := t.TempDir()
			t.Chdir(work)

			cmd := NewCommand(io.Discard, io.Discard)
			cmd.SetArgs(tc.args)
			if err := cmd.Execute(); err != nil {
				t.Fatalf("init %s: %v", tc.name, err)
			}
			got, err := os.ReadFile(filepath.Join(work, "cocoon.toml"))
			if err != nil {
				t.Fatalf("read cocoon.toml: %v", err)
			}

			goldenPath := filepath.Join(goldenDir, tc.golden)
			if *updateGolden {
				if mkErr := os.MkdirAll(goldenDir, 0o755); mkErr != nil {
					t.Fatalf("mkdir golden: %v", mkErr)
				}
				// gosec G304/G703: goldenPath is built from a hardcoded
				// tc.golden filename; the only attacker-controlled path
				// would be the package wd, which is the test runner's
				// own checkout — not a meaningful threat surface.
				if werr := os.WriteFile(goldenPath, got, 0o600); werr != nil { //nolint:gosec // golden path from a hardcoded name
					t.Fatalf("write golden: %v", werr)
				}
				return
			}
			want, err := os.ReadFile(goldenPath)
			if err != nil {
				t.Fatalf("read golden %s: %v (run with -update-golden to create)", goldenPath, err)
			}
			if string(got) != string(want) {
				t.Errorf("cocoon.toml mismatch for %s (run `just regen-snapshots` if the change is intended)\n--- got ---\n%s\n--- want ---\n%s",
					tc.name, got, want)
			}
		})
	}
}
