package i18n

func init() {
	register(LangEN, messagesENInit)
	register(LangJA, messagesJAInit)
}

// messagesENInit holds prompt / status strings emitted by `cocoon init`
// and `cocoon gen`. Keys are deliberately scoped with `init_` / `gen_`
// prefixes so they do not collide with the legacy `setup_*` table.
//
//nolint:gosec // G101 false positive on sudo-password message values.
var messagesENInit = map[string]string{
	// init prompts
	"init_prompt_service_name":         "Service name",
	"init_desc_service_name":           "Compose service name (e.g. \"my-api\").",
	"init_err_service_name_fmt":        "must be 2 or more characters, starting with a lowercase letter; only lowercase letters, digits, _ and - allowed",
	"init_prompt_username":             "Username",
	"init_desc_username":               "In-container user account (e.g. \"dev\").",
	"init_err_username_fmt":            "must start with a lowercase letter or _; only lowercase letters, digits, _ and - allowed",
	"init_err_required":                "required — please enter a value",
	"init_prompt_image":                "Base image",
	"init_desc_image":                  "Container base image (DockerHub canonical name). Pick ubuntu/debian/amazonlinux for plain Linux, or a language-runtime image (node, python, golang, rust) to skip installing it. Picking node, golang, or rust disables the matching cocoon plugin to prevent double-install.",
	"init_prompt_image_version_static": "Image version",
	"init_desc_image_version_static":   "Pick from the list with the arrow keys, or move to \"Other (manual input)\" and type a tag (e.g. 1.26-bookworm). Any well-formed tag the upstream registry publishes is accepted; for amazonlinux, only 2023 and its dated tags (2023.*). Rules: first character is a letter, digit, or underscore; trailing characters add `.` and `-`; no slash, no colon.",
	"init_option_other_manual_input":   "Other (manual input)",
	"init_err_image_version_fmt":       "must be a plain Docker tag — first character alnum or underscore; trailing characters may add `.` and `-`; no slash or colon",
	"init_prompt_shell":                "Login shell",
	"init_desc_shell":                  "Container login shell. bash is the cocoon default.",
	"init_prompt_mount_root":           "Mount range",
	"init_desc_mount_root":             "How much of your filesystem should be visible inside the container? Pick Custom to reach an ancestor more than one level up.",
	"init_option_mount_cwd":            "Just this project (.)",
	"init_option_mount_parent":         "Parent directory — sibling repos visible (..)",
	"init_option_mount_custom":         "Custom — type a `..` chain (e.g. ../..)",
	"init_prompt_mount_root_custom":    "Mount range — how many levels up?",
	"init_desc_mount_root_custom":      "Type a chain of `..` segments to mount an ancestor N levels above this project (e.g. \"../..\" = grandparent, \"../../..\" = three levels up). Only \".\" or a pure `..` chain is accepted.",
	"init_err_mount_root_fmt":          "mount_root must be \".\" or a chain of \"..\" segments (e.g. \"..\", \"../..\")",
	"init_prompt_dir":                  "Container workdir name (under /home/<user>/, leave blank for \"workspace\")",
	"init_desc_dir":                    "Where the project lands inside the container as /home/<user>/<dir>[/<service>]. Default \"workspace\". Slashes allowed for nested paths (e.g. \"work/myproject\"). Useful when a tool like AWS SAM expects the in-container path to mirror a specific host layout.",
	"init_err_dir_fmt":                 "must be one or more path segments of [A-Za-z0-9._+-] joined by `/` — no leading/trailing slash, no `.`/`..` segments",
	"init_prompt_devcontainer":         "Generate .devcontainer/devcontainer.json for VS Code Dev Containers?",
	"init_desc_devcontainer":           "Says yes if you ever open this repo in VS Code Dev Containers; harmless otherwise.",
	"init_prompt_certificates":         "Bake user TLS certificates from ~/.cocoon/certs/ into the container image?",
	"init_desc_certificates":           "Enable when your build must trust a private CA inside the container (a TLS-intercepting proxy, a self-signed CA, etc.). When off, no cert wiring lands in the generated artifacts.",
	"init_prompt_sudo":                 "How should sudo work inside the container?",
	"init_desc_sudo":                   "nopasswd: passwordless sudo (default). password: sudo asks for a password, the same one for all your projects. The host keeps only its hash, in ~/.cocoon/sudo-password; without that file the container is not started. It stops accidental sudo, not code in the container. none: sets no_new_privileges = true so a compromised process cannot escalate via sudo (get root from the host with `docker exec -u root`). Pick none when running untrusted code or AI agents.",
	"init_option_sudo_nopasswd":        "Passwordless sudo (default)",
	"init_option_sudo_password":        "Password sudo (one password for all your projects)",
	"init_option_sudo_none":            "No sudo (no_new_privileges = true)",
	"init_prompt_image_path_fix_title": "Auto-configure user-local install prefix for %s?",
	"init_desc_image_path_fix":         "Adds the following to cocoon.toml so user-local installs land somewhere writable, are on PATH, and survive `docker compose down && up --build`:\n\n%s\n\nLets the container user run %s without hitting the default-image failure (permission denied on root-owned prefixes, or the installed binary not being on PATH) and keeps the installed binaries across container rebuilds via named volumes. Skip if you never install user-local tools with this runtime.",
	"init_confirm_yes":                 "Yes",
	"init_confirm_no":                  "No",
	"init_prompt_package_categories":   "Select common %s packages to install",
	"init_desc_package_categories":     "Pre-checked categories are installed by default; uncheck what you do not need.",
	"init_prompt_plugins":              "Select plugins to enable",
	"init_desc_plugins":                "Space toggles, Enter confirms.",
	"init_err_plugin_load_fmt":         "load plugin catalog: %s",
	"init_prompt_plugin_version":       "%s version",
	"init_desc_plugin_version":         "LATEST = newest at build time. Pick Other to pin (e.g. 1.23.4). cocoon does NOT verify the pin exists — confirm via the URL below.",
	"init_err_plugin_pin_fmt":          "must be a plain version pin — first character alnum or underscore; trailing characters may add `.` and `-`; no slash or colon",
	"init_prompt_plugin_method":        "%s install method",
	"init_desc_plugin_method":          "This plugin declares more than one install method (e.g. official installer vs. direct binary). Pick the one that fits your environment — the choice is saved to [plugins.methods] in cocoon.toml.",
	"init_prompt_alias_bundles":        "Select shell alias bundles",
	"init_desc_alias_bundles":          "Pre-canned alias sets merged into [container.shell].aliases. All start unchecked — opt in only what you want.",
	"init_prompt_ports":                "Port forwards (comma-separated; leave blank to skip)",
	"init_desc_ports":                  "docker-compose short form: e.g. 3000 | 8000:8000 | 127.0.0.1:5432:5432/tcp | 3000-3005:3000-3005 | 6060:6060/udp. Press Enter with no input to defer (the commented [ports] template stays for later opt-in).",
	"init_err_port_invalid_fmt":        "%q is not a valid port short form (examples: 3000, 8000:8000, 127.0.0.1:8001:8001, 3000-3005:3000-3005, 6060:6060/udp; ports must be in [1, 65535])",
	// cocoon.toml inline comments (rendered into the generated file)
	"init_toml_header": "# cocoon.toml — cocoon configuration (generated by `cocoon init`)\n# Edit freely; re-run `cocoon gen` to regenerate .devcontainer/.\n",
	"init_toml_section_workspace": "# [workspace] — generation-wide knobs.\n" +
		"#   mount_root: how much of your filesystem to expose. \".\" = the project root only, \"..\" = parent (siblings visible), \"../..\" = further ancestors.\n" +
		"#   dir: in-container workdir parent under /home/<user>/. Default \"workspace\"; slashes allowed for nested paths.\n" +
		"#   devcontainer: emit .devcontainer/devcontainer.json for VS Code Reopen-in-Container.",
	"init_toml_section_container": "# [container] — image identity.\n" +
		"#   service_name: docker-compose `services:` <key>. Used by `docker compose exec <name>`.\n" +
		"#   username / image / image_version: in-container account and FROM <image>:<image_version>.\n" +
		"#   image candidates (DockerHub canonical names): %s.",
	"init_toml_section_container_shell": "# [container.shell] — login shell + per-shell rc injection.\n" +
		"#   default: bash | zsh. The generator picks ~/.bashrc / ~/.zshrc.\n" +
		"#   aliases / env: appended to the rc file inside the image at build time,\n" +
		"#   as alias k='v' and export K=V.\n" +
		"#   env values are expanded by the target shell when the rc is sourced, so $HOME / $PATH work\n" +
		"#   (e.g. NPM_CONFIG_PREFIX = \"$HOME/.local\"). $(cmd) command substitution works too.\n" +
		"#   For a literal $, the value passed to the generator must contain \\$ — in TOML\n" +
		"#   that's a basic string \"\\\\$RAW\" or a literal string '\\$RAW'.\n" +
		"#   Alias bodies stay literal until the alias is invoked.\n" +
		"#\n" +
		"# env example (uncomment + edit):\n" +
		"#   env = { EDITOR = \"vim\", PAGER = \"less -R\" }\n" +
		"#   Note: this inline form and a [container.shell.env] subsection (which `cocoon init`\n" +
		"#   auto-adds for language base images) both define the same `env` key, so TOML rejects\n" +
		"#   mixing them. Pick one form and append every key under that one block.\n" +
		"# Caveats:\n" +
		"#   - EDITOR=vim / nano needs the `text-editors` package category enabled.\n" +
		"#   - EDITOR=code only works when launched from VS Code Dev Containers (the `code` shim is\n" +
		"#     injected by VS Code, not by cocoon).\n" +
		"#   - PAGER=less / less -R needs the `utilities` package category (less is not in cocoon's minimal base).",
	"init_toml_comment_image_path_fix_added":           "# Added by `cocoon init` so the container user can install user-local tools on the %s image.",
	"init_toml_comment_image_path_fix_removal":         "# Removing this restores the default-image failure for `%s` (permission denied on root-owned prefixes, or the installed binary not being on PATH).",
	"init_toml_comment_image_path_fix_container_env":   "# Added by `cocoon init` so scripts, `bash -c` and `docker exec` find the same tools; appended so root's PATH keeps the system dirs first (the interactive shell gets them first from [container.shell.env] above).",
	"init_toml_comment_image_path_fix_install_root":    "# %s sends `%s` to the user's home from every shell. Root sees it too: run as root, it leaves root-owned files in %[3]s, and the user's next install there fails with permission denied; fix that with `sudo chown -R \"$(id -un)\": %[3]s`.",
	"init_toml_comment_image_path_fix_skel":            "# Added by `cocoon init`: %s (written under the project root) becomes the container user's ~/%s, so `%s` works from scripts, `bash -c` and `docker exec` too; root keeps the image's own setting.",
	"init_toml_comment_image_path_fix_coexist":         "# Append extra env keys under this subsection — the inline `env = { ... }` form under [container.shell] cannot coexist (TOML rejects two definitions of the same key).",
	"init_toml_comment_image_path_fix_volumes_added":   "# Added by `cocoon init` so the %s image persists `%s` results across `docker compose down && up --build`.",
	"init_toml_comment_image_path_fix_volumes_removal": "# Removing a line below loses `%s` results on the next container recreation; to delete the volume itself, run e.g. `./.devcontainer/manage.sh clean volumes` or `docker volume rm <name>`.",
	"init_toml_comment_image_path_fix_volumes_extra":   "# Append extra named volumes under this same [volumes] block — do not open a second [volumes] section (TOML rejects duplicate tables).",
	"init_toml_section_plugins": "# [plugins] — enable cocoon plugins (run `cocoon plugin list` for the catalog).\n" +
		"#   Pin a version inline in the enable array (e.g. \"go=1.23.4\"); an id without a version (\"node\") takes the newest, which `cocoon lock` freezes.",
	"init_toml_section_plugins_methods": "# [plugins.methods] — install method picked for plugins that declare multiple methods.\n" +
		"#   Plugins with a single declared method ignore this section.",
	"init_toml_section_apt": "# [apt] — extra apt packages installed on top of cocoon's minimal base + selected categories.\n" +
		"#   Re-run `cocoon init --force` to change category checkboxes, or edit this list directly.",
	"init_toml_section_dnf": "# [dnf] — extra dnf packages installed on top of cocoon's minimal base + selected categories.\n" +
		"#   Re-run `cocoon init --force` to change category checkboxes, or edit this list directly.",
	"init_toml_section_certificates": "# [certificates] — TLS certificate auto-bake from ~/.cocoon/certs/ on the host.\n" +
		"#   When enable = true the generators wire the host directory through to the build via\n" +
		"#   docker-compose's additional_contexts and the Dockerfile's RUN --mount=type=bind, so any\n" +
		"#   *.crt / *.cer files placed there land in the container's trust store at build time. Default off.",
	"init_toml_section_container_security_opt": "# [container.security_opt] — no_new_privileges blocks setuid privilege escalation.\n" +
		"#   Selected by `cocoon init --sudo none`. Note: this also disables sudo inside the running\n" +
		"#   container (the image grants passwordless sudo) — install everything at build time, and\n" +
		"#   get root from the host with `docker exec -u root` if needed. UID/GID remapping is\n" +
		"#   unaffected (the entrypoint runs as root before dropping privileges).",
	"init_toml_section_container_sudo": "# [container.sudo] — sudo password policy.\n" +
		"#   Selected by `cocoon init --sudo password`. Set the password on\n" +
		"#   the host with `cocoon sudo-password`, once for all your projects: it saves the hash in\n" +
		"#   ~/.cocoon/sudo-password, which the container reads each time it starts. Without one the\n" +
		"#   container is not started. Mutually exclusive with no_new_privileges above.",
	"init_toml_section_ports": "# [ports] — host ports forwarded into the container.\n" +
		"#   Short form: [HOST_IP:][HOST:]CONTAINER[/PROTOCOL]. Ranges (3000-3005:3000-3005), UDP, and IPv6 [::1] binds are accepted.",
	"init_toml_section_volumes": "# [volumes] — extra named volumes mapped under the container's home.\n" +
		"#   Persists state across container recreations. Format: <volume-name> = <path inside container>.",
	// init result + next steps
	"init_wrote":             "wrote %s",
	"init_next_header":       "Next steps:",
	"init_next_step_gen":     "  1. cocoon gen",
	"init_next_step_compose": "  2. %s up",
	"init_next_step_vscode":  `     (or open in VS Code → "Reopen in Container")`,
	// gen result + next steps
	"gen_wrote":               "wrote %s",
	"gen_wrote_scripts":       "wrote %s/ (%d files)",
	"gen_removed":             "removed %s",
	"gen_next_header":         "To start the container:",
	"gen_next_step_compose":   "  %s up",
	"gen_next_step_vscode":    `  (or open in VS Code → "Reopen in Container")`,
	"gen_next_step_manage":    "  %s -h    (clean up / rebuild this project's Docker resources)",
	"gen_rebuild_header":      "To apply a config change to a container you already started:",
	"gen_rebuild_compose":     "  %s build && %s up",
	"gen_rebuild_vscode":      `  (or in VS Code → "Rebuild Container")`,
	"gen_certs_dir_created":   "created host directory %s (used as the cocoon_user_certs build context)",
	"gen_certs_notice_header": "Host TLS certificates:",
	"gen_certs_notice_path":   "  Drop *.crt / *.cer files into ~/.cocoon/certs/ to bake corporate / private CAs into the container at build time.",
	"gen_certs_notice_team":   "  Team members who skip VS Code Dev Containers must run `mkdir -p ~/.cocoon/certs` once on their host (VS Code users get this auto-created via initializeCommand).",
	// gen home_files: host-side touch + notices
	"gen_home_file_touched":                 "created %s (empty, 0600) for [home_files] bind",
	"gen_home_files_notice_header":          "Host files for [home_files]:",
	"gen_home_files_notice_check":           "  Verify these files exist on the host before running `docker compose up`:",
	"gen_home_files_notice_item":            "    ~/%s",
	"gen_home_files_in_container_warning":   "WARNING: cocoon gen is running inside a container (/.dockerenv detected); [home_files] entries will be touched in this container's HOME, not the Docker host's. Run `cocoon gen` on the host before `docker compose up`.",
	"gen_sourceless_latest_warning":         "WARNING: plugin %q has no pinned version, and its latest version cannot be determined automatically, so `cocoon lock` cannot record it in %s; each build installs the newest version at that time. To make it reproducible, set a version in [plugins].enable (\"%s=<version>\") and run `cocoon lock` (or `cocoon gen --locked` to make this an error).",
	"gen_unlocked_latest_warning":           "WARNING: plugin %q has no pinned version and no %s entry; each build installs the newest version at that time. Run `cocoon lock` to record one (or `cocoon gen --locked` to make this an error).",
	"gen_docker_cli_without_socket_warning": "WARNING: the docker-cli plugin is enabled but [container].docker_socket is not enabled (unset or false); the in-container docker client has no daemon socket to reach, so `docker ...` will fail with \"cannot connect to the Docker daemon\". Add `docker_socket = true` under [container] in your config file, or remove the docker-cli plugin. Ignore this if the container talks to a remote DOCKER_HOST.",
	// the sudo password file (cocoon sudo-password, init, gen)
	"sudo_password_prompt":               "Password for sudo in your containers",
	"sudo_password_desc":                 "One password for all your projects that use password sudo. Only its hash is saved, in ~/.cocoon/sudo-password. Run `cocoon sudo-password` to change it.",
	"sudo_password_prompt_again":         "The same password again",
	"sudo_password_mismatch":             "The two passwords differ. Type both again.",
	"sudo_password_err_empty":            "the password must not be empty",
	"sudo_password_err_multiline":        "the password must be a single line (no newline, carriage return or NUL)",
	"sudo_password_err_too_long":         "the password is longer than 72 bytes, the most its hash can cover",
	"sudo_password_wrote":                "wrote the hash of the sudo password to %s",
	"sudo_password_restart":              "A running container keeps the old password until it is started again: close the VS Code window and reopen the project in the container, or run `docker compose -f .devcontainer/docker-compose.yml restart` in the project.",
	"sudo_password_in_container_warning": "WARNING: this is running inside a container, so %s is not the file your containers read. Run `cocoon sudo-password` on the host instead (Ctrl-C stops this).",
	"init_sudo_password_in_container":    "password sudo needs a password set on the host, and this is running inside a container. Run `cocoon sudo-password` on the host before you start the container (once for all your projects).",
	"init_sudo_password_kept":            "sudo will ask for the password you already set (%s). Run `cocoon sudo-password` to change it.",
	"init_sudo_password_needed":          "password sudo needs a password, and %s does not hold a usable one yet. Run `cocoon sudo-password` before you start the container (once for all your projects).",
	"gen_password_sudo_missing":          "WARNING: password sudo is enabled, but there is no password yet (%s). Run `cocoon sudo-password`; until then VS Code and manage.sh will not start the container.",
	"gen_password_sudo_not_hash":         "WARNING: password sudo is enabled, but %s does not hold the hash of a password. Do not write the password there yourself: run `cocoon sudo-password`, which replaces the file. Until then VS Code and manage.sh will not start the container.",
	"gen_password_sudo_unusable":         "WARNING: password sudo is enabled, but the container cannot use the sudo password file. %s",
	// gen workspace (.code-workspace generator)
	"gen_workspace_created":                   "created %s",
	"gen_workspace_edited":                    "changed the folders of %s",
	"gen_workspace_unchanged":                 "%s is unchanged",
	"gen_workspace_invalid_name":              "invalid name %q: use only letters, digits, \".\", \"_\" and \"-\" (not \".\" or \"..\" alone), and leave out .code-workspace",
	"gen_workspace_name_chars":                "Use only letters, digits, \".\", \"_\" and \"-\" (not \".\" or \"..\" alone), without .code-workspace at the end",
	"gen_workspace_prompt_name":               "File name (%s if left empty)",
	"gen_workspace_desc_name":                 "Without the extension .code-workspace. With the name of a file that is there, you change the folders of that file.",
	"gen_workspace_prompt_folders":            "Choose the folders to open with %s",
	"gen_workspace_desc_folders_project_only": "Only %s can be opened inside the container. The others are for VS Code on the host.",
	"gen_workspace_choose_one":                "Choose at least one folder",
	"gen_workspace_this_project":              "%s (this project)",
	"gen_workspace_holds_project":             "%s (holds this project)",
	"gen_workspace_folder_at":                 "%s (%s)",
	"gen_workspace_folder_missing":            "%s (%s, not found)",
	"code_workspace_syntax":                   "it cannot be read as JSON near line %d",
	"code_workspace_not_object":               "the outermost value is not { }",
	"code_workspace_folders_twice":            "it has \"folders\" twice",
	"code_workspace_folders_not_list":         "\"folders\" is not a list [ ]",
	"code_workspace_bad_folder":               "folder number %d in \"folders\" is not a { } with a \"path\" or a \"uri\" (each of them, and \"name\", a string)",
	"gen_workspace_next_header":               "Next steps:",
	"gen_workspace_next_step":                 "  Open in VS Code: code %s",
}

