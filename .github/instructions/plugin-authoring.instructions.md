---
applyTo: "internal/plugin/catalog/**"
---

# プラグイン追加・改修レビュー観点

`internal/plugin/catalog/<id>/` の新規追加・改修 PR をレビューする際の確認観点。
仕様の単一ソースは [`site/ja/plugins.yaml`](../../site/ja/plugins.yaml)、作業手順は
`plugin-authoring` スキル。本ファイルは **レビューで落とすべき点** に絞る。

## 1. method カテゴリ語彙

- `[install.methods.<name>]` と対応する `install.<name>.sh` の `<name>` は
  **binary / installer / apt / dnf / archive** の 5 語彙のみ。vendor 名（`gh-cli`,
  `astral`, `bun-sh` 等）は指摘 — cocoon.toml の `[plugins.methods]` が
  プラグインごとにブレる。
- `install.sh` は読まれない（`[install.methods]` の `install.<名>.sh` だけを使う）。必ず `install.<category>.sh`。
- `apt` があれば `dnf` もある（`dnf` で入れるイメージ `amazonlinux` のため）。`default_method` は `"apt"` のままでよい。
- 選んだイメージで使える method が 1 つなら（`apt` と `dnf` だけの場合も）`cocoon init` に method ピッカーは出ない。
  `apt` と `dnf` の組のほかの不要な複数 method は KISS 違反として指摘。

## 2. 契約テスト spec 行（**必須・忘れると just ci が落ちる**）

- 新規プラグインは `internal/plugin/contracts_test.go` の `TestPluginContracts`
  の `specs` スライスに spec 行を **必ず追加**。無いと
  `plugin "<id>" has no contract spec in TestPluginContracts` で `just ci` 失敗。
- `requiresRoot` / `versionCapable` / `verify` / `firstVolume` を plugin.toml と
  一致させ、`mustContain` で install スクリプトの要点（上流ドメイン・
  `sha256sum -c -`・`tlsv1.2`・`uname -m` 等）を pin、
  `mustNotContain` で `noPlaceholders` / `noAPINoJq` を否定する。

## 3. e2e への登録

- プラグイン本体は `e2e/docker-roundtrip.sh` が catalog を**ディレクトリ走査して
  自動検出**し、`amd64-full` / `arm64-full` プリセットで自動 enable する
  （`.github/workflows/e2e.yml` の編集は **不要**）。**pin が無ければ LATEST で
  テストされる — pin は必須ではない**。
- 再現性のため version_capable プラグインは慣例として `pin_entries` に
  `<id>=<version>` を追加する（未 pin = LATEST = 上流リリースで結果が変動）。
  `pin_entries` に書けるのは **version_capable のみ** — 非対応 id を入れると e2e が
  `not version_capable; it cannot be pinned` で fail-fast するので指摘。
- arm64 で動かない（amd64 ハードコード・fail-fast）プラグインは
  `e2e/arm64-exclude.txt` に `<id>` を追加。`TestE2EExcludeIDsExist` が実在 id を
  ガードする。追加漏れは arm64 で壊れたまま素通りするので指摘。
- 数 GB 級で自動の plugin-e2e に載せないプラグインは `e2e/plugin-e2e-exclude.txt` に
  `<id>` を追加（PR・週次・plugin 未指定の dispatch から外れる）。一度きりの確認は
  `workflow_dispatch` で `plugin=<id>` を指定して行う。
- **init スナップショット** — `plugins-amd64-full` / `plugins-arm64-full` は
  catalog・`e2e/arm64-exclude.txt`・`pin_entries` から組み立てる。golden の
  差分が、足した・変えたプラグインと pin だけかを確認。

## 4. $PIN / $CHECKSUM 契約とチェックサム検証

- `version_capable` は `$PIN`（leading `v` / prefix を剥いだ版）と、binary/archive で
  `$CHECKSUM_AMD64` / `$CHECKSUM_ARM64` を **同一 `RUN`** で受ける。
- 検証は次のいずれか。**黙ってスキップは禁止**:
  - pin 時: `echo "${CHECKSUM}  <file>" | sha256sum -c -`
  - 上流が `.sha256` / `SHA256SUMS` 等を公開: fetch して検証（CDN 破損対策）
  - 上流が checksum のファイルを付けていない（例: shfmt, shellcheck）: **warn-and-skip**
    （`printf 'WARNING: ... verification skipped ...' >&2`）し、`plugin.toml` に
    `type = "github-asset"` を書いて `cocoon lock` で記録できるようにする
