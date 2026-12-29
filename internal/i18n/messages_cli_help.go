package i18n

func init() {
	register(LangEN, messagesEN_cliHelp)
	register(LangJA, messagesJA_cliHelp)
}

// helpTemplateEN mirrors cobra v1.10's defaultHelpTemplate verbatim so
// the English `--help` layout stays byte-identical to upstream.
const helpTemplateEN = `{{with (or .Long .Short)}}{{. | trimTrailingWhitespaces}}

{{end}}{{if or .Runnable .HasSubCommands}}{{.UsageString}}{{end}}`

// usageTemplateEN mirrors cobra v1.10's defaultUsageTemplate verbatim.
// Keep the structure (placeholders, conditionals, whitespace) identical;
// usageTemplateJA below only swaps the literal section headers.
const usageTemplateEN = `Usage:{{if .Runnable}}
  {{.UseLine}}{{end}}{{if .HasAvailableSubCommands}}
  {{.CommandPath}} [command]{{end}}{{if gt (len .Aliases) 0}}

Aliases:
  {{.NameAndAliases}}{{end}}{{if .HasExample}}

Examples:
{{.Example}}{{end}}{{if .HasAvailableSubCommands}}{{$cmds := .Commands}}{{if eq (len .Groups) 0}}

Available Commands:{{range $cmds}}{{if (or .IsAvailableCommand (eq .Name "help"))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{else}}{{range $group := .Groups}}

{{.Title}}{{range $cmds}}{{if (and (eq .GroupID $group.ID) (or .IsAvailableCommand (eq .Name "help")))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{if not .AllChildCommandsHaveGroup}}

Additional Commands:{{range $cmds}}{{if (and (eq .GroupID "") (or .IsAvailableCommand (eq .Name "help")))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

Flags:
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableInheritedFlags}}

Global Flags:
{{.InheritedFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasHelpSubCommands}}

Additional help topics:{{range .Commands}}{{if .IsAdditionalHelpTopicCommand}}
  {{rpad .CommandPath .CommandPathPadding}} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableSubCommands}}

Use "{{.CommandPath}} [command] --help" for more information about a command.{{end}}
`

// usageTemplateJA preserves usageTemplateEN's structure (conditionals,
// placeholders, whitespace) and only swaps the literal section headers
// and the trailing hint line.
const usageTemplateJA = `使い方:{{if .Runnable}}
  {{.UseLine}}{{end}}{{if .HasAvailableSubCommands}}
  {{.CommandPath}} [command]{{end}}{{if gt (len .Aliases) 0}}

エイリアス:
  {{.NameAndAliases}}{{end}}{{if .HasExample}}

例:
{{.Example}}{{end}}{{if .HasAvailableSubCommands}}{{$cmds := .Commands}}{{if eq (len .Groups) 0}}

サブコマンド:{{range $cmds}}{{if (or .IsAvailableCommand (eq .Name "help"))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{else}}{{range $group := .Groups}}

{{.Title}}{{range $cmds}}{{if (and (eq .GroupID $group.ID) (or .IsAvailableCommand (eq .Name "help")))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{if not .AllChildCommandsHaveGroup}}

その他のコマンド:{{range $cmds}}{{if (and (eq .GroupID "") (or .IsAvailableCommand (eq .Name "help")))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

フラグ:
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableInheritedFlags}}

グローバルフラグ:
{{.InheritedFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasHelpSubCommands}}

その他のヘルプトピック:{{range .Commands}}{{if .IsAdditionalHelpTopicCommand}}
  {{rpad .CommandPath .CommandPathPadding}} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableSubCommands}}

各サブコマンドの詳細は "{{.CommandPath}} [command] --help" で確認できます。{{end}}
`