// messagesJAInit mirrors messagesENInit in Japanese. Untranslated keys
// (typically command-name examples like `cocoon gen`) intentionally keep
// the English form because the command name itself is not localized.
//
//nolint:gosec // G101 false positive on sudo-password message values.
var messagesJAInit = map[string]string{
	// init prompts
	"init_prompt_service_name":         "サービス名",
	"init_desc_service_name":           "Compose のサービス名 (例: \"my-api\")。",
	"init_err_service_name_fmt":        "2 文字以上で、英小文字で始め、英小文字・数字・_・- のみ使用可です",
	"init_prompt_username":             "ユーザー名",
	"init_desc_username":               "コンテナ内ユーザーのアカウント名 (例: \"dev\")。",
	"init_err_username_fmt":            "英小文字または _ で始め、英小文字・数字・_・- のみ使用可です",
	"init_err_required":                "必須項目です。値を入力してください",
	"init_prompt_image":                "ベースイメージ",
	"init_desc_image":                  "コンテナのベースイメージ (DockerHub の正式名称)。Linux のみなら ubuntu/debian/amazonlinux を、言語ランタイム入りなら node / python / golang / rust を選ぶと、それを入れる手間が省ける。node / golang / rust を選んだ場合は対応する cocoon プラグインが無効化される（二重インストール回避）。",
	"init_prompt_image_version_static": "イメージのバージョン",
	"init_option_other_manual_input":   "その他 (手動入力)",
	"init_err_image_version_fmt":       "Docker タグの形式である必要があります (先頭は英数字または `_`、2 文字目以降は `.` / `-` も可、スラッシュ・コロン禁止)",
	"init_desc_image_version_static":   "矢印キーで一覧から選ぶか、「その他 (手動入力)」に合わせてタグを入力します (例: 1.26-bookworm)。上流レジストリが公開している正しい形式のタグなら自由に入力可（amazonlinux は 2023 と日付つきの 2023.* だけ）。形式: 先頭は英数字または `_`、2 文字目以降は `.` / `-` も可、スラッシュ・コロン禁止。",
	"init_prompt_shell":                "ログインシェル",
	"init_desc_shell":                  "コンテナ内のログインシェル。bash が cocoon のデフォルト。",
	"init_prompt_mount_root":           "マウント範囲",
	"init_desc_mount_root":             "コンテナ内に見せるファイルシステムの範囲を選んでください。2 段以上上の祖先を見せたい場合は「カスタム」を選択。",
	"init_option_mount_cwd":            "このプロジェクトのみ (.)",
	"init_option_mount_parent":         "親ディレクトリ — 兄弟リポジトリも見える (..)",
	"init_option_mount_custom":         "カスタム — `..` チェーンを入力 (例: ../..)",
	"init_prompt_mount_root_custom":    "マウント範囲 — 何段上にしますか？",
	"init_desc_mount_root_custom":      "`..` を連結して、このプロジェクトから N 段上の祖先をマウントします (例: \"../..\" = 2 段上、\"../../..\" = 3 段上)。受け付けるのは \".\" か `..` のみの連結だけです。",
	"init_err_mount_root_fmt":          "mount_root は \".\" または \"..\" の連結 (例: \"..\", \"../..\") を指定してください",
	"init_prompt_dir":                  "コンテナ内 workdir 名 (/home/<user>/ 配下、空 Enter で \"workspace\")",
	"init_desc_dir":                    "プロジェクトがコンテナ内の /home/<user>/<dir>[/<service>] にマウントされます。デフォルトは \"workspace\"。スラッシュで多段階層も可 (例 \"work/myproject\")。AWS SAM などコンテナ内パスをホスト構成に合わせたいツール向け。",
	"init_err_dir_fmt":                 "[A-Za-z0-9._+-] の path セグメントを `/` で連結した形式である必要があります (先頭/末尾スラッシュ・`.`/`..` セグメント禁止)",
	"init_prompt_devcontainer":         ".devcontainer/devcontainer.json を VS Code Dev Containers 用に生成しますか？",
	"init_desc_devcontainer":           "VS Code Dev Containers で開く可能性があれば「はい」。そうでなくても害はありません。",
	"init_prompt_certificates":         "~/.cocoon/certs/ の TLS 証明書をコンテナイメージに取り込みますか？",
	"init_desc_certificates":           "build 中にプライベート CA（TLS インターセプトプロキシや自己署名 CA 等）を信頼させる必要がある場合に「はい」。off の場合は生成物に cert 関連の配線は一切乗りません。",
	"init_prompt_sudo":                 "コンテナ内の sudo をどうしますか？",
	"init_desc_sudo":                   "nopasswd: パスワード不要の sudo（既定）。password: sudo でパスワードを要求（全プロジェクトで共通）。ホストの ~/.cocoon/sudo-password に置くのはハッシュだけで、このファイルが無ければコンテナを起動しない。うっかり sudo を実行するのを防ぐ物で、コンテナの中のコードからは守れない。none: no_new_privileges = true を設定し、乗っ取られたプロセスが sudo で root へ昇格できないようにする（root はホストから `docker exec -u root`）。未信頼コードや AI エージェントを動かすなら none を選ぶ。",
	"init_option_sudo_nopasswd":        "パスワード不要 sudo（既定）",
	"init_option_sudo_password":        "パスワード必須 sudo（全プロジェクトで共通のパスワード）",
	"init_option_sudo_none":            "sudo 無効（no_new_privileges = true）",
	"init_prompt_image_path_fix_title": "%s イメージの user-local インストール先を自動設定しますか？",
	"init_desc_image_path_fix":         "cocoon.toml に以下を追加し、user-local インストール先を書き込み可能なパスに向け、bin ディレクトリを PATH に通し、`docker compose down && up --build` を跨いでも内容が保持されるようにします:\n\n%s\n\n`%s` を実行したときに発生するデフォルトの失敗（root 所有プレフィックスへの書き込み拒否、またはインストール済みバイナリが PATH 上にない）を回避し、インストール済みバイナリを named volume でコンテナ再生成を跨いで保持します。このランタイムで user-local ツールを入れない場合はスキップ。",
	"init_confirm_yes":                 "はい",
	"init_confirm_no":                  "いいえ",
	"init_prompt_package_categories":   "インストールする %s パッケージのカテゴリを選択",
	"init_desc_package_categories":     "プリチェック済みのカテゴリがデフォルトでインストールされます。不要なものはチェックを外してください。",
	"init_prompt_plugins":              "有効化するプラグインを選択",
	"init_desc_plugins":                "スペースでトグル、Enter で確定します。",
	"init_err_plugin_load_fmt":         "プラグインカタログの読み込みに失敗: %s",
	"init_prompt_plugin_version":       "%s のバージョン",
	"init_desc_plugin_version":         "LATEST はビルド時に最新版を取得。固定するなら「その他 (手動入力)」で入力 (例: 1.23.4)。実在検証はしないので下記 URL で確認を。",
	"init_err_plugin_pin_fmt":          "バージョン pin 形式である必要があります (先頭は英数字または `_`、2 文字目以降は `.` / `-` も可、スラッシュ・コロン禁止)",
	"init_prompt_plugin_method":        "%s のインストール方式",
	"init_desc_plugin_method":          "このプラグインは複数のインストール方式（例: 公式インストーラ / バイナリ直接ダウンロード）を提供しています。環境に合うものを 1 つ選択してください — 選択は cocoon.toml の [plugins.methods] に保存されます。",
	"init_prompt_alias_bundles":        "シェルエイリアスバンドルを選択",
	"init_desc_alias_bundles":          "プリセットの alias セットを [container.shell].aliases にマージします。初期チェックは全部 OFF — 欲しいものだけ選んでください。",
	"init_prompt_ports":                "ポートフォワード設定 (カンマ区切り、空 Enter でスキップ)",
	"init_desc_ports":                  "docker-compose の short form: 例 3000 | 8000:8000 | 127.0.0.1:5432:5432/tcp | 3000-3005:3000-3005 | 6060:6060/udp。何も入力せず Enter で見送り（後から有効化できるよう [ports] のコメント雛形は残ります）。",
	"init_err_port_invalid_fmt":        "%q はポート指定として無効です (例: 3000, 8000:8000, 127.0.0.1:8001:8001, 3000-3005:3000-3005, 6060:6060/udp。ポート番号は [1, 65535] の範囲)",
	// cocoon.toml inline comments (rendered into the generated file)
	"init_toml_header": "# cocoon.toml — cocoon 設定 (cocoon init で生成)\n# 自由に編集してください。cocoon gen で .devcontainer/ を再生成します。\n",
	"init_toml_section_workspace": "# [workspace] — 生成全体の挙動。\n" +
		"#   mount_root: コンテナへ見せるホスト範囲。\".\" = プロジェクトルートのみ、\"..\" = 親ディレクトリ（兄弟リポも見える）、\"../..\" = さらに上の祖先。\n" +
		"#   dir: コンテナ内 workdir の親 (/home/<user>/ 配下)。デフォルト \"workspace\"。スラッシュで多段階層も可。\n" +
		"#   devcontainer: VS Code Reopen-in-Container 用の devcontainer.json を生成するか。",
	"init_toml_section_container": "# [container] — イメージの素性。\n" +
		"#   service_name: docker-compose の `services:` <キー>。`docker compose exec <名前>` で使う。\n" +
		"#   username / image / image_version: コンテナ内ユーザー名と FROM <image>:<image_version>。\n" +
		"#   image 候補 (DockerHub 正式名称): %s。",
	"init_toml_section_container_shell": "# [container.shell] — ログインシェル + シェル別 rc 注入。\n" +
		"#   default: bash | zsh。生成系が ~/.bashrc / ~/.zshrc を選ぶ。\n" +
		"#   aliases / env: イメージビルド時に rc ファイルへ、alias k='v' と export K=V の形で追記される。\n" +
		"#   env の値は rc を source する時にシェルが展開する。$HOME / $PATH をそのまま書ける\n" +
		"#   (例: NPM_CONFIG_PREFIX = \"$HOME/.local\")。$(cmd) コマンド置換も使える。\n" +
		"#   リテラルの $ は値の中で \\$ にする — TOML では通常文字列 \"\\\\$RAW\"\n" +
		"#   かリテラル文字列 '\\$RAW' と書く。\n" +
		"#   alias の本文は呼び出し時まで展開されない。\n" +
		"#\n" +
		"# env の設定例（コメントアウトを外して編集）:\n" +
		"#   env = { EDITOR = \"vim\", PAGER = \"less -R\" }\n" +
		"#   注: このインライン形式と [container.shell.env] サブセクション（言語ベースイメージでは\n" +
		"#   `cocoon init` が自動追加することがある）は同じ env キーを定義するため、TOML としては\n" +
		"#   併用できない。どちらか片方の形式に統一し、全てのキーをその 1 ブロックに追記する。\n" +
		"# 注意:\n" +
		"#   - EDITOR=vim / nano はパッケージカテゴリ `text-editors` の有効化が前提。\n" +
		"#   - EDITOR=code は VS Code Dev Containers で開いたときのみ動く（`code` シムは\n" +
		"#     VS Code が注入するもので、cocoon は関与しない）。\n" +
		"#   - PAGER=less / less -R はパッケージカテゴリ `utilities` が前提（less は cocoon の最小ベースに含まれない）。",
	"init_toml_comment_image_path_fix_added":           "# %s イメージで user-local ツールを入れられるよう `cocoon init` が追加。",
	"init_toml_comment_image_path_fix_removal":         "# 削除すると `%s` がデフォルトイメージの失敗（root 所有プレフィックスへの書き込み拒否、または PATH に無いバイナリ）に戻ります。",
	"init_toml_comment_image_path_fix_container_env":   "# スクリプト・`bash -c`・`docker exec` でも同じツールが見つかるよう `cocoon init` が追加。root の PATH でシステムのディレクトリが先に残るよう後ろに足す（対話シェルでは上の [container.shell.env] で先頭に来る）。",
	"init_toml_comment_image_path_fix_install_root":    "# %s で、どのシェルからでも `%s` がユーザーのホームに入る。root にも効く：root で実行すると %[3]s に root の物が残り、ユーザーの次の install が permission denied になる。直すには `sudo chown -R \"$(id -un)\": %[3]s`。",
	"init_toml_comment_image_path_fix_skel":            "# `cocoon init` が追加。%s（プロジェクトルートからのパスに書いた）がコンテナのユーザーの ~/%s になり、スクリプト・`bash -c`・`docker exec` でも `%s` が動く。root はイメージの設定のまま。",
	"init_toml_comment_image_path_fix_coexist":         "# 追加 env はこのサブセクション内に書く（[container.shell] のインライン `env = { ... }` 形式とは併用不可。TOML が同一キーの二重定義を拒否するため）。",
	"init_toml_comment_image_path_fix_volumes_added":   "# `cocoon init` が追加。%s イメージで `docker compose down && up --build` を跨いでも `%s` の結果が消えないようにする。",
	"init_toml_comment_image_path_fix_volumes_removal": "# 行を削除すると、コンテナ再生成時に `%s` の結果が失われる（named volume 自体を消すには `./.devcontainer/manage.sh clean volumes` または `docker volume rm <name>` 等）。",
	"init_toml_comment_image_path_fix_volumes_extra":   "# 追加の named volume はこの同じ [volumes] ブロックに追記する（2 つ目の [volumes] セクションを開かない。TOML が同一テーブルの二重定義を拒否するため）。",
	"init_toml_section_plugins": "# [plugins] — cocoon プラグインの有効化（一覧は `cocoon plugin list`）。\n" +
		"#   再現性が必要なら enable 配列にバージョンをインライン指定（例 \"go=1.23.4\"）。版を書かない id（\"node\"）は最新を使い、`cocoon lock` が凍結。",
	"init_toml_section_plugins_methods": "# [plugins.methods] — 複数のインストール方式を提供するプラグインに対する選択。\n" +
		"#   方式を 1 つしか持たないプラグインはこのセクションを無視。",
	"init_toml_section_dnf": "# [dnf] — cocoon の最小ベース + 選択カテゴリに追加する dnf パッケージ。\n" +
		"#   カテゴリのチェックを変えるなら `cocoon init --force` を再実行、または直接このリストを編集。",
	"init_toml_section_certificates": "# [certificates] — ホスト側 ~/.cocoon/certs/ の TLS 証明書をコンテナイメージに自動取り込み (opt-in)。\n" +
		"#   enable = true のときジェネレータが docker-compose の additional_contexts と Dockerfile の\n" +
		"#   RUN --mount=type=bind を配線し、ホスト側 *.crt / *.cer が build 時にトラストストアへマージされる。\n" +
		"#   デフォルト off。",
	"init_toml_section_container_security_opt": "# [container.security_opt] — no_new_privileges は setuid 権限昇格を遮断する。\n" +
		"#   `cocoon init --sudo none` で選択。注意: コンテナ内の sudo も無効化される\n" +
		"#   (イメージは passwordless sudo を付与)。必要なものはビルド時に導入し、root が要るときは\n" +
		"#   ホストから `docker exec -u root`。UID/GID の再マップは無影響 (entrypoint が降格前に root で実行)。",
	"init_toml_section_container_sudo": "# [container.sudo] — sudo のパスワード方針。\n" +
		"#   `cocoon init --sudo password` で選択。パスワードは、ホストの\n" +
		"#   `cocoon sudo-password` で決める (全プロジェクトで 1 回)。~/.cocoon/sudo-password に保存した\n" +
		"#   ハッシュを、コンテナが起動のたびに読む。無ければコンテナを起動しない。\n" +
		"#   上の no_new_privileges とは排他。",
	"init_toml_section_apt": "# [apt] — cocoon の最小ベース + 選択カテゴリに追加する apt パッケージ。\n" +
		"#   カテゴリのチェックを変えるなら `cocoon init --force` を再実行、または直接このリストを編集。",
	"init_toml_section_ports": "# [ports] — コンテナへフォワードするホストポート。\n" +
		"#   short form: [HOST_IP:][HOST:]CONTAINER[/PROTOCOL]。範囲 (3000-3005:3000-3005)、UDP、IPv6 [::1] バインドも可。",
	"init_toml_section_volumes": "# [volumes] — コンテナホーム配下に追加でマウントする named volume。\n" +
		"#   コンテナ再作成をまたいで状態保持。書式: <ボリューム名> = <コンテナ内パス>。",
	// init result + next steps
	"init_wrote":             "%s を書き出しました",
	"init_next_header":       "次のステップ:",
	"init_next_step_gen":     "  1. cocoon gen",
	"init_next_step_compose": "  2. %s up",
	"init_next_step_vscode":  `     (または VS Code で「Reopen in Container」を実行)`,
	// gen result + next steps
	"gen_wrote":               "%s を書き出しました",
	"gen_wrote_scripts":       "%s/ を書き出しました（%d ファイル）",
	"gen_removed":             "%s を削除しました",
	"gen_next_header":         "コンテナを起動するには:",
	"gen_next_step_compose":   "  %s up",
	"gen_next_step_vscode":    `  (または VS Code で「Reopen in Container」を実行)`,
	"gen_next_step_manage":    "  %s -h    (このプロジェクトの Docker リソースの掃除 / リビルド)",
	"gen_rebuild_header":      "起動した後で設定を変えたときは:",
	"gen_rebuild_compose":     "  %s build && %s up",
	"gen_rebuild_vscode":      `  (または VS Code で「Rebuild Container」を実行)`,
	"gen_certs_dir_created":   "ホスト側ディレクトリ %s を作成しました (cocoon_user_certs ビルドコンテキストとして使用)",
	"gen_certs_notice_header": "ホスト TLS 証明書:",
	"gen_certs_notice_path":   "  社内 / プライベート CA を取り込む場合は `.crt` / `.cer` を `~/.cocoon/certs/` に置いてください。build 時に自動取り込みされます。",
	"gen_certs_notice_team":   "  VS Code Dev Containers を使わないチームメンバーは初回のみホストで `mkdir -p ~/.cocoon/certs` の実行が必要です (VS Code 経由は initializeCommand で自動)。",
	// gen home_files: host-side touch + notices
	"gen_home_file_touched":                 "[home_files] バインド用に %s を作成しました (空ファイル, 0600)",
	"gen_home_files_notice_header":          "[home_files] のホスト側ファイル:",
	"gen_home_files_notice_check":           "  `docker compose up` を実行する前に、ホストで次のファイルが存在することを確認してください:",
	"gen_home_files_notice_item":            "    ~/%s",
	"gen_home_files_in_container_warning":   "警告: cocoon gen がコンテナ内 (/.dockerenv を検出) で実行されています。[home_files] エントリは Docker ホストではなくこのコンテナの HOME に対して touch されます。`docker compose up` の前にホスト側で `cocoon gen` を実行してください。",
	"gen_sourceless_latest_warning":         "警告: プラグイン %q は版を固定しておらず、最新バージョンを自動で特定できないため `cocoon lock` でも %s に記録できません。build のたびにその時の最新が入ります。再現可能にするには [plugins].enable でバージョンを指定し（\"%s=<version>\"）、`cocoon lock` を実行してください（`cocoon gen --locked` でエラー化できます）。",
	"gen_unlocked_latest_warning":           "警告: プラグイン %q は版を固定しておらず、%s にも記録がありません。build のたびにその時の最新が入ります。`cocoon lock` で記録してください（`cocoon gen --locked` でエラー化できます）。",
	"gen_docker_cli_without_socket_warning": "警告: docker-cli プラグインは有効ですが [container].docker_socket が有効化されていません (未設定または false)。コンテナ内の docker クライアントが接続できる daemon ソケットが無いため、`docker ...` は \"cannot connect to the Docker daemon\" で失敗します。設定ファイルの [container] に `docker_socket = true` を追加するか、docker-cli プラグインを外してください。リモートの DOCKER_HOST に接続する構成ならこの警告は無視して構いません。",
	// the sudo password file (cocoon sudo-password, init, gen)
	"sudo_password_prompt":               "コンテナの sudo で使うパスワード",
	"sudo_password_desc":                 "password sudo を使う全プロジェクトで共通です。~/.cocoon/sudo-password に保存するのはハッシュだけです。変えるときは `cocoon sudo-password` を実行してください。",
	"sudo_password_prompt_again":         "同じパスワードをもう一度",
	"sudo_password_mismatch":             "2 つのパスワードが違います。もう一度、両方を入力してください。",
	"sudo_password_err_empty":            "パスワードは空にできません",
	"sudo_password_err_multiline":        "パスワードは 1 行にしてください（改行・復帰・NUL の文字は使えません）",
	"sudo_password_err_too_long":         "パスワードが 72 バイトを超えています。ハッシュにできるのは 72 バイトまでです",
	"sudo_password_wrote":                "%s に sudo のパスワードのハッシュを書きました",
	"sudo_password_restart":              "起動中のコンテナは、起動し直すまで前のパスワードのままです。VS Code のウィンドウを閉じてコンテナで開き直すか、プロジェクトで `docker compose -f .devcontainer/docker-compose.yml restart` を実行してください。",
	"sudo_password_in_container_warning": "警告: コンテナの中で実行されています。%s は、コンテナが読むホストのファイルではありません。ホストで `cocoon sudo-password` を実行してください（Ctrl-C で中止）。",
	"init_sudo_password_in_container":    "password sudo のパスワードはホストで決めますが、ここはコンテナの中です。コンテナを起動する前に、ホストで `cocoon sudo-password` を実行してください（全プロジェクトで 1 回）。",
	"init_sudo_password_kept":            "sudo のパスワードは、設定済みの物を使います（%s）。変えるときは `cocoon sudo-password` を実行してください。",
	"init_sudo_password_needed":          "password sudo にはパスワードが要りますが、使えるパスワードが %s にまだありません。コンテナを起動する前に `cocoon sudo-password` を実行してください（全プロジェクトで 1 回）。",
	"gen_password_sudo_missing":          "警告: password sudo が有効ですが、パスワードがまだありません（%s）。`cocoon sudo-password` を実行してください。それまで VS Code と manage.sh はコンテナを起動しません。",
	"gen_password_sudo_not_hash":         "警告: password sudo が有効ですが、%s の中身はパスワードのハッシュではありません。パスワードを自分で書かずに `cocoon sudo-password` を実行してください（ファイルを置き換えます）。それまで VS Code と manage.sh はコンテナを起動しません。",
	"gen_password_sudo_unusable":         "警告: password sudo が有効ですが、コンテナは sudo のパスワードのファイルを使えません。%s",
	// gen workspace (.code-workspace ジェネレータ)
	"gen_workspace_created":                   "%s を作りました",
	"gen_workspace_edited":                    "%s のフォルダを直しました",
	"gen_workspace_unchanged":                 "%s は変わりません",
	"gen_workspace_invalid_name":              "名前 %q は使えません。英数字と . _ - だけを使い（. と .. だけは不可）、.code-workspace は付けないでください",
	"gen_workspace_name_chars":                "英数字と . _ - だけを使い（. と .. だけは不可）、末尾に .code-workspace は付けないでください",
	"gen_workspace_prompt_name":               "ファイル名（空なら %s）",
	"gen_workspace_desc_name":                 "拡張子 .code-workspace は付けずに。もうある名前なら、そのファイルのフォルダを直します。",
	"gen_workspace_prompt_folders":            "%s で開くフォルダを選んでください",
	"gen_workspace_desc_folders_project_only": "コンテナの中で開けるのは %s だけです。ほかは、ホストで開くときに使えます。",
	"gen_workspace_choose_one":                "フォルダを 1 つ以上選んでください",
	"gen_workspace_this_project":              "%s（このプロジェクト）",
	"gen_workspace_holds_project":             "%s（このプロジェクトを含む）",
	"gen_workspace_folder_at":                 "%s（%s）",
	"gen_workspace_folder_missing":            "%s（%s、見つかりません）",
	"code_workspace_syntax":                   "%d 行目のあたりを JSON として読めません",
	"code_workspace_not_object":               "いちばん外が { } ではありません",
	"code_workspace_folders_twice":            "\"folders\" が 2 つあります",
	"code_workspace_folders_not_list":         "\"folders\" が [ ] の並びではありません",
	"code_workspace_bad_folder":               "\"folders\" の %d 個目が、\"path\" か \"uri\" を持つ { } ではありません（どちらも \"name\" も文字列で書きます）",
	"gen_workspace_next_header":               "次のステップ:",
	"gen_workspace_next_step":                 "  VS Code で開く: code %s",
}
