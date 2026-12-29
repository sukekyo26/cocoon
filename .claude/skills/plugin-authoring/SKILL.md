---
name: plugin-authoring
description: 'cocoon プラグインの新規作成・改修ガイド。plugins/<id>/{plugin.toml, install.<category>.sh} の二段構成、$PIN/$CHECKSUM_* 入力規約、method 名カテゴリ規約、テスト・CI 登録手順を扱う。Triggers: "create plugin", "new plugin", "add plugin", "plugin.toml", "install.sh", "install.methods", "version_capable", "プラグイン作成", "プラグイン追加", "新しいプラグイン".'
---

# plugin-authoring

cocoon プラグインの新規追加・改修をエージェントが進めるための作業手順。

**仕様の単一ソースは [`site/ja/plugins.yaml`](../../../site/ja/plugins.yaml)
（英語版: [`site/en/plugins.yaml`](../../../site/en/plugins.yaml)）**。
`plugin.toml` の全フィールド、`install.<category>.sh` / `install_user.sh`
の使い分け、渡される環境変数、`$PIN` / `$CHECKSUM_*` の契約、
トラブルシューティングはすべてそちらにまとまっている。本スキルは
agent 向けの作業フローに絞る。

## method 名のカテゴリ規約 — まず読む

`[install.methods.<name>]` の `<name>` と対応する `install.<name>.sh`
の `<name>` は **catalog 共通の 5 カテゴリ語彙** から選ぶ。plugin 固有の
vendor 名（例: `gh-cli`、`bun-sh`、`astral`）は **付けない** — 異なる
プラグイン間で語彙がずれて、ユーザーが cocoon.toml の
`[plugins.methods]` を書くときに plugin.toml を毎回参照する羽目になる。

| カテゴリ | 選ぶ基準 |
|:---|:---|
| `binary`    | 単一 ELF binary を `/usr/local/bin` 等に配置するだけ。tar/zip から「1 個だけ取り出す」も該当 (kubectl, helm, terraform, shellcheck) |
| `installer` | vendor のインストーラのスクリプト (例: `bun.sh/install`, `sh.rustup.rs`) をダウンロードして走らせる。失敗ドメインは vendor 固有 |
| `apt`       | apt repository 登録 or `.deb` 直 install (docker-cli, github-cli, google-chrome)。Debian・Ubuntu 系のイメージだけで使える |
| `dnf`       | rpm repository 登録 or `.rpm` 直 install (同上)。dnf で入れるイメージ (`amazonlinux`) だけで使える |
| `archive`   | 複数ファイルの tar/zip を展開してディレクトリツリーを作る (bin + lib + share 等)、または archive 内 installer 実行 (go, node, zig, nerd-fonts, aws-cli) |

ルール:

- method を 1 つしか持たないプラグインも、必ずこの 5 つのうち適切な
  ものを選んで `[install.methods.<category>]` を 1 つ宣言する。
- `install.sh` は読まれない（`[install.methods]` の `install.<名>.sh` だけを使う）。
  必ず `install.<category>.sh` で配置する。
- `apt` を宣言したら `dnf` も宣言する。`default_method` は `"apt"` のままでよい
  （dnf で入れるイメージでは、cocoon が `dnf` に読み替える）。
- 選んだイメージで使える method が **2 つ以上** あると `cocoon init` の対話 UI に
  method ピッカーが出る。1 つだけなら（`apt` と `dnf` だけの場合も）出ない。
- validator (`^[a-z][a-z0-9_-]*$`) は 5 つ以外の名前も技術的に許容するが、
  **catalog の plugin は必ずこの 5 つを使う**。レビューで指摘する対象。

### `install_user.sh` は method 非依存

`install_user.sh` は plugin 単位の hook で、method ごとに分けない
（`install_user.<method>.sh` というファイル名は無い）。複数 method を
持つプラグインでも `install_user.sh` は 1 本だけ置き、どの method が
選ばれても実行後に走る。マトリクス膨張を避ける規約。

## ステップ 1: scaffold で雛形を作る

