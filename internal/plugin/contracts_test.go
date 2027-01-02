package plugin_test

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	plugincli "github.com/sukekyo26/cocoon/internal/cli/plugin"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// installScriptCorpus concatenates the plugin's install.<method>.sh files
// together with plugin.toml, returning the joined blob the mustContain /
// mustNotContain assertions search.
//
// `install_user.sh` is intentionally NOT folded in here — it is the only
// auxiliary script TestPluginContracts handles separately (appended at the
// call site), so keeping responsibility split means each script is read at
// most once. The broader `install*.sh` glob would otherwise also pick up
// `install_user.sh` and double-count it.
//
// A catalog plugin's scripts are its methods' install.<method>.sh, which the
// glob `install.*.sh` matches directly.
func installScriptCorpus(t *testing.T, dir, id string) string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "install.*.sh"))
	if err != nil {
		t.Fatalf("glob method scripts: %v", err)
	}
	if len(matches) == 0 {
		t.Fatalf("plugin %q ships no install.<method>.sh script", id)
	}
	sort.Strings(matches)
	var b strings.Builder
	for _, m := range matches {
		body, rerr := os.ReadFile(m)
		if rerr != nil {
			t.Fatalf("read %s: %v", m, rerr)
		}
		b.Write(body)
		b.WriteString("\n")
	}
	if extra, rerr := os.ReadFile(filepath.Join(dir, "plugin.toml")); rerr == nil {
		b.Write(extra)
	}
	return b.String()
}

// rcAppendRe finds a direct append to the rc file, which cocoon_rc_add
// replaces in the catalog.
var rcAppendRe = regexp.MustCompile(`>>\s*"?\$\{?RC_FILE`)

