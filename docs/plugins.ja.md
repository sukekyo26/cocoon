# プラグイン

> [!WARNING]
> cocoon は v0.x（alpha）開発段階です。お使いになる場合は、1.0 までにプラグイン契約（`plugin.toml` スキーマ・install スクリプトに渡される環境変数・バージョン pin の形式）が変更され得ること、各リリースに breaking change が含まれうることをご了承のうえご利用ください。詳細は [CHANGELOG](CHANGELOG.ja.md) と README の「プロジェクトステータス」を参照してください。

このページは **プラグイン作成者向け** の単一ソースドキュメント。
`plugin.toml` のスキーマ、`install.<name>.sh` / `install_user.sh` の使い分け、
スクリプトに渡される環境変数、バージョン pin の契約を網羅する。

既存プラグインを単に有効化したいだけなら、設定ファイルの
`[plugins].enable` に id を並べるだけでよい。このページの残りは、
[コンテナの中で Chrome を起動する](#コンテナの中で-chrome-を起動する)を除いて、
プラグインを書く・改修する人のためのもの。

## プラグインとは

プラグインは Dockerfile ジェネレータが取り込む自己完結したインストーラ。
プラグインを説明し、インストール方式（method）を 1 つ以上宣言する
`plugin.toml` と、シェルスクリプトを持つ:

- `install.<name>.sh` は `plugin.toml` が宣言する method ごとに 1 つ必須で、
  `docker build` 中に実行される（選ばれた 1 つの method だけ）。
  `[install].requires_root` に応じて root または非特権ユーザーで動く。
- `install_user.sh`（任意）は **常に非特権ユーザー** として `install.<name>.sh` の後に
  実行される。root インストールとユーザー設定を分離する必要がある
  特殊ケースのためだけに存在する（後述の「`install.<name>.sh` と `install_user.sh` の使い分け」を参照）。

プラグインの目的は、cocoon 本体のジェネレータを小さく保ったまま
`[apt].packages` や `[dnf].packages` で済まないツール群を追加できるようにすること。

## 3 層 LayeredFS

プラグインは **project > user > embedded** の優先度で層的にロードされる。

| 層 | パス | 備考 |
|---|---|---|
| project  | `<workspace>/.cocoon/plugins/<id>/`              | 全層に勝つ。ディスク上に存在 |
| user     | `~/.cocoon/plugins/<id>/`                        | embedded に勝つ。ディスク上に存在 |
| embedded | `internal/plugin/catalog/<id>/` (cocoon ソースリポジトリ内、`go:embed` でバイナリにコンパイル) | バイナリに同梱。**単体バイナリでインストールしたユーザーのディスクには存在しない** |

project・user のプラグインのディレクトリは、ディスク上のどこかのディレクトリへの
シンボリックリンクでもよい。id を名乗るのは plugin id の形の名前（英小文字・数字・`-`、
英小文字で始まる）の物だけで、`.DS_Store`・`README.md`・`.git` などは無視する。
id の形の名前でディレクトリでない物（ファイル・切れたシンボリックリンク・ファイルへの
リンク）も下の層の同じ id のプラグインを隠し、それを読むコマンドはその場所を言って
止まる。層のディレクトリそのものと親の `.cocoon` は、無いかディレクトリ（ディレクトリへの
リンクでもよい）でなければならない。同 id のディレクトリは **マージされない** — 最高優先度の層がそのまま勝つ。
どの層が勝っているかは `cocoon plugin list` の `SOURCE` 列、
あるいは `cocoon plugin show <id>` で確認できる。

embedded プラグインを改変したい場合のサポート手順は
**`cocoon plugin scaffold <new-id>` で新しい id の雛形を生成し、
そこにロジックを移植する** こと。cocoon リポジトリのクローンを
持っているなら `cp -r internal/plugin/catalog/<id> ~/.cocoon/plugins/<id>/`
で embedded ソースを overlay に直接コピーする近道もある。
単体バイナリでインストールした場合は embedded ソースがディスク上に
存在しないため、この近道を使うには cocoon を `git clone` するか、
ソース tarball（GitHub Release のソースアーカイブ等）を展開する必要がある。

## ディレクトリ構成

```
plugins/<id>/
├── plugin.toml         # 必須
├── install.<name>.sh   # 必須 — [install.methods.<name>] 宣言ごとに 1 ファイル
└── install_user.sh     # 任意（plugin スコープ、選ばれた install.<name>.sh の実行後に走る）
```

すべてのプラグインは `plugin.toml` に少なくとも 1 つの
`[install.methods.<name>]` を宣言し、対応する `install.<name>.sh` を
配置する。method を 1 つしか持たないプラグインも `[install.methods.<name>]`
を 1 つ宣言する（後述の「method 名のカテゴリ規約」から `<name>` を選ぶ）。

カテゴリ語彙は `cocoon plugin scaffold --template <name>` のフラグ値
としても使われる。

プラグインの **install snippet**（生成 Dockerfile 上の
`# Install …` コメント + RUN ブロック）が出力されるのは、次のいずれかが
存在するときだけ:

- `install.<name>.sh`（少なくとも 1 本 — loader 必須）
- `install_user.sh`
- `[install.env]`

## method 名のカテゴリ規約

`[install.methods.<name>]` と対応する `install.<name>.sh` の `<name>`
は、catalog 全体で **下の表のカテゴリの語彙** に揃える。plugin 固有の名前
（例: `gh-cli`、`bun-sh`）は設定ファイルの `[plugins.methods]` を
読むユーザーに毎回 plugin.toml を見せる手間を強いる。

| カテゴリ | 選ぶ基準 |
|:---|:---|
| `binary`    | 単一 binary を /usr/local/bin 等に配置するだけ。tar/zip から「1 個だけ取り出す」も該当 (kubectl, helm, terraform, shellcheck) |
| `installer` | vendor のインストーラのスクリプトをダウンロードし、`bash`/`sh` で走らせる。失敗ドメインは vendor 固有 (bun.sh, sh.rustup.rs, mise.run, astral.sh) |
| `apt`       | apt repository 登録 or .deb 直 install (docker-cli, github-cli, google-chrome)。apt を使う image だけで動く |
| `dnf`       | rpm repository 登録 or .rpm 直 install (同じプラグイン)。dnf を使う image (`amazonlinux`) だけで動く |
| `archive`   | 複数ファイルの tar/zip を展開してディレクトリツリーを作る (bin + lib + share)、または archive 内 installer 実行 (go, node, zig, nerd-fonts, aws-cli) |

**catalog の plugin は必ずこの表のカテゴリから選ぶ。** `~/.cocoon/plugins/<id>/`
や `<workspace>/.cocoon/plugins/<id>/` のカスタムプラグインは、上記の
語彙に当てはまらない真に新しいインストール経路の場合に限り、validator
の文字種制約 (`^[a-z][a-z0-9_-]*$`) を満たす他の名前も技術的には使える
— ただしオーバーレイでもこの語彙を優先することを強く推奨。それ以外は
レビューで指摘する対象。

`apt` と `dnf` は組で宣言する。どちらを使うかは image で決まる
（[dnf を使う image](#dnf-を使う-image) 参照）。ほかのカテゴリは、
どの image でも動く。

`[install].volumes` のみを宣言したプラグイン（install hook も env も
無し）でも、生成成果物には影響する — `volumes` は別経路を通り、
install フェーズ冒頭の `mkdir -p` / `chown` ブロックと
`docker-compose.yml` の named volume 宣言を生む。プラグイン固有の
install snippet が出ないだけ。

## `plugin.toml` スキーマ

| Section | Field | Type | Default | 必須 | 意味 |
|---|---|---|---|---|---|
| `[metadata]` | `name`            | string             | —     | ✓ | 表示名。改行やタブなどの制御文字を含まない 1 行 |
| `[metadata]` | `description`     | string             | —     | ✓ | 短い説明文。上流 URL を埋め込まない — 専用フィールド `url` を使う |
| `[metadata]` | `url`             | string             | —     | ✓ | 上流プロジェクト URL (`https://...`、空白不可)。`cocoon init` のバージョン入力プロンプト、`cocoon plugin show` の `url:` 行、`cocoon plugin list` の `URL` 列で表示される |
| `[metadata]` | `arches`          | list of strings    | `["amd64", "arm64"]` |   | プラグインが入るアーキテクチャ。`amd64` と `arm64` から 1 つ以上、重複なし。`cocoon gen` はこのアーキテクチャの checksum だけを求め、`cocoon lock` もそれだけを取る。install スクリプトがほかのアーキテクチャで失敗するときに書く (`android-studio` と `flutter` は `["amd64"]`)。そのプラグインは `e2e/arm64-exclude.txt` にも足す。URL の中のアーキテクチャ名の対応表 `[version.source.arch]` とは別物 |
| `[apt]`      | `packages`        | list of strings    | `[]`  |   | `install.<name>.sh` の前に apt-get install されるパッケージ。`cocoon.toml` の `[apt].packages` と同じ検証を受ける。イメージによって名前が違うパッケージは `"a \| b"` と書ける（[`[apt]`](configuration.ja.md#apt) 参照） |
| `[dnf]`      | `packages`        | list of strings    | —     |   | dnf を使う image（`amazonlinux`）での同じもの。dnf の名前で書く（`xz-utils` でなく `xz`）。`cocoon.toml` の [`[dnf].packages`](configuration.ja.md#dnf) と同じ検証を受ける。`[apt].packages` があって `[dnf]` が無いプラグインは、その image で `cocoon gen` が止まる（[dnf を使う image](#dnf-を使う-image) 参照） |
| `[install]`  | `requires_root`   | bool               | —     | ✓ | true なら `install.<name>.sh` を root で実行、false なら非特権ユーザー |
| `[install]`  | `env`             | map<string,string> | `{}`  |   | install 後に出力される `ENV` 行。値内で先行 `ENV`/`ARG` を参照可。`PATH` はここには書けない。ディレクトリは `[install].path` に書く。`HOME`・`USER`・`USERNAME`・`CONTAINER_SERVICE_NAME` と `COCOON_*`・`COMPOSE_*` の名前も書けない。[`[env]`](configuration.ja.md#env) と同じく、前のものは cocoon かコンテナのユーザーが決め、`COMPOSE_*` はコンテナの中で走る `docker compose` が読む。利用者が [`[locale]`](configuration.ja.md#locale) で決める `TZ`・`LANG`・`LANGUAGE`・`LC_*` も書けない |
| `[install]`  | `path`            | list of strings    | `[]`  |   | プラグインが `PATH` に足すディレクトリ。探す順に並べる。各要素は `A-Z a-z 0-9 . _ + -` と `${USERNAME}`（使える変数はこれだけ）でできた絶対パスで、空の段・`.`・`..` の段と末尾の `/` は使えない。並びは cocoon が決める（[`PATH` に入るプラグインのディレクトリ](#path-に入るプラグインのディレクトリ)）。ツールのディレクトリは `$RC_FILE` ではなくここに書く |
| `[install]`  | `volumes`         | list of strings    | `[]`  |   | `/home/${USERNAME}/<名前>` 形式のユーザー所有パス。`<名前>` は `A-Z a-z 0-9 . _ -` の 1 段で、`.` 以外の文字を含む（先頭の `.` を除いた名前が Docker の volume の名前にもなるので `+` も不可）。各エントリは `mkdir -p` + `chown` され、永続化のため docker named volume として宣言される。Docker がイメージのファイルを名前付きボリュームへ写すのはボリュームが空のときだけなので、プラグインのツールを置くボリュームは `refresh_volumes` にも書く |
| `[install]`  | `refresh_volumes` | list of strings    | `[]`  |   | イメージが変わった後の最初のコンテナ起動で、イメージのファイルをボリュームへ写す `volumes` の項 (`~/.local` は常に写す)。利用者がボリュームに足したファイルは残り、何も消さない。イメージが持つファイルは上書きする。ツールそのものを置くボリューム (bun の `~/.bun`) を挙げる。コンテナの中でツールが自分で更新するボリューム (rust の `~/.rustup`) や、利用者が入れるパッケージを置くボリューム (node の `~/.npm-global`) は、上書きすると 2 つの版のファイルが混ざるので挙げない。各項は `volumes` にもあり（よって `volumes` の決まりに従い）、`.image-sync` でないこと。root で走る install がこれらのボリュームの中に作ったものは、ビルドの時にユーザーの持ち物になり、setuid・setgid のビットと file capability は落ちる |
| `[install]`  | `default_method`  | string             | —     | ✓ | 設定ファイルの `[plugins.methods]` で指定が無いときに採用される method 名。`[install.methods]` のキー名と一致する必要がある。`[install.methods]` 必須化のためこのフィールドも必須 (method 1 つだけのプラグインも 1 エントリ宣言する) |
| `[install.methods.<name>]` | `description` | string | — | ✓ | `cocoon init` の method ピッカーに表示される一行説明。`<name>` は `^[a-z][a-z0-9_-]*$` に一致し、対応する `install.<name>.sh` がディスクに存在しなければならない。**少なくとも 1 エントリ必須**。`<name>` は上記のカテゴリ語彙から選ぶ |
| `[install.extra_versions.<key>]` | `env`, `default` | inline table | — |   | ユーザーが上書き可能なサブコンポーネント版を宣言する。`<key>` は `^[a-z][a-z0-9_]*$`；`env` は install スクリプトに渡る変数名（`^[A-Z_][A-Z0-9_]*$`、予約 env 名と衝突不可）；`default` は `[plugins.options].<id>` で key が未指定のときに使われる値。詳細は「サブコンポーネントバージョン」節を参照 |
| `[version]`  | `version_capable` | bool               | —     | ✓ | true なら install スクリプトが `$PIN` を受け取りバージョン固定できる（後述の「バージョン対応プラグイン」を参照） |
| `[version]`  | `verify`          | string             | `"checksum"` |   | 整合性検証方式: `"checksum"`（install スクリプトが `$CHECKSUM_AMD64` / `$CHECKSUM_ARM64` を検証）または `"pgp"`（スクリプトが同梱署名鍵で in-script 検証し、workspace 側 checksum を取らない）。`version_capable = true` のときのみ意味を持つ |
| `[version]`  | `upstream_checksum` | bool             | `false` |   | `cocoon lock` がプラグインの checksum を記録できない（`[version.source]` が無い、または `checksum.type = "none"`）が、install スクリプトが `$CHECKSUM_<arch>` が空のときにリリースについて上流が公開する checksum でダウンロードを検証し、取れなければ失敗する場合に `true` にする（`cocoon plugin scaffold` の binary・archive の雛形から作ったプラグイン）。`cocoon gen` は検証なしの警告の代わりに情報を 1 行出す。`[version.source.checksum]` が checksum を解決する場合、`verify = "pgp"` の場合、`version_capable = true` でない場合は拒否する。設定した `plugin.toml` は古い cocoon では拒否される |
| `[version]`  | `shared_checksum` | bool             | `false` |   | install スクリプトがどのアーキテクチャでも同じファイルを落とし、1 つの checksum ですべてを検証できる場合に `true` にする（`android-sdk`・`nerd-fonts`）。`cocoon gen` は、片方だけの `checksum_amd64` か `checksum_arm64`（手書き、または `cocoon.lock` の値）を `$CHECKSUM_AMD64` と `$CHECKSUM_ARM64` の両方に渡し、どちらも無いときだけ警告する。手書きの 2 つが違えば、`cocoon gen`・`cocoon gen workspace`・`cocoon lock`・`cocoon lock --check` が止まる。スクリプトはほかのプラグインと同じく自分のアーキテクチャの変数を読む。`verify = "pgp"` の場合、`version_capable = true` でない場合、`[version.source]` が `${arch}` を使う場合（アーキテクチャごとに別のファイルを取る）は拒否する。設定した `plugin.toml` は古い cocoon では拒否される |

strict unmarshal: 未知のトップレベルフィールドや既知セクション内の
未知キーは loud に拒否される。プラグインの読み込みで
`使えないキーまたはテーブルがあります` と、キーの下に
`このキーは使えません` が出たら、`plugin.toml` 内で改名・削除された
フィールドが残っている合図 —
このページの最新スキーマと照合する。

### `PATH` に入るプラグインのディレクトリ

cocoon は、有効なプラグインの `[install].path` を集め、各ディレクトリを
1 回ずつ、自分で並べる:

- **イメージ（`ENV PATH`）**: プラグインの install の後に 1 行で、
  イメージの `PATH` の後ろに足す。root と非対話シェル（`bash -c`・
  `docker exec`・スクリプト）でもプラグインのツールは見つかるが、
  イメージ（元のイメージかパッケージ）にも同じ名前のコマンドがあれば、
  そちらが先に見つかる。このうちユーザーの物のディレクトリ
  （`/home/${USERNAME}/…` と、flutter・android-sdk がユーザーに渡す木）
  もあるので、root がプラグインのコマンドを名前で打つと、ユーザーが書ける
  ディレクトリから走る。`su -`・`sudo -i`・`sudo` では、root にこれらは
  入らない（`bash -l` は Ubuntu と Amazon Linux では残す）。
- **対話シェル**: rc ファイルが、ディレクトリを前に置くファイルを読む。
  VS Code の端末では、プラグインのツールが先に見つかる。bash と sh のログインシェル
  （`bash -lc`）と、`su - <user>`（どのログインシェルでも）でも前に来る。
  Debian の `/etc/profile` や `su -` が外したイメージのディレクトリを、
  `/etc/profile.d/cocoon-path.sh` が前に戻すため。
- **ビルド中の install スクリプト**: 各 `install.<name>.sh` の RUN には、
  それより前に入ったプラグインのディレクトリを `PATH` の前に置いて渡す。
  `install_user.sh` には全部のプラグインの分を渡す。前に入ったプラグインの
  ツールは、名前で呼べる。

プラグインどうしでは、後に入るものが前に来る（root の要るプラグインが先に
入り、それぞれの組の中は `[plugins].enable` の順）。プラグインの中は書いた順。
ディレクトリは書いた文字で比べるので、共有するもの
（`/home/${USERNAME}/.local/bin`）は同じ綴りで書く。`${USERNAME}` 以外の
変数を拒むのは、rc の側はビルドの後に動き、そこで分かるのはユーザー名だけ
だから。`$GOPATH/bin` は `/home/${USERNAME}/go/bin` と書く。バージョンを
名前に含む入れ先は、決まった名前のリンクを張り、そちらを書く。

`[install.env]` の `PATH` は拒み、代わりに書く `[install].path` の行を示す。

## `install.<name>.sh` と `install_user.sh` の使い分け

ほぼ全プラグインは `install.<name>.sh` だけで済む。`install_user.sh` を
書くべきは次の **両方** が成立する場合に限る:

1. `[install].requires_root = true`（`install.<name>.sh` が root で動く）かつ
2. プラグインがユーザー所有ファイル（`~/.bashrc`、
   `~/.config/<tool>/`、`~/.local/share/`、…）に書き込むか、
   非特権ユーザーで実行すべき初期化コマンド（`<tool> init`、
   `git clone ~/.<tool>`、`conda init bash`、…）を走らせる必要がある。

なぜ分けるか: root で走るスクリプトでは `~`・`$HOME`・`$RC_FILE` が
`/root` の下を指すので、そこに書いた行はユーザーのシェルに届かない。
`/home/<user>` の下に作ったファイルは所有者が root になり、ユーザーが
編集できない。`install_user.sh` はユーザーで走るので、ユーザーの
シェルの設定はそこに書く。

### 判断マトリクス

| 状況 | 選択 |
|---|---|
| `requires_root = false`、rc 編集なし | `install.<name>.sh` のみ |
| `requires_root = false`、rc 編集あり（`PATH` は除く。`[install].path` に書く） | `install.<name>.sh` のみ — 中で `cocoon_rc_add` で `$RC_FILE` に行を足す |
| `requires_root = true`、`apt-get` / `dnf` / `/usr/local/bin` のみ | `install.<name>.sh` のみ |
| `requires_root = true`、rc 編集 / `~/.config/<tool>` 書込 / `<tool> init` | `install.<name>.sh` **と** `install_user.sh` |

### 具体例

| プラグイン | `install.<name>.sh` の役割 | `install_user.sh` の役割 |
|---|---|---|
| starship（実在）              | `/usr/local/bin/starship` を root で配置                          | `$RC_FILE` に `eval "$(starship init …)"` を `cocoon_rc_add` で user で足す |
| fzf（仮想例）                 | `apt-get install fzf` (root)                                       | `git clone https://github.com/junegunn/fzf.git ~/.fzf && ~/.fzf/install --bash` (user) |
| oh-my-zsh（仮想例）           | `apt-get install zsh` (root)                                       | 上流インストーラを実行して `~/.oh-my-zsh` を user で展開 |
| miniconda（仮想例）           | `/opt/conda` を root で展開                                       | `conda init bash` で `$RC_FILE` に複数行のブロックを user で追記（ツール自身が書く行は `cocoon_rc_add` を通らない） |

rc 編集も user 所有 config の書き込みも要らないなら `install_user.sh`
は不要で、catalog のプラグインの多くは持たない。

## 複数インストール方式（`[install.methods]`）

すべてのプラグインは少なくとも 1 つの `[install.methods.<name>]` を
宣言する。複数のインストール経路を提供したいプラグインは、単に
複数エントリを宣言すればよい。宣言した `<name>` ごとに対応する
`install.<name>.sh` がディスクに必要 (loader が enforce)。

```toml
# plugin.toml — rtk は 2 method
[install]
requires_root = false
default_method = "installer"

[install.methods.installer]
description = "Install via the upstream install.sh (default)"

[install.methods.binary]
description = "Direct binary from GitHub Releases (no curl|sh)"
```

対応する `install.installer.sh` / `install.binary.sh` を置けば、2 つの
インストール経路が選べるようになる。選択は設定ファイルに保存される:

```toml
[plugins.methods]
rtk = "binary"  # ここに無いプラグインは default_method を使う
```

`cocoon init` は、選んだ image で動く method が **2 つ以上** あるプラグインに
対してのみ per-plugin の method ピッカーを表示する (ほかは選択肢が無い)。
`apt` と `dnf` が同じ image で動くことは無いので、この 2 つだけのプラグインでは
出ない。ピッカーの初期選択行は、聞かれなくても cocoon が選ぶ method なので、
推奨どおりで良ければそのまま Enter で確定。

選ばれたスクリプトには通常の env (`$PIN` / `$CHECKSUM_AMD64` /
`$CHECKSUM_ARM64` / `$RC_FILE` / `$LOGIN_SHELL`) に加えて、次の値が渡される:

| 変数 | 意味 |
|---|---|
| `$COCOON_INSTALL_METHOD` | 選ばれた method 名（例: `"binary"`）。全プラグインが `[install.methods]` を宣言するため常にセットされる |

**複数 method を持つプラグイン**のスクリプトは
`: "${COCOON_INSTALL_METHOD:?missing}"` で fail-fast し、さらに自分の期待値と
一致しなければ即 exit する作りにしておくと、スクリプトを rename した後に
設定ファイル側の旧参照が残っていても誤ったアーティファクトを引っ張る前
に検出できる。**シングル method プラグイン**はこのチェック不要 — loader の
`[install.methods]` 必須化により `$COCOON_INSTALL_METHOD` は必ずセットされ、
間違える対象の sibling スクリプトも存在しない。実装例は
`internal/plugin/catalog/rtk/install.installer.sh` と
`install.binary.sh`。

**pin / checksum のスコープ。** バージョン pin は `[plugins].enable` 配列に
インライン（例: `"go=1.23.4"`）で書かれ、**プラグイン単位（method 別ではない）**
で保持される — catalog の `plugin.toml` を method 別 checksum で肥大化させない
という catalog 側のポリシー。per-arch checksum は設定ファイルではなく
`cocoon lock` が `cocoon.lock` に記録する。method を切り替えるときは `cocoon lock`
を再実行して記録済み checksum を更新する。さもないと install スクリプトの
`sha256sum -c -` が新しいアーティファクトと合わず落ちる。

**3 層オーバーレイ。** 現状の method 解決は **同一 layer 内で完結** する
方式のみ対応 — `plugin.toml` と全 `install.<name>.sh` が同じ layer
（embedded / user / project）に揃っている必要がある。method スクリプト
だけ別 layer に置く運用は未対応。

## dnf を使う image

`image = "amazonlinux"` はパッケージを dnf で入れ、ほかの image は apt を
使う。dnf での入れ方は `plugin.toml` に書く。

- **パッケージ。** `[apt].packages` を書いたら、dnf の名前で
  `[dnf].packages` も書く。dnf では何も要らないときは、見出しの `[dnf]`
  だけを書く。確かめたうえで要らない、という意味になる。`[dnf]` が無いと、
  そこで何が要るか cocoon には分からないので、`amazonlinux` では
  `cocoon gen` と `cocoon lock` が止まる。どの image でもパッケージの
  要らないプラグインは、どちらも書かない。
- **method。** `apt` があるなら、`[install.methods.dnf]` と
  `install.dnf.sh` を足す。`default_method = "apt"` はそのままでよい。
  apt の無い image では、cocoon が `dnf` を選ぶ。`apt` しか無いと、
  `amazonlinux` では `cocoon gen` と `cocoon lock` が止まる。
  `binary`・`installer`・`archive` のスクリプトはどちらでも動く。その中で
  パッケージを入れるなら、
  `if command -v apt-get >/dev/null; then … else dnf install …; fi` と分ける。
- **CPU の種類。** `uname -m` で調べる。`dpkg` は無い。

```toml
# plugin.toml — ベンダー自身のリポジトリから入れる
[apt]
packages = ["gnupg", "xz-utils"]

[dnf]
packages = ["gnupg2", "xz"]

[install]
requires_root = true
default_method = "apt"

[install.methods.apt]
description = "Vendor's apt repository"

[install.methods.dnf]
description = "Vendor's rpm repository"
```

リポジトリを足す `install.dnf.sh` は、次のように書く:

```bash
cat >/etc/yum.repos.d/mytool.repo <<EOF
[mytool]
name=My Tool
baseurl=https://example.com/rpm/el${EL_RELEASE}/\$basearch
enabled=1
gpgcheck=1
gpgkey=https://example.com/rpm/key.asc
skip_if_unavailable=0
priority=10
EOF
dnf install -y --setopt=install_weak_deps=False --allowerasing mytool
```

- `EL_RELEASE` は、image に合う rpm の Enterprise Linux の版（Amazon Linux
  2023 では `9`）。Enterprise Linux 用の rpm はあるが Amazon Linux 用は無い
  ベンダーのために使う。渡されるのは `dnf` の method だけ。
- `gpgcheck=1` と `gpgkey` で、ベンダーの署名の無いパッケージを断る。
- `skip_if_unavailable=0` で、リポジトリにつながらないときにビルドが止まる。
  起動したコンテナの中の `dnf install` も、つながるようになるか、利用者が
  `--disablerepo=<id>` を付けるまで、全部止まる。
- `priority=10` は Amazon Linux 自身のリポジトリと同じ値で、版の高い方が
  入る。既定の 99 のままだと、両方にあるパッケージは、版を書かない限り、
  足したリポジトリからは入らない。
- `--allowerasing` は、イメージにある小さい版を完全な版に置き換えられる
  ようにする（`curl-minimal` を `curl` に）。

自分でダウンロードした `.rpm` のファイルの署名を、dnf は確かめない。入れる前に
`sha256sum -c -` か `gpg --verify` で確かめる。

## install スクリプトに渡される環境変数

`cocoon gen` は `install.<name>.sh` も `install_user.sh` も `.devcontainer/plugins/<id>/`
（`[workspace]` に `plugin_scripts = "inline"` と書けば Dockerfile の中）に書き、Dockerfile がそれぞれを `RUN` にマウントして、そのファイルを `bash` で走らせる。
標準入力は空で、ファイルは `/tmp` の外に読み取り専用でマウントされる。BuildKit と
`/bin/sh` は本体に触れない — bash より前に `${VAR}` の置換は **行われない**。**bash がスクリプトを実行する時点で、
自身の環境変数を使って `$VAR` を展開する。** プラグイン作者は `${USERNAME}`
や `$RC_FILE` などを普通に書けばよい — bash 実行時に解決される。

その bash の環境は次の 2 ソースから作られる:

- **Per-RUN env prefix**: ジェネレータが生成 Dockerfile の `bash …` 行に
  `NAME="value"` ペアを前置する (例: `RC_FILE="…" bash <スクリプト>`)。
  この変数バインドはその RUN ステップの中だけ有効。
- **Dockerfile `ARG` の env 昇格**: BuildKit は Dockerfile で宣言された
  `ARG` 値を後続 `RUN` 命令の実環境変数として昇格させる (内部用の
  特殊キーを除いて)。`ARG USERNAME` の宣言があれば `$USERNAME` は
  per-RUN prefix なしでも bash から参照できる。

| 変数 | ソース | 意味 |
|---|---|---|
| `RC_FILE`        | per-RUN env、常に | スクリプトを走らせるユーザーのホームにある、login-shell の rc ファイルの絶対パス。コンテナユーザーで走るスクリプトでは `/home/<user>/.bashrc` か `/home/<user>/.zshrc`。`requires_root = true` の `install.<name>.sh` では root のもの（`/root/.bashrc` など）を指し、ユーザーのシェルは読まない。ユーザーのシェルの設定は `install_user.sh` から書く。ユーザーの rc はホーム直下でボリュームの外にある。シェルの設定はプラグインの `volumes` の下でなくここに書くと、作り直したときに届く |
| `LOGIN_SHELL`    | per-RUN env、常に | `bash` / `zsh` |
| `TAR_OPTIONS`    | per-RUN env、常に | `--no-same-owner`。root の RUN の GNU tar がアーカイブの持ち主を保たないようにする（tarball の uid がコンテナユーザーの uid と同じことがある）。わざと持ち主を保つときは、その tar のコマンド行に `--same-owner` を付ける（`TAR_OPTIONS` より優先される）。効くのは RUN が直接走らせる GNU tar だけで、`sudo tar` では落ち（sudo が環境を消す）、ほかの展開（bsdtar、Python の `tarfile`、`unzip -X`）は読まない。それらで root に置くときは、展開の後に自分で持ち主を直す |
| `CURL_HOME`      | per-RUN env、常に | 止まったダウンロードを `curl` に諦めさせる `.curlrc` のあるディレクトリ。30 秒つながらないか、60 秒の間 1 バイトも届かなければ打ち切る。スクリプトにそのためのフラグは要らず、スクリプトが走らせるインストーラの中の `curl` にも効く。`--retry` は、1 回ごとに同じだけ待つ。1 つのダウンロードだけ長く待つには、その `curl` に `--speed-time <秒>` を付ける（コマンド行が優先される）。スクリプトを走らせるユーザーのホームに `.curlrc` か `.config/curlrc` があれば（`[container.skel]` で入れたときなど）空になり、`curl` はそのファイルを読み、cocoon の上限は付かない。`sudo curl` にも届かない（sudo が環境を消す）ので、そのコマンド行に上限を付ける |
| `USERNAME`       | Dockerfile `ARG`、常に | コンテナ内の非特権ユーザー名（生成 Dockerfile 冒頭の `ARG USERNAME` を BuildKit が env に昇格させる） |
| `PIN`            | per-RUN env、`[version].version_capable = true` のときのみ | 設定ファイルの `[plugins].enable` 配列の `<id>=<version>` 要素の値（例: `"go=1.23.4"` → `PIN="1.23.4"`）。版の無い id で lock エントリも無いときは空で、upstream 最新を使う |
| `CHECKSUM_AMD64` | per-RUN env、`version_capable = true` かつ `verify = "checksum"` のときのみ | `cocoon.lock` の amd64 アーティファクト `sha256`。`cocoon lock` 実行前は空（その場合スクリプトは上流公開 checksum で検証し、上流が公開していない場合のみ警告）。`verify = "pgp"` プラグインには渡されない |
| `CHECKSUM_ARM64` | 同上 | arm64 アーティファクトの `sha256` |
| `EL_RELEASE`     | per-RUN env、`dnf` の method のときのみ | image に合う rpm の Enterprise Linux の版。Amazon Linux 2023 では `9`。[dnf を使う image](#dnf-を使う-image) を参照 |
| `<EXTRA_ENV>`    | per-RUN env、`[install.extra_versions]` で宣言されたときのみ | 宣言された subcomponent 版ごとに 1 つの env が出る。プラグイン側で env 名と default を宣言し、ユーザーは設定ファイルの `[plugins.options].<id>` インラインテーブルに同じキー名を書いて値を上書きできる（例: `android-sdk = { api_level = "36" }`。主バージョンは `[plugins].enable` に `"android-sdk=..."` として別途 pin）。`list = true` で宣言されたつまみは配列を受け取り、空白 1 つで連結される。予約 env 名（上記と `PATH`・`HOME`・`USER`・`USERNAME`・`CONTAINER_SERVICE_NAME`・`COCOON_*` の名前）と衝突する env 名は宣言できない。詳細は後述の「サブコンポーネントバージョン」節を参照 |

ホスト側での評価は一切行われない — bash はビルド環境内で本体を実行し、
その環境変数は上記 2 ソースから組み立てられる。

### rc ファイルに行を足す

`$RC_FILE` に行を足すときは、`>>` でなく `cocoon_rc_add` を使う:

```bash
cocoon_rc_add "eval \"\$(mytool init $LOGIN_SHELL)\""
```

`cocoon_rc_add LINE` は、`$RC_FILE` に前後の空白を除いて `LINE` と同じ行が
無いときだけ、`LINE` を足す。`if`・`case`・関数の中に字下げされた同じ行も、
既にあるとみなす。そのため、`[[container.skel]]` の dotfiles やツール自身の
インストーラーが書いた行は 2 回入らない。コメントにした行（`# eval …`）は
同じ行とみなさない。`LINE` は渡したとおりに書き、ファイルの末尾に改行が
無ければ先に改行を足し、ファイルが無ければ作る。

1 回の呼び出しに 1 行を、引用符で囲んだ 1 つの引数で渡す。行ごとに判定する
ので、何行にもわたる設定（`if …; then …; fi`）は 1 行に書く。引数が 1 つで
ない呼び出しと、改行を含む行・空白だけの行は、理由を出して 1 を返す。
`set -e` のスクリプト（`cocoon plugin scaffold` の雛形はそう）では、それで
ビルドが止まる。

`cocoon gen` は、この関数を（コメントでない行で）呼ぶ install スクリプトの頭に
定義を書き足す。`.devcontainer/plugins/<id>/` でも `plugin_scripts = "inline"`
でも同じなので、どの層のプラグインからも呼べる。cocoon の外で走らせた
スクリプトには、この関数は無い。

### ダウンロードはファイルに取る

何かをダウンロードする `curl` には必ず `-o <ファイル>` を付け、そのファイルを
`bash`・`sed`・`jq` に読ませる:

```bash
curl -fsSL --retry 3 --retry-all-errors https://example.com/install.sh -o /tmp/mytool-install.sh
bash /tmp/mytool-install.sh
rm /tmp/mytool-install.sh
```

ダウンロードの中身を標準出力で受けない。`curl … | bash` も、`X=$(curl …)` も、
`curl … > ファイル` も使わない。`--retry` を付けた `curl` は、途中で切れた
ダウンロードを初めから取り直す。`-o` のファイルは先に空に戻すが、標準出力へ
もう書いた分は取り消せないので、前半が 2 回届く。

「最新」の URL の転送先だけを聞くのはよい。中身は `-o /dev/null` に捨てるため:
`X=$(curl -fsSLI -o /dev/null -w '%{url_effective}' …)`。

## バージョン対応プラグイン（`version_capable = true`）

versioned プラグインは次の契約を守る:

- `$PIN` を読みバージョンとして使う。空なら upstream 最新に
  fallback（curl リダイレクト・GitHub API など）。
- `uname -m`（`x86_64` か `aarch64` を出す）でアーキを判定し、対応する
  アーティファクトを選ぶ。組み込みのプラグインと同じく `amd64` / `arm64` で
  受けるには、`ARCH="$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')"`
  と書く。
- ダウンロードを検証する。方式は `[version].verify` で選ぶ:
  - `verify = "checksum"`（既定）— ユーザーが checksum を pin した場合
    （amd64 なら `$CHECKSUM_AMD64`、arm64 なら `$CHECKSUM_ARM64`。
    `shared_checksum = true` のプラグインは両方に同じ値が入る）はそれで検証する。pin が無い
    場合は、**上流がリリースと共に公開する checksum**（`.sha256` /
    `.sha256sum` サイドカー、`checksums.txt` / `SHA256SUMS` マニフェスト、
    または上流リリース JSON の `shasum` / `sha256` フィールド）をアーティ
    ファクトと同じ上流から取得して検証する。一部の上流はリリースに
    checksum のファイルを付けておらず（例: `shfmt` / `shellcheck`）、その場合は
    checksum 未記録の限り **明示的に WARNING を出力** して続行する（無言で
    スキップは決してしない）。検証付きでビルドするには `cocoon lock` を実行する。
    `[version.source.checksum].type = "github-asset"` なら、GitHub の API が
    リリースのファイルに付けている SHA-256 を記録し、GitHub に値が無ければ
    `--download` を付けたときに計算して記録する。SHA-256 をどこにも公開していない
    上流には、`type = "download"` とファイルの URL の `asset_url` を書く
    （`android-sdk`）。記録するのは `cocoon lock --download` のときだけ。
    `type = "json-list"` なら、全リリースを載せた JSON を `manifest_url` から読む
    （`flutter`・`zig`・`android-studio`）。どの深さでも、`asset_field` の値が
    `asset_paths` のどれかと同じか、`/` とそれで終わるオブジェクトを探し、その
    `checksum_field` の SHA-256 を取る。`asset_paths` では、`<version>-<codename>`
    の形の pin のために `${version_before_dash}` と `${version_after_dash}` も使える。
    一覧に無い版では `cocoon lock` が止まる。
    この checksum があれば、`[version.source.latest]` も `type = "json-list"` に
    できる（`android-studio`・`flutter`）。同じ一覧で `version_field` と `channel_field` の両方を
    持つオブジェクトのうち、channel が `channels` にある中で番号がいちばん大きい版を選び、
    コードネームは `asset_paths` に合うファイルの名前から取る。このとき `asset_paths` は、
    `${arch}` を含まないもの 1 つだけにする。その版を読めなければ、古い版を lock せずに
    `cocoon lock` が止まる。`v1.12.13+hotfix.9` のような、数字とドットだけでない版は
    選ばない。番号がいちばん大きい版より小さければ無視し、そうでなければ `cocoon lock` が
    止まる。版の公開日を `December 7, 2026` か `2026-12-10T23:52:27Z` の形で持つ欄の名前を
    `date_field` に書けば、
    [`min_release_age_days`](configuration.ja.md#min_release_age_days) も使える。
    `[version.source.latest]` は省ける。省くと、`cocoon lock` は pin した版だけを
    lock する。
    `latest.type = "sdk-repository"` なら（`android-sdk`）、`cocoon lock` は Android SDK の
    パッケージの一覧の XML を `url` から読み、path が `field`（`"cmdline-tools;latest"`
    など）のパッケージを選ぶ。版は、そのファイル名の、`checksum.asset_url` で
    `${version}` にあたる所の数字。`checksum.type` は `sidecar` か `download` にする。
    プレビュー、obsolete のパッケージ、安定版でないチャンネルは選ばない。一覧に
    そのパッケージが無ければ `cocoon lock` が止まる。
    [`min_release_age_days`](configuration.ja.md#min_release_age_days) も使える。古い版は
    同じ一覧から探し、公開日はファイルの `Last-Modified` から読む。
    `latest.type` が `text` か `json-field` なら、`[version.source.releases]` の
    `repo` に GitHub のリポジトリを書く（タグに接頭辞があれば `strip_prefix = "v"`
    のように書く）。[`min_release_age_days`](configuration.ja.md#min_release_age_days) が
    版の公開日を調べるのに使う。版が GitHub に無いなら、`repo` の代わりに `list_url` に、
    すべての版を `strip_prefix` と `strip_suffix` に挟まれた文字列として持つ JSON の
    URL を書く。公開日は、`checksum.asset_url`（`${version}` が要る。
    `checksum.type` は `sidecar` か `download`）のファイルの `Last-Modified` から読む
    （`go`・`dart` が例）。組み込みのプラグインの上書きにも写す。同じ id の層は
    合わせない。
    `latest.type` が `github-release` で `checksum.type` が `none` なら、`cocoon lock` は
    新しい pin ごとに、タグが `strip_prefix` + 版のリリースがあるかを GitHub に尋ね、
    無ければ止まる。非公開のリポジトリでは `GITHUB_TOKEN` を設定する（無いと GitHub は
    リリースが無いと答える）。リリースの無いタグからも入れる、古いタグの接頭辞が違う、
    または GitHub のリリースより先に配布されるプラグインでは、`[version.source]` を
    外す。pin は尋ねずに lock され、版を固定していないときは lock されなくなる。
    上流が checksum を公開していても、プラグインに `[version.source]` が
    無い場合や、resolver が上流の形式を読めない場合は、`cocoon lock` は
    記録できない。そのプラグインのスクリプトが上流の値で検証し、取れなければ
    失敗するなら、`[version]` に `upstream_checksum = true` を書く。
    `cocoon gen` は検証なしの警告ではなく情報を 1 行出す。値を記録するには、
    上流が載せている値を `[plugins.options]` に写す。
    この取得 checksum 経路は CDN/mirror の破損や
    取り違えを防ぐが、それ単体では上流が完全に侵害された場合の証明には
    ならない — それが必要なら `cocoon lock` で checksum を記録するか
    `verify = "pgp"` のプラグインを選ぶこと。
  - `verify = "pgp"` — SHA256 を公開せず detached 署名のみ配布する
    upstream 向け（例: AWS CLI）。スクリプトは install スクリプトに
    同梱した署名鍵で in-script 検証する。`$CHECKSUM_AMD64` /
    `$CHECKSUM_ARM64` は渡されず、その種のプラグインは checksum を
    一切持たない。

ユーザー側は `[plugins].enable` 配列にインラインでバージョンを pin する —
バージョンは id と同じ要素の `=` の直後に書く。checksum はここには記録せず、
`cocoon.lock` に存在する（`cocoon lock` 経由）:

```toml
[plugins]
enable = [
    "go=1.23.4",
    "aws-cli=2.34.48",   # verify = "pgp" — checksum は cocoon.lock が扱う
]
```

`cocoon plugin pin <id> <ref> --write` がこの要素を upsert する。
フラグ詳細は `docs/commands.ja.md` 参照。

`version_capable = false` のプラグインは pin できない。`cocoon gen` と
`cocoon lock` はそのプラグインの `<id>=<version>` 要素で止まり、`cocoon plugin pin`
もエントリを出力しない。

### サブコンポーネントバージョン（`[install.extra_versions]`）

主アーティファクト（`$PIN` で固定）の他に、別バージョンを後付けで取得
するプラグインもある。Android SDK の `cmdline-tools` (pin) +
`platforms;android-<level>` / `build-tools;<ver>`（別々に選びたい）が
典型例。

サブコンポーネントをユーザーが上書き可能な「つまみ」として公開するには
`[install.extra_versions]` で宣言する:

```toml
[install.extra_versions]
api_level      = { env = "ANDROID_SDK_API_LEVEL",      default = "35" }
build_tools    = { env = "ANDROID_SDK_BUILD_TOOLS",    default = "35.0.0" }
extra_packages = { env = "ANDROID_SDK_EXTRA_PACKAGES", default = "", list = true }
```

- **キー名**（`api_level`, `build_tools`）— ユーザーが
  `[plugins.options].<id>` 内に書く名前。`^[a-z][a-z0-9_]*$` に一致。
  `checksum_amd64`・`checksum_arm64` は使えない（`[plugins.options]` では
  プラグインの checksum を決めるキーなので）。
- **`env`** — install スクリプトが読む環境変数名。`^[A-Z_][A-Z0-9_]*$`、
  予約 env 名（前述）や `extra_versions` 内の他の `env` と衝突不可。
- **`list`** — 省略可・既定 `false`。単一のバージョン文字列ではなく、
  空白を含まないトークンのリストであることを示す。設定ファイル側は配列で
  書ける（`extra_packages = ["emulator", "system-images;android-36;google_apis;x86_64"]`）。
  値は空白 1 つで連結されてから `env` に渡り、install スクリプト側で
  分割する（`read -r -a PKGS <<<"$ANDROID_SDK_EXTRA_PACKAGES"`）。
  空文字列や空白を含む要素はこの往復で失われるため拒否される。
  `list = true` のときに限り `default` を空にできる（「追加なし」の意味）。
- **`default`** — 必須・非空（`list = true` のときのみ空を許す）。設定ファイルで未指定時に使われる値。
  install スクリプトは env がセットされている前提で書く
  （`: "${ANDROID_SDK_API_LEVEL:?...}"` などで fail-fast）。
  `default` も workspace 側の override も `"` / `\` / `\n` / `\r` /
  `$` / backtick を含む値は拒否される（値は Dockerfile の RUN
  プレフィックス `KEY="..."` に展開されるため、前 4 文字は shell
  quoting を破壊し、`$` / backtick は parameter / command substitution
  を引き起こしてリテラルなバージョン文字列として渡らなくなる）。

ユーザー側設定ファイルでは `[plugins.options]` インラインテーブルの
サイドテーブルで上書きし、プラグイン自身のバージョンは `[plugins].enable`
配列に書く:

```toml
[plugins]
enable = [
    "android-sdk=14742923",   # cmdline-tools のバージョン（→ $PIN）
]

[plugins.options]
android-sdk = { api_level = "36", build_tools = "36.0.0", extra_packages = [
    "emulator",
    "system-images;android-36;google_apis;x86_64",
] }
```

`[install.extra_versions]` で宣言されていないキーが書かれていると
`cocoon gen` と `cocoon lock` はそのキー（`plugins.options.<id>.<key>`）を名指して止まる（typo
（例: `api_levle = "..."`）が default に落ちないようにするため）。
`list = true` で宣言されていないキーに配列を書いた場合も同様に止まる。
複数トークンに連結された値が黙って通ることはない。
`cocoon plugin pin <id> <ref> --write` は `enable` 配列のバージョン pin
のみを書き換え、プラグインの `[plugins.options]` エントリには触らない。

## Catalog ツアー

自作プラグインの参考にできる embedded プラグイン:

- **`go`** — `archive` メソッド + `[install.env]` 多用。
  `$PIN` + `$CHECKSUM_*` + アーキ分岐の典型。
- **`docker-cli`** — `apt` と `dnf` の 2 メソッド。それぞれサードパーティの
  リポジトリ (keyring + `sources.list.d`、または `$EL_RELEASE` を使う
  `/etc/yum.repos.d` のファイル) を追加してインストールする。ベンダーの
  リポジトリから入れるプラグインの参考に。既定では無効。利用時は明示的に有効化し、
  クライアントがホスト daemon に到達できるよう `[container].docker_socket = true`
  も設定すること。
- **`session-manager-plugin`** — `apt` と `dnf` の 2 メソッド。パッケージの
  ファイルをダウンロードし、入れる前にベンダーの署名を `gpg --verify` で確かめる。
- **`proto`** — `installer` メソッド。upstream installer に任せる
  最小構成だが `$PIN` で版指定はする。
- **`starship`** — `binary` メソッドで、`install_user.sh` も持つ。
  root → user 境界の見本として両ファイルを併読する。
- **`lazygit`** — `binary` メソッド、`[install.env]` 無し。
  versioned プラグインの最小構成。
- **`rtk`** — 2 メソッド (`installer` + `binary`) を持つ。
  `install.installer.sh` / `install.binary.sh` を併読すると、multi-method 専用の
  `$COCOON_INSTALL_METHOD` fail-fast パターンが見られる。
- **`android-sdk`** — `archive` メソッド。ZIP を取得した上で同じ RUN 内で
  追加のインストーラ (`sdkmanager`) を走らせる例。`[install.extra_versions]`
  の参考にもなる: `commandline-tools` の `pin` とは独立に platform /
  build-tools のバージョンをユーザーが指定できるよう `api_level` /
  `build_tools` を宣言している。さらに `list` 種別の `extra_packages` で
  任意の `sdkmanager` パッケージ（`emulator` / `system-images;...` /
  `ndk;...`）を追加できる。emulator 約 800 MB・システムイメージ約 2.5 GB と
  大きく、ビルド専用イメージには不要なので既定は空。`emulator` か、emulator も
  一緒に入るシステムイメージを指定すると、実行に必要な共有ライブラリ（`libdrm2` /
  `libexpat1` / `libnss3` / `libpng16-16` / `libpulse0` / `libsm6` / `libxext6` /
  `libxi6` / `libxkbfile1`。`amazonlinux` ではそれらを持つパッケージ）も一緒に入り、`emulator -version` が失敗するとビルドが止まる。
  `cocoon.lock` で固定される部品と、ビルドのたびに最新が入る部品：

  | 部品 | 版 |
  |---|---|
  | `cmdline-tools` | `cocoon lock` で固定。`enable` に版を書いても書かなくても同じ |
  | `build-tools` | `build_tools` で固定 |
  | `platforms` | API レベルは `api_level` で固定。リビジョンは最新 |
  | `platform-tools`（`adb`） | 最新 |
  | `extra_packages` の `ndk;...`・`cmake;...` | 固定（id に完全な版が入る） |
  | `extra_packages` の `emulator`・`system-images;...` | 最新。システムイメージは、同じ id のままリビジョンが上がる |

  API レベル 37 からは、パッケージの id に小さい方の番号が付く。`platforms;android-37` は
  無いので、`api_level = "37.0"` と書く。

  arm64 では `commandline-tools` の pin が要る。23.0 からの `sdkmanager` は x86-64 の
  バイナリ `bin/android` を動かす。そのようなリリースの arm64 のビルドは、版が
  `cocoon.lock` から来たときも、`sdkmanager` の失敗で止まり、Java だけのリリース
  （例 `"android-sdk=14742923"`、20.0）の pin を求める。
- **`android-studio`** — 数 GB の IDE（ダウンロード約 1.5 GB、`/opt/android-studio`
  に展開して約 3.5 GB）を入れる `archive` メソッド。x86_64 専用。tar.gz の
  ファイル名にリリースのコードネームが入るため、pin は
  `"android-studio=<version>-<codename>"` の形になる（例:
  `"android-studio=2026.1.4.8-quail4-patch1"`。どちらも
  [アーカイブページ](https://developer.android.com/studio/archive) の
  `.../ide-zips/<version>/android-studio-<codename>-linux.tar.gz` の URL にある）。
  最新の版と SHA-256 は、`cocoon lock` でも lock なしのビルドでも、JetBrains が公開して
  いる[全リリースの一覧](https://jb.gg/android-studio-releases-list.json)から取る。
  最新は、`Release` と `Patch` のチャンネルでいちばん新しい版で、
  [ダウンロードページ](https://developer.android.com/studio)と同じ。新しい版が一覧に
  載るまで数時間かかる。一覧にその版が無いか、一覧につながらなければ、`cocoon lock` は
  止まり、lock なしのビルドもダウンロードの前に止まる。一覧なしで進めるには、版を pin し、
  その SHA-256（現行リリースの値はダウンロードページにある）を
  `[plugins.options].android-studio` の `checksum_amd64` に書く。pin なしでは次の
  リリースで合わなくなる。版が `cocoon.lock` にあれば、`cocoon gen` もビルドも一覧を
  読まない。
  起動は `android-studio` で行う。画面の転送はプラグインでは行わないので、
  環境に合わせて `[[mounts]]` でホストの X11 / Wayland ソケットをマウントし、
  `[env]` で `DISPLAY` / `WAYLAND_DISPLAY` を設定する。CJK フォントは入れないので、
  日本語・中国語・韓国語が豆腐になる場合は `[apt]` に `fonts-noto-cjk` など（`amazonlinux` では `[dnf]` に
  `google-noto-sans-cjk-ttc-fonts`）を追加する。IDE の設定は
  `~/.config` のボリューム、IDE から入れたプラグインは `~/.local` に残るが、
  `~/.cache`（インデックス）はコンテナの再ビルド後に作り直される。
  `android-sdk` プラグインと併用するときは、初回のウィザードで SDK の場所に
  `/usr/local/android-sdk` を指定する（既定の `~/Android/Sdk` は再ビルドで消える）。
  NDK の `lldb` が要る ncurses 系ライブラリは入れないので、ネイティブデバッグを
  するなら `[apt]` か `[dnf]` に追加する。自動で走る plugin-e2e からは除外している
  （`e2e/plugin-e2e-exclude.txt`）。

### コンテナの中で Chrome を起動する

`google-chrome` プラグインの Chrome は、既定の設定のままでは GUI も headless も
起動せず、`setuid sandbox: failed to move to new namespaces` で終わる。Docker の
既定の seccomp プロファイルが、Chrome のサンドボックスに要る名前空間を作らせない
ため。

| 使い方 | 方法 |
|---|---|
| 自分のページのテストなど、信頼できるページだけを開く | `google-chrome-stable --no-sandbox` |
| よそのサイトも開く、またはフラグを付けずに起動する | 下の seccomp プロファイル |

`--no-sandbox` は、コンテナの設定を変えない代わりに、ページを閉じ込める守りを
外す。悪意のあるページがブラウザを破ると、コンテナのユーザーができることは全部
できる（既定では `sudo` も）。

サンドボックスを残すには、Docker の既定の seccomp プロファイルに `clone` と
`unshare` の許可を足した写しを作る。コンテナの中ではなくホストの、プロジェクトの
ルートで実行する。`curl` と `jq` が要る:

```bash
mkdir -p .cocoon
curl -fsSL https://raw.githubusercontent.com/moby/profiles/main/seccomp/default.json \
  | jq '.syscalls += [{"names": ["clone", "unshare"], "action": "SCMP_ACT_ALLOW"}]' \
  > .cocoon/chrome-seccomp.json
```

次に、そのファイルを `.devcontainer/` から見たパスで `cocoon.toml` に書く:

```toml
[container.security_opt]
seccomp = "../.cocoon/chrome-seccomp.json"
```

`cocoon gen` を実行し、コンテナを作り直す。このプロファイルは、Chrome だけでなく
コンテナのどのプロセスにもユーザー名前空間を作らせるので、カーネルの攻撃されうる
範囲が広がる。`seccomp = "unconfined"` でも起動するが、システムコールの制限が全部
外れるので勧めない。ファイルは作った時点の Docker の既定の写しなので、Docker を
上げたら作り直す。

どちらの方法も、AppArmor の無いホストの Docker 29.10 で確かめた。

## トラブルシューティング

- **`cocoon plugin show` / `gen` でキーの下に `このキーは使えません`** —
  `plugin.toml` に改名・削除されたフィールドが残っている。前述の
  「`plugin.toml` スキーマ」と照合する。
- **`ErrNilPluginsFS`** — 内部実装エラー: caller が
  `WorkspaceContext` を作ったが layered plugin FS をワイヤしていない。
  cocoon 本体の統合コードを触っているときだけ表れる。
- **`cocoon plugin show <id>` で "どのレイヤーにも見つかりませんでした"** —
  embedded catalog にも overlay にもその id が無い。ディレクトリ名と
  渡している id が一致しているか確認する。
- **`cocoon gen` / `cocoon lock` が `[plugins].enable` の項に "unknown plugin" と言う** —
  どのレイヤーにもその id の `plugin.toml` が無い。`cocoon plugin list` で綴りを確かめるか、
  プラグインを `.cocoon/plugins/<id>/` か `~/.cocoon/plugins/<id>/` に置くか、
  `[plugins].enable` から外す。誤りがディレクトリに "plugin.toml が無い" と言うときは、
  そのプロジェクトかユーザーのディレクトリが id を取っている（同じ id のユーザーか組み込みのプラグインも隠す）:
  そこに `plugin.toml` を置くか、ディレクトリを消す。
- **volume パスが拒否される** — `[install].volumes` のエントリは
  `^/home/\$\{USERNAME\}/[^/]+$` に一致する必要がある。
  `/home/${USERNAME}/` 直下の単一セグメントのみ可で、ネストパスは不可。
  ネストが要るなら、ユーザーで走るスクリプト（`requires_root = true` なら
  `install_user.sh`）で `mkdir -p $HOME/.cache/foo/bar` のように作る。

## 関連ドキュメント

- [`architecture.ja.md`](architecture.ja.md) — LayeredFS と、スクリプトを
  マウントする設計の why。
- [`configuration.ja.md`](configuration.ja.md) — 設定ファイルの
  `[plugins]` / `[plugins.methods]` / `[plugins.options]` セクション。
- [`commands.ja.md`](commands.ja.md) — `cocoon plugin <subcmd>` リファレンス。
