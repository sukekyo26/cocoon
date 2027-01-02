package dockerfile_test

import (
	"bytes"
	"cmp"
	"flag"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/dockerfile"
	"github.com/sukekyo26/cocoon/internal/generate/stubtest"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite testdata/*.expected from current generator output")

// TestGenerate_Snapshot pins per-shell parameterization (useradd -s,
// completion init, history setup, rc-loader, cert env exports, plugin
// RC_FILE/LOGIN_SHELL) against the snapshot fixture.
func TestGenerate_Snapshot(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		fixture     string   // "" = snapshot.cocoon.toml
		shell       string   // "" = no [container.shell] section (defaults to bash)
		aptPackages []string // nil = keep the fixture's [apt].packages
		expected    string
	}{
		{name: "default-bash", shell: "", expected: "snapshot.expected"},
		{name: "zsh", shell: "zsh", expected: "snapshot_zsh.expected"},
		{
			name:        "apt-alternatives",
			aptPackages: []string{"libasound2t64 | libasound2", "fonts-noto-cjk", "libgtk-3-0t64 | libgtk-3-0"},
			expected:    "snapshot_apt_alternatives.expected",
		},
		{name: "dnf-bash", fixture: "snapshot-dnf.cocoon.toml", expected: "snapshot_dnf.expected"},
		{name: "dnf-zsh", fixture: "snapshot-dnf.cocoon.toml", shell: "zsh", expected: "snapshot_dnf_zsh.expected"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			root := repoRoot(t)
			wsPath := filepath.Join(root, "tests", "fixtures", cmp.Or(tc.fixture, "snapshot.cocoon.toml"))
			pluginsDir := filepath.Join(root, "internal", "plugin", "catalog")

			ws, err := config.LoadWorkspace(wsPath)
			if err != nil {
				t.Fatalf("load workspace: %v", err)
			}
			if tc.shell != "" {
				shell := tc.shell
				ws.Container.Shell = &config.ContainerShellSpec{Default: &shell}
			}
			if tc.aptPackages != nil {
				ws.Apt.Packages = tc.aptPackages
			}

			plugins, err := plugin.LoadEnabledFromFS(os.DirFS(pluginsDir), ws.Plugins.Enable, "", pluginsDir)
			if err != nil {
				t.Fatalf("load plugins: %v", err)
			}

			ctx := &generate.WorkspaceContext{WS: ws, PluginsFS: os.DirFS(pluginsDir), Plugins: plugins, Warnings: warn.New()}
			got, _, err := dockerfile.Generate(ctx, dockerfile.Options{
				WorkspaceRoot: root,
				// Pin the embedded repo dir so the snapshot does not drift
				// when the local checkout is named something other than
				// "cocoon" (e.g. a sibling worktree).
				RepoDir:  "cocoon",
				Plugins:  plugins,
				Warnings: warn.New(),
			})
			if err != nil {
				t.Fatalf("generate: %v", err)
			}

			path := filepath.Join("testdata", tc.expected)
			if *updateGolden {
				if werr := os.WriteFile(path, []byte(got), 0o600); werr != nil {
					t.Fatalf("update golden: %v", werr)
				}
				return
			}
			wantBytes, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read expected: %v", err)
			}
			if got != string(wantBytes) {
				t.Errorf("Dockerfile mismatch (run with -update-golden to refresh)\n--- got ---\n%s\n--- want ---\n%s", got, string(wantBytes))
			}
		})
	}
}

// aptUserRunHeader / aptPluginRunHeader anchor the two later apt layers.
const (
	aptUserRunHeader   = "# Project-defined [apt].packages"
	aptPluginRunHeader = "# Plugin apt dependencies"
)

// TestGenerate_AptDedupAcrossSections pins the layered apt dedup. base+shell is
// the stable foundation; the [apt] layer dedups only against base+shell, so it
// stays independent of plugin selection. The plugin layer additionally drops
// anything the [apt] layer installs, so a package needed by both the user's
// [apt].packages and a plugin is installed once — in the [apt] layer (which
// runs first) — and omitted from the plugin layer. Within-layer duplicates
// still collapse, and the redundancy warning still fires only for [apt] entries
// that collide with a base package.
//
//nolint:paralleltest // mutates ws (shell/Apt.Packages) per case off the shared fixture
func TestGenerate_AptDedupAcrossSections(t *testing.T) {
	cases := []struct {
		name         string
		shell        string         // "" = default bash
		extras       []string       // [apt].packages override
		totalCount   map[string]int // expected occurrences across ALL apt install RUNs
		inUserRun    []string       // must appear in the [apt] layer
		inPluginRun  []string       // must appear in the plugin layer
		absentUser   []string       // must NOT appear in the [apt] layer
		absentPlugin []string       // must NOT appear in the plugin layer
		warned       []string       // warn.AptRedundant must fire
		notWarned    []string       // warn.AptRedundant must NOT fire
	}{
		{
			// zig contributes jq; the user also lists jq. The [apt] layer wins:
			// jq installs there once and is dropped from the plugin layer.
			name: "extra-overlaps-plugin-user-wins", extras: []string{"jq", "zzz-sentinel"},
			totalCount:   map[string]int{"jq": 1, "zzz-sentinel": 1},
			inUserRun:    []string{"jq", "zzz-sentinel"},
			absentPlugin: []string{"jq"},
			notWarned:    []string{"jq"},
		},
		{
			// sudo is a base package: dropped from the [apt] layer AND warned.
			name: "extra-overlaps-base-dropped-and-warned", extras: []string{"sudo"},
			totalCount: map[string]int{"sudo": 1},
			absentUser: []string{"sudo"},
			warned:     []string{"sudo"},
		},
		{
			// tzdata is a base package even without [locale].timezone, so TZ
			// from [container.shell.env] or docker run works too.
			name: "tzdata-is-base-without-timezone", extras: []string{"tzdata"},
			totalCount: map[string]int{"tzdata": 1},
			absentUser: []string{"tzdata"},
			warned:     []string{"tzdata"},
		},
		{
			// bash-completion is the bash login-shell package: dropped, no warn.
			name: "extra-overlaps-shell-dropped", extras: []string{"bash-completion"},
			totalCount: map[string]int{"bash-completion": 1},
			absentUser: []string{"bash-completion"},
			notWarned:  []string{"bash-completion"},
		},
		{
			// a package listed twice in [apt] collapses within the layer, no warn.
			name: "extra-duplicate-collapses", extras: []string{"cowsay", "cowsay"},
			totalCount: map[string]int{"cowsay": 1},
			inUserRun:  []string{"cowsay"},
			notWarned:  []string{"cowsay"},
		},
		{
			// go and proto both declare build-essential: collapses within the
			// plugin layer (regression guard for plugin↔plugin dedup).
			name: "plugin-duplicate-collapses", extras: nil,
			totalCount:  map[string]int{"build-essential": 1},
			inPluginRun: []string{"build-essential"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sink := warn.New()
			got := generateForDedup(t, tc.shell, tc.extras, sink)
			all := aptInstallPackages(t, got)
			userRun := aptRunPackagesAfter(t, got, aptUserRunHeader)
			pluginRun := aptRunPackagesAfter(t, got, aptPluginRunHeader)

			for name, want := range tc.totalCount {
				if g := countPkg(all, name); g != want {
					t.Errorf("package %q appears %d times across apt RUNs, want %d\n%v", name, g, want, all)
				}
			}
			for _, name := range tc.inUserRun {
				if countPkg(userRun, name) == 0 {
					t.Errorf("package %q missing from the [apt] layer\n%v", name, userRun)
				}
			}
			for _, name := range tc.inPluginRun {
				if countPkg(pluginRun, name) == 0 {
					t.Errorf("package %q missing from the plugin layer\n%v", name, pluginRun)
				}
			}
			for _, name := range tc.absentUser {
				if countPkg(userRun, name) != 0 {
					t.Errorf("package %q must be dropped from the [apt] layer\n%v", name, userRun)
				}
			}
			for _, name := range tc.absentPlugin {
				if countPkg(pluginRun, name) != 0 {
					t.Errorf("package %q must be dropped from the plugin layer (the [apt] layer installs it)\n%v", name, pluginRun)
				}
			}
			for _, name := range tc.warned {
				if !hasAptRedundant(sink, name) {
					t.Errorf("expected warn.AptRedundant for %q, got %v", name, sink.All())
				}
			}
			for _, name := range tc.notWarned {
				if hasAptRedundant(sink, name) {
					t.Errorf("unexpected warn.AptRedundant for %q (warning is base-only)", name)
				}
			}
		})
	}
}

// TestGenerate_AptLayerSeparation pins the three-layer apt split: base+shell,
// [apt].packages, then plugin deps, each a separate RUN. Ordering least→most
// volatile keeps the [apt] / base layers cached when plugins change.
func TestGenerate_AptLayerSeparation(t *testing.T) {
	t.Parallel()

	got := generateForDedup(t, "", []string{"cowsay"}, warn.New())

	// Exactly three non-empty apt install RUNs (the inline ca-cert bootstrap and
	// the third-party-source RUN carry no continuation-line packages).
	nonEmpty := 0
	for _, run := range aptInstallRuns(t, got) {
		if len(run) > 0 {
			nonEmpty++
		}
	}
	if nonEmpty != 3 {
		t.Errorf("want 3 non-empty apt install RUNs (base+shell, [apt], plugin), got %d", nonEmpty)
	}

	// The [apt] and plugin layers each run their own apt-get update behind two
	// cache mounts, and neither re-removes docker-clean (the base RUN already
	// deleted it, and that deletion persists in its layer).
	for _, hdr := range []string{aptUserRunHeader, aptPluginRunHeader} {
		block := runBlockAfter(t, got, hdr)
		if !strings.Contains(block, "apt-get update") {
			t.Errorf("%s layer missing its own apt-get update:\n%s", hdr, block)
		}
		if n := strings.Count(block, "--mount=type=cache"); n != 2 {
			t.Errorf("%s layer has %d cache mounts, want 2:\n%s", hdr, n, block)
		}
		if strings.Contains(block, "docker-clean") {
			t.Errorf("%s layer must not re-remove docker-clean:\n%s", hdr, block)
		}
	}
	if n := strings.Count(got, "rm -f /etc/apt/apt.conf.d/docker-clean"); n != 1 {
		t.Errorf("docker-clean removal must appear once (base RUN only), got %d", n)
	}

	// The base RUN carries base+shell and none of the [apt]/plugin packages.
	baseRun := aptRunPackagesAfter(t, got, "rm -f /etc/apt/apt.conf.d/docker-clean")
	for _, want := range []string{"sudo", "bash-completion"} {
		if countPkg(baseRun, want) == 0 {
			t.Errorf("base RUN missing %q\n%v", want, baseRun)
		}
	}
	for _, bad := range []string{"cowsay", "build-essential"} {
		if countPkg(baseRun, bad) != 0 {
			t.Errorf("base RUN must not contain %q (belongs to a later layer)\n%v", bad, baseRun)
		}
	}

	// An empty [apt].packages omits the user layer entirely.
	if empty := generateForDedup(t, "", nil, warn.New()); strings.Contains(empty, aptUserRunHeader) {
		t.Error("the [apt] layer must be omitted when [apt].packages is empty")
	}
}

// generateForDedup renders the snapshot fixture with an optional shell override
// and [apt].packages list, routing redundancy warnings to sink.
func generateForDedup(t *testing.T, shell string, extras []string, sink *warn.Sink) string {
	t.Helper()
	return generateFixture(t, func(ws *config.Workspace) {
		if shell != "" {
			ws.Container.Shell = &config.ContainerShellSpec{Default: &shell}
		}
		ws.Apt.Packages = extras
	}, nil, sink)
}

// generateFixture renders the snapshot fixture after applying the optional
// workspace and loaded-plugin mutators, routing warnings to sink.
func generateFixture(
	t *testing.T, mutWS func(*config.Workspace), mutPlugins func(map[string]*plugin.Plugin), sink *warn.Sink,
) string {
	t.Helper()
	root := repoRoot(t)
	wsPath := filepath.Join(root, "tests", "fixtures", "snapshot.cocoon.toml")
	pluginsDir := filepath.Join(root, "internal", "plugin", "catalog")

	ws, err := config.LoadWorkspace(wsPath)
	if err != nil {
		t.Fatalf("load workspace: %v", err)
	}
	if mutWS != nil {
		mutWS(ws)
	}

	plugins, err := plugin.LoadEnabledFromFS(os.DirFS(pluginsDir), ws.Plugins.Enable, "", pluginsDir)
	if err != nil {
		t.Fatalf("load plugins: %v", err)
	}
	if mutPlugins != nil {
		mutPlugins(plugins)
	}
	ctx := &generate.WorkspaceContext{WS: ws, PluginsFS: os.DirFS(pluginsDir), Plugins: plugins, Warnings: warn.New()}
	got, _, err := dockerfile.Generate(ctx, dockerfile.Options{
		WorkspaceRoot: root, RepoDir: "cocoon", Plugins: plugins, Warnings: sink,
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	return got
}

// TestGenerate_AptAlternatives pins the "|" alternative rendering: each group
// is resolved by cocoon_apt_pick into $cocoon_alt_N before apt-get install, in
// both the [apt] and plugin layers, and dedup keys on the normalized spelling.
//
//nolint:paralleltest // mutates the shared fixture per case
func TestGenerate_AptAlternatives(t *testing.T) {
	got := generateFixture(t,
		func(ws *config.Workspace) {
			ws.Apt.Packages = []string{"libasound2t64 | libasound2", "libasound2t64|libasound2", "fonts-noto-cjk"}
		},
		func(plugins map[string]*plugin.Plugin) {
			plugins["zig"].Apt.Packages = []string{"jq", " libasound2t64 |  libasound2 ", "libgtk-3-0t64 | libgtk-3-0"}
		},
		warn.New())

	userRun := aptRunText(t, got, aptUserRunHeader)
	require.Equal(t, 1, strings.Count(userRun, "cocoon_apt_pick() {"), userRun)
	require.Contains(t, userRun, "    cocoon_alt_1=$(cocoon_apt_pick libasound2t64 libasound2) && \\\n")
	require.NotContains(t, userRun, "cocoon_alt_2", "the respaced duplicate group must collapse")
	require.Contains(t, userRun, "    \"$cocoon_alt_1\" \\\n    fonts-noto-cjk \\\n")
	require.Less(t, strings.Index(userRun, "cocoon_alt_1="), strings.Index(userRun, aptInstallMarkerLine))

	pluginRun := aptRunText(t, got, aptPluginRunHeader)
	require.NotContains(t, pluginRun, "cocoon_apt_pick libasound2t64", "a group the [apt] layer installs is dropped from the plugin layer")
	require.Contains(t, pluginRun, "    cocoon_alt_1=$(cocoon_apt_pick libgtk-3-0t64 libgtk-3-0) && \\\n")
	require.Contains(t, pluginRun, "    \"$cocoon_alt_1\" \\\n")

	// Without groups neither layer carries the resolver.
	plain := generateForDedup(t, "", []string{"fonts-noto-cjk"}, warn.New())
	require.NotContains(t, plain, "cocoon_apt_pick")
}

// TestGenerate_AptPluginOrder pins that the plugin layer lists packages by name
// whatever the enable order, while [apt].packages keeps the written order.
func TestGenerate_AptPluginOrder(t *testing.T) {
	t.Parallel()

	generateEnabled := func(t *testing.T, extras []string, enable ...string) string {
		t.Helper()
		return generateFixture(t, func(ws *config.Workspace) {
			ws.Plugins.Enable = enable
			ws.Apt.Packages = extras
		}, nil, warn.New())
	}

	t.Run("adding a plugin keeps the other lines in place", func(t *testing.T) {
		t.Parallel()
		before := aptRunPackagesAfter(t, generateEnabled(t, nil, "node", "nerd-fonts"), aptPluginRunHeader)
		after := aptRunPackagesAfter(t, generateEnabled(t, nil, "android-studio", "node", "nerd-fonts"), aptPluginRunHeader)
		require.Contains(t, before, "fontconfig", "android-studio must share a package with nerd-fonts")
		require.Greater(t, len(after), len(before))
		kept := slices.DeleteFunc(slices.Clone(after), func(p string) bool { return !slices.Contains(before, p) })
		require.Equal(t, before, kept)
	})

	t.Run("enable order does not matter", func(t *testing.T) {
		t.Parallel()
		forward := aptRunText(t, generateEnabled(t, nil, "proto", "rust", "zig", "flutter"), aptPluginRunHeader)
		backward := aptRunText(t, generateEnabled(t, nil, "flutter", "zig", "rust", "proto"), aptPluginRunHeader)
		require.Equal(t, forward, backward)
	})

	t.Run("apt.packages keeps the written order", func(t *testing.T) {
		t.Parallel()
		extras := []string{"zip", "cmake", "jq"}
		got := generateEnabled(t, extras, "zig")
		require.Equal(t, extras, aptRunPackagesAfter(t, got, aptUserRunHeader))
	})

	t.Run("an alternative group sorts by its first candidate", func(t *testing.T) {
		t.Parallel()
		got := generateFixture(t,
			func(ws *config.Workspace) {
				ws.Plugins.Enable = []string{"zig"}
				ws.Apt.Packages = nil
			},
			func(plugins map[string]*plugin.Plugin) {
				plugins["zig"].Apt.Packages = []string{"xz-utils", "libzz9 | libaa1", "jq"}
			},
			warn.New())
		run := aptRunText(t, got, aptPluginRunHeader)
		require.Contains(t, run, "$(cocoon_apt_pick libzz9 libaa1)")
		require.Contains(t, run, "    jq \\\n    \"$cocoon_alt_1\" \\\n    xz-utils \\\n")
	})
}

// aptRunText returns the RUN instruction that follows anchor, up to the next
// blank line.
func aptRunText(t *testing.T, dockerfileText, anchor string) string {
	t.Helper()
	idx := strings.Index(dockerfileText, anchor)
	require.GreaterOrEqual(t, idx, 0, "anchor %q not found", anchor)
	rest := dockerfileText[idx:]
	if end := strings.Index(rest, "\n\n"); end >= 0 {
		rest = rest[:end]
	}
	return rest
}

// aptPkgLineRe matches an apt package continuation line of the exact shape
// "    <token> \" — four leading spaces, one bare package token, a trailing
// backslash. This excludes the inline bootstrap install, the 8-space
// multi-token third-party line, comments, --mount lines, and && tails.
var aptPkgLineRe = regexp.MustCompile(`^ {4}([a-z0-9][a-z0-9.+-]*) \\$`)

const aptInstallMarkerLine = "DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends"

// aptInstallRuns returns, for every apt-get install RUN in document order, the
// list of its continuation-line packages (empty for RUNs whose packages are
// inline or multi-token, e.g. the bootstrap / third-party RUNs).
func aptInstallRuns(t *testing.T, dockerfileText string) [][]string {
	t.Helper()
	lines := strings.Split(dockerfileText, "\n")
	var runs [][]string
	for i, line := range lines {
		if !strings.Contains(line, aptInstallMarkerLine) {
			continue
		}
		runs = append(runs, collectAptPkgLines(lines[i+1:]))
	}
	return runs
}

// aptRunPackagesAfter returns the continuation-line packages of the first apt
// install RUN at or after anchor. Returns nil when the anchor is absent (e.g.
// the [apt] layer is omitted), so callers can assert omission.
func aptRunPackagesAfter(t *testing.T, dockerfileText, anchor string) []string {
	t.Helper()
	idx := strings.Index(dockerfileText, anchor)
	if idx < 0 {
		return nil
	}
	rest := strings.Split(dockerfileText[idx:], "\n")
	for i, line := range rest {
		if strings.Contains(line, aptInstallMarkerLine) {
			return collectAptPkgLines(rest[i+1:])
		}
	}
	t.Fatalf("no apt install RUN after anchor %q", anchor)
	return nil
}

// collectAptPkgLines reads package continuation lines until the && tail or the
// end of the continuation (a line without a trailing backslash).
func collectAptPkgLines(lines []string) []string {
	var pkgs []string
	for _, line := range lines {
		if strings.HasPrefix(line, "    &&") || !strings.HasSuffix(strings.TrimSpace(line), `\`) {
			break
		}
		if m := aptPkgLineRe.FindStringSubmatch(line); m != nil {
			pkgs = append(pkgs, m[1])
		}
	}
	return pkgs
}

// runBlockAfter returns the text from anchor to the end of that RUN (its
// "&& rm -rf /tmp" tail), so per-RUN assertions don't bleed into later RUNs.
func runBlockAfter(t *testing.T, dockerfileText, anchor string) string {
	t.Helper()
	idx := strings.Index(dockerfileText, anchor)
	if idx < 0 {
		t.Fatalf("anchor %q not found", anchor)
	}
	rest := dockerfileText[idx:]
	before, _, ok := strings.Cut(rest, "&& rm -rf /tmp")
	if !ok {
		t.Fatalf("RUN tail not found after anchor %q", anchor)
	}
	return before
}

func aptInstallPackages(t *testing.T, dockerfileText string) []string {
	t.Helper()
	var all []string
	for _, run := range aptInstallRuns(t, dockerfileText) {
		all = append(all, run...)
	}
	return all
}

func countPkg(pkgs []string, name string) int {
	n := 0
	for _, p := range pkgs {
		if p == name {
			n++
		}
	}
	return n
}

func hasAptRedundant(sink *warn.Sink, pkg string) bool {
	for _, w := range sink.All() {
		if w.Code == warn.AptRedundant && len(w.Args) == 1 && w.Args[0] == pkg {
			return true
		}
	}
	return false
}

// TestGenerate_FromLineForEachImage catches future SupportedImages drift
// (new image, dropped image) that would
// otherwise only surface as a `docker build` runtime error.
//
//nolint:paralleltest // mutates ws.Container in each iteration
func TestGenerate_FromLineForEachImage(t *testing.T) {
	root := repoRoot(t)
	wsPath := filepath.Join(root, "tests", "fixtures", "snapshot.cocoon.toml")
	pluginsDir := filepath.Join(root, "internal", "plugin", "catalog")

	for _, supported := range config.SupportedImages {
		image, version := supported.Name, supported.Tags[0]
		t.Run(image, func(t *testing.T) {
			ws, err := config.LoadWorkspace(wsPath)
			if err != nil {
				t.Fatalf("load workspace: %v", err)
			}
			ws.Container.Image = image
			ws.Container.ImageVersion = version
			if supported.Family == config.FamilyDnf {
				ws.Apt = nil
				ws.Plugins.Enable = nil
			}
			// Drop image-conflict plugins (and their orphan version pins)
			// so the test never feeds an invalid workspace into Generate.
			if conflict := supported.ProvidesPlugin; conflict != "" {
				filtered := ws.Plugins.Enable[:0]
				for _, id := range ws.Plugins.Enable {
					if id == conflict {
						continue
					}
					filtered = append(filtered, id)
				}
				ws.Plugins.Enable = filtered
				delete(ws.Plugins.Versions, conflict)
			}

			plugins, err := plugin.LoadEnabledFromFS(os.DirFS(pluginsDir), ws.Plugins.Enable, "", pluginsDir)
			if err != nil {
				t.Fatalf("load plugins: %v", err)
			}
			ctx := &generate.WorkspaceContext{WS: ws, PluginsFS: os.DirFS(pluginsDir), Plugins: plugins, Warnings: warn.New()}
			got, _, err := dockerfile.Generate(ctx, dockerfile.Options{
				WorkspaceRoot: root, RepoDir: "cocoon",
				Plugins: plugins, Warnings: warn.New(),
			})
			if err != nil {
				t.Fatalf("generate: %v", err)
			}
			wantArgImage := "ARG IMAGE=" + image
			wantArgVersion := "ARG IMAGE_VERSION=" + version
			wantFrom := "FROM ${IMAGE}:${IMAGE_VERSION}"
			for _, want := range []string{wantArgImage, wantArgVersion, wantFrom} {
				if !strings.Contains(got, want) {
					t.Errorf("Dockerfile missing %q for image=%s\n--- got (head) ---\n%s",
						want, image, headLines(got, 10))
				}
			}
		})
	}
}

// headLines returns the first n lines, keeping error output compact.
func headLines(s string, n int) string {
	lines := strings.SplitN(s, "\n", n+1)
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}

// TestGenerate_AptMirrorHTTPS_BootstrapsCACerts verifies that an HTTPS
// [apt.mirror].url injects a ca-certificates pre-install RUN block, placed
// before the mirror rewrite, so the subsequent apt-get update against the
// HTTPS mirror succeeds on a stock ubuntu:24.04 (which ships with no CA
// bundle).
func TestGenerate_AptMirrorHTTPS_BootstrapsCACerts(t *testing.T) {
	t.Parallel()

	got := generateWithMirrorURL(t, "https://example.invalid/ubuntu/")

	const bootstrapHeader = "# Pre-install ca-certificates from the default HTTP archive"
	const bootstrapInstall = "apt-get install -y --no-install-recommends ca-certificates"
	const rewriteHeader = "# Rewrite upstream apt archive URLs to the configured [apt.mirror].url"

	bootIdx := strings.Index(got, bootstrapHeader)
	if bootIdx < 0 {
		t.Fatalf("bootstrap RUN block missing from output:\n%s", got)
	}
	if !strings.Contains(got, bootstrapInstall) {
		t.Errorf("bootstrap apt-get install line missing:\n%s", got)
	}
	rewriteIdx := strings.Index(got, rewriteHeader)
	if rewriteIdx < 0 {
		t.Fatalf("mirror rewrite block missing from output:\n%s", got)
	}
	if bootIdx > rewriteIdx {
		t.Errorf("bootstrap block must precede mirror rewrite (bootIdx=%d rewriteIdx=%d)", bootIdx, rewriteIdx)
	}
}

// TestGenerate_AptMirrorHTTP_NoBootstrap verifies that an HTTP mirror with
// no HTTPS [[apt.sources]] keeps the generated Dockerfile free of the
// ca-certificates pre-install block — the bootstrap is HTTPS-only.
func TestGenerate_AptMirrorHTTP_NoBootstrap(t *testing.T) {
	t.Parallel()

	got := generateWithMirrorURLAndSources(t, "http://jp.archive.ubuntu.com/ubuntu/", nil)

	if strings.Contains(got, "# Pre-install ca-certificates from the default HTTP archive") {
		t.Errorf("HTTP mirror with no HTTPS sources should not emit ca-cert bootstrap block:\n%s", got)
	}
}

// TestGenerate_AptMirror_RewritesSources runs the generated rewrite on the
// sources the images ship, in both apt formats. On Debian the security archive
// has to keep its URL: mirrors do not carry it, and the main archive's URL is a
// prefix of it.
func TestGenerate_AptMirror_RewritesSources(t *testing.T) {
	t.Parallel()

	const debianMirror = "http://ftp.jp.debian.org/debian"
	const ubuntuMirror = "http://jp.archive.ubuntu.com/ubuntu/"
	cases := []struct {
		name       string
		dockerfile func(t *testing.T, mirrorURL string) string
		mirror     string
		file       string
		in, want   string
	}{
		{
			"debian trixie deb822", generateDebianWithMirrorURL, debianMirror, "sources.list.d/debian.sources",
			"URIs: http://deb.debian.org/debian\nSuites: trixie trixie-updates\n\n" +
				"URIs: http://deb.debian.org/debian-security\nSuites: trixie-security\n",
			"URIs: http://ftp.jp.debian.org/debian\nSuites: trixie trixie-updates\n\n" +
				"URIs: http://deb.debian.org/debian-security\nSuites: trixie-security\n",
		},
		{
			"debian bookworm deb822", generateDebianWithMirrorURL, debianMirror, "sources.list.d/debian.sources",
			"URIs: http://deb.debian.org/debian\nSuites: bookworm bookworm-updates\n\n" +
				"URIs: http://deb.debian.org/debian-security\nSuites: bookworm-security\n",
			"URIs: http://ftp.jp.debian.org/debian\nSuites: bookworm bookworm-updates\n\n" +
				"URIs: http://deb.debian.org/debian-security\nSuites: bookworm-security\n",
		},
		{
			"debian one-line", generateDebianWithMirrorURL, debianMirror, "sources.list",
			"deb http://deb.debian.org/debian bookworm main\n" +
				"deb http://deb.debian.org/debian-security bookworm-security main\n",
			"deb http://ftp.jp.debian.org/debian bookworm main\n" +
				"deb http://deb.debian.org/debian-security bookworm-security main\n",
		},
		{
			"debian trailing slash", generateDebianWithMirrorURL, debianMirror, "sources.list.d/extra.list",
			"deb http://deb.debian.org/debian/ bookworm main\n" +
				"deb http://deb.debian.org/debian-security/ bookworm-security main\n",
			"deb http://ftp.jp.debian.org/debian/ bookworm main\n" +
				"deb http://deb.debian.org/debian-security/ bookworm-security main\n",
		},
		{
			"ubuntu deb822", generateWithMirrorURL, ubuntuMirror, "sources.list.d/ubuntu.sources",
			"URIs: http://archive.ubuntu.com/ubuntu/\nSuites: noble\n\n" +
				"URIs: http://security.ubuntu.com/ubuntu/\nSuites: noble-security\n",
			"URIs: http://jp.archive.ubuntu.com/ubuntu/\nSuites: noble\n\n" +
				"URIs: http://jp.archive.ubuntu.com/ubuntu/\nSuites: noble-security\n",
		},
		{
			"ubuntu one-line", generateWithMirrorURL, ubuntuMirror, "sources.list",
			"deb http://archive.ubuntu.com/ubuntu/ jammy main\n" +
				"deb http://ports.ubuntu.com/ubuntu-ports/ jammy-security main\n",
			"deb http://jp.archive.ubuntu.com/ubuntu/ jammy main\n" +
				"deb http://jp.archive.ubuntu.com/ubuntu/ jammy-security main\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, block, ok := strings.Cut(tc.dockerfile(t, tc.mirror), "\nRUN sed -i ")
			require.True(t, ok, "mirror rewrite block missing")
			script, _, ok := strings.Cut(block, "|| true")
			require.True(t, ok, "end of the mirror rewrite block missing")

			aptDir := t.TempDir()
			path := filepath.Join(aptDir, tc.file)
			require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
			require.NoError(t, os.WriteFile(path, []byte(tc.in), 0o600))

			// sed exits non-zero for the source files the image does not have, as in the build.
			script = "sed -i " + strings.ReplaceAll(script, "/etc/apt/", aptDir+"/") + "|| true"
			out, err := exec.CommandContext(t.Context(), "sh", "-c", script).CombinedOutput()
			require.NoErrorf(t, err, "%s", out)

			got, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, tc.want, string(got))
		})
	}
}

// generateDebianWithMirrorURL is generateWithMirrorURL but switches the
// fixture to image = "debian" / image_version = "12" before generating,
// so the rewrite block emits the Debian host set.
func generateDebianWithMirrorURL(t *testing.T, mirrorURL string) string {
	t.Helper()

	root := repoRoot(t)
	wsPath := filepath.Join(root, "tests", "fixtures", "snapshot.cocoon.toml")
	pluginsDir := filepath.Join(root, "internal", "plugin", "catalog")

	ws, err := config.LoadWorkspace(wsPath)
	if err != nil {
		t.Fatalf("load workspace: %v", err)
	}
	if ws.Apt == nil || ws.Apt.Mirror == nil {
		t.Fatalf("snapshot fixture missing [apt.mirror]; this test relies on the fixture's mirror block")
	}
	ws.Container.Image = "debian"
	ws.Container.ImageVersion = "12"
	ws.Apt.Mirror.URL = mirrorURL

	plugins, err := plugin.LoadEnabledFromFS(os.DirFS(pluginsDir), ws.Plugins.Enable, "", pluginsDir)
	if err != nil {
		t.Fatalf("load plugins: %v", err)
	}

	ctx := &generate.WorkspaceContext{WS: ws, PluginsFS: os.DirFS(pluginsDir), Plugins: plugins, Warnings: warn.New()}
	got, _, err := dockerfile.Generate(ctx, dockerfile.Options{
		WorkspaceRoot: root,
		RepoDir:       "cocoon",
		Plugins:       plugins,
		Warnings:      warn.New(),
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	return got
}

// TestGenerate_AptSourceHTTPS_BootstrapsCACerts verifies that an HTTP mirror
// combined with an HTTPS [[apt.sources]] still triggers the ca-certificates
// pre-install — the bootstrap fires whenever any apt operation (mirror or
// third-party source) reaches an HTTPS endpoint.
func TestGenerate_AptSourceHTTPS_BootstrapsCACerts(t *testing.T) {
	t.Parallel()

	httpsSource := []config.AptSource{{
		Name:       "example-corp",
		Suite:      "noble",
		Components: []string{"main"},
		URL:        "https://apt.example.invalid/ubuntu/",
		KeyURL:     "https://apt.example.invalid/keyring.gpg",
	}}
	got := generateWithMirrorURLAndSources(t, "http://jp.archive.ubuntu.com/ubuntu/", httpsSource)

	const bootstrapHeader = "# Pre-install ca-certificates from the default HTTP archive"
	if !strings.Contains(got, bootstrapHeader) {
		t.Errorf("HTTPS apt source should emit ca-cert bootstrap block:\n%s", got)
	}
}

// TestGenerate_AptSourceHTTPSKeyURLOnly_BootstrapsCACerts checks that an
// HTTP source URL with an HTTPS key_url alone is enough to trigger the
// bootstrap (the keyring curl needs ca-certificates either way).
func TestGenerate_AptSourceHTTPSKeyURLOnly_BootstrapsCACerts(t *testing.T) {
	t.Parallel()

	mixed := []config.AptSource{{
		Name:       "example-corp",
		Suite:      "noble",
		Components: []string{"main"},
		URL:        "http://apt.example.invalid/ubuntu/",
		KeyURL:     "https://apt.example.invalid/keyring.gpg",
	}}
	got := generateWithMirrorURLAndSources(t, "http://jp.archive.ubuntu.com/ubuntu/", mixed)

	const bootstrapHeader = "# Pre-install ca-certificates from the default HTTP archive"
	if !strings.Contains(got, bootstrapHeader) {
		t.Errorf("HTTPS key_url should emit ca-cert bootstrap block:\n%s", got)
	}
}

// TestGenerate_AptCABootstrap_HTTPMirrorAndProxy_AllPreBootstrap pins the
// no-cert path: when AptCABootstrap fires (HTTPS [[apt.sources]]) and an HTTP
// [apt.mirror] / [apt.proxy] are configured, both rewrite blocks must land
// before the bootstrap RUN — the bootstrap's own apt-get update needs the
// mirror / proxy to reach archive.ubuntu.com on air-gapped hosts.
func TestGenerate_AptCABootstrap_HTTPMirrorAndProxy_AllPreBootstrap(t *testing.T) {
	t.Parallel()

	got := generateWithMirrorURL(t, "http://internal.mirror.invalid/ubuntu/")

	const rewriteHeader = "# Rewrite upstream apt archive URLs to the configured [apt.mirror].url"
	const proxyHeader = "# Configure apt HTTP(S) proxy from [apt.proxy]"
	const bootstrapHeader = "# Pre-install ca-certificates from the default HTTP archive"

	rewriteIdx := strings.Index(got, rewriteHeader)
	proxyIdx := strings.Index(got, proxyHeader)
	bootIdx := strings.Index(got, bootstrapHeader)
	if rewriteIdx < 0 || proxyIdx < 0 || bootIdx < 0 {
		t.Fatalf("expected mirror, proxy, and bootstrap blocks; got:\n%s", got)
	}
	if rewriteIdx >= proxyIdx || proxyIdx >= bootIdx {
		t.Errorf("expected mirror→proxy→bootstrap order (rewriteIdx=%d proxyIdx=%d bootIdx=%d)", rewriteIdx, proxyIdx, bootIdx)
	}
}

// TestGenerate_AptCABootstrap_HTTPSMirrorAndProxy_ProxyPreMirrorPost pins the
// split case: an HTTPS [apt.mirror] forces the mirror rewrite into the
// post-bootstrap slot (bootstrap can't TLS to the HTTPS mirror without the CA
// bundle yet), while [apt.proxy] still moves into the pre-bootstrap slot
// (bootstrap needs the proxy to reach archive.ubuntu.com).
func TestGenerate_AptCABootstrap_HTTPSMirrorAndProxy_ProxyPreMirrorPost(t *testing.T) {
	t.Parallel()

	got := generateWithMirrorURL(t, "https://internal.mirror.invalid/ubuntu/")

	const proxyHeader = "# Configure apt HTTP(S) proxy from [apt.proxy]"
	const bootstrapHeader = "# Pre-install ca-certificates from the default HTTP archive"
	const rewriteHeader = "# Rewrite upstream apt archive URLs to the configured [apt.mirror].url"

	proxyIdx := strings.Index(got, proxyHeader)
	bootIdx := strings.Index(got, bootstrapHeader)
	rewriteIdx := strings.Index(got, rewriteHeader)
	if proxyIdx < 0 || bootIdx < 0 || rewriteIdx < 0 {
		t.Fatalf("expected proxy, bootstrap, and mirror blocks; got:\n%s", got)
	}
	if proxyIdx >= bootIdx || bootIdx >= rewriteIdx {
		t.Errorf("expected proxy→bootstrap→mirror order (proxyIdx=%d bootIdx=%d rewriteIdx=%d)", proxyIdx, bootIdx, rewriteIdx)
	}
}

// generateWithMirrorURL loads the snapshot fixture, overrides
// [apt.mirror].url, and returns the generated Dockerfile. The fixture's
// existing [[apt.sources]] entries are kept.
func generateWithMirrorURL(t *testing.T, mirrorURL string) string {
	t.Helper()
	return generateWithMirrorURLAndSources(t, mirrorURL, keepExistingSources)
}

// keepExistingSources is a sentinel signalling "leave fixture sources alone".
var keepExistingSources = []config.AptSource{{Name: "__keep__"}}

// generateWithMirrorURLAndSources overrides [apt.mirror].url; nil sources
// clears, keepExistingSources preserves the fixture's entries.
func generateWithMirrorURLAndSources(t *testing.T, mirrorURL string, sources []config.AptSource) string {
	t.Helper()

	root := repoRoot(t)
	wsPath := filepath.Join(root, "tests", "fixtures", "snapshot.cocoon.toml")
	pluginsDir := filepath.Join(root, "internal", "plugin", "catalog")

	ws, err := config.LoadWorkspace(wsPath)
	if err != nil {
		t.Fatalf("load workspace: %v", err)
	}
	if ws.Apt == nil || ws.Apt.Mirror == nil {
		t.Fatalf("snapshot fixture missing [apt.mirror]; this test relies on the fixture's mirror block")
	}
	ws.Apt.Mirror.URL = mirrorURL
	if len(sources) != 1 || sources[0].Name != "__keep__" {
		ws.Apt.Sources = sources
	}

	plugins, err := plugin.LoadEnabledFromFS(os.DirFS(pluginsDir), ws.Plugins.Enable, "", pluginsDir)
	if err != nil {
		t.Fatalf("load plugins: %v", err)
	}

	ctx := &generate.WorkspaceContext{WS: ws, PluginsFS: os.DirFS(pluginsDir), Plugins: plugins, Warnings: warn.New()}
	got, _, err := dockerfile.Generate(ctx, dockerfile.Options{
		WorkspaceRoot: root,
		RepoDir:       "cocoon",
		Plugins:       plugins,
		Warnings:      warn.New(),
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	return got
}

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", "..", ".."))
}

// certInstallHeader anchors ordering assertions against a stable line
// instead of the shell-conditional body that drifts with formatting tweaks.
const certInstallHeader = "# Install custom CA certificates from ~/.cocoon/certs/"

// TestGenerate_CertInstallBeforeAptInstall is the CERT-01 regression guard:
// HTTPS apt operations in the main install must see user CAs already in the
// trust store.
func TestGenerate_CertInstallBeforeAptInstall(t *testing.T) {
	t.Parallel()

	root := stagingRoot(t)
	got := generateInStagingRoot(t, root, "https://archive.ubuntu.com/ubuntu/")

	const aptInstallMarker = "rm -f /etc/apt/apt.conf.d/docker-clean"

	certIdx := strings.Index(got, certInstallHeader)
	aptIdx := strings.Index(got, aptInstallMarker)
	if certIdx < 0 {
		t.Fatalf("cert install block missing from output:\n%s", got)
	}
	if aptIdx < 0 {
		t.Fatalf("main apt install RUN missing from output:\n%s", got)
	}
	if certIdx > aptIdx {
		t.Errorf("cert install must precede apt install (certIdx=%d aptIdx=%d)", certIdx, aptIdx)
	}

	// ENV exports must land post-USER so they apply to the unprivileged shell.
	envIdx := strings.Index(got, "ENV SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt")
	userSwitchIdx := strings.Index(got, "USER ${USERNAME}\nWORKDIR")
	if envIdx < 0 || userSwitchIdx < 0 || envIdx < userSwitchIdx {
		t.Errorf("cert ENV exports must follow the USER ${USERNAME} switch (envIdx=%d userSwitchIdx=%d)", envIdx, userSwitchIdx)
	}
}

// TestGenerate_CertInstallEmittedWhenEnabled verifies the cert install
// block and ENV declarations land in the Dockerfile when the workspace
// opts in via [certificates] enable=true. The fixture used by all
// staging-root tests now sets that flag through generateInStagingRoot's
// path, so this test is the positive case for the gated emit.
func TestGenerate_CertInstallEmittedWhenEnabled(t *testing.T) {
	t.Parallel()

	root := stagingRoot(t)
	got := generateInStagingRoot(t, root, "http://archive.ubuntu.com/ubuntu/")

	if !strings.Contains(got, certInstallHeader) {
		t.Errorf("cert install block must be emitted when [certificates] enable=true:\n%s", got)
	}
	if !strings.Contains(got, "RUN --mount=type=bind,from=cocoon_user_certs") {
		t.Errorf("cert install RUN must use the cocoon_user_certs build context:\n%s", got)
	}
	if !strings.Contains(got, "ENV SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt") {
		t.Errorf("ENV SSL_CERT_FILE must be emitted when certificates are enabled:\n%s", got)
	}
}

// TestGenerate_CertInstallIngestsCerAndCrt pins the .cer support contract:
// the cert block must scan for both extensions, and .cer files must be
// renamed to .crt on copy (update-ca-certificates only ingests *.crt, so a
// verbatim .cer copy would be silently dropped from the trust store).
func TestGenerate_CertInstallIngestsCerAndCrt(t *testing.T) {
	t.Parallel()

	root := stagingRoot(t)
	got := generateInStagingRoot(t, root, "http://archive.ubuntu.com/ubuntu/")

	if !strings.Contains(got, `\( -name '*.crt' -o -name '*.cer' \)`) {
		t.Errorf("cert existence check must match both *.crt and *.cer:\n%s", got)
	}
	if !strings.Contains(got, `find /tmp/cocoon-user-certs -maxdepth 1 -name '*.cer'`) {
		t.Errorf("cert install must scan for *.cer files:\n%s", got)
	}
	if !strings.Contains(got, `basename "$1" .cer).crt`) {
		t.Errorf("*.cer files must be copied renamed to *.crt:\n%s", got)
	}
}

// TestGenerate_CertInstallSuppressedWhenDisabled verifies that omitting
// the [certificates] section (or setting enable=false) yields a
// Dockerfile with zero cert-related content: no RUN block, no ENV
// declarations, no /usr/local/share/ca-certificates/cocoon-user
// references. This is the core opt-out invariant for cert-free teams.
func TestGenerate_CertInstallSuppressedWhenDisabled(t *testing.T) {
	t.Parallel()

	got := generateWithCertificatesDisabled(t)

	for _, mustNot := range []string{
		certInstallHeader,
		"cocoon_user_certs",
		"*.cer",
		"/usr/local/share/ca-certificates/cocoon-user",
		"ENV SSL_CERT_FILE",
		"ENV CURL_CA_BUNDLE",
		"ENV REQUESTS_CA_BUNDLE",
		"ENV NODE_EXTRA_CA_CERTS",
	} {
		if strings.Contains(got, mustNot) {
			t.Errorf("Dockerfile with [certificates] disabled must not contain %q\n--- got ---\n%s", mustNot, got)
		}
	}
}

// generateWithCertificatesDisabled drops [certificates] so the default-off
// path applies.
func generateWithCertificatesDisabled(t *testing.T) string {
	t.Helper()
	root := stagingRoot(t)
	wsPath := filepath.Join(repoRoot(t), "tests", "fixtures", "snapshot.cocoon.toml")
	pluginsDir := filepath.Join(repoRoot(t), "internal", "plugin", "catalog")

	ws, err := config.LoadWorkspace(wsPath)
	if err != nil {
		t.Fatalf("load workspace: %v", err)
	}
	ws.Apt.Sources = nil
	ws.Certificates = nil

	plugins, err := plugin.LoadEnabledFromFS(os.DirFS(pluginsDir), ws.Plugins.Enable, "", pluginsDir)
	if err != nil {
		t.Fatalf("load plugins: %v", err)
	}

	ctx := &generate.WorkspaceContext{WS: ws, PluginsFS: os.DirFS(pluginsDir), Plugins: plugins, Warnings: warn.New()}
	got, _, err := dockerfile.Generate(ctx, dockerfile.Options{
		WorkspaceRoot: root,
		RepoDir:       "cocoon",
		Plugins:       plugins,
		Warnings:      warn.New(),
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	return got
}

// stagingRoot creates a temp workspace root with an empty config/ directory.
// (Earlier versions of cocoon also scanned <root>/certs/ for *.crt files,
// but the cert install block is now sourced from ~/.cocoon/certs/ via
// docker-compose's additional_contexts and no longer reads the project
// tree at gen time.)
func stagingRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "config"), 0o755); err != nil {
		t.Fatalf("mkdir config: %v", err)
	}
	return root
}

// generateInStagingRoot runs Generate against the snapshot fixture using
// `root` as the WorkspaceRoot (so its certs/ + config/ are picked up). The
// fixture's [[apt.sources]] is cleared to keep assertions focused on the
// cert install path.
func generateInStagingRoot(t *testing.T, root, mirrorURL string) string {
	t.Helper()
	return generateInStagingRootWithProxy(t, root, mirrorURL, "")
}

// generateInStagingRootWithProxy is like generateInStagingRoot but also sets
// [apt.proxy].http when httpProxy is non-empty, so cert/proxy ordering can be
// asserted without rebuilding the whole staging dance per test.
func generateInStagingRootWithProxy(t *testing.T, root, mirrorURL, httpProxy string) string {
	t.Helper()

	wsPath := filepath.Join(repoRoot(t), "tests", "fixtures", "snapshot.cocoon.toml")
	pluginsDir := filepath.Join(repoRoot(t), "internal", "plugin", "catalog")

	ws, err := config.LoadWorkspace(wsPath)
	if err != nil {
		t.Fatalf("load workspace: %v", err)
	}
	ws.Apt.Mirror.URL = mirrorURL
	ws.Apt.Sources = nil
	if httpProxy != "" {
		http := httpProxy
		ws.Apt.Proxy = &config.AptProxy{HTTP: &http}
	}

	plugins, err := plugin.LoadEnabledFromFS(os.DirFS(pluginsDir), ws.Plugins.Enable, "", pluginsDir)
	if err != nil {
		t.Fatalf("load plugins: %v", err)
	}

	ctx := &generate.WorkspaceContext{WS: ws, PluginsFS: os.DirFS(pluginsDir), Plugins: plugins, Warnings: warn.New()}
	got, _, err := dockerfile.Generate(ctx, dockerfile.Options{
		WorkspaceRoot: root,
		RepoDir:       "cocoon",
		Plugins:       plugins,
		Warnings:      warn.New(),
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	return got
}

// TestGenerate_CertWithHTTPMirror_RewriteBeforeCertInstall verifies that an
// HTTP [apt.mirror] is rewritten before the cert install RUN. The cert
// install conditionally runs apt-get update against archive.ubuntu.com, so
// on air-gapped hosts the mirror swap must happen first or the build fails
// before reaching update-ca-certificates.
func TestGenerate_CertWithHTTPMirror_RewriteBeforeCertInstall(t *testing.T) {
	t.Parallel()

	root := stagingRoot(t)
	got := generateInStagingRoot(t, root, "http://internal.mirror.invalid/ubuntu/")

	const rewriteHeader = "# Rewrite upstream apt archive URLs to the configured [apt.mirror].url"

	rewriteIdx := strings.Index(got, rewriteHeader)
	certIdx := strings.Index(got, certInstallHeader)
	if rewriteIdx < 0 {
		t.Fatalf("mirror rewrite block missing from output:\n%s", got)
	}
	if certIdx < 0 {
		t.Fatalf("cert install block missing from output:\n%s", got)
	}
	if rewriteIdx > certIdx {
		t.Errorf("HTTP mirror rewrite must precede cert install (rewriteIdx=%d certIdx=%d)", rewriteIdx, certIdx)
	}
}

// TestGenerate_CertWithHTTPSMirror_RewriteAfterCertInstall verifies that an
// HTTPS [apt.mirror] is rewritten after the cert install RUN. Cert install's
// own apt-get update can't TLS to the HTTPS mirror without the corporate CA
// bundle, so the rewrite must wait until update-ca-certificates has run.
func TestGenerate_CertWithHTTPSMirror_RewriteAfterCertInstall(t *testing.T) {
	t.Parallel()

	root := stagingRoot(t)
	got := generateInStagingRoot(t, root, "https://internal.mirror.invalid/ubuntu/")

	const rewriteHeader = "# Rewrite upstream apt archive URLs to the configured [apt.mirror].url"

	rewriteIdx := strings.Index(got, rewriteHeader)
	certIdx := strings.Index(got, certInstallHeader)
	if rewriteIdx < 0 {
		t.Fatalf("mirror rewrite block missing from output:\n%s", got)
	}
	if certIdx < 0 {
		t.Fatalf("cert install block missing from output:\n%s", got)
	}
	if certIdx > rewriteIdx {
		t.Errorf("cert install must precede HTTPS mirror rewrite (certIdx=%d rewriteIdx=%d)", certIdx, rewriteIdx)
	}
}

// TestGenerate_CertWithAptProxy_ProxyConfBeforeCertInstall verifies that the
// 95proxy file is written before the cert install RUN. Cert install's
// apt-get update must go through the configured proxy to reach the archive
// at all in proxied corporate networks.
func TestGenerate_CertWithAptProxy_ProxyConfBeforeCertInstall(t *testing.T) {
	t.Parallel()

	root := stagingRoot(t)
	got := generateInStagingRootWithProxy(t, root, "http://archive.ubuntu.com/ubuntu/", "http://proxy.invalid:3128")

	const proxyHeader = "# Configure apt HTTP(S) proxy from [apt.proxy]"

	proxyIdx := strings.Index(got, proxyHeader)
	certIdx := strings.Index(got, certInstallHeader)
	if proxyIdx < 0 {
		t.Fatalf("apt proxy block missing from output:\n%s", got)
	}
	if certIdx < 0 {
		t.Fatalf("cert install block missing from output:\n%s", got)
	}
	if proxyIdx > certIdx {
		t.Errorf("apt proxy conf must precede cert install (proxyIdx=%d certIdx=%d)", proxyIdx, certIdx)
	}
}

// TestGenerate_CertWithHTTPMirrorAndProxy_BothPreCert verifies the directly
// orthogonal case: HTTP mirror + apt proxy. Both rewrite blocks must land
// in the pre-cert slot, in mirror→proxy order, so cert install's own
// apt-get update can use the internal mirror through the proxy.
func TestGenerate_CertWithHTTPMirrorAndProxy_BothPreCert(t *testing.T) {
	t.Parallel()

	root := stagingRoot(t)
	got := generateInStagingRootWithProxy(t, root, "http://internal.mirror.invalid/ubuntu/", "http://proxy.invalid:3128")

	const rewriteHeader = "# Rewrite upstream apt archive URLs to the configured [apt.mirror].url"
	const proxyHeader = "# Configure apt HTTP(S) proxy from [apt.proxy]"

	rewriteIdx := strings.Index(got, rewriteHeader)
	proxyIdx := strings.Index(got, proxyHeader)
	certIdx := strings.Index(got, certInstallHeader)
	if rewriteIdx < 0 || proxyIdx < 0 || certIdx < 0 {
		t.Fatalf("expected mirror, proxy, and cert install blocks; got:\n%s", got)
	}
	if rewriteIdx >= proxyIdx || proxyIdx >= certIdx {
		t.Errorf("expected mirror→proxy→cert order (rewriteIdx=%d proxyIdx=%d certIdx=%d)", rewriteIdx, proxyIdx, certIdx)
	}
}

// TestGenerate_CertWithHTTPSMirrorAndProxy_ProxyPreMirrorPost verifies the
// split case: HTTPS mirror + apt proxy. The proxy conf must move into the
// pre-cert slot (cert install needs it to reach the archive) while the HTTPS
// mirror rewrite must stay in the post-cert slot (cert install can't TLS to
// the HTTPS mirror without the CA bundle yet).
func TestGenerate_CertWithHTTPSMirrorAndProxy_ProxyPreMirrorPost(t *testing.T) {
	t.Parallel()

	root := stagingRoot(t)
	got := generateInStagingRootWithProxy(t, root, "https://internal.mirror.invalid/ubuntu/", "http://proxy.invalid:3128")

	const proxyHeader = "# Configure apt HTTP(S) proxy from [apt.proxy]"
	const rewriteHeader = "# Rewrite upstream apt archive URLs to the configured [apt.mirror].url"

	proxyIdx := strings.Index(got, proxyHeader)
	certIdx := strings.Index(got, certInstallHeader)
	rewriteIdx := strings.Index(got, rewriteHeader)
	if proxyIdx < 0 || certIdx < 0 || rewriteIdx < 0 {
		t.Fatalf("expected proxy, cert install, and mirror rewrite blocks; got:\n%s", got)
	}
	if proxyIdx >= certIdx || certIdx >= rewriteIdx {
		t.Errorf("expected proxy→cert→mirror order (proxyIdx=%d certIdx=%d rewriteIdx=%d)", proxyIdx, certIdx, rewriteIdx)
	}
}

// TestGenerate_AptOrderingWithMirrorAndProxy_StableShape pins the byte-exact
// relative positions of AptMirrorRewrite, AptProxyConf, and the main apt
// install RUN. The cert install block now sits between the proxy conf and
// the main apt install (always emitted), but the mirror→proxy→apt-install
// chain must remain monotonic.
func TestGenerate_AptOrderingWithMirrorAndProxy_StableShape(t *testing.T) {
	t.Parallel()

	root := stagingRoot(t)
	got := generateInStagingRootWithProxy(t, root, "http://internal.mirror.invalid/ubuntu/", "http://proxy.invalid:3128")

	const rewriteHeader = "# Rewrite upstream apt archive URLs to the configured [apt.mirror].url"
	const proxyHeader = "# Configure apt HTTP(S) proxy from [apt.proxy]"
	const aptInstallMarker = "rm -f /etc/apt/apt.conf.d/docker-clean"

	rewriteIdx := strings.Index(got, rewriteHeader)
	proxyIdx := strings.Index(got, proxyHeader)
	aptIdx := strings.Index(got, aptInstallMarker)
	if rewriteIdx < 0 || proxyIdx < 0 || aptIdx < 0 {
		t.Fatalf("expected rewrite, proxy, and main apt install blocks; got:\n%s", got)
	}
	if rewriteIdx >= proxyIdx || proxyIdx >= aptIdx {
		t.Errorf("expected mirror→proxy→apt-install order (rewriteIdx=%d proxyIdx=%d aptIdx=%d)", rewriteIdx, proxyIdx, aptIdx)
	}
}

// generateFromSnapshotFixture renders the Dockerfile from the parent-mount
// snapshot fixture with the embedded catalog plugins.
func generateFromSnapshotFixture(t *testing.T) string {
	t.Helper()
	root := repoRoot(t)
	wsPath := filepath.Join(root, "tests", "fixtures", "snapshot.cocoon.toml")
	pluginsDir := filepath.Join(root, "internal", "plugin", "catalog")

	ws, err := config.LoadWorkspace(wsPath)
	if err != nil {
		t.Fatalf("load workspace: %v", err)
	}
	plugins, err := plugin.LoadEnabledFromFS(os.DirFS(pluginsDir), ws.Plugins.Enable, "", pluginsDir)
	if err != nil {
		t.Fatalf("load plugins: %v", err)
	}
	ctx := &generate.WorkspaceContext{WS: ws, PluginsFS: os.DirFS(pluginsDir), Plugins: plugins, Warnings: warn.New()}
	got, _, err := dockerfile.Generate(ctx, dockerfile.Options{
		WorkspaceRoot: root, RepoDir: "cocoon", Plugins: plugins, Warnings: warn.New(),
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	return got
}

// TestGenerate_HostIndependentImage pins the host-independent contract: the
// Dockerfile takes no UID/GID build args, creates the user at a fixed uid/gid
// 1000, exposes the docker-entrypoint.sh inputs as ENV, and keeps the final
// stage as root so the entrypoint can remap before dropping privileges.
func TestGenerate_HostIndependentImage(t *testing.T) {
	t.Parallel()

	got := generateFromSnapshotFixture(t)
	for _, bad := range []string{"ARG UID", "ARG GID", "ARG DOCKER_GID", "DOCKER_GID"} {
		if strings.Contains(got, bad) {
			t.Errorf("host-independent Dockerfile must not contain %q:\n%s", bad, got)
		}
	}
	for _, want := range []string{
		"useradd -m -s /bin/bash -u 1000 -g 1000 ${USERNAME}",
		"ENV COCOON_USER=${USERNAME}",
		`ENV COCOON_WORKSPACE="`,
		`ENV COCOON_BIND_PATHS="`,
		"RUN chmod +x /usr/local/bin/docker-entrypoint.sh\n\nENTRYPOINT",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in Dockerfile:\n%s", want, got)
		}
	}
}

// TestGenerate_PreexistingHomeGivenToUser pins the user-creating RUN's
// handling of a home that pre_user_setup already made: the symlink refusal and
// the "did it exist" probe run before useradd (which would otherwise create
// the home), and the skel fill and the hand-over run after it, through the
// same give-to-user lines the image-sync snapshot RUN uses.
func TestGenerate_PreexistingHomeGivenToUser(t *testing.T) {
	t.Parallel()

	got := generateFromSnapshotFixture(t)
	start := strings.Index(got, "groupadd -g 1000 ${USERNAME}")
	end := strings.Index(got, "usermod -aG sudo")
	if start < 0 || end < start {
		t.Fatalf("user-creating RUN not found:\n%s", got)
	}
	run := got[start:end]
	give := "      find \"$dir/\" \\( ! -user \"${USERNAME}\" -o ! -group \"${USERNAME}\" \\) -exec chown -h \"${USERNAME}:${USERNAME}\" {} + && \\\n"
	order := []string{
		`if [ -L "$home" ]; then echo "cocoon: $home is a symbolic link`,
		`if [ -d "$home" ]; then home_existed=1; fi`,
		"useradd -m ",
		`if [ -n "$home_existed" ]; then`,
		`case "$p/" in "$d"/*) ;; *) continue ;; esac; [ -d "$p" ] || continue;`,
		`[ -e "$d/$f" ] || [ -L "$d/$f" ] || cp -a "$f" "$d/$f" || exit 1; done'`,
		"-type f -links +1",
		give,
	}
	at := 0
	for _, want := range order {
		i := strings.Index(run[at:], want)
		if i < 0 {
			t.Fatalf("expected %q after offset %d in the user-creating RUN:\n%s", want, at, run)
		}
		at += i + len(want)
	}
	if strings.Contains(run, "cp -rn") || strings.Contains(run, "cp -n") {
		t.Errorf("skel fill must not rely on cp -n:\n%s", run)
	}
	if n := strings.Count(got, give); n != 2 {
		t.Errorf("give-to-user lines appear %d times, want 2 (user RUN and snapshot RUN):\n%s", n, got)
	}
}

// TestGenerate_WorkspaceDirOverride pins that [workspace].dir flows into
// the Dockerfile's WORKDIR line and the entrypoint's COCOON_WORKSPACE /
// COCOON_BIND_PATHS env vars. Multi-segment dirs (e.g. "work/myapp") must
// survive verbatim — they describe the in-container parent directory, not
// the host bind path.
func TestGenerate_WorkspaceDirOverride(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)
	wsPath := filepath.Join(root, "tests", "fixtures", "snapshot-cwd.cocoon.toml")
	pluginsDir := filepath.Join(root, "internal", "plugin", "catalog")
	ws, err := config.LoadWorkspace(wsPath)
	if err != nil {
		t.Fatalf("load workspace: %v", err)
	}
	if ws.Workspace == nil {
		ws.Workspace = &config.WorkspaceSpec{}
	}
	ws.Workspace.Dir = "work/myapp"

	plugins, err := plugin.LoadEnabledFromFS(os.DirFS(pluginsDir), ws.Plugins.Enable, "", pluginsDir)
	if err != nil {
		t.Fatalf("load plugins: %v", err)
	}
	ctx := &generate.WorkspaceContext{WS: ws, PluginsFS: os.DirFS(pluginsDir), Plugins: plugins, Warnings: warn.New()}
	got, _, err := dockerfile.Generate(ctx, dockerfile.Options{
		WorkspaceRoot: root, RepoDir: "cocoon", Plugins: plugins, Warnings: warn.New(),
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	for _, want := range []string{
		"WORKDIR /home/${USERNAME}/work/myapp",
		`ENV COCOON_WORKSPACE="/home/testuser/work/myapp/snapshot-test"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in Dockerfile:\n%s", want, got)
		}
	}
	if strings.Contains(got, "WORKDIR /home/${USERNAME}/workspace\n") {
		t.Errorf("Dockerfile still contains the default WORKDIR after dir override:\n%s", got)
	}
}

// TestGenerate_DeepMountWorkspaceFlat pins that a multi-level mount_root chain
// resolves COCOON_WORKSPACE flat at /home/<user>/<dir> — without the service
// segment — exactly like the single ".." parent mount. Guards the
// cocoonEntrypointPaths nesting branch (only a cwd-only mount nests under the
// service), which a prior `!= ".."` check got wrong for deeper chains.
func TestGenerate_DeepMountWorkspaceFlat(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)
	wsPath := filepath.Join(root, "tests", "fixtures", "snapshot-cwd.cocoon.toml")
	pluginsDir := filepath.Join(root, "internal", "plugin", "catalog")
	ws, err := config.LoadWorkspace(wsPath)
	if err != nil {
		t.Fatalf("load workspace: %v", err)
	}
	if ws.Workspace == nil {
		ws.Workspace = &config.WorkspaceSpec{}
	}
	ws.Workspace.MountRoot = "../.."

	plugins, err := plugin.LoadEnabledFromFS(os.DirFS(pluginsDir), ws.Plugins.Enable, "", pluginsDir)
	if err != nil {
		t.Fatalf("load plugins: %v", err)
	}
	ctx := &generate.WorkspaceContext{WS: ws, PluginsFS: os.DirFS(pluginsDir), Plugins: plugins, Warnings: warn.New()}
	got, _, err := dockerfile.Generate(ctx, dockerfile.Options{
		WorkspaceRoot: root, RepoDir: "cocoon", Plugins: plugins, Warnings: warn.New(),
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if !strings.Contains(got, `ENV COCOON_WORKSPACE="/home/testuser/workspace"`) {
		t.Errorf("deep mount must resolve COCOON_WORKSPACE flat at /home/testuser/workspace:\n%s", got)
	}
	if strings.Contains(got, `ENV COCOON_WORKSPACE="/home/testuser/workspace/snapshot-test"`) {
		t.Errorf("deep mount must not nest COCOON_WORKSPACE under the service name:\n%s", got)
	}
}

// TestGenerate_BindPathsIncludeHomeRootMount pins that a [[mounts]] target at
// exactly the user's home directory is recorded in COCOON_BIND_PATHS, so the
// entrypoint's chown sweep prunes it instead of recursively re-owning the
// host-mounted tree.
func TestGenerate_BindPathsIncludeHomeRootMount(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)
	wsPath := filepath.Join(root, "tests", "fixtures", "snapshot.cocoon.toml")
	pluginsDir := filepath.Join(root, "internal", "plugin", "catalog")
	ws, err := config.LoadWorkspace(wsPath)
	if err != nil {
		t.Fatalf("load workspace: %v", err)
	}
	ws.Mounts = []config.Mount{{Source: "/host/x", Target: "/home/${USERNAME}"}}

	plugins, err := plugin.LoadEnabledFromFS(os.DirFS(pluginsDir), ws.Plugins.Enable, "", pluginsDir)
	if err != nil {
		t.Fatalf("load plugins: %v", err)
	}
	ctx := &generate.WorkspaceContext{WS: ws, PluginsFS: os.DirFS(pluginsDir), Plugins: plugins, Warnings: warn.New()}
	got, _, err := dockerfile.Generate(ctx, dockerfile.Options{
		WorkspaceRoot: root, RepoDir: "cocoon", Plugins: plugins, Warnings: warn.New(),
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	for line := range strings.SplitSeq(got, "\n") {
		if strings.HasPrefix(line, "ENV COCOON_BIND_PATHS=") {
			if !strings.Contains(line, "/home/testuser\"") && !strings.Contains(line, "/home/testuser:") {
				t.Errorf("home-root mount missing from COCOON_BIND_PATHS: %s", line)
			}
			return
		}
	}
	t.Fatalf("ENV COCOON_BIND_PATHS not found in:\n%s", got)
}

// TestGenerate_BindPathsAreCleaned pins that COCOON_BIND_PATHS holds the
// cleaned container path of a [[mounts]] target written with a trailing "/", so the entrypoint's chown sweep prunes the mount it compares
// against.
func TestGenerate_BindPathsAreCleaned(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)
	wsPath := filepath.Join(root, "tests", "fixtures", "snapshot.cocoon.toml")
	pluginsDir := filepath.Join(root, "internal", "plugin", "catalog")
	ws, err := config.LoadWorkspace(wsPath)
	if err != nil {
		t.Fatalf("load workspace: %v", err)
	}
	ws.Mounts = []config.Mount{{Source: "/host/x", Target: "/home/${USERNAME}/.x/"}}

	plugins, err := plugin.LoadEnabledFromFS(os.DirFS(pluginsDir), ws.Plugins.Enable, "", pluginsDir)
	if err != nil {
		t.Fatalf("load plugins: %v", err)
	}
	ctx := &generate.WorkspaceContext{WS: ws, PluginsFS: os.DirFS(pluginsDir), Plugins: plugins, Warnings: warn.New()}
	got, _, err := dockerfile.Generate(ctx, dockerfile.Options{
		WorkspaceRoot: root, RepoDir: "cocoon", Plugins: plugins, Warnings: warn.New(),
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	for line := range strings.SplitSeq(got, "\n") {
		if strings.HasPrefix(line, "ENV COCOON_BIND_PATHS=") {
			if !strings.Contains(line, "/home/testuser/.x\"") && !strings.Contains(line, "/home/testuser/.x:") {
				t.Errorf("cleaned mount path missing from COCOON_BIND_PATHS: %s", line)
			}
			if strings.Contains(line, "/./") {
				t.Errorf("COCOON_BIND_PATHS keeps an uncleaned path: %s", line)
			}
			return
		}
	}
	t.Fatalf("ENV COCOON_BIND_PATHS not found in:\n%s", got)
}

// TestGenerate_MountParentsGivenToUser pins that the user-dirs RUN creates,
// owned by the user, every dir Docker would otherwise make root-owned on the
// way to a mount under the home (lair#101): the parents of bind mounts
// ([[mounts]], [home_files], the nested workspace) and of [volumes] written
// with the literal username or a trailing /. A bind target is left out unless it is the
// parent of another mount; the home and paths outside it are left out.
func TestGenerate_MountParentsGivenToUser(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)
	wsPath := filepath.Join(root, "tests", "fixtures", "snapshot-cwd.cocoon.toml")
	pluginsDir := filepath.Join(root, "internal", "plugin", "catalog")
	ws, err := config.LoadWorkspace(wsPath)
	if err != nil {
		t.Fatalf("load workspace: %v", err)
	}
	ws.Workspace.Dir = "w/x" // nested: the workspace is ~/w/x/snapshot-test
	ws.Mounts = []config.Mount{
		{Source: "/host/a", Target: "/home/${USERNAME}/.a/b/c"},
		{Source: "/host/d", Target: "/home/${USERNAME}/.a/b/d"},                // same parent as above
		{Source: "/host/n", Target: "/home/${USERNAME}/w/x/snapshot-test/m/n"}, // inside the workspace bind
		{Source: "/host/g", Target: "/home/testuser/go/pkg/g"},                 // inside the go plugin's volume
		{Source: "/host/o", Target: "/opt/x/y"},
		{Source: "/host/h", Target: "/home/${USERNAME}"},
	}
	ws.HomeFiles = &config.HomeFilesSpec{Files: []string{".h/d/f"}}
	ws.Volumes["lit"] = "/home/testuser/.l/sub"
	ws.Volumes["slash"] = "/home/${USERNAME}/.s/t/"

	plugins, err := plugin.LoadEnabledFromFS(os.DirFS(pluginsDir), ws.Plugins.Enable, "", pluginsDir)
	if err != nil {
		t.Fatalf("load plugins: %v", err)
	}
	ctx := &generate.WorkspaceContext{WS: ws, PluginsFS: os.DirFS(pluginsDir), Plugins: plugins, Warnings: warn.New()}
	got, _, err := dockerfile.Generate(ctx, dockerfile.Options{
		WorkspaceRoot: root, RepoDir: "cocoon", Plugins: plugins, Warnings: warn.New(),
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	mkdirLine, chownLine := "", ""
	lines := strings.Split(got, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "RUN mkdir -p ") && i+1 < len(lines) &&
			strings.Contains(lines[i+1], "chown ${USERNAME}:${USERNAME} ") {
			mkdirLine, chownLine = line, lines[i+1]
			break
		}
	}
	if mkdirLine == "" {
		t.Fatalf("user-dirs RUN not found in:\n%s", got)
	}
	dirs := strings.Fields(strings.TrimSuffix(strings.TrimPrefix(mkdirLine, "RUN mkdir -p "), " && \\"))
	chowned := strings.Fields(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(chownLine), "chown ${USERNAME}:${USERNAME}")))
	if !slices.Equal(dirs, chowned) {
		t.Errorf("mkdir and chown lists differ:\nmkdir: %v\nchown: %v", dirs, chowned)
	}
	if !slices.IsSorted(dirs) || len(slices.Compact(slices.Clone(dirs))) != len(dirs) {
		t.Errorf("dirs not sorted and unique: %v", dirs)
	}
	const h = "/home/${USERNAME}"
	for _, want := range []string{
		h + "/.a", h + "/.a/b", // [[mounts]] parents, once for two mounts
		h + "/.h", h + "/.h/d", // [home_files] parents
		h + "/w", h + "/w/x", // nested workspace parents
		h + "/w/x/snapshot-test", h + "/w/x/snapshot-test/m", // a bind target that is another mount's parent
		h + "/go", h + "/go/pkg", // plugin volume and a mount's parent inside it
		h + "/.l", h + "/.l/sub", // literal username normalized
		h + "/.s", h + "/.s/t", // trailing / dropped
	} {
		if !slices.Contains(dirs, want) {
			t.Errorf("user-dirs RUN misses %s: %v", want, dirs)
		}
	}
	for _, bad := range []string{
		h + "/.a/b/c", h + "/.a/b/d", h + "/.h/d/f", h + "/w/x/snapshot-test/m/n", h + "/go/pkg/g",
		h, "/home", "/opt", "/opt/x", "/home/testuser", "/home/testuser/.l", "/home/testuser/.l/sub",
		h + "/.s/t/",
	} {
		if slices.Contains(dirs, bad) {
			t.Errorf("user-dirs RUN must not create %s: %v", bad, dirs)
		}
	}
}

// TestEntrypointScript pins the contract of the embedded entrypoint: a bash
// script that branches on root and drops privileges via setpriv.
func TestEntrypointScript(t *testing.T) {
	t.Parallel()

	got := dockerfile.EntrypointScript()
	for _, want := range []string{
		"#!/bin/bash\n",
		"COCOON_WORKSPACE",
		"COCOON_BIND_PATHS",
		`[ "$(id -u)" -ne 0 ]`,
		"setpriv",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("EntrypointScript missing %q", want)
		}
	}
}

// TestEntrypointScript_BashSyntax runs `bash -n` over the embedded
// docker-entrypoint.sh. The string-contains test above cannot catch a
// parse error, and a broken entrypoint only fails at container start —
// while running as root mid-uid/gid-remap.
func TestEntrypointScript_BashSyntax(t *testing.T) {
	t.Parallel()
	assertBashSyntax(t, dockerfile.EntrypointScript())
}

// assertBashSyntax writes script to a temp file and runs `bash -n` over it,
// failing on any parse error. Skips when bash is not on PATH.
func assertBashSyntax(t *testing.T, script string) {
	t.Helper()
	bashPath, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not on PATH")
	}
	scriptPath := filepath.Join(t.TempDir(), "script.sh")
	if writeErr := os.WriteFile(scriptPath, []byte(script), 0o600); writeErr != nil {
		t.Fatalf("write script: %v", writeErr)
	}
	cmd := exec.CommandContext(t.Context(), bashPath, "-n", scriptPath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if runErr := cmd.Run(); runErr != nil {
		t.Fatalf("bash -n rejected the embedded script: %v\n%s", runErr, stderr.String())
	}
}

// TestGenerate_PasswordSudo pins the password-sudo block: it rewrites the
// sudoers entry to require a password and tells the entrypoint to set one, and
// neither mounts a secret nor sets a password in the image. It is emitted AFTER
// the plugin installs (the snapshot fixture enables aws-cli, which runs `sudo
// ./aws/install` at build time) so build-time sudo stays passwordless until the
// final lock-down. The base passwordless user-creation line is untouched;
// nopasswd output does not carry the block.
//
//nolint:paralleltest // loads the shared snapshot fixture twice; cheap, no shared state
func TestGenerate_PasswordSudo(t *testing.T) {
	root := repoRoot(t)
	wsPath := filepath.Join(root, "tests", "fixtures", "snapshot.cocoon.toml")
	pluginsDir := filepath.Join(root, "internal", "plugin", "catalog")
	gen := func(mode string) string {
		ws, err := config.LoadWorkspace(wsPath)
		if err != nil {
			t.Fatalf("load workspace: %v", err)
		}
		if mode != "" {
			m := mode
			ws.Container.Sudo = &config.SudoSpec{Mode: &m}
		}
		plugins, err := plugin.LoadEnabledFromFS(os.DirFS(pluginsDir), ws.Plugins.Enable, "", pluginsDir)
		if err != nil {
			t.Fatalf("load plugins: %v", err)
		}
		ctx := &generate.WorkspaceContext{WS: ws, PluginsFS: os.DirFS(pluginsDir), Plugins: plugins, Warnings: warn.New()}
		got, _, gerr := dockerfile.Generate(ctx, dockerfile.Options{
			WorkspaceRoot: root, RepoDir: "cocoon", Plugins: plugins, Warnings: warn.New(),
		})
		if gerr != nil {
			t.Fatalf("generate: %v", gerr)
		}
		return got
	}

	pw := gen(config.SudoModePassword)
	for _, want := range []string{
		`RUN echo "${USERNAME} ALL=(ALL) ALL" > /etc/sudoers.d/${USERNAME}`,
		"\nENV COCOON_SUDO=password\n",
	} {
		if !strings.Contains(pw, want) {
			t.Errorf("password Dockerfile missing %q\n--- got ---\n%s", want, pw)
		}
	}
	for _, reject := range []string{"type=secret", "| chpasswd"} {
		if strings.Contains(pw, reject) {
			t.Errorf("password Dockerfile must leave the password out of the image, found %q", reject)
		}
	}
	// The base user-creation RUN still writes the passwordless line first
	// (the password RUN overwrites it).
	if !strings.Contains(pw, `echo "${USERNAME} ALL=(ALL) NOPASSWD:ALL"`) {
		t.Error("password Dockerfile dropped the base user-creation NOPASSWD line")
	}
	// The password RUN must come AFTER plugin installs so build-time sudo is
	// still passwordless when an installer calls it (aws-cli runs
	// `sudo ./aws/install`); tightening sudoers before that breaks the build.
	awsIdx := strings.Index(pw, "source=aws-cli/install.archive.sh")
	pwIdx := strings.Index(pw, `ALL=(ALL) ALL"`)
	if awsIdx < 0 {
		t.Fatal("snapshot fixture expected to enable aws-cli (the RUN of its script not found)")
	}
	if pwIdx < 0 || awsIdx > pwIdx {
		t.Errorf("password setup must come after plugin installs that use sudo (awsIdx=%d pwIdx=%d)", awsIdx, pwIdx)
	}
	// And after the USER switch (it is the final root-context step).
	if pwIdx < strings.Index(pw, "\nUSER ${USERNAME}") {
		t.Error("password setup RUN must come after the USER ${USERNAME} switch")
	}

	nopw := gen("")
	if strings.Contains(nopw, "COCOON_SUDO") || strings.Contains(nopw, `ALL=(ALL) ALL"`) {
		t.Errorf("nopasswd Dockerfile must not emit the password-sudo block\n--- got ---\n%s", nopw)
	}
}

// TestGenerate_ImageSyncDirs pins which dirs the snapshot RUN covers: ~/.local
// plus the refresh_volumes of enabled plugins only, and that the one RUN
// runs as root (the snapshot must not follow a uid remap's usermod -u, and
// the RUN must not depend on the USER post_plugins left) before the shell
// history setup (a history file in a snapshot would overwrite the user's
// history whenever the image changes).
//
//nolint:paralleltest // mutates the shared fixture per case
func TestGenerate_ImageSyncDirs(t *testing.T) {
	cases := []struct {
		name   string
		enable []string
		want   string
	}{
		{name: "bun-and-rust", enable: []string{"bun", "rust"}, want: "for d in .local .bun; do"},
		{name: "codex", enable: []string{"codex"}, want: "for d in .local .codex/packages; do"},
		{name: "rust-only", enable: []string{"rust"}, want: "for d in .local; do"},
		{name: "all-three", enable: []string{"nerd-fonts", "bun", "proto"}, want: "for d in .local .fonts .bun .proto; do"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := generateFixture(t, func(ws *config.Workspace) {
				ws.Plugins.Enable = tc.enable
				ws.Plugins.Versions = nil
				ws.Plugins.OptionsRaw = nil
			}, nil, warn.New())
			require.Equal(t, 1, strings.Count(got, "for d in "), got)
			require.Equal(t, 1, strings.Count(got, tc.want), got)
			snapAt := strings.Index(got, tc.want)
			runAt := strings.LastIndex(got[:snapAt], "\nRUN ")
			require.True(t, strings.HasSuffix(got[:runAt+1], "\nUSER root\n"), "snapshot RUN must directly follow USER root")
			historyAt := strings.Index(got, "# Setup persistent shell history")
			require.Positive(t, historyAt)
			userAt := strings.Index(got[snapAt:], "\nUSER ")
			require.True(t, strings.HasPrefix(got[snapAt+userAt:], "\nUSER ${USERNAME}\n"), "must switch back to the user after the snapshot")
			require.Less(t, snapAt+userAt, historyAt)
			require.NotContains(t, got, `"$HOME/$d`, "no image-sync step may depend on the build's HOME")
		})
	}
}

// TestGenerate_WarnsRefreshVolumeMounted pins the warning for a [[mounts]]
// entry that replaces a plugin's refresh_volumes dir, and that the snapshot
// RUN leaves that dir out: a mount inside the dir or at a plugin volume that
// is not refreshed (claude-code's ~/.claude) warns nothing.
//
//nolint:paralleltest // mutates the shared fixture per case
func TestGenerate_WarnsRefreshVolumeMounted(t *testing.T) {
	cases := []struct {
		name     string
		enable   []string
		target   string
		wantArgs []any // nil: no warning
		wantDirs string
	}{
		{
			name: "at-bun", enable: []string{"bun"}, target: "/home/${USERNAME}/.bun",
			wantArgs: []any{"mounts.0.target", "bun", "~/.bun"}, wantDirs: "for d in .local; do",
		},
		{
			name: "at-bun-literal-user-trailing-slash", enable: []string{"bun"}, target: "/home/testuser/.bun/",
			wantArgs: []any{"mounts.0.target", "bun", "~/.bun"}, wantDirs: "for d in .local; do",
		},
		{
			name: "codex-home", enable: []string{"codex"}, target: "/home/${USERNAME}/.codex",
			wantArgs: []any{"mounts.0.target", "codex", "~/.codex"}, wantDirs: "for d in .local; do",
		},
		{
			name: "codex-packages", enable: []string{"codex"}, target: "/home/${USERNAME}/.codex/packages",
			wantArgs: []any{"mounts.0.target", "codex", "~/.codex/packages"}, wantDirs: "for d in .local; do",
		},
		{
			name: "codex-skills", enable: []string{"codex"}, target: "/home/${USERNAME}/.codex/skills",
			wantDirs: "for d in .local .codex/packages; do",
		},
		{
			name: "inside-bun", enable: []string{"bun"}, target: "/home/${USERNAME}/.bun/inside",
			wantDirs: "for d in .local .bun; do",
		},
		{
			name: "not-refreshed", enable: []string{"claude-code"}, target: "/home/${USERNAME}/.claude",
			wantDirs: "for d in .local; do",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sink := warn.New()
			got := generateFixture(t, func(ws *config.Workspace) {
				ws.Plugins.Enable = tc.enable
				ws.Plugins.Versions = nil
				ws.Plugins.OptionsRaw = nil
				ws.Mounts = []config.Mount{{Source: "/host/dir", Target: tc.target}}
			}, nil, sink)
			var args [][]any
			for _, w := range sink.All() {
				if w.Code == warn.RefreshVolumeMounted {
					args = append(args, w.Args)
				}
			}
			if tc.wantArgs == nil {
				require.Empty(t, args)
			} else {
				require.Equal(t, [][]any{tc.wantArgs}, args)
			}
			require.Contains(t, got, tc.wantDirs)
		})
	}
}

// imageSyncRun returns the image-sync RUN of a generated Dockerfile as a
// shell script, with /home/${USERNAME} pointed at home.
func imageSyncRun(t *testing.T, got, home string) string {
	t.Helper()
	at := strings.Index(got, ".image-sync/stamps")
	require.Positive(t, at, got)
	start := strings.LastIndex(got[:at], "\nRUN ") + len("\nRUN ")
	end := at + strings.Index(got[at:], "\nUSER ")
	return strings.ReplaceAll(got[start:end], "/home/${USERNAME}", home)
}

// TestGenerate_ImageSyncSnapshotRun runs the generated snapshot RUN against a
// temp home with install and chown stubbed (USERNAME must name a real user and
// group, as find looks them up): a missing dir is created owned by
// the user and an existing one is left alone; the snapshot is taken before
// the stamp is written, so the stamp never rides a snapshot into a volume (a
// partial copy would then skip the retry); the dir's stamp is handed to the
// user, who rewrites it at start; and the image's stamp matches it.
//
//nolint:paralleltest // subprocess
func TestGenerate_ImageSyncSnapshotRun(t *testing.T) {
	got := generateFixture(t, func(ws *config.Workspace) {
		ws.Container.Username = "root"
		ws.Plugins.Enable = []string{"bun", "codex"}
		ws.Plugins.Versions = nil
		ws.Plugins.OptionsRaw = nil
	}, nil, warn.New())
	home := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".bun", "bin"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(home, ".bun", "bin", "bun"), []byte("b"), 0o600))

	stubDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "calls.log")
	for name, body := range map[string]string{
		"install": `for a; do last=$a; done; mkdir -p "$last"`,
		"chown":   "",
		"getent":  `echo "u:x:0:0::/check/home:/bin/sh"`,
	} {
		script := "#!/bin/sh\nprintf '%s %s\\n' '" + name + "' \"$*\" >> \"$STUB_LOG\"\n" + body + "\n"
		require.NoError(t, os.WriteFile(filepath.Join(stubDir, name), []byte(script), 0o700)) //nolint:gosec // test stub must be executable
	}
	cmd := exec.CommandContext(t.Context(), "sh", "-c", imageSyncRun(t, got, home))
	cmd.Env = []string{"PATH=" + stubDir + ":" + os.Getenv("PATH"), "STUB_LOG=" + logPath, "USERNAME=root", "HOME=/check/home"}
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))

	log := readFile(t, logPath)
	require.Contains(t, log, "install -d -o root -g root "+filepath.Join(home, ".local")+"\n")
	require.NotContains(t, log, "install -d -o root -g root "+filepath.Join(home, ".bun"), "an existing dir must be left alone")
	for d, key := range map[string]string{".local": ".local", ".bun": ".bun", ".codex/packages": ".codex+packages"} {
		stamp := filepath.Join(home, d, ".cocoon-image-stamp")
		require.Contains(t, log, "chown root:root "+stamp+"\n")
		want := readFile(t, filepath.Join(home, ".image-sync", "stamps", key))
		require.NotEmpty(t, strings.TrimSpace(want))
		require.Equal(t, want, readFile(t, stamp))
		list, listErr := exec.CommandContext(t.Context(), "tar", "-tf", filepath.Join(home, ".image-sync", "files", key+".tar")).CombinedOutput()
		require.NoError(t, listErr, string(list))
		require.NotContains(t, string(list), ".cocoon-image-stamp", "the stamp must not be in the snapshot")
		if d == ".bun" {
			require.Contains(t, string(list), "./bin/bun")
		}
	}
}

// runImageSyncOwnership runs the generated snapshot RUN for ~/.local against
// home with chown and tar logging their calls (tar still runs), and returns
// the paths chowned (the stamp's chown left out), whether every such chown
// passed -h and came before the first tar.
func runImageSyncOwnership(t *testing.T, home, username string) (chowned []string, allH, beforeTar bool) {
	t.Helper()
	got := generateFixture(t, func(ws *config.Workspace) {
		ws.Container.Username = username
		ws.Plugins.Enable = nil
		ws.Plugins.Versions = nil
		ws.Plugins.OptionsRaw = nil
	}, nil, warn.New())
	tarPath, err := exec.LookPath("tar")
	require.NoError(t, err)
	stubDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "calls.log")
	for name, body := range map[string]string{
		"chown":  "",
		"getent": `echo "u:x:0:0::/check/home:/bin/sh"`,
		"tar":    stubtest.Exec(tarPath) + ` "$@"`,
	} {
		script := "#!/bin/sh\nprintf '%s %s\\n' '" + name + "' \"$*\" >> \"$STUB_LOG\"\n" + body + "\n"
		require.NoError(t, os.WriteFile(filepath.Join(stubDir, name), []byte(script), 0o700)) //nolint:gosec // test stub must be executable
	}
	cmd := exec.CommandContext(t.Context(), "sh", "-c", imageSyncRun(t, got, home))
	cmd.Env = []string{"PATH=" + stubDir + ":" + os.Getenv("PATH"), "STUB_LOG=" + logPath, "USERNAME=" + username, "HOME=/check/home"}
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))

	allH, beforeTar = true, true
	sawTar := false
	for line := range strings.SplitSeq(readFile(t, logPath), "\n") {
		if strings.HasPrefix(line, "tar ") {
			sawTar = true
			continue
		}
		if !strings.HasPrefix(line, "chown ") || strings.HasSuffix(line, ".cocoon-image-stamp") {
			continue
		}
		// {} + batches many paths into one call; the temp paths hold no spaces.
		hasH := false
		for _, arg := range strings.Fields(line)[1:] {
			switch {
			case strings.HasPrefix(arg, "-"):
				hasH = hasH || strings.Contains(arg, "h")
			case strings.HasPrefix(arg, "/"):
				chowned = append(chowned, arg)
			}
		}
		allH = allH && hasH
		beforeTar = beforeTar && !sawTar
	}
	require.True(t, sawTar, "the RUN must take the snapshot")
	return chowned, allH, beforeTar
}

// giveAway hands paths to uid 65534 when the test runs as root, so that they
// are not owned by USERNAME=root; as any other user they already are not.
func giveAway(t *testing.T, paths ...string) {
	t.Helper()
	if os.Geteuid() != 0 {
		return
	}
	for _, p := range paths {
		require.NoError(t, os.Lchown(p, 65534, 65534))
	}
}

// TestGenerate_ImageSyncSnapshotRunOwnsEntries pins that the snapshot RUN
// gives the user every entry of a synced dir that is not theirs before the
// snapshot is taken, without following symlinks, and that it replaces a
// hard-linked file by a copy first, so the chown cannot reach the link's
// other name outside the dir. USERNAME=root makes the test's files "not the
// user's".
//
//nolint:paralleltest // subprocess
func TestGenerate_ImageSyncSnapshotRunOwnsEntries(t *testing.T) {
	home := t.TempDir()
	local := filepath.Join(home, ".local")
	outsideDir := t.TempDir()
	outside := filepath.Join(outsideDir, "tool")
	require.NoError(t, os.MkdirAll(filepath.Join(local, "share", "sub"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(local, "share", "sub", "f"), []byte("f"), 0o600))
	require.NoError(t, os.WriteFile(outside, []byte("outside"), 0o755)) //nolint:gosec // an executable stands in for a tool in /usr
	require.NoError(t, os.Link(outside, filepath.Join(local, "tool")))
	require.NoError(t, os.Symlink(outsideDir, filepath.Join(local, "link")))
	require.NoError(t, os.Link(filepath.Join(local, "link"), filepath.Join(local, "link2")))
	giveAway(t, local, filepath.Join(local, "share"), filepath.Join(local, "share", "sub"),
		filepath.Join(local, "share", "sub", "f"), outside, filepath.Join(local, "link"), outsideDir)
	outsideInfo, err := os.Stat(outside)
	require.NoError(t, err)

	chowned, allH, beforeTar := runImageSyncOwnership(t, home, "root")

	require.True(t, beforeTar, "the entries must be the user's before the snapshot is taken")
	require.True(t, allH, "chown must not follow a symlink to its target")
	for _, p := range []string{local + "/", local + "/share", local + "/share/sub", local + "/share/sub/f", local + "/tool", local + "/link", local + "/link2"} {
		require.Contains(t, chowned, p)
	}
	require.NotContains(t, chowned, outsideDir, "a symlink in the dir must not be followed")
	require.NotContains(t, chowned, outside)
	for _, p := range chowned {
		require.False(t, strings.HasPrefix(p, local+"/link/"), "find must not descend through a symlink: %s", p)
	}

	inside, err := os.Stat(filepath.Join(local, "tool"))
	require.NoError(t, err)
	require.False(t, os.SameFile(outsideInfo, inside), "a hard-linked file must be replaced by a copy before the chown")
	require.Equal(t, "outside", readFile(t, filepath.Join(local, "tool")))
	require.Equal(t, "outside", readFile(t, outside))
	linkInfo, err := os.Lstat(filepath.Join(local, "link2"))
	require.NoError(t, err)
	require.Equal(t, os.ModeSymlink, linkInfo.Mode().Type(), "a hard-linked symlink must stay a symlink")
}

// TestGenerate_ImageSyncSnapshotRunFollowsSyncedDirSymlink pins that a synced
// dir that is itself a symlink has its target's entries given to the user, as
// the snapshot's tar -C follows it.
//
//nolint:paralleltest // subprocess
func TestGenerate_ImageSyncSnapshotRunFollowsSyncedDirSymlink(t *testing.T) {
	home := t.TempDir()
	target := filepath.Join(t.TempDir(), "real")
	require.NoError(t, os.MkdirAll(target, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(target, "f"), []byte("f"), 0o600))
	require.NoError(t, os.Symlink(target, filepath.Join(home, ".local")))
	giveAway(t, target, filepath.Join(target, "f"))

	chowned, _, _ := runImageSyncOwnership(t, home, "root")

	require.Contains(t, chowned, filepath.Join(home, ".local", "f"))
}

// TestGenerate_ImageSyncSnapshotRunKeepsOwnedEntries pins that entries already
// owned by the user are not chowned: a chown copies a file into the RUN's
// layer, so chowning everything would duplicate the synced dirs in the image.
//
//nolint:paralleltest // subprocess
func TestGenerate_ImageSyncSnapshotRunKeepsOwnedEntries(t *testing.T) {
	me, err := user.Current()
	require.NoError(t, err)
	grp, err := user.LookupGroupId(me.Gid)
	require.NoError(t, err)
	if grp.Name != me.Username {
		t.Skipf("USERNAME names both the owner and the group; %s's primary group is %s", me.Username, grp.Name)
	}
	home := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".local", "share"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(home, ".local", "share", "f"), []byte("f"), 0o600))

	chowned, _, _ := runImageSyncOwnership(t, home, me.Username)

	require.Empty(t, chowned)
}

// TestGenerate_ContainerEnv pins that [container.env] renders as one ENV
// instruction with sorted keys, after the plugin installs (so a PATH append
// lands behind the plugins' PATH) and before [dockerfile].post_plugins and
// the cocoon-path RUN (which records the final image PATH).
//
//nolint:paralleltest // generateFixture loads the shared snapshot fixture
func TestGenerate_ContainerEnv(t *testing.T) {
	post := "RUN echo post-plugins-marker"
	df := generateFixture(t, func(ws *config.Workspace) {
		ws.Container.Env = map[string]string{
			"PATH":     "$PATH:/home/${USERNAME}/.npm-global/bin",
			"A_TOOL":   "/opt/a",
			"lower_ok": "x y",
		}
		ws.Dockerfile = &config.DockerfileSpec{PostPlugins: &post}
	}, nil, warn.New())

	want := "ENV A_TOOL=\"/opt/a\" \\\n" +
		"    PATH=\"$PATH:/home/${USERNAME}/.npm-global/bin\" \\\n" +
		"    lower_ok=\"x y\"\n"
	at := strings.Index(df, want)
	if at < 0 {
		t.Fatalf("Dockerfile has no [container.env] ENV block %q", want)
	}
	if n := strings.Count(df, "/.npm-global/bin"); n != 1 {
		t.Errorf("[container.env] value appears %d times, want 1", n)
	}
	if last := strings.LastIndex(df, "# Configure "); last > at {
		t.Error("[container.env] must come after every plugin install")
	}
	if p := strings.Index(df, post); p < at {
		t.Error("[container.env] must come before [dockerfile].post_plugins")
	}
	loginPathScript(t, df)
}

// TestGenerate_ContainerEnvEmpty pins that no ENV block is written without
// [container.env].
//
//nolint:paralleltest // generateFixture loads the shared snapshot fixture
func TestGenerate_ContainerEnvEmpty(t *testing.T) {
	base := generateFixture(t, nil, nil, warn.New())
	empty := generateFixture(t, func(ws *config.Workspace) {
		ws.Container.Env = map[string]string{}
	}, nil, warn.New())
	if base != empty {
		t.Error("an empty [container.env] must render the same Dockerfile as none")
	}
}

// TestGenerate_ContainerEnvReservesLaterArgs pins that every ARG the
// Dockerfile still reads after the [container.env] ENV is a reserved
// [container.env] key: an ENV wins over an ARG of the same name, so
// `USERNAME = "other"` would change the later USER, WORKDIR and RUN steps.
//
//nolint:paralleltest // generateFixture loads the shared snapshot fixture
func TestGenerate_ContainerEnvReservesLaterArgs(t *testing.T) {
	const marker = "COCOON_TEST_MARKER"
	df := generateFixture(t, func(ws *config.Workspace) {
		ws.Container.Env = map[string]string{marker: "x"}
	}, nil, warn.New())
	at := strings.Index(df, marker+`="x"`)
	if at < 0 {
		t.Fatal("Dockerfile has no [container.env] ENV")
	}
	_, stage, ok := strings.Cut(df, "\nFROM ")
	if !ok {
		t.Fatal("Dockerfile has no FROM")
	}
	after := df[at:]
	args := regexp.MustCompile(`(?m)^ARG ([A-Za-z_][A-Za-z0-9_]*)`).FindAllStringSubmatch(stage, -1)
	if len(args) == 0 {
		t.Fatal("no ARG after FROM; the check would prove nothing")
	}
	for _, m := range args {
		name := m[1]
		used := regexp.MustCompile(`\$\{?` + name + `\b`).MatchString(after)
		if used && !config.EnvKeyReserved(name) {
			t.Errorf("ARG %s is read after [container.env] but is not a reserved key", name)
		}
	}
}