// TestPluginContracts replaces the per-plugin Bash tests previously living
// under tests/unit/plugins/. For every plugin in plugins/<id>/ it asserts:
//
//   - metadata fields (Name, Default, Install.RequiresRoot, Version.VersionCapable)
//   - first auto-derived volume name (when the plugin declares volumes)
//   - the plugin's install.<method>.sh content contains required substrings
//     (security knobs like tlsv1.2 / retry / sha256sum / etc.)
//   - the plugin's install.<method>.sh content does NOT contain forbidden substrings
//     (legacy {{...}} placeholders, brittle deps like jq / api.github.com)
//
// Adding a new plugin only requires adding a row here.
func TestPluginContracts(t *testing.T) {
	t.Parallel()

	repoRoot := repoRoot(t)
	pluginsDir := filepath.Join(repoRoot, "internal", "plugin", "catalog")

	type spec struct {
		id             string
		name           string
		requiresRoot   bool
		versionCapable bool
		verify         string // [version].verify; empty = checksum default
		// upstreamChecksum mirrors [version].upstream_checksum; checked against
		// the install scripts below.
		upstreamChecksum bool
		// sharedChecksum mirrors [version].shared_checksum.
		sharedChecksum bool
		firstVolume    string // empty = no volume to assert
		mustContain    []string
		mustNotContain []string
	}

	noPlaceholders := []string{
		"{{VERSION}}", "{{FETCH}}", "{{CHECKSUM_AMD64}}", "{{CHECKSUM_ARM64}}",
	}
	noAPINoJq := []string{"api.github.com", "| jq "}

	specs := []spec{
		{
			id: "android-studio", name: "Android Studio",
			requiresRoot: true, versionCapable: true, firstVolume: "config",
			mustContain: []string{
				"jb.gg/android-studio-releases-list.json", "dl.google.com/android/studio/ide-zips",
				"-linux.tar.gz", "sha256sum -c -", "CHECKSUM_AMD64",
				"tlsv1.2", "retry 3", "uname -m", "x86_64 only",
				"/opt/android-studio", "/usr/local/bin/android-studio",
				"rm -f /tmp/android-studio.tar.gz", "PIN", "cannot verify Android Studio",
			},
			mustNotContain: append([]string{"api.github.com"}, noPlaceholders...),
		},
		{
			id: "android-sdk", name: "Android SDK",
			requiresRoot: true, versionCapable: true, sharedChecksum: true, firstVolume: "android",
			mustContain: []string{
				"android-sdk", "dl.google.com/android/repository", "cmdline-tools",
				"sdkmanager", "platform-tools", "sha256sum -c -",
				"tlsv1.2", "retry 3", "uname -m", "unzip",
				"ANDROID_HOME", "ANDROID_SDK_ROOT",
				"ANDROID_SDK_API_LEVEL", "ANDROID_SDK_BUILD_TOOLS",
				"ANDROID_SDK_EXTRA_PACKAGES", "libpulse0", "libxkbfile1",
				"--licenses", "yes",
				"PIN",
				// latest comes from the stable cmdline-tools;latest package of the
				// SDK repository XML, not from the /studio HTML.
				"repository2-3.xml", "cmdline-tools;latest", "channel-0",
				// 24.0+ exits 0 for an unknown package id; each id must land as a dir.
				"${pkg//;//}", "exited 0 but did not install",
			},
			mustNotContain: append(append([]string{"developer.android.com/studio"}, noPlaceholders...), noAPINoJq...),
		},
		{
			id: "antigravity-cli", name: "Antigravity CLI",
			requiresRoot: false, versionCapable: true, firstVolume: "gemini",
			mustContain: []string{
				"github.com/google-antigravity/antigravity-cli", "sha256sum -c -",
				"tlsv1.2", "retry 3", "uname -m", "tar -xz",
				// without it agy replaces a pinned version in the background
				`AGY_CLI_DISABLE_AUTO_UPDATE = "true"`,
				// sign-ins of agy's own plugins are kept in ~/.config/antigravity
				"/home/${USERNAME}/.config",
			},
			mustNotContain: append(append([]string{}, noPlaceholders...), noAPINoJq...),
		},
		{
			id: "ast-grep", name: "ast-grep",
			requiresRoot: true, versionCapable: true,
			mustContain: []string{
				"github.com/ast-grep/ast-grep/releases/download",
				"app-x86_64-unknown-linux-gnu.zip", "app-aarch64-unknown-linux-gnu.zip",
				"sha256sum -c -", "tlsv1.2", "retry 3", "uname -m",
				`packages = ["unzip"]`,
				// only ast-grep: the bundled sg clashes with the OS's /usr/bin/sg
				"unzip -oq /tmp/ast-grep.zip ast-grep -d /usr/local/bin",
			},
			mustNotContain: append(append([]string{}, noPlaceholders...), noAPINoJq...),
		},
		{
			id: "aws-cli", name: "AWS CLI v2",
			requiresRoot: false, versionCapable: true, verify: "pgp", firstVolume: "aws",
			mustContain:    []string{"AWS", "retry 3", "tlsv1.2", "gpg --batch --verify", "PIN", `packages = ["gnupg", "unzip"]`},
			mustNotContain: []string{"sha256sum -c -"},
		},
		{
			id: "betterleaks", name: "betterleaks",
			requiresRoot: true, versionCapable: true,
			mustContain: []string{
				"github.com/betterleaks/betterleaks", "sha256sum -c -",
				"tlsv1.2", "retry 3", "uname -m", "tar -xz",
				// asset names use x64 / arm64, not x86_64 / aarch64
				`DOWNLOAD_ARCH="x64"`,
				// unlike gitleaks, the name has no version in it
				"${base}/checksums.txt",
			},
			mustNotContain: append(append([]string{"_checksums.txt"}, noPlaceholders...), noAPINoJq...),
		},
		{
			id: "bun", name: "bun",
			requiresRoot: false, versionCapable: true, firstVolume: "bun",
			mustContain: []string{
				"bun", "BUN_INSTALL", `/home/${USERNAME}/.bun/bin`, "tlsv1.2", "retry 3",
				"bun.sh/install", "bun.com/install",
				"cocoon_rc_add",
			},
			mustNotContain: []string{"{{FETCH}}", "{{VERSION}}", `>> ~/.bashrc`},
		},
		{
			id: "aws-sam-cli", name: "AWS SAM CLI",
			requiresRoot: false, versionCapable: true,
			mustContain: []string{
				"SAM", "retry 3", "uname -m", "tlsv1.2", "sha256sum -c -", "PIN",
				`packages = ["git", "unzip"]`,
			},
		},
		{
			id: "azure-cli", name: "Azure CLI",
			requiresRoot: true, firstVolume: "azure",
			mustContain: []string{
				"packages.microsoft.com/rhel/${EL_RELEASE}/prod",
				"azure-cli", "packages.microsoft.com", "signed-by", "microsoft.asc",
				"VERSION_CODENAME", "retry 3", "tlsv1.2", "chmod 755 /etc/apt/keyrings",
			},
			// Keyless: the armored key is consumed directly, no gpg needed.
			mustNotContain: []string{"gpg --dearmor"},
		},
		{
			id: "claude-code", name: "Claude Code",
			requiresRoot: false, firstVolume: "claude",
			mustContain: []string{"Claude", "retry 3", "curl -fsSL"},
		},
		{
			id: "cocoon", name: "cocoon",
			requiresRoot: true, versionCapable: true,
			mustContain: []string{
				"cocoon", "github.com/sukekyo26/cocoon/releases/download",
				"sha256sum -c -", "retry 3", "tlsv1.2", "PIN", "SHA256SUMS",
			},
			mustNotContain: append(append([]string{}, noPlaceholders...), noAPINoJq...),
		},
		{
			id: "codex", name: "OpenAI Codex CLI",
			requiresRoot: false, versionCapable: true, firstVolume: "codex",
			mustContain: []string{
				"codex", "github.com/openai/codex", "sha256sum -c -",
				"tlsv1.2", "retry 3", "uname -m", "tar -xz", "codex-package_SHA256SUMS",
				// musl target triple + the rust-v<semver> release tag scheme.
				"unknown-linux-musl", "rust-v",
			},
			// OpenAI's installer asks api.github.com, whose rate limit would stop
			// builds, so the script lays the files out itself.
			mustNotContain: append([]string{"install.sh"}, append(append([]string{}, noPlaceholders...), noAPINoJq...)...),
		},
		{
			id: "copilot-cli", name: "GitHub Copilot CLI",
			requiresRoot: false, versionCapable: true, firstVolume: "copilot",
			mustContain: []string{
				"Copilot", "curl -fsSL", "retry 3", "tlsv1.2",
				"github.com/github/copilot-cli", "sha256sum -c -", "SHA256SUMS.txt",
				"uname -m",
			},
			// gh.io/copilot-install skips verification silently when it cannot
			// fetch SHA256SUMS.txt.
			mustNotContain: append(append([]string{}, noPlaceholders...), "api.github.com", "| jq ", "gh.io/copilot-install"),
		},
		{
			id: "rtk", name: "RTK",
			requiresRoot: false, versionCapable: true,
			mustContain: []string{
				"curl -fsSL", "retry 3", "tlsv1.2",
				// installer method (install.installer.sh)
				"raw.githubusercontent.com/rtk-ai/rtk", "RTK_INSTALL_DIR",
				// binary method (install.binary.sh)
				"github.com/rtk-ai/rtk", "sha256sum -c -", "checksums.txt",
				"uname -m",
				// arm64 takes the static build; the glibc one needs glibc 2.39
				"aarch64-unknown-linux-musl",
				// method-aware fail-fast
				`COCOON_INSTALL_METHOD`,
			},
			mustNotContain: append(append([]string{"aarch64-unknown-linux-gnu"}, noPlaceholders...), noAPINoJq...),
		},
		{
			id: "docker-cli", name: "Docker CLI",
			requiresRoot: true,
			mustContain: []string{
				"download.docker.com/linux/centos/${EL_RELEASE}/",
				"Docker", "retry 3", "tlsv1.2", "signed-by", "docker.asc",
				// Keyrings dir mode normalized so apt's _apt user can traverse
				// it under a restrictive umask (matches github-cli).
				"chmod 755 /etc/apt/keyrings",
			},
			// Keyless: the armored key is consumed directly, no gpg needed.
			mustNotContain: []string{"gpg --dearmor"},
		},
		{
			id: "gcloud", name: "Google Cloud CLI",
			requiresRoot: true, firstVolume: "gcloud",
			mustContain: []string{
				"packages.cloud.google.com/yum/repos/cloud-sdk-el${EL_RELEASE}-",
				"google-cloud-cli", "packages.cloud.google.com", "signed-by",
				"cloud.google.asc", "retry 3", "tlsv1.2", "chmod 755 /etc/apt/keyrings",
				"CLOUDSDK_CONFIG",
			},
			// Keyless: the armored key is consumed directly, no gpg needed.
			mustNotContain: []string{"gpg --dearmor"},
		},
		{
			id: "github-cli", name: "GitHub CLI",
			requiresRoot: true, firstVolume: "config",
			mustContain: []string{
				"cli.github.com/packages/rpm", "githubcli-archive-keyring.asc",
				"GitHub", "retry 3",
			},
		},
		{
			id: "gitleaks", name: "gitleaks",
			requiresRoot: true, versionCapable: true,
			mustContain: []string{
				"gitleaks", "github.com/gitleaks/gitleaks", "sha256sum -c -", "checksums.txt",
				"tlsv1.2", "retry 3", "uname -m", "tar -xz",
				// gitleaks asset names use x64 / arm64 (not x86_64 / aarch64);
				// pin to catch lazygit copy-paste accidents.
				`DOWNLOAD_ARCH="x64"`,
				"[apt]\npackages = [\"git\"]",
			},
			mustNotContain: append(append([]string{}, noPlaceholders...), noAPINoJq...),
		},
		{
			id: "flutter", name: "Flutter",
			requiresRoot: true, versionCapable: true, firstVolume: "pub-cache",
			mustContain: []string{
				"flutter_infra_release", "FLUTTER_ROOT", "sha256sum -c -",
				"tlsv1.2", "retry 3", "uname -m", "tar",
				"linux/amd64", "releases_linux.json",
			},
			mustNotContain: append(append([]string{}, noPlaceholders...), noAPINoJq...),
		},
		{
			id: "fnm", name: "fnm",
			requiresRoot: false, versionCapable: true, firstVolume: "fnm",
			mustContain: []string{
				"github.com/Schniz/fnm/releases/download", "fnm-linux.zip", "fnm-arm64.zip",
				"sha256sum -c -", "tlsv1.2", "retry 3", "uname -m",
				"libatomic1", `FNM_DIR = "/home/${USERNAME}/.fnm"`,
				// node for shells that read no rc file
				"/home/${USERNAME}/.fnm/aliases/default/bin",
				"cocoon_rc_add", "LOGIN_SHELL", "fnm env --use-on-cd --shell",
				// per-shell symlinks stay out of the ~/.local volume
				"(XDG_RUNTIME_DIR=/tmp",
				// bash and zsh cache where they found node; drop it after each fnm
				`fnm() { command fnm "$@"; set -- $?; hash -r; return "$1"; }`,
			},
			mustNotContain: append(append([]string{}, noPlaceholders...), noAPINoJq...),
		},
		{
			id: "go", name: "Go",
			requiresRoot: true, versionCapable: true, firstVolume: "go",
			mustContain: []string{"go.dev", "dl.google.com/go", ".sha256", "retry 3", "GOPATH", "tlsv1.2"},
		},
		{
			id: "golangci-lint", name: "golangci-lint",
			requiresRoot: true, versionCapable: true,
			mustContain: []string{
				"golangci-lint", "github.com/golangci/golangci-lint", "sha256sum -c -", "checksums.txt",
				"tlsv1.2", "retry 3", "uname -m", "tar -xz",
			},
			mustNotContain: append(append([]string{}, noPlaceholders...), noAPINoJq...),
		},
		{
			id: "google-chrome", name: "Google Chrome",
			requiresRoot: true,
			mustContain: []string{
				"dl.google.com/linux/chrome/rpm/stable/$basearch",
				"dl.google.com/linux/chrome/deb", "signed-by",
				"linux_signing_key.pub", "google-chrome-stable", "arch=$(dpkg --print-architecture)",
				"retry 3", "tlsv1.2",
				// Keyrings dir mode normalized so apt's _apt user can traverse
				// it under a restrictive umask (matches github-cli / docker-cli).
				"chmod 755 /etc/apt/keyrings",
			},
			// The pre-signed-by direct .deb download must be gone — both the
			// install script markers and the stale plugin.toml description that
			// claimed a direct .deb fetch (the corpus includes plugin.toml).
			mustNotContain: []string{"linux/direct", "_current_amd64.deb", "package fetched"},
		},
		{
			id: "lazygit", name: "lazygit",
			requiresRoot: true, versionCapable: true,
			mustContain:    []string{"lazygit", "sha256sum -c -", "tlsv1.2", "retry 3", "checksums.txt", `packages = ["git"]`},
			mustNotContain: append(append([]string{}, noPlaceholders...), noAPINoJq...),
		},
		{
			id: "mise", name: "mise",
			requiresRoot: false, versionCapable: true, firstVolume: "mise",
			mustContain: []string{
				"mise", `/home/${USERNAME}/.mise/shims`, "tlsv1.2", "retry 3", "mise.run",
				"MISE_VERSION", "MISE_DATA_DIR", "cocoon_rc_add", "LOGIN_SHELL", "mise activate",
				`packages = ["libatomic1"]`,
			},
			mustNotContain: []string{"{{FETCH}}", "{{VERSION}}", `>> ~/.bashrc`},
		},
		{
			id: "nerd-fonts", name: "Nerd Fonts",
			requiresRoot: false, versionCapable: true, sharedChecksum: true, firstVolume: "fonts",
			mustContain: []string{
				"Meslo", "retry 3", "fc-cache", "tlsv1.2", ".fonts", "sha256sum -c -", "PIN", "SHA-256.txt",
				`packages = ["fontconfig", "xz-utils"]`,
			},
		},
		{
			id: "node", name: "Node.js",
			requiresRoot: true, versionCapable: true, firstVolume: "npm",
			mustContain: []string{
				"nodejs.org/dist", "NODE_ARCH", "sha256sum -c -", "SHASUMS256.txt",
				"tlsv1.2", "retry 3", "uname -m", "tar",
				"libatomic1", "/usr/local/node/bin/node --version",
			},
			mustNotContain: append(append([]string{}, noPlaceholders...), noAPINoJq...),
		},
		{
			id: "dart", name: "Dart",
			requiresRoot: true, versionCapable: true, firstVolume: "pub-cache",
			mustContain: []string{
				"dart-archive", "DART_ARCH", "sha256sum -c -", ".sha256sum",
				"tlsv1.2", "retry 3", "uname -m", "unzip",
			},
			mustNotContain: append(append([]string{}, noPlaceholders...), noAPINoJq...),
		},
		{
			id: "opentofu", name: "OpenTofu",
			requiresRoot: true, versionCapable: true, verify: "pgp",
			mustContain: []string{
				"opentofu", "tofu", "sha256sum -c -", "tlsv1.2", "retry 3",
				"github.com/opentofu/opentofu", "SHA256SUMS",
				// gpg verification needs the gpg binary; gnupg must be an apt dep.
				"gpg --batch --verify", "gnupg",
				"E3E6E43D84CB852EADB0051D0C0AF313E5FD9F80",
			},
			mustNotContain: append(append([]string{}, noPlaceholders...), "api.github.com", "| jq "),
		},
		{
			id: "proto", name: "proto",
			requiresRoot: false, versionCapable: true, firstVolume: "proto",
			mustContain: []string{
				"proto", "PROTO_HOME", `/home/${USERNAME}/.proto/shims`,
				"tlsv1.2", "retry 3", "moonrepo.dev/install/proto.sh",
				"cocoon_rc_add", "[apt]\npackages = [\n    \"git\",",
			},
			mustNotContain: []string{"{{FETCH}}", "{{VERSION}}", `>> ~/.bashrc`},
		},
		{
			id: "rust", name: "Rust",
			requiresRoot: false, firstVolume: "cargo",
			mustContain: []string{
				"rustup", "retry 3", `/home/${USERNAME}/.cargo/bin`, "tlsv1.2",
				`packages = ["gcc", "libc6-dev"]`,
			},
			// rustup writes the rc lines itself; a second copy here duplicates them.
			mustNotContain: []string{`>> ~/.bashrc`, "RC_FILE", "cocoon_rc_add", "--no-modify-path"},
		},
		{
			id: "kubectl", name: "kubectl",
			requiresRoot: true, versionCapable: true,
			mustContain: []string{
				"kubectl", "dl.k8s.io", "sha256sum -c -", ".sha256",
				"tlsv1.2", "retry 3", "uname -m",
			},
			mustNotContain: append(append([]string{}, noPlaceholders...), noAPINoJq...),
		},
		{
			id: "helm", name: "Helm",
			requiresRoot: true, versionCapable: true,
			mustContain: []string{
				"helm", "get.helm.sh", "sha256sum -c -", ".sha256sum",
				"tlsv1.2", "retry 3", "uname -m", "tar",
			},
			mustNotContain: append(append([]string{}, noPlaceholders...), noAPINoJq...),
		},
		{
			id: "shellcheck", name: "ShellCheck",
			requiresRoot: true, versionCapable: true,
			mustContain: []string{
				"shellcheck", "github.com/koalaman/shellcheck", "sha256sum -c -",
				"tlsv1.2", "retry 3", "uname -m", "tar -xJ",
			},
			mustNotContain: append(append([]string{}, noPlaceholders...), noAPINoJq...),
		},
		{
			id: "shfmt", name: "shfmt",
			requiresRoot: true, versionCapable: true,
			mustContain: []string{
				"shfmt", "github.com/mvdan/sh", "sha256sum -c -",
				"tlsv1.2", "retry 3", "uname -m",
			},
			mustNotContain: append(append([]string{}, noPlaceholders...), noAPINoJq...),
		},
		{
			id: "just", name: "just",
			requiresRoot: true, versionCapable: true,
			mustContain: []string{
				"just", "github.com/casey/just", "sha256sum -c -", "SHA256SUMS",
				"tlsv1.2", "retry 3", "uname -m", "tar -xz",
			},
			mustNotContain: append(append([]string{}, noPlaceholders...), noAPINoJq...),
		},
		{
			id: "docker-buildx", name: "Docker Buildx",
			requiresRoot: true, versionCapable: true,
			mustContain: []string{
				"buildx", "github.com/docker/buildx", "sha256sum -c -", "checksums.txt",
				"tlsv1.2", "retry 3", "uname -m",
				"/usr/libexec/docker/cli-plugins",
			},
			mustNotContain: append(append([]string{}, noPlaceholders...), noAPINoJq...),
		},
		{
			id: "terraform", name: "Terraform",
			requiresRoot: true, versionCapable: true, verify: "pgp",
			mustContain: []string{
				"terraform", "releases.hashicorp.com", "sha256sum -c -",
				"tlsv1.2", "retry 3", "uname -m", "unzip",
				// gpg verification needs the gpg binary; gnupg must be an apt dep.
				"SHA256SUMS", "gpg --batch --verify", "gnupg",
				"C874011F0AB405110D02105534365D9472D7468F",
			},
			mustNotContain: append(append([]string{}, noPlaceholders...), "api.github.com", "| jq "),
		},
		{
			id: "session-manager-plugin", name: "AWS Session Manager Plugin",
			requiresRoot: true, versionCapable: true, verify: "pgp",
			mustContain: []string{
				"session-manager-plugin.rpm",
				"s3.amazonaws.com/session-manager-downloads", "tlsv1.2", "retry 3",
				"dpkg --print-architecture", "ubuntu_64bit", "ubuntu_arm64",
				// gpg verification needs the gpg binary; gnupg must be an apt dep.
				"gpg --batch --verify", "gnupg",
				"7959637124CE093AD501D47A2C4D4AFF6F6757EE", "dpkg -i",
			},
			mustNotContain: append(append([]string{}, noPlaceholders...), "api.github.com", "| jq "),
		},
		{
			id: "starship", name: "Starship",
			requiresRoot: true, versionCapable: true, firstVolume: "config",
			mustContain: []string{
				"starship", "sha256sum", ".sha256", "tlsv1.2", "retry 3",
				"cocoon_rc_add", "LOGIN_SHELL", "starship init",
			},
			mustNotContain: append(append([]string{}, noAPINoJq...), `>> ~/.bashrc`),
		},
		{
			id: "uv", name: "uv",
			requiresRoot: false, versionCapable: true,
			mustContain: []string{
				"uv", `/home/${USERNAME}/.local/bin`, "tlsv1.2", "retry 3", "astral.sh/uv",
			},
			mustNotContain: []string{"{{FETCH}}", "{{VERSION}}", `>> ~/.bashrc`, `"$RC_FILE"`},
		},
		{
			id:           "zig", // metadata.name not asserted (kept loose to mirror old test).
			requiresRoot: true, versionCapable: true,
			mustContain:    []string{"ziglang.org", "retry 3", "sha256sum -c -", ".shasum", `packages = ["jq", "xz-utils"]`},
			mustNotContain: noPlaceholders,
		},
	}

	// Sanity: every plugins/<id>/plugin.toml must have a contract row.
	covered := make(map[string]struct{}, len(specs))
	for _, s := range specs {
		covered[s.id] = struct{}{}
	}
	entries, err := filepath.Glob(filepath.Join(pluginsDir, "*", "plugin.toml"))
	if err != nil {
		t.Fatalf("glob plugins: %v", err)
	}
	for _, e := range entries {
		id := filepath.Base(filepath.Dir(e))
		if _, ok := covered[id]; !ok {
			t.Errorf("plugin %q has no contract spec in TestPluginContracts", id)
		}
	}

	for _, s := range specs {
		t.Run(s.id, func(t *testing.T) {
			t.Parallel()

			pluginToml := filepath.Join(pluginsDir, s.id, "plugin.toml")
			p, err := plugin.Load(pluginToml)
			if err != nil {
				t.Fatalf("load plugin: %v", err)
			}

			if s.name != "" && p.Metadata.Name != s.name {
				t.Errorf("metadata.name = %q, want %q", p.Metadata.Name, s.name)
			}
			if p.Install.RequiresRoot != s.requiresRoot {
				t.Errorf("install.requires_root = %v, want %v", p.Install.RequiresRoot, s.requiresRoot)
			}
			if p.Version.VersionCapable != s.versionCapable {
				t.Errorf("version.version_capable = %v, want %v", p.Version.VersionCapable, s.versionCapable)
			}
			if p.Version.Verify != s.verify {
				t.Errorf("version.verify = %q, want %q", p.Version.Verify, s.verify)
			}
			if p.Version.VerifiesUpstreamChecksum() != s.upstreamChecksum {
				t.Errorf("version.upstream_checksum = %v, want %v", p.Version.VerifiesUpstreamChecksum(), s.upstreamChecksum)
			}
			checkSkipMatchesUpstreamChecksum(t, filepath.Join(pluginsDir, s.id), p)
			if p.Version.SharesChecksum() != s.sharedChecksum {
				t.Errorf("version.shared_checksum = %v, want %v", p.Version.SharesChecksum(), s.sharedChecksum)
			}
			if s.firstVolume != "" {
				vols := plugin.GetVolumes([]string{s.id}, map[string]*plugin.Plugin{s.id: p})
				if len(vols) == 0 {
					t.Fatalf("no derived volumes; want first=%q", s.firstVolume)
				}
				if vols[0].VolumeName != s.firstVolume {
					t.Errorf("first volume = %q, want %q", vols[0].VolumeName, s.firstVolume)
				}
			}

			content := installScriptCorpus(t, filepath.Join(pluginsDir, s.id), s.id)
			// Some plugins also ship install_user.sh; concatenate so contract
			// substrings can live in either file. (plugin.toml is already
			// folded in by installScriptCorpus so [install.env] names like
			// "GOPATH" and [install].path dirs match.)
			if extra, err := os.ReadFile(filepath.Join(pluginsDir, s.id, "install_user.sh")); err == nil {
				content += "\n" + string(extra)
			}

			if loc := rcAppendRe.FindString(content); loc != "" {
				t.Errorf("plugin %s install scripts append to $RC_FILE with %q; add the line with cocoon_rc_add", s.id, loc)
			}
			for _, want := range s.mustContain {
				if !strings.Contains(content, want) {
					t.Errorf("plugin %s install scripts missing %q", s.id, want)
				}
			}
			for _, bad := range s.mustNotContain {
				if strings.Contains(content, bad) {
					t.Errorf("plugin %s install scripts must not contain %q", s.id, bad)
				}
			}
		})
	}
}