```bash
# 対話モード（推奨。テンプレート選択・install_user.sh の要否などを聞かれる）
cocoon plugin scaffold my-tool

# 非対話モード（CI / 自動化）
cocoon plugin scaffold my-tool \
  --template binary --version-capable --requires-root \
  --name "My Tool" \
  --description "Short description" \
  --url "https://github.com/owner/repo" \
  --non-interactive
```

`--template` は上記 5 カテゴリ語彙と 1 対 1 対応 (`installer` /
`binary` / `apt` / `dnf` / `archive`)。指定したカテゴリで `install.<category>.sh`
が生成され、`plugin.toml` には `[install.methods.<category>]` と
`default_method = "<category>"` が自動挿入される。作るのは 1 カテゴリだけなので、
`apt` で作ったら `[install.methods.dnf]` と `install.dnf.sh` は手で足す。

`--with-install-user` を聞かれたときは、対話プロンプトの説明文を読んで判断する
（`site/ja/plugins.yaml` の「ユーザーの設定をしたいとき」の表を反映している）。迷ったら **付けない**。
ほとんどのプラグインは `install.<category>.sh` だけで完結する。

## ステップ 2: scaffold が埋めない部分を手書きする

`site/ja/plugins.yaml` の `[metadata]`〜`[version.source.releases]` の各節・「使える環境変数」・「版を選べるプラグインにしたいとき」を参照しながら次を埋める:

- `[apt].packages` と `[dnf].packages` — 必要な OS パッケージ。`[apt].packages` を書いたら、dnf で入れるイメージのために rpm の名前で `[dnf].packages` も書く。dnf では何も要らないなら、見出しの `[dnf]` だけを書く（`[dnf]` が無いと、`cocoon gen` は「使えるか分からない」としてそのイメージで止まる）。どちらでも要る物が無いなら両方書かない。名前は `docker run --rm amazonlinux:2023 dnf repoquery --whatprovides '*/bin/<コマンド名>'`（ライブラリは `'libfoo.so.N()(64bit)'`）で引く。`libfoo.so` だけでは何も出ない
- `[install.env]` — `ENV` として出力したい変数（`PATH` は書けない）
- `[install].path` — `PATH` に足すディレクトリ。絶対パスと `${USERNAME}` だけ（`$GOPATH/bin` ではなく `/home/${USERNAME}/go/bin`）。並びは cocoon が決める
- `install.dnf.sh` — 足すリポジトリには `gpgcheck=1`・`gpgkey`・`skip_if_unavailable=0`・`priority=10` を書く（contract test が落とす）。`.rpm` を直に落とすなら、入れる前に提供元の鍵で `gpg --verify` するか、`sha256sum -c -` で照らす（`rpm -i` と `dnf install <ファイル>` は署名の無い rpm も入れ、`rpm -K` は署名が無くても 0 で終わる）。`dnf install` に付けるフラグは `docker-cli` の `install.dnf.sh` から写す（`dnf install -` で始まる行のフラグが違うと contract test が落とす）。Enterprise Linux の版ごとに分かれたリポジトリの版は `$EL_RELEASE`（`dnf` の method にだけ渡る。例: `9`）を使い、`$releasever` は使わない（Amazon Linux の版になる）
- apt・dnf 以外の method の中でパッケージを入れるなら、`command -v apt-get` があれば `apt-get`、無ければ `dnf install` と書き分ける（Debian にも `dnf` を入れられるので、`dnf` の有無では分けない）（例: `android-sdk` の `install.archive.sh`。contract test が見るのは `dnf install` の有無とフラグだけ）
- `install.<category>.sh` 本体 — 上流 URL / 依存ロジック / cleanup。`curl` の止まった通信の打ち切り（接続 30 秒、無通信 60 秒）は、cocoon が `CURL_HOME` の `.curlrc` で全部の `RUN` に渡すので書かない。1 つだけ長く待つときは、その行に `--speed-time <秒>` を付ける。`curl -q` は `.curlrc` を読まなくなるので使わない（contract test が落とす）。ダウンロードの中身は `-o <ファイル>` で取り、`curl … | bash`・`$(curl …)`・`>` の標準出力で受けない。途中で切れて取り直すと前半が 2 回届くため（contract test が落とす）。転送先だけを読む `-o /dev/null -w '%{url_effective}'` は使ってよい
- 必要なら `install_user.sh` — rc 編集や `<tool> init` 系のユーザー権限処理（`PATH` は rc に書かず `[install].path` に書く）

