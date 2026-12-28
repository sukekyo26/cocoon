package dockerfile

import (
	"fmt"
	"slices"
	"strings"

	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/shellx"
	"github.com/sukekyo26/cocoon/internal/generate/tmplx"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// dnfBasePackages are what every dnf image gets: what the generated Dockerfile,
// the entrypoint, the plugins' install scripts and a login shell call, as the
// image itself has none of find, tar, gzip, useradd, sudo or clear.
var dnfBasePackages = []string{
	"ca-certificates",
	"curl",
	"diffutils",
	"findutils",
	"gzip",
	"hostname",
	"ncurses",
	"shadow-utils",
	"sudo",
	"tar",
	"tzdata",
	"util-linux",
	"which",
}

// dnfCacheMounts keeps dnf's metadata and packages out of the image.
// .trivyignore.yaml leaves out Trivy's "no dnf clean all" check on the ground
// that every RUN that calls dnf has it.
const dnfCacheMounts = "--mount=type=cache,target=/var/cache/dnf,sharing=locked"

// dnfInstall starts every dnf install. --allowerasing lets curl replace the
// image's curl-minimal, and gnupg2 its gnupg2-minimal.
const dnfInstall = "dnf install -y --setopt=install_weak_deps=False --allowerasing"

// dnfShadowFix lets root read /etc/shadow, mode 0000 in the image, without a
// capability. On a host whose AppArmor has a profile for unix_chkpwd, a build in
// an unconfined builder runs the image's one without that capability, and every
// sudo and su in a plugin's install script would fail.
const dnfShadowFix = "chmod u+r /etc/shadow"

type dnfTemplateData struct {
	Install        string
	CacheMounts    string
	Proxy          string
	CertInstall    string
	BasePackages   string
	Repos          []dnfRepoFile
	RepoPackages   string
	ExtraPackages  string
	PluginPackages string
}

// dnfRepoFile is one [[dnf.repos]] entry: the shell-quoted lines of the file
// that goes to Path.
type dnfRepoFile struct {
	Path  string
	Lines string
}

var dnfTmpl = tmplx.MustParse("dockerfile-dnf", `{{ define "install" }}RUN {{ .CacheMounts }} \
    {{ .Install }} \{{ end -}}
{{ with .Proxy -}}
# Configure the dnf proxy from [dnf].proxy
RUN printf '%s\n' {{ . }} >>/etc/dnf/dnf.conf

{{ end -}}
{{ with .CertInstall -}}
{{ . }}

{{ end -}}
{{ template "install" . }}
{{ .BasePackages }}
    && rm -rf /tmp/* /var/tmp/*

{{ with .Repos -}}
# Add third-party dnf repositories from [[dnf.repos]]. Their packages are
# installed only when signed with the key, and the build stops when one cannot
# be reached.
{{ range . -}}
RUN printf '%s\n' {{ .Lines }} \
    >{{ .Path }}
{{ end }}
{{ end -}}
{{ with .RepoPackages -}}
# [dnf].repo_packages: packages that add a repository.
{{ template "install" $ }}
{{ . }}
    && rm -rf /tmp/* /var/tmp/*

{{ end -}}
{{ with .ExtraPackages -}}
# Project-defined [dnf].packages from cocoon.toml. A separate layer, before the
# plugin layer and independent of plugin selection, so editing this list or
# toggling plugins reuses the most build cache.
{{ template "install" $ }}
{{ . }}
    && rm -rf /tmp/* /var/tmp/*

{{ end -}}
{{ with .PluginPackages -}}
# Plugin dnf dependencies. The last dnf layer because plugin selection is the
# most volatile input. Packages already installed by the layers above are
# omitted here.
{{ template "install" $ }}
{{ . }}
    && rm -rf /tmp/* /var/tmp/*

{{ end -}}`, nil)

// dnfSetup returns the osSetup of the images that install packages with dnf.
func dnfSetup(
	ctx *generate.WorkspaceContext, plugins map[string]*plugin.Plugin, enabled []string, warnings *warn.Sink,
) (osSetup, error) {
	var none osSetup
	languages, err := ctx.LocaleLanguages()
	if err != nil {
		return none, fmt.Errorf("dockerfile: %w", err)
	}
	var certInstall, certEnv string
	if ctx.CertificatesEnabled() {
		certInstall, certEnv = dnfCertInstallBlock, certEnvBlock("/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem")
	}
	spec := ctx.Dnf()
	shell, missing := ctx.LoginShellPackages()
	missing = slices.DeleteFunc(missing, func(pkg string) bool { return slices.Contains(spec.Packages, pkg) })
	for _, pkg := range missing {
		warnings.Warn(warn.ShellPackageMissing, ctx.Image().Name, pkg)
	}

	base := slices.Clone(dnfBasePackages)
	for _, l := range languages {
		base = append(base, "glibc-langpack-"+l)
	}
	seen := map[string]struct{}{}
	data := dnfTemplateData{
		Install:        dnfInstall,
		CacheMounts:    dnfCacheMounts,
		Proxy:          "",
		CertInstall:    certInstall,
		BasePackages:   dnfInstallArgs(append(dropSeen(base, seen), dropSeen(shell, seen)...)),
		Repos:          dnfRepoFiles(ctx),
		RepoPackages:   dnfInstallArgs(dropSeen(spec.RepoPackages, seen)),
		ExtraPackages:  dnfInstallArgs(dropSeen(spec.Packages, seen)),
		PluginPackages: "",
	}
	if spec.Proxy != nil {
		data.Proxy = shellx.ShellQuote("proxy=" + *spec.Proxy)
	}
	var pluginPkgs []string
	for _, id := range enabled {
		if q, ok := plugins[id]; ok && q.Dnf != nil {
			pluginPkgs = append(pluginPkgs, q.Dnf.Packages...)
		}
	}
	pluginPkgs = dropSeen(pluginPkgs, seen)
	slices.Sort(pluginPkgs)
	data.PluginPackages = dnfInstallArgs(pluginPkgs)

	packages, err := tmplx.Render(dnfTmpl, data)
	if err != nil {
		return none, fmt.Errorf("dockerfile: %w", err)
	}
	return osSetup{
		packages:             strings.TrimRight(packages, "\n"),
		sudoGroup:            "wheel",
		shadowFix:            dnfShadowFix,
		certEnv:              certEnv,
		loginPathComment:     dnfLoginPathComment,
		loginEnvRedirect:     ">>/etc/profile.d/sh.local",
		linkedDirsBehind:     true,
		zprofile:             "",
		bashCompletionSource: aptBashCompletionSource + "|/etc/bashrc",
		zshAutosuggestions:   !slices.Contains(missing, "zsh-autosuggestions"),
	}, nil
}

// dnfInstallArgs renders packages as the RUN's continuation lines, "" for none.
func dnfInstallArgs(packages []string) string {
	lines := make([]string, len(packages))
	for i, pkg := range packages {
		lines[i] = "    " + shellx.ShellQuote(pkg) + " \\"
	}
	return strings.Join(lines, "\n")
}

// dnfRepoFiles renders [[dnf.repos]]. The id and the file name get a prefix, so
// an entry cannot replace a repository of the image, or be dnf's [main].
// LIMIT: priority=10 is that of Amazon Linux's own repositories, so the newer
// version wins as with apt; the default, 99, would never be picked for a package
// both have. Move it to the image table when an image with another one is added.
func dnfRepoFiles(ctx *generate.WorkspaceContext) []dnfRepoFile {
	repos := ctx.Dnf().Repos
	out := make([]dnfRepoFile, len(repos))
	for i, r := range repos {
		id := "cocoon-" + r.Name
		lines := []string{
			"[" + id + "]", "name=" + r.Name, "baseurl=" + r.URL, "enabled=1",
			"gpgcheck=1", "gpgkey=" + r.KeyURL, "skip_if_unavailable=0", "priority=10",
		}
		for j, l := range lines {
			lines[j] = shellx.ShellQuote(l)
		}
		out[i] = dnfRepoFile{Path: "/etc/yum.repos.d/" + id + ".repo", Lines: strings.Join(lines, " ")}
	}
	return out
}

// dnfCertInstallBlock uses the shell alone: it runs before the first dnf
// install, and the image has no find.
var dnfCertInstallBlock = `# Install custom CA certificates from ~/.cocoon/certs/ (no-op when the
# host directory is empty). Runs before the first dnf install so a proxy or
# repository signed by a corporate CA can complete the TLS handshake.
RUN --mount=type=bind,from=` + generate.CertsBuildContextName + `,target=/tmp/cocoon-user-certs \
    found=""; \
    for f in /tmp/cocoon-user-certs/*.crt /tmp/cocoon-user-certs/*.cer; do \
        [ -f "$f" ] || continue; \
        cp "$f" /etc/pki/ca-trust/source/anchors/ || exit 1; \
        found=1; \
    done; \
    if [ -n "$found" ]; then update-ca-trust; fi`

const dnfLoginPathComment = `# su - and sudo -i start the login shell with a PATH of their own, dropping the
# ENV PATH above. Put back the image's dirs that are missing, one that links to a
# dir already there (/bin) at the end, or it would hide /usr/local/bin; root is
# left alone so it never runs from a dir the user can write. They also drop
# the rest of the container's environment: sh.local sets what the entrypoint
# saved at start, again not for root. /etc/profile reads it last, after lang.sh,
# which can unset LC_ALL; /etc/bashrc does not read it, so a bash started inside
# a shell keeps the values changed there. zsh reads these files too, as the
# image's /etc/zprofile sources /etc/profile.`
