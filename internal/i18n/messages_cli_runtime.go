package i18n

// Runtime (non-help, non-error) output for the self-update / lock / plugin
// subcommands and the init wizard's screen-reader fallback. Help text lives in
// messages_cli_help.go; error text is carried by its own keys elsewhere.

func init() {
	register(LangEN, cliRuntimeEN)
	register(LangJA, cliRuntimeJA)
}

var cliRuntimeEN = map[string]string{
	// self-update.
	"selfupdate_dev_build":       "self-update: cannot self-update a dev build (no version baked in)",
	"selfupdate_label_current":   "current version :",
	"selfupdate_label_latest":    "latest release  :",
	"selfupdate_up_to_date":      "already up to date",
	"selfupdate_newer_available": "newer release %s available; rerun without --check-only to install",
	"selfupdate_downloading":     "downloading %s...",
	"selfupdate_updated":         "updated cocoon to %s at %s",

	// gen --check.
	"gen_check_up_to_date":  "%s matches the config file (%d files)",
	"gen_check_changed":     "%s (changed)",
	"gen_check_missing":     "%s (missing)",
	"gen_check_mode":        "%s (execute permission differs)",
	"gen_check_not_regular": "%s (not a regular file)",
	"gen_check_stale":       "%s (cocoon gen deletes it)",

	// lock.
	"lock_nothing_to_lock":           "no lockable plugins; nothing to lock",
	"lock_up_to_date":                "%s is up to date (%d plugin(s))",
	"lock_reused":                    "Reused %s %s",
	"lock_locked":                    "Locked %s %s",
	"lock_locked_computed":           "Locked %s %s (SHA-256 computed from the download, not published by the upstream)",
	"lock_older_than_latest":         " (the latest, %s, was published on %s, less than %d day(s) ago)",
	"lock_was_version":               " (was %s)",
	"lock_same_version":              " (the same version as before)",
	"lock_not_upgraded_pinned":       "%q was not upgraded: [plugins].enable pins its version (%q). To upgrade it, change the version there and run `cocoon lock`",
	"lock_not_upgraded_unrecorded":   "%q was not upgraded: %s does not record its version",
	"lock_kept_newer":                "Kept %s %s: the latest, %s, was published on %s, less than %d day(s) ago, and the newest version that is old enough, %s, is older than the locked one",
	"lock_kept_none_old_enough":      "Kept %s %s: the latest, %s, was published on %s, and no version published %d day(s) ago or earlier was found",
	"lock_kept_unknown_date":         "Kept %s %s: cannot tell when the latest, %s, was published",
	"lock_downloading":               "%s %s: downloading it to compute its SHA-256",
	"lock_downloading_size":          "%s %s: downloading %s to compute its SHA-256",
	"lock_unverified":                "%s %s stays unverified for %s: the upstream publishes no SHA-256. `cocoon lock --download` downloads it, computes one and records it",
	"lock_unverified_size":           "%s %s stays unverified for %s: the upstream publishes no SHA-256. `cocoon lock --download` downloads %s, computes one and records it",
	"lock_unconfirmed":               "Locked without confirming that the version exists: %s. Running `cocoon lock` again does not check it. If a version is wrong, the image build fails (%v)",
	"lock_failed":                    "Could not lock %s",
	"lock_failed_kept":               "Could not lock %s; %s stays recorded, as before",
	"lock_wrote":                     "Wrote %s (%d plugin(s))",
	"lock_ignoring_malformed":        "ignoring malformed %s (%v); regenerating from scratch",
	"lock_user_override_hint":        "plugin %q is loaded from %s (the user layer, not committed), so a machine without that directory locks it differently; to share the lock file, move the directory to %s",
	"lock_skipped_sourceless_latest": "Skipped %s: its latest version cannot be determined automatically, so it cannot be locked without a pinned version; cocoon gen installs the latest at build time (not reproducible). To lock it, set a version in [plugins].enable: \"%s=<version>\"",

	// plugin pin.
	"plugin_pin_updated_enable":          "Updated %s: [plugins].enable %q",
	"plugin_pin_run_lock":                "Run `cocoon lock` next: cocoon gen stops until %s records this pin.",
	"plugin_pin_updated_method":          "Updated %s: [plugins.methods] %s = %q",
	"plugin_pin_snippet_enable_header":   "# Add (or update) this entry in the [plugins].enable array in your config file:",
	"plugin_pin_snippet_header":          "# Add the following to your config file:",
	"plugin_pin_snippet_enable_section":  "# In the [plugins].enable array:",
	"plugin_pin_snippet_methods_section": "# Under [plugins.methods]:",

	// init wizard accessible (screen-reader) fallback.
	"init_accessible_choose":   "Choose by number or type a tag: ",
	"init_accessible_empty":    "empty input not accepted",
	"init_accessible_type_tag": "Or type any tag directly.",
}

