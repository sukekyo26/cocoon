package config_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
)

func dnfWorkspace(tag string) string {
	return "[container]\nservice_name = \"dev\"\nusername = \"developer\"\nimage = \"amazonlinux\"\n" +
		"image_version = " + tomlQuote(tag) + "\n\n[plugins]\nenable = []\n"
}

// requireCodes checks that err holds exactly the errors want, each written
// "<location> <code>", or is nil when want is empty.
func requireCodes(t *testing.T, err error, want ...string) {
	t.Helper()
	if len(want) == 0 {
		require.NoError(t, err)
		return
	}
	var verr *config.ValidationError
	require.ErrorAs(t, err, &verr)
	got := make([]string, len(verr.Errors))
	for i, e := range verr.Errors {
		got[i] = strings.Join(e.Loc, ".") + " " + e.Code
	}
	require.Equal(t, want, got)
}

func TestValidate_ImageRelease(t *testing.T) {
	t.Parallel()
	for tag, ok := range map[string]bool{
		"2023": true, "2023.12.20261219.0": true,
		"2": false, "latest": false, "2018.03": false, "20230": false, "2023-minimal": false, "2023.12.20261219.0-minimal": false, "al2023": false,
	} {
		t.Run(tag, func(t *testing.T) {
			t.Parallel()
			err := loadWS(t, dnfWorkspace(tag))
			if ok {
				requireCodes(t, err)
			} else {
				requireCodes(t, err, "container.image_version err_field_image_version_release")
			}
		})
	}
}

// TestValidate_PackageSectionOfOtherFamily pins that the section of the other
// package manager is one error, whatever it holds.
func TestValidate_PackageSectionOfOtherFamily(t *testing.T) {
	t.Parallel()
	requireCodes(t, loadWS(t, dnfWorkspace("2023")+"[apt]\npackages = [\"BAD NAME\"]\n"), "apt err_field_apt_wrong_image")
	requireCodes(t, loadWS(t, dnfWorkspace("2023")+"[apt.proxy]\nhttp = \"http://p:1\"\n"), "apt err_field_apt_wrong_image")
	requireCodes(t, loadWS(t, minimalWorkspace()+"[dnf]\npackages = [\"@x\"]\n"), "dnf err_field_dnf_wrong_image")
	requireCodes(t, loadWS(t, minimalWorkspace()+"[[dnf.repos]]\nname = \"x\"\n"), "dnf err_field_dnf_wrong_image")
}

// TestValidate_DnfPackages pins the [dnf] package gate: one plain dnf install
// argument passes; an option, a group, a file or URL (which skip the signature
// check) and shell syntax do not.
func TestValidate_DnfPackages(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, entry string
		ok          bool
	}{
		{"single", "jq", true},
		{"plus", "gcc-c++", true},
		{"uppercase", "ImageMagick", true},
		{"version", "git-2.50.1", true},
		{"version-release-arch", "git-2.50.1-1.amzn2023.0.1.x86_64", true},
		{"epoch-tilde-caret", "vim-enhanced-2:9.2~rc1^git", true},
		{"empty", "", false},
		{"option", "--nogpgcheck", false},
		{"group", "@development-tools", false},
		{"file", "/tmp/x.rpm", false},
		{"relative-file", "./x.rpm", false},
		{"url", "https://example.com/x.rpm", false},
		{"glob", "python3*", false},
		{"alternatives", "a | b", false},
		{"semicolon", "jq; touch /x", false},
		{"dollar", "jq$(id)", false},
		{"newline", "jq\nRUN echo pwn", false},
	}
	for _, key := range []string{"packages", "repo_packages"} {
		for _, tc := range cases {
			t.Run(key+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				err := loadWS(t, dnfWorkspace("2023")+fmt.Sprintf("[dnf]\n%s = [\"git\", %s]\n", key, tomlQuote(tc.entry)))
				if tc.ok {
					requireCodes(t, err)
				} else {
					requireCodes(t, err, "dnf."+key+".1 err_field_dnf_package_pattern")
				}
			})
		}
	}
}

// TestValidate_DnfProxyAndRepos pins the values that go into dnf's
// configuration files: a line break would let one add gpgcheck=0.
func TestValidate_DnfProxyAndRepos(t *testing.T) {
	t.Parallel()
	const okURL, okKey = `url = "https://example.com/$releasever/$basearch"`, `key_url = "https://example.com/key"`
	repo := func(lines ...string) string { return "[[dnf.repos]]\n" + strings.Join(lines, "\n") + "\n" }
	cases := []struct {
		name, body string
		want       []string
	}{
		{"proxy", "[dnf]\nproxy = \"http://proxy.corp:8080\"\n", nil},
		{"proxy-scheme", "[dnf]\nproxy = \"socks5://x\"\n", []string{"dnf.proxy err_field_dnf_proxy_scheme"}},
		{"proxy-newline", "[dnf]\nproxy = \"http://x\\ngpgcheck=0\"\n", []string{"dnf.proxy err_field_dnf_url_space"}},
		{"repo", repo(`name = "docker"`, okURL, okKey), nil},
		{"repo-no-key", repo(`name = "docker"`, okURL), []string{"dnf.repos.0.key_url err_field_dnf_key_url"}},
		{"repo-key-file", repo(`name = "docker"`, okURL, `key_url = "file:///x"`), []string{"dnf.repos.0.key_url err_field_dnf_key_url"}},
		{
			"repo-key-newline", repo(`name = "docker"`, okURL, `key_url = "https://x\ngpgcheck=0"`),
			[]string{"dnf.repos.0.key_url err_field_dnf_url_space"},
		},
		{
			"repo-url-newline", repo(`name = "docker"`, `url = "https://x\ngpgcheck=0"`, okKey),
			[]string{"dnf.repos.0.url err_field_dnf_url_space"},
		},
		{"repo-url-scheme", repo(`name = "docker"`, `url = "ftp://x"`, okKey), []string{"dnf.repos.0.url err_field_url_http_scheme"}},
		{"repo-name", repo(`name = "Do cker"`, okURL, okKey), []string{"dnf.repos.0.name err_field_apt_name_pattern"}},
		{
			"repo-twice", repo(`name = "docker"`, okURL, okKey) + repo(`name = "docker"`, okURL, okKey),
			[]string{"dnf.repos.1.name err_field_apt_source_name_duplicates"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			requireCodes(t, loadWS(t, dnfWorkspace("2023")+tc.body), tc.want...)
		})
	}
	// There is no way to write a repository without the signature check.
	for _, line := range []string{"gpgcheck = false", "gpgcheck = 0"} {
		require.Error(t, loadWS(t, dnfWorkspace("2023")+repo(`name = "docker"`, okURL, okKey, line)))
	}
}