// checkSkipMatchesUpstreamChecksum pins [version].upstream_checksum to the
// install scripts of a plugin whose checksum `cocoon lock` cannot record: a
// checksum-verified script that may run without $CHECKSUM_<arch> carries the
// "verification skipped" warning exactly when the plugin does not declare
// upstream_checksum = true.
// LIMIT: a text match. A script that skips verification without that warning
// passes; the per-plugin upstreamChecksum column makes the call explicit.
func checkSkipMatchesUpstreamChecksum(t *testing.T, dir string, p *plugin.Plugin) {
	t.Helper()
	if !p.Version.VersionCapable || !p.Version.VerifiesByChecksum() || p.Version.Source.ResolvesChecksum() {
		return
	}
	for name := range p.Install.Methods {
		if name == "installer" || name == "apt" {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, "install."+name+".sh"))
		if err != nil {
			t.Fatalf("read install.%s.sh: %v", name, err)
		}
		skips := strings.Contains(string(body), "verification skipped")
		if skips == p.Version.VerifiesUpstreamChecksum() {
			t.Errorf("install.%s.sh: has \"verification skipped\" = %v, but upstream_checksum = %v",
				name, skips, p.Version.VerifiesUpstreamChecksum())
		}
	}
}

// TestAndroidStudioFailsClosedBeforeDownload pins that the install script
// stops on a missing checksum before the ~1.5 GB download, not after it.
func TestAndroidStudioFailsClosedBeforeDownload(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile(filepath.Join(repoRoot(t), "internal", "plugin", "catalog", "android-studio", "install.archive.sh"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	stop := strings.Index(string(body), "cannot verify Android Studio")
	download := strings.Index(string(body), "-o /tmp/android-studio.tar.gz")
	if stop < 0 || download < 0 || stop > download {
		t.Errorf("the fail-closed exit (at %d) must come before the download (at %d)", stop, download)
	}
}

// TestInstallScriptsMatchDeclaredMethods enforces the bidirectional
// invariant between [install.methods] declarations and install.<name>.sh
// files on disk:
//
//   - every [install.methods.<name>] declaration in plugin.toml has a
//     matching install.<name>.sh file on disk (loader checks this at
//     runtime, but failing here surfaces it at PR-review time so the
//     catalog never ships a broken release);
//   - every install.<name>.sh file on disk is declared in [install.methods]
//     (catches typos in filenames and orphaned scripts left behind by a
//     rename — the loader cannot detect this without the inverse scan).
//
// Since [install.methods] is now mandatory (loader rejects an empty one),
// the "no declared methods" branch is dead by design — `plugin.Load`
// would fail before this test runs.
func TestInstallScriptsMatchDeclaredMethods(t *testing.T) {
	t.Parallel()

	repoRoot := repoRoot(t)
	pluginsDir := filepath.Join(repoRoot, "internal", "plugin", "catalog")
	entries, err := filepath.Glob(filepath.Join(pluginsDir, "*", "plugin.toml"))
	if err != nil {
		t.Fatalf("glob plugins: %v", err)
	}
	for _, e := range entries {
		id := filepath.Base(filepath.Dir(e))
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			p, lerr := plugin.Load(e)
			if lerr != nil {
				t.Fatalf("load %s: %v", e, lerr)
			}
			dir := filepath.Dir(e)

			methodScripts, gErr := filepath.Glob(filepath.Join(dir, "install.*.sh"))
			if gErr != nil {
				t.Fatalf("glob method scripts: %v", gErr)
			}
			gotMethods := make(map[string]struct{}, len(methodScripts))
			for _, m := range methodScripts {
				base := filepath.Base(m)
				// install.<name>.sh → strip "install." prefix and ".sh"
				// suffix. The glob ensures the prefix is present;
				// TrimSuffix returns the raw input on mismatch so this
				// never panics.
				name := strings.TrimSuffix(strings.TrimPrefix(base, "install."), ".sh")
				gotMethods[name] = struct{}{}
			}

			// Every declaration has a file, every file has a declaration.
			// Both directions checked so a rename doesn't leave one or the
			// other orphaned.
			for name := range p.Install.Methods {
				if _, ok := gotMethods[name]; !ok {
					t.Errorf("plugin %q declares method %q but install.%s.sh is missing", id, name, name)
				}
			}
			for name := range gotMethods {
				if _, ok := p.Install.Methods[name]; !ok {
					t.Errorf("plugin %q ships install.%s.sh but the method is not declared in [install.methods]", id, name)
				}
			}
		})
	}
}