## `[version.source]` — `cocoon lock` 対応の宣言

`version_capable = true` のプラグインに `[version.source]` を書くと、`cocoon lock`
が「最新バージョンの発見」と「arch ごとの checksum の取得」をネットワーク越しに
行えるようになる（解決結果は workspace ルートの `cocoon.lock` に記録され、`cocoon gen`
はそれをオフラインで消費する）。`[version.source]` を **書かない** プラグインは
**source なし** — `cocoon lock` は `"latest"` を解決できないためスキップし（lock エントリを
書かず）、`cocoon gen` がビルド時に最新を導入する（非再現。`--locked` で失敗）。
`[version.source.latest]` だけを省いたプラグインも `"latest"` は同じ扱い。そのため
install スクリプトは空 `$PIN` で最新を解決できること。再現可能にするには `[plugins].enable`
配列にインライン（例: `"aws-cli=2.34.48"`）で厳密バージョンを pin する。

`[version.source.latest]`（最新の探し方）と `[version.source.checksum]`（hash の取り方）の
2 ブロックで構成し、URL / asset 名に `${arch}` を使うときだけ `[version.source.arch]`
で arch トークンの対応表を足す。

### `[version.source.latest]` — `type` 別

| `type` | 必須キー | 任意キー | 動作 |
|:---|:---|:---|:---|
| `github-release` | `repo = "owner/name"` | `strip_prefix` | resolver が `repo` から GitHub の `releases/latest` API を叩く（`plugin.toml` に `api.github.com` は書かない）。タグ先頭に `v` が付くなら `strip_prefix = "v"` |
| `text` | `url` | `strip_prefix` | レスポンスの **1 行目** をバージョンとして読む |
| `json-field` | `url`, `field = "dotted.path"` | `strip_prefix` | JSON を取得し dotted path のフィールドを読む |
| `tab` | `url` | `lts_only` | Node の `dist/index.tab` 形式。`lts_only = true` で LTS のみ対象 |
| `json-list` | `version_field`, `channel_field`, `channels` | `date_field` | `checksum`（`json-list` に限る）の一覧から、`channel_field` が `channels` のどれかである中で番号が最大の版を選ぶ。番号でない版（`v1.12.13+hotfix.9` など）は、最大より古いと分かれば無視し、分からなければ止まる。`asset_paths` は `${arch}` を含まないもの 1 つだけ。コードネームは `asset_paths` の `${version_after_dash}` の所から取る。`date_field` は公開日（`December 7, 2026` か `2026-12-10T23:52:27Z` の形）の欄で、`[lockfile].min_release_age_days` が使う。catalog のプラグインでは contract test が求める |
| `sdk-repository` | `url`, `field = "cmdline-tools;latest"` | — | Android SDK のパッケージの一覧の XML から、path が `field` の安定版（プレビューと obsolete を除く）を選ぶ。版は、`checksum.asset_url`（`sidecar` か `download`）のファイル名で `${version}` にあたる所の数字。古い版も同じ一覧から探し、公開日はファイルの `Last-Modified` から読む |

### `[version.source.releases]` — 版の公開日の取り先

`latest.type` が `text` か `json-field` のときだけ書ける（`github-release`・`tab`・`sdk-repository` は自分で
公開日を持つ）。次のどちらか 1 つを書く。

- `repo = "owner/name"`：GitHub のリリースのうち、タグが `strip_prefix`（任意）+ 版のものの公開日を読む。
- `list_url`：版の一覧の JSON。`strip_prefix` と `strip_suffix`（どちらも任意）に挟まれた文字列を、深さを
  問わず版として拾い、`checksum.asset_url` のファイルの `Last-Modified` を公開日とする（`go`・`dart`）。
  `checksum.type` が `sidecar` か `download` のときだけ書ける。

