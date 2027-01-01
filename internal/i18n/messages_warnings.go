package i18n

// Generator-pipeline diagnostics (warnings / informational notes) collected as
// structured codes by internal/warn and rendered here at the CLI boundary.
// Keys mirror the constants in internal/warn/codes.go; warn_*_label / warn_port_reason_*
// entries are nested sub-messages (warn.Ref) interpolated into a parent key.

func init() {
	register(LangEN, warningsEN)
	register(LangJA, warningsJA)
}

var warningsEN = map[string]string{
	// Volume dedup.
	"warn_volume_dup_workspace": "WARNING: Volume path '%s' is defined by both %s and config volume '%s'. Using single volume '%s'.",
	"warn_vol_label_plugin":     "plugin '%s'",
	"warn_vol_label_workspace":  "config volume '%s'",
	"warn_vol_label_cocoon":     "cocoon's volume '%s'",

	// Mount overlaps.
	"warn_rc_hidden":              "WARNING: %s hides %s, so what cocoon and plugins wrote there (PATH, completion, history, loading ~/.cocoon/.shellrc) does not take effect.",
	"warn_skel_in_volume":         "WARNING: the named volume of %s (%s) holds what [[container.skel]][%d] seeds at %s. A named volume takes the image's files only while it is empty, so after the first start a changed skel file reaches the container only once the volume is removed (.devcontainer/manage.sh clean volumes, which deletes its data). Move the target out of the volume to have every rebuild bring it.",
	"warn_refresh_volume_mounted": "WARNING: %s replaces the volume of plugin '%s' at %s, so the plugin's files from the image there (its tool) are not in the container. Keep them in the host dir, or choose another target.",

	// Dockerfile.
	"warn_apt_redundant":         "WARNING: [apt] packages contains '%s', which cocoon already installs as a base package. Remove it from [apt] packages in your config file to avoid redundant installs.",
	"warn_dockerfile_verbatim":   "WARNING: Custom Dockerfile instructions from [dockerfile].%s are being injected verbatim. You are responsible for their safety.",
	"warn_shell_package_missing": "WARNING: The package repositories of image = '%s' do not have %s, so it is not installed.",

	// Plugin version pins.
	"warn_pin_no_checksum":       "WARNING: '%s' is pinned to %q without a recorded checksum; the install step still verifies the download against the upstream-published checksum. Run `cocoon lock` to record it for reproducible builds.",
	"info_pin_upstream_checksum": "INFO: '%s' is pinned to %q without a recorded checksum; when building for %s the install step verifies the download against the checksum the upstream publishes for this release, and fails if the upstream no longer lists one. Set %s in [plugins.options].%s to record it, so the build keeps working if the upstream drops it.",
	"warn_pin_no_verify":         "WARNING: '%s' is pinned to %q but its upstream publishes no checksum, so when building for %s the install step downloads it WITHOUT verification. Set %s in [plugins.options].%s to verify.",
	"warn_pin_not_locked":        "WARNING: '%s' is pinned to %q without a recorded checksum, so when building for %s the install step downloads it WITHOUT verification. Run `%s` to record one.",

	// Ports skipped for devcontainer.json forwardPorts.
	"warn_port_skip":                     "WARNING: ports.forward[%d] %s; skipping for devcontainer.json forwardPorts.",
	"warn_port_reason_type":              "has unsupported type %s",
	"warn_port_reason_short_invalid":     "= %q is not a valid short-form port",
	"warn_port_reason_short_udp":         "= %q uses protocol = \"udp\"",
	"warn_port_reason_range":             "= %q uses a port range",
	"warn_port_reason_unparseable":       "= %q has unparseable port",
	"warn_port_reason_host_mode":         "uses mode = \"host\"",
	"warn_port_reason_long_udp":          "uses protocol = \"udp\"",
	"warn_port_reason_missing_target":    "is missing target",
	"warn_port_reason_noninteger_target": "has a non-integer target %v",

	// Top-level keys of [devcontainer].
	"warn_devcontainer_unknown": "WARNING: devcontainer.%s is not a devcontainer.json key that cocoon knows%s. It is written as it is, but a misspelled key has no effect.",
	"warn_devcontainer_ignored": "WARNING: devcontainer.%s has no effect: it is a key for running without Docker Compose, and cocoon always uses Docker Compose. Remove it and use %s instead.",
	"warn_devcontainer_moved":   "WARNING: devcontainer.%s is the old way to write it. Move it to %s.",

	// Plugin loader / layering.
	"info_plugin_overridden": "INFO: plugin %s overridden by %s",
}