// TestCatalogMetadataURL pins down the new `[metadata].url` invariant for
// every plugin under internal/plugin/catalog/: it must be non-empty, start
// with "https://", and must NOT be re-embedded in description (regression
// guard for the migration that split URL out of description).
func TestCatalogMetadataURL(t *testing.T) {
	t.Parallel()

	repoRoot := repoRoot(t)
	pluginsDir := filepath.Join(repoRoot, "internal", "plugin", "catalog")
	entries, err := filepath.Glob(filepath.Join(pluginsDir, "*", "plugin.toml"))
	if err != nil {
		t.Fatalf("glob plugins: %v", err)
	}
	if len(entries) == 0 {
		t.Fatalf("no catalog plugin.toml files found under %s", pluginsDir)
	}
	for _, e := range entries {
		id := filepath.Base(filepath.Dir(e))
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			p, err := plugin.Load(e)
			if err != nil {
				t.Fatalf("load %s: %v", e, err)
			}
			if p.Metadata.URL == "" {
				t.Errorf("metadata.url is empty for plugin %q", id)
			}
			if !strings.HasPrefix(p.Metadata.URL, "https://") {
				t.Errorf("metadata.url = %q for plugin %q, want https:// prefix", p.Metadata.URL, id)
			}
			if strings.Contains(p.Metadata.Description, "(http") {
				t.Errorf("plugin %q description still embeds a legacy URL: %q",
					id, p.Metadata.Description)
			}
		})
	}
}

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