使うのは `[lockfile].min_release_age_days` を設定したときだけ。無いと、その設定の下で
初めての `cocoon lock` が止まる。catalog のプラグインでは contract test が求める。

### `[version.source.checksum]` — `type` 別

| `type` | 必須キー | 任意キー | 動作 |
|:---|:---|:---|:---|
| `sidecar` | `asset_url` | `suffix`（既定 `.sha256`） | `asset_url + suffix` を取得。body は素の hash 1 個 |
| `shasums-file` | `manifest_url`, `asset_name` | — | `manifest_url`（`SHA256SUMS` 等）を取得し、`asset_name` に一致する行の hash を取る |
| `github-asset` | `asset_name` | — | GitHub Releases の API が返す asset の SHA-256 を取る。リポジトリとタグは `latest`（`github-release` に限る）の `repo` と `strip_prefix` から組む。値の無い古い版は `cocoon lock --download` のときだけ落として計算する |
| `download` | `asset_url` | — | 上流に SHA-256 が無いときだけ使う。`cocoon lock --download` のときだけ落として計算する |
| `json-list` | `manifest_url`, `asset_paths`, `asset_field`, `checksum_field` | — | 全リリースを載せた JSON から、`asset_field` が `asset_paths` のどれかと同じか `/` とそれで終わるオブジェクトを探し、`checksum_field` の SHA-256 を取る |
| `none` | — | — | fetch 可能な arch ごとの hash が無いプラグイン（pgp 検証、または 1 つのファイルとして落とさない `\| bash` インストーラ）。checksum は記録されない。`latest.type` が `github-release` なら、`cocoon lock` は新しい pin のリリース（タグは `strip_prefix` + 版）があるかを GitHub に尋ね、無ければ止まる |

### `[version].upstream_checksum` — lock が記録できない上流の checksum

source が無い、または `checksum.type = "none"` で `cocoon lock` が checksum を記録できない
のに、install スクリプトが `$CHECKSUM_<arch>` が空のとき上流の公開値（release JSON の
`sha256` 等）で検証し、取れなければ `exit 1` するなら、`[version]` に
`upstream_checksum = true` を書く（例: `cocoon plugin scaffold` の binary / archive の雛形から作ったプラグイン）。`cocoon gen` は
「検証なし」の警告ではなく情報を 1 行出す。逆に、公開値が無くて `WARNING: … verification
skipped` を出して続行するスクリプトでは書かない（既定 false）。`[version.source.checksum]` が
sidecar / shasums-file のプラグイン・`verify = "pgp"`・`version_capable = false` では
書けない（false でも拒否）。`cocoon plugin scaffold` の binary / archive の雛形は true を出す。

### `[version].shared_checksum` — どのアーキテクチャでも同じファイル

install スクリプトがアーキテクチャによらず同じファイルを落とすなら（URL に arch が入らない。
例: `android-sdk`・`nerd-fonts`）、`[version]` に `shared_checksum = true` を書く。`cocoon gen` が
片方だけの checksum を `$CHECKSUM_AMD64` と `$CHECKSUM_ARM64` の両方に入れるので、スクリプトは
ほかと同じく自分のアーキの変数を読む。`${CHECKSUM_ARM64:-$CHECKSUM_AMD64}` のような読み替えは
書かない（contracts_test が拒否する）。`verify = "pgp"`・`version_capable = false`・
`[version.source]` が `${arch}` を使うプラグインでは書けない。

### `${version}` / `${arch}` テンプレート

`asset_url` / `asset_name` / `asset_paths` / `manifest_url`（`shasums-file` だけ）では次を展開できる。
`latest` の `url`・`list_url`・`json-list` の `manifest_url`・`suffix` は書いたまま使うので、`${...}` があると拒否する:

- `${version}` — 解決後のクリーンなバージョン（先頭の `v` は付かない）。上流タグが
  `v` を持つ URL には **リテラルで** `v${version}` と書く。
- `${arch}` — `[version.source.arch]` の対応表で置換される arch トークン
  （例: node→`x64`、just→`x86_64`）。`amd64` / `arm64` の 2 キーを宣言する。
  `${arch}` を一切使わないなら `[version.source.arch]` ブロックは不要。