var warningsJA = map[string]string{
	// Volume dedup.
	"warn_volume_dup_workspace": "警告: ボリュームパス '%s' が %s と設定ファイルの volume '%s' の両方で定義されています。単一のボリューム '%s' を使用します。",
	"warn_vol_label_plugin":     "プラグイン '%s'",
	"warn_vol_label_workspace":  "設定ファイルの volume '%s'",
	"warn_vol_label_cocoon":     "cocoon の volume '%s'",

	// Mount overlaps.
	"warn_rc_hidden":              "警告: %s が %s を隠すので、cocoon とプラグインがそこに書いた設定（PATH・補完・履歴、~/.cocoon/.shellrc の読み込み）が効きません。",
	"warn_skel_in_volume":         "警告: %s の名前付きボリューム（%s）が、[[container.skel]][%d] が %s に置く物を持ちます。名前付きボリュームは空のときだけイメージの中身を受け取るので、最初の起動の後は、skel のファイルを変えても、ボリュームを消すまで（.devcontainer/manage.sh clean volumes。中のデータも消えます）届きません。作り直しのたびに届けたいなら、target をボリュームの外に置いてください。",
	"warn_refresh_volume_mounted": "警告: %s がプラグイン '%s' の %s のボリュームの代わりになるので、イメージにあるそのプラグインのファイル（道具そのもの）はコンテナにありません。ホストのディレクトリに置くか、target を変えてください。",

	// Dockerfile.
	"warn_apt_redundant":         "警告: [apt] packages に '%s' が含まれていますが、cocoon がベースパッケージとして既にインストールします。重複インストールを避けるため設定ファイルの [apt] packages から削除してください。",
	"warn_dockerfile_verbatim":   "警告: [dockerfile].%s のカスタム Dockerfile 命令はそのまま埋め込まれます。その安全性はあなたの責任です。",
	"warn_shell_package_missing": "警告: image = '%s' のリポジトリには %s が無いため、入れません。",

	// Plugin version pins.
	"warn_pin_no_checksum":       "警告: '%s' は checksum の記録なしに %q へ pin されています。install ステップは upstream が公開する checksum でダウンロードを検証します。再現可能ビルドのため `cocoon lock` で記録してください。",
	"info_pin_upstream_checksum": "情報: '%s' は %q へ pin されていますが checksum が記録されていません。%s 向けにビルドする場合、install ステップはこのリリースについて upstream が公開する checksum でダウンロードを検証し、upstream が載せなくなっていれば失敗します。upstream が値を載せなくなってもビルドできるように記録するには、%s を [plugins.options].%s に設定してください。",
	"warn_pin_no_verify":         "警告: '%s' は %q へ pin されていますが upstream が checksum を公開していないため、%s 向けにビルドする場合、install ステップは検証なしでダウンロードします。検証するには %s を [plugins.options].%s に設定してください。",
	"warn_pin_not_locked":        "警告: '%s' は %q へ pin されていますが checksum が記録されていないため、%s 向けにビルドする場合、install ステップは検証なしでダウンロードします。記録するには `%s` を実行してください。",

	// Ports skipped for devcontainer.json forwardPorts.
	"warn_port_skip":                     "警告: ports.forward[%d] %s。devcontainer.json の forwardPorts からスキップします。",
	"warn_port_reason_type":              "はサポートされない型 %s です",
	"warn_port_reason_short_invalid":     "= %q は有効な短縮形ポートではありません",
	"warn_port_reason_short_udp":         "= %q は protocol = \"udp\" を使用しています",
	"warn_port_reason_range":             "= %q はポート範囲を使用しています",
	"warn_port_reason_unparseable":       "= %q はパースできないポートです",
	"warn_port_reason_host_mode":         "は mode = \"host\" を使用しています",
	"warn_port_reason_long_udp":          "は protocol = \"udp\" を使用しています",
	"warn_port_reason_missing_target":    "は target が指定されていません",
	"warn_port_reason_noninteger_target": "は整数でない target %v を持っています",

	// Top-level keys of [devcontainer].
	"warn_devcontainer_unknown": "警告: devcontainer.%s は、cocoon が知っている devcontainer.json のキーにありません%s。そのまま書き出しますが、つづりが違うと効きません。",
	"warn_devcontainer_ignored": "警告: devcontainer.%s は効きません。Docker Compose を使わないときのキーですが、cocoon はいつも Docker Compose を使います。消して、代わりに %s を使ってください。",
	"warn_devcontainer_moved":   "警告: devcontainer.%s は古い書き方です。%s に移してください。",

	// Plugin loader / layering.
	"info_plugin_overridden": "情報: プラグイン %s は %s によって上書きされます",
}
