package dockerfile

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sukekyo26/cocoon/internal/aptbase"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/shellx"
	"github.com/sukekyo26/cocoon/internal/generate/tmplx"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

type aptTemplateData struct {
	MirrorRewritePre string
	ProxyConfPre     string
	CertInstallRoot  string
	CABootstrap      string
	MirrorRewrite    string
	ThirdParty       string
	BasePackages     string
	ShellPackages    string
	PluginPackages   string
	PluginPick       string
	ExtraPackages    string
	ExtraPick        string
	LocaleSedScript  string
}

var aptTmpl = tmplx.MustParse("dockerfile-apt", `{{ with .MirrorRewritePre -}}
{{ . }}

{{ end -}}
{{ with .ProxyConfPre -}}
{{ . }}

{{ end -}}
{{ with .CertInstallRoot -}}
{{ . }}

{{ end -}}
{{ with .CABootstrap -}}
{{ . }}

{{ end -}}
{{ with .MirrorRewrite -}}
{{ . }}

{{ end -}}
{{ with .ThirdParty -}}
{{ . }}

{{ end -}}
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,sharing=locked \
    rm -f /etc/apt/apt.conf.d/docker-clean && \
    apt-get update && \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
{{ .BasePackages }}
{{- with .ShellPackages }}
{{ . }}
{{- end }}
    && sed -i -E {{ .LocaleSedScript }} /etc/locale.gen \
    && locale-gen \
    && rm -rf /tmp/* /var/tmp/*

{{ with .ExtraPackages -}}
# Project-defined [apt].packages from cocoon.toml. A separate layer, before the
# plugin layer and independent of plugin selection, so editing this list or
# toggling plugins reuses the most build cache.
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,sharing=locked \
    apt-get update && \
{{- with $.ExtraPick }}
{{ . }}
{{- end }}
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
{{ . }}
    && rm -rf /tmp/* /var/tmp/*

{{ end -}}
{{ with .PluginPackages -}}
# Plugin apt dependencies. The last apt layer because plugin selection is the
# most volatile input. Packages already installed by the base or [apt] layer
# above are omitted here.
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,sharing=locked \
    apt-get update && \
{{- with $.PluginPick }}
{{ . }}
{{- end }}
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
{{ . }}
    && rm -rf /tmp/* /var/tmp/*

{{ end -}}`, nil)

// aptSetup returns the osSetup of the images that install packages with apt.
func aptSetup(
	ctx *generate.WorkspaceContext, plugins map[string]*plugin.Plugin, enabled []string, warnings *warn.Sink,
) (osSetup, error) {
	var none osSetup
	localeSed, err := ctx.LocaleSedScript()
	if err != nil {
		return none, fmt.Errorf("dockerfile: %w", err)
	}
	var certInstallRoot, certEnv string
	if ctx.CertificatesEnabled() {
		certInstallRoot, certEnv = aptCertInstallBlock, certEnvBlock("/etc/ssl/certs/ca-certificates.crt")
	}
	mirrorRewritePre, mirrorRewrite, proxyConfPre := splitAptSetupForBootstrap(ctx)
	layers := aptSections(ctx, plugins, enabled, warnings)
	packages, err := tmplx.Render(aptTmpl, aptTemplateData{
		MirrorRewritePre: mirrorRewritePre,
		ProxyConfPre:     proxyConfPre,
		CertInstallRoot:  certInstallRoot,
		CABootstrap:      buildAptCABootstrap(ctx),
		MirrorRewrite:    mirrorRewrite,
		ThirdParty:       buildAptThirdParty(ctx),
		BasePackages:     layers.base,
		ShellPackages:    layers.shell,
		PluginPackages:   layers.plugin,
		PluginPick:       layers.pluginPick,
		ExtraPackages:    layers.extra,
		ExtraPick:        layers.extraPick,
		LocaleSedScript:  localeSed,
	})
	if err != nil {
		return none, fmt.Errorf("dockerfile: %w", err)
	}
	return osSetup{
		packages:             strings.TrimRight(packages, "\n"),
		sudoGroup:            "sudo",
		shadowFix:            "",
		certEnv:              certEnv,
		loginPathComment:     aptLoginPathComment,
		loginEnvRedirect:     ">/etc/profile.d/cocoon-env.sh",
		linkedDirsBehind:     false,
		zprofile:             "/etc/zsh/zprofile",
		bashCompletionSource: aptBashCompletionSource,
		zshAutosuggestions:   true,
	}, nil
}