### カタログ実例

`text` + `sidecar`（`internal/plugin/catalog/go/plugin.toml`）:

```toml
[version.source.latest]
type = "text"
url = "https://go.dev/VERSION?m=text"
strip_prefix = "go"

[version.source.checksum]
type = "sidecar"
asset_url = "https://dl.google.com/go/go${version}.linux-${arch}.tar.gz"
suffix = ".sha256"

[version.source.arch]
amd64 = "amd64"
arm64 = "arm64"
```

`tab` + `shasums-file`（`internal/plugin/catalog/node/plugin.toml`）:

```toml
[version.source.latest]
type = "tab"
url = "https://nodejs.org/dist/index.tab"
lts_only = true

[version.source.checksum]
type = "shasums-file"
manifest_url = "https://nodejs.org/dist/v${version}/SHASUMS256.txt"
asset_name = "node-v${version}-linux-${arch}.tar.xz"

[version.source.arch]
amd64 = "x64"
arm64 = "arm64"
```

`github-release` + `shasums-file`（`internal/plugin/catalog/just/plugin.toml`）:

```toml
[version.source.latest]
type = "github-release"
repo = "casey/just"

[version.source.checksum]
type = "shasums-file"
manifest_url = "https://github.com/casey/just/releases/download/${version}/SHA256SUMS"
asset_name = "just-${version}-${arch}-unknown-linux-musl.tar.gz"

[version.source.arch]
amd64 = "x86_64"
arm64 = "aarch64"
```

`github-release` + `none`（`internal/plugin/catalog/uv/plugin.toml`、`installer` で per-arch hash を取らない）:

```toml
[version.source.latest]
type = "github-release"
repo = "astral-sh/uv"

[version.source.checksum]
type = "none"
```

source なし（`[version.source]` を持てない上流）の参考: `aws-cli`（バージョン無し
ダウンロード alias）/ `zig`（`master` のみ）。これらは `cocoon lock`
で `"latest"` がスキップされ（gen で installer が最新を解決、非再現）、install スクリプトは
空 `$PIN` で最新を解決すること。再現可能にしたいなら `[plugins].enable` 配列にインライン
（例: `"aws-cli=2.34.48"`）で厳密 pin する。

## ステップ 3: 既存プラグインを参考にする

カテゴリ別の参照ポイント:

| カテゴリ | 参考プラグイン | 学べること |
|:---|:---|:---|
| `binary`    | `internal/plugin/catalog/kubectl/`     | `dl.k8s.io` 直 download、ARCH 切替、`sha256sum -c -` 検証 |
| `binary`    | `internal/plugin/catalog/starship/`    | tar から単一抽出 + `install_user.sh` で rc 編集 |
| `installer` | `internal/plugin/catalog/bun/`         | `bun.sh/install` をファイルに取って走らせる + `[install].path` で PATH |
| `installer` | `internal/plugin/catalog/proto/`       | `moonrepo.dev/install/proto.sh` + `PROTO_HOME` |
| `apt`       | `internal/plugin/catalog/docker-cli/`  | サードパーティ apt repo 追加（keyring + `sources.list.d`）からの install |
| `apt`       | `internal/plugin/catalog/google-chrome/` | `.deb` を `apt-get install` |
| `dnf`       | `internal/plugin/catalog/docker-cli/`  | サードパーティ rpm repo 追加（`/etc/yum.repos.d/`、`$EL_RELEASE`）からの install |
| `dnf`       | `internal/plugin/catalog/session-manager-plugin/` | `.rpm` の署名を同梱の鍵で検証してから `rpm -i` |
| `archive`   | `internal/plugin/catalog/go/`          | `version_capable`、ARCH 切替、`/usr/local/go` ツリー展開 |
| `archive`   | `internal/plugin/catalog/zig/`         | 上流 `index.json` 経由でアセット名解決 |
| `archive`   | `internal/plugin/catalog/aws-cli/`     | `verify = "pgp"`、同梱署名鍵で in-script PGP 検証（SHA256 非公開の上流向け） |