- `api.github.com` + `jq` でのチェックサム取得は rate-limit を招く。代替
  （`.sha256` sidecar / warn-and-skip）が取れるなら指摘。

## 5. install スクリプトの堅牢性

- 先頭に `set -euo pipefail`。
- curl は `--proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors`。
  止まった通信の打ち切り（接続 30 秒、無通信 60 秒）は、cocoon が `CURL_HOME` の `.curlrc` で
  渡すので書かない。1 つだけ長く待つときは、その行に `--speed-time <秒>` を付ける。`curl -q` は使わない。
- CPU を見るときは `ARCH="$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')"`（amd64/arm64）と書き、上流の名前（x86_64/aarch64 等）は別の変数に入れる。
  `install.apt.sh` では `dpkg --print-architecture` を使う。ほかのスクリプトに `dpkg` や別の形の `uname` があると、コメントでもテストが落ちる。
- `install.dnf.sh` が足すリポジトリは `gpgcheck=1`・`gpgkey`・`skip_if_unavailable=0`・`priority=10` を持ち、`dnf install` のフラグは
  ほかのスクリプトと同じ（どちらも contract test がガード）。
  直に落とした `.rpm` は、入れる前に提供元の鍵の `gpg --verify` か `sha256sum -c -` で確かめているかを見る
  （`rpm -K` は署名が無くても 0 で終わるので、確かめたことにならない）。
  リポジトリの版は `$EL_RELEASE` で、`$releasever` は指摘（Amazon Linux の版になる）。
- ほかの method のスクリプトに `apt-get` があれば、`dnf install` もある（contract test がガード）。`command -v apt-get` を先に見て分けているかは人が見る
  （`dnf` の有無で分けると、`dnf` を入れた Debian で止まる）。
- `/tmp` の中間物は最後に `rm`。`install -o root -g root -m 0755` 等で明示権限。
- install スクリプトは `.devcontainer/plugins/<id>/` に書き出され、bind mount で走る。
  標準入力は空。
- ホスト側キャッシュを作らない（ビルド時 download のみ）。

## 6. plugin.toml メタデータ

- `metadata.url` は `https://` で始まる実 URL（`TestCatalogMetadataURL` がガード）。
  description に URL を埋め込まない。
- `[apt].packages` があれば、rpm の名前の `[dnf].packages` もある。見出しだけの `[dnf]` は「dnf では何も要らない」の宣言で、
  `[apt]` に要る物があるのに dnf では要らない理由を確かめる（`[apt].packages` があって `[dnf]` が無いのは「未確認」で、dnf のイメージでは `cocoon gen` が止まる）。
- `requires_root` は実態に一致。`volumes` / `[install.env]` のパスは
  `/home/${USERNAME}/...` 形式。
- `PATH` に足すディレクトリは `[install].path` に書き、`[install.env]` に
  `PATH` は書かない（拒まれる）。並びは cocoon が決める。
- ツールの本体を `volumes` のボリュームに置くなら、本体のディレクトリを
  `refresh_volumes` にも書く（書かないと、版を変えて作り直しても古い版が残る）。
  `volumes` と同じパスか、そのすぐ下。設定やログインも入るボリュームなら、codex の
  `~/.codex/packages` のように本体だけを書く。rust の `~/.rustup`
  のように自分を上書きで更新するものや、node の `~/.npm-global` のように利用者が
  パッケージを入れるものは書かない（上書きで 2 つの版のファイルが混ざる）。

## 7. golden・CHANGELOG・docs

- ジェネレータ出力が drift したら `just regen-snapshots` で再生成し、`testdata/` を
  ソース変更と同一コミットに入れる（CI は `-update-golden` 無しで落ちる）。
- ユーザー可視の追加（新プラグイン）は `CHANGELOG.md` と `docs/CHANGELOG.ja.md` の
  `[Unreleased]` を **両言語同期**で更新（`### Added` / `### 追加`）。
- `site/en/plugins.yaml` / `site/ja/plugins.yaml` の「参考になるプラグイン」は例示であり網羅リスト
  ではない。件数ハードコードや全プラグイン列挙を足さない。
