# アーキテクチャ

> [!WARNING]
> cocoon は v0.x（alpha）開発段階です。お使いになる場合は、1.0 までに CLI フラグ・設定ファイルスキーマ・プラグイン契約が変更され得ること、各リリースに breaking change が含まれうることをご了承のうえご利用ください。詳細は [CHANGELOG](CHANGELOG.ja.md) と README の「プロジェクトステータス」を参照してください。

## 設計思想

cocoon はプロジェクト直下の設定ファイルを読み、レイヤード FS でプラグイン資産を解決し、`.devcontainer/` 一式を書き出すジェネレータです。コンテナのライフサイクル (build / up / down / exec) は `docker compose` か VS Code Dev Containers が担当します。

設計を貫くルール:

1. **純粋なジェネレータ。** 出力は素の Compose + Dockerfile なので、それらを解釈できるツールならそのまま動く。
2. **IDE 中立。** 同じ `.devcontainer/` が VS Code Dev Containers でも CLI 専用ワークフローでも動く。
3. **単一の静的バイナリ。** プラグインは `go:embed` でバイナリに同梱。`curl | sh` でどこにでも入る。

## 全体フロー

```mermaid
flowchart LR
    user([User]) -->|cocoon init| toml[cocoon.toml]
    toml -->|cocoon gen| dc[.devcontainer/]
    dc --> dockerfile[Dockerfile]
    dc --> compose[docker-compose.yml]
    dc --> dcjson[devcontainer.json]
    dc --> envfile[.env]
    dc --> entry[docker-entrypoint.sh]
    dockerfile --> docker([docker compose up])
    compose --> docker
    dcjson --> vscode([VS Code Reopen-in-Container])
```

`cocoon init` がユーザーを対話フォームで誘導して設定ファイルを書き出し、`cocoon gen` がそれを Docker / VS Code どちらでも使える `.devcontainer/` ディレクトリに変換します。

再現性のため、両者の間に任意の `cocoon lock` ステップが入ります。有効化された `version_capable` プラグインのバージョン制約（`[plugins].enable` 配列にインライン指定）を、**ネットワーク越しに** 具体的なバージョンと arch ごとの checksum へ解決し、`cocoon.lock` を設定ファイルの隣に書き出します。`cocoon gen` はその lock を **オフラインで** 消費するため、同じ設定ファイル + `cocoon.lock` は常に同じ `.devcontainer/` を生成します。パイプラインの中でネットワークに触れるのはこの lock だけで、生成自体は hermetic に保たれます。ファイル形式とフラグは [`commands.ja.md` の `cocoon lock`](commands.ja.md) を参照してください。

## 構成要素

| コンポーネント | パス | 役割 |
|---|---|---|
| Discovery | `internal/config/discovery.go` | cwd → `.cocoon/` → 親ディレクトリ方向に `cocoon.toml` を探索 (`.git` か `$HOME` で停止)。 |
| Plugin LayeredFS | `internal/plugin/layered.go` | プロジェクト / ユーザー / 埋め込みプラグインツリーを `project > user > embedded` の優先度でオーバーレイ。 |
| Generators | `internal/generate/{dockerfile,compose,devcontainerjson,envfile,shellrc}` | `.devcontainer/` 配下の各成果物を生成。プラグインの install スクリプトは LayeredFS から直接読み出して `.devcontainer/plugins/` に書き、生成する Dockerfile がそれをマウントする。 |
| Workspace generator | `internal/generate/codeworkspace` | opt-in な `cocoon gen workspace` サブコマンド。設定ファイルの `[code_workspace]` を読み、folder path を `~` 展開後、`.code-workspace` を書き出すディレクトリ (既定はプロジェクトルート、`--output` 指定時はその先) 起点で相対化し、`<name>.code-workspace` をプロジェクトルート (`.devcontainer/` 配下ではない) に書き出す。 |
| i18n catalog | `internal/i18n/` | CLI プロンプトと設定ファイル内コメントを英語 / 日本語で切替。 |

## プラグインシステム

cocoon はビルド時にバイナリ内へプラグインカタログを同梱します。各プラグインは `internal/plugin/catalog/<id>/{plugin.toml, install.<category>.sh}` に置かれ、3 層オーバーレイで読み込まれます。`~/.cocoon/plugins/` や `<project>/.cocoon/plugins/` にファイルを置けば上書きや追加ができます。

