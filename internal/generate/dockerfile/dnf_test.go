package dockerfile_test

import (
	"os"
	"os/exec"
	"path/filepath"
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

// generateDnf renders the dnf snapshot fixture after applying mut, with the
// given plugins enabled.
func generateDnf(t *testing.T, mut func(*config.Workspace), plugins map[string]*plugin.Plugin, sink *warn.Sink) string {
	t.Helper()
	root := repoRoot(t)
	ws, err := config.LoadWorkspace(filepath.Join(root, "tests", "fixtures", "snapshot-dnf.cocoon.toml"))
	require.NoError(t, err)
	if mut != nil {
		mut(ws)
	}
	for id := range plugins {
		ws.Plugins.Enable = append(ws.Plugins.Enable, id)
	}
	scripts := os.DirFS(filepath.Join(root, "internal", "plugin", "catalog"))
	ctx := &generate.WorkspaceContext{WS: ws, PluginsFS: scripts, Plugins: plugins, Warnings: sink}
	got, _, err := dockerfile.Generate(ctx, dockerfile.Options{WorkspaceRoot: root, RepoDir: "cocoon", Plugins: plugins, Warnings: sink})
	require.NoError(t, err)
	return got
}

// dockerfileRuns returns each RUN of df with its continuation lines.
func dockerfileRuns(df string) []string {
	var runs []string
	for i, lines := 0, strings.Split(df, "\n"); i < len(lines); i++ {
		if !strings.HasPrefix(lines[i], "RUN ") {
			continue
		}
		start := i
		for strings.HasSuffix(lines[i], "\\") && i+1 < len(lines) {
			i++
		}
		runs = append(runs, strings.Join(lines[start:i+1], "\n"))
	}
	return runs
}

// goPlugin is the catalog's go plugin, needing the dnf packages given.
func goPlugin(t *testing.T, packages ...string) map[string]*plugin.Plugin {
	t.Helper()
	p, err := plugin.Load(filepath.Join(repoRoot(t), "internal", "plugin", "catalog", "go", "plugin.toml"))
	require.NoError(t, err)
	p.Dnf = &plugin.Dnf{Packages: packages}
	return map[string]*plugin.Plugin{"go": p}
}

// TestTrivyIgnore_DS0019PremiseStillHolds guards the reasoning behind the
// AVD-DS-0019 suppression: with dnf's cache in a mount there is nothing for
// "dnf clean all" to remove. A RUN that calls dnf without the mount would leave
// the cache in the image, unseen by Trivy. A plugin's install script may call it.
func TestTrivyIgnore_DS0019PremiseStillHolds(t *testing.T) {
	t.Parallel()
	df := generateDnf(t, nil, goPlugin(t, "unzip"), warn.New())
	n, scripts := 0, 0
	for _, run := range dockerfileRuns(df) {
		script := strings.Contains(run, "bash /run/cocoon-install.sh")
		switch {
		case script:
			scripts++
		case strings.Contains(run, "dnf install"):
			n++
		default:
			continue
		}
		if !strings.Contains(run, "--mount=type=cache,target=/var/cache/dnf") {
			t.Errorf("a RUN calls dnf without the cache mount, so the AVD-DS-0019 suppression in %s is unjustified:\n%s", trivyIgnoreFile, run)
		}
		if !script && !strings.Contains(run, "--setopt=install_weak_deps=False") {
			t.Errorf("a RUN installs weak dependencies:\n%s", run)
		}
	}
	// base, repo_packages, packages and the plugins' packages
	require.Equal(t, 4, n)
	require.Equal(t, 1, scripts)
	require.Equal(t, strings.Count(df, "dnf install -y"), n, "a dnf install outside the RUNs this test reads")
}

// TestGenerate_DnfInstallsEachPackageOnce pins that a package an earlier step
// installs is left out of the later ones.
func TestGenerate_DnfInstallsEachPackageOnce(t *testing.T) {
	t.Parallel()
	df := generateDnf(t, func(ws *config.Workspace) {
		ws.Dnf.RepoPackages = []string{"spal-release", "curl"}
		ws.Dnf.Packages = []string{"git", "tar", "spal-release", "git"}
	}, goPlugin(t, "unzip", "git", "gzip"), warn.New())
	for _, pkg := range []string{"curl", "tar", "gzip", "git", "spal-release", "unzip"} {
		require.Equalf(t, 1, strings.Count(df, "    "+pkg+" \\\n"), "%s is not installed exactly once:\n%s", pkg, df)
	}
}

// TestGenerate_DnfOmitsEmptySteps pins that a config without [dnf] and
// [certificates] installs the base packages alone.
func TestGenerate_DnfOmitsEmptySteps(t *testing.T) {
	t.Parallel()
	df := generateDnf(t, func(ws *config.Workspace) { ws.Dnf, ws.Certificates = nil, nil }, nil, warn.New())
	require.Equal(t, 1, strings.Count(df, "dnf install"))
	for _, s := range []string{"[dnf]", "[[dnf.repos]]", "proxy=", "/etc/yum.repos.d", "update-ca-trust", "SSL_CERT_FILE", "Plugin dnf"} {
		require.NotContains(t, df, s)
	}
}

// TestGenerate_DnfHasNothingOfDebian pins that no path or tool that only the
// apt images have is left in the output.
func TestGenerate_DnfHasNothingOfDebian(t *testing.T) {
	t.Parallel()
	for _, shell := range []string{"bash", "zsh"} {
		df := generateDnf(t, func(ws *config.Workspace) { ws.Container.Shell = &config.ContainerShellSpec{Default: &shell} }, nil, warn.New())
		for _, s := range []string{
			"apt-get", "/var/lib/apt", "Debian", "locale-gen", "update-ca-certificates", "/usr/local/share/ca-certificates",
			"/etc/ssl/certs/ca-certificates.crt", "/etc/zsh/", "zsh-autosuggestions.zsh",
		} {
			require.NotContainsf(t, df, s, "shell %s", shell)
		}
	}
}

// TestGenerate_DnfZshAutosuggestionsWarning pins that gen says which of the
// login shell's packages the image lacks, only when that shell is chosen, and not
// when [dnf].packages installs it from an added repository: .zshrc then loads it.
func TestGenerate_DnfZshAutosuggestionsWarning(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		shell      string
		packages   []string
		want       int
		wantSource bool
	}{
		{"bash", nil, 0, false},
		{"zsh", nil, 1, false},
		{"zsh", []string{"zsh-autosuggestions"}, 0, true},
	} {
		sink := warn.New()
		df := generateDnf(t, func(ws *config.Workspace) {
			ws.Container.Shell = &config.ContainerShellSpec{Default: &tc.shell}
			ws.Dnf.Packages = tc.packages
		}, nil, sink)
		n := 0
		for _, w := range sink.All() {
			if w.Code == warn.ShellPackageMissing {
				n++
			}
		}
		require.Equalf(t, tc.want, n, "%+v", tc)
		require.Equalf(t, tc.wantSource, strings.Contains(df, "zsh-autosuggestions.zsh"), "%+v", tc)
	}
}

