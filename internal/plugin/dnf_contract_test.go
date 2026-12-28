package plugin_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/generate/stubtest"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// dnfFlags are the options of every dnf install in a catalog script: those the
// generator gives its own (dnfInstall in internal/generate/dockerfile/dnf.go).
const dnfFlags = "dnf install -y --setopt=install_weak_deps=False --allowerasing "

// TestCatalogInstallsWithDnf pins that no catalog plugin forgets the images that
// install packages with dnf: one with apt packages says what it needs there, one
// with an apt method has a dnf one, and a script that calls apt-get for any image
// has a branch that calls dnf.
func TestCatalogInstallsWithDnf(t *testing.T) {
	t.Parallel()
	manifests, err := filepath.Glob(filepath.Join(repoRoot(t), "internal", "plugin", "catalog", "*", "plugin.toml"))
	require.NoError(t, err)
	require.NotEmpty(t, manifests)
	for _, m := range manifests {
		dir := filepath.Dir(m)
		id := filepath.Base(dir)
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			p, err := plugin.Load(m)
			require.NoError(t, err)
			if p.Apt != nil && len(p.Apt.Packages) > 0 {
				require.NotNil(t, p.Dnf, "plugin.toml has [apt].packages but no [dnf]: write [dnf].packages, or [dnf] alone when dnf needs none")
			}
			if _, ok := p.Install.Methods["apt"]; ok {
				require.Contains(t, p.Install.Methods, "dnf", "plugin.toml has [install.methods.apt] but no [install.methods.dnf]")
			}
			scripts, err := filepath.Glob(filepath.Join(dir, "*.sh"))
			require.NoError(t, err)
			require.NotEmpty(t, scripts)
			for _, s := range scripts {
				body, err := os.ReadFile(s)
				require.NoError(t, err)
				name, script := filepath.Base(s), string(body)
				if name != "install.apt.sh" && strings.Contains(script, "apt-get ") {
					require.Containsf(t, script, dnfFlags, "%s calls apt-get but has no branch for dnf", name)
				}
				require.Equalf(t, strings.Count(script, "dnf install -"), strings.Count(script, dnfFlags),
					"%s: every dnf install takes %q", name, dnfFlags)
			}
		})
	}
}

var (
	shellComment = regexp.MustCompile(`(?m)^\s*#.*$`)
	repoSection  = regexp.MustCompile(`(?m)^\[[A-Za-z0-9._-]+\]$`)
)

// TestDnfRepoFiles pins that every repository a catalog script adds checks
// signatures, stops when it cannot be reached, and ranks with the image's own,
// as [[dnf.repos]] does, and that no catalog script turns the signature check off.
// A script that names yum.repos.d has to spell the repository out there.
// LIMIT: it does not see a repository or an rpm that another command adds, such
// as dnf install <URL>.
func TestDnfRepoFiles(t *testing.T) {
	t.Parallel()
	scripts, err := filepath.Glob(filepath.Join(repoRoot(t), "internal", "plugin", "catalog", "*", "*.sh"))
	require.NoError(t, err)
	repos := 0
	for _, s := range scripts {
		body, err := os.ReadFile(s)
		require.NoError(t, err)
		code := shellComment.ReplaceAllString(string(body), "")
		require.NotContainsf(t, code, "config-manager", "%s: write the repository to /etc/yum.repos.d/ instead", s)
		for _, off := range []string{"--nogpgcheck", "gpgcheck=0"} {
			require.NotContainsf(t, code, off, "%s: dnf must check signatures", s)
		}
		if !strings.Contains(code, "yum.repos.d") {
			continue
		}
		sections := len(repoSection.FindAllString(code, -1))
		require.Positivef(t, sections, "%s: write the repository's settings in the script", s)
		for _, line := range []string{"gpgcheck=1", "gpgkey=https://", "baseurl=https://", "skip_if_unavailable=0", "priority=10"} {
			require.Equalf(t, sections, strings.Count(code, "\n"+line), "%s: every repository needs %s", s, line)
		}
		repos += sections
	}
	require.Positive(t, repos)
}

// pgpBlock is what install.apt.sh and install.dnf.sh of session-manager-plugin
// must share: the bundled key and the check of its fingerprint.
var pgpBlock = regexp.MustCompile(`(?s)gpg --batch --quiet --import.*?\nfi\n`)

// TestSessionManagerPluginKeyIsOne pins that both scripts trust the same key.
func TestSessionManagerPluginKeyIsOne(t *testing.T) {
	t.Parallel()
	methods := []string{"apt", "dnf"}
	blocks := make([]string, 0, len(methods))
	for _, method := range methods {
		body, err := os.ReadFile(filepath.Join(repoRoot(t), "internal", "plugin", "catalog", "session-manager-plugin", "install."+method+".sh"))
		require.NoError(t, err)
		block := pgpBlock.FindString(string(body))
		require.NotEmpty(t, block)
		blocks = append(blocks, block)
	}
	require.Equal(t, blocks[0], blocks[1])
}

// TestSessionManagerPluginRpmSignature pins that an rpm whose signature gpg does
// not accept is never installed: rpm takes an unsigned one without a word.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestSessionManagerPluginRpmSignature(t *testing.T) {
	const fingerprint = "fpr:::::::::7959637124CE093AD501D47A2C4D4AFF6F6757EE:"
	for _, tc := range []struct {
		name, listing string
		verify        int
		installed     bool
	}{
		{"good", fingerprint, 0, true},
		{"bad-signature", fingerprint, 1, false},
		{"another-key", "fpr:::::::::0000000000000000000000000000000000000000:", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin, log := t.TempDir(), filepath.Join(t.TempDir(), "rpm.log")
			stubtest.Write(t, bin, map[string]string{
				"uname": fakeUname("amd64"),
				"curl":  "#!/bin/sh\nfor out; do :; done\n: >\"$out\"\n",
				"gpg": fmt.Sprintf("#!/bin/sh\ncase \"$*\" in\n*--verify*) exit %d ;;\n*--fingerprint*) echo '%s' ;;\n*) cat >/dev/null ;;\nesac\n",
					tc.verify, tc.listing),
				"rpm": "#!/bin/sh\necho \"$*\" >>'" + log + "'\n",
			})
			script := filepath.Join(repoRoot(t), "internal", "plugin", "catalog", "session-manager-plugin", "install.dnf.sh")
			cmd := exec.CommandContext(t.Context(), "bash", script)
			cmd.Env = []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "TMPDIR=" + t.TempDir(), "PIN=1.2.814.0"}
			out, err := cmd.CombinedOutput()
			_, statErr := os.Stat(log)
			require.Equal(t, tc.installed, statErr == nil, "rpm ran: %v\n%s", statErr, out)
			require.Equal(t, tc.installed, err == nil, "%v\n%s", err, out)
		})
	}
}
