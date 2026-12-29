# コマンドリファレンス

> [!WARNING]
> cocoon は v0.x（alpha）開発段階です。お使いになる場合は、1.0 までに CLI フラグ・サブコマンドが変更され得ること、各リリースに breaking change が含まれうることをご了承のうえご利用ください。詳細は [CHANGELOG](CHANGELOG.ja.md) と README の「プロジェクトステータス」を参照してください。

`cocoon` バイナリが提供する全コマンドのリファレンス。

## クイックリファレンス

| コマンド | 役割 |
|---|---|
| `cocoon init` | 設定ファイルを対話で生成 |
| `cocoon gen` | `.devcontainer/` 配下の成果物を生成 |
| `cocoon gen workspace` | プロジェクトルートに `<name>.code-workspace` を生成 |
| `cocoon lock` | プラグインのバージョンを解決し `cocoon.lock` を書き出して再現性を確保 |
| `cocoon plugin list` | 利用可能な全プラグインを表示 (埋め込み + 上書き) |
| `cocoon plugin show <id>` | 解決後の plugin マニフェストを表示 |
| `cocoon plugin pin <id> <ref>` | バージョンを pin する `[plugins].enable` 配列要素を生成 (stdout / `--write` で in-place) |
| `cocoon plugin scaffold <id>` | テンプレートから新規 `<id>/` ディレクトリを作成 |
| `cocoon self-update` | 最新 GitHub リリースで自分自身を置換 |
| `cocoon version` | バイナリのバージョンを表示 |
| `cocoon help [command]` | ヘルプを表示 (Cobra 標準) |
| `cocoon completion {bash,zsh,fish,powershell}` | シェル補完スクリプトを生成 (Cobra 標準) |

---

## `cocoon init`

カレントディレクトリに設定ファイルを生成。プロジェクトに設定ファイルが既にある（ここか `.cocoon/` の `cocoon.toml`）ときは断り、`--force` ならそのファイルをその場で書き直す。ここと `.cocoon/` の両方にあるときは止まる。`.cocoon` という名前のディレクトリで実行すると、プロジェクトルートはその親で、設定のほかに書くファイル（イメージの補正の skel のファイル、`.devcontainer/.env.local`）もプロジェクトルートの下に書く。

答えを決めるフラグを渡すと、その問いは出ない。`--yes` はすべての問いを飛ばす。bool のフラグで「しない」は `=false` で書く（`--devcontainer=false`）。空白で区切ると `false` は余った引数になり、`cocoon init` は止まる。`--yes` が無いとき、`--sudo password` はパスワードを尋ねる。尋ねる問いが残っていて、答えを読む端末が無いとき（CI や、`TERM=dumb` で入力が端末でないとき）、`cocoon init` は何も尋ねずに終了コード 2 で止まる。`--yes` と `--service-name`・`--username` を付ける。

### フラグ