// warnDuplicateAptExtras flags packages listed in config-file [apt]
// that cocoon already installs as a MinimalBasePackage. A nil warnings
// sink silently drops the diagnostics, matching the rest of Generate.
// An "a | b" group is one key, so its candidates are never flagged.
func warnDuplicateAptExtras(extras []string, basePkgNames map[string]struct{}, warnings *warn.Sink) {
	for _, pkg := range extras {
		if _, dup := basePkgNames[pkg]; dup {
			warnings.Warn(warn.AptRedundant, pkg)
		}
	}
}

// aptInstallArgs renders one apt layer's install arguments as RUN continuation
// lines ("    pkg \\\n"). An entry with "|" alternatives becomes a
// "$cocoon_alt_N" argument, resolved by the returned pick lines that run
// between apt-get update and apt-get install. pick is "" when no entry has
// alternatives, so such layers render exactly as before.
func aptInstallArgs(packages []string) (pick, args string) {
	var p, b strings.Builder
	n := 0
	for _, entry := range packages {
		cands := config.SplitAptAlternatives(entry)
		if len(cands) == 1 {
			b.WriteString("    " + shellx.ShellQuote(cands[0]) + " \\\n")
			continue
		}
		n++
		if n == 1 {
			p.WriteString(aptPickFunc)
		}
		quoted := make([]string, len(cands))
		for i, c := range cands {
			quoted[i] = shellx.ShellQuote(c)
		}
		fmt.Fprintf(&p, "    cocoon_alt_%d=$(cocoon_apt_pick %s) && \\\n", n, strings.Join(quoted, " "))
		fmt.Fprintf(&b, "    \"$cocoon_alt_%d\" \\\n", n)
	}
	return p.String(), b.String()
}

// aptPickFunc prints the first installable candidate. `apt-get install -s`
// (not apt-cache show) so a virtual package with a single provider counts as
// installable. Each pick is a `var=$(...)` assignment, whose exit status is
// the substitution's, so an unresolvable group stops the && chain.
//
//nolint:lll // shell RUN lines cannot be wrapped without changing semantics.
const aptPickFunc = `    cocoon_apt_pick() { for p in "$@"; do if apt-get install -s -qq "$p" >/dev/null 2>&1; then echo "cocoon: apt alternative -> $p" >&2; echo "$p"; return 0; fi; done; echo "cocoon: none of the apt alternatives [$*] is installable on this image; fix the '|' candidates in [apt].packages" >&2; return 1; } && \
`

// splitAptSetupForBootstrap places [apt.mirror] / [apt.proxy] relative
// to the bootstrap apt activity (cert install RUN / CABootstrap):
// HTTP mirrors and proxy go pre-bootstrap (the bootstrap's apt-get
// update must reach the archive); HTTPS mirrors go post-bootstrap (TLS
// to them needs ca-certificates first).
func splitAptSetupForBootstrap(
	ctx *generate.WorkspaceContext,
) (mirrorPre, mirrorPost, proxyPre string) {
	proxyPre = buildAptProxyConf(ctx)
	mirror := buildAptMirrorRewrite(ctx)
	if mirror != "" {
		if strings.HasPrefix(ctx.AptMirrorURL(), "https://") {
			mirrorPost = mirror
		} else {
			mirrorPre = mirror
		}
	}
	return mirrorPre, mirrorPost, proxyPre
}