// TestInstallersLeaveRCToPlugin pins that each upstream installer which would
// edit the rc file itself is run so it does not, on every branch (PIN set or
// not): the plugin's own rc lines must stay the only ones.
func TestInstallersLeaveRCToPlugin(t *testing.T) {
	t.Parallel()
	pluginsDir := filepath.Join(repoRoot(t), "internal", "plugin", "catalog")
	cases := []struct {
		id, env string
	}{
		{"bun", `PATH="$HOME/.bun/bin:$PATH" SHELL="$LOGIN_SHELL"`},
		{"uv", `UV_NO_MODIFY_PATH=1`},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			t.Parallel()
			b, err := os.ReadFile(filepath.Join(pluginsDir, tc.id, "install.installer.sh"))
			if err != nil {
				t.Fatal(err)
			}
			run := "bash /tmp/" + tc.id + "-install.sh"
			calls := strings.Count(string(b), run)
			require.NotZerof(t, calls, "%s: no %q", tc.id, run)
			require.Equalf(t, calls, strings.Count(string(b), tc.env+" "+run), "%s: an installer call without %s", tc.id, tc.env)
		})
	}
}

// TestInstallScriptsKeepCurlLimits pins that no catalog script takes its curl
// out of the .curlrc cocoon mounts, whose limits end a stalled download.
func TestInstallScriptsKeepCurlLimits(t *testing.T) {
	t.Parallel()
	pluginsDir := filepath.Join(repoRoot(t), "internal", "plugin", "catalog")
	scripts, err := filepath.Glob(filepath.Join(pluginsDir, "*", "install*.sh"))
	require.NoError(t, err)
	require.NotEmpty(t, scripts)
	escapes := regexp.MustCompile(`\bcurl\s+(-q|--disable\s)|\bCURL_HOME=`)
	for _, s := range scripts {
		b, err := os.ReadFile(s)
		require.NoError(t, err)
		require.NotRegexpf(t, escapes, string(b), "%s: leave CURL_HOME and .curlrc to cocoon; "+
			"to change a limit, put --speed-time or --connect-timeout on that curl", s)
	}
}