// messagesEN_cliHelp holds cobra `--help` output for every cocoon
// subcommand: Short / Long / Example, Flag usages, and the full help /
// usage templates. Keys use a `cmd_<name>_*` /
// `flag_<cmd>_<flag>_usage` / `help_*` / `usage_*` namespace.
//
//nolint:revive // catalog tables are file-scoped by design.
var messagesEN_cliHelp = map[string]string{
	"help_template_full":  helpTemplateEN,
	"usage_template_full": usageTemplateEN,

	"flag_global_help_usage":    "help for %s",
	"flag_global_version_usage": "version for %s",

	// cocoon (root)
	"cmd_root_short": "Project-aware container workspace generator",
	"cmd_root_long": `cocoon — project-aware container workspace generator

Run cocoon from any project directory to read its config file and
materialize a Dev Container or plain docker-compose stack tailored to
that repository.`,

	// cocoon version
	"cmd_version_short": "Print the cocoon binary version",

	// Hidden `<cmd> help` alias attached via clihelpers.AttachHelpAlias.
	"cmd_help_alias_short": "Show usage for this command",

	// cocoon init
	"cmd_init_short": "Create cocoon.toml in the current directory",
	"cmd_init_long": `cocoon init — generate cocoon.toml in the current directory

An existing config file of the project (cocoon.toml here or in .cocoon/) is
refused unless --force, which rewrites that file in place; with config files
both here and in .cocoon/, init stops. Run in a directory named .cocoon, the
project root is its parent.

Asks (when running interactively) for the container service name, the
inside-the-container username, the base image / version, the mount range,
whether to emit .devcontainer/devcontainer.json, and which categories
of common packages to install. service_name and username have no
default — you must type them — because cocoon refuses to bake either
the cwd basename or your host $USER into a file you may commit.

The interactive flow asks each question on its own screen. Empty
service-name / username are rejected on submission. shift+tab does
not navigate back across questions — re-run cocoon init to fix an
earlier answer. (Each prompt being its own form sidesteps a class of
viewport-sizing bugs in huh's multi-Group + OptionsFunc combination
that caused the cursor indicator to stay pinned while options
scrolled under it.)

Use --yes plus --service-name / --username (both required when --yes
is set) and any of --image / --image-version / --shell / --mount-root /
--dir / --devcontainer / --package-categories / --plugins / --alias-bundles
to drive non-interactively from CI.`,
	"flag_init_yes_usage":           "skip optional prompts; --service-name and --username then required",
	"flag_init_service_name_usage":  "compose service name (required with --yes)",
	"flag_init_username_usage":      "in-container user (required with --yes)",
	"flag_init_image_usage":         "base image: %s",
	"flag_init_image_version_usage": "base image tag — any well-formed Docker tag (for amazonlinux, only 2023 or a dated 2023.* tag); --image must also be set",
	"flag_init_shell_usage":         "container login shell: %s (default: bash)",
	"flag_init_mount_root_usage":    `mount range: "." (the project root, default), ".." (parent), or a deeper ".." chain (e.g. "../..")`,
	"flag_init_dir_usage":           `container workdir parent under /home/<user>/ (default "workspace"; slashes allowed for nested paths, e.g. "work/myproject")`,
	"flag_init_devcontainer_usage":  "generate .devcontainer/devcontainer.json; --devcontainer=false skips it (asked when omitted; on with --yes)",
	"flag_init_certificates_usage":  "auto-bake [certificates] from ~/.cocoon/certs/; --certificates=false omits the section (asked when omitted; off with --yes)",
	"flag_init_sudo_usage":          "in-container sudo policy — one of: %s. nopasswd: passwordless sudo (default); password: sudo requires the password set with cocoon sudo-password; none: no_new_privileges = true (disables sudo)",
	"flag_init_image_path_fix_usage": "language-image PATH/install-prefix auto-injection; --image-path-fix=false skips it " +
		"(requires --image=node|python|golang|rust; asked when omitted; on with --yes)",
	"flag_init_package_categories_usage": "comma-separated package category IDs (skips the multi-select prompt)",
	"flag_init_plugins_usage":            "comma-separated plugin IDs to enable (skips the plugin multi-select prompt)",
	"flag_init_plugin_versions_usage": "comma-separated <id>=<ref> pins for version_capable plugins " +
		"(each <id> must also appear in --plugins; <ref> is a version, or latest to leave the plugin unpinned)",
	"flag_init_plugin_methods_usage": "comma-separated <id>=<method> picks for plugins that declare multiple " +
		"[install.methods] (each <id> must also appear in --plugins; <method> must be a declared key that works on the image)",
	"flag_init_alias_bundles_usage": "comma-separated shell-alias bundle IDs " +
		"(skips the bundles multi-select prompt; e.g. git,ls)",
	"flag_init_ports_usage": "comma-separated docker-compose short-form port mappings — " +
		"[HOST_IP:][HOST:]CONTAINER[/PROTOCOL]; numeric ranges (N-M) and tcp|udp are accepted " +
		"(e.g. 3000,3000-3005,8000:8000,127.0.0.1:5432:5432/tcp,6060:6060/udp); skips the ports prompt",
	"flag_init_force_usage": "overwrite the existing config file (cocoon.toml or .cocoon/cocoon.toml) in place, and a skel file the image path fix writes (e.g. .cocoon/skel/npmrc)",

	// cocoon gen
	"cmd_gen_short": "Generate .devcontainer/ artifacts from your config file",
	"cmd_gen_long": `cocoon gen — generate .devcontainer/{Dockerfile, docker-compose.yml, devcontainer.json}

Discovers cocoon.toml from the current directory (walking parent
directories until a .git boundary or $HOME), assembles the layered
plugin catalog (embedded < user < project), and writes the generated
artifacts under .devcontainer/. Plugin install scripts go into
.devcontainer/plugins/, which the generated Dockerfile mounts, so the
build needs no external context beyond the project tree. Scripts of
plugins you disable are deleted. With plugin_scripts = "inline" in
[workspace], the scripts go into the Dockerfile itself.

When a cocoon.lock is present, it must match the config file (the same
check as cocoon lock --check); otherwise gen stops and writes nothing.
Run cocoon lock, then gen again.

After generation, start the container yourself:

  ./.devcontainer/manage.sh up

…or open the project in VS Code and pick "Reopen in Container".`,
	"flag_gen_config_usage": "path to the config file (default: discovered from cwd)",
	"flag_gen_output_usage": "project root to write generated artifacts under (default: the config file's directory, or its parent when that is .cocoon)",
	"flag_gen_locked_usage": `also fail when the lock file is missing or a plugin without a pinned version has no lock-file entry (reproducible CI)`,
	"flag_gen_check_usage":  "write nothing; exit 3 when .devcontainer/ differs from what gen writes (for CI)",

	// cocoon lock
	"cmd_lock_short": "Resolve plugin versions and write the lock file for reproducible builds",
	"cmd_lock_long": `cocoon lock — resolve each enabled version_capable plugin's constraint to a
concrete version (and per-arch SHA256 checksums) over the network, and write
the lock file (cocoon.lock by default; override via [lockfile].name) next to
the config file. ` + "`cocoon gen`" + ` then consumes the lock
offline so the generated .devcontainer/ is reproducible.

A plugin without a pinned version is frozen to the newest release, or, with
[lockfile].min_release_age_days, to the newest one published at least that many
days ago; a pinned version ("<id>=x.y.z") is kept and gains recorded checksums.
Plugins with no [version.source] (e.g. aws-cli) must be pinned to an exact
version. Re-running is idempotent: already-locked entries are reused without a
network call unless --upgrade is passed. With plugin ids (--upgrade go uv), only
those are upgraded; one that is pinned or that the lock file does not record is
left as it is, with a warning.

No plugin file is downloaded unless --download is passed. Without it, a plugin
whose upstream publishes no SHA-256 for the version is locked unverified, with a
warning; with it, the file is downloaded once and its SHA-256 recorded.`,
	"flag_lock_config_usage":   "path to the config file (default: discovered from cwd)",
	"flag_lock_check_usage":    "verify the lock file matches the config file without resolving (exit 3 when it is missing or differs; for CI)",
	"flag_lock_upgrade_usage":  `re-resolve plugins without a pinned version even if already locked, all of them or only the ids given (pinned versions are unchanged)`,
	"flag_lock_download_usage": "download the plugins whose upstream publishes no SHA-256, to compute and record it (only those without one recorded)",

	// cocoon gen workspace
	"cmd_gen_workspace_short": "Generate <name>.code-workspace at the project root from your config file",
	"cmd_gen_workspace_long": `cocoon gen workspace — generate a VS Code .code-workspace file

Reads [code_workspace] from your config file and writes <name>.code-workspace
at the project root (not under .devcontainer/). Folder paths are "~"-expanded
and relativized against the directory the .code-workspace file is written to
(the project root by default, or --output when set), so an entry
like "~/.claude" resolves to a relative path that VS Code can traverse from
that location.

Use --folder to add ad-hoc folders without editing your config file; flag
entries are appended after the declarative [code_workspace].folders list.
A folder name is auto-derived from the basename of the resolved path; pass
"<path>=<name>" via --folder to override (e.g. --folder ~/.claude=Claude).

Examples:

  cocoon gen workspace
  cocoon gen workspace --folder ~/.config/nvim
  cocoon gen workspace --folder ~/.claude=Claude --name my-stack`,
	"flag_gen_workspace_config_usage": "path to the config file (default: discovered from cwd)",
	"flag_gen_workspace_output_usage": "project root to write under (default: the config file's directory, or its parent when that is .cocoon)",
	"flag_gen_workspace_name_usage": "output file basename without extension " +
		"(default: [code_workspace].name or project directory basename)",
	"flag_gen_workspace_folder_usage": `extra folder, appended after [code_workspace].folders; ` +
		`pass "<path>=<name>" to override the auto-derived name`,

	// cocoon plugin (parent)
	"cmd_plugin_short": "Inspect and author cocoon plugins (list / show / pin / scaffold)",
	"cmd_plugin_long": `cocoon plugin — inspect and author cocoon plugins

Subcommands:
  list       list every plugin available in the layered view (project > user > embedded)
  show       print the resolved manifest for one plugin id
  pin        print a [plugins].enable entry for one plugin
  scaffold   create a new <id>/ directory from a template

To use a plugin, add its id to [plugins].enable in your config file — the
embedded catalog is picked up automatically. To customise an embedded
plugin, the supported workflow is "cocoon plugin scaffold <new-id>" and
adapting the logic. If you have a clone of the cocoon source repo (or an
unpacked source tarball), copying the embedded source from
internal/plugin/catalog/<id>/ into ~/.cocoon/plugins/<id>/ is a shortcut;
single-binary installs do not include the embedded source on disk.`,

	// cocoon plugin list
	"cmd_plugin_list_short": "List available plugins with their source (embedded / user / project)",
	"cmd_plugin_list_long": `cocoon plugin list — show every available plugin

The list combines the embedded catalog with optional user (` + "`~/.cocoon/plugins`" + `)
and project (` + "`<project>/.cocoon/plugins`" + `) overlays. Same-id directories are
not merged; the highest-priority layer wins (project > user > embedded). The
SOURCE column shows which layer each id is currently served from.`,
	"flag_plugin_list_source_usage": "only show this layer (%s, %s, %s)",

	// cocoon plugin show
	"cmd_plugin_show_short": "Print the resolved manifest for a single plugin",
	"cmd_plugin_show_long": `cocoon plugin show — print the resolved plugin manifest for <id>

Resolves <id> through the same project > user > embedded layered view as
` + "`cocoon plugin list`" + `, prints the metadata, install hints, apt and dnf
packages, the settings [plugins.options] takes with their defaults, and
the source layer it was read from.`,

	// cocoon plugin pin
	"cmd_plugin_pin_short": "Emit a [plugins].enable entry for your config file (stdout, or in-place with --write)",
	"cmd_plugin_pin_long": `cocoon plugin pin — emit an enable entry for [plugins].enable (and optionally [plugins.methods])

By default a ` + "`\"<id>=<ref>\"`" + ` array element is printed to stdout for
you to add to the [plugins].enable array in your config file. A bare version
(1.23.4) is written as an exact pin (<id>=1.23.4); pass "latest" to drop the
pin, and the element is written as "<id>" (the newest release). With --write
the entry is upserted in place (added, or the existing <id> element is
replaced); the rest of the file is preserved verbatim.

Versions are frozen to concrete releases — and per-arch SHA256 checksums
recorded — by ` + "`cocoon lock`" + ` into the lock file; checksums no longer
live in the config file.

Pass --method <name> for plugins that declare two or more entries under
[install.methods] in their plugin.toml — the pin then writes (or prints)
both: the ` + "`\"<id>=<ref>\"`" + ` enable entry and a
` + "`<id> = \"<method>\"`" + ` line for [plugins.methods].`,
	"flag_plugin_pin_method_usage": "install method name; only meaningful for plugins that declare [install.methods]. " +
		"When set, the command pins both [plugins.methods] and the [plugins].enable entry in a " +
		"single config-file read-write. When omitted, only the enable entry is updated " +
		"(the existing [plugins.methods] entry — or the plugin's default_method — stays in effect).",
	"flag_plugin_pin_write_usage": "upsert the enable entry in the config file (auto-discovered from cwd)",

	// cocoon plugin scaffold
	"cmd_plugin_scaffold_cmd_short": "Create a new <id>/ plugin directory " +
		"(default <workspace>/.cocoon/plugins; --plugins-dir overrides)",
	"cmd_plugin_scaffold_cmd_long": `cocoon plugin scaffold — create a new <id>/ directory under the project plugins overlay

By default the new directory is created under <workspace>/.cocoon/plugins/<id>/,
auto-discovered from the nearest config file. Pass --plugins-dir <path> to
override (the path is taken as-is, joined with <id>).

The new directory contains a plugin.toml declaring a single
[install.methods.<category>] entry and an install.<category>.sh skeleton
matching the chosen template — installer (curl|bash), binary (single
binary download), apt (apt repo / .deb), dnf (rpm repo / .rpm), or
archive (multi-file extract). With --with-install-user a second install_user.sh hook is
emitted (kept plugin-scoped, not per-method).`,
	"flag_plugin_scaffold_cmd_plugins_dir_usage":       "output directory (default: <workspace>/.cocoon/plugins, auto-discovered from the config file)",
	"flag_plugin_scaffold_cmd_name_usage":              `display name (e.g. "GitHub CLI")`,
	"flag_plugin_scaffold_cmd_description_usage":       "short description (no URL)",
	"flag_plugin_scaffold_cmd_url_usage":               "upstream URL (e.g. https://github.com/owner/repo)",
	"flag_plugin_scaffold_cmd_requires_root_usage":     "install script runs as root",
	"flag_plugin_scaffold_cmd_version_capable_usage":   "generate $PIN / $CHECKSUM_* boilerplate",
	"flag_plugin_scaffold_cmd_template_usage":          "install method category: installer | binary | apt | dnf | archive (catalog-canonical names — see " + methodNamesDocEN + ")",
	"flag_plugin_scaffold_cmd_with_install_user_usage": "also generate install_user.sh",
	"flag_plugin_scaffold_cmd_non_interactive_usage":   "skip interactive prompts; require all fields above",
	"flag_plugin_scaffold_cmd_force_usage":             "overwrite <plugins-dir>/<id>/ if it already exists",

	// cocoon self-update
	"cmd_sudo_password_short": "Set the password that password sudo asks for",
	"cmd_sudo_password_long": `cocoon sudo-password — set the password that password sudo asks for

Run it on the host, once: the password is the same for all your projects with
[container.sudo] mode = "password". Run it again to change the password; a
running container takes the new one when it is started again.

Asks for the password twice, without showing it, and saves only its hash
(bcrypt) in ~/.cocoon/sudo-password. When stdin is not a terminal, the first
line of stdin is the password.`,

	"cmd_self_update_short": "Replace this binary with the latest released version",
	"cmd_self_update_long": `cocoon self-update — replace the current binary with the latest release

Hits the GitHub Releases API for sukekyo26/cocoon, compares the
release tag against the build's compiled-in version string, and on
update downloads the matching cocoon-<os>-<arch> asset under SHA-256
verification before atomically replacing this executable.

Exit codes:
  0   already up to date, or replacement succeeded
  3   (only with --check-only) a newer version exists
  1   any other failure`,
	"flag_self_update_check_only_usage": "exit 0 if up to date, exit 3 if a newer release exists; never download",
	"flag_self_update_force_usage":      "reinstall even when the local binary is already the latest version",

	// cobra auto-generated `completion` subtree
	"cmd_completion_short": "Generate the autocompletion script for the specified shell",
	"cmd_completion_long": `Generate the autocompletion script for cocoon for the specified shell.
See each sub-command's help for details on how to use the generated script.
`,
	"cmd_completion_bash_short":       "Generate the autocompletion script for bash",
	"cmd_completion_zsh_short":        "Generate the autocompletion script for zsh",
	"cmd_completion_fish_short":       "Generate the autocompletion script for fish",
	"cmd_completion_powershell_short": "Generate the autocompletion script for powershell",
	"cmd_completion_bash_long": `Generate the autocompletion script for the bash shell.

This script depends on the 'bash-completion' package.
If it is not installed already, you can install it via your OS's package manager.

To load completions in your current shell session:

	source <(cocoon completion bash)

To load completions for every new session, execute once:

#### Linux:

	cocoon completion bash > /etc/bash_completion.d/cocoon

#### macOS:

	cocoon completion bash > $(brew --prefix)/etc/bash_completion.d/cocoon

You will need to start a new shell for this setup to take effect.
`,
	"cmd_completion_zsh_long": `Generate the autocompletion script for the zsh shell.

If shell completion is not already enabled in your environment you will need
to enable it.  You can execute the following once:

	echo "autoload -U compinit; compinit" >> ~/.zshrc

To load completions in your current shell session:

	source <(cocoon completion zsh)

To load completions for every new session, execute once:

#### Linux:

	cocoon completion zsh > "${fpath[1]}/_cocoon"

#### macOS:

	cocoon completion zsh > $(brew --prefix)/share/zsh/site-functions/_cocoon

You will need to start a new shell for this setup to take effect.
`,
	"cmd_completion_fish_long": `Generate the autocompletion script for the fish shell.

To load completions in your current shell session:

	cocoon completion fish | source

To load completions for every new session, execute once:

	cocoon completion fish > ~/.config/fish/completions/cocoon.fish

You will need to start a new shell for this setup to take effect.
`,
	"cmd_completion_powershell_long": `Generate the autocompletion script for powershell.

To load completions in your current shell session:

	cocoon completion powershell | Out-String | Invoke-Expression

To load completions for every new session, add the output of the above command
to your powershell profile.
`,
	"flag_completion_no_descriptions_usage": "disable completion descriptions",

	// cobra auto-registered `help` subcommand
	"cmd_help_subcommand_short": "Help about any command",
	"cmd_help_subcommand_long": `Help provides help for any command in the application.
Simply type %s help [path to command] for full details.`,
}