// buildAptCABootstrap returns a RUN block that installs ca-certificates
// from the default Ubuntu HTTP archive before any HTTPS mirror rewrite or
// third-party HTTPS source takes effect. ubuntu:24.04 ships without a CA
// bundle, so an apt-get update / curl against an HTTPS endpoint would fail
// TLS handshake. Returns "" unless [apt.mirror].url is https:// or any
// [[apt.sources]] entry uses an https:// URL or key_url, keeping the HTTP
// and no-mirror paths byte-identical to today's output.
func buildAptCABootstrap(ctx *generate.WorkspaceContext) string {
	if !strings.HasPrefix(ctx.AptMirrorURL(), "https://") && !hasHTTPSAptSource(ctx) {
		return ""
	}
	return "# Pre-install ca-certificates from the default HTTP archive so the\n" +
		"# subsequent HTTPS [apt.mirror] can complete its TLS handshake.\n" +
		"RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \\\n" +
		"    --mount=type=cache,target=/var/lib/apt,sharing=locked \\\n" +
		"    apt-get update && \\\n" +
		"    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends ca-certificates"
}

// hasHTTPSAptSource reports whether any [[apt.sources]] entry has an
// https:// URL or key_url, in which case the build needs ca-certificates
// installed before apt-get update or the keyring curl can run.
func hasHTTPSAptSource(ctx *generate.WorkspaceContext) bool {
	for _, src := range ctx.AptSources() {
		if strings.HasPrefix(src.URL, "https://") || strings.HasPrefix(src.KeyURL, "https://") {
			return true
		}
	}
	return false
}

// buildAptMirrorRewrite returns a RUN block that rewrites the default
// upstream archive URLs to the configured mirror URL, touching both the
// legacy sources.list path and the deb822 files under sources.list.d. The
// patterns are the image's AptArchives. Returns "" when no mirror is
// configured. The URL passes containsUnsafeForSed validation (no whitespace, control
// chars, `'`, `|`, `&`, or `\` — see internal/config/validate.go), so
// single-quoting the sed expressions is safe without further escaping.
func buildAptMirrorRewrite(ctx *generate.WorkspaceContext) string {
	url := ctx.AptMirrorURL()
	if url == "" {
		return ""
	}
	image, _ := config.FindImage(ctx.WS.Container.Image)
	if len(image.AptArchives) == 0 {
		return ""
	}
	var sedLines strings.Builder
	for _, archive := range image.AptArchives {
		if strings.HasSuffix(archive, "/") {
			sedLines.WriteString("    -e 's|" + archive + "|" + url + "|g' \\\n")
			continue
		}
		// Match only a whole path segment: .../debian is also the start of
		// .../debian-security, which has to stay as it is.
		sedLines.WriteString("    -e 's|" + archive + "\\([/[:space:]]\\)|" + url + "\\1|g' \\\n")
		sedLines.WriteString("    -e 's|" + archive + "$|" + url + "|' \\\n")
	}
	return "# Rewrite upstream apt archive URLs to the configured [apt.mirror].url\n" +
		"RUN sed -i \\\n" +
		sedLines.String() +
		"    /etc/apt/sources.list /etc/apt/sources.list.d/*.list /etc/apt/sources.list.d/*.sources 2>/dev/null || true"
}

// buildAptProxyConf writes /etc/apt/apt.conf.d/95proxy. Returns "" when
// [apt.proxy] is unset or both fields are nil.
func buildAptProxyConf(ctx *generate.WorkspaceContext) string {
	p := ctx.AptProxy()
	if p == nil || (p.HTTP == nil && p.HTTPS == nil) {
		return ""
	}
	var lines []string
	if p.HTTP != nil {
		lines = append(lines, fmt.Sprintf("Acquire::http::Proxy %q;", *p.HTTP))
	}
	if p.HTTPS != nil {
		lines = append(lines, fmt.Sprintf("Acquire::https::Proxy %q;", *p.HTTPS))
	}
	var cmd strings.Builder
	cmd.WriteString("RUN { ")
	for i, l := range lines {
		if i > 0 {
			cmd.WriteString(" ")
		}
		cmd.WriteString("echo " + shellx.ShellQuote(l) + ";")
	}
	cmd.WriteString(" } > /etc/apt/apt.conf.d/95proxy")
	return "# Configure apt HTTP(S) proxy from [apt.proxy]\n" + cmd.String()
}