```mermaid
flowchart TB
    enable[plugins.enable list] --> layered{LayeredFS lookup}
    layered -->|1st priority| project["&lt;project&gt;/.cocoon/plugins/"]
    layered -->|2nd priority| usr["~/.cocoon/plugins/"]
    layered -->|3rd priority| embedded["go:embed catalog"]
    project --> scripts[".devcontainer/plugins/&lt;id&gt;/"]
    usr --> scripts
    embedded --> scripts
    scripts --> dockerfile["Dockerfile RUN --mount=type=bind ..."]
```

ジェネレータは有効化された各プラグインの `install.<category>.sh` (および存在すれば `install_user.sh`) を LayeredFS から直接読み込み、生成物だと示すコメントを 1 行（`cocoon_rc_add` を呼ぶスクリプトでは、その後にこの関数の定義も）足すほかはそのまま `.devcontainer/plugins/<id>/` に書きます。Dockerfile はこのディレクトリを専用の段 (`plugin-scripts`) にコピーし、install の `RUN` ごとに、スクリプトを 1 つと、止まったダウンロードを `curl` に諦めさせる `.curlrc` を bind mount します。そのため、Dockerfile の差分はイメージの構造を、`plugins/` の差分はスクリプトを示し、スクリプトはイメージに残りません。スクリプトを変えると、その `RUN` とそれより後の層が作り直されます。段の `COPY --chmod` により、ホストでの権限によらずコンテナのユーザーがスクリプトを読めます。`cocoon gen` は Dockerfile を書いた後、設定がもう使わない、印のあるスクリプトを消します。`[workspace] plugin_scripts = "inline"` では、段がスクリプトを 1 つずつ `COPY` の heredoc で持ち、`plugins/` は書きません。install の `RUN` は同じです。スクリプト固有の env (PIN / CHECKSUM_* / RC_FILE 等) は同じ `RUN` 行に並べることで、後段のレイヤに `ENV` として漏らさず当該ステップに閉じ込めます。ホスト側のキャッシュディレクトリは作りません — ビルドはプロジェクトツリー以外を必要としないため、ホストでも dev コンテナ内でも同じように `cocoon gen` が動作します。

## ジェネレータパイプライン

```mermaid
sequenceDiagram
    participant cli as cocoon gen
    participant cfg as config.Discover
    participant fs as plugin.LayeredFS
    participant gen as Generators
    cli->>cfg: find 設定ファイル
    cfg-->>cli: WorkspaceContext
    cli->>fs: build LayeredFS (project ∪ user ∪ embedded)
    fs-->>cli: fs.FS
    cli->>gen: dockerfile / compose / devcontainerjson / envfile / shellrc (install.<category>.sh は fs.FS 経由で読む)
    gen-->>cli: artifacts
    cli->>cli: write to .devcontainer/
```

各成果物はまずメモリ上にレンダリングされ、その後 `internal/cli/generate/WriteArtifacts` でアトミックに書き出されます。

## 生成物

```text
.devcontainer/
├── Dockerfile               # コンテナビルド定義。plugins/ のスクリプトをマウントする
├── plugins/<id>/*.sh        # 有効なプラグインの install スクリプト。plugin_scripts = "inline" では無い
├── docker-compose.yml       # dev コンテナ + サイドカー用の compose ファイル
├── docker-compose.build.yml # [container] shared_image があるときのみ。ビルドの設定。ビルドのとき docker-compose.yml に重ねる
├── docker-entrypoint.sh     # ユーザーをホスト UID/GID へ再マッピングし、~/.local と指定されたプラグインのボリュームをイメージから更新
├── .env                     # COMPOSE_PROJECT_NAME, CONTAINER_SERVICE_NAME, USERNAME。password モードでは SUDO_MODE、shared_image があれば SHARED_IMAGE も (ホスト非依存)
├── .gitignore               # [container.sudo] password モードのときのみ。.env.local を無視
└── devcontainer.json        # [workspace] devcontainer = true のときのみ
```

`[container.sudo]` の password モードは `cocoon init` が `cocoon.toml` 以外に書き込む唯一のケースです。`cocoon init --sudo password`（対話）は gitignore 対象の `SUDO_PASSWORD` シークレットを `.devcontainer/.env.local` に seed し、対応する無視ルールを `.devcontainer/.gitignore` に upsert します（既存ルールとファイルの権限は保持）。ファイルは compose が secret としてコンテナにマウントします。イメージには入らず、コミットされず、`cocoon gen` でも再生成されません。