// TestGenerate_DnfLoginEnvFile pins that the saved environment is loaded from
// sh.local, which /etc/profile reads after lang.sh (that one unsets LC_ALL) and
// /etc/bashrc does not read (a nested bash keeps the values changed since).
func TestGenerate_DnfLoginEnvFile(t *testing.T) {
	t.Parallel()
	script := loginPathScript(t, generateDnf(t, nil, nil, warn.New()))
	require.Contains(t, script, "cat >>/etc/profile.d/sh.local <<'COCOON_ENV_SH'\n")
	require.NotContains(t, script, "cocoon-env.sh")
}

// TestGenerate_DnfLoginPathKeepsOrder pins that a dir that links to one already
// in PATH goes behind it, not in front: su - leaves out /bin, a link to
// /usr/bin, and in front it would hide every command of /usr/local/bin.
func TestGenerate_DnfLoginPathKeepsOrder(t *testing.T) {
	t.Parallel()
	script := loginPathScript(t, generateDnf(t, nil, nil, warn.New()))
	_, loader, ok := strings.Cut(script, "<<'COCOON_PATH_SH'\n")
	require.True(t, ok)
	loader, _, ok = strings.Cut(loader, "\nCOCOON_PATH_SH\n")
	require.True(t, ok)
	loader = strings.ReplaceAll(loader, loginPathUID, "echo 1000")

	root := t.TempDir()
	for _, d := range []string{"usr/local/bin", "usr/bin", "home/bin"} {
		require.NoError(t, os.MkdirAll(filepath.Join(root, d), 0o700))
	}
	require.NoError(t, os.Symlink("usr/bin", filepath.Join(root, "bin")))
	const image = "R/usr/local/bin:R/usr/bin:R/bin:R/home/bin:R/gone"
	for _, tc := range []struct{ name, incoming, want string }{
		{"su", "R/usr/local/bin:R/usr/bin", "R/home/bin:R/gone:R/usr/local/bin:R/usr/bin:R/bin"},
		{"link-only", "R/usr/local/bin:R/bin", "R/home/bin:R/gone:R/usr/local/bin:R/bin:R/usr/bin"},
		{"nothing-missing", image, image},
		{"empty", "", "R/usr/local/bin:R/usr/bin:R/home/bin:R/gone:R/bin"},
	} {
		for _, shell := range []string{"sh", "bash", "zsh"} {
			t.Run(tc.name+"/"+shell, func(t *testing.T) {
				t.Parallel()
				path, err := exec.LookPath(shell)
				if err != nil {
					t.Skipf("%s not found", shell)
				}
				body := "cocoon_image_path='" + image + "'\nPATH='" + tc.incoming + "'\n" + loader + "\nprintf '%s' \"$PATH\"\n"
				if shell == "zsh" {
					body = "emulate sh\n" + body
				}
				out, err := exec.CommandContext(t.Context(), path, "-c", strings.ReplaceAll(body, "R/", root+"/")).CombinedOutput()
				require.NoErrorf(t, err, "%s", out)
				require.Equal(t, strings.ReplaceAll(tc.want, "R/", root+"/"), string(out))
			})
		}
	}
}

