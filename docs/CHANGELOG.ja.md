# Changelog

cocoon の主要な変更を記録します。フォーマットは
[Keep a Changelog](https://keepachangelog.com/ja/1.0.0/) に準拠します。
パッチリリースを含むどのリリースにも破壊的変更が入ることがあり、その項目には **BREAKING** と付けます。

## [Unreleased]

## [0.22.2] - 2027-01-02

### 追加

- `[container.sudo]` の `mode = "password"` で使うパスワードを決める `cocoon sudo-password` を追加した。
  全プロジェクトで共通なので、ホストで 1 回だけ実行する。パスワードは 2 回聞く。標準入力がターミナルで
  なければ、その 1 行目を読む。
- git リポジトリ・ファイル・コンテナイメージから秘密情報を探す `betterleaks` プラグイン
  （[betterleaks/betterleaks](https://github.com/betterleaks/betterleaks)）を追加した。
- ターミナルで使う Google のコーディングエージェント（`agy`）を入れる `antigravity-cli` プラグイン
  （[google-antigravity/antigravity-cli](https://github.com/google-antigravity/antigravity-cli)）を追加した。
  自動更新は止めてあるので、固定・記録した版は `agy update` を実行するまで変わらない。
- `cocoon gen workspace` に、ファイルの名前と開くフォルダを聞く画面を追加した。プロジェクトと、その隣の
  フォルダから選べる。`--folder` を付けると何も聞かない。

### 変更

- **BREAKING**: password sudo のパスワードを、プロジェクトごとの `.devcontainer/.env.local` の平文でなく、ホストの
  `~/.cocoon/sudo-password` から読むように変更した。このファイルにはハッシュだけを置く。`mode = "password"` を
  使っているなら、`cocoon sudo-password` と `cocoon gen` を実行し、イメージをビルドし直してコンテナを作り直す
  （`./.devcontainer/manage.sh rebuild` か、VS Code の「Rebuild Container」）。前にビルドしたイメージは、どの
  パスワードも断る。その後、`.devcontainer/.env.local` を消す。もう読まないが、平文のパスワードが残っている。
  `.devcontainer/.gitignore` のこのファイルの行は、消した後に外す。cocoon はどちらのファイルも変えない。
- **BREAKING**: password sudo のとき、`mount_root`・`[[mounts]]`・`[home_files]`・`[[services.<name>.mounts]]` の
  どれかで `~/.cocoon/sudo-password` がコンテナから見えると、`cocoon gen` が止まるように変更した。ホームの直下の
  プロジェクトで `mount_root = ".."` にしたときなどである。
- **BREAKING**: `codex` プラグインを、OpenAI の公式インストーラーと同じ置き方に変更した。コンテナの中で
  `codex update` を使える。codex の場所は `/usr/local/bin` から `~/.local/bin` に変わり、イメージは約 700 MB
  大きくなる。
  - 移し方：`[plugins.methods]` に `codex = "binary"` があれば消し、`cocoon.lock` があれば `cocoon lock` を実行して
    から、`cocoon gen` とイメージのビルドをし直す。`[plugins.options]` に codex の checksum を書いているなら、
    `codex-package-…` の値に書き換える。`~/.codex` のログインと設定は残る。
  - 0.133.0 より古い版は入れられなくなった。
  - `cocoon.lock` に checksum の記録が無いビルドでも、リリースと一緒に公開されている checksum と照らし、違えば
    止まる。今までは、確かめていないと警告するだけだった。
  - イメージが変わると、codex はイメージの版に戻る。`manage.sh rebuild` のときは、何も変えていなくても戻る。
    前の版は 1 つにつき約 500 MB ずつボリュームに残り、次に `codex update` で新しい版が入ったときに、1 つ前の版を
    残して片付く。
  - ホストの `~/.codex` を `[[mounts]]` でコンテナに見せていると、イメージの codex が隠れる。このとき codex が動くのは、
    ホストが Linux で、公式インストーラーの codex があり、ホームのパスと CPU の種類が同じ場合だけである。
- **BREAKING**: `plugin.toml` の `[version.source]` のうち、書いたまま使う欄（`latest` の `url`、`releases` の
  `list_url`、`checksum` の `suffix` と `json-list` の `manifest_url`）に、`${version}`・`${arch}` などの `${...}` が
  あると断るように変更した。今までは `cocoon lock` が、置き換えないままの URL を取りに行っていた。どの版・
  どのアーキテクチャでも同じ値に書き直す。組み込みのプラグインには影響しない。
- プラグインの `[install].refresh_volumes` に、`volumes` のすぐ下のディレクトリも書けるように変更した。
- `cocoon lock` が、最初の失敗で止まって何も書かないのをやめ、残りのプラグインを続けるように変更した。
  lock できた物を書き、最後に失敗を全部並べる。終了コードは今までどおり 1 なので、直してもう一度実行する。
  前に lock した物は、前の版のまま残す。そのため、失敗した `--upgrade` でも、一部のプラグインだけが新しい版に
  なることがある。初めての `cocoon lock` が一部で失敗すると、`cocoon lock` が成功するまで `cocoon gen` が
  止まる。今までは警告だけで進んでいた。
- `cocoon lock` が、接続が切れたときと、502 などのサーバーのエラーのときに、2 回までやり直すように変更した。
- 上流に checksum の無い版で止まる `cocoon lock` のエラーが、新しい版の指定も勧めるように変更した。
- **BREAKING**: 書いたとおりに働かない `[devcontainer]` のキーがあると、`cocoon gen` と `cocoon lock` が止まるように
  変更した。`[devcontainer.customizations]` のすぐ下の `settings`・`extensions`・`devPort`・`mcp` は、
  `[devcontainer.customizations.vscode]` の下に移す。今までは VS Code が読んでいなかった。`image`・`build`・
  `dockerFile` は消す。VS Code が、cocoon の作るコンテナとは別のコンテナを開くことがあった。代わりに、
  `[container]` の `image` と `image_version`、`[dockerfile]` を使う。
- `[devcontainer]` のいちばん上の段に、`forwardPort` のようなつづりの違うキー、`settings` のような古い書き方のキー、
  `runArgs` のような Docker Compose では効かないキーがあると、`cocoon gen` が警告するように変更した。つづりの違う
  キーには、近い名前があればそれを出し、ほかの 2 つには、書く場所を出す。ファイルは今までどおり書き出す。
- `cocoon gen workspace` が、もうある `.code-workspace` ファイルの中身を残すように変更した。今までは全部を
  書き直していた。書き換えるのは `folders` だけで、設定・拡張・コメントは残る。ファイルのフォルダは、選んだ物か
  `--folder` で渡した物だけになる。JSON として読めないファイルとシンボリックリンクは、置き換えずに止まる。
  `--folder <path>=<name>` で名前を変えたフォルダだけは書き直すので、そこに足したコメントとほかのキーは消える。
- 打ち間違えた名前のエラーで、近い名前を出すように変更した。`不明なプラグイン "terrafrom" です（もしかして
  "terraform"）` のように出る。対象は、`cocoon.toml`・`plugin.toml`・`cocoon.lock` のキーとテーブル、
  `[plugins].enable`・`cocoon init`・`cocoon plugin show`・`cocoon plugin pin` のプラグインの id である。
- `cocoon.toml` か `plugin.toml` に誤った値がいくつかあるとき、最初の 1 つと「(他 1 件)」でなく、全部を
  1 行に 1 つずつ出すように変更した。
- cocoon のヘルプとエラーのうち、`docs/plugins.md` のように説明の文書を指していた物を、docs サイト
  https://sukekyo26.github.io/cocoon/ のページの URL に変更した。`docs/` にあった説明は、サイトに移した。

### 修正

- **セキュリティ**: password sudo で、コンテナの中のコードが、平文で見えるパスワードを読むか、次の起動のために
  別のパスワードを書いて、root になれる不具合を修正した。コンテナから見えるのはハッシュだけで、書き換えもできない。
- **セキュリティ**: `cocoon init` が、未信頼コードや AI エージェントを動かすときに、`none` だけでなく `password` の
  sudo も勧めていた不具合を修正した。`none` だけを勧める。`password` はうっかり `sudo` を実行するのを防ぐ物で、
  コンテナの中のコードは、入力されるパスワードを盗める。
- `terraform` をバージョンなしで書くと、最新のバージョンを聞いていた HashiCorp のサービスが落ちている間、
  `cocoon lock` が止まり、`cocoon.lock` に記録が無ければイメージのビルドも止まる不具合を修正した。このサービスは、
  一時期エラー（502）しか返さなかった。代わりに、terraform の配布元の API に聞く。`cocoon.lock` の記録無しで
  ビルドしているプロジェクトには、次の `cocoon gen` から効く。
- `cocoon init` の「イメージのバージョン」の画面が、Tab キーで候補を循環できると案内していた不具合を修正した。
  Tab は今の候補で確定して次へ進む。矢印キーで選ぶことと、ほかのタグは「その他 (手動入力)」で入力することを案内する。
  `devcontainer.json` と証明書の画面の説明も、ボタンの名前を `Yes` でなく、画面のとおり「はい」と書く。
- `cocoon plugin pin`・`cocoon plugin show`・`cocoon self-update --check-only` が、空きの無いディスクのファイルに
  出力したときなど、出力を書けなくても、終了コード 0（新しい版があるときは 3）で終わっていた不具合を修正した。
  `cocoon plugin list` と同じく、エラーを出して 1 で終わる。
- `cocoon self-update` が、ダウンロードの終わりをディスクに書けなかったときに、チェックサムが合わないと
  言っていた不具合を修正した。書き込みのエラーを出す。

### 削除

- **BREAKING**: `[code_workspace]` を削除した。`cocoon.toml` にあると cocoon が止まる。`[code_workspace]`・
  `[code_workspace.settings]`・`[code_workspace.extensions]` を消し、フォルダは `cocoon gen workspace` で選ぶ。
  ターミナルの無いスクリプトや CI では、`--folder` で渡す。
  もうある `.code-workspace` ファイルの設定と拡張は残る。新しい設定は、そのファイルに書く。

## [0.22.1] - 2026-12-29

### 追加

- `cocoon plugin show` に、`[plugins.options]` に書ける設定を追加した。`options:` に、`android-sdk` の
  `api_level=35` のように、設定の名前と既定値を並べる。設定の無いプラグインの出力は変わらない。

### 修正

- `[apt.mirror].url` に Debian のミラーを書くと、イメージのビルドが止まる不具合を修正した。security の
  取得元まで、security を持たないミラーに書き換えていた。Debian ベースのイメージ（`debian`・`node`・
  `python`・`golang`・`rust`）では、security の更新はいつも `http://deb.debian.org/debian-security`
  から取る。`ubuntu` は変わらない。
- `cocoon gen` の最後の案内が `manage.sh up` だけを勧めていた不具合を修正した。`up` は既にあるイメージを
  ビルドし直さないので、設定ファイルに足したツールがコンテナに入らなかった。起動した後で設定を変えたときの
  手順（`manage.sh build` の後に `manage.sh up`、VS Code なら「Rebuild Container」）も出す。`shared_image`
  があるときは、新しいイメージを取る `manage.sh up` だけを出す。

## [0.22.0] - 2026-12-29

### 追加

- ベースイメージに Amazon Linux 2023 を追加した。`image = "amazonlinux"`、`image_version = "2023"`
  （か、日付つきのタグ）と書く。パッケージを dnf で入れるので、追加のパッケージ・プロキシ・
  サードパーティのリポジトリは、`[apt]` でなく新しい `[dnf]` と `[[dnf.repos]]` に書く。
  `cocoon init` は、このイメージでは `[dnf]` を書く。組み込みのプラグインは、amd64 では全部入る。
  arm64 では、ほかのイメージで入るものが入る見込みだが、ビルドでは確かめていない。Debian・Ubuntu との違いは
  [Amazon Linux 2023](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.ja.md#amazon-linux-2023) にある。
- `plugin.toml` に、Amazon Linux のための入れ方 `dnf`（`install.dnf.sh`）と `[dnf].packages` を追加した。
  `[apt].packages` があるか、入れ方が `apt` だけの自作のプラグインは、足さないと Amazon Linux で使えない
  （ほかのイメージでは要らない）。足した `plugin.toml` は、古い cocoon では拒否される。
  `cocoon plugin scaffold --template dnf` でひな型を作れ、`cocoon plugin show` は dnf のパッケージも出す。
  書き方は [dnf を使う image](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/plugins.ja.md#dnf-を使う-image) にある。
- `cocoon lock --upgrade` に、プラグインの id を書けるようにする機能を追加した。
  `cocoon lock --upgrade go uv` はこの 2 つだけを上げ、ほかは `--upgrade` を付けない `cocoon lock` と同じに扱う。
  版を固定したプラグインと、`cocoon.lock` に記録しないプラグインは、警告してそのままにする。
- `google-chrome` プラグインを、arm64 でも使えるようにする機能を追加した。Apple シリコンの Mac など
  arm64 のマシンでは、amd64 のパッケージだけを探すため、ビルドが止まっていた。

### 変更

- **BREAKING**: `cocoon init` のフラグ `--apt-categories` の名前を `--package-categories` に変更した。
  パッケージが dnf で入ることもあるため。書ける id は同じ。前の名前では `cocoon init` が終了コード 2 で
  止まるので、スクリプトの中の名前を書き換える。
- **BREAKING**: プラグインの `plugin.toml` の `[install.extra_versions].<key>.env` で、`EL_RELEASE` を
  拒否するように変更した。`dnf` の入れ方で cocoon が設定するため。そことそれを読む install スクリプトの
  両方で、変数を別の名前にする。
- 組み込みのプラグイン（apt で入れる物を除く）と `cocoon plugin scaffold` のひな型を、CPU の種類を
  `dpkg --print-architecture` でなく `uname -m` で調べるように変更した。CPU ごとに選ぶファイルは
  今までと同じ。`dpkg` を使う自作のプラグインは、Debian と Ubuntu ではそのまま動く。上げた後は
  `cocoon gen` を実行する。`cocoon.lock` はそのまま使え、`cocoon lock` は要らない。次のビルドで 1 回だけ、
  全部のプラグインが入れ直される。

### 修正

- `android-sdk` の emulator が、`libdrm.so.2` や `libpng16.so.16` などの共有ライブラリが足りずに
  起動しなかったのを修正した。`extra_packages` に `emulator` を書いたときも、emulator が一緒に入る
  システムイメージだけを書いたときも起きていた。ビルドがそれらも入れ、`emulator -version` が失敗すると
  止まる。新しい emulator が別のライブラリを要るようになっても、ビルドで気付ける。
- `git` の無いコンテナ（`cocoon.toml` に `[apt]` を書いていないときなど）で、`proto install`（bun など、
  ほとんどのツール）・`gitleaks git`・`sam init` が失敗したのを修正した。どれも中で `git` を使うので、
  `proto`・`gitleaks`・`aws-sam-cli` のプラグインが `git` も入れるようにした。
- `docker buildx` が無いときに、`manage.sh` が `apt-get` での入れ方を勧めたのを修正した。macOS・Fedora・
  Amazon Linux には `apt-get` が無い。apt と dnf のパッケージの名前と、どの OS でも使える、ホームの
  下のバイナリの置き場所を示すようにした。

### 削除

- **BREAKING**: コンテナのログインシェルから `fish` を削除した。`[container.shell] default` と
  `cocoon init --shell` に書けるのは `bash` と `zsh` だけになり、`default = "fish"` のままだと、
  `cocoon gen` と `cocoon lock` が終了コード 1 で止まる。`default` をどちらかに変え、同じ節の `aliases` の
  fish の文法を直し（`(cmd)` は `$(cmd)`）、`cocoon gen` を実行してコンテナを作り直す。
  `~/.cocoon/.shellrc.fish` の要る物は、選んだシェルの文法で `~/.cocoon/.shellrc` に移す。元のファイルと
  `~/.local/share/fish`・`~/.config/fish` はもう読まないので、消してよい。`cocoon completion fish` は残る。
- **BREAKING**: プラグインの install スクリプトに渡す変数から `RC_SYNTAX` を削除した。値が `posix` しか
  無くなったため。自作のプラグインでは、`RC_SYNTAX` を調べる所と fish の行を消す。残すと、`set -u` なら
  ビルドが `RC_SYNTAX: unbound variable` で止まり、書き方によっては、止まらずに rc ファイルの中身が誤る。
  `RC_FILE` と `LOGIN_SHELL` は残る。

## [0.21.5] - 2026-12-28

### 追加

- `install.sh` に `COCOON_INSTALL_TIMEOUT` を追加した。何も届かない状態を、1 回のリクエストごとに
  何秒まで待つかを指定する（既定は `120`）。
- `plugin.toml` に、latest の型 `sdk-repository` を追加した。Android SDK のパッケージの一覧の XML
  から最新の版を見つける。これを使った `plugin.toml` は、古い cocoon では拒否される。

### 変更

- **BREAKING**: `cocoon lock` を、`enable` に版を書かない `android-sdk` では最新の command-line tools を
  記録するように変更した。今までは飛ばしていた。`cocoon gen --locked` も `"android-sdk"` のままで
  通る。`min_release_age_days` も効き、`cocoon lock --download` で SHA-256 も記録できる。
  `cocoon.lock` があり、版を書かずに `"android-sdk"` を有効にしているプロジェクトでは、
  `cocoon lock` をもう一度実行し、その後に `cocoon gen` を実行する。`cocoon lock` をするまで、
  `cocoon gen` は終了コード 3 で止まる。
  `platform-tools` と platform のリビジョンは、今までどおりビルドのたびに最新が入る。
- arm64 で動かない command-line tools（23.0 以降）を使う `android-sdk` のビルドが、止まる所を変更
  した。版を固定していても、lock から来ても、最新でも、`sdkmanager` の失敗で止まり、動く版を示す
  同じメッセージを出す。版を書かないときは、今まではダウンロードの前に止まっていた。
- **BREAKING**: プラグインの `plugin.toml` の `[install.extra_versions].<key>.env` で、`CURL_HOME` を
  拒むように変更した。cocoon がすべての install RUN でこれを設定するため。`plugin.toml` と、それを読む
  install スクリプトの両方で、変数を別の名前にする。
- **BREAKING**: `copilot-cli` のインストール方式を `binary` だけに変更し、既定だった `installer` を
  無くした。同じファイルが同じ場所に入る。上げた後は `cocoon gen` を実行する。今ある `cocoon.lock` は
  そのまま使える。`[plugins.methods]` に `copilot-cli = "installer"` があれば、先にその行を消す。残すと
  `cocoon gen` も `cocoon lock` も終了コード 1 で止まる。自分で選んでいなくても、対話の `cocoon init` が
  書いていることがある。0.0.370 より古い版は、照合に使うファイルが GitHub に無いので、ビルドが止まるように
  なった。`0.0.370` 以降に固定する。

### 修正

- `install.sh` が、GitHub の一時的なエラー（503 など）1 回で失敗していたのを修正した。1・2・4 秒
  待って、3 回まで取り直す。404 は今までどおりすぐ失敗する。
- `install.sh` が、サーバーや途中のプロキシが応答しなくなると、いつまでも待ち続けていたのを修正した。
  `COCOON_INSTALL_TIMEOUT` 秒で打ち切り、確かめることを示す。
- `sh` が dash の所（Debian・Ubuntu）で `install.sh` を Ctrl+C か SIGTERM で止めると、一時
  ディレクトリが残っていたのを修正した。
- プラグインのダウンロードで、つながったまま何も届かなくなると、イメージのビルドがいつまでも
  待ち続けていたのを修正した。
  `curl` は、30 秒つながらないか、60 秒の間 1 バイトも届かなければ諦める。自作のプラグインと、
  プラグインが走らせるインストーラの中でも効く。組み込みのプラグインのダウンロードは、取り直しを
  含めて約 4 分半で失敗する。プラグインのスクリプトを走らせるユーザー（root か
  コンテナのユーザー）のホームに `.curlrc` か `.config/curlrc` があれば、`curl` はそちらを使い、
  この上限は付かない。上げた後は `cocoon gen` を実行する。次のビルドで 1 回だけ、全部の
  プラグインが入れ直される。
- プラグインのダウンロードが途中で切れて取り直すと、前半が 2 回入った中身を使っていたのを修正した。
  多くはビルドが失敗していたが、上流のインストーラのスクリプトの前半が 2 回走ることや、版を書かない
  `go`・`kubectl`・`session-manager-plugin` が誤った版を探すことがあった。最後まで取れなかった
  ときに、インストーラのスクリプトが途中まで走ることも無くなった。上げた後は `cocoon gen` を実行
  する。`cocoon plugin scaffold` の以前の `installer` と `apt` のひな形のように、`curl` の出力をパイプや
  `$(…)` で受けている自作のプラグインは、そのままでは直らない。`curl` に `-o` を付けてファイルに取り、
  そのファイルを読む形に直す。
- 版を書かない `go`・`kubectl`・`terraform` のビルドが、上流の返事に版が無いと 404 で止まっていたのを
  修正した。そのことを示して止まり、版を固定するよう案内する。
- `[[apt.sources]]` の鍵のダウンロードが途中で切れると、壊れた鍵のままビルドが進むことがあったのを
  修正した。その場でビルドが止まる。何も届かなくなったときも、60 秒で諦める。
- **セキュリティ**: `copilot-cli` が、`SHA256SUMS.txt` をダウンロードできないと、何も言わずに照合せずに
  入っていたのを修正した。ビルドが止まり、することを示す。既定では無視されていた `cocoon.lock` の
  SHA-256 も、照合に使うようになった。

## [0.21.4] - 2026-12-27

### 追加

- `[container]` に `shared_image` を追加した。チームがレジストリで共有するイメージの名前を
  `shared_image = "ghcr.io/<owner>/<name>"` のように書く。VS Code と `manage.sh up` は、各自の機械で
  ビルドする代わりに、CI が作ったイメージを取って起動する。`cocoon gen` はイメージの材料から作った
  タグを付けるので、設定を変えたのに古いイメージが使われることは無い。ビルドの設定は
  `docker-compose.build.yml` に書く。レジストリにそのタグがまだ無ければ、その機械でビルドする。
  ほかの理由で取れなければ、起動を止めて、することを示す。`[certificates]` とは併用できない。
  `shared_image` を書かなければ、何も変わらない。

### 変更

- `--help` が、オン・オフのフラグの取る値を `--force[=true|false]` の形で見せるように変更した。
  これまでは `--force` だけだった。フラグが受け付ける値は変わらない。
- `[container.sudo] mode = "password"` のパスワードを、コンテナの起動のたびに
  `.devcontainer/.env.local` から設定するように変更した。これまではイメージに焼き込んでいた。
  パスワードの変更は、リビルドではなくコンテナの再起動で済む。イメージにはパスワードのハッシュが
  入らず、ファイルが無くてもビルドできる。上げた後に `cocoon gen` とコンテナのリビルドが 1 回要る。
- `[container.sudo] mode = "password"` で、使える `SUDO_PASSWORD` の行が無いときの動きを変更した。
  これまではビルドが失敗した。今は `manage.sh up`・`manage.sh rebuild`・VS Code が、新しい
  `manage.sh prepare` を通して、コンテナを起動する前に書くべき行を示して止まる。`[devcontainer]` に
  自分の `initializeCommand` を書いているなら、`./.devcontainer/manage.sh prepare` をそこに足す。
  ほかの方法で起動すると、ファイルが無ければ compose が止まる。行だけが無ければコンテナは動くが、
  `sudo` はどのパスワードも断る。

## [0.21.3] - 2026-12-22

### 変更

- **BREAKING**: `[plugins].enable` の要素を 2 つの形だけにした。`"<id>"`（最新。`cocoon lock` が
  固定する）と `"<id>=<版>"`（版の固定）。これまで `"go=latest"`・`"go=*"`・`"go==1.23.4"` と、
  どこかに空白のある要素（`" go"`・`"go = 1.23.4"`）が通り、`"go=LATEST"` や `"go==latest"` は
  上流に無い「latest」という名前の版への固定になっていた。`cocoon gen` と `cocoon lock` は
  これらで止まり、2 つの形のどちらを書くかを言う。`"go=latest"` は `"go"` と書き直す。
  `cocoon plugin pin go latest`・`cocoon init --plugin-versions go=latest`・`cocoon init` の版の
  選択で `latest` と打つと `"go"` を書き、`cocoon plugin pin --write` は今ある `"go=latest"` を
  `"go"` に書き換える。`cocoon plugin pin` と `cocoon init --plugin-versions` は `*` と `=` で
  始まる版で止まり、理由をメッセージの言語で言う。版を書かないプラグインについての
  `cocoon gen` の警告・`cocoon gen --locked` の誤り・`cocoon lock` の文は「latest」と言わなくなった。
- **BREAKING**: `[devcontainer.*]` を、それを混ぜる `devcontainer.json` を書かない `[workspace] devcontainer = false` と
  一緒に書くと断るように変更した。これまでは何も言わずに捨てていた。`cocoon gen`（`--check` も）・
  `cocoon gen workspace`・`cocoon lock` が止まり、`[devcontainer]` の表を消すか `devcontainer = true` に
  するよう言う。キーの無い表（`[devcontainer]` だけ）は今どおり通る。
- **BREAKING**: `cocoon gen` と `cocoon lock` が `[container.resources]` を検査するように変更した。
  サイズ（`shm_size`・`memory`）は Compose が読める書き方、`stop_grace_period` は単位
  `h`・`m`・`s`・`ms`・`us`・`ns` だけで書き、値は 0 より大きい。ただし `pids_limit` の `-1`（制限なし）と `stop_grace_period` の 0（待たない）は通る。
  `cpus` は 0.00001（これより小さいと Docker が制限を付けない）から 3.4e38（これより大きいと
  Compose がファイルを読めない）まで。`nofile_soft` は `nofile_hard` 以下で、書かなかった方は既定で
  比べる。これまではどの値も通り、壊れた値は `docker compose` かコンテナの起動で初めて止まるか、
  黙って制限なしになっていた。`cocoon gen`（`--check` も）・`cocoon gen workspace`・`cocoon lock` が
  止まり、キーと例を言う。空の `shm_size`・`stop_grace_period` は、Compose が読めない値を書かず、
  空の `memory` と同じく既定になる。設定の docs が 7 つのキーと cocoon が書く既定を載せる。
- **BREAKING**: `cocoon init` の `--devcontainer`・`--certificates`・`--image-path-fix` を、
  1 つのフラグで両方の答えを言う形に変更した。`--x`（か `--x=true`）で有効、`--x=false` で
  無効にし、書かなければ問う（`--yes` では既定）。これまで `--devcontainer=false` と
  `--image-path-fix=false` は捨てられ、有効の設定を書いていた。`--no-devcontainer`・
  `--no-certificates`・`--no-image-path-fix` は無くなり、知らないフラグとして止まる。
  `--image-path-fix=false` も `--image-path-fix` と同じく、`--image` が無いときと、補正の無い
  イメージで止まる。
- **BREAKING**: `cocoon init` と `cocoon plugin scaffold` が、問いを出すのに答えを読む端末が無いとき
  （端末がまったく無い CI や `setsid` の下、または `TERM=dumb` で入力が端末でないとき）、終了コード 2
  （今まで 1）で止まるように変更。問いのライブラリの誤りでなく、付けるフラグ（`--yes` と
  `--service-name`・`--username`、`--non-interactive` と `--name`・`--description`・`--url`）を言い、
  何も書かない。`TERM=dumb cocoon init` に答えをパイプで流し込む使い方も止まる（入力が尽きると、
  service name と user name が空の `cocoon.toml` を書いていた）。代わりに `--yes` と答えのフラグを
  付ける。端末があれば、入力をリダイレクトしても今どおり問いを出す。
- **BREAKING**: `cocoon gen`・`cocoon gen workspace`・`cocoon lock` の、設定ファイルを指すフラグの
  名前を `--workspace` から `--config` に変更した。取るパスと検査は同じで、誤りの文は `--config` と
  言う。`--workspace` は無くなり、知らないフラグとして止まる（終了コード 2）。
- **BREAKING**: 確かめて古いと分かったときの終了コードを 3 にした。`cocoon gen --check` が違う
  ファイルを見つけたとき、lock ファイルが設定ファイルと一致しないとき（`cocoon gen`・
  `cocoon gen --locked`・`cocoon lock --check`）と無いとき（`--locked`・`cocoon lock --check`）、
  `cocoon self-update --check-only` が新しいリリースを見つけたとき。これまではフラグや引数の誤りと
  同じ 2、`--check-only` は 100 だった。`--check-only` はその行を stderr に出し、`--force` を付けて
  同じリリースなら 0 で終わる。cocoon が読めない lock ファイル（壊れている、新しい cocoon が書いた）、
  版も版の調べ先も無いプラグインで止まる `cocoon gen --locked`、書き換えられない形の設定ファイルを
  断る `cocoon plugin pin --write`、消えた今のディレクトリで `--config`・`--output` を使ったときは、
  2 から 1 にした。
- **BREAKING**: cocoon がメッセージの言語を決めるときに最初に見る環境変数を `WORKSPACE_LANG` から
  `COCOON_LANG` に変更した。順は `COCOON_LANG`・`LC_ALL`・`LC_MESSAGES`・`LANG`。
  `WORKSPACE_LANG` は読まない。代わりに `COCOON_LANG` を設定する。

### 修正

- `cocoon init` が書く `cocoon.toml` の `[apt.mirror]` の注が、無い `[container].os` に合わせるよう
  言っていたのを修正。`[container].image` と言うようにした。
- 版を書かずに有効にした、最新の版を cocoon が自動で特定できないプラグイン（`aws-cli` など）について、
  `cocoon gen` の警告と `cocoon gen --locked` の誤りが `cocoon lock` を勧めていたのを修正。
  `cocoon lock` はこのプラグインを飛ばすので、警告も誤りも消えなかった。`cocoon lock` と同じく、
  `[plugins].enable` に版を書き（`"<id>=<version>"`）、`cocoon lock` を実行するよう言うようにした。

### 削除

- **BREAKING**: 前の版の設定ファイルとプラグインのために残していた受け口を削除した。
  `workspace.toml`・`.cocoon/workspace.toml` は探さない。名前を `cocoon.toml` にする。
  `[container]` の `os`・`os_version`、最上位の `[shell]`、`[plugins.versions]` は未知のキーとして、
  `[plugins.options]` の `version`・`pin` はプラグインが宣言していないキーとして `cocoon gen` が
  止まり、移し方は言わない。プラグインは `[install.extra_versions]` に `pin` を宣言でき、そこに
  宣言した `version` は `[plugins.options]` で値を書ける。`plugin.toml` の横の `install.sh` は見ない。
- **BREAKING**: catalog のどのプラグインも使わない `plugin.toml` の欄、`[install]` の `build_args` と
  `[metadata]` の `conflicts`・`default` を削除した。どれかを書いた `plugin.toml` は未知のキーとして
  断られる。プラグインどうしの衝突は見なくなった（`cocoon gen` と `cocoon lock` は、片方が
  `conflicts` でもう片方を名指す 2 つのプラグインを有効にすると止まっていた）。`cocoon plugin list` の
  DEFAULT の列、`cocoon plugin show` の `default:` の行、`cocoon plugin scaffold` の `--default` と
  それを聞く問いを削除した。install スクリプトにビルド時の値を渡すには、`[dockerfile]` の
  `pre_user_setup` に `ARG <名前>=<値>` を書く。
- **BREAKING**: 生成する `.devcontainer/.env` から `IMAGE`・`IMAGE_VERSION` を削除した。cocoon が
  生成するどのファイルも読まない（`docker-compose.yml` の build の args と `Dockerfile` の `ARG` の
  既定は、`cocoon.toml` の値を直に持つ）。自分のスクリプトで `.devcontainer/.env` から読んでいた
  値と、`[env]` の値・`[[mounts]]` の `source` に書いた `${IMAGE}`・`${IMAGE_VERSION}` は、そこから
  得られなくなる（Docker Compose は警告して空文字にする）。スクリプトでは代わりに `cocoon.toml` の
  `[container]` の `image`・`image_version` を読み、`[env]`・`[[mounts]]` には値を直に書く。反映には
  `cocoon gen` を実行する。

## [0.21.2] - 2026-12-21

### 追加

- 新しい `ast-grep` プラグイン（[ast-grep/ast-grep](https://github.com/ast-grep/ast-grep)）。
  コードを構文で検索・lint・書き換えする道具。入れるのは `ast-grep` だけで、短縮名の `sg` は
  入れない。
- `cocoon gen --check` を追加。何も書かずに `.devcontainer/` を `cocoon gen` の書く内容と比べ、
  違えば違うファイルを並べて終了コード 2 で終わる。手で直したファイルや `cocoon gen` のし忘れに
  CI で気付ける。

### 変更

- ベースイメージの一覧で、既定の `debian` を先頭に並べるよう変更。`cocoon init` の
  ベースイメージの選択はカーソルが一番上の行から始まり、`--image` のヘルプ、image の誤りの文、
  `cocoon init` が書く image のコメントも `debian` から並ぶ。
- bun・fnm・mise・proto・starship プラグインが rc に行を足すのを、その行がまだ無いときだけに
  するよう変更。`[[container.skel]]` の dotfiles に既にある行が 2 回入らなくなる。新しい
  `cocoon_rc_add` を使い、`cocoon gen` がこれを呼ぶ install スクリプトに定義を書き足すので、
  自作プラグインからも呼べる（プラグインのガイドを参照）。
- `[lockfile].name` を、`.lock` で終わる名前（大文字・小文字は問わない。`"deps.lock"`・
  `"Deps.LOCK"`）だけにするよう変更。今まで `"Cocoon.toml"`・`"WORKSPACE.toml"`・
  `"ws.code-workspace"` のような名前も通り、`cocoon lock` が lock で設定ファイル（大文字と小文字を
  区別しないファイルシステム、macOS の既定で）や `cocoon gen workspace` の書く `.code-workspace` を
  置き換えていた。`cocoon gen`・`cocoon gen --check`・`cocoon gen workspace`・`cocoon lock`・
  `cocoon lock --check` は、`.lock` で終わらない名前（`"deps.lck"`・`"lockfile"`・
  `"cocoon.lock.bak"`）で、どのホストでも止まる。`.lock` で終わる名前に変え、lock ファイルの
  名前もそれに変えるか、`cocoon lock` をやり直す。

### 修正

- `cocoon init` のシェルエイリアスバンドルの選択で、候補が 1 つも表示されなかったのを
  修正。apt カテゴリとプラグインの選択でも、末尾の候補が表示されなかった。
- `cocoon init` と `cocoon plugin scaffold` の問いが端末より少しだけ高いとき（80×24 の
  端末でのプラグインの選択など）、題の行が表示されなかったのを修正。`cocoon init` の
  複数選択でも、長い候補が次の行に折り返し、カーソルの行が画面の外に出ていた。長い候補は
  端末の端で `…` で終わり、`/` の絞り込みは候補の全文に当たる。ごく小さな端末では、今も
  問いの題や候補が隠れることがある。
- `cocoon init` のベースイメージの選択の説明文が、対応するプラグインを無効にするイメージを
  `golang` と `rust` だけと言っていたのを修正。`node` を選んでも `node` プラグインが
  無効になる。
- `cocoon gen`・`cocoon lock`・`cocoon init`・`cocoon self-update` などが、打ち方の誤り
  （知らないフラグ、値の無いフラグや型の違う値、引数の数の誤り、知らないサブコマンド）で、
  終了コード 2 でなく 1 で終わっていたのを修正。`cocoon plugin` と同じく、どのコマンドも 2 で
  終わる。
- `cocoon init` の問いを中断（Ctrl-C）すると、終了コード 2 で終わっていたのを修正。
  `cocoon plugin scaffold` と同じく 130 で終わり、どちらも中断したことを利用者の言語で出す。
- 引数の数の誤りの文が、言語によらず英語で出て、余った引数を知らないコマンドと言っていたのを
  修正（`cocoon lock x` が `unknown command "x" for "cocoon lock"` と出ていた）。英語か日本語で、
  引数を取らないことと余った引数、要る引数の数と使い方の行、または `cocoon`・`cocoon gen`・
  `cocoon plugin` では、知らないサブコマンドであることと一覧の見方を言う。
- フラグの誤りの文が、言語によらず pflag の英語で、Go の内部の文まで出ていたのを修正
  （`cocoon lock --check=maybe` が `invalid argument "maybe" for "--check" flag:
  strconv.ParseBool: parsing "maybe": invalid syntax` と出ていた）。英語か日本語で、知らない
  フラグの名前（`-check` には、- 1 本の後ろは 1 文字ずつのフラグで、長い名前は -- 2 本と
  添える）、値が要ること、true か false を取ること、またはフラグの形になっていないことを言う。
  終了コードは今までどおり 2。
- `cocoon help` に知らない話題を付けたとき（`cocoon help nope`・`cocoon help gen nope`）、
  `cocoon <コマンド> help` の後に何かを付けたとき（`cocoon gen help nope`）、`cocoon completion`
  に知らないシェルを付けたとき（`cocoon completion nope`）に、別のコマンドのヘルプを出して
  終了コード 0 で終わっていたのを修正。英語か日本語で、どの名前が知らないか余っているかを言い、
  2 で終わる。`cocoon help <コマンド>`・`cocoon <コマンド> help`・`cocoon completion`・`--help`
  は今までどおりヘルプを出す。`cocoon completion --help` には `cocoon completion [flags]` と
  `help` の行が加わる。
- `cocoon completion bash help`（`zsh`・`fish`・`powershell` も）が誤りで止まっていたのを
  修正。`cocoon lock help` と同じくヘルプを出す。
- 言語が日本語のとき、`cocoon completion bash --help`（`zsh`・`fish`・`powershell` も）の
  説明と `--no-descriptions` フラグの説明が英語のままだったのを修正。
- `--help` と `--version` が、打ち間違えたコマンド名や余分な引数を見逃していたのを修正。
  `cocoon gne --help` は `cocoon` の、`cocoon gen x --help` は `cocoon gen` のヘルプを、
  `cocoon --version x` は版を出し、どれも終了コード 0 で終わっていた。`--help`・`--version`
  を付けないとき（`cocoon gne`・`cocoon gen x`）と同じ誤りを出し、`cocoon help gne` と
  同じく終了コード 2 で終わる。引数が足りないだけなら、今までどおりヘルプを出す
  （`cocoon plugin pin go --help`）。
- `cocoon gen` が、ファイルを書く所（生成するファイルや、sudo password のときの
  `.devcontainer/.gitignore`）にディレクトリがあるときや、`.devcontainer` や `--output` の先が
  ディレクトリでないときに、rename・mkdir・read の生の誤りで、ときに `.devcontainer/` の一部を
  書いた後で止まっていたのを修正。何も書かずに、そのパスを挙げ、消してから `cocoon gen` を
  実行するよう言って止まる。文は `cocoon gen --check` と同じ。
- `cocoon gen workspace`・`cocoon plugin scaffold`・`cocoon init` と、`cocoon gen` の
  `~/.cocoon/certs` の準備が、ファイルを書く所にディレクトリが、ディレクトリを
  作る所にファイルがあるときに、rename・mkdir・lstat・read の生の誤りで、ときに一部のファイルを
  書いた後で止まっていたのを修正。何も書かずに、そのパスを挙げ、消してからそのコマンドを実行する
  よう言って止まる。`cocoon gen` が `~/.cocoon/certs` を作るディレクトリにあなたのユーザーが
  書き込めない・中に入れないときも、`.devcontainer/` を書いた後の生の `mkdir … permission denied`
  の誤りでなく、何も書かずに、そのディレクトリを挙げ、ユーザーが書き込めて中に入れるようにする
  （root の持ち物なら `sudo chown`）よう言って止まる。`.devcontainer/.env.local` がディレクトリの
  とき、`cocoon init` が入力した sudo パスワードを保存せずに終了コード 0 で終わることも
  無くなった。`cocoon gen --check` は
  今までどおりホストの `[home_files]` のパスと `~/.cocoon/certs` を見ない。
- cocoon のコマンドが読み書きするパスが、輪になったシンボリックリンク、ファイルを通るシンボリックリンク、
  壊れたシンボリックリンク、ディレクトリの所にあるファイル、あなたのユーザーが入れない・読めない
  ディレクトリ、ファイルシステムが許すより長いパス、読み取り専用のファイルシステムのとき、生の誤り
  （`layered open …`・`fsx: create temp …`・`getwd: no such file or directory`）で止まったり、
  権限を直せと言ったりしていたのを修正。どのパスがどうなっているか（リンク・ディレクトリ・ファイル）、
  そのため cocoon が何を読めない・書けないか、どう直すかを言う。今のディレクトリが消えたときは、
  そう言う。
- `cocoon gen` が、`.devcontainer/` を書いた後で、`[home_files]` に書いた `~/.ssh` のような
  ディレクトリを `rm -rf` で消せと言っていたのと、項の途中にディレクトリでない物があると
  （`.gitconfig/x` に対してファイルの `~/.gitconfig`）`.devcontainer/` を書いた後で生の
  `lstat … not a directory` の誤りで、項の途中のディレクトリにあなたのユーザーが書き込めない・
  中に入れないと（`.config/gh/hosts.yml` に対して root の持ち物の `~/.config`）生の `mkdir`・
  `open`・`lstat … permission denied` の誤りで止まっていたのを修正。`.devcontainer/` を書く前に
  止まり、`home_files.files.0` のように項を挙げる。何も書かない。ディレクトリなら、項は 1 つのファイルで、ディレクトリの共有には `[[mounts]]` を
  使うことと、Docker が作った空のディレクトリのときだけ `rmdir` で消すことを言う。途中の物
  なら、それを挙げ、何なのか（ファイル・壊れたシンボリックリンク・輪になったシンボリックリンク・
  ファイルを通るシンボリックリンク）と直し方を言うか、項を直すよう言う。書き込めない・入れない
  ディレクトリなら、それを挙げ、どちらかを言い、ユーザーが書けるか入れるようにする（root の
  持ち物なら `sudo chown`）か、項を直すよう言う。`cocoon gen --check` は今までどおり
  ホストの `[home_files]` のパスを見ない。
- `.cocoon` がディレクトリでなくファイルのとき、`cocoon init`・`cocoon gen`・`cocoon lock`・
  `cocoon plugin` の各コマンドが `.cocoon` の権限を直すよう言っていたのを修正。`.cocoon` が
  ディレクトリでないことを言い、消すか名前を変えるよう言う。
- `[home_files]` の項が別の項の下にあると（`files = [".foo", ".foo/bar"]`）、`cocoon gen`
  が `.devcontainer/` と `[home_files]` のファイルを書いた後で、生の
  `lstat … not a directory` の誤りで止まっていたのを修正。`cocoon gen`・
  `cocoon gen --check`・`cocoon gen workspace`・`cocoon lock`・`cocoon lock --check`
  は、何も書く前に両方の項を言って止まる。`docker compose up` がマウントできない、
  `[home_files]` の項の下の `[[mounts]]` の target・`[volumes]` の値・作業ディレクトリも
  同じ。ホストの `~/.foo` がディレクトリへの symlink で、今まで `cocoon gen` が通っていた
  `files = [".foo", ".foo/bar"]` も止まる。`.foo` だけを書くか、ディレクトリを
  `[[mounts]]` で共有する。大文字・小文字だけが違う項（`.foo` と `.FOO`、`.FOO/bar` と
  `.foo/BAR`）や、大文字・小文字を変えると別の項の下になる項（`.foo` と `.FOO/bar`）も、
  大文字と小文字を区別しないファイルシステム（macOS の既定）では 1 つのファイルか、一方がも
  う一方の中になるので、どのホストでも止まる。
- `[certificates]` を有効にして `[home_files]` に `.cocoon/certs` を書くと、`cocoon gen` が
  証明書のディレクトリ `~/.cocoon/certs` を消せと言っていたのを修正。そのディレクトリが
  まだ無いときは、`.devcontainer/` とそのディレクトリを書いた後で言っていた。`cocoon gen`・
  `cocoon gen --check`・`cocoon gen workspace`・`cocoon lock`・`cocoon lock --check` は、
  `[certificates]` の有無によらず、cocoon が自作プラグインと証明書を置く `~/.cocoon` の中の
  `[home_files]` の項で、何も書く前に止まる。今まで `cocoon gen` がそこに空のファイルを
  作って通していた `.cocoon/certs/x`・`.cocoon/plugins/foo`・`.cocoon/.shellrc` なども止まる
  ので、`[home_files]` から消す。`~/.cocoon/.shellrc` をコンテナと共有するなら `[[mounts]]`
  を使う。大文字・小文字だけが違う項（`.Cocoon/certs`、`.COCOON`）も、大文字と小文字を
  区別しないファイルシステム（macOS の既定）では `~/.cocoon` かその中になるので、どの
  ホストでも止まる。
- 大文字と小文字を区別しないファイルシステム（macOS の既定）のホストで、`<root>/.cocoon` に
  別の綴り（`cd .COCOON`）で入って `cocoon gen` を走らせると、`.devcontainer/` を
  `.cocoon/` の中に書いていたのを修正。`.COCOON` を根とみなしたので、Compose の
  プロジェクト名も `cocoon` になり、`<root>/.cocoon/plugins/` のプラグインも読まなかった。
  `cocoon gen`・`cocoon gen --check`・`cocoon gen workspace`・`cocoon lock`・
  `cocoon lock --check`・`cocoon init`・`cocoon plugin` の各コマンドは、そこでも
  `.cocoon` からと同じに動く。2 つの綴りが同じディレクトリを指すとき（Linux の
  シンボリックリンクなど）はどれも同じ。設定ファイルの探索は、別の綴りで辿った
  ホームディレクトリでも止まる。
- `HOME` が `/` で終わる（`HOME=/home/dev/`。`//`・`/./` も）と、設定ファイルの探索が
  ホームディレクトリで止まらなかったのを修正。その下で走らせた `cocoon gen` は、ホーム
  ディレクトリより上の `cocoon.toml` か `workspace.toml` を読み、その隣に `.devcontainer/` を
  書いていた。`cocoon gen`・`cocoon gen --check`・`cocoon gen workspace`・`cocoon lock`・
  `cocoon lock --check`・`cocoon plugin` の各コマンドは、`/` が無いときと同じくホーム
  ディレクトリで止まる。
- `cocoon gen`・`cocoon gen --check`・`cocoon lock`・`cocoon lock --check` が、何も置き換えて
  いないプラグイン（下の層に同じ id の無い自作プラグインや、`[plugins].enable` に無いプラグイン）
  にも「情報: プラグイン <id> は project によって上書きされます」（user も）と出していたのを修正。
  有効なプラグインが、下の層（組み込み、project のプラグインなら user も）にある同じ id の
  プラグインを置き換えるときだけ出す。user のプラグインで `cocoon.lock` がマシンごとに変わり
  うることを知らせる文も、自作プラグインを上書きと呼ばなくなり、`[plugins].enable` に無い
  プラグインの名を挙げなくなった。
- `cocoon gen` が、イメージの build かコンテナの起動を止めるマウントや、イメージの写しの
  置き場の中のマウントを通していたのを修正。`~/.image-sync` の中の `[[mounts]]` の target・
  `[home_files]` の項・作業ディレクトリ、コンテナの中のファイル（シェルの rc ファイル、
  `/etc/skel` がどのホームにも置く `~/.bashrc`・`~/.profile`・`~/.bash_logout`、
  `/var/run/docker.sock`）の中のマウント、rc ファイルでない `/etc/skel` が置くファイルの
  場所の `[volumes]` の値、rc ファイルや `/etc/skel` が置くファイルの場所のプラグインの
  volume・作業ディレクトリで、`cocoon gen`・`cocoon gen --check`・`cocoon gen workspace`・
  `cocoon lock`・`cocoon lock --check` が何も書く前に止まる。`[[container.skel]]` の source
  を読む `cocoon gen` と `cocoon gen --check` は、ファイルの `[[container.skel]]` の target
  と、`[[container.skel]]` のディレクトリが置くファイルでも同じく、その中のマウントと、その
  場所の `[volumes]` の値・プラグインの volume で止まる。rc ファイルや `/etc/skel` が
  置くファイルの場所の `[[mounts]]` の target・`[home_files]` の項は、ホストのファイルが
  イメージのファイルの代わりになるので今までどおり通る。5 つのコマンドは、
  `[[container.skel]]` のファイルを隠すバインドでも止まる（今までは `cocoon gen` と
  `cocoon gen --check` だけ）。シェルの rc ファイルの場所の `[volumes]` の値の誤りは、
  コンテナの起動でなくイメージの build が止まると言うようになった。rc ファイルや `/etc/skel`
  が置くファイルの中と、`~/.image-sync` とその中の `[[container.skel]]` の target でも
  止まる。`cocoon gen` と `cocoon gen --check` は、target がそのファイルかほかの項の
  ファイルのときのディレクトリの source、ほかの項のファイルの中の target、target が
  `~/.local`・`~/.cocoon`・ほかの項の source が置くディレクトリのときのファイルの source
  でも止まる。イメージの build が止まるため。`~/.local`・`~/.cocoon` のディレクトリと、rc
  ファイルや `/etc/skel` が置くファイルの場所のファイルは今までどおり通る。
- `.devcontainer`・`--output` のディレクトリ・ホームディレクトリ・古い install スクリプトを
  消す `.devcontainer/plugins` のディレクトリにあなたのユーザーが書けないとき、
  `.devcontainer/plugins` を読めないとき、`.devcontainer/.gitignore` を読めないかファイルを
  通るシンボリックリンクのとき、`cocoon gen` が `~/.cocoon/certs`・`[home_files]` のファイル・
  `.devcontainer/` の一部を書いてから止まっていたのを修正。何かを書く前に確かめ、何も書かずに
  止まる。`.devcontainer/.gitignore` や `cocoon init` が書く `.cocoon/skel` のファイルが通常の
  ファイルでない（名前付きパイプ・デバイス、またはそれへのシンボリックリンク）ときも、
  `cocoon gen`・`cocoon init` は待ち続けたり置き換えたりせずに止まる。password sudo を
  選んだ `cocoon init` は、`.devcontainer/.env.local` がファイルを通るシンボリックリンクの
  とき、「already exists」と言って進まずに、それを挙げて止まる。`--output` のパスそのものが
  誤りのときは、消せと言わず、`--output` に別のパスを渡すよう言う。
- password sudo で、イメージの build が sudo のパスワードを読む `.devcontainer/.env.local` が、
  ディレクトリ・名前付きパイプなどの通常のファイルでない物・輪になったシンボリックリンク・
  壊れたシンボリックリンク・ファイルを通るシンボリックリンク・あなたのユーザーが読めない
  ファイルのとき、`cocoon gen` が何も言わないか、無いか空だと言っていたのを修正。build が
  それを使えないことを、パスと直し方とともに警告で言う。終了コードは 0 のまま。
- `cocoon init`・`cocoon lock` が `cocoon.toml`・`.cocoon/skel` のファイル・`cocoon.lock` を
  書けないとき、生の誤り（`write …/cocoon.toml: open …: permission denied`）で、またはどの
  ファイルかを言わずに止まっていたのを修正。どのファイルか、どう直すかを言う。
- cocoon のコマンドが、誤った `cocoon.toml`・`workspace.toml`（`.cocoon/` の中も）を飛ばし
  ていたのを修正。誤りとは、プロジェクトか、設定ファイルの探索が届く上のディレクトリにある、
  ディレクトリ・壊れたシンボリックリンク・名前付きパイプ・あなたのユーザーが読めないファイ
  ル。コマンドと誤りの形によって、設定ファイルやプロジェクトのプラグインが無いと言う、名前
  付きパイプで待ち続ける、プロジェクトのプラグインなしで、または誤ったファイルを読まずに進
  む、見つけたほかの設定ファイルを使って終了コード 0 で終わる、のどれかになり、
  `cocoon init` は名前付きパイプやあなたのユーザーが読めないファイルを、すでにあるので
  `--force` で上書きするよう言い、`cocoon init` と `cocoon plugin scaffold` はそれでもファ
  イルを書いていた（`cocoon init` は壊れたシンボリックリンクの先にも）。設定ファイルを探す
  コマンドはどれも、誤った置き場を挙げ、何がどうなっているかと直し方を言い、何も書かずに終
  了コード 1 で止まる。`cocoon init` も、プロジェクトの置き場について同じようにする。
- `cocoon.lock`、`.cocoon/plugins`・`~/.cocoon/plugins` の `plugin.toml`・install スクリプ
  トが名前付きパイプのとき、cocoon のコマンドが待ち続けていたのを修正。それを挙げ、通常の
  ファイルでないと言い、終了コード 1 で止まる。`cocoon plugin list` は、あなたのユーザーが
  読めない `plugin.toml` と同じく、そのプラグインを読み込めない物として出す。
- `--workspace` が、あなたのユーザーが読める設定ファイルでないパスを受けていたのを修正。ディ
  レクトリと読めないファイルは終了コード 1 で止まり、何も無いパス・壊れたシンボリックリン
  ク・ファイルを通るパスは生の `stat` の誤りで止まり、書き手のいない名前付きパイプは待ち続
  け、パイプとプロセス置換（`--workspace <(…)`、パイプをつないだ `--workspace /dev/stdin`）
  は設定ファイルとして読んでいた。`--workspace` はあなたのユーザーが読める通常のファイルだ
  けを受け（ファイルをつないだ `/dev/stdin` は今までどおり読む）、ほかは終了コード 2 で、
  パスと何がどうなっているかを挙げ、別のパスを渡すよう言う。
- イメージの build があなたのシステムの見るとおりには写せない `[[container.skel]]` の
  `source` を `cocoon gen` が通していたのを修正。無い・壊れたシンボリックリンク・輪になっ
  たシンボリックリンク・イメージの build があなたのシステムと違う所へたどるシンボリックリ
  ンク（絶対パス、build context の上へ出る、名前の後に `..` がある。イメージの build は
  build context を `/` として読むため）を通る・あなたのユーザーが読めない（中のファイルや
  ディレクトリも）`source` で、イメージの build が止まるか、あなたのシステムが見る物とは別
  のファイルを写すか、読めないファイルを空のファイルとして写していた。`source` のディレク
  トリにあなたのユーザーが入れず、その中にマウントがあるときは、`cocoon gen` と
  `cocoon gen --check` が生の `lstat` の誤りで止まっていた。どちらも何かを書く前に止まり、
  項（`container.skel.0.source`）とパスを挙げて直し方を言う。`cocoon gen --output` では、
  イメージの build と同じく、`source` を出力先のディレクトリ（build context）から読む。
- あなたのユーザーが読めない・入れない `~/.cocoon/certs` を `cocoon gen` が通していたのを
  修正。入れないとイメージの build が止まり、読めないと証明書が何も言わずに入らなかった。
  何かを書く前に止まり、直し方を言う。
- 壊れたシンボリックリンク・輪になったシンボリックリンク・ファイルを通るシンボリックリンク
  の `[home_files]` のファイルを `cocoon gen` が通していたのを修正。`docker compose up` が
  `bind source path does not exist` で止まっていた。何かを書く前に止まり、項を挙げる。ファ
  イルやディレクトリへ届くシンボリックリンクは、あなたのユーザーがたどれないものも含めて今
  までどおり通る。
- `cocoon init` が、`cocoon.toml` を書けないとき（プロジェクトのディレクトリが書き込めない、
  `--force` で `cocoon.toml` が読み取り専用）、`.cocoon/skel/npmrc` を書いてから止まってい
  たのを修正。先に `cocoon.toml` を確かめ、何も書かずに止まる。

## [0.21.1] - 2026-12-18

### 削除

- **BREAKING**: GitHub Pages のミラー（`https://sukekyo26.github.io/cocoon/`）と、
  `install.sh` の `COCOON_PAGES_BASE` を削除。cocoon の配布元は GitHub Releases だけに
  なる。この URL か変数を使っているなら、README の 1 つ目の方法でインストールする。
  `cocoon` プラグインも GitHub Releases から取るようになる。有効にしているなら、cocoon を
  上げて `cocoon gen` を実行する（`cocoon.lock` があるなら、先に `cocoon lock`）。
  古い cocoon が作った、このプラグインを入れる Dockerfile は、ミラーが消えるとビルド
  できなくなる。

## [0.21.0] - 2026-12-18

### 追加

- `[workspace]` に `plugin_scripts` を追加。既定の `"files"` は、プラグインの install
  スクリプトを `.devcontainer/plugins/` に書く。`"inline"` は Dockerfile の中に書く。

### 変更

- **BREAKING**: `cocoon gen` が、有効なプラグインの install スクリプトを Dockerfile に
  入れず、`.devcontainer/plugins/<id>/` に書くよう変更。差分で、イメージの変更と
  スクリプトの変更が分かれる。`cocoon gen` を実行し、`.devcontainer/` をコミットして
  いるなら `plugins/` もコミットする。このディレクトリが無いと Dockerfile はビルド
  できないので、`.gitignore` や `.dockerignore` で除かない。無効にしたプラグインの
  スクリプトは `cocoon gen` が消す。次のビルドで、プラグインを入れ直す。
  1 枚の Dockerfile のままがよければ、`[workspace]` に `plugin_scripts = "inline"` と書く。

- プラグインの install スクリプトの走らせ方を変更。標準入力は空になり、`$0` は
  スクリプトのパスになる。今までは、標準入力を読むコマンドがスクリプトの残りを
  読み込んでしまい、残りが実行されなかった。`COCOON_PLUGIN_EOF` だけの行も
  書ける（`plugin_scripts = "inline"` のときを除く）。

## [0.20.5] - 2026-12-17

### 追加

- `[container]` の `group_add` に `device:<パス>` の書き方を追加。`devices` で渡した
  デバイス（例: `device:/dev/kvm`）の GID をコンテナの起動時に調べ、ユーザーをその
  グループに入れる。ホストの GID を `cocoon.toml` に書かずに済む。名前と数字の書き方は
  今までどおり。既にあるコンテナでは、`cocoon gen` の後に `manage.sh build`、
  `manage.sh up` の順に実行する。

- `[lockfile]` に `min_release_age_days` を追加。`min_release_age_days = 7` と書くと、
  `cocoon lock` は、公開から 7 日以上経った中でいちばん新しい版を `"latest"` として選ぶ。
  乗っ取られて公開されたばかりの版が lock に入らない。条件に合う版が無い、または公開日が
  分からないとき、初めての lock は止まり、`--upgrade` は lock 済みの版を残して警告する。
  手で書いた版の公開日は見ない。自作のプラグインの公開日は、`plugin.toml` の
  `[version.source.releases]` に書いた取り先から読む。latest の種類が `json-list` なら、
  `date_field` に書いた欄から読む。`[version.source.releases]` を書いた `plugin.toml` は
  古い cocoon では拒否される。

- `plugin.toml` の latest の種類に `json-list` を追加。`json-list` の checksum の一覧から
  最新の版を探す。使った `plugin.toml` は古い cocoon では拒否される。

### 変更

- **BREAKING**: `cocoon lock` が、今まで飛ばしていた `latest` の `android-studio` と
  `flutter` を記録するよう変更。これらが無い `cocoon.lock` では `cocoon gen` が止まるので、
  `cocoon lock` を 1 回実行する。`cocoon lock --upgrade` でも最新に上がる。リリースの
  一覧につながらないときは、飛ばさずに `cocoon lock` が止まる。

- `android-studio` プラグインが、最新の版と SHA-256 を、Google のダウンロードページでなく
  JetBrains が公開しているリリースの一覧から取るよう変更。古い版を pin
  しても、lock なしのビルドが止まらなくなる。新しい版が一覧に載るまで数時間かかり、
  それまでにその版を pin するなら `checksum_amd64` が要る。`jq` も入るようになる。

- `cocoon lock` が上流への問い合わせに失敗したときの誤りを、次に何をすればよいかを
  言う文に変更。日本語でも出る。上流に無い版なら `[plugins].enable` の版を確かめる。
  GitHub の API の 403・429 なら、回数の上限の可能性があるので、`GITHUB_TOKEN` を
  設定するか時間を置く。`GITHUB_TOKEN` が無効なら、直すか外す。今までは HTTP の状態
  だけで、同じ URL が 2 回以上出ていた。止まる条件と exit code は変わらない。

- `cocoon lock` が上流から版や checksum を取れないときの誤りを、上流なしで lock
  するために `[plugins].enable` と `[plugins.options]` に書くものを示す文に変更。
  それでは lock できないとき、例えば `installer` の方法の `rtk` と `copilot-cli` では
  示さない。この 2 つで上流に無い版を書いたときの誤りは、checksum を書くよう言わなくなる。

- `bun`・`mise`・`opentofu`・`proto`・`uv` の新しい pin が GitHub のリリースに無いとき、
  `cocoon lock` が止まるよう変更。今までは書き間違えた版が lock に入り、イメージの
  ビルドで失敗していた。GitHub に尋ねられないときは、今までどおり lock し、警告を出す。
  latest の種類が `github-release` で checksum の種類が `none` の自作のプラグインも同じ。
  版によって GitHub にリリースが無いなら、`plugin.toml` から `[version.source]` を外す。

## [0.20.4] - 2026-12-17

### 追加

- `cocoon lock` が `aws-sam-cli`・`codex`・`fnm`・`shellcheck`・`shfmt` の SHA-256 も
  記録するよう追加。lock があれば、ビルドはこれらを検証する。値は GitHub の API から取る。
  1 時間 60 回の上限に当たるときは `GITHUB_TOKEN` を設定する。

- `cocoon lock --download` を追加。GitHub に SHA-256 の無いファイル（2025 年 6 月より前に
  上げたもの）を落とし、計算して記録する。付けない `cocoon lock` はファイルを落とさず、
  そういう版も lock し、検証なしのままであることと `--download` で落とす大きさを警告する。
  `cocoon.lock` は 2 つの場合を `checksum_computed` と `checksum_unavailable` に記す。

- `cocoon lock --download` が、版を pin した `android-sdk` の SHA-256 も記録するよう追加。
  Google はこのファイルの SHA-256 を公開していないので、付けない `cocoon lock` では警告を
  出して検証なしのままにする。`latest` では、今までどおり lock されない。

- `cocoon lock` が、版を pin した `android-studio`・`flutter`・`zig` の SHA-256 も記録する
  よう追加。値は JetBrains・Flutter・Zig が公開しているリリースの一覧から取る。
  `android-studio` の pin は、新しいリリースが出た後もビルドできる。一覧に無い版では
  `cocoon lock` が止まる。`latest` では、今までどおり lock されない。

- `plugin.toml` の checksum の種類に `github-asset` を追加。checksum のファイルを付けずに
  GitHub でリリースされるプラグイン向け。使った `plugin.toml` は古い cocoon では拒否される。

- `plugin.toml` の checksum の種類に `download` を追加。上流が SHA-256 を公開していない
  ファイル向けで、`cocoon lock --download` が `asset_url` から落として計算する。checksum を
  取る source では `[version.source.latest]` を省けるようになった。どちらかを使った
  `plugin.toml` は古い cocoon では拒否される。

- `plugin.toml` の checksum の種類に `json-list` を追加。リリースと SHA-256 の一覧を
  1 つの JSON で公開している上流向け。使った `plugin.toml` は古い cocoon では拒否される。

### 変更

- **BREAKING**: `cocoon.lock` を `lock_version = 2` に変更。この版が書いた lock は前の
  cocoon では読めないので、チームで cocoon をそろえて上げる。`lock_version = 1` の lock は
  この版でも読め、`cocoon lock` を実行すると 2 に書き直される。

- **BREAKING**: `android-sdk`・`android-studio`・`aws-sam-cli`・`codex`・`flutter`・`fnm`・
  `shellcheck`・`shfmt`・`zig` が checksum 無しで入っている `cocoon.lock` で、
  `cocoon gen` が止まるよう変更。`cocoon lock` を 1 回実行する。lock 済みの版は
  変わらない。

- **BREAKING**: checksum を記録できない 2 種類の `zig` の pin で、`cocoon lock` が
  止まるよう変更。
  - `zig=master`（毎日変わるビルド）：`zig` か `zig=latest` と書く。同じビルドが入る。
  - Zig 0.5.0 以前（arm64 のビルドが無い）：0.6.0 以降にするか、`[plugins.options]` に
    `checksum_amd64` と `checksum_arm64` を書く。

- `[plugins.options]` の `checksum_amd64`・`checksum_arm64` を、`cocoon lock` が checksum を
  記録するプラグインでも受け付けるよう変更。今までは誤りだった。手書きの値が
  `cocoon.lock` の値より優先される。

- 生成する `docker-compose.yml` で、プラグインのボリュームをボリューム名の順に
  並べるよう変更。プラグインを有効・無効にしても、ほかのボリュームの行は動かない。
  次の `cocoon gen` で一度だけ行の順が変わり、その後の `docker compose up` で
  一度だけコンテナが作り直される。ボリュームの名前・マウント先・中身は変わらないが、
  ボリュームとホストのマウントの外に置いたファイルは、古いコンテナと一緒に消える。

- 生成する `Dockerfile` で、プラグインの apt パッケージを名前順に並べるよう変更。
  プラグインを有効・無効にしたり、順を入れ替えたりしても、ほかのパッケージの行は
  動かない。次の `cocoon gen` で行の順が変わると、その後のビルドで、イメージが
  この層から一度だけ作り直しになる。プラグインのパッケージは変わらず、
  `[apt].packages` は書いた順のまま。
  - 自作のプラグインの 1 つがパッケージ（`jq`）を、別の 1 つが同じパッケージの古い版
    （`jq=<版>`）を宣言していると、今まで通ったビルドが `apt-get install` で止まる
    ことがある。今までは `enable` の順しだいで、apt が版の指定を黙って無視していた。
    両方で同じ書き方にする。

- `cocoon plugin list` と `cocoon plugin show` に出る `google-chrome` プラグインの
  説明を、GUI のブラウザとしても使えると分かる文に変更。今まではヘッドレスの
  テスト用とだけ書いていた。

### 修正

- `docker_socket = true` のコンテナが、ホストの docker グループの GID が変わった後
  （Docker の入れ直しなど）の再起動で、`groupadd: group 'docker-host' already exists` と
  出て起動しなかったのを修正。コンテナの中で `id` に出るグループの名前は、
  `docker-host` から、GID の入った `host-989` のような形に変わる。`cocoon gen` の後、
  `manage.sh build`、`manage.sh up` の順に実行すると反映される。

## [0.20.3] - 2026-12-16

### 変更

- **BREAKING**: `.devcontainer/manage.sh` が、コマンドの受けない引数があると、Docker に
  触らずに止まる（exit 2）よう変更。`cocoon gen` を実行し直すと反映される。
  - 余った引数は、今まで無視されていた。`clean containers volumes` はコンテナだけを
    消し、`rebuild now` は `rebuild` として動いていた。コマンドと対象は 1 回に 1 つずつ
    書く。`exec` は今までどおり、全部をコンテナへ渡す。
  - 空の対象は、今までボリュームも含めて全部消していた（`X` が未設定の
    `clean "$X"` など）。全部消すなら `clean` か `clean all` と書く。

- **BREAKING**: `cocoon gen`・`cocoon gen workspace`・`cocoon lock` が、今の IANA
  タイムゾーンの名前でない `[locale].timezone` を拒むよう変更。無い名前
  （`Asia/Tokio`・`asia/tokyo`）、古い名前（`Japan`・`US/Pacific`）、`TZ` のほかの形
  （`JST-9`・`:Asia/Tokyo`・絶対パス）が当たる。今まではどんな値も通り、コンテナの
  時刻が黙って UTC になることがあった。古い名前は一部のイメージでだけ効いていた。
  `Asia/Tokyo` のような今の名前を書く。古い名前なら、誤りの文が今の名前を言う。
  `${TZ}` のように `$` を含む値と空の値は、今までどおり使える。

- **BREAKING**: `cocoon lock`（`--upgrade` も）が、次の 2 つの `cocoon.lock` で止まり、
  ファイルをそのまま残すよう変更。今までは「破損」と言って置き換えていた。
  - 読み取りの権限が無いなど、読めない lock（exit 1）。権限を直すか、消して
    `cocoon lock` を実行する。
  - 新しい cocoon が書いた lock（exit 2）。cocoon を更新する。

- **BREAKING**: ワークスペースか `[home_files]` のファイルがホストに無いとき、
  `docker compose up` が `bind source path does not exist` で止まるよう変更。今までは
  Docker がそこに空のディレクトリを作り、それを使ってコンテナを起動していた。
  `cocoon gen` を実行し直すと反映される。止まるのは次の 2 つの場合：
  - cocoon のコンテナの中（`docker_socket = true`）から起動したプロジェクトのパスが、
    ホストと違うとき。今まではワークスペースが空だった。ホストから起動するか、
    2 つのパスを同じにする。`manage.sh up` と `manage.sh rebuild` は、コンテナの中で
    失敗するとそう知らせる。
  - `[home_files]` のファイルがホストに無いとき。ホストで `cocoon gen` を実行するか、
    `touch` でファイルを作る。

  前の起動で出来た空のディレクトリはホストに残り、その間は起動が止まらない。空である
  ことを確かめて `rmdir` で消す。

- **BREAKING**: `cocoon gen`・`cocoon gen workspace`・`cocoon lock` が、`plugin.toml` の
  `name` に改行・タブなどの制御文字があるプロジェクトかユーザーのプラグインを拒むよう
  変更。今までは、改行があると、名前の残りが生成した Dockerfile の独立した行になって
  いた。名前は、空白を使って 1 行で書く。`cocoon plugin scaffold` も、タブなどのある
  `--name` を同じように拒む。

### 修正

- プロジェクトかユーザーのプラグインを読み込めないときの文を修正：
  - `cocoon plugin show` と `cocoon plugin pin` は、直す `plugin.toml` を
    `<id>/plugin.toml` でなく、`cocoon gen` と同じくディスク上のパスで言う。
    `[plugins].enable` から id を外すようにとは言わなくなった。
  - `plugin.toml` かそのディレクトリを（権限などで）読めないとき、この 2 つと
    `cocoon gen`・`cocoon lock` は、どのファイルかと、次に何をするかを言う。
  - `cocoon plugin list` は、そのプラグインを利用者の言語の 1 行で示し、理由は
    `cocoon plugin show <id>` で見るよう案内する。今までは、複数行の誤りで表が
    崩れていた。

- プロジェクトかユーザーのプラグインの `description` か `url` に改行・タブなどの制御
  文字があると、`cocoon plugin list` の表が崩れていたのを修正。どのプラグインも 1 行に
  収め、その文字は空白にして出す。

- `cocoon.lock` が理由で止まるときの文を修正：
  - cocoon 0.20.1 以前が書いた lock で、`cocoon gen` と `cocoon lock --check` が
    「プラグインの checksum の取り先が変わった」と言わなくなった。取り先の記録が
    無いか、今の宣言と違うと言う。
  - version が空など、lock が破損している理由も、日本語の環境では日本語で出る。
  - lock を読めないとき、`cocoon gen` と `cocoon lock --check` も、次にすることを
    利用者の言語で言う。

- `android-sdk` のように、どのアーキテクチャでも同じファイルをダウンロードする
  プラグインの `[plugins.options]` に、違う `checksum_amd64` と `checksum_arm64` を
  書いても、`cocoon lock`・`cocoon lock --check`・`cocoon gen workspace` が通っていた
  のを修正。前から止まっていた `cocoon gen` と同じく止まり、どれも項目の場所
  （`plugins.options.<id>.checksum_arm64`）を利用者の言語で言う。片方だけを残すか、
  両方に同じ値を書く。

- プラグインが `[metadata].arches` から外したアーキテクチャの checksum を、
  `cocoon lock` が `cocoon.lock` に残していたのを修正。残っている lock でも、
  `cocoon lock --check` は今までどおり通る。

- 7 つのプラグインが、要る apt パッケージを自分で入れていなかったのを修正。
  `[apt].packages` にそのパッケージが無く、ほかの何も入れないときにだけ起きていた。
  `cocoon init` が既定で選ぶパッケージには全部入るので、既定のままなら起きない。
  今は各プラグインが自分で入れる。
  - `aws-cli`・`aws-sam-cli`（`unzip`）、`nerd-fonts`・`zig`（`xz-utils`）:
    イメージのビルドが失敗していた。
  - `rust`（`gcc`・`libc6-dev`）: `cargo build` が
    ``linker `cc` not found`` で失敗していた。
  - `mise`（`libatomic1`）: 最新の LTS を含む Node.js 25 以降のインストールが
    失敗していた。
  - `lazygit`（`git`）: `lazygit` が起動しなかった。

## [0.20.2] - 2026-12-16

### 追加

- `fnm` プラグイン（[Schniz/fnm](https://github.com/Schniz/fnm)、Node.js の
  バージョン切り替え）を追加。コンテナの中で `fnm install` と `fnm use` を使い、
  `.nvmrc` か `.node-version` のあるディレクトリに移ると、版が自動で切り替わる。
  入れた版はボリュームに置き、コンテナを作り直しても残る。スクリプトなど rc
  ファイルを読まないシェルは、fnm の default の版を使う。ただし
  `image = "node"` では、イメージの Node.js が先に見つかる。`node` プラグインも
  有効なときは、fnm の Node.js が先に見つかる。

### 変更

- **BREAKING**: ディレクトリの直下（`cocoon.toml` か `workspace.toml`）と `.cocoon/` の両方に
  設定ファイルがあるときは止まるよう変更。`cocoon gen`・`cocoon lock`・
  `cocoon plugin` の各コマンドは両方のファイルを示して exit 1 で終わり、何も書かない。
  今までは直下の方が黙って使われていた。`--workspace` で片方を指せば今までどおり動く。
  `cocoon init` も `.cocoon/cocoon.toml` と `.cocoon/workspace.toml` を既存の設定として
  扱う：`--force` 無しでは断り、`--force` ではそのファイルを書き直し、両方にあるときは
  `--force` の有無に関わらず同じく止まる。`.cocoon` という名前のディレクトリで実行すると、
  その親のプロジェクトとして確かめて書く。

- **BREAKING**: `cocoon.toml`・`plugin.toml`・`cocoon.lock` で、文書の名前と
  大文字・小文字だけが違う表・キーの名前（`[CONTAINER]`・`Image`・`[install.ENV]`）を
  拒むよう変更。今までは小文字の名前として読まれ、そうした 2 つの表は 1 つに混ざって
  後の値が黙って勝っていた。これらのファイルを読むすべてのコマンドと、書き込む前の
  `cocoon plugin pin --write` が、未知の欄として止まり、使うべき綴りを示す。
  `[env]`・`[volumes]` の中など、利用者が名前を決めるキーは大文字・小文字を保つ。

- `cocoon gen` が読めない設定ファイル（未知のテーブルとキー、型の誤った値、
  廃止した最上位の `[shell]` と `[plugins.versions]`、TOML として読めない文）では、
  `cocoon plugin pin --write` も gen と同じく止まるよう変更。gen と同じ誤りを出して
  exit 1 で終わり、ファイルは変えない。今までは最初の 3 つでファイルを書き換え、
  `[plugins.versions]` と TOML として読めない文では独自の誤りを exit 2 で出していた。
  空の `username` のように gen の検査が断る値は今までどおり通すので、誤った pin は
  `--write` で直せる。

- **BREAKING**: 生成物が別の意味に読むか、そのまま書けない設定の値で、`cocoon gen` が
  項目を名指して止まるよう変更:
  - `[[container.skel]]` の `source`・`target` で、英数字と `.`・`_`・`+`・`-` の
    ほかの文字を含む段と、`.` の段。Dockerfile の `COPY` が `$` を展開し、
    ワイルドカード（`*`・`?`）を照合するので、別のファイルが黙って写ることがあった。
    `@`・`,`・`=`・`%`・`#`・`!`・`&`・`(`・途中の `~`・非 ASCII の文字を含む名前も
    拒む。そういうファイルを配るには、ディレクトリに入れてそのディレクトリを
    `source` に書く。中の名前は検査されない。
  - `[home_files].files` の項の `.` の段（`a/./b`）。
  - `.` で始まる `[volumes]` のキー（Docker Compose が volume でなくホストの
    パス `.devcontainer/<キー>` をマウントしていた）と、空白・`:`・`$` を含む
    キー。サイドカーの `volumes` のキーの同じ文字も。
  - `[[mounts]]`・サイドカーの `mounts` の `source` の、`${…}` の外の `:`
    （Docker Compose が残りをコンテナのパスと読んでいた）と、`/`・`.`・`~`・`$` の
    どれでも始まらない `source`（Docker Compose が volume の名前と読んでいた）。

- `[home_files].files` の項と `[workspace].dir` で `+` を使えるように変更。
  `[volumes]`・`[[mounts]]` のコンテナのパスと同じ。

- **BREAKING**: `[env]`・`[container.env]`・`[container.shell.env]`・プラグインの
  `[install.env]` で、`COMPOSE_*` の名前と `CONTAINER_SERVICE_NAME`、
  （もう断っていた `[container.env]`・`[install.env]` のほかでも）`HOME`・`USER`・`USERNAME`・
  `COCOON_*` を拒むよう変更。どれもコンテナの環境に入り、そこで走る
  `docker compose` はどれも `COMPOSE_*` をプロジェクトの `.env` より先に読む。
  `COMPOSE_PROJECT_NAME` を書くと、コンテナの中で起動した別の cocoon プロジェクトが
  このコンテナのプロジェクト名になり、その `manage.sh clean` がこのコンテナを
  止めて消していた。`[env]` の `COCOON_USER` ではコンテナが起動しなかった。
  `COMPOSE_*` を 1 つのコマンドにだけ渡すときは、コマンドの前に付ける。
  サイドカーの `[services.<name>.env]` は変わらない。プラグインの
  `[install].build_args` と `[install.extra_versions]` の env の名前も、cocoon が
  決めるほかの名前と同じく `CONTAINER_SERVICE_NAME` を拒む。

- **BREAKING**: `[env]`・`[container.env]`・プラグインの `[install.env]` で `TZ`・`LANG`・
  `LANGUAGE`・`LC_*` を、`[env]` で `PATH` を拒むよう変更。`[locale]` を書いていると、
  これらはそれを黙って上書きするか、書いても効かなかった。`[env]` の `PATH` はイメージの `PATH` を
  置き換え、プラグインのツールが見つからないか、コンテナが起動しなかった。時刻と
  言語は `[locale]` に、`PATH` は `[container.env]` に `PATH = "$PATH:<dir>"` と書く。
  `[container.shell.env]` には今までどおりどれも書け、自分のシェルだけに効く。
  `LC_ALL = "C"` のように `[locale]` に書けない値もそこに書く。`[env]` の `TZ` が
  `[locale].timezone` と違うときの警告は、誤りになったので無くなった。

- **BREAKING**: `[volumes]` の値を、ホームより下（`/home/${USERNAME}/…`）で、ほかの
  ボリュームの中でないディレクトリだけにするよう変更。`cocoon gen`・
  `cocoon gen workspace`・`cocoon lock`・`cocoon lock --check` が、次の値でその項を
  名指して止まる:
  - ホームより下でない値（ホームそのもの・`/home`・`/etc`・`/var/lib/docker`・
    `/opt/data` など）。Docker は名前付きボリュームが空のときだけイメージの中身を
    写すので、最初の起動の後は、作り直したイメージの中身がボリュームの所に届かなかった
    （ホームの中ではシェルの rc・`[[container.skel]]` のファイル・`~/.local` と
    プラグインのディレクトリの更新、ホームの外ではパッケージ・apt の記録・cocoon の
    設定）。ホームの外の場所は `[[mounts]]` の bind mount で残してください。
  - cocoon のボリューム（`~/.local`・`~/.cocoon`）か有効なプラグインのボリューム
    （starship なら `~/.config/foo`）の中、`~/.image-sync` の中、シェルの rc
    ファイル。ボリュームの中はもう残るので、項を消すか `/home/${USERNAME}/.my-tool`
    のように外に書く。

  `~/.local`・`~/.cocoon`・`~/.image-sync`・ワークスペースそのものでは `cocoon gen`
  だけが止まっていたが、ほかの 3 つのコマンドも止まる。

- **BREAKING**: サイドカーの `ports` を `[ports].forward` と同じ決まり（短い形の
  文字列か、`target`・`published`・`host_ip`・`protocol`・`mode` の表）にするよう変更。
  今まで通っていた整数（`6379`）・Compose の変数（`"${PORT}:6379"`）・
  `"127.0.0.1::6379"` では、`cocoon gen` が項目を名指して止まる。それぞれ `"6379"` か
  `{ target = 6379 }`、ポートの番号そのもの、
  `{ target = 6379, host_ip = "127.0.0.1" }` と書く。文字列でも文字列の配列でもない
  `command` と、`healthcheck` の TOML の日付・時刻でも止まる。

- マウントとボリュームがぶつかるとき、`cocoon gen` と同じく `cocoon gen workspace`・
  `cocoon lock`・`cocoon lock --check` も止まるよう変更。今までは次を通していた:
  - `[[mounts]]` の target・`[home_files]` の項・ワークスペースが、ほかのマウント
    （`[container].docker_socket` を含む）と同じ場所か、`~/.local`・`~/.cocoon`・
    `~/.image-sync` にある。
  - 生成する compose の 2 つのボリュームのキーか Docker のボリュームの名前が同じ
    （`[volumes]` のキーが `local`・`cocoon`・プラグインのボリューム・サイドカーの
    `<サイドカー名>_<キー>` と同じなど）。
  - プラグインのボリュームが `~/.local`・`~/.cocoon`・`~/.image-sync` にある。

- **BREAKING**: プロジェクトかユーザーのプラグインの層にプラグインのディレクトリで
  ない物があると、黙って無視せずに止まるよう変更。plugin id の名前のファイル・切れたシンボリックリンク・
  ファイルへのリンク（`.cocoon/plugins/go`、`~/.cocoon/plugins/go`）があると、
  `cocoon gen`・`cocoon lock`・`cocoon plugin show`・`pin` がその場所と直し方を言って
  止まり、`cocoon plugin list` はその id の行に理由を出す。これまでは同じ id の
  組み込みかユーザーのプラグインが何も言わずに使われていた。`.cocoon/plugins`・
  `~/.cocoon/plugins`（または親の `.cocoon`）がファイル・切れたシンボリックリンク・
  読めないとき、またはそこまでの親のディレクトリ（`$HOME` など）の中を見られないときも、
  層が無いことにせず、これらのコマンドが直す場所を言って止まる。`.DS_Store`・
  `README.md`・`.git` ディレクトリなど plugin id でない名前は無視し、`.git`
  ディレクトリが `cocoon plugin list` に出たり、`cocoon gen` で
  「プラグイン .git は user によって上書きされます」と出たりしなくなった。

- **BREAKING**: `[plugins].enable` に無い id の `[plugins.methods]`・`[plugins.options]`
  のキーで、`cocoon gen`・`cocoon lock`・`cocoon lock --check` が止まるよう変更。項目
  （`plugins.methods.<id>`・`plugins.options.<id>`）を名指す同じ文を、使っている言語で
  出す。前は `[plugins.methods]` を何も言わずに通し、`[plugins.options]` だけが
  `cocoon gen` でだけ、英語の文で止まっていた。

- **BREAKING**: `cocoon.lock` の各エントリに、checksum をどこから取ったか
  （`checksum_source_hash`）を記録するよう変更。v0.20.1 までの cocoon が書いた、取って
  きた checksum を持つ lock にはこの記録が無いので、`cocoon gen`・
  `cocoon gen --locked`・`cocoon lock --check` が exit 2 で止まる。`cocoon lock` を 1 度
  走らせる。前の版の cocoon は新しい lock を拒む。今までは、プラグインが今宣言する所
  （`[version.source.checksum]` か `[version.source.arch]` が変わった、または checksum
  を取らなくなった）と違う所から取った checksum の lock を通して古い checksum を
  Dockerfile に入れ、`cocoon lock` もそれを残していた。今は止まり、`cocoon lock` が
  lock 済みの版で checksum を取り直す。

- `~/.cocoon/plugins/` の上書きのせいで `cocoon.lock` が一致しなくなり
  `cocoon gen`・`cocoon gen --locked`・`cocoon lock --check` が止まるとき、
  また `cocoon lock` がそのプラグインをスキップするとき、その上書きを名指すよう
  変更。user 層はコミットされないので、上書きがあるとコミットした lock がほかの
  マシンで古くなることがある。lock を共有するには `.cocoon/plugins/` に移す。

### 修正

- `.cocoon/` に置いた設定ファイル（`.cocoon/cocoon.toml` か `.cocoon/workspace.toml`）
  から、同じファイルをプロジェクトルートに置いたときとまったく同じものを生成するよう修正。
  今までは `.devcontainer/` と `.code-workspace` が `.cocoon/` に書かれ、マウントは
  `.cocoon/` だけ、Compose のプロジェクト名は Docker Compose が断る `.cocoon`、
  プロジェクトのプラグインは `.cocoon/.cocoon/plugins/` から探し、skel と相対パスは
  `.cocoon/` から読んでいた。`cocoon.lock` は設定ファイルの隣のまま。`.cocoon/` の中で
  走らせた `cocoon init` も、skel のファイルと `.env.local` をプロジェクトルートの下に書く。

- `cocoon plugin pin --write` が、シンボリックリンクの設定ファイルを通常の
  ファイルに置き換え、リンク先に pin を書かずにいたのを修正。リンク先の
  ファイルを書き換え、リンクは残す。リンク先のディレクトリに書けないときは
  exit 1 で止まり、何も変えない。

- 設定ファイル・`plugin.toml`・`cocoon.lock` を読めないときの誤りが、日本語の
  環境でも英語で出ていたのを修正。未知のキーやテーブル、大文字・小文字の誤り、
  構文の誤り、`[plugins.versions]` と最上位の `[shell]` の移し替えの案内を、
  同じ行の窓のまま日本語で出す。`cocoon plugin pin --write` の
  `[plugins.versions]` の案内も `cocoon gen` と同じ文にした。

- `docs/configuration.ja.md` と `cocoon init` が書く `cocoon.toml` の `[services.<name>]`
  の例を修正。サイドカーの変数を無いキー `environment` で書いていたため、写すと
  `cocoon gen` が止まっていた。キーは `env`。

- 有効なプラグインが受け取らない `[plugins]` の設定を、`cocoon lock`・`cocoon lock --check`
  が通し、`cocoon gen` は項目を名指さない英語だけの文で止まっていた不具合を修正。
  プラグインが宣言していない `[plugins.methods]` の method、宣言していない
  `[plugins.options]` のキーや単一値のキーへの配列、そのプラグインでは使えない
  手書きの checksum、version_capable でないプラグインの pin や `[plugins.options]`
  の表で、`cocoon gen`・`cocoon gen workspace`・`cocoon lock`・`cocoon lock --check`
  が項目（`plugins.methods.<id>`・`plugins.options.<id>.<key>`・`plugins.enable.<番号>`）
  とプラグインが宣言しているものを言う同じ文で、使っている言語で止まる。前は
  `cocoon lock` が宣言の無い `[plugins.options]` のキーを lock に記録し、lock があると `cocoon gen`・`cocoon lock --check` はキーを名指さずに
  lock が古いと言っていた（exit 2）。今は exit 1 で止まる。

- `cocoon gen` と `cocoon init` が `s` のような 1 文字の `[container] service_name`
  を通し、Docker Compose が `container_name` として断っていたのを修正。どちらも
  何も書かずに止まり、`service_name` の誤りの文は使える名前（英小文字で始まる
  2 文字以上）を言う。サイドカーの名前（`[services.<name>]`）は 1 文字でも使える。

- `cocoon gen` が、Docker Compose の断るディレクトリ名（`my.app`・`my app`・
  `café` のような `.`・空白・ASCII 以外の文字を含む名前）をそのまま
  `.devcontainer/.env` の `COMPOSE_PROJECT_NAME` に書き、`docker compose` と
  `manage.sh` が `invalid project name` で止まっていたのを修正。名前は、
  Docker Compose がディレクトリ名から名前を作るときと同じく、小文字にし、
  `a-z`・`0-9`・`_`・`-` のほかの文字と頭の `-`・`_` を落として作る
  （`my.app` は `myapp`）。今まで動いていた名前は変わらない。何も残らない
  とき（日本語だけの名前、`...` など）は、`cocoon gen` が何も書かずに止まり、
  ディレクトリ名を変えるよう伝える。

- 生成する docker-compose.yml の最上位の volumes がぶつかっても `cocoon gen` が通して
  いた不具合を修正。`[volumes]` のキーやプラグインのボリュームがサイドカーの
  `<サイドカー名>_<キー>` と同じとき（サイドカー同士、`a` の `b_c` と `a_b` の `c` も）は
  同じキーが 2 つになり docker compose がファイルを読めず、サイドカーのボリュームの
  Docker の名前が本体のものと同じとき（`service_name = "app"` で、サイドカー `app_db` の
  `a` と `[volumes]` の `db_a`）は黙って 1 つのボリュームを共有していた。`cocoon gen` が
  その項ともう一方のボリュームを名指して止まる。cocoon が自分で使う `[volumes]` のキー
  （`local`・`cocoon`）、プラグインのボリュームと同じ `[volumes]` のキー、同じボリューム名の
  2 つのプラグイン、`~/.local`・`~/.cocoon`・`~/.image-sync` に置くボリュームの誤りも、
  項を名指して利用者の言語で出る。プラグインのボリュームと同じ場所の `[volumes]` の項は、
  キーがそのプラグインかほかの有効なプラグインのボリューム名と同じでも、警告して
  プラグインのボリュームにまとめる（`aws-cli` と `gcloud` を有効にした `[volumes] aws =
  "/home/${USERNAME}/.gcloud"` など）。これまでは誤りだった。

- サイドカーの配列の `command` と表の `ports` が、`docker-compose.yml` に 1 つの
  文字列（`"[redis-server --appendonly yes]"`・`"map[target:80]"`）で出る不具合を
  修正。配列の `command` は YAML の列に、表の port は long syntax の写像になる。

- シェルが `COMPOSE_PROJECT_NAME` を export していると、`.devcontainer/manage.sh`
  が別のプロジェクトを扱っていたのを修正。確かめの文はこのプロジェクトの名前を
  出しながら、`clean` がそのプロジェクトのコンテナを消していた。どのコマンドも
  `.devcontainer/.env` のプロジェクト名を `docker compose -p` に渡し、その名前が
  無い・2 回ある・compose のプロジェクト名の形でない（引用符・コメント・CRLF 付き）
  ときは Docker を呼ぶ前に止まる。`cocoon gen` で書き直す。

- シェルが `COMPOSE_PROJECT_NAME` を export していると、cocoon が打つよう案内する
  コマンドが別のプロジェクトを起動・ビルドしていたのを修正。docker compose は
  シェルの名前を `.devcontainer/.env` より先に取る。`.devcontainer/manage.sh` に
  `up`（コンテナを起動する。いつもバックグラウンド）と `build`（キャッシュを使って
  イメージをビルドする）を足し、ほかのコマンドと同じく `.env` のプロジェクト名を
  渡す。`cocoon init` と `cocoon gen` の次の手順、README、生成する Dockerfile の
  `USERNAME` の検査、`cocoon init` が書く `[volumes]` のコメントは、
  `docker compose` でなく `manage.sh up`・`manage.sh build`・
  `manage.sh clean volumes` を案内する。VS Code の「Reopen in Container」も
  自分の環境の `COMPOSE_PROJECT_NAME` を先に使い、cocoon からは変えられないので、
  避け方を README に書いた。

- `cocoon gen`・`cocoon init`・`cocoon gen workspace` の次の手順が、今いる
  ディレクトリからは打てないパスを案内していたのを修正。`cocoon gen` は、下の
  ディレクトリから走らせたときも、`--output`・`--workspace` を付けたときも、いつも
  `.devcontainer/docker-compose.yml` と `./.devcontainer/manage.sh` を出していた。
  `code <パス>` は、空白を含むパスを引用符で囲まずに出していた。今は書いたファイル
  そのもののパスを、今いるディレクトリの中なら `./` で始まる形、外なら絶対パスで出し、
  必要なときはシェル用の引用符で囲む。

- `[[container.skel]]` のファイルが名前付きボリューム（`[volumes]` の項、starship の
  `~/.config` のようなプラグインのボリューム、`~/.cocoon`）の中に入っても、`cocoon gen`
  が何も言わなかった不具合を修正。ボリュームがファイルを受け取るのは最初の起動だけ
  なので、ファイルを変えて作り直しても届かなかった。`cocoon gen` がその項とボリュームを
  名指して警告する。`~/.local` と、イメージから写し直すプラグインのボリュームは警告しない。

- `[[mounts]]` の `target` がプラグインの `refresh_volumes` の場所（bun なら
  `~/.bun`）のとき、image-sync の写しがホストのファイルを上書きしていたのを修正。
  そこはバインドがプラグインのボリュームの代わりになるので、写しはそこを飛ばし、
  イメージにあるそのプラグインのファイルがコンテナに無いことを `cocoon gen` が
  警告する。ホストのディレクトリに置くか、target を変える。

- `~/.config` がボリューム（`starship`・`github-cli`・`android-studio` のプラグイン、
  または `[volumes]` の項）のとき、fish に作り直したイメージのシェルの設定
  （`[container.shell]` の aliases・env とプラグインの rc の行）が届かず、最初の
  イメージが書いたままになる不具合を修正。cocoon は fish の rc を、どのボリュームの
  外にもある `~/.cocoonrc.fish` に書き、`/etc/fish/config.fish` がユーザーのときに
  それを読む。`~/.config` のボリュームが既にあるコンテナでは、fish は新しい rc の後に
  前のイメージの `~/.config/fish/config.fish` も読み、古い値が勝つので、そのファイルを
  消してください。

- `username` をベースイメージの uid 1000 のアカウントと同じ名前にすると
  (ubuntu:24.04 の `ubuntu`、node のイメージの `node`)、イメージのビルドが
  `groupadd: group 'ubuntu' already exists` で失敗していたのを修正。その
  アカウントとホームを先に消し、ほかの名前と同じに `[[container.skel]]` の
  ファイルからホームを作る。イメージが別の id で使う名前
  (`root`・`daemon`・`users`) では、別の `username` を選ぶよう言ってビルドが止まる。

- `image = "ubuntu"` で、ほかのパッケージがタイムゾーンのデータを連れてこないとき、
  `[locale].timezone` が警告も無く効かず、コンテナの時刻が UTC のままになる不具合を修正。
  `cocoon init` が既定で選ぶパッケージでは、22.04 で起きていた（24.04 と 26.04 では
  それらがデータを連れてくる）。cocoon がどのイメージにも `tzdata` を入れるので、
  `[container.shell.env]` の `TZ` も効く。入っていなかった ubuntu のイメージは約
  2.4 MiB（22.04 は 6.7 MiB）増える。`[apt].packages` に `tzdata` を書いていると
  `cocoon gen` が重複を警告するので、消してください。`cocoon init` が書くコメントも、
  `timezone` の既定はホスト準拠だと言わなくなった。省くとイメージの既定（ふつう UTC）になる。

- `node` プラグインが、起動しない Node.js を入れることがあったのを修正
  （`libatomic.so.1: cannot open shared object file`）。最新の LTS を含む
  Node.js 25 以降で、ベースイメージにもほかのパッケージ（`build-essential` など）
  にも `libatomic1` が無いときに起きていた。`cocoon init` が既定で選ぶパッケージには
  `build-essential` があるので、既定のままなら起きない。今はプラグインが自分で
  `libatomic1` を入れ、入れた `node` が起動しなければイメージのビルドが止まる。

- `rtk` プラグインの `binary` の method が、rtk 1.0.0 以降（`latest` を含む）で
  `~/.local/bin` に `rtk` と並べて `LICENSE`・`LICENSE-ENGINE` を置いていたのを
  修正。今は `rtk` だけを展開する。前に置かれたファイルは `~/.local` のボリュームに
  残るので、消してよい。

- `rtk` プラグインが amd64 で 0.23.0 より前の版のとき、rtk が出していないファイルを
  ダウンロードしようとして失敗していたのを修正（rtk の amd64 の静的ビルドは 0.23.0
  から）。`installer`・`binary` のどちらの method も、arm64 の 1.2.0 より前の版と同じく、
  ダウンロードの前に止まり `rtk=0.23.0` 以降を求める。

## [0.20.1] - 2026-12-14

### 追加

- `plugin.toml` に `[install].refresh_volumes` を追加。プラグインはツールを置く
  `[install].volumes` の項を挙げ、コンテナはイメージが変わった後の最初の起動で、
  イメージのファイルをそのボリュームへ写す。ボリュームに自分で足したファイルは残る。
  [`docs/plugins.ja.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/plugins.ja.md) を参照。

- `plugin.toml` に `[metadata].arches` を追加。一部のアーキテクチャにだけ入る
  プラグインはそれを挙げ (`arches = ["amd64"]`)、`cocoon gen` と `cocoon lock` は
  そのアーキテクチャの checksum だけを求める。書かなければ、今までどおり `amd64` と
  `arm64` の両方に対応する。`arches` にアーキテクチャを足すと、`cocoon lock` は欠けた
  checksum を lock 済みの版で取り、それまで `cocoon lock --check` は lock が古いと報告する。
  [`docs/plugins.ja.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/plugins.ja.md) を参照。

- `plugin.toml` に `[version].upstream_checksum` を追加。`cocoon lock` が checksum を記録
  できないが、install スクリプトが上流の公開する checksum でダウンロードを検証し、取れなければ
  失敗するプラグインは `upstream_checksum = true` を書く。`cocoon gen` は検証なしの警告の
  代わりに情報を 1 行出す。`cocoon plugin scaffold` は binary と archive の雛形でこれを書く。
  設定した `plugin.toml` は古い cocoon では拒否される。[`docs/plugins.ja.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/plugins.ja.md) を参照。

- `plugin.toml` に `[version].shared_checksum` を追加。install スクリプトがどのアーキテクチャ
  でも同じファイルを落とすプラグインは `shared_checksum = true` を書き、`cocoon gen` は
  その 1 つの checksum を両方のアーキテクチャに渡す。`android-sdk` と `nerd-fonts` が書く。
  このプラグインに違う 2 つの checksum を書くと `cocoon gen` は止まる。`verify = "pgp"`・
  `version_capable = true` でないとき・`[version.source]` が `${arch}` を使うときは拒否する。
  [`docs/plugins.ja.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/plugins.ja.md) を参照。

- `cocoon.toml` に `[container.env]` を追加。イメージに Dockerfile の `ENV` として書く
  環境変数で、非対話のシェル・`docker exec`・root にも見える
  (`[container.shell.env]` はシェルの rc ファイルにしか届かない)。ビルドで展開できない値
  (`$HOME`・`$USER`・`$(cmd)`・`~`) と、`$PATH` を含まない `PATH` は案内付きで拒否する。
  [`docs/configuration.ja.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.ja.md#containerenv) を参照。

### 変更

- **BREAKING**: `cocoon gen` が `cocoon.toml` のコンテナのパスを 1 つの決まりで検査するように変更。
  `[volumes]` の値、`[[mounts]].target`、サイドカーの `volumes` の値と `mounts` の target は、
  絶対パスで、各段は `[A-Za-z0-9._+-]` と `${USERNAME}` プレースホルダだけ、空の段・`.`・`..`
  の段は不可（末尾の `/` 1 つは可）。これまで通っていた次の値は、キーと値を示して
  `cocoon gen` が止まる：`[volumes]` の値の相対パス・空白・`;`・`$`・`:`・引用符
  （生成される `RUN` の行や compose の volume 指定を変えていた）、どれかの `.`・`..` の段、
  これらを含むサイドカーのパス。行き先のパスをそのまま書く（例 `/home/${USERNAME}/.cache`）。
  `[[mounts]].target` に `+` を使えるようになった。
  自作のプラグインでは、`[install].volumes` の項は `/home/${USERNAME}/<名前>`（`<名前>` は
  `[A-Za-z0-9._-]` で `.` 以外の文字を含む）にする（`[install].path` の決まりは変わらず、これらと共通になった）。
  [`docs/configuration.ja.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.ja.md#volumes) を参照。

- `~/.local` にイメージのファイルを届ける方法を変更。コンテナは、起動のたびではなく、
  イメージが変わった後の最初の起動だけ `~/.local` のボリュームへ写すので、
  そこで変えたファイル (自分で更新したツールなど) が、起動し直すだけでは戻らなくなった。
  写しに失敗すると、これまではコンテナが起動しなかったが、`docker logs` に次にすることを
  添えた警告を出して起動するようにした。
- `cocoon init` と `cocoon plugin scaffold` の対話の入力を、Charm のライブラリ
  (huh・Bubble Tea・Bubbles・Lip Gloss) の v2 に変更。端末に背景色を問い合わせなくなり、
  いつも明るい背景向けの色で描くので、暗い背景の端末では題や選んだ行の色が変わる。
  `cocoon plugin scaffold` の確認の Yes/No のボタンは左に寄る。
  `NO_COLOR` のときは色だけを消し、太字と反転は残る。`TERM=dumb` の 1 行ずつの入力では、
  `NO_COLOR` を付けても題に色のエスケープが残るようになった。

- **BREAKING**: `[plugins].enable` にどのレイヤーでも解決できないプラグインがあるとき、
  `cocoon gen` と `cocoon lock` が警告でなく誤りで止まり、何も書かないように変更。今まで
  そのプラグインの無いイメージを作っていた設定は失敗する。プロジェクト
  (`.cocoon/plugins/<id>/`)・ユーザー (`~/.cocoon/plugins/<id>/`)・組み込みのどれにも無い id
  では、`cocoon plugin list` で綴りを確かめるか、自作のプラグインをそのどちらかに置くか、
  `[plugins].enable` から外すよう言う。版を付けた (`"<id>=<version>"`) ときや `cocoon.lock` に
  項があるときも、「有効なプラグインでない」と言っていた誤りの代わりに同じ誤りを出す。
  `plugin.toml` の無いプロジェクトかユーザーのディレクトリは名指しし、同じ id のユーザーか
  組み込みのプラグインを隠しているときはそう言う。

- **BREAKING**: `cocoon.lock` が設定ファイルと一致しないとき、`cocoon gen` が lock に記録した版・
  checksum・`[plugins.options]` の値で作らず、止まって何も書かないように変更。`cocoon lock --check`
  と同じ検査で、前回の `cocoon lock` の後にバージョン pin・`[plugins].enable` へのプラグインの
  追加と削除・`[plugins.options]` の値を変えたときに当たる。`cocoon gen`・`cocoon gen --locked`・
  `cocoon lock --check` は、壊れた lock でも、同じ文・終了コード 2 で止まる。`cocoon lock` を
  走らせてから `cocoon gen` する。`cocoon gen --locked` は、`cocoon.lock` が無く lock できる
  プラグインがあるときにも止まる。`cocoon gen workspace` は lock を読まなくなった。
  `cocoon plugin pin --write` は、プロジェクトに lock があれば続けて `cocoon lock` を走らせるよう言う。

- **BREAKING**: プラグインの `plugin.toml` の `[install.env]`・`[install].build_args`・
  `[install.extra_versions].<key>.env` で、`HOME`・`USER`・`USERNAME` と `COCOON_*` の名前を
  拒むように変更。`[container.env]` と同じく、これらは cocoon かコンテナのユーザーが決める。
  エラーはプラグインのファイルとキーを示す。変数を別の名前にする。

- **BREAKING**: プラグインの `plugin.toml` の `[install].build_args`・
  `[install.extra_versions].<key>.env` で、`TAR_OPTIONS` を拒むように変更。cocoon が
  すべての install RUN でこれを設定するため。変数を別の名前にする。

- **BREAKING**: プラグインが `PATH` に足す方法を変更。プラグインは新しい `[install].path` に
  ディレクトリを並べ、置く場所は cocoon が決める。`[install.env]` の `PATH` は拒み、
  代わりに書く行を、そのプラグインのファイルの名前と一緒に示す。移すときは、今の値を `:` で
  切って `$PATH` を除き、変数を書き下す (`$GOPATH/bin` は `/home/${USERNAME}/go/bin`。
  使える変数は `${USERNAME}` だけ)。後ろに足していたディレクトリ (`"$PATH:/x"`) も、
  対話シェルでは前に置かれる。ビルド中の install スクリプトは、今までどおり前に入った
  プラグインのツールを名前で呼べる。ログインシェルの rc ファイルに `PATH` の行を書く
  プラグインは無くなった。[`docs/plugins.ja.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/plugins.ja.md#path-に入るプラグインのディレクトリ) を参照。

- プラグインのディレクトリが `PATH` に入る位置を変更。イメージの `PATH` では、システムの
  ディレクトリの後ろに足す。前に置くのは、対話シェル (VS Code の端末、`bash -i`)、bash と sh の
  ログインシェル (`bash -lc`)、fish (`fish -c` も) にした。
  イメージに同じ名前のコマンドがあると、`bash -c`・`sh -c`・`docker exec`・zsh の `-c` と `-lc`・
  `[dockerfile].post_plugins` では、イメージのものが走るようになった。たとえば、言語の
  イメージの `node` や `python` が proto・mise・uv で入れたものより、apt の `java`・`git`・
  `cmake` が mise や proto のものより先になる。そのコマンドは、対話シェルかログインシェル
  (`bash -lc`) から実行するか、フルパスで呼ぶか、`[container.env]` でディレクトリを前に
  足す (root についての注意は [`docs/configuration.ja.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.ja.md#containerenv) を参照)。

- `[dockerfile]` のフラグメントで置いた `USER`・`SHELL` が、そのフラグメン
  トの中だけに効くように変更。cocoon は `pre_user_setup` の後に `USER root` と
  `SHELL ["/bin/sh", "-c"]` を、`post_plugins` の後に
  `SHELL ["/bin/sh", "-c"]` を置き直します。`pre_user_setup` で置いた `SHELL`
  は `post_plugins` に効かなくなるので、要るなら `post_plugins` にも書いてく
  ださい。`HOME`・`USERNAME` を (`ENV`・`ARG` で) 置くフラグメントは、フラグメ
  ントの名前を言う文でビルドを止めるようになりました。フラグメントで `FROM` に
  より段を始めることは支えていません。
  [`docs/configuration.ja.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.ja.md#dockerfile) を参照。

- **BREAKING**: `android-studio` プラグインを、ダウンロードを検証できなければ、検証なしで
  入れる代わりにビルドを止めるよう変更。`checksum_amd64` が無いとき、install ステップは
  https://developer.android.com/studio の表から SHA-256 を取るが、表は現行リリースしか
  載せない。そのため古いリリースへの pin や、表を読めないときの pin なしのビルドは、
  ダウンロードの前に失敗するようになった。古い pin のままビルドするには
  `[plugins.options].android-studio` に `checksum_amd64` を設定する。値はエラーが示す
  `curl … | sha256sum` で得られるが、これは今サーバーが返したファイルのハッシュで、上流が
  公開した値と照らしたものではない。後のビルドでファイルが変わったことに気付けるだけである。
  checksum は版を pin してから設定する (pin なしでは次のリリースで合わなくなる)。

- `android-sdk` プラグインを、arm64 で pin が無いとき、ダウンロードの前に止めて pin を
  求めるよう変更。最新の command-line tools の `sdkmanager` は x86-64 のバイナリ
  `bin/android` を動かすため、arm64 には入らない。`[plugins].enable` で Java だけの
  リリース (例 `"android-sdk=14742923"`、20.0) を pin する。pin したリリースが arm64 で
  `sdkmanager` で失敗し、`bin/android` を含むときは、エラーがそのことを言うようになった。

- **BREAKING**: `rtk` プラグインを、arm64 でも amd64 と同じ静的リンク (musl) のビルドを
  入れるよう変更。これまで入れていた glibc のビルドは glibc 2.39 が要るため、Debian 12 と
  Ubuntu 22.04 では動かなかった。rtk が arm64 の静的リンクのビルドを出すのは 1.2.0 からなので、
  arm64 で 1.2.0 より前の版は、`installer`・`binary` のどちらの method でもダウンロードの
  前にビルドを止めるようになった。リリースに checksum を記録するファイルが無いため、
  `cocoon lock` もそのような pin ではホストによらず止まる。`cocoon.lock` は arm64 に静的
  リンクのビルドの checksum を記録するようになった。この変更より前に書いた lock では
  `binary` の method が arm64 で checksum の不一致で止まり、`rtk` や `rtk=latest` に
  1.2.0 より前の版を記録した lock では上のとおりビルドが止まる。どちらも、`cocoon.lock` の
  rtk の `[[plugins]]` を消して `cocoon lock` を実行する。`[plugins.options].rtk` に
  `checksum_arm64` を設定しているなら、静的リンクのビルドの値に替える。

- **BREAKING**: `node` プラグインが、npm のグローバルの入れ先を、イメージの `ENV` の
  `NPM_CONFIG_PREFIX` でなく、コンテナのユーザーの `~/.npmrc`
  (`prefix=${HOME}/.npm-global`) で決めるよう変更。root にもその `ENV` が見えたので、root の
  `npm install -g` がユーザーの `~/.npm-global` に root の持ち物を書いていた。root の
  `npm install -g` は `/usr/local/node` に入るようになった。イメージに `NPM_CONFIG_PREFIX` は
  無くなる。`[home_files]` でホストの `~/.npmrc` を共有していると、イメージのファイルが隠れ、
  ホストのファイルに `prefix=` の行を足すまで、ユーザーの `npm install -g` は `EACCES` で
  失敗する。[`docs/configuration.ja.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.ja.md#言語イメージ向け-path-自動設定) を参照。

### 削除

- **BREAKING**: `deno` プラグインとベースイメージ `denoland/deno` を削除。`image = "denoland/deno"` は
  `cocoon gen` と `cocoon init --image` で誤りになる。`[plugins].enable` に `deno` を残すと
  `cocoon gen` と `cocoon lock` が誤りで止まるので、消すか、cocoon v0.20.0 の
  `internal/plugin/catalog/deno/` を `~/.cocoon/plugins/deno/` か `.cocoon/plugins/deno/` に
  写し（[`docs/plugins.ja.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/plugins.ja.md)）、別のベースイメージと一緒に使う。

### 修正

- シンボリックリンクで置いた project・user のプラグインのディレクトリ
  （ディレクトリを指す `.cocoon/plugins/<id>`・`~/.cocoon/plugins/<id>`）を、
  `cocoon gen`・`cocoon lock`・`cocoon plugin list`／`show`／`pin` がその層の
  プラグインとして読むよう修正。今までは飛ばされ、同じ id の組み込みが黙って使われていた。
  `plugin.toml` の無いディレクトリへの `cocoon plugin show`・`pin`・`list` は、
  `cocoon gen` と同じく、そのディレクトリと次の手を言うようになった。

- project か user のプラグインの `plugin.toml` のエラーが、`<id>/plugin.toml` としか言わない
  不具合を修正。直す必要のある `.cocoon/plugins/` か `~/.cocoon/plugins/` のファイルを示す。

- `plugin.toml` と `cocoon.toml` の検証のエラーが、項目の名前を 2 回言う不具合を修正。
  `install.volumes: volumes に重複したエントリが含まれています` は
  `install.volumes: 重複したエントリが含まれています` に、
  `ports.forward.0.target: target は整数である必要があります` は
  `ports.forward.0.target: 整数である必要があります` になった。

- プラグインの `[install.env]` をインライン (`env = { … }`)・ドット付きのキー (`env.X = …`)・
  見出しの後ろにコメントを付けた `[install.env]` で書くと、Dockerfile に `ENV` の行が出ない
  不具合を修正。TOML のどの書き方でも、同じ `ENV` の行が書いた順で出る。`[install.env]` と
  `[install.ENV]` の両方に書くなど、同じキーを 2 度書くと、`cocoon gen` はそのキーを挙げて止まる。

- `[plugins]`・`[plugins.methods]` をインラインの表やドット付きのキーで書いたとき、
  見出しに空白や引用があるとき、`enable` の配列にコメント・`'リテラル'`・
  `"""複数行"""` の文字列があるときに、`cocoon plugin pin --write` が成功を報告しながら、
  読めない、または有効になるプラグインが変わった `cocoon.toml` を書いていたのを修正。
  pin した要素と `[plugins.methods]` のキーだけを置換・追加し、コメントと並びは残し、
  書く前に結果を読み直す。書き換えられない形、`enable` に 2 回ある id、TOML として
  読めないファイルは、行と書き直す形を言って止め、ファイルは変えない。
  [`docs/commands.ja.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/commands.ja.md) を参照。

- 同じコンテナのパスへの 2 つのマウント（`[[mounts]]`・`[home_files]`・`[volumes]`・
  作業ディレクトリ・Docker のソケット・cocoon 自身の `~/.local`・`~/.cocoon`）の片方を
  Docker Compose が黙って捨てること、またバインドマウントが `[[container.skel]]` の
  ファイル（`cocoon init` が `node` 向けに書く `~/.npmrc` など）を隠すことを、
  `cocoon gen` が見逃していたのを修正。どちらも 2 つの項を挙げて止め、バインドが
  シェルの rc ファイルを隠すときは警告する。プラグインの volume と同じパスの
  `[[mounts]]` の項は、その volume の代わりになる。

- ホームの下のマウント先 (`[[mounts]]` の target・`[home_files]` のファイル・`cocoon init` の
  `~/workspace` のような入れ子のワークスペース・ユーザー名を直に書いた `[volumes]` のパス) までの
  途中のディレクトリを Docker が root の物で作り、コンテナが uid 1000 のままのときやユーザーで
  起動したときに、ユーザーが書けなかった不具合を修正。イメージがユーザーの物として作る。
  イメージを作り直すと直る。

- cocoon コンテナの中で別の cocoon プロジェクトを `docker compose up` すると、
  `container_name` とボリューム名に外側のコンテナの service 名が入り、
  コンテナ名の衝突で起動できない不具合を修正。生成する `docker-compose.yml` は、
  `${CONTAINER_SERVICE_NAME}` でなく service 名そのものを書く。
  コンテナの中の環境変数と `.devcontainer/.env` は変わらない。`cocoon gen` で反映される。

- ホストのシェルが `USERNAME`・`IMAGE`・`IMAGE_VERSION` を持っていると、
  生成した `docker-compose.yml` で
  `cocoon.toml` の値より優先される不具合を修正。対象は build args、ワークスペースのマウント、
  `working_dir`、`${USERNAME}` で書いたコンテナの中のパス (プラグインのボリューム、`[volumes]`、
  `[[mounts]].target`、`[home_files]`、サイドカーのボリュームとマウント先)。
  生成物はこれらを値そのもので書く。ホスト側の値 (`source`・`[env]`・サイドカーのほかの項目) は
  今までどおり Docker Compose が補間し、プロジェクト名も `COMPOSE_PROJECT_NAME` に従う。
  `.devcontainer/.env` は変わらない。`cocoon gen` で反映される。

- **セキュリティ**: プラグインが root で `/usr/local`・`/opt` に展開したファイル (`node`・
  `helm`・`just`・`opentofu` などの tarball のインストール) が tarball の持ち主 (uid 1000 や
  1001) のまま残り、コンテナのユーザーが root の `PATH` にあるコマンドを書き換えられた
  不具合を修正。install RUN は `TAR_OPTIONS=--no-same-owner` で走る。既にあるイメージは
  作り直すと直る。

- 言語イメージの user-local の PATH 自動設定で入れたツール (`npm install -g`・
  `pip install --user`・`go install`・`cargo install`) が、
  対話シェルでしか見つからない不具合を修正。`cocoon init` は `[container.env]` にも、
  bin ディレクトリをイメージの `PATH` の後ろに足す行を書くようにした。スクリプト・
  `bash -c`・`postCreateCommand`・`docker exec` でも見つかる。対話シェルでは今までどおり
  bin ディレクトリが先頭に来る。既存の `cocoon.toml` に当てるには、イメージに合う 1 行を
  `[container.env]` に足す (`node` なら `PATH = "$PATH:/home/${USERNAME}/.npm-global/bin"`。
  [`docs/configuration.ja.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.ja.md#言語イメージ向け-path-自動設定) の表を参照)。
  `[container.shell.env]` はそのまま残す。

- `cocoon init` の PATH 自動設定を入れた `node` イメージで、対話シェルの外 (スクリプト・
  `bash -c`・`docker exec`) の `npm install -g` が `EACCES` で失敗する不具合を修正。
  `cocoon init` は `.cocoon/skel/npmrc` と、npm の入れ先をユーザーの `~/.npmrc` に置く
  `[[container.skel]]` の項を書くようにし、`[container.shell.env]` に `NPM_CONFIG_PREFIX` を
  書かなくなった。`--force` はこのファイルも上書きする。既にある `cocoon.toml` では、
  `cocoon init --force` をやり直すか、項を足す。`[container.shell.env]` に残った
  `NPM_CONFIG_PREFIX` に害は無い。

- `cocoon init` の PATH 自動設定を入れた `golang`・`rust` イメージで、
  `go install`・`cargo install` がユーザーのボリュームに入らない不具合を
  修正。`go install` はイメージの `/go/bin` に、対話シェルの外の `cargo install` は
  `/usr/local/cargo/bin` に入り、どちらもコンテナを作り直すと消えていた。
  `cocoon init` は `[container.env]` に `GOPATH`・`CARGO_INSTALL_ROOT` を
  ユーザーのホームの下のディレクトリで書き、
  どのシェルからもそこに入るようにし、`[container.shell.env]` に `CARGO_INSTALL_ROOT` を
  書かなくなった。これらは root にも見え、root で入れると root の物が残り、ユーザーの次の
  install が失敗することがある ([`docs/configuration.ja.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.ja.md#言語イメージ向け-path-自動設定) を参照)。
  既にある `cocoon.toml` では、`cocoon init --force` をやり直すか、行を足す。

- root が、ユーザーの書けるプラグインのディレクトリを、システムのディレクトリより先に探す
  不具合を修正。プラグインを有効にすると、素の `docker exec` と root の `bash -c` は
  `~/.local/bin`・`~/.cargo/bin` などを `/usr/bin` より先に探したので、コンテナのユーザーが
  そこに置いたファイルが、root にとってシステムのコマンドの代わりに走りえた。

- イメージの `PATH` に、同じプラグインのディレクトリが何度も入る不具合を修正
  (`uv`・`mise`・`rtk` で `~/.local/bin` が 3 回)。

- Debian 系のイメージのログインシェルで、プラグインの `PATH` が消える不具合を修正。
  Debian の `/etc/profile` が `PATH` を作り直すため、`bash -lc` と `sh -lc` が `bun`・`proto`・`go`
  を見つけなかった。イメージに `/etc/profile.d/cocoon-path.sh` を置き、コンテナのユーザーには、
  イメージの `PATH` のうち足りないディレクトリを戻す (root はそのまま)。
  ログインシェルが zsh か fish のときは、`su - <user>` でも戻す (zsh と fish は `/etc/profile` を
  読まないので、それぞれのログインの設定ファイルから同じファイルを読む)。対話シェルの `PATH` に
  プラグインのディレクトリが 2 回入ることもなくなった。

- `mise use` で入れたツールが、対話シェルの外で見つからない不具合を修正。`bash -c`・
  `bash -lc`・`docker exec` でも、mise の shims から見つかる。

- 生成した Dockerfile が、ログインシェルの rc ファイルに同じ設定を 2 回書く不具合を修正。
  `bun` と `uv` のインストーラーが rc ファイルに PATH の行を書かないようにし、
  `rust` プラグインは `. "$HOME/.cargo/env"` の行を rustup に任せて 2 つ目を書かないようにした。
  bash 補完の節は、`~/.bashrc` がまだ bash-completion を読み込んでいないときだけ足す
  (Debian と Ubuntu の既定の `.bashrc` は読み込んでいる)。

- `su - <user>` と `sudo -i -u <user>` で、`PATH` のほかのコンテナの環境変数 (ロケール、
  `COCOON_*`、mise の `MISE_DATA_DIR` などプラグインの `[install.env]`、`[container.env]`、
  `[env]`) が消える不具合を修正。エントリポイントが起動のたびに、`docker exec` が見るのと同じ環境を
  `/run/cocoon/` (生成する Compose のファイルでは tmpfs) に書き残し (読めるのはコンテナのユーザーだけ)、
  ユーザーのログインシェル (bash・zsh・fish) が、`~/.profile` や rc ファイルより前に、そこから値を入れる
  (PAM が入れる Ubuntu の `LANG` も上書きする)。root のログインシェルには入れない。
  [`docs/configuration.ja.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.ja.md#containerenv) を参照。

- `[dockerfile].pre_user_setup` が、uid 1000 のユーザーの無いイメージで
  `pipefail` 付きの `SHELL` (例: `SHELL ["/bin/bash", "-o", "pipefail", "-c"]`)
  を置くか、root 以外の `USER` を置くと、イメージのビルドが落ちていたのを修正。

- `[dockerfile].pre_user_setup` がユーザーのホームの下に何かを作ると
  (例: `RUN mkdir -p /home/dev/.local/share`)、イメージのビルドが
  `Permission denied` で落ちていたのを修正。useradd がそのホームを root の物のまま、
  `/etc/skel` のファイルも写さずに残していました。今はイメージが、足りない skel の
  ファイルを写し、ホームの下の全部をユーザーに渡します。フラグメントが書いたファイルは
  そのまま残ります。ホームがシンボリックリンクのときは、文でビルドを止めます。

- `cocoon.toml` で `bun`・`proto`・`nerd-fonts` の版を変えてイメージを作り直しても、
  古い版のまま残る不具合を修正。名前付きボリュームが新しいファイルを隠し、
  ボリュームを消すまで届かなかった。作り直した後の最初の起動で、
  `manage.sh clean volumes` をしなくても新しい版が届く。

- `~/.local` (とプラグインが `[install].refresh_volumes` に挙げたボリューム) へイメージの
  ファイルを写すとき、その下のマウント (`[[mounts]]` の bind mount (ホストのディレクトリ)、
  `[home_files]` のファイル、`[volumes]` のボリューム) の中にも書いていた不具合を修正。
  UID/GID の再マッピングが無いと、Docker がマウント先の親ディレクトリを root の持ち物で
  作ったときに、写しが失敗してもいた。写しはボリュームの下のマウントを
  すべてそのままにするので、作り直した後も、そのようなボリュームにイメージの新しいファイルは
  入らない。マウント先の親ディレクトリはユーザーの持ち物になる。

- `[dockerfile].post_plugins` の root の段や root で入れるプラグインが `~/.local`
  (とプラグインが `[install].refresh_volumes` に挙げたボリューム) の中に作った
  ディレクトリが root の持ち物のままで、ユーザーが書けなかった不具合を修正。
  ビルドが、写しを取る前にこれらのディレクトリの中のファイルとディレクトリをすべてユーザーの
  持ち物にするので、そこに root で作ったものはユーザーの持ち物になり、そのファイルの
  setuid・setgid のビットと file capability は落ちる。UID/GID の再マッピングが無いとき
  (ホストの UID が 1000)、この形で、この変更の前に作ったボリュームは、作り直した後の起動の
  たびに警告が出るので、`.devcontainer/manage.sh clean volumes` で作り直す
  (このプロジェクトのボリュームのデータは消える)。

- 固定したプラグインに `checksum_amd64` / `checksum_arm64` の片方だけを設定すると、
  `cocoon gen` が「検証なしでダウンロードする」と警告する不具合を修正。警告は checksum の
  欠けたアーキテクチャを名指しする (「arm64 向けにビルドする場合 … checksum_arm64 を
  設定」) ようになり、amd64 にだけ入る `android-studio` と `flutter` では `checksum_arm64` を
  求めなくなった。どのアーキテクチャでも同じファイルを落とす `android-sdk` と `nerd-fonts` は、
  1 つの checksum で両方を検証するので警告しなくなった。`~/.cocoon/plugins/` や `.cocoon/plugins/` に写した組み込みプラグインは、
  その `plugin.toml` に `arches` を足すまで、前の警告のまま。

- checksum なしで固定した `flutter`・`zig`・`android-studio` や、`cocoon plugin scaffold` で
  作ったプラグインについて、`cocoon gen` が「検証なしでダウンロードする」と警告する不具合を
  修正。これらの install ステップは、リリースについて上流が公開する checksum で検証する。
  `cocoon gen` は代わりに情報を 1 行出す (`情報: 'flutter' は "3.44.1" へ pin されていますが
  checksum が記録されていません。amd64 向けにビルドする場合、install ステップはこのリリース
  について upstream が公開する checksum でダウンロードを検証し、…`)。scaffold で作った
  プラグインは、その `plugin.toml` に `upstream_checksum = true` を足すまで前の警告のまま。

- `android-sdk` プラグインが `latest` で
  `failed to resolve latest commandline-tools BUILD_NUMBER` と出てビルドに失敗する
  不具合を修正。ダウンロードページがビルド番号を出さなくなったため、install ステップは
  SDK リポジトリの XML (`repository2-3.xml`) から読むようになった。最新の command-line
  tools (24.0) は、ビルドのログに `sdkmanager` と `--licenses` の非推奨の警告と Android CLI の
  metrics の案内を出し、存在しないパッケージ id でも終了コード 0 を返す。install ステップは
  `api_level`・`build_tools`・`extra_packages` の各パッケージが入ったかを確かめ、入らなかった
  id を挙げて止まるようになった。

- command-line tools 24.0 以降で、`android-sdk` プラグインがイメージのビルド中に root の
  `~/.android` に約 275MB の Android CLI のファイルを残し、Android CLI の利用状況を送信する
  不具合を修正。install ステップは Android CLI を `--no-metrics` と、終わりに消す一時の
  ホームで動かし、それでも Android CLI が利用状況を記録したらビルドを止めるようになった。
  コンテナの中で `sdkmanager` を使うと、今までどおり Android CLI を `~/.android` に
  ダウンロードし、利用状況を送信する。送信しないときは、代わりに
  `android --no-metrics sdk install <package>` を使う。
  [`docs/configuration.ja.md`](https://github.com/sukekyo26/cocoon/blob/v0.22.1/docs/configuration.ja.md#pluginsoptions) を参照。

- **セキュリティ**: ビルドに使う Go を 1.27.1 から 1.27.5 に更新し、`net/http`・
  `net/textproto`・`crypto/tls`・`crypto/x509`・`encoding/json` の修正
  (GO-2026-6603、GO-2026-6605、GO-2026-6607、GO-2026-6608、GO-2026-6610、
  GO-2026-6611、GO-2026-6613、GO-2026-6617、GO-2026-6809、GO-2026-6859、
  GO-2026-7038、GO-2026-7049、GO-2026-7051、GO-2026-7052) を取り込んだ。
  リリースバイナリは HTTPS 通信と JSON のデコード (リリース確認・プラグイン解決) でこの経路を通る。

## [0.20.0] - 2026-10-07

### 追加

- `session-manager-plugin` プラグインを追加
  （[aws/session-manager-plugin](https://github.com/aws/session-manager-plugin)。
  `aws ssm start-session` や ECS Exec が使う AWS CLI 用プラグイン）。`aws-cli`
  と一緒に有効化する。`.deb` は同梱した AWS の PGP 署名鍵で検証し、`cocoon lock`
  で最新バージョンを固定できる。AWS が署名を公開しているのは 1.2.707.0 以降の
  ため、それより古いバージョンの pin は失敗する。

## [0.19.0] - 2026-09-28

### 追加

- `[plugins.options].android-sdk` に `extra_packages` を追加しました。
  platform-tools / platform / build-tools に加えてインストールする
  `sdkmanager` のパッケージ id を並べます（Android Emulator とシステム
  イメージ、NDK、CMake など）:

  ```toml
  [plugins.options]
  android-sdk = { api_level = "37.2", build_tools = "37.0.0", extra_packages = [
      "emulator",
      "system-images;android-37.0;google_apis;x86_64",
  ] }
  ```

  `emulator` を指定すると、エミュレータの実行に必要な共有ライブラリ
  （`libpulse0` / `libxkbfile1`）も同時に入るため、`[apt]` に手書きする必要が
  なくなります。既定は空なので（emulator 約 800 MB・システムイメージ約
  2.5 GB は、ビルド専用イメージには不要）、既存の `cocoon.toml` の挙動は
  変わりません。パッケージ id を書き間違えた場合は、どのオプションのどの値が
  原因かを示すメッセージでビルドが失敗します。
- `[plugins.options]` の値に、文字列だけでなく文字列の配列を書けるように
  なりました（プラグインが `[install.extra_versions]` で `list = true` と
  宣言したつまみが対象）。要素は空白 1 つで連結されて install スクリプトに
  渡ります。空文字列や空白を含む要素は設定ファイルの読み込み時に拒否され、
  プラグインが単一値として宣言しているつまみに配列を書いた場合
  （`api_level = ["36", "37"]`）は `cocoon gen` が拒否します。

### 変更

- `android-studio` のランチャーが、スクリプト版の `bin/studio.sh` ではなく
  ネイティブランチャー `bin/studio` で IDE を起動するようになりました。
  起動のたびに出ていた「script launcher で起動されている」旨の通知が出なく
  なります。`bin/studio` を同梱しないリリースを pin した場合は、より新しい
  バージョンの pin を促すエラーでビルド時に失敗します。

## [0.18.0] - 2026-09-25

### 追加

- `android-studio` プラグインを追加（Linux 版 Android Studio IDE。x86_64 専用。
  ダウンロード約 1.5 GB、`/opt/android-studio` に展開して約 3.5 GB）。tar.gz の
  ファイル名にリリースのコードネームが入るため、pin は
  `"android-studio=<version>-<codename>"` の形で書く（例:
  `"android-studio=2026.1.4.8-quail4-patch1"`）。pin しない場合は
  https://developer.android.com/studio の現行リリースを入れる。ダウンロードは
  `[plugins.options].android-studio` の `checksum_amd64`、または pin が現行リリース
  のときは /studio ページに載っている SHA-256 で検証する。チェックサムの無い古い
  pin は、警告を出したうえで検証なしで入れる。起動は `android-studio` で行う。
  画面の転送（`[[mounts]]` での X11 / Wayland ソケットのマウントと `[env]` での
  `DISPLAY` / `WAYLAND_DISPLAY`）と CJK フォントは `cocoon.toml` 側で設定する。
  IDE の設定は `~/.config` のボリュームで残る。
- `[apt].packages`（`cocoon.toml` とプラグインの `plugin.toml` の両方）で
  Debian 式の代替記法を追加。`"libasound2t64 | libasound2"` と書くと、ビルド時に
  左から順に試してイメージでインストールできる最初の候補を入れ、選んだ候補を
  ビルドログに出す。64bit `time_t` 移行で改名され、対応イメージすべてで通る名前が
  無いライブラリに対応するためのもの。どの候補も入らない場合はエラーでビルドが
  止まる。代替候補を含まない層の出力はこれまでと変わらない。

### 変更

- ビルドに使う Go を 1.26.6 から 1.27.1 に更新した。macOS 向けのビルド済み
  バイナリは macOS 13 Ventura 以上が必要になる（Go 1.27 の要件）。macOS 12 以前では
  現行リリースを使い続けること。ソースからビルドするには Go 1.27 以上が必要になる。

### 修正

- **セキュリティ**: `cocoon.toml` と `plugin.toml` の `[apt].packages` の各要素を、
  生成 Dockerfile に書き込む前に検証するよう修正。これまでは値がそのまま埋め込まれて
  いたため、パッケージ名に改行やシェル構文を含めると Dockerfile の命令やビルド時の
  コマンドを注入できた。各要素（または `|` の各候補）は
  `name[:arch][=version|/release]` の形で、名前は小文字の Debian パッケージ名で
  ある必要がある。前後の空白は取り除かれるが、名前の途中の空白・シェル記号・
  `"-t"` のような apt-get のオプションは拒否される。特定のリリースから入れたい
  場合は、`-t` を別要素で渡す代わりに `"pkg/release"` と書く。

## [0.17.2] - 2026-08-12

### 修正

- **セキュリティ**: ビルドに使う Go を 1.26.4 から 1.26.5 に更新し、`crypto/tls` の
  GO-2026-5856 (Encrypted Client Hello 利用時のプライバシー漏洩) の修正を取り込んだ。
  リリースバイナリは HTTPS 通信 (リリース確認・プラグイン解決) でこの経路を通る。

## [0.17.1] - 2026-06-22

### 追加

- `.devcontainer/manage.sh` に `exec <cmd...>` サブコマンドを追加。生成された
  `.env` の値（`--user`）を使い、コンテナ内でコマンドをユーザー権限で実行する。
  コンテナは UID remap のため root で起動する（entrypoint の `setpriv` でドロップ）
  ため、素の `docker compose exec` だと root で入ってしまい shell 環境（starship・
  alias・履歴）が一切効かない。`./manage.sh exec zsh` なら正しいユーザーで入れる。
  引数はそのまま渡されるので、`exec ls -la` のようにフラグもコンテナへ届く。

## [0.17.0] - 2026-06-20

### 追加

- `rtk` プラグインを追加 ([rtk-ai/rtk](https://github.com/rtk-ai/rtk)、よくある
  開発コマンドの LLM トークン消費を削減する CLI プロキシ)。インストール方法を
  2 つ提供する: `installer` (デフォルト。上流の `install.sh` を pipe する) と
  `binary` (GitHub Releases のリリース tarball を直接ダウンロードする)。
  `raw.githubusercontent.com` がブロックされる環境 (例: Zscaler) や
  `curl | sh` のパイプがポリシーで禁止されている環境では、`cocoon.toml` の
  `[plugins.methods] rtk = "binary"` で `binary` を選択する。

## [0.16.0] - 2026-06-17

### 追加

- `[services.<name>]` サイドカーで `privileged` / `devices` /
  `[services.<name>.capabilities]` (`add` / `drop`) / `security_opt` を
  指定できるようにした。`devices` / `capabilities` / `security_opt` は既存の
  `[container]` のフィールドと同じもので、`privileged` は新規追加 (メイン
  コンテナに `privileged` オプションは無い)。これによりサイドカーが
  ホストデバイスやカーネル機能を注入できる (例: `privileged` と
  `/dev/binder` を要する Android エミュレータ redroid)。capability と
  device の値はメインコンテナと同様に検証する。entrypoint 必須 cap の
  drop 禁止チェックはサイドカーには適用されない (自前のイメージで動くため)。

## [0.15.7] - 2026-06-10

### 修正

- **Security**: `cocoon gen` と `cocoon lock` が、記録されたプラグイン `version`
  または `[plugins.extra]` の値に、生成 Dockerfile へ埋め込むと危険な文字（改行・
  復帰・`"`・`\`・`$`・backtick）を含む `cocoon.lock` を拒否するようになりました。
  従来はこうした lock（手で編集されたもの、または侵害された upstream から解決された
  値）が install ステップの `PIN="..."`（やプラグインごとの extra-version）env を
  脱出し、`docker build` 時に実行される任意の `RUN` 命令を注入できました。
  `[plugins].enable` のピンと `[plugins.options]` の値は同じ文字集合で既に検証済みで、
  本修正でビルド引数へ至る最後の経路となっていた lock を塞ぎます。
- `cocoon gen` の生成失敗メッセージで artifact 名プレフィックスが二重化していた問題
  （`dockerfile: dockerfile: …` / `compose: compose: …` / `envfile: envfile: …`）を
  解消しました。各ジェネレータが既に artifact 名をプレフィックスとして付けているため、
  CLI はその原因を一度だけ表示するようになりました。

## [0.15.6] - 2026-06-10

### 変更

- `[workspace] mount_root` が `"."`・`".."` に加えて `".."` の連結（`"../.."`、
  `"../../.."`、…）を受け付けるようになり、プロジェクトから指定段数だけ上の祖先を
  マウントできます。ホスト上で数段深くネストしたプロジェクトでも、上位の祖先とその
  兄弟をコンテナ内に見せたいときに使います。`cocoon init` のマウント範囲に連結を
  入力する「カスタム」選択肢が増え、`--mount-root` も同じ値を受け付けます。`"."` と
  `".."` の挙動は変わりません。

## [0.15.5] - 2026-06-09

### 変更

- 生成される Dockerfile が apt パッケージを 3 つのレイヤー（base + ログインシェル、
  次に `[apt].packages`、最後にプラグイン依存）に分けてインストールするように
  なりました。変動の少ない順に並べてあるため、`[apt].packages` の編集やプラグインの
  切り替えを行っても、それより前の apt レイヤーは再ビルドされずキャッシュが
  再利用されます。`[apt].packages` レイヤーはプラグイン選択から独立しており、設定と
  プラグインの双方が必要とするパッケージは `[apt]` レイヤーで 1 回だけインストールされ、
  プラグインレイヤーからは除外されます。

### 修正

- 生成される Dockerfile が同一の `apt-get install` ステップ内で同じ apt パッケージを
  2 回列挙しないようになりました。各 apt レイヤー内で重複排除し、base / ログインシェル
  のパッケージは `[apt]` / プラグインレイヤーで重複しません。

## [0.15.4] - 2026-06-08

### 変更

- `cocoon init` の言語ベースイメージ向け image-version 推奨候補に、bookworm に加えて
  Debian trixie バリアントを追加し、上流の最新リリースに更新しました: `node`
  (`26` / LTS `24` × bookworm/trixie)、`python` (`3.14-slim-bookworm` /
  `3.14-slim-trixie`)、`golang` (`1.26-bookworm` / `1.26-trixie`)、`rust`
  (`1.96-bookworm` / `1.96-trixie`)、`denoland/deno` (`debian-2.8.2`)。既定は
  引き続き bookworm で、正しい形式であれば他のタグもマニュアル入力で受理します。

## [0.15.3] - 2026-06-08

### 変更

- `[version.source]` を持たない `version_capable` プラグイン（`aws-cli` /
  `android-sdk` / `flutter` / `zig`）を `"latest"`（または未 pin）で有効化しても、
  `cocoon lock` がエラーにならなくなりました。これらは **スキップ** され（lock
  エントリは書かれず）、`cocoon gen` がビルド時に最新を導入します。このビルドは
  再現性がありません（`cocoon gen` は警告し、`cocoon gen --locked` は失敗します）
  ので、再現性が必要なら厳密バージョンを pin してください（例: `"aws-cli=2.34.48"`）。
  `zig` の `"latest"` は `master` 開発ビルドに解決されます。

### 修正

- `cocoon init`: バージョンプロンプトのマニュアル入力行で値を入力する際、
  `j` / `k` / `g` / `G` キーがリスト操作（上下移動・先頭・末尾）として横取り
  されず、テキストとして入力されるようになりました。

## [0.15.2] - 2026-06-07

### 修正

- `claude-code` プラグインが `bubblewrap` と `socat` をインストールするように
  なりました。これらは Claude Code の bash サンドボックスがプロセス分離と
  ネットワークプロキシに必要とする OS ツールです。これまではサンドボックスの
  事前チェックで `socat: not installed` と表示され、`bwrap` も別プラグイン頼みでした。

## [0.15.1] - 2026-06-07

### 修正

- `codex` プラグインが `bubblewrap` をインストールするようになりました。Codex は
  同梱版にフォールバックせず OS の `bwrap` でコマンドサンドボックスを実行し、
  「bubblewrap が PATH に見つからない」という警告も出なくなります。

## [0.15.0] - 2026-06-07

### 追加

- `cocoon gen` / `cocoon lock` / `cocoon plugin` が `cocoon.toml` を優先的に探索し、
  無ければ `workspace.toml` にフォールバックするようになりました。どちらの
  ファイル名でも利用できます。同じディレクトリに両方が存在する場合は `cocoon.toml`
  が優先され、より近いディレクトリの設定ファイルは親の優先名より勝ちます。

### 変更

- `cocoon init` が生成する設定ファイル名を `workspace.toml` から `cocoon.toml` に
  変更しました。`workspace.toml` は引き続き設定ファイル名として完全にサポートされ
  （フォールバックとして探索）、既存プロジェクトはリネーム不要で動作します。

## [0.14.2] - 2026-06-07

### 変更

- `cocoon gen` が、2 つのプラグインが同じボリュームのマウントパスを宣言しても
  警告を出さなくなりました。パスは引き続き単一のボリュームに重複排除されます。
  この通知は単なるノイズで、プラグインがビルトインの場合はユーザーが対処
  できませんでした。`workspace.toml` のボリュームとプラグインの衝突は、自分の
  ボリュームをリネームすれば解消できるため引き続き警告します。

### 修正

- `cocoon gen`（および `cocoon lock`）が、ジェネレータ由来の診断
  （ボリュームパスの衝突、`[apt]` とベースパッケージの重複、verbatim な
  `[dockerfile]` フック、checksum 無しの pin、`[env].TZ` の上書き、スキップされた
  `forwardPorts`、プラグインの上書き・不在の通知）を実行環境の言語で出力するように
  なりました。日本語環境でこれらの警告だけ英語で表示され、他の出力と言語が混在する
  問題を解消します。
- `cocoon self-update` / `cocoon lock` / `cocoon plugin pin` と `cocoon init` の
  スクリーンリーダー用プロンプトが、実行時の出力（進捗・成功・貼り付け用スニペット）
  を常に英語ではなく実行環境の言語で表示するようになりました。
  （`cocoon plugin list` / `cocoon plugin show` の列ヘッダ・フィールドラベルは
  `plugin.toml` のフィールド識別子に対応するため英語のままです。）
- エラーメッセージが実行環境の言語で表示されるようになりました。全サブコマンドの
  usage/failure エラーと workspace.toml / plugin.toml の検証メッセージが、日本語ロケール
  では日本語になります。cocoon が Go 標準ライブラリ（ファイルシステム・TOML パーサ・
  ネットワーク）からそのまま wrap するエラー文は英語のまま残ります。

## [0.14.1] - 2026-06-05

### 修正

- `cocoon gen` が、checksum を消費できない install method のプラグイン
  （`installer` / `apt` カテゴリ、例: `uv`）に対して、手動 `[plugins.options]`
  checksum の設定を促す警告を出さなくなりました。これらの install ステップへ
  空の `CHECKSUM_AMD64` / `CHECKSUM_ARM64` も出力しません。該当プラグインへの
  手動 checksum 設定は明確なエラーで拒否されるようになりました。

## [0.14.0] - 2026-06-04

### 追加

- `cocoon lock` が、有効な `version_capable` プラグインのバージョン制約を
  ネットワーク越しに具体バージョン（と arch ごとの SHA256 checksum）へ解決し、
  workspace ルートに `cocoon.lock` を書き出します。これにより `cocoon gen` が
  再現可能なワークスペースを生成します。`"latest"` 制約は最新リリースへ凍結され、
  `"=x.y.z"` pin は checksum を記録します。`--check` は解決せずに lock が
  `workspace.toml` と一致するか検証（CI 用）、`--upgrade` は `"latest"` 制約を
  再解決します。上流が機械可読なバージョンを公開しないプラグイン（`aws-cli`,
  `android-sdk`, `flutter`）は exact バージョンへの pin が必要です。
- `cocoon gen` が（存在すれば）`cocoon.lock` を消費し、ロック済みプラグインの
  解決バージョンと checksum を生成 Dockerfile にオフラインかつ再現的に焼き込み
  ます。`cocoon gen --locked` は、有効なプラグインが lock エントリ無しで
  `"latest"` を使っていれば失敗します（再現性 CI 用）。付けない場合、該当
  プラグインは警告のうえ build 時に最新を解決するフォールバックになります。
- `[plugins.options].<id>` が手動の `checksum_amd64` / `checksum_arm64`（64 桁の
  小文字 16 進数）を受け付けるようになりました。上流が機械可読な checksum を
  公開していない一部プラグイン（`codex` / `shellcheck` / `shfmt` / `aws-sam-cli`）
  でも SHA256 検証付きで build できます。`cocoon gen` は、`cocoon lock` が
  checksum を自動解決できるプラグイン（lock 値が優先されるため）や
  `verify = "pgp"` プラグインへの手動 checksum を拒否します。
- `workspace.toml` の `[lockfile].name` で lock ファイルの basename を変更
  できるようになりました（既定 `cocoon.lock`）。`cocoon lock`（書き込み）と
  `cocoon gen`（読み込み）の両方が従います。名前は単一の安全なファイル名で、
  lock の `inputs_hash` には含まれません。

### 変更

- **BREAKING**: プラグインのバージョンは `[plugins].enable` 配列にインライン
  指定するようになりました（uv/pip 形式）。1 プラグイン 1 記述です。各要素は
  `"<id>"`（有効化・未 pin）/ `"<id>=1.23.4"`（exact pin、バージョンは素で書く）/
  `"<id>=latest"` のいずれか。配列順がインストール順です。追加のバージョン入力を
  持つプラグイン（例: android-sdk の `api_level` / `build_tools`）は新しい
  `[plugins.options]` テーブルに記述します — 主バージョンは `enable` に残します。
  range 演算子（`>=`・`^`・`~` など）は非対応です。
- **BREAKING**: `cocoon plugin pin <id> <ref>` は `[plugins.versions]` 行ではなく
  `[plugins].enable` の配列要素（`"<id>=<ref>"` または `"<id>=latest"`）を出力
  （`--write` で in-place upsert）するようになりました。`--amd64-checksum` /
  `--arm64-checksum` は受け付けません。

### 削除

- **BREAKING**: `workspace.toml` から `[plugins.versions]` テーブルを削除しました
  （`checksum_amd64` / `checksum_arm64` キーを含む）。バージョンは `[plugins].enable`
  配列へ、追加の項目は `[plugins.options]` へ、arch ごとの checksum は `cocoon.lock`
  に移動します。`[plugins.versions]` を残した `workspace.toml` は移行ヒント付きで
  拒否されます。

## [0.13.0] - 2026-06-03

### 追加

- `cocoon init --sudo nopasswd|password|none`（および対応する対話プロンプト）が
  `--secure` / `--no-secure` フラグを置き換え、コンテナ内 sudo の方針を 1 つの
  3 値選択で指定できるようになりました。
  - `nopasswd`（既定）: パスワード不要の sudo。従来どおり。
  - `password`: sudo にパスワードを要求し、新フィールド `[container.sudo] mode =
    "password"` に記録します。パスワードはイメージの**ビルド時**に
    `.devcontainer/.env.local`（`SUDO_PASSWORD=...` の 1 行）から Docker build
    secret（`RUN --mount=type=secret`）として読み込みます。**平文**はイメージ層・
    ビルドキャッシュ・コンテナ環境変数・`docker inspect` のいずれにも残らず、
    `/etc/shadow` には派生ハッシュのみ書き込まれます（パスワードを持つ通常の
    Unix アカウントと同様）。`cocoon gen` は compose の `secrets:` 配線と
    `.env.local` を除外する
    `.devcontainer/.gitignore` を生成し、password モードなのに `.env.local` が
    無いか空なら警告します。`SUDO_PASSWORD` が未設定/空ならビルドは失敗し、
    passwordless へ暗黙にフォールバックしません。対話で `password` を選ぶと
    パスワードを尋ねて `.devcontainer/.env.local`（mode 0600・既存は上書きしない）
    を生成します。`--yes --sudo password` はモードのみ設定し、ファイル作成は
    ユーザーに委ねます。BuildKit が必要です（生成される Dockerfile が有効化済み）。
  - `none`: `[container.security_opt] no_new_privileges = true` を事前設定します
    （旧 `--secure` の挙動）。password モードとは排他です。

### 削除

- **BREAKING**: `cocoon init --secure` / `--no-secure` を削除し、統一された
  `cocoon init --sudo` フラグに置き換えました。スクリプトや CI では `--secure`
  を `--sudo none` に、`--no-secure` を `--sudo nopasswd` に置き換えてください
  （旧名のエイリアスは受け付けません）。`[container.security_opt]
  no_new_privileges` フィールド自体は不変なので、既存の `workspace.toml` は
  編集なしで読み込めます。

## [0.12.0] - 2026-06-02

### 追加

- `cocoon init --secure`（および対応する対話プロンプト）を追加しました。生成される
  `workspace.toml` に `[container.security_opt] no_new_privileges = true` を事前
  設定します。setuid 権限昇格を遮断して、未信頼コードや AI エージェントを実行する
  コンテナを硬化します。トレードオフとしてコンテナ内の `sudo` は no-op になります
  （root が要るときはホストから `docker exec -u root`）。UID/GID/DOCKER_GID の
  再マップは無影響です。デフォルト挙動は不変で、`--no-secure` を渡すかフラグを省略
  すれば passwordless `sudo` のままです。

### 変更

- `cocoon init` のベースイメージ既定を、`--image` / `--image-version` 省略時に
  `ubuntu:26.04` から `debian:12` (bookworm) へ変更しました。対話のイメージバージョン
  選択では debian の `12` を先頭 (推奨) に表示します。`ubuntu` を含む他のサポート
  イメージ・タグは引き続き選択できます。

### 修正

- `android-sdk` プラグインが、固定していた `openjdk-17-jdk-headless` ではなく
  `default-jdk-headless` をインストールするようにしました。Debian 13 (trixie) と
  Ubuntu 24.04+ は `openjdk-17-jdk-headless` をパッケージとして提供しておらず、
  従来これらのイメージでビルドに失敗していました。メタパッケージは各イメージの
  既定 JDK (bookworm は 17、trixie / Ubuntu 24.04+ は 21) に解決されます。

## [0.11.0] - 2026-06-01

### 追加

- `cocoon init` で選択できる apt カテゴリ `agent` (デフォルト OFF) を追加しました。
  `jq` / `yq` / `ripgrep` / `fd-find` / `tree` とシステム `python3` (+ `pip` /
  `venv`) を 1 つのチェックボックスにまとめた、AI エージェント運用向けのバンドルです。
  `search` (ripgrep, fd-find) と `utilities` (tree) のパッケージと重複しますが、
  併せて選択しても冪等です (各パッケージは 1 回だけインストールされます)。

### 削除

- **BREAKING**: apt カテゴリ `json-yaml` と `python3` を新カテゴリ `agent` に統合し、
  削除しました。移行方法: `--apt-categories json-yaml` / `--apt-categories python3`
  を `--apt-categories agent` に置き換えてください — 未知のカテゴリ id は usage error
  で即座に失敗します。`search` カテゴリ (`fzf` / `ripgrep` / `bat` / `fd-find`) は
  変更していないため、`ripgrep` / `fd-find` は `agent` バンドル全体を選ばずとも
  à la carte で入手できます。

## [0.10.2] - 2026-05-31

### 変更

- 生成される `.devcontainer/docker-compose.yml` が、すべての文字列値を
  ダブルクォートで出力するようになった（例: `command: "sleep infinity"`、
  `ipc: "host"`、`dns` の各エントリ、`environment` の値）。従来は YAML 特殊文字を
  含む値だけがクォートされ、クォート有無が混在していた。整形のみの変更で、
  パースもランタイム動作も同一（`${VAR}` 展開も従来どおり）。`cocoon gen` で
  再生成して追従。

### 修正

- host 側とコンテナ側でポート番号が異なる `[ports].forward` エントリ
  （例: `"30002:3000"`、long form `{ target = 5432, published = 15432 }`）について、
  `.devcontainer/devcontainer.json` の `forwardPorts` がコンテナ側ポートを
  出力するよう修正。従来は host 側ポートを出力しており、VS Code が誰も listen
  していないコンテナポートを転送しようとしていた。生成される
  `docker-compose.yml` の `ports:` マッピングは不変。既存の `.devcontainer/` は
  `cocoon gen` で再生成して追従させてください。

## [0.10.1] - 2026-05-31

### 修正

- 低速回線でバイナリのダウンロード中に `cocoon self-update` が
  `context deadline exceeded` で失敗する問題を修正。アセットのダウンロード
  （約 12MB のバイナリと `SHA256SUMS`）に、GitHub Releases 参照の 30 秒とは別の
  3 分のタイムアウトを設けたので、転送に 30 秒以上かかる場合でも API 用の短い
  デッドラインで打ち切られず完了できる。

## [0.10.0] - 2026-05-31

### 追加

- 新しい `azure-cli` プラグインを追加。[Azure CLI](https://learn.microsoft.com/cli/azure)
  （`az`）を Microsoft 公式の apt リポジトリ（`packages.microsoft.com`）から、
  Microsoft の署名鍵で検証してインストールする。Microsoft はリポジトリをリリース
  コードネーム単位で公開しているため、未公開のコードネームのベース（例: Debian 13）
  では、壊れたビルドにせず明確なメッセージで早期に失敗する。`~/.azure` を永続化し、
  `az login` の状態がコンテナ再ビルド後も残る。
- 新しい `gcloud` プラグインを追加。[Google Cloud CLI](https://cloud.google.com/sdk)
  （`gcloud`, `gsutil`, `bq`）を Google 公式の apt リポジトリ
  （`packages.cloud.google.com`）から、Google の署名鍵で検証してインストールする。
  `CLOUDSDK_CONFIG=~/.gcloud` を設定して永続化し、`gcloud auth login` の状態が
  コンテナ再ビルド後も残る。
- 新しい `golangci-lint` プラグインを追加。[Go 用リンタランナー](https://github.com/golangci/golangci-lint)
  を GitHub Release のバイナリからインストールする。`version_capable`
  （`[plugins.versions].golangci-lint` でピン留め可）で、未ピンのビルドは
  最新リリースを解決し、ダウンロードをリリースの `checksums.txt` で検証する。
- 新しい `codex` プラグインを追加。[OpenAI Codex CLI](https://github.com/openai/codex)
  （OpenAI のターミナル向けコーディングエージェント）を GitHub Release の musl
  バイナリからインストールする。`version_capable`（`[plugins.versions].codex` で
  ピン留め可）で、`~/.codex`（認証・設定）を再ビルド後も永続化する。OpenAI は
  チェックサムマニフェストを公開していないため、未ピンのビルドは検証を警告付きで
  スキップする（`shfmt` / `shellcheck` と同じ）。検証済みビルドには
  `checksum_amd64` / `checksum_arm64` をピン留めする。

### 変更

- `cocoon` プラグインの `binary` インストール方式の説明文（`cocoon plugin show` で
  表示）からミラー URL を削除。

## [0.9.2] - 2026-05-31

### 変更

- `shfmt` プラグインが、pin 無し（LATEST）ダウンロードの検証のために上流の
  `sha256sums.txt` マニフェストを取得しなくなりました。shfmt は v3.13.0 以降
  このマニフェストを上流で廃止しており（GitHub がアセットごとのダイジェストを
  ネイティブ提供）、pin 無しの `shfmt` ビルドがハードフェイルしていました。
  `shfmt` は `shellcheck` と同じ方式になりました。`[plugins.versions]` に
  `checksum_amd64` / `checksum_arm64` を pin した場合はそれと照合し、未指定の
  場合は警告を出して検証をスキップしてビルドを続行します。完全に検証された
  再現可能なインストールには、バージョンを checksum 付きで pin してください。

### 修正

- `node` プラグインがデフォルト（pin 無し・最新 LTS）バージョンでインストールに
  失敗していました。バージョン解決で nodejs.org の約 200 KB の `index.tab` を
  `curl` から直接 `awk ... exit` にパイプしており、awk が最初の一致でパイプを
  閉じると curl が書き込みエラー（exit 23）で中断し、`set -o pipefail` により
  ビルドが失敗していました。index を parse 前にダウンロードするよう変更。pin
  済みの `node` バージョンは影響を受けていません。

## [0.9.1] - 2026-05-30

### 変更

- TLS 証明書の自動取り込み機能（`[certificates] enable = true`）が、`~/.cocoon/certs/`
  の `*.crt` に加えて `*.cer` も取り込むようになりました。両拡張子とも build 時に
  コンテナのトラストストアへマージされます（`update-ca-certificates` は `.crt`
  拡張子しか取り込まないため、`.cer` は `.crt` にリネームしてコピーします）。証明書は
  PEM 形式である必要があり、DER 形式の `.cer` はスキップされます（先に
  `openssl x509 -inform der -in x.cer -out x.crt` で変換してください）。

### 修正

- **Security**: `cocoon gen` が `[container.shell.env]` / `[container.shell.aliases]`
  の値に含まれる改行、およびプラグインの `[install.env]` の値に含まれる改行・
  ダブルクォートを拒否するようになりました。これらの文字は従来、生成される
  Dockerfile の heredoc / `ENV` 行を脱出し、ビルド時に任意のディレクティブを
  注入できました。`$` 展開（`$HOME`・`$PATH`・`$(cmd)`）は引き続きサポートされます。
- `cocoon gen` がロード／生成の失敗時に `failure: failure:` と prefix を
  二重表示しなくなりました（prefix は 1 回になります）。
- `cocoon gen` / `cocoon plugin pin` が `workspace.toml` の探索中に発生した
  permission・I/O エラーを、ワークスペースなしとして黙殺せず報告するように
  なりました。

## [0.9.0] - 2026-05-30

### 変更

- `terraform` / `opentofu` プラグインが、ダウンロードを毎回上流の GPG
  リリース署名（HashiCorp / OpenTofu の署名鍵をインストールスクリプトに同梱）
  で検証するようになりました。`aws-cli` と同じ `verify = "pgp"` 方式で、検証は
  **常時有効**です（従来は pin 無しビルドが警告のみで整合性チェックをスキップ
  していました）。これに伴い、この 2 つは `[plugins.versions]` の
  `checksum_amd64` / `checksum_arm64` を受け付けなくなりました（`cocoon gen`
  が拒否。`aws-cli` と同様）。`pin` でのバージョン指定は引き続き可能です。
  リリース毎の checksum 保守は不要で、上流鍵が失効しても過去の署名は検証
  できます（実際の鍵ローテーション時のみ鍵の更新が必要）。
- `lazygit` / `gitleaks` / `just` / `shfmt` / `starship` / `deno` /
  `docker-buildx` / `helm` / `copilot-cli` プラグインが、`[plugins.versions]`
  に `checksum_amd64` / `checksum_arm64` を pin していない場合でも、上流が各
  リリースで公開する checksum マニフェスト（`checksums.txt` / `SHA256SUMS`
  ファイル、または資産ごとの `.sha256` / `.sha256sum`）と照合するように
  なりました。従来は pin 無しビルドが警告のみで検証をスキップしていましたが、
  デフォルトビルドが常時検証されます。ユーザー指定の checksum が引き続き優先
  され、リリース毎の checksum 保守は不要です（マニフェストは資産と同じ
  リリースから取得）。
- `kubectl` / `go` / `node` / `zig` / `dart` / `flutter` / `nerd-fonts` /
  `cocoon` プラグインが、`[plugins.versions]` に `checksum_amd64` /
  `checksum_arm64` を pin していない場合でも、上流が公開する checksum
  （`.sha256` / `.sha256sum` サイドカー、`SHASUMS256.txt` / `SHA-256.txt`
  / `SHA256SUMS` マニフェスト、または上流リリース JSON の `shasum` /
  `sha256` フィールド）と照合するようになりました。従来は pin 無しビルドが
  警告のみで検証をスキップしていましたが、デフォルトビルドが常時検証され
  ます。ユーザー指定の checksum が引き続き優先され、リリース毎の checksum
  保守は不要です。`go` は `go.dev/dl` がリダイレクトする CDN
  `dl.google.com/go` から取得するようになり、tarball と `.sha256` が同一
  ホストになりました。

### 修正

- **Security**: `google-chrome` プラグインが Chrome を Google の署名付き
  apt リポジトリ（`signed-by` keyring）からインストールするようになりました。
  従来の「`.deb` を TLS 取得して未検証のままインストール」を廃止し、apt が
  Google の固定署名鍵で全 Chrome パッケージを検証します（`docker-cli` /
  `github-cli` と同じ方式）。Chrome の Linux 版は引き続き amd64 のみです。
- `docker-cli` プラグインがビルド時に `gnupg`（`vcs` apt カテゴリ）を必要と
  しなくなりました。Docker 署名鍵を ASCII-armored のまま保存し `signed-by`
  で直接参照する方式に変更し、`gpg --dearmor` を廃止しました。従来は `vcs`
  カテゴリを外して `docker-cli` を有効にすると最小ベースで
  `gpg: command not found` で失敗していました。apt のパッケージ署名検証は
  変更ありません。

## [0.8.0] - 2026-05-30

### 追加

- `plugin.toml` に新しい `[install.extra_versions]` セクションを追加。
  プラグインがサブコンポーネントのバージョンを「ユーザーが上書き可能な
  つまみ」として公開できます。各エントリは
  「キー名（`[plugins.versions].<id>` に書く名前）」「`env`（install
  スクリプトに渡る環境変数名）」「`default`（workspace.toml で未指定時
  の値）」を宣言します。`env` は `^[A-Z_][A-Z0-9_]*$` に一致し、cocoon
  予約 env 名（`PIN`、`CHECKSUM_*`、`RC_FILE`、`RC_SYNTAX`、
  `LOGIN_SHELL`、`COCOON_INSTALL_METHOD`、`USERNAME`）や
  `[install].build_args` の名前と衝突できません。
  プラグインの `[install].build_args` エントリ自体も同じ予約 env
  集合と衝突する名前は拒否されるようになりました — `build_args`
  ペアは framework value の後に RUN env プレフィックスへ追加される
  ため、衝突すると silent shadow が起きるため。
  予約キー名（`pin`、`checksum_amd64`、`checksum_arm64`）を
  `extra_versions` のキーとして宣言することは拒否されます
  （`[plugins.versions]` が予約フィールドとして消費するため、宣言しても
  ユーザーが上書きできない no-op になるため）。`default` は必須・非空。
  プラグイン側 `default` と workspace 側 override のどちらも
  `"` / `\` / `\n` / `\r` / `$` / backtick を含む値は拒否されます
  （値は Dockerfile の RUN 行の `KEY="..."` 環境変数に展開される
  ため、前 4 文字は shell quoting を破壊し、`$` / backtick は
  parameter / command substitution を引き起こしてリテラルな
  バージョン文字列として渡らなくなる）。
- `workspace.toml` の `[plugins.versions].<id>` インラインテーブルが、
  予約済み 3 キー（`pin` / `checksum_amd64` / `checksum_arm64`）に加えて、
  プラグインが `[install.extra_versions]` で宣言した任意のキーを受け
  入れるようになりました。例:
  `android-sdk = { pin = "14742923", api_level = "36", build_tools = "36.0.0" }`。
  未宣言キー（typo や削除済み宣言）は `cocoon gen` が拒否するため、
  default に silently fallback する事故を防ぎます。`cocoon plugin pin
  <id> --write` は既存行の extra キーを保全し、`pin` / `checksum_*`
  のみ書き換えます。
- `android-sdk` プラグイン（catalog id `android-sdk`、`archive` メソッド）。
  Android command-line tools (`sdkmanager`) を
  `/usr/local/android-sdk` にインストールし、同じ RUN 内で `sdkmanager`
  を実行して `platform-tools` / `platforms;android-<api_level>` /
  `build-tools;<build_tools>` を取得します。`ANDROID_HOME` /
  `ANDROID_SDK_ROOT` を export し、`PATH` の先頭に
  `cmdline-tools/latest/bin` と `platform-tools` を追加します。
  apt で OpenJDK 17 (AGP 8.x baseline) も同梱。`pin` は
  commandline-tools の `BUILD_NUMBER`。空 `pin` を指定したときは
  <https://developer.android.com/studio> の HTML を build 時にスクレイプして
  最新 BUILD_NUMBER に解決します（`version_capable` 契約に合わせた挙動）。
  `api_level`（default
  `35`）と `build_tools`（default `35.0.0`）を `[install.extra_versions]`
  で公開しているため、catalog に手を加えずに workspace 側で platform /
  build-tools のバージョンを上書きできます。Linux amd64 / arm64 両対応
  （ZIP は JVM-only で arch 非依存、同じ SHA を両方に pin します）。
  Android emulator と `system-images` は初期版のスコープ外です。
  `flutter` と組み合わせると `flutter doctor` の Android toolchain
  チェックが緑になります。

### 変更

- `cocoon self-update` がインストール先ディレクトリに現ユーザーの書込権限が
  無いケース（例: `/usr/local/bin/cocoon` のような root 所有ロケーション）
  で早期に失敗し、対処方法を提示するようになりました。従来は新バイナリ
  (~12 MB) をダウンロードして SHA256 検証を通したあとで `rename` 時に失敗
  し、内部の `*.cocoon-update.tmp` パスを露出した `permission denied` のみ
  が表示されていました。エラーメッセージが書込不可ディレクトリを名指しし、
  `sudo <selfPath> self-update` で再実行するよう案内します。
  `cocoon self-update --check-only` は read-only 操作なのでこの preflight
  をスキップし、root 所有のインストール先でも sudo なしにバージョン確認
  ができます。

### 修正

- **セキュリティ**: `[plugins.versions].<id>.pin` の値に `"`, `\`, `\n`,
  `\r`, `$`, backtick が含まれる場合に拒否するよう修正。pin は Dockerfile の
  RUN 行の `PIN="..."` env ペアに展開されるため、従来は裸のクォートで
  クォートを抜け出せ、`$` / backtick でパラメータ・コマンド置換が起きました。
  つまり細工された `workspace.toml` で `docker build` 時に任意コマンドが
  実行され得ました。これは `[install.extra_versions]` の override 値に既に
  適用されているガードと同じものです。

## [0.7.6] - 2026-05-24

### 追加

- 新しい `gitleaks` プラグインを埋め込みカタログに追加。
  [gitleaks](https://github.com/gitleaks/gitleaks) シークレットスキャナを
  公式 GitHub Release tarball から `/usr/local/bin/gitleaks` に SHA256 検証付き
  でインストールします (`linux_x64` / `linux_arm64`)。`[plugins.versions]` で
  `gitleaks = { pin = "..." }` を省略した場合は
  `https://github.com/gitleaks/gitleaks/releases/latest` から最新安定版の tag
  を解決します。`default = false` のため、利用するには
  `[plugins].enable = [..., "gitleaks"]` で明示的に有効化してください。

## [0.7.5] - 2026-05-24

### 追加

- GitHub Pages ミラー (`.github/workflows/pages.yml`) を追加: リリースのたび
  `install.sh`、ビルド済み cocoon バイナリ、`SHA256SUMS` を
  `https://sukekyo26.github.io/cocoon/` に発行します。各リリースタグは
  `/v<tag>/` 配下に不変アーカイブとして残り、最新リリースは `/latest/` と
  `/VERSION` にもミラーされます。`*.github.io` には到達できるが
  `raw.githubusercontent.com` / `api.github.com` には到達できない環境向けの
  代替インストール経路です。`actions/deploy-pages` は毎デプロイでサイト全体
  を置き換えるため、ワークフローは毎回 `gh release list` を辿って全 tag の
  アセットを再ダウンロードし、サイト全体を再構築します。これにより過去
  リリースの `/v<tag>/` アーカイブは新規リリース後も到達可能なまま維持され
  ます。GitHub Releases の "latest" フラグが付いたリリースが
  `/install.sh` / `/VERSION` / `/latest/` を populate します。
  `workflow_dispatch` は入力を取らず、現在の Releases 状態からサイトを
  再構築するだけです（取りこぼしたリリースの back-fill や、Pages が
  古い状態に陥った場合の復旧に使ってください）。
- `install.sh` に `COCOON_PAGES_BASE` 環境変数を追加 (既定: 空)。設定すると、
  最新バージョンは GitHub API ではなく `$COCOON_PAGES_BASE/VERSION` から
  読み込み、バイナリと `SHA256SUMS` も `github.com/.../releases/...` ではなく
  `$COCOON_PAGES_BASE/v<tag>/...` から取得します。未設定時の挙動 (GitHub
  API / GitHub Releases 経路) は従来通りで変化ありません。
- README に Pages ミラー版のワンライナー
  (`curl -fsSL https://sukekyo26.github.io/cocoon/install.sh | COCOON_PAGES_BASE=... sh`)
  を追加し、既定経路と並ぶ代替インストール経路として記載しました。
- 新しい `cocoon` プラグインを埋め込みカタログに追加。dev container 内で
  cocoon バイナリを GitHub Pages ミラー
  (`https://sukekyo26.github.io/cocoon/v<pin>/cocoon-linux-{amd64,arm64}`)
  からダウンロードして SHA256 検証付きでインストールします。
  `[plugins.versions]` で `cocoon = { pin = "..." }` を省略した場合、
  install スクリプトは `https://sukekyo26.github.io/cocoon/VERSION` から
  最新 stable を解決します。Pages ミラーからのみダウンロードし、
  `github.com/.../releases/download/...` ルートにはフォールバックしません。
  そのため `*.github.io` には到達できるが `raw.githubusercontent.com` /
  `api.github.com` には到達できない環境でも動作します。
  `default = false` のため、利用するには
  `[plugins].enable = [..., "cocoon"]` で明示的に有効化してください。

## [0.7.4] - 2026-05-24

### 追加

- 新しい `just` プラグイン: [just](https://github.com/casey/just) コマンドランナー（make の現代的な代替）を公式 GitHub Release tarball から `/usr/local/bin/just` に展開し、SHA256 検証を行います（`x86_64-unknown-linux-musl` / `aarch64-unknown-linux-musl`）。`[plugins.versions]` で `just = { pin = "..." }` を省略した場合は `https://github.com/casey/just/releases/latest` から最新安定版を解決します（just のリリースタグは `v` プレフィックスを持たない素のセマンティックバージョンなので、URL は `releases/download/<ver>/...` の形）。`default = false` のため、利用するには `[plugins].enable = [..., "just"]` に明示的に追加してください。

## [0.7.3] - 2026-05-24

### 修正

- `cocoon init` の `--image-path-fix`（language base image 選択時に既定 on で出るプロンプト）が `[container.shell.env]` ブロックと一緒にトップレベルの `[volumes]` ブロックも書き出すようになりました。これにより image 路線でも `docker compose down && up --build` を跨いで user install (`npm install -g <pkg>` / `cargo install <pkg>` / `go install <pkg>` / `deno install <script>`) の成果が保持されます。従来は env だけ設定して書き込み先パス自体は volume 化されておらず、コンテナ再生成のたびに毎回ゼロから消えていた（PATH は通っているのに rebuild で消える、という非対称な footgun）。イメージ別の追加ブロック: `node` → `npm-global` (`$HOME/.npm-global`) + `npm` (`$HOME/.npm` キャッシュ)、`golang` → `go` (`$HOME/go`、`$GOPATH` 全体)、`rust` → `cargo` (`$HOME/.cargo`)、`denoland/deno` → `deno` (`$HOME/.deno`)。volume 名は対応する catalog plugin の `[install].volumes` と同じ `plugin.DeriveVolumeName` 規約で派生するため、image 路線とプラグイン路線で生成される compose `volumes:` キーは一致します（image⇄plugin を切替えても compose snapshot が構造的に等価）。`python` は唯一のインストール先 (`$HOME/.local/bin`) が cocoon の既定 `local:` named volume に既に含まれるため変更なし。env と volume は 1 つのトグルで連動: `--no-image-path-fix`（またはプロンプトで「いいえ」）を選ぶと両方ともスキップされます（volume だけあって env が無いと、runtime が書き込まない無意味なマウントになるため）。既存の workspace.toml で image-path-fix の `[container.shell.env]` ブロックを持っているファイルは自動マイグレーションされないので、`cocoon init --force` を再実行するか、生成された自動コメントに従って `[volumes]` ブロックを手で追記してください。

## [0.7.2] - 2026-05-24

### 追加

- `cocoon init` で言語ベースイメージ（`node` / `python` / `golang` / `rust` / `denoland/deno`）を選んだとき、`[container.shell.env]` に user-local の `PATH` / インストール先を自動追加するか問うようになりました（既定 on）。これがないと、公式イメージは（a）user install を root 所有の `/usr/local/...` に書き込もうとして失敗する（`npm install -g` / `pip install` / `cargo install` が `EACCES`、python 3.11+ では PEP 668 もヒット）か、（b）書き込み可能な user ディレクトリに置くが `PATH` に無くて呼び出せない（`go install` → `$HOME/go/bin`、`deno install` → `$HOME/.deno/bin`、`pip install --user` → `$HOME/.local/bin`）状態になります。対話プロンプトは確認前に追加するキー・値をプレビューします。生成された `[container.shell.env]` ブロックの直上には自動コメント 3 行（追加理由 / 削除した場合の影響 / インライン `env = { ... }` 形式とは併用不可の警告）が付くので、時間が経ってもそのセクションが何のために追加されたか読み取れます。新フラグ `--image-path-fix` で自動設定を強制 on、`--no-image-path-fix` で自動設定をスキップできます（どちらも image 依存のため `--image` の指定が必須で、非言語イメージに対しては早期に ErrUsage で失敗するため、スクリプトの typo を黙ってスキップしません）。`ubuntu` / `debian` ではプロンプト自体出ません。イメージ別の追加内容は: `node` → `NPM_CONFIG_PREFIX="$HOME/.npm-global"` + `PATH="$HOME/.npm-global/bin:$PATH"`、`python` → `PATH="$HOME/.local/bin:$PATH"`、`golang` → `PATH="$HOME/go/bin:$PATH"`、`rust` → `CARGO_INSTALL_ROOT="$HOME/.cargo"` + `PATH="$HOME/.cargo/bin:$PATH"`（`CARGO_HOME` は意図的にイメージ既定のままにし、rustup の状態と `cargo build` のレジストリキャッシュを移さない）、`denoland/deno` → `PATH="$HOME/.deno/bin:$PATH"`。

## [0.7.1] - 2026-05-23

### 修正

- `cocoon gen` がロケール生成を「`/etc/locale.gen` の該当行をアンコメント → `locale-gen` を引数なしで実行」の正攻法に変更しました。従来は `locale-gen <name>` のように locale 名を引数に渡していましたが、Debian 系の一部イメージ（特に `*-slim` 系）では `locales` パッケージが配布する `/etc/locale.gen` が全行コメントアウトされた状態で出荷されており、`locale-gen <name>` だけでは要求した locale が実体化されず、`LC_ALL` が設定されているのに生成されていないためコンテナ起動時に `bash: warning: setlocale: LC_ALL: cannot change locale (...)` が出続けていました。新方式は Debian/Ubuntu canonical な手順を踏みつつ、既に locale がアンコメント済みのイメージでも no-op で安全に動作します。

## [0.7.0] - 2026-05-23

### 追加

- `cocoon <command> --help` の出力が `cocoon init` プロンプトや `cocoon gen` メッセージと同じ `WORKSPACE_LANG` / `LC_ALL` / `LC_MESSAGES` / `LANG` のロケール判定に追従するようになりました。`WORKSPACE_LANG=ja` を指定する (または `ja_*` ロケールで実行する) と、コマンド説明・フラグ usage・セクション見出しがすべての主要サブコマンド (`init`, `gen`, `gen workspace`, `plugin {list,show,pin,scaffold}`, `self-update`, `version`, `completion`, `help`) で日本語化されます。英語表示は引き続き既定のままです。ただし root の英語ヘルプのレイアウトは少し変わります。これまでの cocoon 独自の見出し (`Commands:` と末尾の `Run 'cocoon <command> --help' for command-specific usage.` のヒント行) は廃止され、cobra 標準のレイアウト (`Available Commands:` と `Use "cocoon [command] --help" for more information about a command.`) に統一されました。これにより全サブコマンドのヘルプが同一テンプレートに揃います。翻訳対象はヘルプ表示のみで、サブコマンド名・フラグ名・オプション値はシェルスクリプトでの取り扱いを変えないよう ASCII を維持します。
- `cocoon gen workspace` サブコマンドを新設しました。`workspace.toml` の新しい `[code_workspace]` セクションから VS Code `.code-workspace` ファイルを生成します。出力は **プロジェクトルート** (`workspace.toml` と同階層、`.devcontainer/` 配下ではない) なので `code <name>.code-workspace` でそのまま開けます。`[code_workspace].folders` は inline-table 配列 (`{ path, name }`) を受け付け、`path` は `~` 展開 + `.code-workspace` を書き出すディレクトリ (既定は `workspace.toml` と同階層、`--output <dir>` 指定時はその先) 起点の相対化に対応するため、`"~/.claude"` のようなエントリも VS Code が上方向に辿れる相対パスへ解決されます。`[code_workspace]` は `settings` テーブルと `extensions.recommendations` 配列も受け付け、いずれも verbatim に反映されます。CLI フラグも 2 つ追加: `--name <basename>` で出力ファイル名を上書き、`--folder <path>[=<name>]` (反復可) で `workspace.toml` を編集せず一時的にフォルダを追加できます。既存の `cocoon gen` は変更なし — このサブコマンドは opt-in です。
- `[workspace]` にオプションの `dir` フィールドを追加しました。コンテナ内 workdir の親ディレクトリ (`/home/<user>/` 配下) を上書きできます (既定 `workspace`)。スラッシュで多段階層も可 (例: `dir = "work/myproject"`)。AWS SAM などコンテナ内パスをホスト構成に合わせたいツール向け。値は `docker-compose.yml` の bind mount と `working_dir`、`devcontainer.json` の `workspaceFolder`、生成 `Dockerfile` の `WORKDIR` に反映されます。`cocoon init` で対話入力を取り (非対話なら `--dir`)、既定値でも `dir = "..."` を `workspace.toml` に必ず書き出します。
- 新しい `dart` プラグインを追加。`storage.googleapis.com/dart-archive/channels/stable/release/` から Dart SDK を取得して `/usr/local/dart` に展開し、SHA256 検証を行います (`linux-x64` / `linux-arm64`)。`[plugins.versions]` で `dart = { pin = "..." }` を省略すると、公式の `channels/stable/release/latest/VERSION` エンドポイントから最新 stable を自動解決します。`PUB_CACHE=/home/${USERNAME}/.pub-cache` を named volume で永続化するため、`dart pub global activate <pkg>` の成果がコンテナ再ビルドを跨いで残ります。
- 新しい `flutter` プラグインを追加。`storage.googleapis.com/flutter_infra_release/releases/stable/linux/` から Flutter SDK を取得して `/usr/local/flutter` に展開し、SHA256 検証を行います。**Linux/amd64 のみ対応** — Flutter は公式 Linux/arm64 ビルドを提供していないため、arm64 ホスト上では install が早期失敗し、`docker --platform linux/amd64` でコンテナを起動するよう案内します (Apple Silicon 上の Docker Desktop は自動的に linux/amd64 をエミュレートするので影響なし。ネイティブ arm64 Linux ホストでのみ問題になります)。`[plugins.versions]` で `flutter = { pin = "..." }` を省略すると、公式の `releases_linux.json` マニフェストから `current_release.stable` ハッシュを照合して最新 stable を自動解決します。`[apt].packages` に Linux desktop ビルド toolchain (`clang`, `cmake`, `ninja-build`, `pkg-config`, `libgtk-3-dev`, `liblzma-dev`, `build-essential`) と archive/utility 系依存 (`git`, `unzip`, `xz-utils`, `zip`, `libglu1-mesa`) を同梱しているので、追加設定なしで `flutter doctor` の Linux toolchain が緑になります。`PUB_CACHE=/home/${USERNAME}/.pub-cache` と `/home/${USERNAME}/.flutter` を named volume で永続化します。

### 修正

- `cocoon gen` が `[container.shell].env` の値をダブルクォートのセマンティクスで出力するようになり、rc を source した時点で `$HOME` / `$PATH` がシェルにより展開されるようになりました (`$(cmd)` は bash/zsh では常に、fish では 3.4+ が必要 — 古い fish は fish 固有の `(cmd)` 記法を使う)。従来はシングルクォートで囲んでいたため `export NPM_CONFIG_PREFIX='$HOME/.local'` となり、`$HOME` がリテラル文字列のまま残って `npm install -g` などが存在しないパスに書き込もうとしていました。fish 側 (`set -gx K "$HOME/..."`) も同じ修正を反映しています。リテラルの `$` は生成器に渡す値が `\$` を含む必要があります (`\` はシェルに素通し)。TOML では通常文字列 `"\\$RAW"` かリテラル文字列 `'\$RAW'` と書きます (`"\$RAW"` は TOML として無効なエスケープです)。alias の本文は呼び出し時にシェルが再パースするため、これまでどおりシングルクォートのまま出力します (`$1` や `$HOME` を含めても呼び出し時に正しく展開されます)。

### 削除

- **BREAKING**: `workspace.toml` から `[git]` と `[repositories]` を削除しました。両セクションは既に非推奨と明記されていましたが、ローダが unknown field として拒否するようになります。移行方法: `[git]` は `[home_files] files = [".gitconfig"]` に置き換え、生成される `.devcontainer/initializeCommand` がホストの `~/.gitconfig` を bind-mount します (不在時は 0o600 で touch するので、bind mount がディレクトリを誤作成しません)。`[repositories]` は `mount_root = ".."` を設定し、親ディレクトリ配下にホスト側で `git clone` する従来パターンに統一してください — 旧セクションが表現していた "fat workspace" レイアウトと同じことが、ホストの既存 git 認証情報で再現可能かつ debuggable に実現できます。

## [0.6.0] - 2026-05-18

### 追加

- `plugin.toml` にオプションの `[version].verify` フィールドを追加しました。`version_capable` プラグインがダウンロードをどう検証するかを選びます: `"checksum"`（既定 — install スクリプトが `$CHECKSUM_AMD64` / `$CHECKSUM_ARM64` を検証）または `"pgp"`（スクリプトが同梱署名鍵で in-script 検証し、workspace 単位の checksum を取らない）。`verify = "pgp"` のプラグインに `[plugins.versions]` で `checksum_amd64` / `checksum_arm64` を設定する、または `cocoon plugin pin --amd64-checksum` / `--arm64-checksum` を渡すと、対処方法を示すエラーで拒否されます。
- **セキュリティ**: リリースバイナリ（`cocoon-linux-amd64` / `cocoon-linux-arm64` / `cocoon-darwin-amd64` / `cocoon-darwin-arm64`）と `SHA256SUMS` に、リリースワークフローが生成する署名付きの build provenance attestation（SLSA provenance、Sigstore 経由）が付与されるようになりました。ダウンロードしたアセットは `gh attestation verify <file> --repo sukekyo26/cocoon` で、cocoon の GitHub Actions リリースパイプラインでビルドされ別の場所で再ビルド・差し替えされていないことを確認できます。

### 修正

- **セキュリティ**: `install.sh` ブートストラップインストーラの全ダウンロードを HTTPS に固定（`curl --proto '=https' --tlsv1.2`）。cocoon のプラグイン install スクリプトと同じ姿勢に揃えた。従来はプロトコル無制限で、ネットワーク攻撃者がリクエストを平文 HTTP にダウングレード／リダイレクトし、整合性検証が照合する `SHA256SUMS` を差し替える余地があった。
- **セキュリティ**: `aws-cli` / `aws-sam-cli` / `nerd-fonts` プラグインがダウンロードを検証し、バージョン固定に対応するようになりました。従来は各プラグインが upstream の `latest` 成果物を整合性チェックなしで取得してインストーラを実行しており、upstream リリースや CDN が汚染されると `docker build` 中に root で任意コード実行が起き得ました。3 つとも `version_capable` になり、他の versioned プラグインと同様に `[plugins.versions]` で固定できます。`aws-cli` は install スクリプトに同梱した署名鍵で AWS の detached PGP 署名を検証します（AWS は SHA256 を公開していないため）。`aws-sam-cli` と `nerd-fonts` は `[plugins.versions]` に `checksum_amd64` / `checksum_arm64` を指定すると SHA256 チェックサムを検証します。
- `cocoon gen` が、install スクリプトに CRLF（または単独の CR）改行を含むプラグインを拒否するようになりました。従来はそのまま install heredoc に埋め込んでいたため、混入した復帰文字が `docker build` 中に各コマンドを静かに壊していました。エラーはプラグイン名を示し、スクリプトを LF 改行で保存し直すよう促します。影響を受けるのは Windows で作成したカスタムプラグインのみで、同梱の catalog プラグインはすべて LF です。
- `cocoon gen` がプラグインの衝突を決定論的に報告するようになりました。有効なプラグインの衝突ペアが複数あるとき、毎回同じペアを報告します（プラグイン id をソート順に走査）。従来は Go のランダム化されたマップ反復順に依存しており、同じ `workspace.toml` でも実行のたびに異なる衝突メッセージが出ることがありました。
- `cocoon init --plugins` が重複したプラグイン id（例: `--plugins go,go`）を明確なエラーで拒否するようになった。従来は `[plugins].enable` が重複した `workspace.toml` を書き出し、後続の `cocoon gen` で初めて拒否されていた。
- `cocoon plugin pin` が `version_capable` でないプラグインを明確なエラーで拒否するようになった。従来は `cocoon gen` が後で拒否する `[plugins.versions]` エントリを出力していた。

## [0.5.0] - 2026-05-16

### 追加

- `[container]` に 4 つのオプションフィールドを追加しました。それぞれ対応する Compose の `services:` 属性に出力されます: `group_add` (コンテナユーザーの補助グループ — グループ名または数値 GID)、`devices` (ホストデバイスのマッピング `HOST:CONTAINER[:rwm]`)、`ipc` (IPC 名前空間モード。共有メモリを要する ML 用途では `"host"` など)、`gpus` (GPU アクセス。現状 `"all"` のみサポート)。`cocoon init` は 4 フィールドのコメントアウト済みテンプレートを `[container]` 配下に書き出します。
- `docker-cli` プラグインが有効なのに `[container].docker_socket` が未設定のとき、`cocoon gen` が警告するようになりました — コンテナ内の Docker クライアントが接続できる daemon ソケットが無いため、`docker` コマンドは実行時に失敗します。警告は修正方法 (`[container]` に `docker_socket = true`) を示し、リモートの `DOCKER_HOST` に接続する構成では無視してよい旨も伝えます。`cocoon init` も `[container]` 配下にコメントアウト済みの `docker_socket` テンプレート行を書き出すようになりました。
- `cocoon gen` が `.devcontainer/manage.sh` も書き出すようになりました。ホスト側で実行するプロジェクト単位の Docker クリーン / リビルド用ヘルパーです。`./.devcontainer/manage.sh clean` はこのプロジェクトのコンテナ・ネットワーク・ボリューム・ローカルビルド済みイメージを一括削除します。`clean containers` / `clean image` / `clean volumes` は 1 種類のリソースだけを削除し他は残します (例: `clean volumes` はビルド済みイメージを残すので高速リビルドできます)。`rebuild` は `--no-cache` でイメージを再ビルドしコンテナを再生成します。`prune-cache` は Docker のビルドキャッシュを prune します (他と違い構造上プロジェクト単位にスコープできないため全体対象です)。破壊的なコマンドは `-y` を渡さない限り実行前に確認します。スコープは自動 — スクリプトは生成された compose ファイルに対して `docker compose` を駆動するので、無関係なプロジェクトには触れません。

### 変更

- **BREAKING (生成物)**: 生成される `.devcontainer/` がホスト非依存になり、共有リポジトリにコミットして安全に使えるようになりました — チーム全員がコミットされた同じ `.devcontainer/` をビルドでき、各自での再生成は不要です。生成される `.devcontainer/.env` から `UID` / `GID` / `DOCKER_GID` キーを削除し、`docker-compose.yml` からも `user:` オーバーライド・`UID`/`GID`/`DOCKER_GID` の `build.args`・`group_add:` を削除しました。イメージはコンテナユーザーを固定 uid/gid (1000) で作成します。コンテナは `root` で起動し、`docker-entrypoint.sh` がバインドマウントされたワークスペースのホスト側所有者に合わせてユーザーを再マッピング (および `docker_socket` 有効時は docker ソケットのグループへ追加) してから、そのユーザーへ権限を落とします。`devcontainer.json` には `"remoteUser"` と `"updateRemoteUserUID": false` を追加し、VS Code が独自のホスト UID 再マッピングを重ねずに非特権ユーザーでアタッチするようにしました。`cocoon gen` を再実行して生成物を更新・コミットしてください。チームメンバーは `docker compose build` (または dev container を開き直す) だけで利用できます。エントリポイントが起動時に `CHOWN` / `SETUID` / `SETGID` ケイパビリティを必要とするため、`cocoon gen` はこれら (または `ALL`) を含む `[container.capabilities].drop` を拒否します。`[[mounts]].target` の検証も厳格化し、`[A-Za-z0-9._/-]` と `${USERNAME}` プレースホルダのみを許可します (target が生成 Dockerfile にも展開されるようになったため)。
- **BREAKING (プラグイン作者向け)**: `docker-cli` プラグインは `DOCKER_GID` ビルド引数を取らなくなりました (`plugin.toml` から `[install].build_args` を削除)。マウントされた docker ソケットへのコンテナユーザーのアクセスは、起動時に `docker-entrypoint.sh` が設定します。docker-cli の旧 `build_args = ["DOCKER_GID"]` パターンを真似してホストのグループ id を受け取っていたカスタムプラグインは、それを削除してソケットグループの処理をエントリポイントに任せてください。
- `docker-cli` プラグインが既定で有効ではなくなりました — `plugin.toml` を `default = false` に変更しました。`--plugins` を指定しない `cocoon init --yes` は `docker-cli` を事前選択せず `[plugins] enable = []` を生成し、対話式のプラグイン選択も初期チェックなしで始まります。コンテナ内で Docker クライアントが必要な場合は `docker-cli` を明示的に有効化し (`--plugins` または選択画面で)、ホスト daemon に到達できるよう `docker_socket = true` も併せて設定してください。

## [0.4.0] - 2026-05-15

### 追加

- `cocoon init` の対話モードで、`plugin.toml` の `[install.methods]` に 2 つ以上のエントリを宣言したプラグインに対して「インストール方式」のピッカーを表示するようにしました。各選択肢には method 名と description を併記し、プラグインの `default_method` を初期選択にしているので、推奨どおりで良ければそのまま Enter で確定できます。method を 1 つしか持たないプラグインはサイレントにスキップ — 一般プラグインに余計なプロンプトが増えることはありません。選択結果は生成される `workspace.toml` の新セクション `[plugins.methods]` (1 行 1 プラグインの `<id> = "<method>"` 形式) に書き出され、ここに現れないプラグインはインストール時に `default_method` にフォールバックします。method プロンプトは version プロンプトの **前** に走るので、選んだ method 固有の上流 URL が version ピッカーの説明欄に正しく出ます。
- 新フラグ `cocoon init --plugin-methods` を追加: `--plugin-versions` フラグと同じ形式 (`--plugin-methods="<id>=<method>,<id>=<method>"`) で、指定されたプラグインの method プロンプトをスキップします (`<id>` は `--plugins` にも含まれている必要があり、`<method>` はそのプラグインの `[install.methods]` に宣言されたキーでなければなりません)。`--yes` と組み合わせれば method 選択も含めて CI で完全に non-interactive 実行できます。
- `cocoon plugin pin` に `--method <name>` フラグを追加: pin は `[plugins.versions]` のインラインテーブル行に加えて `[plugins.methods]` 側の `<id> = "<method>"` 行も出力（`--write` 時は in-place で upsert）します。指定された method がプラグインの `plugin.toml` に宣言されているか検証し、未宣言だった場合は宣言済み method 名一覧をエラーに含めて出すので typo は即座に直せます。checksum (`--amd64-checksum` / `--arm64-checksum`) はワークスペーススコープのまま (method 別ではない) なので、method を切り替えるときは新しいアーティファクトに合う SHA256 を渡し直してください。
- `copilot-cli` プラグインに 2 つのインストール方式を提供: 既定の **`installer`** (`gh.io` 経由の上流インストーラ) と **`binary`** (`github/copilot-cli` の GitHub Release から `copilot-linux-${arch}.tar.gz` を直接ダウンロードして `~/.local/bin/copilot` に展開)。`gh.io` に到達できない環境や `curl|sh` をポリシーが禁止する環境では `binary` を選びます。切替は `cocoon init --plugin-methods="copilot-cli=binary"`（または対話ピッカー）。切替後は新しいアーティファクトに合う `checksum_amd64` / `checksum_arm64` を `[plugins.versions]` 側で更新してください（install スクリプトの `sha256sum -c -` 検証が走るため）。

### 変更

- **BREAKING (プラグイン作者向け)**: プラグインの install スクリプト名 `install.sh` は廃止しました。catalog の各プラグインは `install.<category>.sh` を持ち、`plugin.toml` には対応する `[install.methods.<category>]` の宣言が必須となります。loader はリテラル `install.sh` を reject し、エラーメッセージで移行手順を案内します。`<category>` は catalog 共通の 4 語彙語: **`binary`** (単一バイナリ配置)、**`installer`** (vendor の curl-to-bash 経由)、**`apt`** (apt repo / .deb)、**`archive`** (複数ファイルの tar/zip 展開) のいずれか。`~/.cocoon/plugins/<id>/install.sh` を持つカスタムプラグインを使っている場合のみ影響 (リネーム + plugin.toml に `[install.methods.<category>]` 追加が必要)。catalog 同梱のプラグインを使うエンドユーザーは影響なし。
- **BREAKING**: `cocoon plugin scaffold --template` は catalog 4 語彙 (`installer` / `binary` / `apt` / `archive`) を受理するようになりました (旧名 `curl-pipe` / `tarball` / `generic` は廃止)。scaffold 出力は `install.<category>.sh` 形式となり、生成される `plugin.toml` には `[install.methods.<category>]` と `default_method` が自動挿入されます (どちらも loader 必須化のため)。`--template tarball` は "unknown template" エラーで reject されるので `--template binary --version-capable` に置き換えてください。

## [0.3.1] - 2026-05-14

### 追加

- 新しい `node` プラグイン: nodejs.org 公式 tarball から Node.js を `/usr/local/node` にインストールし、SHA256 で検証します (`linux-x64` / `linux-arm64`)。`[plugins.versions]` 配下の `node = { pin = "..." }` を省略するとインストールスクリプトが `https://nodejs.org/dist/index.tab` をパースして最新 LTS を自動解決します。`NPM_CONFIG_PREFIX=/home/${USERNAME}/.npm-global` を設定し、`npm install -g` の書き込み先を `/usr/local` ではなくユーザーホーム配下の named volume に逃すので、`~/.npm` (キャッシュ) と `~/.npm-global` (グローバルインストール先) は再ビルドを跨いで永続化されます。
- 新しい `deno` プラグイン: GitHub Release の `deno-*-unknown-linux-gnu.zip` から Deno を `/usr/local/bin/deno` にインストールし、SHA256 で検証します (`x86_64` / `aarch64`)。`[plugins.versions]` 配下の `deno = { pin = "..." }` を省略するとインストールスクリプトが `releases/latest` のリダイレクトから最新 stable タグを取得します。`DENO_DIR=/home/${USERNAME}/.deno` を named volume として永続化します。
- `image = "node"` と `[plugins].enable = ["node"]` の併用、および `image = "denoland/deno"` と `[plugins].enable = ["deno"]` の併用を validation エラーで reject するようにしました。あわせて `cocoon init` のピッカーでも対応する base image を選んだとき該当プラグインを選択肢から非表示にします。どちらの組み合わせも node プラグインが `/usr/local/node/bin` を PATH 先頭に挿してベース (`/usr/local/bin/node`) を死蔵させ、deno プラグインは `/usr/local/bin/deno` を直接上書きするため、両方有効にすると docker-build 時間を浪費するだけで実行時の挙動は変わりません (`golang` ↔ `go` / `rust` ↔ `rust` の既存挙動と統一)。
- `cocoon init` の対話モードで、有効化した version_capable プラグイン 1 つずつに「LATEST / その他 (手動入力)」の 2 行のピッカーを表示するようにしました (イメージバージョンの選択 UI と同じ形式)。`Enter` で LATEST を確定、もしくはカーソルを 1 行下げて自由入力に切り替えてからバージョンを入力します。入力されたバージョンが上流に実在するかどうかの検証は行いません — プロンプトの説明文で上流のリリースページを参照するよう案内し、TOML が壊れない文字集合のみ regex で検査します (`image_version` と同じ規則)。`--plugin-versions` フラグで pin 済みの id は picker をスキップ (フラグ優先)。LATEST は `[plugins.versions]` から該当エントリを省く形で表現され、install.sh の PIN 空時の latest 解決ロジックが発動します。
- 新しい `kubectl` プラグイン: `https://dl.k8s.io/release/v${VERSION}/bin/linux/${ARCH}/kubectl` から Kubernetes CLI を `/usr/local/bin/kubectl` にインストールし、SHA256 で検証します (amd64 / arm64)。`[plugins.versions]` 配下の `kubectl = { pin = "..." }` を省略するとインストールスクリプトが `https://dl.k8s.io/release/stable.txt` を読んで最新 stable バージョンを自動解決します。
- 新しい `helm` プラグイン: 公式の `https://get.helm.sh/helm-v${VERSION}-linux-${ARCH}.tar.gz` から Kubernetes パッケージマネージャを `/usr/local/bin/helm` にインストールし、SHA256 で検証します (amd64 / arm64)。`[plugins.versions]` 配下の `helm = { pin = "..." }` を省略するとインストールスクリプトが GitHub の `helm/helm` リポジトリで `releases/latest` のリダイレクトを辿って最新 stable タグを取得します。
- 新しい `shellcheck` プラグイン: GitHub Release の `shellcheck-v${VERSION}.linux.${DOWNLOAD_ARCH}.tar.xz` から shell スクリプト静的解析ツールを `/usr/local/bin/shellcheck` にインストールし、SHA256 で検証します (`x86_64` / `aarch64`)。`[plugins.versions]` 配下の `shellcheck = { pin = "..." }` を省略するとインストールスクリプトが `koalaman/shellcheck` の `releases/latest` リダイレクトから最新タグを取得します。最小ベースイメージで tar.xz を展開できるよう、`xz-utils` を apt 依存として宣言しています。
- 新しい `shfmt` プラグイン: GitHub Release の `shfmt_v${VERSION}_linux_${ARCH}` (Go 製の static binary) を `/usr/local/bin/shfmt` にインストールし、SHA256 で検証します (amd64 / arm64)。`[plugins.versions]` 配下の `shfmt = { pin = "..." }` を省略するとインストールスクリプトが `mvdan/sh` の `releases/latest` リダイレクトから最新タグを取得します。
- 新しい `dev-tools` apt カテゴリ (デフォルト OFF): `git-lfs` (ML モデル / メディア / 大容量バイナリ asset 用)、`strace` (コンテナ内で固まったプロセスのシステムコール追跡)、`tmux` (端末多重化。`docker exec` で長時間 build / training を仕掛けて切断しても継続) を一括で導入します。
- 新しい `docker-buildx` プラグイン: BuildKit ベースの `docker buildx` CLI プラグイン (単体バイナリ) を `docker/buildx` の GitHub Release から `/usr/libexec/docker/cli-plugins/docker-buildx` にインストールし、SHA256 で検証します (amd64 / arm64)。`docker-cli` プラグイン (または docker 同梱のベースイメージ) と組み合わせると、cocoon e2e ワークフロー側の `docker buildx bake` と同等の操作 (`docker buildx version` / `buildx build --cache-from=type=gha` / マルチプラットフォーム build) がコンテナ内から直接行えるようになります。`[plugins.versions]` 配下の `docker-buildx = { pin = "..." }` を省略するとインストールスクリプトが `docker/buildx` の `releases/latest` リダイレクトから最新タグを取得します。

### 変更

- **BREAKING**: `cocoon init` および `cocoon plugin pin --write` の `[plugins.versions]` 出力形式を **インラインテーブル形式** (`[plugins.versions]` 1 つ + `go = { pin = "1.23.4" }` 形式の行) に変更しました。読み込みは subsection 形式 (`[plugins.versions.<id>]`) と inline 形式の両方を受理しますが、`cocoon plugin pin --write` は legacy subsection が残っている workspace.toml に対しては実行を拒否します (`<id> = { pin = "..." }` 形式に書き換えてから再実行してください)。既存ファイルは引き続きロードされ、`cocoon init` または `cocoon plugin pin --write` で再生成するとマイグレーションされます。
- **BREAKING**: `plugin.toml` の `[metadata]` に必須フィールド `url` を追加し、description から `... (https://...)` 形式の URL 埋め込みを廃止しました。`cocoon init` の version_capable プラグイン向けバージョン入力プロンプトは、各プラグインの上流 URL を説明文の直下に独立した行で表示するようになり、ユーザーは入力前にその URL を開いて有効なバージョン文字列を確認できます。`cocoon plugin show` には `url:` 行が追加され、`cocoon plugin list` には `URL` 列が追加されます。`cocoon plugin scaffold` には `--url` フラグ (`--non-interactive` 時は必須) と対話式 URL 入力プロンプトが追加され、`--description` に URL を括弧で含める必要はなくなりました。`~/.cocoon/plugins/` または `<project>/.cocoon/plugins/` の自作プラグインは `[metadata]` に `url = "https://..."` を追加する必要があります (未設定だと `url must not be empty` で読み込み失敗)。

### 削除

- **BREAKING**: `custom-ps1` プラグインを撤去しました。`starship` が bash / zsh / fish すべてで `custom-ps1` 相当のプロンプト機能を 1 つの宣言的設定でカバーするため (bash 専用だった `custom-ps1` を維持する理由が無くなった)。`[plugins].enable = ["custom-ps1"]` を残したワークスペースは `unknown plugin` で validation エラーになります。`"starship"` に置き換える (または該当エントリを削除する) して `cocoon gen` を再実行してください。

## [0.3.0] - 2026-05-13

### 追加

- `cocoon init` に **ポートフォワード入力プロンプト** を追加。ユーザーが値を入力した場合のみアクティブな `[ports]` ブロックを書き出し、空 Enter で見送るとコメントアウト済みの `# [ports]` 雛形だけが残る (後から有効化できるようにセクション自体は発見可能なまま)。非対話パス用に `--ports <values>` フラグも追加。受理する short-form は `[ports].forward` の全形式 — コンテナ単独 (`3000`)、host:container (`8000:8000`)、範囲 (`3000-3005:3000-3005` / `9090-9091:8080-8081`)、IPv4/IPv6 バインド (`127.0.0.1:8001:8001`、`[::1]:80:80`)、プロトコル (`6060:6060/udp`) — を `cocoon gen` と同じ regex + 数値範囲 + IP リテラル検証で受理するので、init が通した文字列は必ず gen でも通る。対話プロンプトでの拒否メッセージは i18n catalog 経由で出るので、`LANG=ja_*` 環境では日本語で表示される。`--ports` フラグの usage error は他フラグ (`--service-name` / `--image` / `--username` 等) と同じく英語のままで一貫させている。
- CLI 出力をセマンティック色分け: エラーは赤、警告は黄、成功メッセージ (ファイル生成・更新完了など) は緑、お知らせ (アップデート通知など) はシアン、見出し・ラベルは太字、`cocoon self-update` の `downloading ...` 進捗行は dim 表示。対象は `cocoon` 自体のエラー出口・`cocoon gen` / `cocoon init` / `cocoon self-update` / `cocoon plugin show|pin`・ブートストラップ用 `install.sh`・プラグイン install スクリプト (`internal/plugin/catalog/*/install.sh`)。`NO_COLOR` (https://no-color.org) と `FORCE_COLOR` をサポートし、stderr が TTY でない場合は自動で色を抑制します。
- アップデート通知: `cocoon <cmd>` 実行時に GitHub Releases を 1 日 1 回チェックし、新しいリリースがあればシアン色の 1 行通知を stderr に出力します (`A new version vX.Y.Z is available (current: vA.B.C). Run \`cocoon self-update\` to upgrade.`)。結果は `~/.cache/cocoon/update_check.json` にキャッシュ (`$XDG_CACHE_HOME` を尊重)。`cocoon version` / `cocoon self-update` / `cocoon help` / `--version` 実行時、stderr が TTY でない時、`COCOON_NO_UPDATE_CHECK=1` 設定時、およびネットワーク / キャッシュ I/O のエラー時はスキップ (silent fail) なので、通知のためにコマンド本体が止まることはありません。
- `cocoon gen` が `[home_files].files` の各エントリをホスト側 (`~/<rel>`) で mode `0600` の空ファイルとして自動 touch するようになった (idempotent — 既存ファイルは触らず、シンボリックリンクは尊重、既存ディレクトリは `rm -rf <path>` を案内するエラーになる)。併せて生成された `devcontainer.json` の `initializeCommand` でも同等の touch が走るので、VS Code「Reopen in Container」ユーザーは `cocoon gen` を介さなくても準備される。これまでファイル不在のまま `docker compose up` すると Docker が bind source を空ディレクトリとして自動作成してしまい、ファイル前提のリーダーが silent failure を起こしていた問題を解消する。
- `cocoon gen` の終了時に `[home_files]` の各ファイルを `~/<rel>` 形式で列挙する「Host files for [home_files]:」notice を表示。VS Code Dev Containers を経由しない (compose 直叩きの) 開発者が `docker compose up` 前にホスト側のファイル存在を確認できるようにする。
- `cocoon gen` をコンテナ内 (`/.dockerenv` 存在) で実行し、かつ `[home_files]` が非空の場合に stderr に警告を出す。compose のソースは `${HOME:?…}` 補間なので後から `docker compose up` をホストで実行すれば bind 自体は解決されるが、touch はコンテナ内 HOME に対して走ってしまう点を明示する (gen 自体は続行)。
- `[container].image` の選択肢を従来の `ubuntu` / `debian` に加えて 5 種の言語ランタイム公式イメージに拡張: `node` (`26-bookworm-slim` / `24-bookworm-slim` / `22-bookworm-slim`)、`python` (`3.14-slim-bookworm` / `3.13-slim-bookworm` / `3.12-slim-bookworm`)、`golang` (`1.26.3-bookworm` / `1.26-bookworm` / `1.25-bookworm` / `1.24-bookworm`)、`rust` (`1.95-bookworm` / `1.94-bookworm` / `1.93-bookworm`)、`denoland/deno` (`debian-2.7.14` / `debian-2.6.10` / `debian-2.5.7`)。すべて Debian (bookworm) ベース。image id は DockerHub の **正式名称** をそのまま記述します (`go` ではなく `golang`、deno は vendor namespace 込みで `denoland/deno`) — workspace.toml だけ見れば FROM 行が一意に決まり、cocoon 側のエイリアス解決は不要。言語ランタイムイメージを選ぶと apt インストール 1 ステップを省ける代わりに FROM レイヤーが少し大きくなります。
- `cocoon init` のインタラクティブピッカーが 7 種のイメージを提示し、選んだイメージごとの推奨候補がバージョン選択肢として並びます。非対話パスは `--image <id>` / `--image-version <tag>`。
- `cocoon init` のバージョン選択を、推奨候補を Tab キーで循環できる **1 画面テキスト入力** に変更。候補を Tab で送るか、任意の正しい形式のタグを直接入力できます (例: `golang:1.26.4-bookworm` を新パッチ公開日にすぐ pin)。非対話パス (`--image-version <tag>`) も同様の集合を受理。

### 変更

- 生成 `devcontainer.json` の `initializeCommand` が `${HOME:?…}` 由来のパスを全て二重引用符で quote し、`dirname --` を使うようになった。これにより `$HOME` がスペースを含むホスト (macOS の `/Users/Jane Doe` 等) で word-split しない。既存の `[certificates]` mkdir ステップと、新規 `[home_files]` touch ステップの両方に適用される。既存の `.devcontainer/devcontainer.json` は `cocoon gen` で再生成してください。
- 生成 `docker-compose.yml` の `[home_files]` bind ソースが、`cocoon gen` 実行時の絶対パス展開から `${HOME:?HOME must be set on the host}/<rel>` 形式に変わった。gen を実行した環境と `docker compose up` を実行するホストが異なっていても compose が機能する (両者の `$HOME` が一致している必要が無くなる)。`HOME` 未設定のホストで up したときの failure mode は、サイレントな `/<rel>` 折りたたみではなく明確な shell エラーになる。既存の `.devcontainer/docker-compose.yml` は `cocoon gen` で再生成して新形式に追従させてください。
- `image_version` の whitelist 厳格チェックを撤廃。Docker タグ文字集合 (英数字・ドット・アンダースコア・ハイフン、スラッシュ / コロン禁止) の形式チェックだけに緩和し、上流レジストリが公開するパッチ・新マイナーをすぐに pin できるようにしました (例: `golang:1.26.4-bookworm`)。`SupportedImageVersions` は `cocoon init` の推奨候補と `docs/configuration.md` の推奨タグ表に位置づけが変わります。タグがレジストリに実在するかは `docker pull` (ビルド時) に委ねます。
- **BREAKING**: `[container].os` / `os_version` を `[container].image` / `image_version` にリネームしました。サポート対象が 2 種の Linux ディストロから 7 種のイメージに広がったため「OS」という名前は実態と乖離しています。マイグレーション: `os = "ubuntu"` → `image = "ubuntu"`、`os_version = "26.04"` → `image_version = "26.04"`。旧キーを残した `workspace.toml` を読み込ませると validator がリライト例入りの fail-fast エラーを出すので、ファイル単位で 1 回の置換で済みます。
- **BREAKING**: `cocoon init` の `--os` / `--os-version` フラグを `--image` / `--image-version` にリネーム。旧フラグの alias は提供しないので、CI で旧フラグを固定指定している箇所は置換が必要です。
- **BREAKING**: 生成 `Dockerfile` の ARG 名 `OS_IMAGE` / `OS_VERSION` と、対応する `.env` / docker-compose の補間キーを `IMAGE` / `IMAGE_VERSION` にリネーム。cocoon の外側でこれらに依存していた箇所 (例: `docker build --build-arg OS_IMAGE=...` を自分で叩いていた等) は併せて更新してください。
- `image = "golang"` と `[plugins].enable = ["go"]` の併用、および `image = "rust"` と `[plugins].enable = ["rust"]` の併用を validation エラーで reject するようにしました。go プラグインは `/usr/local/go` をベースイメージごと上書き、rust プラグインは `$HOME/.cargo/bin` を PATH 先頭に挿入してベースを死蔵させるため、両方有効にすると docker-build 時間を浪費するだけで実行時の挙動は変わりません。ベースイメージかプラグインのどちらか一方を選んでください。エラーメッセージには具体的なリライト案が含まれます。

### 修正

- `cocoon gen` で生成される `.devcontainer/devcontainer.json` に `"forwardPorts": [3000]` がハードコードで付与される問題を修正。`[ports]` も `[devcontainer].forward_ports` 上書きも未設定のときは `forwardPorts` キー自体を出力しないようになり、VS Code の「Ports」パネルや `docker compose ps` にユーザーが宣言していないポートが現れない。`[ports].forward = [...]` か `cocoon init --ports ...` で明示的に opt-in したワークスペースには影響なし。既存の `.devcontainer/devcontainer.json` は `cocoon gen` で再生成して新挙動に追従させてください。
- UDP 限定の `[ports].forward` エントリ (short form `"6060:6060/udp"` や long form `{ target = 53, protocol = "udp" }`) を `devcontainer.json` の `forwardPorts` に流さないように修正。VS Code の port tunnel は TCP only なので UDP を登録しても Ports パネルに出るだけで実際には転送できない。今後はレンジや mode=host のスキップと同じ形式で 1 行 warning を出してスキップする (compose 側の `ports:` には引き続き UDP として正しく反映される)。
- アップデート通知の TTL チェックがウォールクロック巻き戻しで固まる問題を修正。キャッシュの `checked_at` が「未来」に書き込まれていた場合 (タイムゾーン変更を跨いでサスペンドした、NTP で進んだ時計を補正した、など) も stale 扱いとして次回呼び出し時に再フェッチするようになった。従来は未来タイムスタンプを尊重してしまい、ウォールクロックが追いつくまで通知が抑止されていた。
- GitHub 不達時にサブコマンドが最大 30 秒待たされる問題を修正。アップデート通知のネットワーク呼び出しに 2 秒のタイムアウトを設けたので (従来は `release.DefaultTimeout` の 30 秒)、`api.github.com` が応答しない場合でも数秒で silent-fail 経路に落ちて本来のサブコマンドが動き出す。
- **セキュリティ**: `[home_files].files` の各パスセグメントを `[A-Za-z0-9._/-]+` に制限するようにした。シェル特殊文字 (`$`、バッククォート、`;`、`&`、`|`、`<`、`>`、`*`、`?`、`!`、引用符、バックスラッシュ、空白) は validation 時に reject されるため、repo 提供の `workspace.toml` から生成された `initializeCommand` 経由でホストシェルへコマンド注入される経路を塞ぐ。従来から conventional な dotfile 名のみを使っていたワークスペースには影響しない。

### 削除

- **BREAKING**: `[container].ubuntu_version` (v0.2.0 で deprecated 化していたもの) を撤去。strict TOML パーサが unknown key として reject します。マイグレーション: `image = "ubuntu"` / `image_version = "..."` に直接リライト (v0.2 の `ubuntu_version` → `os` / `os_version` の中間段階は経由しなくて構いません)。

## [0.2.0] - 2026-05-11

### 追加

- `install.sh` に `COCOON_API_BASE` (デフォルト `https://api.github.com`) と `COCOON_RELEASE_BASE` (デフォルト `https://github.com`) の上書き入力を追加。GitHub Enterprise Server やローカルミラー経由でも公開インストーラを利用可能。
- `install.sh` に `COCOON_API_TOKEN` を追加。GitHub API 呼び出し時に Bearer トークンとして送られ、anonymous 60 req/hour のレート制限 (CI のように同一 runner IP プールを共有する環境でぶつかりやすい) を回避できる。`curl ... | sh` を 1 回だけ手で叩く一般ユーザは設定不要。
- コンテナ内 `/home/<user>/.cocoon` に named volume `cocoon` をマウント。ユーザー個人のシェル設定をコンテナリビルドを跨いで永続化する。コンテナの rc (bash / zsh / fish) が起動時に `~/.cocoon/.shellrc` (fish は `~/.cocoon/.shellrc.fish`) を自動 source するので、コンテナ内で編集した内容は `docker compose down && up --build` を跨いでも残る (リセットは `down -v` のみ)。
- `cocoon init --plugin-versions=<id>=<ref>,...` を追加。1 コマンドで `[plugins] enable` と `[plugins.versions]` の両方を出力できる。各 `<id>` は `--plugins` に含まれ、かつ `version_capable` である必要があり、重複は不可。これまで `cocoon plugin pin` の出力を手で貼り付けていた運用を置き換える。
- `cocoon plugin pin --write` を追加。`workspace.toml` の `[plugins.versions.<id>]` ブロックを直接挿入・置換する。行ベースのミューテータが対象ブロック外のコメント・空行を保持するため、既存ファイルを安全に編集できる。`--write` 無しの stdout-only 動作はデフォルトのまま。`[plugins.versions]` 直下に任意の key 代入 (例: `<id> = "..."` や `<id> = { ... }`) がある場合は重複ブロック追加を避けるため usage error で停止する。
- `workspace.toml` に新セクション `[certificates]` を追加。`enable = true` のとき `~/.cocoon/certs/*.crt` を build 時にコンテナイメージへ自動取り込み、デフォルト (セクション不在 or `enable = false`) では生成された `Dockerfile` / `docker-compose.yml` / `devcontainer.json` に **cert 関連の配線が一切乗らない** (additional_contexts も RUN --mount=type=bind も initializeCommand も SSL_CERT_FILE ENV も出ない)。社内 CA を扱わないチームは corp-CA 機構ゼロの成果物を commit できる。有効時は compose 側で `additional_contexts: cocoon_user_certs: ${HOME:?…}/.cocoon/certs`、Dockerfile 側で `RUN --mount=type=bind,from=cocoon_user_certs …` により他の apt 操作より前に trust store へマージするため、TLS インターセプトが行われる（プライベート CA を要する）ネットワーク環境でも build が成立する。
- `cocoon init --certificates` / `--no-certificates` フラグ + 対話プロンプトで上記セクションを切り替え可能。有効化時は生成 `workspace.toml` に `[certificates] enable = true` が出力され、無効時はセクション省略 + コメントテンプレートで後から有効化する手順を案内する。
- 生成 `.devcontainer/devcontainer.json` の `initializeCommand: "mkdir -p ${HOME:?…}/.cocoon/certs"` は `[certificates]` 有効時のみ出力される。有効化済みワークスペースの VS Code Dev Containers ユーザーは cocoon バイナリ無しでもホスト側ディレクトリが build 前に自動作成される。`docker compose build` を直接実行するユーザー (CI 等) はこのフックを通らないため、初回のみホスト側で `mkdir -p ~/.cocoon/certs` を実行する必要がある。
- `cocoon gen` 実行時にホスト側 `~/.cocoon/certs/` (パーミッション 0700) を不在なら自動作成し、社内 / プライベート CA の `.crt` 配置先を案内するメッセージを出力する — ただし `[certificates] enable = true` のときのみ。無効ワークスペースではホスト側への副作用も notice 出力も発生しない。
- 生成 compose の `additional_contexts` と devcontainer の `initializeCommand` で `${HOME:?…}` パラメータ展開を使用。`HOME` 未設定環境では明示的なエラーで fail-fast し、`/.cocoon/certs` への path collapse による sub debug が発生しないようにした。

### 変更

- `cocoon plugin scaffold` の対話プロンプト「install_user.sh も生成する?」に複数段落の説明を追加。root + user 分割の趣旨、付けるべきケース／付けないケース、典型例として starship を提示する。EN / JA 両プロンプトカタログを更新。
- `cocoon gen` がプラグインカタログを `~/.cocoon/cache/build-context/` に展開する処理を廃止。有効化された各プラグインの `install.sh` (および存在すれば `install_user.sh`) は生成 `.devcontainer/Dockerfile` 内へシングルクオートの bash heredoc で直接埋め込まれ、`docker-compose.yml` から `additional_contexts: plugins:` も削除した。これによりビルドはプロジェクトツリー以外を必要とせず、ホストでも dev コンテナ内でも同じように `cocoon gen` を実行できる (従来はキャッシュがホスト `$HOME` 配下に置かれる前提のためビルドは必ずホストで行う必要があった)。残存する `~/.cocoon/cache/build-context/` ディレクトリは再作成されないので、不要なら `rm -rf ~/.cocoon/cache/build-context` で手動削除できる。
- **BREAKING**: `cocoon plugin scaffold` の `--plugins-dir` デフォルトを `./plugins` から `<workspace>/.cocoon/plugins` (`workspace.toml` から自動検出) に変更。`--plugins-dir` 未指定かつ cocoon プロジェクト外で実行した場合は `./plugins/<id>/` に黙って書き込む代わりに actionable error で停止する。明示的に上書きするには `--plugins-dir <path>` を渡す。
- **BREAKING**: TLS 証明書自動取り込みの参照元を `<project>/certs/*.crt` から `~/.cocoon/certs/*.crt` に変更し、機能自体を `[certificates] enable = true` による opt-in 化 (デフォルト off)。移行手順: `workspace.toml` に `[certificates]\nenable = true` を追加し、`mkdir -p ~/.cocoon/certs && mv ./certs/*.crt ~/.cocoon/certs/` を実行、続いて `cocoon gen` を再実行。プロジェクト直下の `certs/` ディレクトリはもはやスキャンされず、ワークスペースが opt-in しない限り cert 配線も生成されない。

### 修正

- `install.sh` が macOS 上で動作するように修正。これまで darwin サポートを宣言していたにもかかわらず Linux coreutils の `sha256sum` を直接呼び出していたため、macOS では `curl ... | sh` が `missing required tool: sha256sum` で停止していた。`sha256sum` が無い環境では `shasum -a 256` にフォールバックする。
- `[install].build_args` を `install.sh` と `install_user.sh` で対称に扱うよう修正。これまでジェネレータは `ARG <name>` 行を `install.sh` の RUN の直前にしか出力していなかったため、`install_user.sh` のみのプラグイン（`install.sh` なし）+ `build_args` の組み合わせでは `${<name>}` がビルド時に空文字に展開されていた。修正後はプラグインごとに 1 回 `ARG <name>` を「先に走る hook」の直前に出力し、両 hook の per-RUN env prefix から build-arg 値を参照できるようにした。ARG のスコープは stage 全体なので 1 回の宣言で両 RUN をカバーでき、両 hook を持つプラグインで重複宣言は発生しない。
- 生成される `docker-compose.yml` の `[workspace] mount_root` 解決を修正。docker-compose は bind mount の相対パスを compose ファイルがあるディレクトリ (`.devcontainer/`) 基準で解決するため、従来の出力は 1 段浅かった。`mount_root = ".."` ではプロジェクトルートしかマウントされず兄弟リポジトリが見えていなかったし、`mount_root = "."` では `.devcontainer/` 自身がマウントされていた。両ケースとも `..` を 1 段足した形で出力されるようになり、本来の対象ディレクトリにマウントされるようになった。
- `install.sh` を持たず `[install.env]` のみを定義したプラグイン (env-only プラグイン) で `ENV` ディレクティブが生成 Dockerfile から silently drop されていた問題を修正。env ブロックを独立したスニペットとして出力し、env 変数が確実にイメージに反映されるようにした。
- カタログプラグイン `claude-code` / `copilot-cli` が `[install.env]` で `~/.local/bin` を `PATH` に追加するように修正。これにより、`uv` 等の他プラグインに依存することなくインストールされた CLI が対話シェルから即時利用可能になる。
- カタログプラグイン `go` に `build-essential` (gcc / make) の apt インストールを追加。これにより cgo ビルドや native 依存ツールの `go install` がそのまま動作する。

### 削除

- **BREAKING**: `cocoon plugin remove` サブコマンドを削除。実装は `os.RemoveAll` の薄いラッパーで `rm -rf <overlay>` と完全に等価だった。移行手順: `cocoon plugin remove <id> --scope user` を `rm -rf ~/.cocoon/plugins/<id>` (project スコープなら `<workspace>/.cocoon/plugins/<id>`) に置き換える。
- **BREAKING**: `cocoon plugin add` サブコマンドを削除。実装は埋め込みプラグインを書き込み可能な overlay にコピーするだけだったが、「add」という名前が「enable」と誤読されやすかった (LayeredFS のおかげで `[plugins].enable` に id を並べるだけで埋め込みカタログは有効化される)。移行手順: 埋め込みプラグインを使うだけなら `workspace.toml` の `[plugins].enable` に id を列挙する。改変したい場合のサポート手順は `cocoon plugin scaffold <new-id>` で新規 id を作りロジックを移植すること。cocoon リポジトリのクローン（または GitHub Release のソース tarball）を持っているなら `cp -r internal/plugin/catalog/<id> ~/.cocoon/plugins/<id>/` が近道だが、単体バイナリでインストールした場合は embedded ソースがディスク上に存在しないためこの近道は使えない。`add` が呼んでいた `plugin.Materialize` ヘルパも併せて削除。
- **BREAKING**: `cocoon config` 名詞グループを削除 (`get` / `list` / `volumes` / `plugin-get` / `plugin-list` / `plugin-volumes` / `plugins-table` / `validate-workspace` / `validate-plugins` / `has-section` / `list-sidecars` / `dump-devcontainer` / `dump-repositories` / `repositories` / `format-repositories`)。これらは v0.1.0 で全廃された bash entry-point スクリプト用の低レベル TOML アクセサで、cocoon 内部では既に未使用。`cocoon config` でスクレイプしていた外部スクリプトは専用の TOML パーサ (`tomlq` / `taplo` や小さな Go / Python ヘルパ) に切り替えてください。

## [0.1.0] - 2026-05-09

### 追加

- `cocoon init` を追加。サービス名・ユーザー名・OS・OS バージョン・ログインシェル・マウント範囲・devcontainer 出力切替・エイリアスバンドル・apt カテゴリ・プラグインを対話で選んで `workspace.toml` を生成。
- 非対話用フラグ (`--yes`, `--service-name`, `--username`, `--os`, `--os-version`, `--shell`, `--mount-root`, `--devcontainer`, `--no-devcontainer`, `--apt-categories`, `--plugins`, `--alias-bundles`, `--force`) を追加。CI やスクリプトから TTY なしで `cocoon init` を駆動可能。
- 生成 `workspace.toml` にローカライズされたインラインコメントとコメントアウト済セクション雛形を追加し、ファイル内で機能を発見できるようにする。
- `cocoon gen` を追加。`workspace.toml` から `.devcontainer/{Dockerfile, docker-compose.yml, docker-entrypoint.sh, .env, devcontainer.json}` を生成。
- `cocoon plugin` 名詞グループを追加 (`list` / `show` / `add` / `remove` / `pin` / `scaffold` の 6 サブコマンド)。プラグインの埋め込みカタログと `LayeredFS` (project > user > embedded) による上書きをサポート。
- `cocoon config` 名詞グループを追加 (`get` / `list` / `volumes` / `plugin-get` / `plugin-list` / `plugin-volumes` / `plugins-table` / `validate-workspace` / `validate-plugins` / `has-section` / `list-sidecars` / `dump-devcontainer` / `dump-repositories` / `repositories` / `format-repositories`)。
- `cocoon self-update` を追加。GitHub リリースからのダウンロード、SHA256 検証、atomic rename による差し替えに対応。
- `cocoon version` を追加。
- `cocoon init` で選択できる apt カテゴリ 10 種 (`text-editors`, `vcs`, `utilities`, `compression`, `build`, `search`, `network`, `monitoring`, `python3`, `json-yaml`) を追加。
- `cocoon init` で選択できるエイリアスバンドル 3 種 (`git`, `ls`, `docker`) を追加。`[container.shell] aliases` にマージされる。
- Dockerfile heredoc によるシェル rc 注入を追加。`[container.shell] env` と `aliases` がイメージビルド時に `~/.bashrc` / `~/.zshrc` / `~/.config/fish/config.fish` へ直接反映される。
- `COMPOSE_PROJECT_NAME` をプロジェクトディレクトリの basename から導出するように変更。docker compose の namespace がホストディレクトリと一致する。
- 国際化 (英語 / 日本語) カタログを追加。CLI プロンプト・エラーメッセージ・`workspace.toml` インラインコメントすべてを `WORKSPACE_LANG` / `LC_ALL` / `LC_MESSAGES` / `LANG` で切替可能。

[Unreleased]: https://github.com/sukekyo26/cocoon/compare/v0.22.2...HEAD
[0.22.2]: https://github.com/sukekyo26/cocoon/compare/v0.22.1...v0.22.2
[0.22.1]: https://github.com/sukekyo26/cocoon/compare/v0.22.0...v0.22.1
[0.22.0]: https://github.com/sukekyo26/cocoon/compare/v0.21.5...v0.22.0
[0.21.5]: https://github.com/sukekyo26/cocoon/compare/v0.21.4...v0.21.5
[0.21.4]: https://github.com/sukekyo26/cocoon/compare/v0.21.3...v0.21.4
[0.21.3]: https://github.com/sukekyo26/cocoon/compare/v0.21.2...v0.21.3
[0.21.2]: https://github.com/sukekyo26/cocoon/compare/v0.21.1...v0.21.2
[0.21.1]: https://github.com/sukekyo26/cocoon/compare/v0.21.0...v0.21.1
[0.21.0]: https://github.com/sukekyo26/cocoon/compare/v0.20.5...v0.21.0
[0.20.5]: https://github.com/sukekyo26/cocoon/compare/v0.20.4...v0.20.5
[0.20.4]: https://github.com/sukekyo26/cocoon/compare/v0.20.3...v0.20.4
[0.20.3]: https://github.com/sukekyo26/cocoon/compare/v0.20.2...v0.20.3
[0.20.2]: https://github.com/sukekyo26/cocoon/compare/v0.20.1...v0.20.2
[0.20.1]: https://github.com/sukekyo26/cocoon/compare/v0.20.0...v0.20.1
[0.20.0]: https://github.com/sukekyo26/cocoon/compare/v0.19.0...v0.20.0
[0.19.0]: https://github.com/sukekyo26/cocoon/compare/v0.18.0...v0.19.0
[0.18.0]: https://github.com/sukekyo26/cocoon/compare/v0.17.2...v0.18.0
[0.17.2]: https://github.com/sukekyo26/cocoon/compare/v0.17.1...v0.17.2
[0.17.1]: https://github.com/sukekyo26/cocoon/compare/v0.17.0...v0.17.1
[0.17.0]: https://github.com/sukekyo26/cocoon/compare/v0.16.0...v0.17.0
[0.16.0]: https://github.com/sukekyo26/cocoon/compare/v0.15.7...v0.16.0
[0.15.7]: https://github.com/sukekyo26/cocoon/compare/v0.15.6...v0.15.7
[0.15.6]: https://github.com/sukekyo26/cocoon/compare/v0.15.5...v0.15.6
[0.15.5]: https://github.com/sukekyo26/cocoon/compare/v0.15.4...v0.15.5
[0.15.3]: https://github.com/sukekyo26/cocoon/compare/v0.15.2...v0.15.3
[0.15.2]: https://github.com/sukekyo26/cocoon/compare/v0.15.1...v0.15.2
[0.15.1]: https://github.com/sukekyo26/cocoon/compare/v0.15.0...v0.15.1
[0.15.0]: https://github.com/sukekyo26/cocoon/compare/v0.14.2...v0.15.0
[0.14.2]: https://github.com/sukekyo26/cocoon/compare/v0.14.1...v0.14.2
[0.14.1]: https://github.com/sukekyo26/cocoon/compare/v0.14.0...v0.14.1
[0.14.0]: https://github.com/sukekyo26/cocoon/compare/v0.13.0...v0.14.0
[0.13.0]: https://github.com/sukekyo26/cocoon/compare/v0.12.0...v0.13.0
[0.12.0]: https://github.com/sukekyo26/cocoon/compare/v0.11.0...v0.12.0
[0.11.0]: https://github.com/sukekyo26/cocoon/compare/v0.10.2...v0.11.0
[0.10.2]: https://github.com/sukekyo26/cocoon/compare/v0.10.1...v0.10.2
[0.10.1]: https://github.com/sukekyo26/cocoon/compare/v0.10.0...v0.10.1
[0.10.0]: https://github.com/sukekyo26/cocoon/compare/v0.9.2...v0.10.0
[0.9.2]: https://github.com/sukekyo26/cocoon/compare/v0.9.1...v0.9.2
[0.9.1]: https://github.com/sukekyo26/cocoon/compare/v0.9.0...v0.9.1
[0.9.0]: https://github.com/sukekyo26/cocoon/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/sukekyo26/cocoon/compare/v0.7.6...v0.8.0
[0.7.6]: https://github.com/sukekyo26/cocoon/compare/v0.7.5...v0.7.6
[0.7.5]: https://github.com/sukekyo26/cocoon/compare/v0.7.4...v0.7.5
[0.7.4]: https://github.com/sukekyo26/cocoon/compare/v0.7.3...v0.7.4
[0.7.3]: https://github.com/sukekyo26/cocoon/compare/v0.7.2...v0.7.3
[0.7.2]: https://github.com/sukekyo26/cocoon/compare/v0.7.1...v0.7.2
[0.7.1]: https://github.com/sukekyo26/cocoon/compare/v0.7.0...v0.7.1
[0.7.0]: https://github.com/sukekyo26/cocoon/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/sukekyo26/cocoon/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/sukekyo26/cocoon/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/sukekyo26/cocoon/compare/v0.3.1...v0.4.0
[0.3.1]: https://github.com/sukekyo26/cocoon/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/sukekyo26/cocoon/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/sukekyo26/cocoon/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/sukekyo26/cocoon/releases/tag/v0.1.0