var (
	commentLine = regexp.MustCompile(`(?m)^\s*#.*$`)
	curlCall    = regexp.MustCompile(`\bcurl\s[^|;)\n]*`)
	curlOutput  = regexp.MustCompile(`\s-o\s+["']?([^\s"']+)`)
)

// curlsToStdout returns the curl calls of a script that have no "-o <file>".
// curl cannot take back what it wrote to stdout, so when it tries a download
// cut midway again, a pipe, a $(...) or a "> file" gets the first part twice.
// LIMIT: misses a second URL without its own -o, and refuses a right call with a ; | or ) in quotes before its -o; parse the shell if one comes up.
func curlsToStdout(script string) []string {
	code := strings.ReplaceAll(commentLine.ReplaceAllString(script, ""), "\\\n", " ")
	var bad []string
	for _, call := range curlCall.FindAllString(code, -1) {
		call, _, _ = strings.Cut(call, "&&")
		out := curlOutput.FindStringSubmatch(call)
		if out == nil || out[1] == "-" || out[1] == "/dev/stdout" {
			bad = append(bad, call)
		}
	}
	return bad
}

func TestCurlsToStdout(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, script string
		want         int
	}{
		{"pipe", "curl -fsSL https://x.test/i | bash", 1},
		{"pipe_on_next_line", "curl -fsSL https://x.test/i |\n  X=1 sh", 1},
		{"continued_lines", "curl \\\n  -fsSL \\\n  https://x.test/i \\\n  | sh", 1},
		{"variable", "V=\"$(curl -s https://x.test/v | sed 's/^v//')\"", 1},
		{"variable_over_lines", "V=$(\n  curl -s https://x.test/v\n)", 1},
		{"process_substitution", "bash <(curl -s https://x.test/i)", 1},
		{"redirect", "curl -s https://x.test/i >/tmp/i", 1},
		{"dash", "curl -s https://x.test/i -o - | sh", 1},
		{"dev_stdout", "curl -s -o /dev/stdout https://x.test/i | sh", 1},
		{"quoted_dash", "curl -s -o \"-\" https://x.test/i | sh", 1},
		{"output_of_a_later_command", "curl -s https://x.test/i | gpg --dearmor -o /k\nsort -o f f", 1},
		{"output_after_and", "curl -s https://x.test/i && sort -o f f", 1},
		{"two_calls", "curl https://x.test/a -o a\ncurl https://x.test/b\ncurl https://x.test/c | sh", 2},
		{"file", "curl -s https://x.test/i \\\n  -o /tmp/i", 0},
		{"file_quoted", "if ! curl -s -o \"$2\" \"$1\"; then exit 1; fi", 0},
		{"latest_from_redirect", "V=$(curl -fsSLI \\\n  -o /dev/null -w '%{url_effective}' https://x.test/latest | sed 's|.*/||')", 0},
		{"comment", "  # curl https://x.test/i | sh\n:", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Len(t, curlsToStdout(tc.script), tc.want)
		})
	}
}