`rtk` は同一プラグインが `installer` (raw.githubusercontent.com) と `binary`
(GitHub Release) の **2 method** を提供する catalog 唯一の例。Zscaler 等で
vendor ドメインが落ちる環境向けの「代替経路」設計の参考になる。

## ステップ 4: 契約テストと e2e に登録する

新規プラグインは次を更新する。契約テスト spec は **必須** — 忘れると `just ci` が落ちる。

- **契約テスト spec 行（必須）** — `internal/plugin/contracts_test.go` の
  `TestPluginContracts` の `specs` スライスに 1 行追加する。無いと
  `plugin "<id>" has no contract spec in TestPluginContracts` で `just ci` が失敗する。
  `requiresRoot` / `versionCapable` / `verify` / `upstreamChecksum` / `firstVolume` を
  `plugin.toml` と一致させ（`upstreamChecksum` は lock が checksum を記録できないプラグインで
  スクリプトの `verification skipped` の有無と照らされる）、`mustContain` で install スクリプトの要点（上流ドメイン・`sha256sum -c -`・
  `tlsv1.2`・`uname -m` 等）を pin、`mustNotContain` で
  `noPlaceholders` / `noApiNoJq` を否定する。
- **e2e** — プラグインは `e2e/docker-roundtrip.sh` が catalog から自動検出して全
  プリセットで enable するため、`.github/workflows/e2e.yml` の編集は不要。未 pin なら
  LATEST でテストされる（pin は必須ではない）。再現性のため version_capable は慣例的に
  `pin_entries` に `<id>=<version>` を追加する（pin できるのは version_capable のみ。
  非対応 id を入れると e2e が `not version_capable; it cannot be pinned` で fail-fast する）。
  plugin-e2e は、変えたプラグインを debian 12 と amazonlinux 2023（amd64 だけ）でビルドする。
- **init スナップショット（再生成が必要）** — `plugins-amd64-full` /
  `plugins-arm64-full` は catalog・`e2e/arm64-exclude.txt`・`pin_entries` から
  組み立てる。プラグインや pin を変えたら `just regen-snapshots` で golden
  （`testdata/init/plugins-*-full.cocoon.toml`）を再生成する。忘れると
  `just ci` が落ちる。
- **arm64 非対応** — amd64 をハードコード／fail-fast するプラグインは
  `plugin.toml` の `[metadata]` に `arches = ["amd64"]` を書き（`cocoon gen` が
  `checksum_arm64` を求めなくなる）、`e2e/arm64-exclude.txt` に `<id>` を追加する
  （`TestE2EExcludeIDsExist` が実在 id を、`TestArm64ExcludeMatchesAmd64OnlyPlugins` が
  arches との食い違いをガード）。追加漏れは arm64 で壊れたまま素通りする。
- **CI に重すぎるプラグイン** — 数 GB 級のダウンロードなどで自動の plugin-e2e に
  載せないプラグインは `e2e/plugin-e2e-exclude.txt` に `<id>` を追加する（PR・週次・
  plugin 未指定の dispatch から外れる。同じテストが実在 id をガード）。動作確認は
  `gh workflow run plugin-e2e.yml --ref <branch> -f plugin=<id>` で一度だけ行う。

## ステップ 5: ローカル検証

```bash
# 静的検査
shellcheck internal/plugin/catalog/<id>/install.<category>.sh

# strict TOML 検証 + 全 Go テスト
just ci
```

`internal/generate/dockerfile/plugins_test.go` 等の golden が差分になったら、
内容を確認した上で `just regen-snapshots` で更新する。

## ステップ 6: CHANGELOG を書く

`changelog` スキルの手順に従い、`CHANGELOG.md` と `docs/CHANGELOG.ja.md` の両方の `[Unreleased]` に追記する。

- プラグイン新規追加 → `### Added`
- 既存プラグインの挙動変更 → `### Changed`
- プラグイン削除 → `### Removed`

## 補足: 仕様で迷ったら

仕様面の質問（フィールドの意味、env 変数、層解決、
カテゴリの選び方の具体例）は **すべて [`site/ja/plugins.yaml`](../../../site/ja/plugins.yaml) で答えが出る**
ので、このスキルの中で重複説明しない。