`docker-entrypoint.sh` はコンテナ起動毎に root で動きます。まずコンテナユーザーの UID/GID をバインドマウントされたワークスペースのホスト側所有者に合わせて再マッピングし (これが生成された `.devcontainer/` をホスト非依存にしている)、`[container.sudo]` の password モードなら sudo のパスワードを設定し、次に `setpriv` でそのユーザーへ権限を落として自身を再実行します。非特権ユーザーとして再入したパスで、コマンドを `exec` する前に名前付きボリュームをイメージから更新します。Docker がイメージのファイルを名前付きボリュームへ写すのはボリュームが空のときだけなので、そのままでは作り直した後もボリュームが新しいファイルを隠すためです。ビルド時に Dockerfile が `~/.local` と、有効なプラグインの `[install].refresh_volumes` を root でディレクトリごとに 1 つの tar `~/.image-sync/files/<dir>.tar` にし、そのビルドを表す印を `~/.image-sync/stamps/<dir>` とディレクトリ自身 (`.cocoon-image-stamp`) に書きます。起動時、印が違うボリュームにだけユーザーとして写しを展開し (`tar -xp`。ファイルの権限を保つ)、それから新しい印を書くので、写すのはイメージのビルドごとに 1 回です。利用者が足したファイルは残り、何も消しません。ボリュームの中の symlink は、その先に書かずに置き換えます。ボリュームの下のマウント (bind mount、別のボリューム、`[home_files]` のファイル) は `/proc/self/mountinfo` から読んで写しから除くので、その中には何も書かず、そのボリュームにはイメージの新しいファイルが入りません。Docker がそのマウントのために root の持ち物で作る、マウント先とボリュームの間のディレクトリは、権限を落とす前に root のパスがユーザーの持ち物にします。スナップショットを取る前に、ビルドはこれらのディレクトリの中でユーザーの持ち物でないファイルとディレクトリ (`[dockerfile].post_plugins` の root の段や、root で入れるプラグインが残しうる) をすべてユーザーの持ち物にするので、ユーザーがボリュームの中でそれを置き換えられます。そこに root で作ったものはユーザーの持ち物になり、setuid・setgid のビットと file capability は落ちます。ハードリンクしたファイルは先に写しに置き換えるので、ディレクトリの外のファイルの持ち主は変わりません。これらのうち `[[mounts]]` の `target` が指すディレクトリは、スナップショットにも写しにも入れません。バインドがそのボリュームの代わりになり、写すとホストのファイルを上書きするためです。写しに失敗しても警告を出して起動し、印を古いままにして次の起動でやり直します。写しは root が持ち主で、UID/GID 再マッピングの chown も飛ばすので、再マッピングで写しがコンテナの書き込み層へ複製されることはありません。

## マウント戦略

`[workspace] mount_root` でホストのどの範囲をコンテナへ見せるかを制御します。

| 値 | ホスト側 | コンテナ側 | 用途 |
|---|---|---|---|
| `"."` (デフォルト) | プロジェクトルート | `/home/$USER/<dir>/<service>` | 単一リポジトリ開発 |
| `".."` | プロジェクトルートの親 | `/home/$USER/<dir>` | 兄弟リポジトリも見える Fat ワークスペース |
| `"../.."`, … | プロジェクトルートから N 段上の祖先 | `/home/$USER/<dir>` | ホスト上で数段深くネストしたプロジェクトで、上位の祖先（とその兄弟）を見せたい場合 |

受け付けるのは `"."` か `".."` のみの連結だけで、生成される bind mount は常にプロジェクトディレクトリの祖先に解決されます。親マウントは選んだ祖先を `/home/$USER/<dir>` にフラットに対応させます（`<service>` 配下にネストするのは `"."` のときだけ）。

`<dir>` は既定で `workspace`、`[workspace] dir` で上書きできます (例: `dir = "work/myproject"`)。AWS SAM などコンテナ内パスをホスト構成に合わせたいツール向け。スラッシュで多段階層も可で、値は `/home/$USER/` 配下にそのまま展開されます。

`devcontainer.json::workspaceFolder` も同じ選択に追従するので、VS Code が正しいディレクトリで開きます。