// buildAptThirdParty installs ca-certificates / curl / gpg, then writes one
// keyring + sources.list.d entry per [[apt.sources]] block so subsequent
// apt-get update sees the third-party repository. The key goes through a file:
// the RUN's sh has no pipefail, so `curl | gpg` would pass a key cut short.
func buildAptThirdParty(ctx *generate.WorkspaceContext) string {
	sources := ctx.AptSources()
	if len(sources) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("# Add third-party apt repositories from [[apt.sources]]\n")
	b.WriteString("RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \\\n")
	b.WriteString("    --mount=type=cache,target=/var/lib/apt,sharing=locked \\\n")
	b.WriteString("    apt-get update && \\\n")
	b.WriteString("    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \\\n")
	b.WriteString("        ca-certificates curl gnupg && \\\n")
	b.WriteString("    install -d -m 0755 /etc/apt/keyrings")
	for _, src := range sources {
		archAttr := ""
		if src.Arch != nil {
			archAttr = "arch=" + *src.Arch + " "
		}
		debLine := fmt.Sprintf("deb [%ssigned-by=/etc/apt/keyrings/%s.gpg] %s %s %s",
			archAttr, src.Name, src.URL, src.Suite, strings.Join(src.Components, " "))
		fmt.Fprintf(&b, " && \\\n    curl -fsSL %s %s -o /tmp/cocoon-apt-key",
			curlLimitFlags(), shellx.ShellQuote(src.KeyURL))
		fmt.Fprintf(&b, " && \\\n    gpg --dearmor -o /etc/apt/keyrings/%s.gpg /tmp/cocoon-apt-key && rm /tmp/cocoon-apt-key",
			src.Name)
		fmt.Fprintf(&b, " && \\\n    echo %s > /etc/apt/sources.list.d/%s.list",
			shellx.ShellQuote(debLine), src.Name)
	}
	return b.String()
}

// baseAptPackagesBlock formats aptbase.MinimalBasePackages as indented Dockerfile continuation lines.
func baseAptPackagesBlock() string {
	pkgs := aptbase.MinimalBasePackages
	if len(pkgs) == 0 {
		return ""
	}
	lines := make([]string, 0, len(pkgs))
	for _, p := range pkgs {
		lines = append(lines, "    "+p+" \\")
	}
	return strings.Join(lines, "\n") + "\n"
}