var cliRuntimeJA = map[string]string{
	// self-update.
	"selfupdate_dev_build":       "self-update: 開発ビルドは自己更新できません (バージョンが埋め込まれていません)",
	"selfupdate_label_current":   "現在のバージョン :",
	"selfupdate_label_latest":    "最新リリース     :",
	"selfupdate_up_to_date":      "すでに最新です",
	"selfupdate_newer_available": "新しいリリース %s が利用可能です。インストールするには --check-only なしで再実行してください",
	"selfupdate_downloading":     "%s をダウンロードしています...",
	"selfupdate_updated":         "cocoon を %s に更新しました (%s)",

	// gen --check.
	"gen_check_up_to_date":  "%s は設定ファイルと一致しています (%d 個のファイル)",
	"gen_check_changed":     "%s（中身が違う）",
	"gen_check_missing":     "%s（無い）",
	"gen_check_mode":        "%s（実行の権限が違う）",
	"gen_check_not_regular": "%s（通常のファイルでない）",
	"gen_check_stale":       "%s（cocoon gen が消す）",

	// lock.
	"lock_nothing_to_lock":           "lock 可能なプラグインがありません。lock する対象がありません",
	"lock_up_to_date":                "%s は最新です (%d 個のプラグイン)",
	"lock_reused":                    "再利用しました %s %s",
	"lock_locked":                    "ロックしました %s %s",
	"lock_locked_computed":           "ロックしました %s %s（SHA-256 は落として計算した値。上流の公開値ではありません）",
	"lock_older_than_latest":         "（最新の %s は %s の公開で、まだ %d 日経っていません）",
	"lock_was_version":               "（前は %s）",
	"lock_same_version":              "（版は前と同じ）",
	"lock_not_upgraded_pinned":       "%q は上げていません。[plugins].enable で版を固定しているためです（%q）。上げるには、そこで版を変えて `cocoon lock` を実行してください",
	"lock_not_upgraded_unrecorded":   "%q は上げていません。%s に版を記録しないプラグインのためです",
	"lock_kept_newer":                "%s %s のままにしました。最新の %s は %s の公開でまだ %d 日経っておらず、日数を満たす中で最新の %s は今の版より古いためです",
	"lock_kept_none_old_enough":      "%s %s のままにしました。最新の %s は %s の公開で、公開から %d 日経った版が見つかりません",
	"lock_kept_unknown_date":         "%s %s のままにしました。最新の %s がいつ公開されたか分かりません",
	"lock_downloading":               "%s %s: ファイルを落として SHA-256 を計算しています",
	"lock_downloading_size":          "%s %s: %s を落として SHA-256 を計算しています",
	"lock_unverified":                "%s %s は上流に SHA-256 が無く、%s 向けは検証なしのままです。`cocoon lock --download` で、ファイルを落として計算し、記録できます",
	"lock_unverified_size":           "%s %s は上流に SHA-256 が無く、%s 向けは検証なしのままです。`cocoon lock --download` で %s を落とし、計算して記録できます",
	"lock_unconfirmed":               "版があるか確かめられないまま lock しました: %s。もう一度 `cocoon lock` しても確かめ直しません。版が誤っていると、イメージのビルドで失敗します（%v）",
	"lock_failed":                    "%s は lock できませんでした",
	"lock_failed_kept":               "%s は lock できませんでした。前に記録した %s のまま残します",
	"lock_wrote":                     "%s を書き出しました (%d 個のプラグイン)",
	"lock_ignoring_malformed":        "破損した %s を無視します (%v)。最初から再生成します",
	"lock_user_override_hint":        "プラグイン %q は %s（user 層。コミットされません）から読まれるため、このディレクトリの無いマシンでは lock の中身が変わります。lock ファイルを共有するには、このディレクトリを %s に移してください。",
	"lock_skipped_sourceless_latest": "%s をスキップ: 最新バージョンを自動で特定できないため、版を固定しないと lock できません。cocoon gen がビルド時に最新を導入します（再現性なし）。lock するには [plugins].enable でバージョンを指定してください: \"%s=<version>\"",

	// plugin pin.
	"plugin_pin_updated_enable":          "%s を更新しました: [plugins].enable %q",
	"plugin_pin_run_lock":                "続けて `cocoon lock` を実行してください。%s がこの pin を記録するまで cocoon gen は止まります。",
	"plugin_pin_updated_method":          "%s を更新しました: [plugins.methods] %s = %q",
	"plugin_pin_snippet_enable_header":   "# 設定ファイルの [plugins].enable 配列に次のエントリを追加（または更新）してください:",
	"plugin_pin_snippet_header":          "# 設定ファイルに次を追加してください:",
	"plugin_pin_snippet_enable_section":  "# [plugins].enable 配列に:",
	"plugin_pin_snippet_methods_section": "# [plugins.methods] の下に:",

	// init wizard accessible (screen-reader) fallback.
	"init_accessible_choose":   "番号で選択するかタグを入力してください: ",
	"init_accessible_empty":    "空の入力は受け付けられません",
	"init_accessible_type_tag": "または任意のタグを直接入力してください。",
}