const curlToFile = "%s: give each curl an \"-o <file>\" and read the file; a download that curl tries again reaches stdout twice"

// TestInstallScriptsDownloadToFile pins that no catalog script takes a
// download from curl's stdout.
func TestInstallScriptsDownloadToFile(t *testing.T) {
	t.Parallel()
	scripts, err := filepath.Glob(filepath.Join(repoRoot(t), "internal", "plugin", "catalog", "*", "install*.sh"))
	require.NoError(t, err)
	require.NotEmpty(t, scripts)
	for _, s := range scripts {
		b, err := os.ReadFile(s)
		require.NoError(t, err)
		require.Emptyf(t, curlsToStdout(string(b)), curlToFile, s)
	}
}

// TestScaffoldDownloadsToFile is TestInstallScriptsDownloadToFile for what
// cocoon plugin scaffold writes, the commented-out examples of apt included.
func TestScaffoldDownloadsToFile(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"installer"},
		{"installer", "--version-capable"},
		{"binary", "--version-capable"},
		{"apt"},
		{"archive"},
		{"archive", "--version-capable"},
	} {
		t.Run(strings.Join(args, ""), func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			cmd := plugincli.NewCommand(io.Discard, io.Discard)
			cmd.SetArgs(append([]string{
				"scaffold", "demo", "--plugins-dir", dir, "--name", "Demo", "--description", "Demo plugin",
				"--url", "https://example.com", "--non-interactive", "--template",
			}, args...))
			require.NoError(t, cmd.Execute())
			b, err := os.ReadFile(filepath.Join(dir, "demo", "install."+args[0]+".sh"))
			require.NoError(t, err)
			script := string(b)
			if args[0] == "apt" {
				script = strings.ReplaceAll(script, "\n#   ", "\n")
			}
			require.Regexp(t, curlCall, script)
			require.Emptyf(t, curlsToStdout(script), curlToFile, args[0])
		})
	}
}