func parseBasePackages(aptBase string) map[string]struct{} {
	out := map[string]struct{}{}
	for line := range strings.SplitSeq(aptBase, "\n") {
		s := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(line), `\`))
		if s != "" {
			out[s] = struct{}{}
		}
	}
	return out
}

func pluginAptPackages(p *plugin.Plugin) []string {
	if p == nil || p.Apt == nil {
		return nil
	}
	return p.Apt.Packages
}

// aptSections assembles the apt install blocks as TrimRight'd Dockerfile
// continuation strings, emitted as three cache layers in least→most volatile
// order: base+login-shell, then [apt].packages, then plugin dependencies. The
// [apt] layer dedups only against base+shell, so it stays cached when plugins
// change (independent of plugin selection). The plugin layer additionally drops
// anything the [apt] layer already installs, so a package both the user and a
// plugin need is installed once — in the [apt] layer, which runs first — and
// omitted from the plugin layer. This costs no cache: the plugin layer is
// downstream of the [apt] layer and so rebuilds on an [apt] edit regardless,
// and while the [apt] layer is unchanged the dropped set is unchanged too.
// The plugin layer is listed by name, so toggling or reordering plugins moves no
// other line; [apt].packages keeps the written order.
// Within-section dedup still prevents `apt-get install jq jq`. basePkgNames
// stays base-only because the redundancy warning only flags [apt] entries that
// duplicate a base package.
func aptSections(
	ctx *generate.WorkspaceContext, plugins map[string]*plugin.Plugin, enabled []string, warnings *warn.Sink,
) aptLayers {
	aptBase := baseAptPackagesBlock()
	basePkgNames := parseBasePackages(aptBase)

	baseShellSeen := maps.Clone(basePkgNames)
	shellPkgs, _ := ctx.LoginShellPackages()        // the apt images have them all
	shellList := dropSeen(shellPkgs, baseShellSeen) // baseShellSeen now = base ∪ shell

	extras := normalizeAptEntries(ctx.AptExtraPackages())
	warnDuplicateAptExtras(extras, basePkgNames, warnings)
	extraList := dropSeen(extras, maps.Clone(baseShellSeen))

	pluginSeen := maps.Clone(baseShellSeen)
	for _, p := range extraList {
		pluginSeen[p] = struct{}{}
	}
	pluginList := dropSeen(normalizeAptEntries(pluginAptPackagesList(plugins, enabled)), pluginSeen)
	slices.Sort(pluginList)

	// Login-shell packages are fixed single names, so their pick is always "".
	_, shellArgs := aptInstallArgs(shellList)
	extraPick, extraArgs := aptInstallArgs(extraList)
	pluginPick, pluginArgs := aptInstallArgs(pluginList)
	trim := func(s string) string { return strings.TrimRight(s, "\n") }
	return aptLayers{
		base:       trim(aptBase),
		shell:      trim(shellArgs),
		extra:      trim(extraArgs),
		extraPick:  trim(extraPick),
		plugin:     trim(pluginArgs),
		pluginPick: trim(pluginPick),
	}
}

// aptLayers holds the rendered apt install blocks; *Pick are the "|"
// alternative resolver lines of the matching layer ("" when it has none).
type aptLayers struct {
	base, shell, extra, extraPick, plugin, pluginPick string
}

// normalizeAptEntries rewrites each entry to its canonical "a | b" spelling so
// dedup treats differently spaced copies of one alternative group as equal.
func normalizeAptEntries(pkgs []string) []string {
	out := make([]string, len(pkgs))
	for i, p := range pkgs {
		out[i] = strings.Join(config.SplitAptAlternatives(p), " | ")
	}
	return out
}

// pluginAptPackagesList flattens the apt dependencies of the enabled plugins in
// enable order. Deduplication (plugin↔plugin and against the base/shell
// sections) and sorting are left to aptSections.
func pluginAptPackagesList(plugins map[string]*plugin.Plugin, enabled []string) []string {
	var packages []string
	for _, id := range enabled {
		p, ok := plugins[id]
		if !ok {
			continue
		}
		packages = append(packages, pluginAptPackages(p)...)
	}
	return packages
}

var aptCertInstallBlock = `# Install custom CA certificates from ~/.cocoon/certs/ (no-op when the
# host directory is empty). Runs before the main apt install so HTTPS
# mirrors signed by a corporate CA can complete TLS handshake. *.cer files
# are copied in renamed to *.crt because update-ca-certificates only ingests
# the *.crt extension.
RUN --mount=type=bind,from=` + generate.CertsBuildContextName + `,target=/tmp/cocoon-user-certs \
    --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,sharing=locked \
    if [ -n "$(find /tmp/cocoon-user-certs -maxdepth 1 \( -name '*.crt' -o -name '*.cer' \) -print -quit)" ]; then \
        apt-get update && \
        DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends ca-certificates && \
        mkdir -p /usr/local/share/ca-certificates/cocoon-user && \
        find /tmp/cocoon-user-certs -maxdepth 1 -name '*.crt' \
            -exec cp {} /usr/local/share/ca-certificates/cocoon-user/ \; && \
        find /tmp/cocoon-user-certs -maxdepth 1 -name '*.cer' \
            -exec sh -c 'cp "$1" "/usr/local/share/ca-certificates/cocoon-user/$(basename "$1" .cer).crt"' _ {} \; && \
        update-ca-certificates; \
    fi`

// aptCacheMounts keep apt's lists and packages out of the image.
const aptCacheMounts = `--mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,sharing=locked`

// aptBashCompletionSource is the part of the bashCompletionLoaded pattern that
// names the files.
const aptBashCompletionSource = "/usr/share/bash-completion/bash_completion|/etc/bash_completion"

const aptLoginPathComment = `# Debian's /etc/profile resets PATH in login shells (bash -l, sh -l), and
# su - starts zsh with the PATH of /etc/login.defs, dropping the ENV
# PATH above. Put back the image's dirs that are missing; root is left alone
# so it never runs from a dir the user can write. su - and sudo -i also drop
# the rest of the container's environment: cocoon-env.sh sets what the
# entrypoint saved at start, again not for root. zsh does not read
# /etc/profile, so its zprofile sources the same files.`
