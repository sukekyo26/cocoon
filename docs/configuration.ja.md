# 設定 (`cocoon.toml`)

> [!WARNING]
> cocoon は v0.x（alpha）開発段階です。お使いになる場合は、1.0 までに設定ファイルスキーマ・CLI フラグ・プラグイン契約が変更され得ること、各リリースに breaking change が含まれうることをご了承のうえご利用ください。詳細は [CHANGELOG](CHANGELOG.ja.md) と README の「プロジェクトステータス」を参照してください。

`cocoon.toml` は `cocoon gen` の唯一の入力です（探す場所は下記「[探索順序](#探索順序)」）。本ページではスキーマが受理する全セクション・全フィールドを説明します。

`cocoon init` は妥当なデフォルトとコメントアウト済の雛形を含むファイルを書き出すので、多くの場合は生成物を編集するだけで済みます。本リファレンスは必要に応じて参照してください。

## 探索順序

`cocoon gen` はカレントディレクトリから上方向に設定ファイルを探します。各ディレクトリで次の 2 つの置き場を見ます:

1. `<dir>/cocoon.toml`
2. `<dir>/.cocoon/cocoon.toml`

その後、親ディレクトリへ上昇して同じ探索を繰り返し、`.git` 境界か `$HOME` で停止します。設定ファイルのあるいちばん近いディレクトリのものを使います。名前が `.cocoon` のディレクトリは探索で飛ばすため、`.cocoon/` の中から実行してもその親から実行したときと同じファイルが見つかります。`cocoon gen`・`cocoon gen workspace`・`cocoon lock` は `--config <path>` で探索を上書きできます。

`<dir>/.cocoon/` に置いた設定ファイルは `<dir>` に置いたものとまったく同じに動きます。プロジェクトルートは `<dir>` です（`.devcontainer/` と `.code-workspace` の書き出し先、マウントする範囲、Compose のプロジェクト名の元、ファイル内の相対パスの起点）。プロジェクトのプラグインは `<dir>/.cocoon/plugins/` に置きます。`cocoon.lock` だけは設定ファイルの隣（`<dir>/.cocoon/cocoon.lock`）です。`<dir>` の直下と `.cocoon/` の両方に設定ファイルがあると、探索は両方の path を示して止まります。片方を消すか移してください（または `--config` で指定します）。

探索が通るどのディレクトリでも、これらの置き場は、何も無いか、あなたのユーザーが読める通常のファイルでなければなりません。どれかにディレクトリ・壊れたシンボリックリンク・輪になったシンボリックリンク・名前付きパイプ・あなたのユーザーが読めないファイルがあると、ほかの置き場に正しい設定ファイルがあっても、設定ファイルを探すコマンドは止まります。`--config` を付けない `cocoon gen`・`cocoon gen workspace`・`cocoon lock` と、`cocoon plugin` のコマンド（`cocoon plugin scaffold` は `--plugins-dir` を付けないとき）です。その置き場と直し方を言い、終了コード 1 で終わります。`cocoon init` はプロジェクトの 2 つの置き場だけ（今のディレクトリ。`.cocoon` の中で実行したときはその親）を見て、同じように止まります。

## 設定を検査するコマンド

`cocoon gen`・`cocoon gen --check`・`cocoon gen workspace`・`cocoon lock`・`cocoon lock --check` は、どれも設定ファイルと有効なプラグインを読み、その中の同じ誤りで止まります。ほかのフラグを付けても同じです。このページでは、これらをまとめて「`cocoon gen` と `cocoon lock` が止める」と書きます。

次の検査は設定ファイルのほかにホストのファイルも読むので、走らせるコマンドが限られます。

| 検査 | `cocoon gen` | `cocoon gen --check` | `gen workspace`・`lock`・`lock --check` |
|---|---|---|---|
| [`[[container.skel]]`](#containerskel) の `source` の中身と、それがあり、あなたのユーザーが中まで読めて、`source` そのものか、そこまでの途中のディレクトリにあるシンボリックリンクが相対で、`..` は先頭だけで、build context の中に留まること | する | する | しない |
| ホームの [`[home_files]`](#home_files) の項の場所にある物 | する | しない | しない |
| [`[certificates]`](#certificates) の `~/.cocoon/certs` を、あなたのユーザーが読めて入れるか | する | しない | しない |

これらの検査について、下の節は `cocoon gen` と `cocoon gen --check` を「`source` を読む `cocoon gen`」と書き、`--check` を付けない `cocoon gen` だけを「`cocoon gen`」と書きます。

## セクション一覧

| セクション | 必須? | 役割 |
|---|---|---|
| `[workspace]` | optional | 生成全体の挙動 (マウント範囲、コンテナ内 workdir 親、Dev Container 出力切替) |
| `[container]` | **required** | イメージの素性 (サービス名、ユーザー名、イメージ / バージョン) |
| `[container.resources]` | optional | Compose のリソース上限 |
| `[container.shell]` | optional | ログインシェル + シェル別 rc 注入 |
| `[container.env]` | optional | イメージの環境変数（Dockerfile の `ENV`） |
| `[container.hosts]` | optional | `/etc/hosts` 追加エントリ |
| `[container.dns]` | optional | カスタム DNS リゾルバと検索ドメイン |
| `[container.sysctls]` | optional | カーネルパラメータ |
| `[container.capabilities]` | optional | Linux capabilities 追加 / 剥奪 |
| `[container.security_opt]` | optional | Compose の `security_opt` |
| `[container.sudo]` | optional | sudo のパスワード方針（`mode`） |
| `[[container.skel]]` | optional | `/etc/skel` 経由で配置する dotfiles |
| `[plugins]` | **required** | 有効化するプラグイン（バージョンは `enable` 内にインライン pin） |
| `[plugins.methods]` | optional | プラグインごとの install method 選択 |
| `[plugins.options]` | optional | プラグインごとのサブコンポーネント版つまみ |
| `[lockfile]` | optional | lock ファイルの設定（名前、公開からの最短日数） |
| `[apt]` | optional | 追加 apt パッケージ |
| `[apt.mirror]` | optional | 地域 apt ミラー |
| `[apt.proxy]` | optional | apt-get の HTTP/HTTPS プロキシ |
| `[[apt.sources]]` | optional | サードパーティ apt リポジトリ |
| `[dnf]` | optional | 追加の dnf パッケージと dnf のプロキシ。`amazonlinux` で `[apt]` の代わりに使う |
| `[[dnf.repos]]` | optional | サードパーティ dnf リポジトリ |
| `[ports]` | optional | ホストポート転送 |
| `[volumes]` | optional | named Docker ボリューム |
| `[env]` | optional | コンテナ環境変数 |
| `[[mounts]]` | optional | 追加バインドマウント |
| `[home_files]` | optional | `~/` 配下のファイル単位 bind mount |
| `[locale]` | optional | タイムゾーンと言語 |
| `[certificates]` | optional | `~/.cocoon/certs/` からの TLS 自動取り込み opt-in（デフォルト off） |
| `[dockerfile]` | optional | Dockerfile への独自フラグメント注入 |
| `[services.<name>]` | optional | サイドカーサービス |
| `[devcontainer.*]` | optional | `devcontainer.json` への pass-through |
| `[code_workspace]` | optional | `cocoon gen workspace` が書く `.code-workspace` ファイル |

---

## `[workspace]`

生成全体の挙動。すべて optional、未設定時はデフォルトが適用されます。

| フィールド | 型 | デフォルト | 説明 |
|---|---|---|---|
| `mount_root` | string | `"."` | `"."` はプロジェクトルートをマウント。`".."` を連結すると、その段数だけ上の祖先をマウントする（`".."` = 親で兄弟リポも見える、`"../.."` = 2 段上、…）。受け付けるのは `"."` か `".."` のみの連結だけ。 |
| `dir` | string | `"workspace"` | コンテナ内 workdir の親ディレクトリ (`/home/<user>/` 配下)。スラッシュで多段階層も可 (例: `"work/myproject"`)。AWS SAM などコンテナ内パスをホスト構成に合わせたいツール向け。許容文字はセグメントごとに `[A-Za-z0-9._+-]`。先頭/末尾スラッシュ・空の段・`.`/`..` セグメント禁止。作業ディレクトリのマウントは [`[[mounts]]`](#mounts) の `target` の場所の決まりに従い、`~/.image-sync` の中と、イメージの中のファイルの場所とその中（`.bashrc`・`.profile`）の `dir` は、イメージの build が止まるので `cocoon gen` と `cocoon lock` が止める。 |
| `devcontainer` | bool | `true` | VS Code Reopen-in-Container 用の `.devcontainer/devcontainer.json` を生成。 |
| `plugin_scripts` | string | `"files"` | `cocoon gen` がプラグインの install スクリプトを書く所。`"files"`：`.devcontainer/plugins/`。Dockerfile の差分とスクリプトの差分が分かれる。`"inline"`：Dockerfile の中。`plugins/` 無しでビルドできる。どちらでもイメージは同じ。 |

```toml
[workspace]
mount_root = "."
dir = "workspace"
devcontainer = true
```

`mount_root = "."` (デフォルト) ではコンテナ内パスは `/home/<user>/<dir>/<service>`。親マウント (`".."`, `"../.."`, …) ではマウントした祖先が `/home/<user>/<dir>` にフラットに対応し、プロジェクトはその下の元の深さに位置する。ホスト上で数段深くネストしたプロジェクトでも上位の兄弟群を見せたいときに深い連結を使う — 例: プロジェクトルートが `…/org/workspace/app` のとき `mount_root = "../../.."` で `org` の親まで見える。

---

## `[container]` (必須)

イメージの素性。`service_name` / `username` / `image` / `image_version` は必須。

| フィールド | 型 | バリデーション | 説明 |
|---|---|---|---|
| `service_name` | string | `^[a-z][a-z0-9_-]+$` (2 文字以上) | Compose の `services:` キーと `container_name`。`container_name` は 1 文字だと Compose が断る。`docker compose exec <service_name>` で参照される。 |
| `username` | string | `^[a-z_][a-z0-9_-]*$` | コンテナ内に作成される Linux ユーザー。ベースイメージの uid 1000 のアカウントの名前 (ubuntu:24.04 の `ubuntu`、node のイメージの `node`) も使える。そのアカウントを置き換える。イメージが別の id で使う名前 (`root`・`daemon`・`users`) ではビルドが止まる。 |
| `image` | string | `debian` \| `ubuntu` \| `amazonlinux` \| `node` \| `python` \| `golang` \| `rust` | ベースイメージ。DockerHub の **正式名称** をそのまま記述します (`go` ではなく `golang`)。設定ファイルだけ見れば FROM 行が一意に決まり、cocoon 側のエイリアス解決は不要。 |
| `image_version` | string | プレーンな Docker タグ: 先頭は英数字または `_`、2 文字目以降は `.` / `-` も可、スラッシュ・コロン禁止 | イメージタグ (例: `26.04` / `24-bookworm-slim` / `1.26-bookworm`)。下表は `cocoon init` で提示される推奨候補で、**正しい形式であれば上流レジストリが公開している任意のタグを受理**します。パッチや新マイナーが出た日にすぐ pin できます (例: `1.26.4-bookworm` を cocoon リリースを待たずに使う)。`amazonlinux` で使えるのは 2023 のタグだけです (表の下を参照)。 |
| `shared_image` | string | 小文字のイメージ名。タグとダイジェストは付けない | チームがレジストリで共有するイメージ。例: `ghcr.io/<owner>/<name>`。各自の機械でビルドする代わりに、これからコンテナを起動する。[下の節](#チームで-1-つのイメージを共有する)を参照。書かなければ、各自の機械でビルドする。 |
| `docker_socket` | bool | — | `/var/run/docker.sock` をマウントして docker-in-docker を有効化。`docker-cli` プラグインと併用してコンテナ内にクライアントを用意すること。コンテナの中から別の cocoon プロジェクトを起動するときは[下の節](#コンテナの中から別のプロジェクトを起動する)を参照。デフォルト `false`。 |
| `group_add` | `[]string` | 各エントリはグループ名 (`^[a-z_][a-z0-9_-]*\$?$`)、数値 GID、`device:<パス>` のどれか | コンテナユーザーが参加する補助グループ。名前と数値は Compose の `group_add:` に渡る。グループ**名**はイメージの `/etc/group` に既存である必要があるが、数値 GID は対応するエントリ不要。`device:<パス>` は、`devices` で渡したデバイスのグループを起動時に調べて追加する。[下の節](#デバイスのグループに入る)を参照。 |
| `devices` | `[]string` | `HOST:CONTAINER[:rwm]`、両パスとも絶対 | ホストのデバイスをコンテナにマップ (Compose `devices:`)。例: GPU レンダリング用の `/dev/dri`。CDI 構文は非対応。 |
| `ipc` | string | `none` \| `host` \| `private` \| `shareable` \| `service:<名前>` \| `container:<名前>` | IPC 名前空間モード (Compose `ipc:`)。`host` は大きな共有メモリセグメントを与え、ML 用途でよく必要になる。 |
| `gpus` | string | `all` | GPU アクセスを要求 (Compose `gpus:`)。現状はリテラル `all` のみサポート。 |

**推奨される image / version の組合せ** (固定リストではありません):

| `image` | `image_version` (推奨候補) | 生成される FROM 行 |
|---|---|---|
| `ubuntu` | `26.04`, `24.04`, `22.04` | `FROM ubuntu:<v>` |
| `debian` | `12`, `13` | `FROM debian:<v>` |
| `amazonlinux` | `2023` | `FROM amazonlinux:<v>` |
| `node` | `26-bookworm-slim`, `26-trixie-slim`, `24-bookworm-slim`, `24-trixie-slim` | `FROM node:<v>` |
| `python` | `3.14-slim-bookworm`, `3.14-slim-trixie` | `FROM python:<v>` |
| `golang` | `1.26-bookworm`, `1.26-trixie` | `FROM golang:<v>` |
| `rust` | `1.96-bookworm`, `1.96-trixie` | `FROM rust:<v>` |

`cocoon init` ではこれらがバージョン入力欄の **Tab 補完候補** として並びます。Tab キーで循環するか、任意のタグを直接入力できます。`--image-version <tag>` も非対話パスで同じものを受理します。バリデーションがチェックするのは、タグの形式 (スラッシュ・コロン禁止) と、`amazonlinux` のリリース（`2023` か、`2023.12.20261219.0` のような日付つきのタグ）だけです。`amazonlinux` のほかのタグ（`2`・`latest` など）は断ります。レジストリ上の実在性は `docker pull` (ビルド時) に委ねます。

組み込みのプラグインは、どの image でも使えます。`amazonlinux` はパッケージを dnf で入れるので、追加のパッケージは [`[dnf]`](#dnf) に書きます。ほかの image は apt を使い、[`[apt]`](#apt) に書きます。image と合わない方の節があると、`cocoon gen` と `cocoon lock` が止まります。ほかの違いは [Amazon Linux 2023](#amazon-linux-2023) を参照してください。`ubuntu` は Ubuntu archives (archive.ubuntu.com) を引き、apt を使う残りの image は Debian ベース (bookworm または trixie) で deb.debian.org を引きます。[`[apt.mirror]`](#aptmirror) は、image ごとに `AptArchives` に挙げた archive の URL を書き換えます (`internal/config/images.go` 参照)。

**image とプラグインの mutually exclusive ルール:** ベースが言語ランタイムを既に提供している場合、同名の cocoon プラグインを併用すると、プラグインがベースを上書き (go) もしくは PATH で覆い隠す (rust) ため、validation で reject します。`[plugins].enable` から外すか、`image = "ubuntu"`・`"debian"`・`"amazonlinux"` のどれかに切り替えて `enable` 配列内でインライン pin（例: `"go=1.23.4"`）してください。

| 選んだ `image` | プラグイン有効化 | 結果 |
|---|---|---|
| `golang` | `go` | **reject** — ベースが Go を提供済み |
| `rust` | `rust` | **reject** — ベースが Rust を提供済み |
| `python` | `uv` | 受理 — uv はバイナリ追加のみで Python に触らない |
| `node` / `python` | (対応プラグインなし) | n/a |

```toml
[container]
service_name = "myapp"
username = "dev"
image = "debian"
image_version = "12"

# 言語ランタイムイメージを選んでプラグインを省略する例:
# image = "node"
# image_version = "24-bookworm-slim"

# group_add = ["audio", "device:/dev/dri/renderD128"]
# devices   = ["/dev/dri:/dev/dri"]
# ipc       = "host"
# gpus      = "all"
```

### Amazon Linux 2023

`image = "amazonlinux"` は、Amazon Linux 2023 の上に作ります。書き始めの `cocoon.toml` の全体は [`[dnf]`](#dnf) にあります。

**作り直す前に、イメージを取り直してください:** `docker pull amazonlinux:2023`。dnf が入れるパッケージの版は、ベースイメージのリリースで決まります。手元に古いイメージが残っていると、作り直しても古いパッケージがまた入り、セキュリティの直しが入りません。`image_version` に日付つきのタグを書いているときは、取り直しても変わらないので、タグを新しい日付に替えてください。

apt を使う image との違い:

| | apt を使う image（リリースで違うものは Debian 12） | `amazonlinux` |
|---|---|---|
| 追加のパッケージ・プロキシ・リポジトリ | [`[apt]`](#apt)・[`[apt.proxy]`](#aptproxy)・[`[[apt.sources]]`](#aptsources) | [`[dnf]`](#dnf) の `packages` と `proxy`・[`[[dnf.repos]]`](#dnfrepos) |
| ミラー | [`[apt.mirror]`](#aptmirror) | 設定は無い |
| `python3` | 3.11 | 3.9。新しい版は、`[dnf].packages` に `python3.14` を足すか、`uv` プラグインで |
| glibc・`gcc` | 2.36・12.2 | 2.34・11.5。新しい glibc が要るバイナリは動かない |
| `/bin/sh` | dash | bash。bash だけの書き方をした `sh` のスクリプトが、ここでは動き、ほかの image では失敗する |
| `yq` | Python 版 | Go 版（v4）。式の書き方が違う |
| `fzf`・`fd-find`・`ncdu` | イメージのリポジトリにある | [SPAL にある](#amazon-linux-に無いパッケージ)。自分で足す。`cocoon init` のパッケージカテゴリには入らない |
| `fd-find` で入るコマンド | `fdfind` | `fd` |
| `vi` | `vim` と一緒に入る | `vim-minimal` にある。`vim-enhanced` だけだと `vim` しか入らない |
| `shasum`、perl の `Digest::SHA`・`JSON::PP` | `git` と一緒に入る | `git` を入れても無い。`sha256sum` を使うか、`[dnf].packages` に `perl-Digest-SHA`（`shasum` も入る）・`perl-JSON-PP` を足す |
| `bat` | イメージのリポジトリにある | 無い |
| zsh の入力中の候補（`zsh-autosuggestions`） | `default = "zsh"` で入る | 無い。`cocoon gen` が警告で知らせ、zsh は候補なしで動く |
| `openssl`・`passwd`・`chsh`・`pidof` などのコマンド | ある | 無い（入れたパッケージが要るときだけ、一緒に入る）。`[dnf].packages` に `openssl`・`passwd`・`util-linux-user`（`chsh`）・`procps-ng`（`pidof`）を足す |
| `android-sdk` プラグインの Java | OpenJDK 17 | Amazon Corretto 21 |
| ユーザーのホームの権限 | 0755 | 0700 |
| ログインシェルでない対話の bash の umask | 0022 | 0002。作ったファイルにグループも書ける |
| ログインシェルでない対話のシェルの `LC_ALL` | `LANG` と同じ値 | 空。`LANG` に値があるので、言語は変わらない |
| `/etc/shadow` の権限 | 0640 | 0400。元のイメージは 0000 で、そのままだと一部のホスト（`docker-container` のビルダーを使う Ubuntu など）でビルド中の `sudo` が失敗する。0000 を求める検査（CIS ベンチマークなど）には指摘される |
| [`[certificates]`](#certificates) をマージした CA のファイル | `/etc/ssl/certs/ca-certificates.crt` | `/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem` |

**プラグインと CPU。** 組み込みのプラグインは全部、`amd64` に入ります。`arm64` で入る物は、ほかの image と同じです。`android-studio` と `flutter` は、配布元に arm64 用が無いので入りません。CI は、`amazonlinux` の `arm64` ではプラグインをビルドしていません。

**プラグインの入れ方。** ほかの image で apt で入るプラグインは、ここでは dnf で入ります（`docker-cli` は、Docker が Amazon Linux 用の rpm を出していないので、Enterprise Linux 9 用の rpm を使います）。選ぶことはありません。`[plugins.methods]` に `docker-cli = "apt"` と書くと、`cocoon gen` と `cocoon lock` が止まります。dnf での入れ方を書いていない自作のプラグインでも止まります。[dnf を使う image](plugins.ja.md#dnf-を使う-image) を参照してください。

### デバイスのグループに入る

`devices` で渡しただけでは、コンテナユーザーはデバイスを開けないことがあります。`/dev/kvm` のようなデバイスは、持ち主のグループに入っているユーザーだけが開けるためです。グループの GID はホストごとに違うので、`group_add` に `device:<コンテナの中のパス>` と書き、起動時に調べさせます。

```toml
[container]
devices   = ["/dev/kvm:/dev/kvm"]
group_add = ["device:/dev/kvm"]
```

- `cocoon.toml` にも生成物にもホストの GID は入らないので、`.devcontainer/` を GID の違うマシンと共有できます。
- 書けるのは `devices` のコンテナ側のパスか、その下のパスです。`devices = ["/dev/dri:/dev/dri"]` なら `device:/dev/dri/renderD128` と書けます。
- ディレクトリ（`device:/dev/dri`）は `cocoon gen` を通りますが、起動時に飛ばします。デバイスを 1 つずつ書いてください。

次のときも起動は続き、entrypoint がログに 1 行出します。コンテナが立ち上がったのにデバイスを開けないときは、`docker logs <service_name>` を見てください。

| ログの内容 | 意味 |
|---|---|
| `not a device node in the container` | ディレクトリか、コンテナに無いパス。グループは付かない。 |
| `its GID is 0` / `its GID is 65534` | デバイスが root のグループのものか、rootless Docker で GID が見えない。グループは付かない。ユーザーが開けないなら、ホストの udev の規則でデバイスに専用のグループを付け、コンテナを作り直す。 |
| `its GID 44 is the group video in the container` | その GID は、コンテナでは既に別の名前のグループのもの。ユーザーはそのグループに入り、**そのグループに許されたことも全部できるようになる**。 |

### コンテナの中から別のプロジェクトを起動する

`docker_socket = true` のコンテナの中の `docker compose` は、ホストの Docker デーモンと話し、デーモンはバインドマウントの元をすべて**ホストで**探します。そのため、別の cocoon プロジェクトを中から起動できるのは、**そのプロジェクトのパスがコンテナの中とホストで同じ**ときだけです。違うときは、`docker compose up` が `bind source path does not exist: <パス>` で止まります。

ホストの `/home/alice/work/app` にあるプロジェクトなら、同じく `/home/alice/work` の直下にあるプロジェクトのコンテナから、次の設定で起動します。

```toml
[workspace]
mount_root = ".."
dir = "work"

[container]
username = "alice"
docker_socket = true
```

このとき、[`[home_files]`](#home_files) と [`[[mounts]]`](#mounts) の `~`・`${HOME}` もホストの home を指します。パスを同じにできないとき（ユーザー名が違う、macOS の `/Users/…` の home など）は、ホストから起動してください。

- [`[certificates]`](#certificates) はデーモンではなく `docker compose` 自身が読みます。証明書は、起動に使うコンテナの `~/.cocoon/certs/` に置いてください。
- cocoon 0.20.2 以前でこの起動をしたことがあると、コンテナの中のパスと同じ場所に、Docker が作った空のディレクトリがホストに残っていることがあります。残っている間は、起動が止まらず、ワークスペースは空のままです。ホストで、そのディレクトリが空であることを確かめて `rmdir` で消してください（root の持ち物なので `sudo` を使う）。

### `[container.resources]`

サービスに付ける Compose のリソース上限。書かないキーと、空（`""`）の文字列のキーは表の既定になります。`cpus` と `memory` は書かなければ compose に書かず、Docker は制限しません。書く値は 0 より大きくします。ただし `pids_limit` の `-1` と `stop_grace_period` の 0 は書けます。

| フィールド | 型 | デフォルト | 備考 |
|---|---|---|---|
| `shm_size` | string | `"1gb"` | Compose が読めるサイズ。バイト数の整数か、数に単位 `b`・`k`・`m`・`g`・`t`・`p` を付ける（例: `"2gb"`、`"512m"`）。 |
| `pids_limit` | int | `4096` | `-1` で制限なし。 |
| `stop_grace_period` | string | `"30s"` | 期間。単位は `h`・`m`・`s`・`ms`・`us`・`ns` だけで、`d`・`w` は使えない（例: `"1m30s"`）。`"0s"` は待たずにコンテナを止める。 |
| `cpus` | float | 書かない（制限なし） | `0.00001`（これより小さいと Docker が制限を付けない）から `3.4e38` まで（例: `2.0`、`0.5`）。 |
| `memory` | string | 書かない（制限なし） | `shm_size` と同じサイズ。`mem_limit` として書く。 |
| `nofile_soft` | int | `65536` | `nofile_hard` 以下。 |
| `nofile_hard` | int | `1048576` | |

### `[container.shell]`

ログインシェルとシェル別 rc 注入。aliases / env はイメージビルド時にコンテナ内 rc ファイルへ `alias k='v'` と `export K=V` の形で追記されます。env の値はダブルクォートのセマンティクスで出力します — 安全文字のみの値はクォート無し (`export EDITOR=vim`)、それ以外は `"..."` で囲む — ため、rc を source した時点で `$HOME` / `$PATH` がシェルにより展開されます（例: `NPM_CONFIG_PREFIX = "$HOME/.local"` は `/home/<user>/.local` になります）。POSIX の `$(cmd)` コマンド置換も展開されます。リテラルの `$` を残したい場合、生成器に渡す値が `\$` を含む必要があります — TOML では通常文字列 `"\\$RAW"` か リテラル文字列 `'\$RAW'` と書きます (`"\$RAW"` は TOML として無効なエスケープになります)。alias の本文はシングルクォートのまま出力します。alias は呼び出し時にシェルが本文を再パースするので、`$1` や `$HOME` を含めても呼び出し時に正しく解釈されます。

| フィールド | 型 | デフォルト | 備考 |
|---|---|---|---|
| `default` | string | `"bash"` | `bash` か `zsh`。 |
| `aliases` | inline table | — | エイリアスキーは `^[a-zA-Z_][a-zA-Z0-9_-]*$`。 |
| `env` | inline table | — | 環境変数キーは `^[A-Z_][A-Z0-9_]*$` (大文字)。cocoon かコンテナのユーザーが決める名前と `COMPOSE_*` の名前は書けない（[`[env]`](#env) を参照）。`PATH` と、[`[locale]`](#locale) が決める名前は、自分のシェルだけを変えるのでここに書ける。イメージが置く `LC_ALL` はほかの `LC_*` に勝つので、そのどれかを変えるときは `LC_ALL = ""` も書く。 |

```toml
[container.shell]
default = "bash"
aliases = { ll = "ls -lah", gs = "git status" }
env     = { EDITOR = "vim", PAGER = "less -R" }
```

> `EDITOR=vim` / `nano` はパッケージカテゴリ `text-editors` の有効化が前提。`EDITOR=code` は VS Code Dev Containers から起動したとき (VS Code が `code` シムを注入) に使えます。`PAGER=less` はパッケージカテゴリ `utilities` が前提。

`[container.shell]` はリポジトリにチェックインするプロジェクト共通設定向けです。**個人ごと、コンテナリビルドを跨いで永続化したい**設定は、起動時に rc ファイルから自動 source される `~/.cocoon/.shellrc` に書いてください。このパスは Docker named volume でバックされているため、`docker compose down && up --build` を跨いでも編集が残り、`docker compose down -v` でのみリセットされます。rc ファイルがビルド時にどう組み立てられるか、コンテナ内 `~/.cocoon/` とホスト側の cocoon CLI 作業領域がどう違うかは [`architecture.ja.md` の「シェル注入」](architecture.ja.md#シェル注入) を参照してください。

#### 言語イメージ向け PATH 自動設定

`cocoon init` は、言語ベースイメージを選んだとき `[container.shell.env]` と [`[container.env]`](#containerenv) への自動追加を提示します（既定 on）。これを入れないと、公式イメージは（a）user install を root 所有の `/usr/local/...` に書き込もうとして失敗する（`npm install -g` / `pip install` が `EACCES`、python 3.11+ では PEP 668 もヒット）か、（b）ユーザーのボリュームの外の共有の場所に入れ、コンテナを作り直すと消える（`go install` → `/go/bin`、`cargo install` → `/usr/local/cargo/bin`）か、（c）書き込み可能な user ディレクトリに置くが `PATH` に無くて呼び出せない（`pip install --user` → `$HOME/.local/bin`）。自動追加は、イメージが別の場所に入れるツールの入れ先をユーザーのホームの下に向け、対応する bin ディレクトリを `PATH` に通します。

bin ディレクトリは、シェルの種類ごとに 2 つの表で `PATH` に入ります。

- `[container.shell.env]` は、対話シェル（VS Code の端末、`docker exec -it … bash`）で前に足します。自分で上げたツール（`npm install -g npm`）が、イメージのものより先に見つかります。
- `[container.env]` は、イメージの `PATH` の後ろに足します。スクリプト・`bash -c`・`postCreateCommand`・`docker exec` でも、自分で入れたツールが見つかります。root にも見えるので後ろに足し、root の `PATH` ではシステムのディレクトリが先に残ります。これらのシェルでは、同じ名前のコマンドはイメージのものが先に見つかります。

そのため、対話シェルの `PATH` には同じディレクトリが 2 回入りますが、害はありません。同じディレクトリを足すプラグイン（uv・mise・rtk・claude-code・copilot-cli は `~/.local/bin` を足します）を使うと、イメージの `PATH` と対話シェルに、もう 1 回入ります。cocoon は、プラグインのディレクトリとこれらの表の値をまとめません。ログインシェル（`bash -l`・`sh -l`・`su -`）では、このディレクトリがシステムのディレクトリより前に来ます。Debian の `/etc/profile` が決める並びの前に、`/etc/profile.d/cocoon-path.sh` がイメージのディレクトリを戻すためです。

`golang`・`rust` では、`[container.env]` がツールの入れ先の変数（`GOPATH`・`CARGO_INSTALL_ROOT`）も、名前付きボリュームが残すユーザーのホームの下のディレクトリにします。これで `go install`・`cargo install` は、スクリプトや `docker exec` を含むどのシェルからもそこに入り、作り直しても残ります。`$GOPATH` を読むスクリプトや Makefile も同じディレクトリを見ます。これらの変数は root にも見えます。root で入れると root の物がそこに残り、ユーザーが書くディレクトリが root の物になると、ユーザーの次の install は permission denied で失敗します（たとえば、ユーザーより先に root が `go install` すると `~/go/bin` が root の物になります）。これらのツールはユーザーで入れてください。直すには、コンテナの中で `sudo chown -R "$(id -un)": ~/go`（または `~/.cargo`）を実行します。`sudo` が無ければ、ホストから `docker exec -u root <container> chown -R <user>: /home/<user>/go` を実行します。

npm の入れ先は環境変数にしません。`node` では、`cocoon init` が `.cocoon/skel/npmrc`（`prefix=${HOME}/.npm-global`）と、それをユーザーの `~/.npmrc` に写す [`[[container.skel]]`](#containerskel) の項も書きます。これで `npm install -g` は、スクリプトや `docker exec` を含むどのシェルからも `~/.npm-global` に入ります。root は自分の `~/.npmrc` だけを読むので、イメージの `/usr/local` のままです。`node` プラグインも同じ行を書きます。`.npmrc` をこの項と [`[home_files]`](#home_files) の両方に書くと、マウントがイメージのファイルを必ず隠すので、`cocoon gen` と `cocoon lock` が止まります。ホストの `~/.npmrc` を共有するなら、ホストのファイルに `prefix=${HOME}/.npm-global` を足し（ホストの npm もそれを使うようになります）、`[[container.skel]]` の項と `.cocoon/skel/npmrc` を消してください。`node` プラグインを使うときは、共有したファイルがプラグインの行も隠すので、同じ行を足すか、`--prefix ~/.npm-global` を付けてください。npm は読むときに `${HOME}` を展開するので、`HOME` の無いプロセス（`env -u HOME`）では、入れ先が作業ディレクトリからの相対になります。

対話プロンプトは確認前に追加されるキー / 値をプレビューし、生成されたブロックの直上には自動コメント（追加理由 / 削除した場合の影響 / インライン `env = { ... }` 形式とは併用不可の警告、`[container.env]` で後ろに足す理由、入れ先の変数が root に及ぼすこと）が付与されるので、時間が経っても「何が・なぜ追加されたか」が読み取れます。外すには `cocoon init --force` で再実行して「いいえ」と答えるか、`--image-path-fix=false` を渡します。スクリプト用途で問わずに入れるには `--image-path-fix` を使います（どちらの書き方も、`--image` が自動設定のある `node`・`python`・`golang`・`rust` のどれかであることが必須）。

| `[container].image` | 自動追加される `[container.shell.env]` のエントリ | 自動追加される `[container.env]` のエントリ |
|---|---|---|
| `node` | `PATH = "$HOME/.npm-global/bin:$PATH"`（ほかに上の `~/.npmrc`） | `PATH = "$PATH:/home/${USERNAME}/.npm-global/bin"` |
| `python` | `PATH = "$HOME/.local/bin:$PATH"` | `PATH = "$PATH:/home/${USERNAME}/.local/bin"` |
| `golang` | `PATH = "$HOME/go/bin:$PATH"` | `GOPATH = "/home/${USERNAME}/go"`、`PATH = "$PATH:/home/${USERNAME}/go/bin"` |
| `rust` | `PATH = "$HOME/.cargo/bin:$PATH"` | `CARGO_INSTALL_ROOT = "/home/${USERNAME}/.cargo"`、`PATH = "$PATH:/home/${USERNAME}/.cargo/bin"` |

`ubuntu` / `debian` / `amazonlinux` はプロンプトが出ません（修正すべき言語ランタイムを持っていないため）。`rust` は `CARGO_HOME` でなく `CARGO_INSTALL_ROOT` を設定します。rustup は `$CARGO_HOME/bin` で自分を更新するので、`CARGO_HOME` はイメージの `/usr/local/cargo` のままにし、rustup と `cargo build` のレジストリキャッシュもそこに残ります（ボリュームではないので、作り直すとキャッシュは空になります）。`~/.cargo` に入るのは `cargo install` の出力だけです。

> **インライン `env = { ... }` と `[container.shell.env]` は併用できません。** TOML としては `[container.shell]` 配下の同一キー `env` に対する 2 重定義になるため、`cocoon gen` と `cocoon lock` が `toml: key env should be a table, not a value` で止まります。自動追加されたサブセクションがある場合、追加 env はそのサブセクション内に書いてください（上のインライン形式のヒントを uncomment しないでください）。生成された設定ファイルでは、`[container.shell]` の env 例ブロック側と、自動追加されたサブセクション直上のコメント両方に同じ注意書きが入るので、どちらから編集を始めても制約が見えるようになっています。

同じイメージに対応する cocoon プラグイン（`node` / `go` / `rust`）は元から競合として弾かれるため、この自動追加は「cocoon プラグインを使わずに公式イメージをそのまま使う」場合にだけ働きます。

### `[container.env]`

イメージに焼き込む環境変数です。プラグインのインストールの後に、1 つの Dockerfile の `ENV`（キーは名前順）として書かれます。コンテナの全部のプロセス（非対話のシェル、`docker exec`、root も含む）に見えます。

```toml
[container.env]
PATH = "$PATH:/home/${USERNAME}/tools/bin"
TOOL_HOME = "/opt/tool"
```

ビルドは、イメージのそれより前の `ENV` と `ARG`（`$PATH`、`${USERNAME}`）から `$VAR` / `${VAR}` を展開するだけで、コマンドは実行しません。そのため、次のものは案内付きで拒否します。

- キー：`^[A-Za-z_][A-Za-z0-9_]*$` に合わないもの。`PATH` を除く、[`[env]`](#env) が断る名前：`HOME`・`USER`・`USERNAME`・`CONTAINER_SERVICE_NAME`・`COCOON_*`・`COMPOSE_*`（`USERNAME` は、後の `USER`・`WORKDIR`・`RUN` が読むビルドの引数です）と、[`[locale]`](#locale) が決める `TZ`・`LANG`・`LANGUAGE`・`LC_*`。
- `$HOME` / `$USER`（`${HOME}`・`${USER}` も）：ビルド中は空です。`/home/${USERNAME}` / `${USERNAME}` と書いてください。`$HOMEBREW_PREFIX` や `$USERNAME` のような長い名前は通ります。
- `$(cmd)` とバッククォート：実行されず、文字のまま残ります。
- 先頭か `:` の直後の `~`：展開されません。
- `${NAME}`・`${NAME:-word}`・`${NAME:+word}` 以外の `${...}` と、閉じの `}` が無いもの：ビルドが失敗します。
- `"`・`\`・タブ以外の制御文字（改行・CR・NUL など）：引用符で囲んだ `ENV` の行か、ビルドを壊します。
- `$PATH` / `${PATH}` を含まない `PATH`：イメージの `PATH` を置き換えてしまい、後のビルドの手順とエントリポイントがコマンドを見つけられません。`"$PATH:<dir>"` と書いてください。

**root にも見えます。** コンテナのユーザーが書けるディレクトリは後ろに足してください（`"$PATH:<dir>"`）。前に足すと root の `PATH` でシステムのディレクトリより前に来て、ユーザーが置いたファイルが、root にとってシステムのコマンドの代わりに走りえます。

プラグインのディレクトリも同じ線です。イメージの `PATH` の後ろに足し、対話シェルと、bash と sh のログインシェルでは前に置きます（[`PATH` に入るプラグインのディレクトリ](plugins.ja.md#path-に入るプラグインのディレクトリ)）。非対話のシェルでは、イメージにも同じ名前のコマンドがあれば、そちらが先に見つかります。たとえば、言語のイメージの `node` が proto や mise で入れた `node` より、apt や dnf の `java` が mise の `java` より先です。プラグインのものを使いたいときは、対話シェルかログインシェル（`bash -lc`）から実行するか、フルパスで呼ぶか、ここでそのディレクトリを前に足してください（`PATH = "/home/${USERNAME}/.proto/shims:$PATH"`。上の root の注意を承知のうえで）。システムのディレクトリに無い名前のコマンド（`adb`・`flutter`・`cargo`・`uv`・mise の shims）は、root も、ユーザーが書けるディレクトリのものを走らせます。

**環境変数の表の使い分け：**

| 表 | 書かれる所 | 見えるもの | `$HOME` | 向く用途 |
|---|---|---|---|---|
| [`[env]`](#env) | Compose の `environment:` | 全部のプロセス（実行時） | ホストのもの（`$VAR` / `${VAR}` は Docker Compose が[走るたびに解決](#env)） | 秘密の値・ホストの値 |
| `[container.env]` | Dockerfile の `ENV` | 全部のプロセス（それより後のビルドの手順、root も） | 拒否（`/home/${USERNAME}` と書く） | イメージ全体の設定（後ろに足す `PATH` など） |
| [`[container.shell.env]`](#containershell) | ログインシェルの rc ファイル | 対話シェル | 展開される | ユーザーだけの設定（入れ先の変数、前に足す `PATH`、エディタやページャ） |

**`su -` と `sudo -i`。** どちらも、ユーザーのログインシェルを空の環境から始めます。エントリポイントは起動のたびに、`docker exec` が見るのと同じコンテナの環境（`[env]`・`[container.env]`・プラグインの `[install.env]`・ロケール・元のイメージの `ENV`）を `/run/cocoon/` に書き残します。読めるのはコンテナのユーザーだけです。ユーザーのログインシェル（bash か zsh）は、`~/.profile` や rc ファイルを読む前に、そこから値を入れます。PAM や `/etc/profile` が入れた値（Ubuntu の `LANG`）も上書きするので、`su - <user>` と `sudo -i -u <user>` でも `docker exec -u <user>` と同じ値が見え、自分の設定は後から勝ちます。シェル自身の名前（`UID`・`PPID`）は、シェルの値のままです。root のログインシェルには入れません。ユーザーとして起動したコンテナ（Compose の `user:`、`docker run --user`）は、エントリポイントの root の段を飛ばすので、何も書き残しません。生成する Compose のファイルは `/run/cocoon` に tmpfs を付けます。付けずに起動したイメージ（`docker run`）では、書き残した値（`[env]` の秘密も）がコンテナの書き込み層に残ります。

### `[container.hosts]`

`/etc/hosts` の追加エントリ。キーはホスト名 (RFC 1123)、値は IPv4 / IPv6 アドレスまたはリテラル `"host-gateway"` (ホスト機を指す)。

```toml
[container.hosts]
"db.local"     = "host-gateway"
"corp.example" = "10.0.0.42"
```

### `[container.dns]`

カスタム DNS 設定。

| フィールド | 型 | 備考 |
|---|---|---|
| `servers` | array of strings | IPv4 / IPv6 として検証。 |
| `search` | array of strings | RFC 1123 ホスト名として検証。 |

### `[container.sysctls]`

Compose にそのまま渡されるカーネルパラメータ。キーは `^[a-z][a-z0-9._-]*$`、値は int か string。

```toml
[container.sysctls]
"vm.max_map_count" = 262144
```

### `[container.capabilities]`

Linux capabilities。名前は `CAP_` プレフィックスなし、すべて大文字。

```toml
[container.capabilities]
add  = ["SYS_PTRACE"]
drop = ["AUDIT_WRITE"]
```

### `[container.security_opt]`

| フィールド | 型 | 備考 |
|---|---|---|
| `seccomp` | string | `"unconfined"`、または `.devcontainer/` から見たプロファイルのファイルのパス（例: [Chrome 用](plugins.ja.md#コンテナの中で-chrome-を起動する)）。設定する場合は空文字列不可。 |
| `apparmor` | string | 同上。 |
| `no_new_privileges` | bool | setuid 権限昇格を遮断。 |

> **注意:** `no_new_privileges = true` は `sudo` を含む **すべての** setuid
> 権限昇格を遮断します。cocoon が生成するイメージは `sudo` をインストールし
> コンテナユーザーに passwordless sudo を付与します（プラグインの install
> 手順が `sudo -u` を使い、`cocoon exec` も依存）。そのため有効化すると実行中
> コンテナ内の `sudo` が黙って no-op になります。実行時の権限昇格が一切不要な
> ワークフロー以外では未設定のままにしてください。
>
> `cocoon init --sudo none` はこのブロックを `no_new_privileges = true` で事前設定
> します。想定用途は **コンテナ内で未信頼コードや AI エージェントを実行する**
> ケースで、乗っ取られたプロセスが `sudo` で root へ昇格できなくなります。
> UID/GID/DOCKER_GID の再マップは無影響 — entrypoint が降格前に root で実行する
> ため — 止まるのは起動後の手動 `sudo` のみです。硬化したコンテナで root が要る
> ときはホストから `docker exec -u root -it <container> su -` で取得してください
> （docker socket が無いコンテナ内プロセスにはこの経路がありません）。`su -` を
> 通すのは、`docker exec` の root の `PATH` の末尾にはプラグインのディレクトリが
> あり、その一部はユーザーが書けるためです（[`PATH` に入るプラグインの
> ディレクトリ](plugins.ja.md#path-に入るプラグインのディレクトリ)）。`su -`・
> `sudo -i`・`sudo` はそれを足しません。`bash -l` は Ubuntu と Amazon Linux では残します。

### チームで 1 つのイメージを共有する

`shared_image` を書くと、CI がイメージを 1 回ビルドし、全員がそれからコンテナを起動します。VS Code でも `manage.sh up` でも、自分の機械ではビルドしません。

```toml
[container]
service_name = "app"
username = "dev"
image = "debian"
image_version = "13"
shared_image = "ghcr.io/<owner>/<name>" # タグは書かない。cocoon gen が付ける
```

**タグ**。`cocoon gen` が、イメージの材料から計算します。Dockerfile、エントリポイント、プラグインのインストールスクリプト、ビルド引数、[`[[container.skel]]`](#containerskel) のファイルの中身と実行権限です。どれかが変わる設定にするとタグも変わるので、古いイメージが新しい設定のものとして使われることはありません。`[ports]`・`[env]`・`[container.resources]`・`[devcontainer]` ではタグは変わりません。ホームの下のマウントやボリュームでは変わります。そのディレクトリがイメージに入るためです。タグ付きの名前は `docker-compose.yml` と、`.env` の `SHARED_IMAGE` に入ります。全員と CI のタグが揃うように、`.devcontainer/` をコミットしてください。複数の機械で `cocoon gen` を実行するなら、cocoon の版を揃えてください。違うとタグが変わることがあります。プロジェクトのディレクトリの名前が違ってもタグは同じですが、名前は `.env` の `COMPOSE_PROJECT_NAME` に入るので、違う名前のディレクトリでは `cocoon gen --check` が落ちます。

**イメージの用意**。コンテナが起動する前に `manage.sh prepare` が走ります。VS Code は生成された `initializeCommand` で、`manage.sh up` は最初に、これを実行します。

| イメージ | 動き |
|---|---|
| この機械にある | コンテナを起動する。何も取りに行かないので、オフラインでも動く。 |
| レジストリにある | 取ってくる。 |
| レジストリにまだ無い（このタグが） | この機械でビルドする。設定を変えた直後はこれになる。できたイメージはこの機械だけに残る。cocoon は push しない。 |
| レジストリに断られる | 止まり、実行すべき `docker login` を示す。ghcr.io は、パッケージ自体が無いときも同じ答えを返す。 |
| 届かない、ほかの理由で取れない | 止まり、Docker のエラーを見せる。 |
| この機械の CPU 用ではない | 止まる。`./.devcontainer/manage.sh build` でビルドしてから、起動し直す。 |

前のコンテナがあるときも止まります。そのコンテナは古いイメージのままだからです。[`[devcontainer]`](#devcontainer) に自分の `initializeCommand` を書くと、生成されたものを置き換えます。そこに `./.devcontainer/manage.sh prepare` を足してください。足さなくても Dev Containers はイメージを取りますが、レジストリに無いイメージをビルドはしません。

**設定が変わったとき**。タグが変わる変更を取り込んだら、VS Code で「コンテナーのリビルド」をします。開くだけだと、新しいイメージは取りますが、古いイメージのコンテナのままです。`manage.sh up` は自分でコンテナを作り直します。

**最初の 1 回**。各自がログインします。ghcr.io なら、`read:packages` の権限を持つ personal access token (classic) を作り、`docker login ghcr.io -u <GitHub の名前>` のパスワードに貼ります。

**CI でのビルドと push**。ビルドの設定は `docker-compose.build.yml` に分けてあります。compose ファイルにビルドの設定があると、Dev Containers は必ずビルドするためです。ビルドするときは 2 つを重ねます。

```bash
cocoon gen --check # gen を忘れると、古いタグのまま残る
cd .devcontainer
image="$(sed -n 's/^SHARED_IMAGE=//p' .env)"
docker buildx create --use --driver docker-container
docker buildx bake --allow=fs.read=.. \
  -f docker-compose.yml -f docker-compose.build.yml --push <service_name>
```

`docker buildx imagetools inspect "$image"` でタグが見つかれば、ビルドは省けます。プルリクエストの時点でも push してください。マージされたときには、イメージがもうあります。イメージに秘密情報は要りません。[`[container.sudo]`](#containersudo) の `mode = "password"` でも、パスワードはコンテナの起動時に設定されます。

**この機械でビルドする**。`manage.sh build` と `rebuild` は、共有のタグの名前でこの機械にビルドし、コンテナはそのイメージで動きます。共有のイメージに戻すには、`./.devcontainer/manage.sh clean image` の後にコンテナを起動し直します。`clean image` と `clean` が消すのは今のタグのイメージだけで、前のタグのものは残ります。別の場所に clone した同じプロジェクトなど、ほかのコンテナが使っていると、Docker のエラーで止まります。

**限界**。

- [`[dockerfile]`](#dockerfile) に自分で書いた `COPY` が写すファイルと `.dockerignore` は、タグに入りません。変えたときは、書いた断片も変えてください（コメントで足ります）。
- [`[[container.skel]]`](#containerskel) の `source` がディレクトリなら、中のファイルは全部タグに数えます。`.DS_Store` のような、git に入っていない物もです。そのまま作ったタグは CI が計算するタグと違い、CI の `cocoon gen --check` が落ちます。そのファイルを消して、`cocoon gen` をやり直してください。同じ理由で、`source` に `.devcontainer` を含めないでください。前のタグが中にあるので、`cocoon gen` のたびにタグが変わります。
- タグが同じ間、イメージの中身はビルドした時点のままです。ディストリビューションのパッケージと、版の固定も `cocoon.lock` の記録も無いプラグインが当たります。
- [`[certificates]`](#certificates) の `enable = true` とは併用できません。各ホストの CA ファイルをイメージに焼き込むためです。

`shared_image` を消すと、各自の機械でのビルドに戻ります。`cocoon gen` は、自分が書いた `docker-compose.build.yml` を消します。

### `[container.sudo]`

| フィールド | 型 | 説明 |
|---|---|---|
| `mode` | string | `"nopasswd"`（既定）または `"password"`。 |

イメージに焼き込む sudoers の方針を選びます。`"nopasswd"`（またはセクション省略）
は passwordless sudo を付与します。`"password"` は `sudo` にパスワードを要求します。

`mode = "password"` のとき、パスワードは**コンテナの起動のたびに**
`.devcontainer/.env.local` の `SUDO_PASSWORD=<パスワード>` の行から読みます。
compose がこのファイルを secret としてコンテナにマウントし、エントリポイントが
そこからパスワードを設定します。イメージには平文もハッシュも入らないので、
ファイルが無くてもビルドできます。コンテナの環境変数や `docker inspect` にも
パスワードは出ません。変えるときは、ファイルを編集してコンテナを再起動してください。

**ファイルに使える `SUDO_PASSWORD` の行が無ければ、`sudo` はどのパスワードも断ります** —
password モードは passwordless へ暗黙にフォールバックしません。ファイル自体が無いと、compose は
コンテナを起動しません。[`[container.capabilities]`](#containercapabilities) で `DAC_OVERRIDE` を
落とさないでください。落とすと、自分だけが読めるファイルをエントリポイントが読めず、`sudo` は断ります。`.env.local` が無いか
空なら `cocoon gen` が警告し、`./.devcontainer/manage.sh prepare` は書くべき行を
示して止まります。`manage.sh up` と `rebuild` は最初にこれを実行し、VS Code は
生成された `initializeCommand` で実行します。[`[devcontainer]`](#devcontainer) に自分の
`initializeCommand` を書くと、生成されたものを置き換えます。検査を残すには、そこに
`./.devcontainer/manage.sh prepare` を足してください。

`cocoon gen` は `.env.local` を除外する `.devcontainer/.gitignore` も書きます。
このファイルは各自のホストに置くものなので、各開発者が自分で用意します。
`cocoon init --sudo password` は対話的にこれを生成します（mode 0600）。

`mode = "password"` は `[container.security_opt] no_new_privileges = true` とは
排他です（後者は setuid 昇格を遮断するためパスワードが使えなくなる）。`cocoon gen`
と `cocoon lock` はこの組合せを拒否します。sudo を完全に無効化したいときは `mode = "none"` ではなく
`no_new_privileges` を使ってください（`mode` に `"none"` はありません）。password
モードをやめた場合、不要になった `.devcontainer/.gitignore` は手動で削除してください
（cocoon は再生成を止めますが削除はしません）。

### `[[container.skel]]`

`/etc/skel` 経由で新規ユーザーのホームに dotfiles を配置。配列なので複数指定可能。

| フィールド | 型 | バリデーション |
|---|---|---|
| `source` | string | build context（プロジェクトルート。`cocoon gen --output` のときはその出力先）からの相対。各段は `[A-Za-z0-9._+-]` だけ。先頭の `/`・`-` と、空の段・`.`・`..` の段は不可。イメージの build は build context を `/` として読むので、`source` そのものか、build context からそこまでの途中のディレクトリにあるシンボリックリンクは、相対で、`..` は先頭だけで、build context の上へ出ないものでなければならない（そうでないと、build はあなたのシステムと違う所へたどる）。無いとき、あなたのユーザーがそれか中の物を読めないとき、そこにそうでないリンクがあるときは、`source` を読む `cocoon gen` が止まる。 |
| `target` | string | `/etc/skel` 相対。同上、末尾の `/` も不可。 |

どちらのパスも生成される Dockerfile の `COPY` の行に引用なしで入り、`$`・ワイルドカード（`*`・`?`）・引用符は写る物を変えるので、`cocoon gen` と `cocoon lock` はほかの文字を拒む。そういう文字を名前に持つファイルを配るには、ディレクトリに入れてそのディレクトリを `source` に書く。中の名前は検査されない。

```toml
[[container.skel]]
source = ".cocoon/skel/example.bashrc"
target = ".bashrc"
```

バインドマウント（[`[[mounts]]`](#mounts)・[`[home_files]`](#home_files)・作業ディレクトリ）が項の `target` かその親のディレクトリにあると、ファイルは必ず隠れるので、`cocoon gen` と `cocoon lock` が止まります。`source` を読む `cocoon gen` は、`target` のファイルが受けられない物も止めます。その中のマウントと、その場所の [`[volumes]`](#volumes) の値やプラグインの volume（ボリュームはディレクトリ）です。`source` のディレクトリが置くファイルについては、その場所とその中のマウントをすべて止めます。バインド・[`[volumes]`](#volumes) の値・プラグインの volume です。

`target` は、イメージの build が止まる場所には置けません。ログインシェルの rc ファイルや `/etc/skel` がどのホームにも置くファイルの中（`.bashrc/x`・`.profile/x`。`amazonlinux` では `.profile/x` の代わりに `.bash_profile/x`）と、`~/.image-sync` とその中は、`cocoon gen` と `cocoon lock` が止めます。`source` を読む `cocoon gen` は、`target` がそのファイルかほかの項のファイルのときのディレクトリの `source`、ほかの項のファイルの中の `target`（ファイル `.a` の下の `.a/b`）、`target` が `~/.local`・`~/.cocoon`・ほかの項の `source` が置くディレクトリ（ディレクトリ `.sdd` が `sub/` を持つときの `.sdd/sub`）のときのファイルの `source` も止めます。`~/.local`・`~/.cocoon` のディレクトリと、rc ファイルや `/etc/skel` が置くファイルの場所のファイルは構いません。イメージのファイルの代わりになります。

そこが名前付きボリューム（[`[volumes]`](#volumes) の項、starship の `~/.config` のようなプラグインのボリューム、`~/.cocoon`）なら、ファイルが届くのは最初の起動だけです。Docker は名前付きボリュームが空のときだけイメージの中身を写すので、ファイルを変えても、ボリュームを消すまで（`.devcontainer/manage.sh clean volumes`。中のデータも消えます）コンテナに届きません。`cocoon gen` が警告します。`~/.local` と、cocoon がイメージから写し直すプラグインのボリュームの下なら、作り直すたびに届きます。作り直すたびに届けたいときは、`target` をボリュームの外に置いてください。

---

## `[plugins]` (必須)

| フィールド | 型 | バリデーション |
|---|---|---|
| `enable` | array of strings | 各要素は `"<id>"` か `"<id>=<version>"`。id は `^[a-z][a-z0-9-]*$`。id の重複不可。どのレイヤー（プロジェクトの `.cocoon/plugins/<id>/`・ユーザーの `~/.cocoon/plugins/<id>/`・組み込み）にも `plugin.toml` の無い id は、`cocoon gen` と `cocoon lock` が誤りで止まる。**配列の順序が install 順序**（保持される）。 |

`enable` は有効化リストであると同時にバージョン pin リストでもあります — バージョンは
id と同じ要素の `=` の後にインラインで書きます。各要素は次のいずれか:

| 要素の形式 | 意味 |
|---|---|
| `"<id>"` | 有効化、未 pin。upstream 最新へ解決し、`cocoon lock` が具体バージョンへ凍結。 |
| `"<id>=<version>"` | 厳密 pin。バージョンは **そのまま**（例: `"go=1.23.4"`、`"go==1.23.4"` ではない）。install スクリプトへ `$PIN` 経由で渡る。 |

ほかの形は受け付けない。次の形では `cocoon gen` と `cocoon lock` が止まり、何が誤りかを言う:
`"<id>=latest"` と `"<id>=*"`（`"<id>"` と書く）、範囲演算子 (`>=`, `^`, `~`, `<` …)、
2 つ目の `=`、要素のどこかの空白。

```toml
[plugins]
enable = [
    "go=1.23.4",       # 厳密 pin
    "uv",              # 未 pin: 最新。cocoon lock が凍結
    "github-cli",
]
```

利用可能なプラグイン一覧は `cocoon plugin list` で確認できます (埋め込み + ユーザー / プロジェクト上書き含む)。

一部のプラグインには、cocoon が再現可能なバージョンへ解決できる「latest」がありません
（`aws-cli` / `zig` — [`cocoon lock`](commands.ja.md#source-なしプラグイン) 参照）。
版を書かない要素では `cocoon lock` はこれらをスキップし（ビルドが非再現的に最新を解決）、
再現可能なビルドが必要なら `enable` 配列で厳密バージョンに pin します（例:
`"aws-cli=2.34.48"`）。

checksum は設定ファイルには **書きません**。per-arch SHA256 checksum は
`cocoon lock` が `cocoon.lock` ファイルに記録し、同時に版を書かない要素を具体的な
バージョンへ解決します。checksum が未記録のときも、ほとんどの install スクリプトは上流が
リリースと共に公開する checksum とダウンロードを照合します (trust-on-first-use)。残りは
検証なしでダウンロードし、版を pin していれば `cocoon gen` が警告します。
`verify = "pgp"` のプラグイン (例: `aws-cli`) は同梱署名でダウンロードを検証し、
checksum を一切持ちません。

### `[plugins.methods]`

`[install.methods]` を複数宣言するプラグインの install method を選びます。各キーは
`[plugins].enable` にあるプラグイン id、各値は method 名で、ここに無いプラグインは
`default_method` を使います。`[plugins].enable` に無いキーや、プラグインが
`[install.methods]` に宣言していない method があると `cocoon gen` と `cocoon lock` は止まります。

```toml
[plugins.methods]
rtk = "binary"
```

プラグインが method を宣言する方法は
[複数インストール方式](plugins.ja.md#複数インストール方式installmethods) を参照。

### `[plugins.options]`

プラグインが `[install.extra_versions]` で宣言する **サブコンポーネント版つまみ**
（`cocoon plugin show <id>` で確認可能）のためのプラグインごとサイドテーブル。
ここに載るのはその追加つまみ **のみ** で、プラグイン自身のバージョンは `enable`
配列に書きます（ここではない）。android-sdk が典型例です: `cmdline-tools` は
`enable`（`"android-sdk=14742923"`）で pin し、`api_level` / `build_tools` は
ここで選びます（SDK のどの部品がビルドのたびに変わらないかは
[`android-sdk`](plugins.ja.md#catalog-ツアー) 参照）:

```toml
[plugins]
enable = [
    "android-sdk=14742923",   # cmdline-tools のバージョン
]

[plugins.options]
android-sdk = { api_level = "36", build_tools = "36.0.0" }
```

各キーは `[plugins].enable` にあるプラグイン id（無いキーがあると `cocoon gen` と
`cocoon lock` は止まります）、各値はインラインテーブル。プラグインが
`[install.extra_versions]` で宣言したキーのみ受理されます — 未知のキー（typo や上流で削除された宣言）は default に
黙ってフォールバックせず `cocoon gen` と `cocoon lock` が止まります。

プラグインが **list** として宣言したつまみは、単一の値ではなく文字列の配列を
取ります。android-sdk の `extra_packages` は、既定の platform-tools / platform /
build-tools に加えて任意の `sdkmanager` パッケージ（例: エミュレータと
システムイメージ）を入れます:

```toml
[plugins.options]
android-sdk = { api_level = "36", build_tools = "36.0.0", extra_packages = [
    "emulator",
    "system-images;android-36;google_apis;x86_64",
] }
```

要素は空白 1 つで連結されて install スクリプトに渡るため、各要素は 1 つの
トークンである必要があります。空文字列や空白を含む要素は拒否されます。
プラグインが単一値として宣言しているキーに配列を書いた場合
（`api_level = ["36", "37"]`）も拒否されます。

command-line tools 24.0 以降の `sdkmanager` は Android CLI を呼びます。
コンテナの中で `sdkmanager` を使うと、Android CLI が初回に自身（約 275MB）を
`~/.android` にダウンロードし、利用状況を送信します。送信せずにパッケージを
入れるには、代わりに `android --no-metrics sdk install <package>` を使います。
イメージのビルドは自分で `--no-metrics` を渡し、root の `~/.android` に何も残しません。

**手動 checksum。** per-arch checksum は通常 `cocoon.lock` にあり、`cocoon lock` が
記録します（上流が公開していなければ `--download` を付けたとき）。ここに手書きすることも
できます。たとえば、自分で確かめた値を必須にしたいときです。手書きの checksum は
`cocoon.lock` の値より優先され、`cocoon lock` はその checksum を取りに行きません:

```toml
[plugins.options]
codex = { checksum_amd64 = "<64-hex>", checksum_arm64 = "<64-hex>" }
```

`[metadata].arches` を宣言したプラグインは、そのアーキテクチャの checksum だけで
よい（`android-studio = { checksum_amd64 = "<64-hex>" }`）。`shared_checksum` を宣言した
プラグインは、どのアーキテクチャでも同じファイルを落とすので、checksum は 1 つでよい
（`android-sdk = { checksum_amd64 = "<64-hex>" }`）。

`flutter`・`zig`・`android-studio` も、手書きの checksum は要りません。その版に
ついて上流の一覧が載せている値を、`cocoon lock` が記録します。一覧に無い版では
`cocoon lock` が止まるので、そのときだけ手書きします。

`checksum_*` の値は 64 桁の小文字 16 進数で、1 つの版のものです。pin を変えたら
書き直します。`verify = "pgp"` プラグイン（スクリプト内で署名検証）や、install method が
`installer` / `apt` / `dnf` のプラグイン（上流スクリプト・apt-get・dnf で導入し
`$CHECKSUM_*` を消費しない）への設定は拒否されます。
override 値はインラインバージョンと同じ文字制約に従います: `"`, `\`, `\n`,
`\r`, `$`, backtick は不可（いずれも Dockerfile の RUN プレフィックス
`KEY="..."` env ペアに展開されるため）。宣言方法は[プラグイン作成ガイド](plugins.ja.md)を参照。

---

## `[lockfile]`

任意。lock ファイルの設定です。lock ファイルは、探索された設定ファイルと同じディレクトリに
`cocoon lock` が書き、`cocoon gen` が読みます。

| フィールド | 型 | デフォルト | 説明 |
|---|---|---|---|
| `name` | string | `cocoon.lock` | lock ファイルの basename。`[A-Za-z0-9._-]` の単一ファイル名で、`.lock` で終わること（大文字・小文字は問わない。`deps.lock`、`Deps.LOCK`）— `/` 不可（lock は常に設定ファイルの隣に置かれる）、`.` / `..` 不可。`.lock` で終わる決まりは、lock が設定ファイル、`cocoon gen workspace` の書く `<名前>.code-workspace` のファイル、`.cocoon`・`.devcontainer` のディレクトリを上書きしないためのもの（どれも `.lock` で終わらない）。答えはホストで変わらないので、大文字と小文字を区別しないファイルシステム（macOS の既定）では設定ファイルそのものになる `Cocoon.toml` も、Linux で同じく断る。 |
| `min_release_age_days` | integer | 制限なし | 公開から何日経った版を、`cocoon lock` が版を固定していないプラグインに選んでよいか。1〜365。[下記](#min_release_age_days)を参照。 |

```toml
[lockfile]
name = "deps.lock"
min_release_age_days = 7
```

`name` を省略すればデフォルトの `cocoon.lock` のまま。名前は lock の
`inputs_hash` に含まれないため、変えても `cocoon gen` / `cocoon lock --check` に対して
lock が古くはなりません。どのコマンドも新しい名前のファイルだけを探すので、ファイルも
同じ名前に変えてください。変えないと `cocoon gen` は lock を見つけられず lock 無しで作り、
`cocoon gen --locked` と `cocoon lock --check` は lock が無いとして止まり、`cocoon lock` は
版を固定していないプラグインの版をすべて選び直して新しい lock を書きます。古い名前のファイルは、cocoon は
消しも変えもしません。

### `min_release_age_days`

盗まれたアカウントで公開された版は、数日のうちに見つかって取り下げられることが
多くあります。`min_release_age_days = 7` と書くと、`cocoon lock` と
`cocoon lock --upgrade` は、公開から 7 日（7 × 24 時間）以上経った中でいちばん新しい版を
版を固定していないプラグインに選びます。

```text
ロックしました uv 0.13.13（最新の 0.13.17 は 2026-12-16 の公開で、まだ 7 日経っていません）
```

`cocoon lock` が版を固定していないプラグインの版を選ぶのは、まだ lock に無いプラグイン、lock の項を手で書いた版から
lock したプラグイン（`"uv=0.13.17"` を lock した後に `"uv"` へ戻したとき）、`--upgrade` を付けたときです。
それ以外は、日付を見ずに lock の項をそのまま使います。選ぶときは、公開から日数を満たした中で
いちばん新しい版（以下「日数を満たす版」）、上流の最新の版、lock にある版の 3 つを比べます。
上流の最新より大きい lock の版（上流が取り下げた版）は、無いものとして扱います。

| 日数を満たす版 | lock にある版 | `cocoon lock` |
|---|---|---|
| 最新の版 | 問わない | 最新の版を lock する |
| 最新より古い | 日数を満たす版より新しい | lock の版を残し、警告する |
| 最新より古い | 無い、または日数を満たす版より新しくない | 日数を満たす版を lock する |
| 無い、または上流が最新の公開日を示さない | 版を固定せずに lock した版 | lock の版を残し、警告する |
| 無い、または上流が最新の公開日を示さない | 無い、または手で書いた版から lock した版 | 止まり、lock ファイルを変えない。`[plugins].enable` で版を指定する |

公開日の取り先を[宣言](plugins.ja.md#バージョン対応プラグインversion_capable--true)していない自作のプラグインでは、上流が公開日を示しません。

日数を待たずに修正版を入れるには、`"uv=0.13.17"` と版を書きます。手で書いた版の公開日は
見ません。後で `"uv"` に戻すと、次の `cocoon lock` は、手で書いた版を lock にある版として表のとおりに選びます。
日数を満たすもっと新しい版が無い間はその版を残し、それより古い版にするのは上流がその版を取り下げたときだけです。
日数を満たす版が 1 つも無い間は止まるので、それまでは版を書いたままにしてください。
版を残すか選ぶと、その項は版を固定せずに lock した版になります。その後の `cocoon lock` は日付を見ずにその版を
使い続けるので、日数を満たす新しい版が出たら `cocoon lock --upgrade`（このプラグインだけなら
`cocoon lock --upgrade uv`）で上げてください。

この設定は `inputs_hash` に含まれず、既に lock にある版はそのまま残ります。それも
選び直すには、lock ファイルを消して `cocoon lock` を実行してください。

GitHub の API を呼ぶ回数が増えます。最新の版が新しすぎるプラグインの多くは 1〜2 回、
30 日を設定した codex では最大 9 回です。多くのプラグインを有効にするなら
`GITHUB_TOKEN` を設定してください。トークン無しでは 1 時間に 60 回までです。

守れないもの:

- 手で書いた版と、既に lock にある版。
- lock を使わずに入るもの: lock できないプラグイン（`claude-code`・`rust` など）、apt と dnf の
  パッケージ、lock 無しで `cocoon gen` したときの、版を固定していないプラグイン。ビルドは最新を入れます。
- 設定した日数のうちに誰も気付かない攻撃。
- 時計のずれ: 日数はマシンの時計で数えるため、進んでいると新しい版が通ります。
- 日付は上流が示すものです。GitHub のリリース・`go`・`dart`・`android-sdk` では、公開の後に差し替えたファイルは新しい
  ものとして数えます。`kubectl`・`terraform`・`session-manager-plugin`・`cocoon` は別の
  場所から落とし、見るのは GitHub のリリースの日付だけなので、その場所での差し替えには
  気付けません。`android-studio` と `flutter` は版・日付・checksum を 1 つの一覧から読むので、その中身が
  後から変わっても気付けません。

---

## `[apt]`

パッケージを apt で入れる image のための節です。`amazonlinux` だけは [`[dnf]`](#dnf) を使います。

| フィールド | 型 | 説明 |
|---|---|---|
| `packages` | array of strings | cocoon の最小ベース + init で選択したカテゴリに追加する Debian パッケージ。各要素は `name[:arch][=version\|/release]` の形で、名前は小文字の Debian パッケージ名（`^[a-z0-9][a-z0-9+.-]+$`）。前後の空白は取り除かれるが、名前の途中の空白・シェル記号・apt-get のオプションは拒否される。イメージによって名前が違うパッケージは `"a \| b"` の形で代替候補を並べられる（下記）。 |

#### 代替候補（`"a | b"`）

リリースの間で改名されたライブラリがあり（例: 64bit `time_t` 移行で Debian 13 / Ubuntu 24.04 の `libasound2` は `libasound2t64` になった）、対応イメージすべてで通る名前が無いことがある。1 つの要素の中に `|` で区切って候補を書く:

```toml
[apt]
packages = ["libasound2t64 | libasound2", "fonts-noto-cjk"]
```

- ビルド時に左から順に `apt-get install -s` で試し、最初にインストールできた候補を入れる。選んだ候補はビルドログに出る（`cocoon: apt alternative -> …`）。提供元が 1 つだけの仮想パッケージもインストール可能とみなす。
- どの候補も入らない場合は、候補を示すエラーでビルドが止まる。
- `|` の前後の空白は任意。空の候補（`"a |"`、`"a || b"`）は拒否される。
- プラグインの `plugin.toml` の `[apt].packages` でも同じ記法が使える。
- 重複除去ではグループを 1 つの要素として扱う。空白の違いだけの同じグループは 1 つにまとまるが、グループ内の候補は単一名の要素とは比較せず、ベースパッケージとの重複警告もグループには出ない。
- グループを含まない層の出力はこれまでと変わらない。

### `[apt.mirror]`

| フィールド | 型 | バリデーション |
|---|---|---|
| `url` | string | `http://` または `https://` で始まる必要あり。生成 Dockerfile の sed 処理を壊さないため空白・`'`・`|`・`&`・`\` 不可。 |

Debian ベースの image では、security の更新は元の `http://deb.debian.org/debian-security` から取ります。Debian のミラーは、同じ URL の下に security を持たないためです。`ubuntu` では、security もミラーから取ります。

### `[apt.proxy]`

| フィールド | 型 | 備考 |
|---|---|---|
| `http` | string | `http://` または `https://`。 |
| `https` | string | 同上。 |

### `[[apt.sources]]`

signed-by GPG キー方式のサードパーティ apt リポジトリ。`key_url` から取得したキーを `/etc/apt/keyrings/` 配下に dearmor して配置。

| フィールド | 型 | 備考 |
|---|---|---|
| `name` | string | `^[a-z][a-z0-9-]*$`。一意。 |
| `suite` | string | `^[a-z][a-z0-9._-]*$`。 |
| `components` | array of strings | 1 件以上。各要素は `^[a-z][a-z0-9_-]*$`。 |
| `url` | string | `http://` または `https://`。 |
| `key_url` | string | `http://` または `https://`。 |
| `arch` | string | `amd64` \| `arm64` \| `i386` \| `armhf` \| `ppc64el` \| `s390x` (任意)。 |

---

## `[dnf]`

パッケージを dnf で入れる `image = "amazonlinux"` のための節です。パッケージは dnf の名前で書きます。Debian の名前とは違うことがよくあります（`xz-utils` でなく `xz`）。

| フィールド | 型 | 説明 |
|---|---|---|
| `packages` | array of strings | cocoon の最小ベース + init で選択したカテゴリに追加するパッケージ。各要素はパッケージ名で、版も付けられる: `"jq"`・`"python3.14"`・`"nginx-1.31.11"`。オプション・グループ（`@…`）・パス・URL・ワイルドカードは拒否される。 |
| `proxy` | string | dnf のプロキシ。HTTP と HTTPS の両方に効く。`http://` または `https://`。`/etc/dnf/dnf.conf` に書くので、起動したコンテナの中の `dnf` も使う。 |
| `repo_packages` | array of strings | `spal-release` のような、リポジトリを足すパッケージ。`[[dnf.repos]]` の後、`packages` の前に入れるので、足したリポジトリの物を `packages` に書ける。書き方は `packages` と同じ。 |

パッケージが実在するかは、ビルドのときに初めて分かります。どのリポジトリにも無い名前だと、ビルドが `No match for argument: <名前>` で止まります。

### `[[dnf.repos]]`

サードパーティ dnf リポジトリ。ここから入れるパッケージは、どれも `key_url` の鍵で署名されている必要があります。この確認は切れません。リポジトリの HTTPS の証明書が社内などのプライベート CA のものなら、[`[certificates]`](#certificates) も設定してください。ビルドは、リポジトリを読む前にその CA を信頼します。

| フィールド | 型 | 備考 |
|---|---|---|
| `name` | string | 必須。`^[a-z][a-z0-9-]*$`。一意。コンテナの中でのリポジトリの id は `cocoon-<name>`。 |
| `url` | string | 必須。`http://` または `https://`。`repodata/` のあるディレクトリ。`$basearch` は `x86_64` か `aarch64` になる。 |
| `key_url` | string | 必須。`http://` または `https://`。 |

プラグイン 2 つ、Amazon Linux のパッケージ、自分で足したリポジトリのパッケージ 1 つを入れる `cocoon.toml` の全体:

```toml
[container]
service_name = "myapp"
username = "dev"
image = "amazonlinux"
image_version = "2023"
docker_socket = true

[plugins]
enable = ["node", "docker-cli"]

[dnf]
packages = ["git", "jq", "vim-enhanced", "packer"]

[[dnf.repos]]
name = "hashicorp"
url = "https://rpm.releases.hashicorp.com/AmazonLinux/latest/$basearch/stable"
key_url = "https://rpm.releases.hashicorp.com/gpg"
```

- **つながらないリポジトリ**があると、ビルドが止まります。後からコンテナの中で走らせる `dnf install` も、そのリポジトリの物が要らないときまで含めて、全部止まります。プラグイン（`docker-cli`・`github-cli` など）が足すリポジトリも同じです。その回だけ外すには、id を渡します: `sudo dnf install --disablerepo=cocoon-hashicorp <パッケージ>`。id は `dnf repolist` で分かります。
- **自分のリポジトリと Amazon Linux の両方にあるパッケージ**は、版の高い方が入ります。dnf は、版の前に付く番号（エポック）を先に比べます。そのため nginx.org の nginx は、版が新しくても Amazon Linux の物に負けます。`packages` に版まで書く（`"nginx-1.31.11"`）と入ります。

#### Amazon Linux に無いパッケージ

`fzf`・`fd-find`・`ncdu` は、SPAL（Supplementary Packages for Amazon Linux）にあります。自分で足すリポジトリです:

```toml
[dnf]
repo_packages = ["spal-release"]
packages = ["fzf", "fd-find", "ncdu"]
```

cocoon が SPAL を黙って足さないのは、AWS が SPAL のパッケージの CVE を追跡していないためです。検査で何も見つからなくても、安全とは言えません。`bat` と `zsh-autosuggestions` は SPAL にもありません。

---

## `[ports]`

| フィールド | 型 | 説明 |
|---|---|---|
| `forward` | array | Compose short-form 文字列、または long-form テーブル。short form は `[HOST_IP:][HOST:]CONTAINER[/PROTOCOL]` を網羅し、数値範囲 (`N-M`) と `tcp`/`udp` プロトコルを受理。long form は `target` / `published` / `host_ip` / `protocol` / `mode` キーを持つ。 |

short-form で受け付ける形の例 (`cocoon init --ports` と `cocoon gen` が同じ規則で検証):

```toml
[ports]
forward = [
    "3000",                            # コンテナポートのみ
    "3000-3005",                       # コンテナ範囲
    "8000:8000",                       # host:container
    "9090-9091:8080-8081",             # host 範囲:container 範囲
    "49100:22",                        # host:container
    "127.0.0.1:8001:8001",             # IPv4 バインド:host:container
    "127.0.0.1:5000-5010:5000-5010",   # IPv4 バインド:host 範囲:container 範囲
    "6060:6060/udp",                   # host:container/protocol
    "[::1]:80:80",                     # IPv6 バインド:host:container
]
```

各数値要素は `[1, 65535]` の範囲内であること。

---

## `[volumes]`

コンテナホーム配下にマウントする named Docker ボリューム。書式: `<ボリューム名> = <コンテナ内パス>`。

ボリューム名は `[A-Za-z0-9._-]` からなり、`.` で始めない。名前は docker-compose の volume 指定の先頭にそのまま入り、`.` で始まるとホストのパスと読まれるため。サイドカーの `volumes` のキーは、ボリュームが `<サイドカー名>_<キー>` の名前になるので `.` で始めてよい。生成する compose のボリュームは名前が 1 つずつ別でなければならない。`[volumes]` のキーがサイドカーの `<サイドカー名>_<キー>`・別の場所のプラグインのボリューム・`local` か `cocoon`（cocoon 自身のもの）と同じだと `cocoon gen` と `cocoon lock` が止まる。サイドカーのボリュームの Docker の名前 `<サイドカー名>_<キー>` が本体の `<service_name>_<名前>` と同じときも止まる。

```toml
[volumes]
my-data = "/home/${USERNAME}/.my-tool"
```

パスの `${USERNAME}` は `cocoon gen` が `[container].username` に置き換えるので、ホストのシェルの `USERNAME` では変わらない。

各値はコンテナのパスで、絶対パス、各段は `[A-Za-z0-9._+-]` と `${USERNAME}` プレースホルダだけ、空の段・`.`・`..` の段は不可（末尾の `/` 1 つは可）。パスは生成される Dockerfile の `RUN` の行と docker-compose の volume 指定に引用なしで入るので、`cocoon gen` と `cocoon lock` はほかの値を拒む。`[[mounts]]` の `target` と、サイドカーの `volumes` の値・`mounts` の target もこのパスの決まりに従う（下のホームの決まりは当たらない）。

値はホームより下のディレクトリ（`/home/${USERNAME}/…`、または実のユーザー名で書いた同じパス）でなければならない。ホームそのもの（`/home/${USERNAME}`）、その上（`/home`）、ホームの外（`/var/lib/docker`・`/opt/data`・`/tmp`）の値は `cocoon gen` と `cocoon lock` が拒む。Docker は名前付きボリュームが空のときだけイメージの中身を写すので、最初の起動の後は、作り直したイメージの中身がボリュームの所に届かない。ホームの中では、シェルの rc ファイル、[`[[container.skel]]`](#containerskel) のファイル、image-sync が `~/.local` とプラグインのボリュームに写す中身。ホームの外では、パッケージ、apt の記録、cocoon の設定。ホームの外の場所を残したいなら、[`[[mounts]]`](#mounts) の bind mount で書く。

値は、cocoon とプラグインが持つ場所とも重ならないようにする。cocoon のボリューム（`~/.local`・`~/.cocoon`）か有効なプラグインのボリューム（starship なら `~/.config/foo`）の中の値は、`cocoon gen` と `cocoon lock` が拒む。そこはもうボリュームで作り直しても残るので書かなくてよく、外のボリュームへのイメージからの写しもそこを飛ばすため。そのボリュームの中の bind mount（ワークスペース・`[[mounts]]` の target）の上の値は通る。値をいちばん近くで囲むマウントで決める。ほかの `[volumes]` の値の中の値も通る。それぞれが別のボリュームになる。別に分けたいなら `/home/${USERNAME}/.my-tool` のように外に書く。`cocoon gen` と `cocoon lock` は、`~/.local`・`~/.cocoon`・`~/.image-sync` そのものと `~/.image-sync` の中、ワークスペースそのもの、イメージの中のファイルとその中も拒む。イメージの中のファイルは、選んだシェルの rc ファイル（`~/.bashrc` か `~/.zshrc`）と、`/etc/skel` がどのホームにも置くファイル（`~/.bashrc`・`~/.profile`・`~/.bash_logout`。`amazonlinux` では `~/.profile` の代わりに `~/.bash_profile`）。ボリュームはディレクトリで、ファイルの場所にもその中にも置けず、イメージの build が止まるため。[`[[container.skel]]`](#containerskel) の source を読む `cocoon gen` は、ファイルの項の `target` と、項のディレクトリが置くファイルの、場所とその中の値も拒む。イメージにあるほかのファイル（`[dockerfile]` の段やプラグインが書くファイルなど）の場所なら、イメージの build が止まる。プラグインのボリュームと同じ値（starship なら `~/.config`）は、警告を出してそのボリュームにまとめる。

ホームの下の各マウント先（ボリューム・`[[mounts]]` の target・`[home_files]` のファイル・ワークスペース）までの途中のディレクトリは、イメージがユーザーの物として作る。既にあるボリュームの中に後からマウントを足すと、Docker がその中に作るディレクトリは root の物のまま残る。ボリュームを作り直す（`.devcontainer/manage.sh clean volumes`。中のデータは消える）か、`docker exec -u root` で `chown` する。

---

## `[env]`

コンテナへ渡す環境変数。キーは `^[A-Za-z_][A-Za-z0-9_]*$`。値には `${VAR}` を書けます。`cocoon gen` はそのまま compose ファイルに書き、Docker Compose が走るたびに解決します。まず `docker compose` を走らせるシェルの環境、次に `.devcontainer/.env` の値を使います。どちらにも無い変数は、警告が出て空文字になります。`.devcontainer/.env` は `cocoon gen` が書き直すので、自分の変数はそこではなくシェルに置いてください。コンテナは作られたときの値を持ち続けます。値を変えた後は、`docker compose up`（`.devcontainer/manage.sh up`）なら新しい値で作り直され、`docker compose restart` では変わりません。

イメージに焼き込む値（後ろに足す `PATH` など）は [`[container.env]`](#containerenv) を使ってください。[そこの表](#containerenv)で環境変数の表を比べています。

次の名前は、ここでも [`[container.env]`](#containerenv)・[`[container.shell.env]`](#containershell)・プラグインの `[install.env]` でも書けません。どれもコンテナの環境に入るためです。cocoon かコンテナのユーザーが決める `HOME`・`USER`・`USERNAME`・`CONTAINER_SERVICE_NAME`・`COCOON_*` と、`COMPOSE_*` の名前すべてです。Docker Compose は `COMPOSE_*` をプロジェクトの `.env` より先に環境から読むので、コンテナの中で走る `docker compose` はどれもその値を使い、そこで起動した別のプロジェクトも同じです。`COMPOSE_PROJECT_NAME` なら、そのプロジェクトはこのコンテナのプロジェクト名になり、その `manage.sh clean` はこのコンテナを止めて消します。1 つのコマンドにだけ渡すときは、コマンドの前に付けてください（`COMPOSE_PROJECT_NAME=x docker compose …`）。ほかの名前もそのようなプロジェクトに届きます。Docker Compose は、compose ファイルに残る `${…}`（`[env]` の値、`[[mounts]] source`）を、まずこのコンテナの環境から読みます。

設定ファイルに専用の書き場所がある名前も、片方の値がもう片方を黙って打ち消さないように断ります。

| 名前 | 断る表 | 書き場所 |
|---|---|---|
| `TZ` | `[env]`・`[container.env]`・プラグインの `[install.env]` | [`[locale]`](#locale) の `timezone` |
| `LANG`・`LANGUAGE`・`LC_*` | 同上 | [`[locale]`](#locale) の `lang` |
| `PATH` | `[env]` | [`[container.env]`](#containerenv) に `"$PATH:<dir>"` の形で |

ここの `PATH` はイメージの `PATH` を置き換え（`$PATH` はホストの値です）、プラグインのツールやエントリポイントが見つからなくなります。どれも、自分のシェルでだけ変えるなら [`[container.shell.env]`](#containershell) に書いてください。サイドカーの `[services.<name>.env]` にはどれも書けます。

```toml
[env]
OPENAI_API_KEY = "${OPENAI_API_KEY}"
DEBUG          = "1"
```

---

## `[[mounts]]`

ホストからコンテナへの追加バインドマウント。配列なので複数指定可能。

| フィールド | 型 | 必須 | 説明 |
|---|---|---|---|
| `source` | string | yes | ホスト側パス。`/`・`.`・`~`・`$` のどれかで始める（ほかの値は Docker Compose が volume の名前と読む）。`${…}` の外の `:` は不可（Docker Compose がホストのパスの終わりと読む）。Docker Compose は `${…}` を展開してからパスを読むので、展開で入る `:` や先頭は検査されない。 |
| `target` | string | yes | コンテナ側パス。[`[volumes]`](#volumes) の値と同じパスの決まり：絶対パス、各段は `[A-Za-z0-9._+-]` と `${USERNAME}` プレースホルダだけ、空の段・`.`・`..` の段は不可。ホームの外でもよい。 |
| `readonly` | bool | no | デフォルト `false`。 |

```toml
[[mounts]]
source   = "~/.ssh"
target   = "/home/${USERNAME}/.ssh"
readonly = true
```

`target` の `${USERNAME}` は `cocoon gen` が `[container].username` に置き換える。`source` はホストのパスなのでそのまま書き、中の `${…}` は `[env]` の値と同じく Docker Compose がホストのシェル、次に `.devcontainer/.env` から補間する。ホストのシェルに別の `USERNAME` があると、`source` と `target` の `${USERNAME}` が別の値になりうる。

Docker Compose はコンテナの 1 つのパスに 1 つのマウントだけを使うので、ほかのマウント（ほかの `[[mounts]]` の項、[`[home_files]`](#home_files)、[`[volumes]`](#volumes)、作業ディレクトリ、`[container].docker_socket`、cocoon が自分で使う `~/.local`・`~/.cocoon`・`~/.image-sync`）と同じ `target` は `cocoon gen` と `cocoon lock` が止める。プラグインの volume と同じパスの `target` は、その volume の代わりになる。プラグインの `refresh_volumes` の場所（bun なら `~/.bun`）なら、image-sync の写しはそこを飛ばすのでホストのファイルはそのままで、イメージにあるそのプラグインのファイル（道具そのもの）がコンテナに無いことを `cocoon gen` が警告する。マウントの中のマウントは構わないが、イメージが写しを置く `~/.image-sync` の中と、ファイルの中は除く。ファイルは、[`[home_files]`](#home_files) の項、シェルの rc ファイル、`/etc/skel` がどのホームにも置くファイル（`~/.bashrc`・`~/.profile`・`~/.bash_logout`。`amazonlinux` では `~/.profile` の代わりに `~/.bash_profile`）、`/var/run/docker.sock`。ファイルの中には何もマウントできず、イメージの build かコンテナの起動が止まるので、そこの `target` は `cocoon gen` と `cocoon lock` が止める。[`[[container.skel]]`](#containerskel) の source を読む `cocoon gen` は、ファイルの項の `target` の中と、項のディレクトリが置くファイルの中の `target` も止める。rc ファイルや `/etc/skel` が置くファイルの場所そのものの `target` は、`source` がファイルなら構わない。ホストのファイルがその代わりになり（ディレクトリならコンテナの起動が止まる）、バインドがシェルの rc ファイルを隠すと `cocoon gen` が警告する。ホーム全体（`/home/${USERNAME}`）の `target` は、イメージのホームのファイルと image-sync の写しを隠す。

---

## `[certificates]`

`~/.cocoon/certs/` からの TLS 証明書自動取り込みを opt-in で有効化する。

| フィールド | 型 | デフォルト | 備考 |
|---|---|---|---|
| `enable` | bool | `false` | `true` のときジェネレータがホスト TLS 証明書を build に配線する。 |

```toml
[certificates]
enable = true
```

セクション不在 / `enable = false` のときは、生成される `Dockerfile` / `docker-compose.yml` / `devcontainer.json` に **cert 関連の配線は一切乗りません** (`additional_contexts` / `RUN --mount=type=bind` / `initializeCommand` / `SSL_CERT_FILE` / `CURL_CA_BUNDLE` / `REQUESTS_CA_BUNDLE` / `NODE_EXTRA_CA_CERTS` ENV のいずれも出力されない)。社内 CA を扱わないチームは、corp-CA 機構ゼロの成果物を commit できます。

有効化時、プライベート CA (TLS インターセプトプロキシ、開発用自己署名 CA 等) をコンテナで信頼させたい場合、PEM 形式の `.crt` / `.cer` ファイルを **`~/.cocoon/certs/`** に置きます。コンテナビルド時に自動的にトラストストアへ取り込まれます。

あなたのユーザーが `~/.cocoon/certs/` を読めない・入れないときは、`cocoon gen` が何も書く前に止まります（入れないと build が止まり、読めないと証明書が入らないため）。

```sh
mkdir -p ~/.cocoon/certs
cp /path/to/corp-ca.crt ~/.cocoon/certs/
./.devcontainer/manage.sh build
```

このディレクトリは設定ファイルのセクションではなくホスト側のグローバル設定です。**複数の cocoon プロジェクトで同じ corp CA を共有できます** (プロジェクトごとに証明書をコピーする必要はありません)。

### チーム運用シナリオ

生成される `.devcontainer/` はホスト非依存で、コミットして共有する前提です: `.env` に `UID`/`GID`/`DOCKER_GID` は含まれず、`docker-entrypoint.sh` が起動時にバインドマウントされたワークスペースからコンテナユーザーの identity を解決します。ディレクトリ一式をコミットすれば全員がそのままビルドでき、各自での再生成も cocoon バイナリの共有も不要です。ただし、ホストのファイルを読む設定（以下の corp CA 配線、[`[home_files]`](#home_files)、[`[[mounts]]`](#mounts) など）は、各メンバーのホストにそのファイルが要ります。

cocoon の生成物 `.devcontainer/*` の **cert 配線** は、ワークスペースが `[certificates]` を有効化しているかどうかで内容が変わります。有効化したワークスペースは team 全員で同じ cert 配線付き成果物を共有し、無効化 (デフォルト) のワークスペースは cert 配線ゼロの成果物を共有します。

| メンバー | cocoon バイナリ | `~/.cocoon/certs/` 作成 | 必要な操作 |
|---|---|---|---|
| 生成担当 (有効化済み) | あり | `cocoon gen` が自動作成 (0700) | `cocoon gen && commit` |
| 生成担当 (無効化) | あり | 作成されない | cert 関連は何もしなくて良い |
| VS Code 利用者 (cert 不要) | 不要 | 有効化時のみ `initializeCommand` が自動作成 | なし。dev container を開くだけ |
| VS Code 利用者 (cert 必要) | 不要 | 有効化時のみ `initializeCommand` が自動作成 | `cp corp.crt ~/.cocoon/certs/` して Rebuild Container |
| `manage.sh` / `docker compose` 直接利用 / CI (有効化済み) | 不要 | **手動 `mkdir -p ~/.cocoon/certs`** | 初回のみ手動 mkdir、cert 必要なら配置して build |

> **Note**: VS Code Dev Containers を使わずにビルドする場合（`./.devcontainer/manage.sh build`、`docker compose build` の直接実行、CI など）は、初回のみホスト側で `mkdir -p ~/.cocoon/certs` を実行してください。VS Code 経由のメンバーは `initializeCommand` により自動作成されます。CI 環境ではセットアップステップに `mkdir -p ~/.cocoon/certs` を 1 行追加してください。

### 仕組み (有効化時)

- `.devcontainer/docker-compose.yml`: `additional_contexts: cocoon_user_certs: ${HOME:?…}/.cocoon/certs` により `~/.cocoon/certs/` をビルドコンテキストとして直接参照 (コピー無し)。`${HOME:?…}` 形式で HOME 未設定環境では fail-fast。
- `.devcontainer/Dockerfile`: `RUN --mount=type=bind,from=cocoon_user_certs … if find … ; then … update-ca-certificates ; fi` により build 時に `*.crt` / `*.cer` を取り込む。`update-ca-certificates` は `.crt` 拡張子しか取り込まないため、`.cer` は `.crt` にリネームしてコピーする。`amazonlinux` で使うのは `update-ca-trust` で、どちらの拡張子も取り込む。パッケージの本インストールより前に実行されるため、TLS インターセプト下（プライベート CA を要する環境）でも build が通る。同 RUN の後に `SSL_CERT_FILE` / `CURL_CA_BUNDLE` / `REQUESTS_CA_BUNDLE` / `NODE_EXTRA_CA_CERTS` をマージ済み trust store (`/etc/ssl/certs/ca-certificates.crt`。`amazonlinux` では `/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem`) に設定するため、これら環境変数を読む言語ランタイム (curl / Python requests / Node.js 等) も新しい CA を参照できる。
- `.devcontainer/devcontainer.json`: `initializeCommand: "mkdir -p ${HOME:?…}/.cocoon/certs"` により VS Code Dev Containers がコンテナ作成前にホスト側ディレクトリを自動作成する。

### 注意点

- `~/.cocoon/certs/` 配下のファイルは **すべて** ビルドコンテキストとして BuildKit に渡されます。`.crt` / `.cer` 以外 (特に秘密鍵 `.key` 等) を置かないでください。
- 証明書は **PEM 形式** (`-----BEGIN CERTIFICATE-----` のテキスト形式) である必要があります。`.crt` / `.cer` の拡張子は命名慣習にすぎずエンコーディングを示しません。**DER 形式** (バイナリ) の `.cer` はリネーム後も `update-ca-certificates` に取り込まれずスキップされます。先に変換してください: `openssl x509 -inform der -in corp.cer -out corp.crt`。`amazonlinux` は DER 形式も取り込みます。
- `corp.crt` と `corp.cer` が両方存在する場合、apt を使う image ではコピー先ファイル名が同一になり一方が他方を上書きします (無害 — `update-ca-certificates` は内容で重複排除するため)。
- 証明書を更新したらコンテナを rebuild してください。BuildKit が bind-mount 内容ハッシュを cache key に含めるため、自動的に層が再構築されます。

---

## `[home_files]`

ファイル単位 bind mount による永続化。各パスは `~/` 相対 (先頭・末尾の `/` 不可、`~` 不可、空の段・`.`・`..` 不可)。各セグメントの文字集合は `[A-Za-z0-9._+-]` に限定されます — 生成される `initializeCommand` のシェルスニペットに verbatim 埋め込まれるため、シェル特殊文字 (`$`、バッククォート、`;`、`&`、`|`、`<`、`>`、`*`、`?`、`!`、引用符、バックスラッシュ、空白) は repo 提供の設定ファイルからホストシェルへコマンド注入される経路を塞ぐ目的で reject されます。ホスト側の `~/.gitconfig` 等をコンテナ内で共有する用途。

```toml
[home_files]
files = [".gitconfig", ".claude.json"]
```

項は [`[[mounts]]`](#mounts) の `target` と同じ決まりに従います。ただしプラグインの volume の代わりにはなりません。volume のディレクトリにファイルは重ねられないので、ディレクトリは `[[mounts]]` で共有してください。

項は 1 つのファイルなので、その下には何もマウントできません。ほかの項・[`[[mounts]]`](#mounts) の `target`・[`[volumes]`](#volumes) の値が項の下にあると（`.foo` の下の `.foo/bar`）、`cocoon gen` と `cocoon lock` が止まります。作業ディレクトリが項の下にあるときも止まるので、その項を消すか `[workspace].dir` を変えてください。ディレクトリを共有するなら `[[mounts]]` を使ってください。項は `[[mounts]]` の `target` の場所の決まりにも従います。`~/.image-sync` の中と、コンテナの中のファイルの中（`.bashrc/x`・`.profile/x`）の項は、`cocoon gen` と `cocoon lock` が止めます。

項は `~/.cocoon` の中には置けません（`.cocoon/certs`、`.cocoon/plugins/foo`、`.cocoon/.shellrc`）。ホストの `~/.cocoon` には cocoon が自分のファイル（`~/.cocoon/plugins` の自作プラグイン、[`[certificates]`](#certificates) の `~/.cocoon/certs` の証明書）を置いていて、`cocoon gen` がその中にファイルを作ってしまうためです。`[certificates]` の有無によらず `cocoon gen` と `cocoon lock` が止まります。`~/.cocoon` かその中を大文字・小文字だけ変えて書いた項（`.Cocoon/certs`、`.COCOON`）も、ホストの種類によらず止まります。大文字と小文字を区別しないファイルシステム（macOS の既定）では同じ場所になるためです。パスが大文字・小文字だけ違う 2 つの項（`.foo` と `.FOO`、`.FOO/bar` と `.foo/BAR`）や、大文字・小文字を変えると一方がもう一方の下になる項（`.foo` と `.FOO/bar`）も、同じ理由でホストの種類によらず止まります。1 つのファイルになるか、一方がもう一方の中になるためです。これらのほかは大文字・小文字を区別して比べるので、`.Local/x` は構いません。個人用の rc の `~/.cocoon/.shellrc` など、コンテナの `~/.cocoon` にホストのファイルを置くなら、[`[[mounts]]`](#mounts)（`source = "~/.cocoon/.shellrc"`、`target = "/home/${USERNAME}/.cocoon/.shellrc"`）を使い、ホストのファイルは自分で作ってください。`cocoon gen` は `[[mounts]]` の `source` を作りません。`~/.local` の中の項（`.local/share/foo/history`）は構いません。

**ホスト側ファイルの準備**。生成される `docker-compose.yml` はソースパスを `${HOME:?HOME must be set on the host}/<rel>` の形で出力するため、bind パスは `docker compose up` を実行したホストの `$HOME` を基準に解決されます (gen を実行した環境と up を実行する環境が異なっていても整合します)。ホストにファイルが無いと、`docker compose up` は `bind source path does not exist: <パス>` で止まります。次のものが、前もって空のファイルを作ります (mode `0600`):

- `cocoon gen` 自体が `~/<rel>` を idempotent に touch する (既存ファイルは触らない)。そこにあるシンボリックリンクは、リンク先がディレクトリでも、あなたのユーザーがたどれなくても、そのまま使う。どこにも届かないリンク（壊れたシンボリックリンク・輪になったシンボリックリンク・ファイルを通るシンボリックリンク）は、`docker compose up` がそこで止まるので、`cocoon gen` が何も書く前に止まる。リンクか項を直す。そこにディレクトリがあると、何も書く前に止まる。項は 1 つのファイルなので、ディレクトリは [`[[mounts]]`](#mounts) で共有し、ディレクトリを `rmdir` で消すのは Docker が作った空のディレクトリのときだけにする (下を参照)。途中のディレクトリの所にディレクトリでない物があるとき（`.config/gh/hosts.yml` に対してファイルの `~/.config`）も止まるので、そこをディレクトリにする（シンボリックリンクならリンク先を直す）か、項を直す。
- 生成された `devcontainer.json` の `initializeCommand` で同等の touch を実行するので、VS Code「Reopen in Container」利用時は `cocoon gen` を別途実行する必要はありません。

これらを通らないとき（cocoon を入れずに、clone したリポジトリで `./.devcontainer/manage.sh up` を実行するなど）は、誤りに出たファイルを自分で作ってください: `touch ~/.gitconfig`。`.config/gh/hosts.yml` のような項は、先に `mkdir -p ~/.config/gh` を実行します。cocoon 0.20.2 以前では、そこに空の**ディレクトリ**を Docker が作っていました。ひとりでには直らないので、空であることを確かめて `rmdir` で消し（root の持ち物なら `sudo` を使う）、ファイルを作ってください。

**コンテナ内で `cocoon gen` を実行した場合**。`/.dockerenv` を検出した場合、`cocoon gen` は stderr に警告を出した上で処理を続行します。compose のソースは `${HOME:?…}` 形式なので後から `docker compose up` をホストで実行すれば bind 自体は正しく解決されますが、touch はコンテナ内の HOME に対して行われている点に注意してください。`docker compose up` を実行する前に必ずホスト側で `cocoon gen` を実行することを推奨します。

---

## `[locale]`

| フィールド | 型 | デフォルト | 備考 |
|---|---|---|---|
| `timezone` | string | なし | IANA タイムゾーンの名前を、そのとおりのつづりで書く (例: `"Asia/Tokyo"`・`"UTC"`)。無い名前、古い名前 (`"Japan"`・`"US/Pacific"`。誤りの文が今の名前を言う)、`TZ` のほかの形 (`"JST-9"`) は断る。`"${TZ}"` は、コンテナを作るときのホストの値になり、調べない。省くと `TZ` を設定せず、イメージの既定 (ふつう UTC) になる。 |
| `lang` | string | `"en_US.UTF-8"` | パターン `^[a-z]{2,3}_[A-Z]{2}\.UTF-8$`。 |

コンテナ全体の `TZ`・`LANG`・`LANGUAGE`・`LC_ALL` を決めます。[`[env]`](#env) など、全部のプロセスに見える表はこれらの名前を断ります。自分のシェルでだけ別の値にするときは [`[container.shell.env]`](#containershell) に書いてください。

---

## `[dockerfile]`

Dockerfile の所定フックポイントへ独自フラグメントを注入。注入された内容はそのまま使われるので、各 RUN コマンドは自分で検証してください。

| フィールド | 型 | 実行タイミング |
|---|---|---|
| `pre_user_setup` | string | `useradd` の前。ベースイメージのユーザーで走る。`/home/<user>` の下に作ったものはユーザーの持ち物になり、書かなかった `/etc/skel` のファイルが足される。ホームをシンボリックリンクにはできない。先に作ったホームのモードは、作ったときのまま (useradd が作るときはイメージの既定で、例えば ubuntu:24.04 では 750)。 |
| `post_plugins` | string | 各プラグインの `install.<category>.sh` の後。コンテナのユーザーで走る。ここではプラグインのディレクトリはイメージの `PATH` の後ろにあるので、イメージに同じ名前のコマンドがあるときは、プラグインのツールをフルパスで呼ぶ。ここの root の段が `~/.local` やプラグインの `[install].refresh_volumes` の中に作ったものはユーザーの持ち物になり、setuid・setgid のビットと file capability は落ちる。 |

各フラグメントの後で、cocoon は自分の手順が頼るものを置き直します。フラグメントで置いた `USER`・`SHELL`・`COCOON_*` の変数は、そのフラグメントの中だけに効きます。

- `pre_user_setup` の後：`USER root` と `SHELL ["/bin/sh", "-c"]`。そこで置いた `SHELL` は、後の手順と `post_plugins` に効きません。`post_plugins` でも使うなら、`post_plugins` の頭にも書いてください。
- `post_plugins` の後：`SHELL ["/bin/sh", "-c"]` と、コンテナの entrypoint が読む `COCOON_*` の変数。

`HOME` と `USERNAME` は置き直せません。フラグメントで `ENV`・`ARG` で置かないでください (パスは `/home/${USERNAME}/...` と書きます)。フラグメントがこれらを変えると、次の生成された手順が、フラグメントの名前を言う文でビルドを止めます。

フラグメントで `FROM` により新しい段を始めることは、支えていません。多くの場合、新しい段では `ARG USERNAME` が切れるので、同じ文でビルドが止まります。

```toml
[dockerfile]
pre_user_setup = """
RUN apt-get update && apt-get install -y my-extra-pkg
"""
```

`amazonlinux` では `dnf install -y my-extra-pkg` で入れます。

---

## `[services.<name>]`

同じ Compose ネットワーク上のサイドカー (postgres / redis 等)。各 `<name>` は `^[a-z][a-z0-9_-]*$`、`[container].service_name` と衝突不可。

| フィールド | 型 | 必須 | 備考 |
|---|---|---|---|
| `image` | string | yes | OCI イメージ。空文字列不可。 |
| `ports` | array | no | [`[ports].forward`](#ports) と同じ形と決まり：短い形の文字列か、long form の表。 |
| `env` | map | no | キーは `^[A-Za-z_][A-Za-z0-9_]*$`。 |
| `volumes` | map | no | キーは `[A-Za-z0-9._-]` からなる。値はコンテナのパスで、[`[volumes]`](#volumes) の値と同じパスの決まり（絶対パス、各段は `[A-Za-z0-9._+-]` と `${USERNAME}` プレースホルダだけ、空の段・`.`・`..` の段は不可）。ホームの外（`/var/lib/postgresql/data` など）でもよい。予約キー `local` は不可。 |
| `mounts` | array of tables | no | `[[mounts]]` と同形式・同じ決まり。 |
| `command` | string or array of strings | no | イメージの CMD を上書き。配列は Compose にリストで渡る。`[]` か `""` でイメージの CMD を消す。 |
| `depends_on` | array of strings | no | 他のサイドカー名のみ。自分自身やメインサービスは不可。 |
| `healthcheck` | table | no | Compose にそのまま転送。値は文字列・数・真偽値・配列・テーブル。TOML の日付・時刻は断る。 |
| `restart` | string | no | `no` / `always` / `on-failure` / `unless-stopped` のいずれか。 |
| `privileged` | bool | no | Compose `privileged:`。ホストデバイスやカーネル機能を注入するイメージ向け (例: `/dev/binder` を要する Android エミュレータ)。 |
| `devices` | `[]string` | no | `HOST:CONTAINER[:rwm]`、両パス絶対。`[container].devices` と同形式。 |
| `[services.<name>.capabilities]` | table | no | Linux capabilities の `add` / `drop`。`[container.capabilities]` と同形式。(サイドカーは自前のイメージで動くため、entrypoint 必須 cap の drop 禁止は適用されない。) |
| `security_opt` | table | no | `[container.security_opt]` と同形式 (`seccomp` / `apparmor` / `no_new_privileges`)。 |

```toml
[services.postgres]
image = "postgres:16-alpine"
env   = { POSTGRES_PASSWORD = "dev" }
ports = ["5432:5432"]

# ホストデバイスを伴う privileged サイドカー — 例: Android エミュレータ (redroid)。
[services.emulator]
image      = "redroid/redroid:13.0.0-latest"
privileged = true
devices    = ["/dev/binder:/dev/binder"]
ports      = ["5555:5555"]
```

---

## `[devcontainer.*]`

`[devcontainer.*]` 配下のすべてが、生成 `devcontainer.json` にそのままマージされます。`devcontainer.json` を書かない `[workspace] devcontainer = false` とは併用できず、`cocoon gen` と `cocoon lock` が止まります。表を消すか、`devcontainer = true` にしてください。

```toml
[devcontainer.customizations.vscode]
extensions = [
    "ms-azuretools.vscode-docker",
    "eamodio.gitlens",
]
```

---

## `[code_workspace]`

VS Code の `.code-workspace` ファイルを定義します。`cocoon gen workspace` が既定ではプロジェクトルート (`.devcontainer/` 配下ではない) に書き出します。出力先は `--output <dir>` で変更でき、ジェネレータは folder path を **実際に書き出されるディレクトリ** 起点で相対化するため、出力先が変わっても VS Code が正しく解決できます。`~` 展開にも対応するので、`"~/.claude"` のようなエントリで VS Code が `$HOME` 隣接ディレクトリへ上方向に辿れます。

このセクションは `cocoon gen` 本体には影響しません。`.code-workspace` は `cocoon gen workspace` を明示的に実行したときだけ書き出されます。

```toml
[code_workspace]
# 出力ファイル名 (拡張子 ".code-workspace" は除く) — 省略時はプロジェクトディレクトリの basename。
name = "my-stack"

# inline table の配列。name は省略可で、省略時は path の basename を採用。
folders = [
    { path = "." },
    { path = "~/.claude" },
    { path = "../sibling-repo" },
    { path = "~/.config/nvim", name = "Neovim" },
]

[code_workspace.settings]
"editor.tabSize" = 2
"files.autoSave" = "afterDelay"

[code_workspace.extensions]
recommendations = ["golang.go", "ms-azuretools.vscode-docker"]
```

### パス解決

folder path は **`.code-workspace` ファイルが実際に置かれるディレクトリ** を起点に相対化されます。デフォルトではプロジェクトルートが起点ですが、`--output` 指定時はそちらに切り替わります。

| 入力                | 解決結果 (出力先デフォルト, project = `/home/u/proj`, `$HOME=/home/u`) |
|---|---|
| `.`                  | `.`                                                       |
| `../sibling-repo`    | `../sibling-repo`                                         |
| `~/.claude`          | `../.claude`                                              |
| `~/.config/nvim`     | `../.config/nvim`                                         |
| `/etc/nginx`         | `../../../etc/nginx`                                      |

`../sibling-repo` のような相対エントリは「プロジェクトルートから見た」意味で解釈されます (`--output` の有無で値の意味が変わらない)。そのうえで結果のパスを出力先ディレクトリ起点に再相対化して VS Code に渡します。

- `name` は省略可。省略時は解決済みパスの basename (`.` の場合はプロジェクトディレクトリの basename) を使用。
- `~user` (他ユーザーの home 展開) は拒否。サポート対象は現ユーザーの `~` と `~/<rest>` のみ。
- `settings` はそのまま `.code-workspace` の `"settings"` オブジェクトに流し込まれます。空の場合はキーごと省略。
- `extensions.recommendations` は `"extensions": { "recommendations": [...] }` ブロックになります。空配列なら `"extensions"` 自体を省略。

CLI 側のフラグについては [`cocoon gen workspace`](commands.ja.md#cocoon-gen-workspace) を参照。