### 永続化ボリューム

ユーザー編集のファイルがコンテナリビルドで初期化されないよう、以下の named volume が常時マウントされます:

| ボリューム | コンテナ側パス | 用途 |
|---|---|---|
| `local` | `/home/$USER/.local` | XDG runtime / state — シェル履歴、言語ツールチェーンのキャッシュなど |
| `cocoon` | `/home/$USER/.cocoon` | ユーザー個人のシェル設定: `.shellrc` (POSIX) / `.shellrc.fish` |

イメージは `~/.cocoon/.shellrc{,.fish}` をコメントだけのプレースホルダで焼き込んでおき、初回 `docker compose up` で Docker が空 volume にコピーします。以降は volume が永続層を担い、`docker compose down -v` でのみリセットされます。ホスト `~/.cocoon/` とは無関係 (ホスト側はプラグインオーバーレイと証明書置き場として cocoon CLI が使う作業領域)。

## シェル注入

`[container.shell] env` と `aliases` は、イメージビルド時に Dockerfile heredoc でコンテナ内の rc ファイル (`~/.bashrc` / `~/.zshrc` / `~/.cocoonrc.fish`) に直接追記されます。どの rc ファイルもホーム直下でボリュームの外にあるので、作り直すと届きます。fish は `~/.cocoonrc.fish` を自分では読まないので、`/etc/fish/config.fish` が root 以外のユーザーのときに `~/.config/fish/config.fish` より前に読みます。`bash` / `zsh` / `fish` の構文差 (`alias k='v'` 対 `alias k 'v'`、`export K=V` 対 `set -gx K V`) はジェネレータが自動翻訳します。

同じ heredoc の末尾に、`cocoon` named volume にある永続シェル設定を source する 1 行も常時追加されます。これによりユーザーごとの編集がコンテナリビルドを跨いでも残ります:

```dockerfile
RUN <<COCOON_RC_BLOCK
cat >>"$HOME/.bashrc" <<'COCOON_RC'
# Auto-generated by cocoon from [container.shell].
export EDITOR=vim
export NPM_CONFIG_PREFIX="$HOME/.local"
alias gs='git status'

# Source persistent user shellrc from the cocoon named volume
[ -f "$HOME/.cocoon/.shellrc" ] && . "$HOME/.cocoon/.shellrc"
COCOON_RC
COCOON_RC_BLOCK
```

env の値はダブルクォートのセマンティクスで出力します (安全文字のみの値はクォート無し、それ以外は `"..."` で囲み `$` はそのまま残す) ため、rc を source する時点で `$HOME` / `$PATH` などがシェルにより展開されます。`$(cmd)` コマンド置換は bash/zsh と fish 3.4+ で動作します。それ以前の fish では fish 固有の `(cmd)` 記法を使ってください。リテラルの `$` は値が `\$` を含む必要があり、TOML では通常文字列 `"\\$RAW"` かリテラル文字列 `'\$RAW'` と書きます。alias の本文はシングルクォートで出力します。alias は呼び出し時にシェルが本文を再パースするので、`$1` や `$HOME` を含めても呼び出し時に正しく解釈されます。

bash / zsh は `~/.cocoon/.shellrc`、fish は `~/.cocoon/.shellrc.fish` を source します。`[container.shell]` 未設定でも常に出力されるので、ユーザーは再生成なしで永続ファイルを編集できます。

## 国際化 (i18n)

`internal/i18n/i18n.go::Detect` は次の優先順で環境変数を読みます:

1. `COCOON_LANG`
2. `LC_ALL`
3. `LC_MESSAGES`
4. `LANG`

`ja` で始まる値なら日本語カタログ、それ以外は英語にフォールバック。`cocoon` 起動時に 1 回検出し、対話プロンプトと生成設定ファイルのインラインコメントの両方を切り替えます。

## CI/CD