// TestInstallScriptsLeavePATHToInstallPath pins that no catalog script adds to
// PATH from the rc file: cocoon owns the order of [install].path dirs (ENV
// behind the image's PATH, the rc in front), and a script's own rc line
// would add a second copy outside that order.
func TestInstallScriptsLeavePATHToInstallPath(t *testing.T) {
	t.Parallel()
	pluginsDir := filepath.Join(repoRoot(t), "internal", "plugin", "catalog")
	scripts, err := filepath.Glob(filepath.Join(pluginsDir, "*", "install*.sh"))
	require.NoError(t, err)
	require.NotEmpty(t, scripts)
	rcPath := regexp.MustCompile(`export PATH=`)
	for _, s := range scripts {
		b, err := os.ReadFile(s)
		require.NoError(t, err)
		for i, line := range strings.Split(string(b), "\n") {
			if rcPath.MatchString(line) {
				rel, err := filepath.Rel(pluginsDir, s)
				require.NoError(t, err)
				t.Errorf("%s:%d writes PATH for the rc file; declare it in [install].path: %s", rel, i+1, strings.TrimSpace(line))
			}
		}
	}
}

// TestCatalogInstallEnvLeavesNPMPrefixToUser pins that no catalog plugin
// sets npm's prefix in [install.env]: that becomes a Dockerfile ENV, which
// root sees too, so root's `npm install -g` would write root-owned files
// into the user's ~/.npm-global (lair#89). node puts it in ~/.npmrc instead.
func TestCatalogInstallEnvLeavesNPMPrefixToUser(t *testing.T) {
	t.Parallel()
	pluginsDir := filepath.Join(repoRoot(t), "internal", "plugin", "catalog")
	entries, err := filepath.Glob(filepath.Join(pluginsDir, "*", "plugin.toml"))
	require.NoError(t, err)
	require.NotEmpty(t, entries)
	for _, e := range entries {
		p, err := plugin.Load(e)
		require.NoError(t, err, e)
		for k := range p.Install.Env {
			if strings.EqualFold(k, "NPM_CONFIG_PREFIX") {
				t.Errorf("%s: [install.env] sets %s; write prefix= to the user's ~/.npmrc in install_user.sh", e, k)
			}
		}
	}
}

// TestCatalogRefreshVolumes pins which catalog plugins refresh a volume from
// the image. Only plugins whose tool binary lives in the volume belong here;
// trees updated in place (rust's toolchains) or user package dirs (node's
// ~/.npm-global) would mix files of two versions if overwritten. codex updates
// itself too, but keeps each version in a dir of its own, and only that tree is
// listed: the rest of ~/.codex is the user's.
func TestCatalogRefreshVolumes(t *testing.T) {
	t.Parallel()
	pluginsDir := filepath.Join(repoRoot(t), "internal", "plugin", "catalog")
	entries, err := filepath.Glob(filepath.Join(pluginsDir, "*", "plugin.toml"))
	require.NoError(t, err)
	require.NotEmpty(t, entries)
	got := map[string][]string{}
	for _, e := range entries {
		p, err := plugin.Load(e)
		require.NoError(t, err, e)
		if len(p.Install.RefreshVolumes) > 0 {
			got[filepath.Base(filepath.Dir(e))] = p.Install.RefreshVolumes
		}
	}
	want := map[string][]string{
		"bun":        {"/home/${USERNAME}/.bun"},
		"codex":      {"/home/${USERNAME}/.codex/packages"},
		"proto":      {"/home/${USERNAME}/.proto"},
		"nerd-fonts": {"/home/${USERNAME}/.fonts"},
	}
	require.Equal(t, want, got)
}

// TestCatalogScriptsReadOwnArchChecksum pins that no catalog install script
// falls back from one architecture's checksum to the other's
// (${CHECKSUM_ARM64:-$CHECKSUM_AMD64}): a plugin whose file is the same on
// every architecture declares shared_checksum instead, and cocoon gen passes
// the value on both halves, so the advisory and the script cannot disagree.
func TestCatalogScriptsReadOwnArchChecksum(t *testing.T) {
	t.Parallel()
	fallback := regexp.MustCompile(`\$\{CHECKSUM_(AMD64|ARM64):-\$\{?CHECKSUM_`)
	scripts, err := filepath.Glob(filepath.Join(repoRoot(t), "internal", "plugin", "catalog", "*", "install*.sh"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(scripts) == 0 {
		t.Fatal("no catalog install scripts found")
	}
	for _, path := range scripts {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if loc := fallback.FindString(string(body)); loc != "" {
			t.Errorf("%s: %q reads the other architecture's checksum; declare shared_checksum = true in plugin.toml instead", path, loc)
		}
	}
}