| フラグ | 型 | 説明 |
|---|---|---|
| `--yes` | bool | プロンプトをスキップ。`--service-name` と `--username` が必須になる。 |
| `--service-name <name>` | string | Compose サービス名 (`--yes` 指定時必須)。 |
| `--username <name>` | string | コンテナ内ユーザー名 (`--yes` 指定時必須)。 |
| `--image <id>` | string | ベースイメージ (DockerHub の正式名称): `debian` \| `ubuntu` \| `amazonlinux` \| `node` \| `python` \| `golang` \| `rust`。省略時の既定は `debian`。`amazonlinux` については [Amazon Linux 2023](configuration.ja.md#amazon-linux-2023) を参照。 |
| `--image-version <ver>` | string | ベースイメージのタグ。正しい形式 (先頭は英数字または `_`、2 文字目以降は `.` / `-` も可、スラッシュ・コロン禁止) なら任意の Docker タグを受理。ただし `amazonlinux` は `2023` か、`2023.` の後が数字と点だけのタグに限る (レジストリ実在性は `docker pull` に委ねる)。`--image` が設定されている必要あり。省略時はイメージの先頭サジェストタグ (`debian` → `12`)。 |
| `--image-path-fix` | bool | 言語イメージの [PATH 自動設定](configuration.ja.md#言語イメージ向け-path-自動設定)を有効にする。`--image-path-fix=false` で無効にする。`--image` が `node`・`python`・`golang`・`rust` のどれかであること（これらでは既定で有効）。そうでなければ `cocoon init` は止まる。 |
| `--shell <id>` | string | コンテナログインシェル: `bash` \| `zsh`。 |
| `--mount-root <path>` | string | マウント範囲: `"."` (プロジェクトルート、既定)、`".."` (親)、または `/` でつないだもっと多くの `..` (`"../.."`)。 |
| `--dir <path>` | string | `/home/<user>/` 配下のコンテナ内 workdir の親 (既定 `"workspace"`)。[`[workspace].dir`](configuration.ja.md#workspace) と同じ値を取る (例: `"work/myproject"`)。 |
| `--devcontainer` | bool | `.devcontainer/devcontainer.json` を出力する（既定で有効）。`--devcontainer=false` で出力しない。 |
| `--certificates` | bool | `[certificates] enable = true` を書く（`~/.cocoon/certs/` の自動取り込み）。`--certificates=false` でセクションを省く（既定）。 |
| `--sudo <mode>` | string | コンテナ内 sudo の方針: `nopasswd`（既定・パスワード不要）/ `password`（`.devcontainer/.env.local` の `SUDO_PASSWORD` を要求し、コンテナの起動のたびに設定）/ `none`（`no_new_privileges = true`・sudo 無効化）。対話で `password` を選ぶとパスワードを尋ねて `.env.local`（0600）を生成。 |
| `--package-categories <ids>` | string | カンマ区切りのパッケージカテゴリ ID。パッケージは `[apt]` に、`--image amazonlinux` では [`[dnf]`](configuration.ja.md#dnf) に書かれる。 |
| `--plugins <ids>` | string | カンマ区切りで有効化するプラグイン ID。 |
| `--plugin-versions <id>=<ref>,...` | string | カンマ区切りの `<id>=<ref>` で `version_capable` プラグインを pin する。各 `<id>` は `--plugins` にも含まれ、かつ `version_capable = true` である必要があり、重複は不可。バージョンは生成される設定ファイルの `[plugins].enable` 配列にインラインで書き込まれる (例: `--plugin-versions go=1.23.4` → 要素 `"go=1.23.4"`)。`<id>=latest` は固定しない (要素 `"go"`)。checksum なし。 |
| `--plugin-methods <id>=<method>,...` | string | カンマ区切りの `<id>=<method>` でインストール方式を選び、`[plugins.methods]` に書く。各 `<id>` は `--plugins` にも含まれ、`<method>` はそのプラグインが `[install.methods]` に宣言し、その image で使えるものであること（`apt` は `amazonlinux` で、`dnf` はほかの image で使えない）。 |
| `--alias-bundles <ids>` | string | カンマ区切りエイリアスバンドル ID (例: `git,ls`)。 |
| `--ports <values>` | string | カンマ区切りの docker-compose short-form ポートマッピング (例: `3000:3000,5432:5432`)。`[ports].forward` で扱う全形式を受理: コンテナ単独 `3000`、範囲 `3000-3005:3000-3005`、IPv4/IPv6 バインド `127.0.0.1:8001:8001` / `[::1]:80:80`、プロトコル `6060:6060/udp`。空 / 未指定の場合はアクティブな `[ports]` ブロックを書かない（コメント雛形のみ残り、後から有効化できる）。 |
| `--force` | bool | 既存の設定ファイル（`cocoon.toml` か `.cocoon/cocoon.toml`）をその場で上書きし、イメージの補正が書く skel のファイル（`.cocoon/skel/npmrc`）も上書き。 |

### 対話フロー

`--yes` なしで実行すると、1 画面ずつ次の順で質問されます:

1. service name
2. username
3. ベースイメージ
4. イメージバージョン (選択した image で絞り込み)
5. login shell
6. alias bundles (multi-select)
7. mount range
8. devcontainer y/n
9. certificates y/n (`~/.cocoon/certs/` からの TLS 自動取り込みを opt-in。デフォルト no)
10. sudo の方針: `nopasswd`（既定・パスワード不要）/ `password` / `none`（`no_new_privileges = true`）。`password` を選ぶとパスワードも尋ねる
11. ポートフォワード (カンマ区切りの docker-compose short form。空 Enter で見送り — `[ports]` のコメント雛形は残り、後から有効化できる)
12. package categories (multi-select)
13. plugins (multi-select)

小さな端末では問いが収まらないことがあります。低い端末では問いの候補が出ず、狭い端末ではプラグインのような長い一覧でカーソルが画面の外に出て、ごく小さな端末では題の行が隠れます。端末の幅か高さを広げるか、その問いのフラグ（`--sudo`・`--alias-bundles`・`--package-categories`・`--plugins`）を渡して問いを飛ばしてください。

### 例

```bash
# 完全対話
cocoon init

# 非対話
cocoon init --yes \
    --service-name myapp --username dev \
    --image debian --image-version 12 \
    --shell bash --mount-root . --devcontainer \
    --package-categories text-editors,vcs,utilities,compression,build \
    --plugins go,uv,github-cli \
    --alias-bundles git,ls \
    --ports 3000:3000,5432:5432
```

---

## `cocoon gen`

設定ファイルを読み、レイヤード FS (project ∪ user ∪ embedded) でプラグインカタログを解決し、`.devcontainer/` を出力。プラグインの install スクリプトは `.devcontainer/plugins/<id>/` に書き、生成する Dockerfile がそれをマウントするため、ビルドはプロジェクトツリー以外を必要としない。生成は完全オフライン: [`cocoon.lock`](#cocoon-lock) があれば、ロック済みプラグインの解決バージョンと arch ごとの checksum が Dockerfile (`PIN` / `CHECKSUM_*`) に焼き込まれ、ビルドが再現可能になる。lock は設定ファイルと一致していなければならない — [`cocoon lock --check`](#cocoon-lock) と同じ検査。一致しないとき (前回の `cocoon lock` の後に pin・有効なプラグイン・`[plugins.options]` の値・プラグインの checksum の取り先を変えた)、`cocoon gen` は同じ文・終了コード 3 で止まり、何も書かない。lock が壊れているときも、終了コード 1 で止まる。`cocoon lock` を走らせ直してから `cocoon gen` する。lock ファイルが無ければ `cocoon gen` は今までどおり動く。

`[workspace]` に [`plugin_scripts = "inline"`](configuration.ja.md#workspace) と書くと、スクリプトは代わりに Dockerfile に入り、`plugins/` は無くなる。下の `plugins/` の注意は当てはまらないが、前にそこへ書いたスクリプトは `cocoon gen` が消す。このとき、`COCOON_PLUGIN_EOF` だけの行があるスクリプトでは `cocoon gen` が止まる。

`.devcontainer/` をコミットするなら、`.devcontainer/plugins/` もコミットする。これが無いと Dockerfile はビルドできない。プロジェクトルートの `.dockerignore` でも除いてはならず、除くとビルドが `"/.devcontainer/plugins": not found` で止まる。全部（`*`）か、すべての `plugins` ディレクトリ（`**/plugins`）を除いているなら、その後に次の行を足す。ファイルを変えられないなら `plugin_scripts = "inline"` にする:

```text
!.devcontainer/docker-entrypoint.sh
!.devcontainer/plugins
```

`cocoon gen` は、`.devcontainer/plugins/` のうち設定がもう使わないスクリプトを消す。消すのは自分が書いたファイル、つまり 1 行目か 2 行目がコメント `# Auto-generated by cocoon — do not edit directly.` のものだけ。`plugins/` か、有効なプラグインの `<id>/` がシンボリックリンクかファイルのときは、何も書かずに止まる。

### フラグ

| フラグ | 型 | 説明 |
|---|---|---|
| `--config <path>` | string | 設定ファイルのパス (デフォルト: cwd から探索)。あなたのユーザーが読める通常のファイルでなければならない。ほかの物（パイプやプロセス置換 `<(…)` も）は usage エラー（終了コード 2）。 |
| `--output <dir>` | string | 成果物の書き出し先プロジェクトルート (デフォルト: プロジェクトルート — 設定ファイルのディレクトリ。それが `.cocoon` なら 1 つ上)。build context でもあるので、[`[[container.skel]]`](configuration.ja.md#containerskel) の `source` はそこから読む。そこに置く。 |
| `--check` | bool | 何も書かず、`.devcontainer/` を `cocoon gen` の書く内容と比べ、違えば終了コード 3。[CI で `.devcontainer/` を確かめる](#ci-で-devcontainer-を確かめる) を参照。 |
| `--locked` | bool | 再現性 CI 用に、`cocoon.lock` が無いとき (lock できるプラグインが無い場合を除く) と、版を固定していない有効なプラグインに `cocoon.lock` の記録が無いとき ([source なしプラグイン](#source-なしプラグイン)) にも失敗する。付けない場合、gen は lock 無しでも動き、該当プラグインは警告のうえ build 時に最新を解決するフォールバックになる。 |

### 例

```bash
# プロジェクトルートから
cocoon gen

# 別の場所の設定ファイルを指定
cocoon gen --config ./infra/cocoon.toml --output ./infra
```

### CI で `.devcontainer/` を確かめる

`cocoon gen --check` は `cocoon gen` と同じ手順で生成し、書き出す代わりに `.devcontainer/` のファイルと比べる。`.devcontainer/` には何も書かず、`~/.cocoon/certs/` も `[home_files]` のファイルも作らず、見もしない。それらの所をふさぐ物（`[home_files]` のファイルの所のディレクトリ、`~/.cocoon/certs` の所のファイル）で `cocoon gen` は止まるが、`--check` は止まらない。一致すれば 1 行を出して終了コード 0。違えば、違うファイルを並べて終了コード 3 で終わる。`cocoon gen` を実行し、結果をコミットする。そのとき `cocoon gen` が、上のとおり `--check` の見ない物で止まることはある。

```text
cocoon: .devcontainer が `cocoon gen` の書く内容と違います。`cocoon gen` を実行し、結果をコミットしてください:
  .devcontainer/Dockerfile（中身が違う）
  .devcontainer/manage.sh（無い）
```

並ぶのは、`cocoon gen` を打てば変わるファイル:

- 中身が違う（「中身が違う」）、無い（「無い」）、`cocoon gen` がファイルを書く所に、シンボリックリンクなど通常のファイルでない物（ディレクトリを除く）がある（「通常のファイルでない」）。
- 所有者の実行の権限が違う（「実行の権限が違う」）。ほかの権限は比べない。git が記録するのは実行できるかどうかだけ。
- `.devcontainer/plugins/` のスクリプトで、`cocoon gen` が消すもの（「cocoon gen が消す」）。もう書いていない [`shared_image`](configuration.ja.md#チームで-1-つのイメージを共有する) のために `cocoon gen` が書いた `docker-compose.build.yml` も同じ。
- `[container.sudo] mode = "password"` のとき、`.devcontainer/.gitignore` が無いか、`.env.local` の行が無い。

`.devcontainer/.env.local` や自分で置いたファイルなど、`cocoon gen` が書かないファイルは比べない。設定ファイルと一致しない `cocoon.lock` では、`cocoon gen` と同じく止まる（終了コード 3）。`--locked` も同じ。読めないファイルがあるときや、`plugins/` がシンボリックリンクかファイルのときは終了コード 1 で止まる。`cocoon gen` がファイルを書く所にディレクトリがあるときも同じ。`cocoon gen` もこれを置き換えられないので、ディレクトリを消してから `cocoon gen` を実行する。

結果を決めるのは、設定ファイル・`cocoon.lock`・プラグイン・cocoon の版と、機械の次の事情:

- `.devcontainer/.env` の `COMPOSE_PROJECT_NAME` は、プロジェクトのディレクトリ名から決まる。`cocoon gen` を実行したディレクトリと同じ名前のディレクトリに checkout する（GitHub Actions はリポジトリ名を使う）。
- `~/.cocoon/plugins/<id>/` で上書きしたプラグインがあると、その機械では生成物が変わる。

CI では、生成物を作ったのと同じ版の cocoon を使う。別の版は違う内容を書くことがある。版を固定しておらず `cocoon.lock` にも記録の無いプラグインは、ビルドのときに版を決めるので、新しい版が出ても結果は変わらない。

```bash
cocoon gen --check --locked
```

### TLS 証明書

生成される `Dockerfile` / `docker-compose.yml` / `devcontainer.json` に cert 自動取り込み配線が乗るのは、ワークスペースが `[certificates] enable = true` (または `cocoon init --certificates`) で opt-in したときのみ。cert を扱わないワークスペースは cert-free 成果物 (`additional_contexts` なし、`RUN --mount=type=bind` なし、`initializeCommand` なし) を commit する。opt-in 時は `~/.cocoon/certs/*.crt` / `*.cer` が build 時にトラストストアへマージされる。詳細は [`configuration.ja.md` の `[certificates]`](configuration.ja.md#certificates) を参照。

### `cocoon gen workspace`

設定ファイルの `[code_workspace]` セクションから VS Code `.code-workspace` ファイルを生成します。出力先は既定でプロジェクトルート (`.devcontainer/` 配下ではない) なので、`code <name>.code-workspace` で開いてプロジェクトのエントリポイントとして扱えます。`--output <dir>` で出力先を切り替えた場合、folder path は **実際に書き出されるディレクトリ** 起点で相対化されるため、移動先からでも VS Code がパスを正しく解決します。`~` 展開にも対応するので、`"~/.claude"` のようなエントリが VS Code 側で上方向に辿れる相対パスへ解決されます。

`cocoon gen` 本体はこのファイルを生成しません。サブコマンドは opt-in です。

#### フラグ

| フラグ | 型 | 説明 |
|---|---|---|
| `--config <path>` | string | 設定ファイルのパス (デフォルト: cwd から探索)。[`cocoon gen`](#cocoon-gen) と同じ。 |
| `--output <dir>` | string | `.code-workspace` を書き出すプロジェクトルート (デフォルト: プロジェクトルート)。 |
| `--name <basename>` | string | 出力ファイル名 (拡張子 `.code-workspace` を除く)。デフォルト: `[code_workspace].name` またはプロジェクトディレクトリの basename。単一のパスセグメントとしてバリデーションされます。 |
| `--folder <path>[=<name>]` | 反復可 | `[code_workspace].folders` の後ろにフォルダを追加。`~` 展開対応。`=<name>` で自動導出された display name を上書き可能。 |

#### 例

```bash
# 設定ファイルの [code_workspace] をそのまま使う
cocoon gen workspace

# 設定ファイルを編集せず一時的にフォルダを足す
cocoon gen workspace --folder ~/.config/nvim --folder ../sibling-repo=Sibling

# 出力ファイル名を上書き
cocoon gen workspace --name my-stack
```

TOML スキーマとパス解決ルールは [`configuration.ja.md` の `[code_workspace]`](configuration.ja.md#code_workspace) を参照。

---

## `cocoon lock`

有効化された `version_capable` プラグインの `[plugins].enable` バージョン pin を、ネットワーク越しに具体的なバージョン (および arch ごとの SHA256 checksum) へ解決し、`cocoon.lock` を設定ファイルの隣に書き出す。以降 `cocoon gen` は `cocoon.lock` をオフラインで消費するため、生成される `.devcontainer/` は再現性を持つ — 同じプラグインバージョン・同じ checksum で、生成時にネットワークを使わない。

- 版を固定していないプラグインは最新リリースへ凍結される。固定した版 (`"<id>=x.y.z"`) はバージョンを保ったまま arch ごとの checksum を記録する。
- [`[lockfile].min_release_age_days`](configuration.ja.md#min_release_age_days) を設定すると、版を固定していないプラグインは、公開からその日数が経った中でいちばん新しいリリースへ凍結される。
- lock が記録する設定を変えたら、`cocoon lock` を走らせ直してから `cocoon gen` する: バージョン pin (手で、または [`cocoon plugin pin --write`](#cocoon-plugin-pin-id-ref) で)、`[plugins].enable` へのプラグインの追加・削除、`[plugins.options]` の値、プラグインの checksum の取り先 (その `plugin.toml` の `[version.source.checksum]` か `[version.source.arch]`。組み込みのプラグインがそれを変えた新しい cocoon に上げたときも)。それまで `cocoon gen` は lock が一致しないので止まる。プラグインを外すだけ・`[plugins.options]` だけの変更はネットワーク不要 (記録済みの版を再利用する)。新しい版や新しく足したプラグインはネットワーク越しに解決し、取り先が変わったものは lock 済みの版で checksum を取り直す。
- `~/.cocoon/plugins/<id>/` (user 層) の上書きはコミットされないが、そのプラグインを lock できるか、要る checksum、その取り先を決めるため、コミットした lock が上書きの無いマシンでは古くなることがある。ずれにそういうプラグインが関わるとき、`cocoon gen`・`cocoon lock --check`・`cocoon lock` がその上書きを名指す。lock を共有するには、上書きをコミットされる project 層 (`.cocoon/plugins/<id>/`) に移す。
- lock ファイル名は既定で `cocoon.lock`。設定ファイルの [`[lockfile].name`](configuration.ja.md#lockfile) で別の basename にできる（`cocoon lock` / `cocoon gen` 両方が従う）。
- `cocoon lock` は、`--download` を付けない限りプラグインのファイルを落とさない。上流がその版の SHA-256 を公開していないとき (GitHub には、2025 年 6 月より前に上げたファイルの値が無い) も版は lock し、検証なしのままだと警告する。ビルドはそれを検証なしでダウンロードする。`cocoon lock --download` は、そういうファイルを 1 回だけ落とし、SHA-256 を計算して記録する。その最初のダウンロードが正しいことは確かめられないが、以降のビルドはいつも同じファイルになる。
- GitHub でリリースされるプラグインの checksum は GitHub の API から取る。トークン無しでは 1 時間に 60 回まで。`GITHUB_TOKEN` を設定すると上限が上がる。無効なトークンや期限切れのトークンでは、トークン無しで通る場合でも `cocoon lock` は止まる。
- 最新の版を GitHub のリリースで調べ、記録する checksum が無いプラグイン (`mise`・`uv` など) の新しい pin は、その版があるかを GitHub の API に 1 回尋ねる。その版のリリースが無ければ `cocoon lock` は止まる。尋ねられないとき (つながらない、回数の上限、無効なトークン) は、そのまま lock し、確かめられなかった版を 1 つの警告で挙げる。
- 再実行はべき等。`--upgrade` を渡さず、エントリの checksum を取り直す必要 (新しく宣言したアーキテクチャ、変わった checksum の取り先。lock 済みの版で取る。または、まだ無い checksum があるときの `--download`) も無ければ、既に lock 済みのエントリは **ネットワークなし** で再利用される。計算した checksum は、版と取り先が同じ間は残る。`--upgrade` は版を固定していないプラグインを現在の最新リリース（`min_release_age_days` を設定したときは上のとおり）へ再解決する。固定した版は変化しない。`--upgrade <id>...` は、書いたプラグインだけを再解決し、ほかは `--upgrade` を付けない `cocoon lock` と同じに扱う。書いたプラグインのうち、版を固定した物と `cocoon.lock` に記録しない物は、警告してそのままにする。`[plugins].enable` に無い id は使い方の誤り (終了コード 2) で、何も書かない。

### `cocoon.lock`

生成・コミットされる TOML ファイル。machine-owned なので **手で編集しない** — 代わりに `cocoon lock` を再実行する。トップレベルに `lock_version` (lock フォーマットのバージョン) と `inputs_hash` (有効プラグインとその制約のダイジェスト。`cocoon gen` と `cocoon lock --check` が設定ファイルとのドリフト検出に使う) を持ち、続いて解決済みプラグインごとに 1 つの `[[plugins]]` エントリを持つ:

| フィールド | 意味 |
|---|---|
| `id` | プラグイン id。 |
| `requested` | エントリをどう lock したか。版の無い要素は `"latest"`、版を固定した要素は `"=x.y.z"` と記録される。 |
| `version` | 解決された具体的なバージョン。 |
| `checksum_amd64` / `checksum_arm64` | ダウンロードしたアーティファクトの arch ごとの SHA256。記録する checksum が無いプラグイン (例: `verify = "pgp"` や `| bash` インストーラ) では省略。`checksum_unavailable` にあるか、`[plugins.options]` に手書きの checksum があるアーキテクチャの分と、プラグインが `[metadata].arches` に挙げていないアーキテクチャの分も省略。 |
| `checksum_computed` | 上流の公開値ではなく、`cocoon lock --download` が落としたファイルから計算した checksum のアーキテクチャ。 |
| `checksum_unavailable` | 上流が checksum を公開していないアーキテクチャ。`cocoon lock --download` で記録するまで、ビルドは検証なしでダウンロードする。 |
| `checksum_source_hash` | checksum を取った取り先 (プラグインの `[version.source.checksum]` と `[version.source.arch]`。`github-asset` ではリポジトリとタグの接頭辞も) のダイジェスト。今のプラグインが別の取り先を宣言していれば、エントリは古い。checksum を取らないプラグインでは省略。 |
| `extra` | プラグインが持つ場合の subcomponent セレクタの凍結値 (例: android-sdk の `api_level`)。 |

### フラグ

| フラグ | 型 | 説明 |
|---|---|---|
| `--config <path>` | string | 設定ファイルのパス (デフォルト: cwd から探索)。[`cocoon gen`](#cocoon-gen) と同じ。 |
| `--check` | bool | `cocoon.lock` が設定ファイルと一致するかを **解決せずに** 検証 (ネットワークなし)。ドリフト時は終了コード 3 — lock 欠落、`inputs_hash` の変化、有効プラグインの `requested` や `[plugins.options]` の記録が一致しない、設定ファイルがもう lock しないプラグインのエントリがある、プラグインが `[metadata].arches` に挙げたアーキテクチャの checksum がエントリに無い (`cocoon lock` が checksum を取れるプラグインのとき。エントリの `checksum_unavailable` にあるものは除く)、エントリの checksum を取った取り先が今のプラグインの宣言と違う (`checksum_source_hash`)、のいずれか。`--check` を付けない `cocoon lock` は、そういう checksum を lock 済みの版で取り直す。CI 向け。`--download` とは一緒に使えない。 |
| `--download` | bool | 上流が SHA-256 を公開していないファイルを落とし、計算して記録する。まだ無い checksum だけを、lock 済みの版で計算する。先に最新リリースへ上げるなら `--upgrade` と一緒に使う。`--upgrade` に id を書いても、全部のプラグインに効く。 |
| `--upgrade [<id>...]` | bool | 版を固定していないプラグイン（id を書けばそのプラグインだけ）を現在の最新リリース（[`min_release_age_days`](configuration.ja.md#min_release_age_days) を設定したときは、日数を満たす中で最新のもの）へ再解決する。固定した版は触らない。id は `--check` と一緒に使えない。 |

### source なしプラグイン

一部のプラグインには、cocoon が再現可能なバージョンへ解決できる「latest」が無い。**`aws-cli`** (バージョン無しのダウンロード alias) と **`zig`** (`master`（rolling dev ビルド）のみ) は、machine-readable な「latest」を上流が公開していない。要素に版が無いとき、`cocoon lock` はこれらを lock できないため **スキップ** し (lock エントリを書かない)、`cocoon gen` に委ねる。`cocoon gen` はビルド時に最新を導入するが、これは **再現性がない**: `cocoon gen` は警告し、`cocoon gen --locked` は失敗する。再現可能にするには `[plugins].enable` 配列でインラインに厳密バージョンを pin する (例: `"aws-cli=2.34.48"`)。その後 `cocoon lock` が pin を記録する。

`zig` で `master` の開発ビルドを使うには、`"zig"` と書く。`"zig=master"` では `cocoon lock` が止まる。このビルドと checksum は毎日変わるため。Zig 0.5.0 以前も、arm64 のビルドが無いので止まる。0.6.0 以降にするか、`[plugins.options]` に `checksum_amd64` と `checksum_arm64` を書く。

### 上流につながらないときの lock

`cocoon.lock` にもうあるプラグインは、上流に聞き直さない。上流につながらなくても、`--upgrade` などを付けない `cocoon lock`、`cocoon gen`、lock を使ったビルドは動く。つながらないマシンで初めて lock するには、つながるマシンで `cocoon lock` を実行し、`cocoon.lock` を共有する。または、`[plugins].enable` に版を、`[plugins.options]` にその checksum を書く。そのプラグインについて `cocoon lock` は何も聞かなくなる。記録する checksum が無いプラグインでは、版だけでよい。そのうち最新の版を GitHub のリリースで調べるものでは、`cocoon lock` は版があるかを確かめようとし、尋ねられなければ警告して lock する。この書き方で済むプラグインなら、止まったときの誤りの文が、書くものを示す:

```toml
[plugins]
enable = ["android-studio=<version>-<codename>"]

[plugins.options]
android-studio = { checksum_amd64 = "<64-hex>" }
```

両方のアーキテクチャに入るプラグインでは `checksum_arm64` も要る。checksum を書けないプラグインは [`[plugins.options]`](configuration.ja.md#pluginsoptions) を参照。

### 例

```console
$ cocoon lock
ロックしました go 1.23.4
ロックしました uv 0.5.11
/home/alice/proj/cocoon.lock を書き出しました (2 個のプラグイン)
```

生成される `cocoon.lock` (抜粋):

```toml
# cocoon.lock — generated by `cocoon lock`; do not edit by hand.
# Records resolved plugin versions + per-arch checksums for reproducible builds.

lock_version = 2
inputs_hash = '…'

[[plugins]]
id = 'go'
requested = 'latest'
version = '1.23.4'
checksum_amd64 = '…'
checksum_arm64 = '…'
checksum_source_hash = '…'

[[plugins]]
id = 'uv'
requested = 'latest'
version = '0.5.11'
```

```bash
# 版を固定していないプラグインを最新リリースへ更新
cocoon lock --upgrade

# この 2 つだけを更新
cocoon lock --upgrade go uv

# CI ゲート: コミット済み lock が設定ファイルと一致しなければ失敗
cocoon lock --check
```

---

## `cocoon plugin`

cocoon プラグインの参照と作成支援。プラグインは 3 層に分かれ、優先度 **project > user > embedded** で解決される。

| 層 | パス | 出所 |
|---|---|---|
| project | `<workspace>/.cocoon/plugins/<id>/` | overlay（同所で scaffold するか、他 overlay からコピー） |
| user | `~/.cocoon/plugins/<id>/` | overlay（scaffold または他 overlay からコピー） |
| embedded | `internal/plugin/catalog/<id>/` (cocoon ソースリポジトリ内、`go:embed` でバイナリに同梱) | cocoon 同梱カタログ。**単体バイナリでインストールしたユーザーのディスクには存在しない** |

埋め込みプラグインを使うだけなら設定ファイルの `[plugins].enable` に id を並べるだけでよい。embedded を改変したい場合のサポート手順は `cocoon plugin scaffold <new-id>` で新規 id を作りロジックを移植すること。cocoon リポジトリのクローン（または GitHub Release のソース tarball を展開したもの）があるなら `cp -r internal/plugin/catalog/<id> ~/.cocoon/plugins/<id>/` が近道だが、単体バイナリでインストールした場合は embedded ソースがディスクに存在しないため利用できない。

overlay は `gen` 時にのみ参照される。`~/.cocoon/plugins/<id>/` にファイルを置いただけでは有効化されず、`[plugins].enable` への追加が必須。

> プラグインを書く・改修するなら [`docs/plugins.ja.md`](plugins.ja.md) を参照 — `plugin.toml` の全フィールド、`install.<method>.sh` / `install_user.sh` の使い分け、バージョン pin の契約がまとまっている。

### `cocoon plugin list`

**目的:** 層解決後にアクセスできるプラグイン ID 一覧を、各 ID の解決元層付きで表示。

**例 (抜粋):**

```console
$ cocoon plugin list
ID           SOURCE    DESCRIPTION                                             URL
claude-code  embedded  Claude Code — AI-powered coding assistant by Anthropic  https://github.com/anthropics/claude-code
go           embedded  Go programming language                                 https://github.com/golang/go
my-internal  user      internal CLI                                            https://git.example.com/team/internal-cli
```

**フラグ:**

| フラグ | 説明 |
|---|---|
| `--source <embedded\|user\|project>` | 単一層に絞って表示 (複数値不可)。 |

**落とし穴:** 同 id が複数層にある場合、最高優先度の層のみ表示される。下位層を見たい場合は overlay ディレクトリを直接削除する（例: `rm -rf ~/.cocoon/plugins/<id>`）。

### `cocoon plugin show <id>`

**目的:** 解決後の `plugin.toml` をパースして安定化された差分しやすい形で再描画し、所属層と併せて表示。

**例:**

```console
$ cocoon plugin show go
id:           go
source:       embedded
name:         Go
description:  Go programming language
url:          https://github.com/golang/go
requires_root: true
version_capable: true
verify:       checksum
apt_packages: build-essential
dnf_packages: gcc, gcc-c++, make
path:         /usr/local/go/bin, /home/${USERNAME}/go/bin
volumes:      /home/${USERNAME}/go
env:
  GOPATH=/home/${USERNAME}/go
```

**落とし穴:** id が見つからなければ `プラグイン "<id>" がどのレイヤーにも見つかりませんでした。` エラー。[`[plugins.options]`](configuration.ja.md#pluginsoptions) に書ける設定があるプラグインでは、`options:` に設定の名前と既定値も並ぶ。`apt_packages` / `dnf_packages` / `env` / `options` は安定化のためアルファベット順ソート — `plugin.toml` 上の記述順とは一致しない。

### `cocoon plugin pin <id> <ref>`

**目的:** `version_capable` プラグインのバージョンを設定ファイルの `[plugins].enable` 配列で pin する。pin は配列要素 — `"<id>=<ref>"` — として出力され、プラグインの install スクリプトが `$PIN` から読む。素の `<ref>` (例: `1.23.4`) はバージョンをそのまま書く (`"go=1.23.4"`)、`latest` を渡すと固定を外して `"go"` が書かれ、`*`・先頭の `=`・範囲 (`>=`, `^` …) は usage error で拒否される。

**例 (デフォルト — stdout, 手動貼り付け):**

```console
$ cocoon plugin pin go 1.23.4
# 設定ファイルの [plugins].enable 配列に次のエントリを追加（または更新）してください:

"go=1.23.4"
```

**例 (`--write` — in-place 編集):**

```console
$ cocoon plugin pin go 1.23.4 --write
/home/alice/proj/cocoon.toml を更新しました: [plugins].enable "go=1.23.4"
```

プロジェクトに `cocoon.lock` があれば、続けて `cocoon lock` を走らせる。lock が新しい pin を記録するまで `cocoon gen` は止まる。

`--write` は `[plugins].enable` 配列内の `<id>` 要素を upsert する — id が既に有効なら既存の `"<id>"` / `"<id>=..."` 要素を置換し、無ければ新しい要素を追加する — ほかは変えない。配列のほかの要素・コメント・並び、ファイルの残りは元のまま残る。`--method` を付けると、`[plugins.methods]` の `<id>` キーも同じように置換・追加する。書き出す前に結果を TOML として読み直して確かめる。

**フラグ:**

| フラグ | 説明 |
|---|---|
| `--method <name>` | ref を検証する install メソッド (プラグインが複数宣言する場合)。 |
| `--write` | 設定ファイル (cwd から自動検出) の `[plugins].enable` 配列に pin 要素を upsert する。 |

**落とし穴:**

- pin は `[version].version_capable = true` のプラグインでのみ意味を持つ。それ以外のプラグインでは、その要素で `cocoon gen` と `cocoon lock` が止まる。
- checksum はここでは pin しない。checksum は `cocoon lock` が `cocoon.lock` に記録する。それまでは install スクリプトの fallback が上流のリリース公開 checksum とダウンロードを照合する。
- `--write` は cwd から設定ファイルを発見できる必要がある。`--write` 無しなら設定ファイルは要らない。id を確かめるためにプラグインの層を読み、設定ファイルが見つかればプロジェクトの層（`.cocoon/plugins`）も読む。設定ファイルはほかのコマンドと同じく探すので、途中の設定の置き場が誤っていると（[探索順序](configuration.ja.md#探索順序)）、プロジェクトの外でも止まる。
- `--write` は設定ファイルを `cocoon gen` と同じく読む。gen が読めないとき (TOML として読めない、未知のテーブルやキー、型の誤った値) は、gen と同じ誤りで止まり、ファイルは変えない。gen の後の検査だけが断る値 (空の `username`、`enable` の版の範囲指定) では `--write` は止まらない。
- `--write` が書き換えるのは、`[plugins]` と `[plugins.methods]` をそれぞれ見出しの表で書いたとき (`[plugins]` の下に `enable = [ … ]`、`[plugins.methods]` の下に 1 行 1 つの `<id> = "<method>"`) だけ。ほかの書き方 (インラインの表、`plugins.enable = …` のようなドット付きのキー) のときと、`enable` に同じ id が 2 回あるときは、どのキーを何行目でどの形に書き直せばよいかを言って終了コード 1 で止まり、ファイルは変えない。
- 設定ファイルがシンボリックリンクなら、`--write` はリンク先のファイルを書き換え、リンクは残す。リンク先のディレクトリに書けなければ止まり、何も変えない。

### `cocoon plugin scaffold <id>`

**目的:** catalog の method 名のカテゴリ（`installer`・`binary`・`apt`・`dnf`・`archive`。[method 名のカテゴリ規約](plugins.ja.md#method-名のカテゴリ規約) を参照）と同じ名前のテンプレートから `plugin.toml` + `install.<category>.sh` 雛形を含む新規 `<id>/` ディレクトリを生成する。新規 project / user スコーププラグインの初期化用。

**例:**

```console
$ cd ~/projects/myapp
$ cocoon plugin scaffold gh-cli \
    --template installer --version-capable \
    --name "GitHub CLI" --description "GitHub CLI" \
    --url "https://cli.github.com" \
    --non-interactive
OK: /home/alice/projects/myapp/.cocoon/plugins/gh-cli を生成 (2 ファイル)
```

**テンプレート:**

| テンプレート | 用途 | 雛形 |
|---|---|---|
| `installer` | 上流が `curl ... \| bash` 形式 (uv, proto, mise) | `$PIN` バージョン制御。チェックサム検証なし |
| `binary` | 上流が単一バイナリを PATH 配置 (helm, kubectl, terraform) | `$PIN` + `$CHECKSUM_AMD64` / `$CHECKSUM_ARM64` + `uname -m` 分岐 |
| `apt` | apt リポジトリ or `.deb` パッケージ (docker-cli, github-cli, google-chrome) | apt keyring + sources.list 雛形、`$PIN` 配線なし |
| `dnf` | rpm リポジトリ or `.rpm` パッケージ。dnf を使う image 用 (同じプラグイン) | 署名の確認を付けた `/etc/yum.repos.d` 雛形、`$PIN` 配線なし |
| `archive` | 上流がマルチファイル tar/zip をディレクトリツリーに展開 (go, node, zig) | `$PIN` + `$CHECKSUM_AMD64` / `$CHECKSUM_ARM64` + `tar --strip-components=1` |

**フラグ:**

| フラグ | 説明 |
|---|---|
| `--plugins-dir <path>` | 出力ディレクトリ。デフォルト: `<workspace>/.cocoon/plugins` (設定ファイルから自動検出)。 |
| `--name <name>` | 表示名 (例: `"GitHub CLI"`)。 |
| `--description <text>` | 短い説明。上流 URL を埋め込まず、`--url` で渡すこと。 |
| `--url <url>` | 上流プロジェクト URL (`https://...`、空白不可)。`--non-interactive` 時は必須。 |
| `--requires-root` | install スクリプトを root 実行に。 |
| `--version-capable` | `$PIN` / `$CHECKSUM_*` の雛形を生成。 |
| `--template <kind>` | `installer` \| `binary` \| `apt` \| `dnf` \| `archive`。 |
| `--with-install-user` | `install_user.sh` も生成 (`install.<category>.sh` の後に非特権ユーザーで走る)。 |
| `--non-interactive` | プロンプトをスキップ (上記すべて要指定)。尋ねる問いが残っていて、答えを読む端末が無いときは、これを付けないと scaffold は止まる（終了コード 2）。 |
| `--force` | `<plugins-dir>/<id>/` が既にあるとき、scaffold が書くファイルを同じ名前のファイルに上書きする。ディレクトリのほかのファイル（別のテンプレートの install スクリプトを含む）は残る。`<plugins-dir>/<id>` がファイルなら `--force` でも止まるので、先に消す。 |

**落とし穴:**

- `--plugins-dir` を指定せず、cocoon プロジェクト外 (設定ファイル未発見) で実行すると、`./plugins/<id>/` に黙って書く代わりに actionable error で停止する。
- `--template binary` は `--version-capable` を要求する。`binary` 単体だと拒否される。
- scaffold が作る method は 1 つ。image によって apt と dnf を使い分けるプラグインでは、2 つ目の `[install.methods.<name>]` とそのスクリプトを手で足す。[dnf を使う image](plugins.ja.md#dnf-を使う-image) を参照。
- scaffold 後、生成された `plugin.toml` は runtime と同じ strict validator で再ロードされる。失敗 (不正な name、`url` 欠落・形式不正、等) すればディレクトリはロールバックされる。
- `add` 由来の overlay と同様、scaffold 直後でも `[plugins].enable` に `<id>` を追加しないと `gen` で反映されない。

---

## `cocoon self-update`

実行中バイナリを最新 GitHub リリースで置換。新バイナリは `SHA256SUMS` と一緒にダウンロード・検証され、atomic rename で差し替え (cross-device 時は fallback あり)。

| フラグ | 説明 |
|---|---|
| `--check-only` | ダウンロードせず更新の有無のみ確認。終了コード 3 は更新あり。 |
| `--force` | 既に最新でも再インストール。 |

---

## `cocoon version`

cocoon バイナリのバージョン (ビルド時 `-X main.Version` 注入) を表示。`cocoon --version`・`cocoon -v` も同じものを表示。

---

## `cocoon help [command]`

Cobra 標準。指定コマンドのヘルプを表示。`cocoon help <command>` は `cocoon <command> --help` と等価。コマンドを名指さない話題 (`cocoon help nope`・`cocoon help gen nope`) は使い方の誤り (終了コード 2)。`--help`・`--version` と一緒に、コマンドを名指さない語やコマンドが取るより多い語を書いたとき (`cocoon nope --help`・`cocoon gen nope --help`・`cocoon --version nope`) も使い方の誤りで、フラグを付けないときと同じ誤りを出す。引数が足りないだけなら `--help` はヘルプを表示する (`cocoon plugin pin go --help`)。

---

## `cocoon completion {bash,zsh,fish,powershell}`

Cobra 標準。シェル補完スクリプトを生成。知らないシェル (`cocoon completion nope`) は使い方の誤り (終了コード 2):

```bash
# bash (システム全体)
cocoon completion bash | sudo tee /etc/bash_completion.d/cocoon

# zsh (ユーザーローカル)
cocoon completion zsh > "${fpath[1]}/_cocoon"

# fish
cocoon completion fish > ~/.config/fish/completions/cocoon.fish

# PowerShell
cocoon completion powershell | Out-String | Invoke-Expression
```

---

## 環境変数

| 変数 | 役割 |
|---|---|
| `COCOON_LANG` | cocoon プロンプト・インライン TOML コメントの最優先ロケール。 |
| `LC_ALL` / `LC_MESSAGES` / `LANG` | フォールバックロケールチェーン。`ja` で始まる値で日本語選択。 |
| `COCOON_INSTALL_DIR` | `install.sh` のインストール先 (デフォルト: `$HOME/.local/bin`)。 |
| `COCOON_INSTALL_TIMEOUT` | `install.sh` が、何も届かない状態を 1 回のリクエストごとに何秒まで待つか (デフォルト: `120`。`1` から `99999` の整数)。 |

---

## 終了コード

| コード | 意味 |
|---|---|
| `0` | 成功 |
| `1` | 失敗 (`ErrFailure` ラップ)。設定ファイルの誤り (cocoon が断る値、TOML として読めない書き方)、cocoon が読めない・書けないファイルなど。cocoon が読めない lock ファイルも: 壊れている (`cocoon lock` で書き直す)、新しい cocoon が書いた (cocoon を上げる) |
| `2` | usage エラー (`ErrUsage` ラップ)。フラグの誤り、設定ファイルが見つからない、`--config` の値があなたのユーザーが読める通常のファイルでない（パイプも不可）、`cocoon init` か `cocoon plugin scaffold` が問いを出すのに答えを読む端末が無いときなど |
| `3` | 古い (`ErrOutOfDate` ラップ)。設定ファイルと lock ファイルを読めたうえで、確かめた結果が合わない: `cocoon gen --check` が違うファイルを見つけた (`cocoon gen` を実行)、lock ファイルが設定ファイルと一致しない、または `--locked`・`cocoon lock --check` で lock ファイルが無い (`cocoon lock` を実行)、`cocoon self-update --check-only` が新しいリリースを見つけた。言われたコマンドを実行すれば必ず通る、とは限らない: `cocoon gen` は `--check` の見ない物で止まることがある ([CI で `.devcontainer/` を確かめる](#ci-で-devcontainer-を確かめる) を参照) |
| `130` | `cocoon init` か `cocoon plugin scaffold` のプロンプトを中断した (Ctrl-C) |