// TestGenerate_DnfRepoFile runs the RUN that writes a [[dnf.repos]] entry: the
// file must keep the values as they are, with the signature check on.
func TestGenerate_DnfRepoFile(t *testing.T) {
	t.Parallel()
	const target = ">/etc/yum.repos.d/cocoon-x.repo"
	df := generateDnf(t, func(ws *config.Workspace) {
		ws.Dnf.Repos = []config.DnfRepo{{Name: "x", URL: "https://e.com/$releasever/it's/$(id)", KeyURL: "https://e.com/k?a=1&b=%20"}}
	}, nil, warn.New())
	var script string
	for _, run := range dockerfileRuns(df) {
		if strings.Contains(run, target) {
			script = strings.TrimPrefix(run, "RUN ")
		}
	}
	require.NotEmpty(t, script)
	out := filepath.Join(t.TempDir(), "x.repo")
	runShell(t, strings.Replace(script, target, ">'"+out+"'", 1), nil)
	got, err := os.ReadFile(out)
	require.NoError(t, err)
	require.Equal(t, "[cocoon-x]\nname=x\nbaseurl=https://e.com/$releasever/it's/$(id)\nenabled=1\n"+
		"gpgcheck=1\ngpgkey=https://e.com/k?a=1&b=%20\nskip_if_unavailable=0\npriority=10\n", string(got))
}

// runShell runs script under sh with only the stub dirs in PATH, or the test's
// own PATH when there are none, and returns its exit code.
func runShell(t *testing.T, script string, env []string) int {
	t.Helper()
	sh, err := exec.LookPath("sh")
	require.NoError(t, err)
	c := exec.CommandContext(t.Context(), sh, "-c", script)
	c.Env = env
	out, err := c.CombinedOutput()
	if c.ProcessState == nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	return c.ProcessState.ExitCode()
}

// TestGenerate_DnfCertInstall runs the certificate RUN with no command but cp
// and update-ca-trust, as the image has no find: every .crt and .cer file is
// trusted, an empty dir changes nothing, and a failure stops the build.
//
//nolint:paralleltest // stubtest.Write panics in a parallel test
func TestGenerate_DnfCertInstall(t *testing.T) {
	var block string
	for _, run := range dockerfileRuns(generateDnf(t, nil, nil, warn.New())) {
		if strings.Contains(run, "update-ca-trust") {
			block = run
		}
	}
	require.NotEmpty(t, block)
	_, script, ok := strings.Cut(block, "target=/tmp/cocoon-user-certs \\\n")
	require.True(t, ok)
	cp, err := exec.LookPath("cp")
	require.NoError(t, err)

	cases := []struct {
		name     string
		files    []string
		cp       string
		wantCode int
		want     []string // trusted files, then "updated"
	}{
		{"none", nil, stubtest.Exec(cp) + ` "$@"`, 0, nil},
		{"other-files", []string{"a.pem", "README"}, stubtest.Exec(cp) + ` "$@"`, 0, nil},
		{"crt-and-cer", []string{"a.crt", "b c.cer", "d.pem"}, stubtest.Exec(cp) + ` "$@"`, 0, []string{"a.crt", "b c.cer", "updated"}},
		{"cp-fails", []string{"a.crt"}, "exit 3", 1, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			certs, trusted, bin := filepath.Join(dir, "certs"), filepath.Join(dir, "trusted"), filepath.Join(dir, "bin")
			for _, d := range []string{certs, trusted, bin} {
				require.NoError(t, os.Mkdir(d, 0o700))
			}
			for _, f := range tc.files {
				require.NoError(t, os.WriteFile(filepath.Join(certs, f), []byte("x"), 0o600))
			}
			stubtest.Write(t, bin, map[string]string{
				"cp":              "#!/bin/sh\n" + tc.cp + "\n",
				"update-ca-trust": "#!/bin/sh\n: >'" + trusted + "/updated'\n",
			})
			s := strings.ReplaceAll(script, "/tmp/cocoon-user-certs", certs)
			s = strings.ReplaceAll(s, "/etc/pki/ca-trust/source/anchors", trusted)
			require.Equal(t, tc.wantCode, runShell(t, s, []string{"PATH=" + bin}))
			entries, err := os.ReadDir(trusted)
			require.NoError(t, err)
			var got []string //nolint:prealloc // nil when nothing is trusted, as want is
			for _, e := range entries {
				got = append(got, e.Name())
			}
			require.Equal(t, tc.want, got)
		})
	}
}