//nolint:revive // catalog tables are file-scoped by design.
var messagesJA_cliHelp = map[string]string{
	"help_template_full":  helpTemplateEN, // structure-only; no literal headers to translate
	"usage_template_full": usageTemplateJA,

	"flag_global_help_usage":    "%s のヘルプを表示",
	"flag_global_version_usage": "%s のバージョンを表示",

	// cocoon (root)
	"cmd_root_short": "プロジェクト連動のコンテナ ワークスペース生成ツール",
	"cmd_root_long": `cocoon — プロジェクト連動のコンテナ ワークスペース生成ツール

プロジェクトディレクトリで cocoon を実行すると設定ファイルを読み取り、
そのリポジトリ専用の Dev Container または docker-compose スタックを生成します。`,

	// cocoon version
	"cmd_version_short": "cocoon バイナリのバージョンを表示",

	// Hidden `<cmd> help` alias attached via clihelpers.AttachHelpAlias.
	"cmd_help_alias_short": "このコマンドの使い方を表示",

	// cocoon init
	"cmd_init_short": "カレントディレクトリに cocoon.toml を生成",
	"cmd_init_long": `cocoon init — カレントディレクトリに cocoon.toml を生成

プロジェクトに設定ファイルが既にある（ここか .cocoon/ の cocoon.toml）ときは
断り、--force ならそのファイルをその場で書き直します。ここと .cocoon/ の両方に
あるときは止まります。.cocoon という名前のディレクトリで実行すると、
プロジェクトルートはその親です。

対話実行時はサービス名・コンテナ内ユーザー名・ベースイメージ/バージョン・
マウント範囲・.devcontainer/devcontainer.json を生成するかどうか・
よく使うパッケージのカテゴリを順に質問します。
service_name と username にデフォルトは無く、必ず入力してください。
cocoon は cwd のディレクトリ名やホストの $USER を、コミットされ得る
ファイルに自動で焼き込みません。

対話フローは各質問を 1 画面ずつ表示します。service-name / username の
空入力は送信時に拒否されます。shift+tab で前の質問へ戻ることは
できません（前の回答を直すには cocoon init を再実行してください）。
各プロンプトを独立フォームにしているのは、huh の multi-Group +
OptionsFunc 組み合わせで発生する viewport サイジング起因のカーソル
固定問題を回避するためです。

CI など非対話実行では --yes に加えて --service-name / --username
（--yes 指定時は両方必須）と必要に応じて --image / --image-version /
--shell / --mount-root / --dir / --devcontainer / --package-categories /
--plugins / --alias-bundles を渡します。`,
	"flag_init_yes_usage":           "任意プロンプトをスキップ（--service-name と --username が必須になります）",
	"flag_init_service_name_usage":  "Compose サービス名（--yes 指定時は必須）",
	"flag_init_username_usage":      "コンテナ内ユーザー名（--yes 指定時は必須）",
	"flag_init_image_usage":         "ベースイメージ: %s",
	"flag_init_image_version_usage": "ベースイメージのタグ（正しい形式の Docker タグ。amazonlinux は 2023 か日付つきの 2023.* だけ。--image も併せて指定が必要）",
	"flag_init_shell_usage":         "コンテナのログインシェル: %s（既定: bash）",
	"flag_init_mount_root_usage":    `マウント範囲: "."（プロジェクトルート、既定）/ ".."（親）/ より深い ".." 連結（例 "../.."）`,
	"flag_init_dir_usage":           `/home/<user>/ 配下のコンテナ作業ディレクトリ親（既定 "workspace"。"work/myproject" のように "/" 区切りでネスト可）`,
	"flag_init_devcontainer_usage":  ".devcontainer/devcontainer.json を生成。--devcontainer=false で生成しない（省くと問う。--yes では生成する）",
	"flag_init_certificates_usage":  "~/.cocoon/certs/ からの [certificates] 自動取り込み。--certificates=false で取り込まない（省くと問う。--yes では取り込まない）",
	"flag_init_sudo_usage":          "コンテナ内 sudo の方針 — %s のいずれか。nopasswd: パスワード不要 sudo（既定）/ password: cocoon sudo-password で決めたパスワードを要求/ none: no_new_privileges = true（sudo 無効化）",
	"flag_init_image_path_fix_usage": "言語イメージの PATH / インストール先自動設定。--image-path-fix=false で設定しない" +
		"（--image=node|python|golang|rust が必須。省くと問う。--yes では設定する）",
	"flag_init_package_categories_usage": "カンマ区切りのパッケージカテゴリ ID（複数選択プロンプトをスキップ）",
	"flag_init_plugins_usage":            "有効化するプラグイン ID のカンマ区切り（プラグイン複数選択プロンプトをスキップ）",
	"flag_init_plugin_versions_usage": "version_capable プラグイン向けの <id>=<ref> ピンをカンマ区切りで指定" +
		"（各 <id> は --plugins にも含めること。<ref> は版、または固定しないなら latest）",
	"flag_init_plugin_methods_usage": "複数の [install.methods] を持つプラグイン向けの <id>=<method> 選択をカンマ区切りで指定" +
		"（各 <id> は --plugins にも含めること。<method> は宣言済みで、そのイメージで使えるキーであること）",
	"flag_init_alias_bundles_usage": "シェルエイリアス bundle ID のカンマ区切り" +
		"（bundles 複数選択プロンプトをスキップ。例: git,ls）",
	"flag_init_ports_usage": "docker-compose の short-form ポートマッピングをカンマ区切りで指定 — " +
		"[HOST_IP:][HOST:]CONTAINER[/PROTOCOL]。数値レンジ (N-M) と tcp|udp 可" +
		"（例: 3000,3000-3005,8000:8000,127.0.0.1:5432:5432/tcp,6060:6060/udp）。ports プロンプトをスキップ",
	"flag_init_force_usage": "既存の設定ファイル（cocoon.toml か .cocoon/cocoon.toml）をその場で上書きし、イメージの補正が書く skel のファイル（例: .cocoon/skel/npmrc）も上書き",

	// cocoon gen
	"cmd_gen_short": "設定ファイルから .devcontainer/ の成果物を生成",
	"cmd_gen_long": `cocoon gen — .devcontainer/{Dockerfile, docker-compose.yml, devcontainer.json} を生成

カレントディレクトリから親方向に cocoon.toml を探索し（.git 境界または $HOME で停止）、
レイヤー化されたプラグインカタログ（embedded < user < project）を組み立てて、
生成物を .devcontainer/ 配下に書き出します。プラグインの install スクリプトは
.devcontainer/plugins/ に書き、生成する Dockerfile がそれをマウントするので、
ビルドにプロジェクトツリー外の外部コンテキストは不要です。無効にした
プラグインのスクリプトは削除します。[workspace] に plugin_scripts = "inline" と
書くと、スクリプトを Dockerfile 自体に書きます。

cocoon.lock があるときは、設定ファイルと一致していなければなりません
（cocoon lock --check と同じ検査）。一致しなければ gen は止まり、何も書きません。
cocoon lock を走らせてから gen し直してください。

生成後はコンテナを自分で起動してください:

  ./.devcontainer/manage.sh up

…または VS Code でプロジェクトを開き「Reopen in Container」を選びます。`,
	"flag_gen_config_usage": "設定ファイルのパス（既定: cwd から探索）",
	"flag_gen_output_usage": "生成物の出力先プロジェクトルート（既定: 設定ファイルのあるディレクトリ。それが .cocoon なら 1 つ上）",
	"flag_gen_locked_usage": `lock ファイルが無いときや、版を固定していないプラグインに lock ファイルの記録が無いときにも失敗（再現性 CI 用）`,
	"flag_gen_check_usage":  "何も書かず、.devcontainer/ が gen の書く内容と違えば終了コード 3（CI 用）",

	// cocoon lock
	"cmd_lock_short": "プラグインのバージョンを解決し lock ファイルを書き出して再現性を確保",
	"cmd_lock_long": `cocoon lock — 有効な version_capable プラグインの制約を、ネットワーク越しに
具体バージョン（と arch ごとの SHA256 checksum）へ解決し、設定ファイルの隣に
lock ファイル（既定 cocoon.lock、[lockfile].name で上書き可）を書き出します。` + "`cocoon gen`" + ` はこの lock をオフラインで消費し、
生成される .devcontainer/ を再現可能にします。

版を固定していないプラグインは最新リリース（[lockfile].min_release_age_days を設定したときは、公開から
その日数が経った中で最新のもの）へ凍結され、固定した版（"<id>=x.y.z"）はそのまま
checksum を記録します。[version.source] を持たないプラグイン（例: aws-cli）は
exact バージョンへの pin が必要です。再実行はべき等で、既にロック済みのエントリは
--upgrade を付けない限りネットワークアクセスなしで再利用されます。プラグインの id を書くと
（--upgrade go uv）、それだけを上げます。版を固定した物と、lock ファイルに記録しない物は、
警告してそのままにします。

--download を付けない限り、プラグインのファイルは落としません。付けないと、その版の
SHA-256 を上流が公開していないプラグインは検証なしのまま lock し、警告を出します。
付けると、ファイルを 1 回だけ落とし、計算した SHA-256 を記録します。`,
	"flag_lock_config_usage":   "設定ファイルのパス（既定: cwd から探索）",
	"flag_lock_check_usage":    "解決せずに lock ファイルが設定ファイルと一致するか検証（無いか違えば終了コード 3・CI 用）",
	"flag_lock_upgrade_usage":  `既にロック済みでも版を固定していないプラグインを再解決。id を書けばそれだけ（固定した版は不変）`,
	"flag_lock_download_usage": "上流が SHA-256 を公開していないプラグインを落とし、計算して記録（まだ記録の無いものだけ）",

	// cocoon gen workspace
	"cmd_gen_workspace_short": "設定ファイルから <name>.code-workspace をプロジェクトルートに生成",
	"cmd_gen_workspace_long": `cocoon gen workspace — VS Code の .code-workspace ファイルを生成

設定ファイルの [code_workspace] を読み取り、<name>.code-workspace を
プロジェクトルート（.devcontainer/ 配下ではない）に書き出します。
folders[].path は "~" 展開され、.code-workspace の書き出し先ディレクトリ
（既定でプロジェクトルート、--output 指定時はそのディレクトリ）を
基準に相対化されるため、"~/.claude" のようなエントリは VS Code が
その場所から辿れる相対パスに解決されます。

設定ファイルを編集せずに一時的なフォルダを追加したい場合は --folder を使います。
フラグ指定エントリは宣言済みの [code_workspace].folders の後ろに追記されます。
フォルダ名は解決されたパスの basename から自動導出されますが、
--folder "<path>=<name>" で上書きできます（例: --folder ~/.claude=Claude）。

例:

  cocoon gen workspace
  cocoon gen workspace --folder ~/.config/nvim
  cocoon gen workspace --folder ~/.claude=Claude --name my-stack`,
	"flag_gen_workspace_config_usage": "設定ファイルのパス（既定: cwd から探索）",
	"flag_gen_workspace_output_usage": "出力先（既定: 設定ファイルのあるディレクトリ。それが .cocoon なら 1 つ上）",
	"flag_gen_workspace_name_usage": "出力ファイルの basename（拡張子なし）" +
		"（既定: [code_workspace].name もしくはプロジェクトディレクトリの basename）",
	"flag_gen_workspace_folder_usage": `[code_workspace].folders の後ろに追加するフォルダ。` +
		`"<path>=<name>" 形式で自動導出名を上書き可`,

	// cocoon plugin (parent)
	"cmd_plugin_short": "cocoon プラグインを参照・作成 (list / show / pin / scaffold)",
	"cmd_plugin_long": `cocoon plugin — cocoon プラグインの参照・作成

サブコマンド:
  list       レイヤービュー (project > user > embedded) で参照可能な全プラグインを表示
  show       単一プラグイン ID の解決済みマニフェストを表示
  pin        [plugins].enable エントリを出力
  scaffold   テンプレートから新しい <id>/ ディレクトリを作成

プラグインを使うには設定ファイルの [plugins].enable に id を追加します。
組み込みカタログは自動で読み込まれます。組み込みプラグインをカスタマイズしたい
場合は "cocoon plugin scaffold <new-id>" で新しい ID を作って中身を書き換える
のが想定フローです。cocoon ソースリポジトリの clone（または展開済みのソース
tarball）を持っている場合、internal/plugin/catalog/<id>/ から
~/.cocoon/plugins/<id>/ にコピーする近道もありますが、単一バイナリ配布版には
組み込みソースは同梱されていません。`,

	// cocoon plugin list
	"cmd_plugin_list_short": "利用可能なプラグインとその source (embedded / user / project) を表示",
	"cmd_plugin_list_long": `cocoon plugin list — 利用可能なプラグインを一覧表示

組み込みカタログに加えて、任意のユーザーオーバーレイ (` + "`~/.cocoon/plugins`" + `) と
プロジェクトオーバーレイ (` + "`<project>/.cocoon/plugins`" + `) を統合した一覧を表示します。
同じ id のディレクトリはマージされず、最も優先度の高いレイヤーが採用されます
(project > user > embedded)。SOURCE 列は各 id が現在どのレイヤーから読まれているか
を示します。`,
	"flag_plugin_list_source_usage": "指定したレイヤーのみ表示 (%s / %s / %s)",

	// cocoon plugin show
	"cmd_plugin_show_short": "単一プラグインの解決済みマニフェストを表示",
	"cmd_plugin_show_long": `cocoon plugin show — <id> の解決済みプラグインマニフェストを表示

` + "`cocoon plugin list`" + ` と同じ project > user > embedded のレイヤービューで
<id> を解決し、メタデータ / インストールヒント / apt と dnf のパッケージ /
[plugins.options] に書ける設定と既定値 / 読み込み元の source レイヤーを表示します。`,

	// cocoon plugin pin
	"cmd_plugin_pin_short": "設定ファイル向けの [plugins].enable エントリを出力 (stdout、または --write で in-place)",
	"cmd_plugin_pin_long": `cocoon plugin pin — [plugins].enable エントリ (および任意で [plugins.methods]) を出力

既定では ` + "`\"<id>=<ref>\"`" + ` という配列要素が stdout に出力されるので、
設定ファイルの [plugins].enable 配列に追加してください。素のバージョン
(1.23.4) は exact pin (<id>=1.23.4) として書かれ、"latest" を渡すと固定を外して
"<id>" と書かれます (最新リリース)。--write を付けると in-place で upsert
されます (新規追加、または既存の <id> 要素を置換)。ファイルの残りは verbatim で保持されます。

バージョンの具体リリースへの凍結と arch ごとの SHA256 checksum の記録は
` + "`cocoon lock`" + ` が lock ファイルに対して行います。checksum はもう
設定ファイルには置きません。

plugin.toml の [install.methods] に複数エントリを宣言しているプラグインには
--method <name> を指定します。pin はその場合に ` + "`\"<id>=<ref>\"`" + ` の
enable エントリと ` + "`<id> = \"<method>\"`" + ` 行（[plugins.methods] 向け）の
両方をまとめて書き出します(または出力します)。`,
	"flag_plugin_pin_method_usage": "install メソッド名。[install.methods] を宣言したプラグインのみ意味を持ちます。" +
		"指定すると単一の設定ファイル読み書きで [plugins.methods] と [plugins].enable エントリの両方を pin します。" +
		"省略時は enable エントリのみ更新されます " +
		"（既存の [plugins.methods] エントリ、またはプラグインの default_method が引き続き有効）。",
	"flag_plugin_pin_write_usage": "設定ファイルの enable エントリを upsert（cwd から自動探索）",

	// cocoon plugin scaffold
	"cmd_plugin_scaffold_cmd_short": "新しい <id>/ プラグインディレクトリを作成 " +
		"(既定: <workspace>/.cocoon/plugins、--plugins-dir で上書き)",
	"cmd_plugin_scaffold_cmd_long": `cocoon plugin scaffold — プロジェクトのプラグインオーバーレイ配下に新しい <id>/ ディレクトリを作成

既定では <workspace>/.cocoon/plugins/<id>/ 配下に新規ディレクトリが作られます
（最寄りの設定ファイルから自動探索）。--plugins-dir <path> で上書きすると、
パスはそのまま採用され <id> が結合されます。

新規ディレクトリには [install.methods.<category>] エントリを 1 つ宣言した
plugin.toml と、選択テンプレートに合った install.<category>.sh スケルトンが
含まれます。テンプレートは installer (curl|bash) / binary (単一バイナリ DL) /
apt (apt repo / .deb) / dnf (rpm repo / .rpm) / archive (複数ファイル展開) のいずれかです。
--with-install-user を付けるとさらに install_user.sh フック (プラグイン
スコープ・メソッド非依存) も生成されます。`,
	"flag_plugin_scaffold_cmd_plugins_dir_usage":       "出力先ディレクトリ（既定: 設定ファイルから自動探索した <workspace>/.cocoon/plugins）",
	"flag_plugin_scaffold_cmd_name_usage":              `表示名（例: "GitHub CLI"）`,
	"flag_plugin_scaffold_cmd_description_usage":       "短い説明（URL は含めない）",
	"flag_plugin_scaffold_cmd_url_usage":               "上流の URL（例: https://github.com/owner/repo）",
	"flag_plugin_scaffold_cmd_requires_root_usage":     "install スクリプトを root で実行",
	"flag_plugin_scaffold_cmd_version_capable_usage":   "$PIN / $CHECKSUM_* の雛形を生成",
	"flag_plugin_scaffold_cmd_template_usage":          "install メソッドカテゴリ: installer | binary | apt | dnf | archive（カタログ正規名 — " + methodNamesDocJA + " を参照）",
	"flag_plugin_scaffold_cmd_with_install_user_usage": "install_user.sh も生成",
	"flag_plugin_scaffold_cmd_non_interactive_usage":   "対話プロンプトをスキップ（上記フィールドの指定が必須）",
	"flag_plugin_scaffold_cmd_force_usage":             "<plugins-dir>/<id>/ が既に存在しても上書き",

	// cocoon self-update
	"cmd_sudo_password_short": "password sudo で使うパスワードを決める",
	"cmd_sudo_password_long": `cocoon sudo-password — password sudo で使うパスワードを決める

ホストで 1 回実行します。[container.sudo] mode = "password" の全プロジェクトで
共通のパスワードです。変えるときも同じコマンドを実行します。起動中のコンテナには、
起動し直すと効きます。

パスワードを 2 回聞き（画面には出しません）、~/.cocoon/sudo-password にハッシュ
（bcrypt）だけを保存します。標準入力が端末でなければ、その 1 行目をパスワードとして
読みます。`,

	"cmd_self_update_short": "このバイナリを最新リリースで置き換える",
	"cmd_self_update_long": `cocoon self-update — 現在のバイナリを最新リリースで置き換える

sukekyo26/cocoon の GitHub Releases API に問い合わせ、リリースタグと
ビルドに焼き込まれたバージョン文字列を比較します。更新がある場合は
cocoon-<os>-<arch> アセットを SHA-256 検証付きでダウンロードし、
このバイナリをアトミックに置き換えます。

終了コード:
  0   既に最新、または置換成功
  3   (--check-only 時のみ) より新しいバージョンが存在
  1   その他の失敗`,
	"flag_self_update_check_only_usage": "最新なら exit 0、新しいリリースがあれば exit 3。ダウンロードはしない",
	"flag_self_update_force_usage":      "ローカルが最新でも再インストール",

	// cobra auto-generated `completion` subtree
	"cmd_completion_short": "指定したシェル向けの補完スクリプトを生成",
	"cmd_completion_long": `指定したシェル向けの cocoon 補完スクリプトを生成します。
生成スクリプトの使い方は各サブコマンドのヘルプを参照してください。
`,
	"cmd_completion_bash_short":       "bash 向けの補完スクリプトを生成",
	"cmd_completion_zsh_short":        "zsh 向けの補完スクリプトを生成",
	"cmd_completion_fish_short":       "fish 向けの補完スクリプトを生成",
	"cmd_completion_powershell_short": "powershell 向けの補完スクリプトを生成",
	"cmd_completion_bash_long": `bash 向けの補完スクリプトを生成します。

このスクリプトは 'bash-completion' パッケージを使います。
まだ入っていなければ、OS のパッケージマネージャーで入れてください。

今のシェルのセッションで補完を読み込むには:

	source <(cocoon completion bash)

新しいセッションでも毎回読み込むには、一度だけ次を実行します:

#### Linux:

	cocoon completion bash > /etc/bash_completion.d/cocoon

#### macOS:

	cocoon completion bash > $(brew --prefix)/etc/bash_completion.d/cocoon

設定を反映するには、新しいシェルを起動してください。
`,
	"cmd_completion_zsh_long": `zsh 向けの補完スクリプトを生成します。

シェルの補完がまだ有効になっていなければ、有効にする必要があります。
一度だけ次を実行します:

	echo "autoload -U compinit; compinit" >> ~/.zshrc

今のシェルのセッションで補完を読み込むには:

	source <(cocoon completion zsh)

新しいセッションでも毎回読み込むには、一度だけ次を実行します:

#### Linux:

	cocoon completion zsh > "${fpath[1]}/_cocoon"

#### macOS:

	cocoon completion zsh > $(brew --prefix)/share/zsh/site-functions/_cocoon

設定を反映するには、新しいシェルを起動してください。
`,
	"cmd_completion_fish_long": `fish 向けの補完スクリプトを生成します。

今のシェルのセッションで補完を読み込むには:

	cocoon completion fish | source

新しいセッションでも毎回読み込むには、一度だけ次を実行します:

	cocoon completion fish > ~/.config/fish/completions/cocoon.fish

設定を反映するには、新しいシェルを起動してください。
`,
	"cmd_completion_powershell_long": `powershell 向けの補完スクリプトを生成します。

今のシェルのセッションで補完を読み込むには:

	cocoon completion powershell | Out-String | Invoke-Expression

新しいセッションでも毎回読み込むには、上のコマンドの出力を
powershell のプロファイルに追加してください。
`,
	"flag_completion_no_descriptions_usage": "補完候補の説明を出さない",

	// cobra auto-registered `help` subcommand
	"cmd_help_subcommand_short": "任意のコマンドのヘルプを表示",
	"cmd_help_subcommand_long": `アプリケーション内の任意のコマンドのヘルプを表示します。
詳細を見るには %s help [コマンドパス] と入力してください。`,
}