| ワークフロー | ファイル | トリガー | 役割 |
|---|---|---|---|
| Go CI | [`.github/workflows/go-ci.yml`](../.github/workflows/go-ci.yml) | PR / `develop` への push / Mon 06:00 UTC / `workflow_dispatch` / Release からの呼び出し | `golangci-lint` + `go vet` + `go test`（race・shuffle）+ カバレッジの下限（90% 以上）+ `govulncheck` + クロスコンパイル |
| ShellCheck | [`.github/workflows/shellcheck.yml`](../.github/workflows/shellcheck.yml) | PR / `workflow_dispatch` | リポジトリのシェルスクリプト（`bin/` を除く）に ShellCheck（severity `style`）をかける |
| shfmt | [`.github/workflows/shfmt.yml`](../.github/workflows/shfmt.yml) | PR / `workflow_dispatch` | `just shfmt-check`：すべての `*.sh` の書式を検査する |
| E2E | [`.github/workflows/e2e.yml`](../.github/workflows/e2e.yml) | PR / `workflow_dispatch` | サポート対象 base image 全種に対して `minimal` プリセットの実 Docker ラウンドトリップ (`cocoon init` → `gen` → `docker buildx bake` → rc ファイルに同じ設定が 2 回書かれていないかの検査（`e2e/check-rc-duplicates.sh`）とログインシェルがイメージの `PATH` を保つかの検査（`e2e/check-login-path.sh`）→ `docker compose up/exec`、teardown は `trap` 経由) |
| Plugin E2E | [`.github/workflows/plugin-e2e.yml`](../.github/workflows/plugin-e2e.yml) | PR / Mon 06:00 UTC / `workflow_dispatch` | カタログのプラグインを、1 つのイメージに 1 プラグインでビルドする。トリガーごとに何をどうビルドするかは下の [Plugin E2E](#plugin-e2e) |
| Lock Resolve | [`.github/workflows/lock-resolve.yml`](../.github/workflows/lock-resolve.yml) | カタログの `plugin.toml` か、解決と lock のコードを変える PR（ワークフローの `paths`）/ Mon 06:00 UTC / `workflow_dispatch` | `[version.source.latest]` か `[version.source.checksum]` を宣言するプラグインごとに、実際の上流に対して `cocoon lock` を走らせる（`e2e/lock-resolve.sh`） |
| install.sh E2E | [`.github/workflows/install-sh-e2e.yml`](../.github/workflows/install-sh-e2e.yml) | `install.sh` かこのワークフローを変える、`develop` か `main` 向けの PR / Mon 06:00 UTC / リリースの公開 / `workflow_dispatch` | Linux amd64・Linux arm64・macOS arm64 で、実際の GitHub のリリースに対して `install.sh` を走らせる |
| Release | [`.github/workflows/release.yml`](../.github/workflows/release.yml) | `VERSION` を変える `main` への push / `workflow_dispatch` | `VERSION` の版のリリースがまだ無いとき：Go CI を走らせ、タグ作成 → 各プラットフォーム向けビルド → `SHA256SUMS` 付き `gh release` 公開 |

`develop`・`main`・`epic/*` のルールセットは、Go CI の全ジョブ・ShellCheck・shfmt・**E2E result**・**Plugin E2E result** を必須チェックにしています。そのため、これらを報告するワークフロー（Go CI・ShellCheck・shfmt・E2E・Plugin E2E）は、どのブランチに向けた PR でも走ります。Lock Resolve と install.sh E2E は必須ではありません。実際の上流に触れるので、落ちたら調べる合図であって、マージを止めるものではありません。PR では、どのワークフローも、PR の先端をベースブランチにマージしたコミット（GitHub が作るもの）を組み立てるので、マージした結果を確かめます。E2E result は E2E ワークフローの最後のジョブで、全レーンが成功しない限り失敗するため、PR（と自動マージ）は E2E の全レーンを待ちます（通常は数分）。変更と関係のない理由（レジストリやネットワークの障害）でレーンが落ちたときは、失敗したジョブを再実行してください（`gh run rerun <run-id> --failed`、または実行ページの **Re-run failed jobs**）。E2E result も一緒に再実行されます。

### Plugin E2E

**どのプラグインをビルドするか。** 最初のジョブ `detect`（`e2e/plugin-e2e-detect.sh`）が、トリガーに応じてプラグインを選びます。

- **PR**：ワークフローはどの PR でも走ります。`detect` は PR が変えたファイル（PR のブランチがベースブランチから分かれた所から、PR の先端までの `git diff`）を読み、次の決まりのどれかに当たるプラグインを全部選びます。
  1. `internal/plugin/catalog/<id>/` のファイルが変わったカタログのプラグイン（消したプラグインはビルドしない）。
  2. `cocoon_rc_add` の定義（`internal/generate/dockerfile/rcadd.sh` か `scripts.go`）が変わったときは、スクリプトが `cocoon_rc_add` を呼ぶカタログのプラグイン全部。
  3. プラグインの install の段を書く生成器のファイル（`internal/generate/dockerfile/` 直下のテストでない `.go` か、`e2e/plugin-e2e-generator-files.txt` に挙げたファイル）が変わったときは、`e2e/plugin-e2e-detect.sh` の `generator_reps` に挙げたプラグイン。合わせて install の段の主な種類を通るように選んである。
- **Mon 06:00 UTC**：既定のブランチ `main` の、カタログのプラグイン全部。
- **`workflow_dispatch`**：`plugin` 入力で、ビルドするカタログのプラグインを 1 つ名指す。空ならカタログのプラグイン全部。カタログのプラグインの id でない名前では `detect` が失敗する。

その後、`e2e/plugin-e2e-exclude.txt` に挙げたプラグイン（CI には重すぎるインストール）を外します。外さないのは、そのプラグインを名指した `workflow_dispatch` だけです。PR で、残るプラグインが無く（決まりが何も選ばなかったか、選んだのが外すものだけだった）、ハーネスのファイルが変わっていれば、`detect` は `helm` だけをビルドし、その変更を 1 度はビルドで通します。ハーネスのファイルは、どのプラグインのビルドも通るファイルです。ビルドと検査のスクリプト、ビルドが読む `e2e/` の一覧、`e2e/plugin-e2e-detect.sh` 自身、ワークフロー、`cocoon_rc_add` の定義で、`e2e/plugin-e2e-detect.sh` に挙げてあります。それ以外で残るプラグインが無ければ、何もビルドせず、Plugin E2E result は通ります。

**各プラグインをどうビルドするか。** 選ばれたプラグインは、debian 12 の上で専用のイメージ（`single` プリセット：base とそのプラグイン 1 つ）としてビルドし、アーキテクチャごとに 1 つのジョブになります。各ジョブはイメージを何回かビルドします。

| アーキテクチャ | ビルド |
|---|---|
| `amd64` | pinned・bash ／ latest・bash・install スクリプトを inline ／ latest・zsh・既定の apt パッケージ無し ／ latest・fish |
| `arm64` | pinned・bash ／ latest・bash・既定の apt パッケージ無し |

- **pinned** は `e2e/docker-roundtrip.sh` の `pin_entries` に挙げた版を入れます（挙げていないプラグインは latest）。**latest** は上流の最新のリリースを入れるので、上流の変化（URL の移動、checksum のファイルが消えたなど）を利用者より先に見つけます。
- **既定の apt パッケージ無し** は、`cocoon init` が書く `[apt]` の表を外します。イメージには cocoon の基本のパッケージ、ログインシェル、プラグイン自身の `[apt].packages` だけが入り、プラグインが要るのに書いていないパッケージがあればビルドか検査が落ちます。
- **install スクリプトを inline** は `[workspace] plugin_scripts = "inline"` にし、install スクリプトを `COPY` の heredoc で持つ Dockerfile を組みます。ほかの回は `.devcontainer/plugins/` から取ります。
- `e2e/arm64-exclude.txt` に挙げたプラグインは `amd64` だけでビルドします。`e2e/arm64-pin-only.txt` に挙げたプラグインは、`arm64` では pinned の版だけをビルドします。

`docker compose` での起動と exec の往復はしません。各イメージは load し、`e2e/docker-roundtrip.sh` がかける検査（`e2e/check-*.sh` のスクリプト。ログインシェルの rc ファイルに同じ設定が 2 回書かれていないか、ログインシェルがイメージの `PATH` を保つかなど）を、そのイメージから起動した使い捨てのコンテナでかけ、検査の後にイメージを消します。`amd64` のジョブは、生成した `.devcontainer/` に Trivy の misconfig と secret の検査（`just trivy-static`）もかけます。

Plugin E2E result は、`detect` が選んだビルドが全部成功しない限り失敗します。latest のビルドは上流のリリースに追従するため、PR と関係のない上流の変化で落ちることがあります。一時的なものなら失敗したジョブを再実行し、そうでなければ先にそのプラグインを直す PR を入れて、この PR に `develop` を取り込んでください。

リリースは **VERSION ファイルのバンプ駆動**です。`main` 向け PR で `VERSION` を更新するとタグ作成とバイナリ公開がトリガーされます。
