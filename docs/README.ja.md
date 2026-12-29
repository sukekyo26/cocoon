<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/cocoon-dark.svg">
    <img alt="cocoon" src="assets/cocoon-light.svg" width="480">
  </picture>
</h1>

[![Go CI](https://github.com/sukekyo26/cocoon/actions/workflows/go-ci.yml/badge.svg)](https://github.com/sukekyo26/cocoon/actions/workflows/go-ci.yml)
[![E2E](https://github.com/sukekyo26/cocoon/actions/workflows/e2e.yml/badge.svg)](https://github.com/sukekyo26/cocoon/actions/workflows/e2e.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](../LICENSE)

[English README](../README.md)

**1 つの設定ファイルから、Docker の開発環境を作る道具です。**

`Dockerfile` も `docker-compose.yml` も、自分で書きません。`cocoon.toml` に要る物を書いて `cocoon gen` を実行すると、`.devcontainer/` が全部できます。設定を変えるときも、`cocoon.toml` を直して、書き出しとビルドをやり直します。

> [!WARNING]
> **プロジェクトステータス：alpha（v0.x）。** コマンド・設定ファイル・プラグインの書き方は、どのリリースでも変わることがあります。上げる前に [CHANGELOG](CHANGELOG.ja.md) を見てください。

## なぜ cocoon を使うのか

Docker のファイルを書かずに済むだけでなく、コンテナを作り直しても、ログインや設定は残り、ツールは新しくなります。ツールを入れる部品がプラグインで、組み込みの物は `cocoon plugin list` で見られます。

| コンテナを作り直すときの困りごと | cocoon がすること |
|---|---|
| ログインや設定が消える | プラグインを有効にすると、そのプラグインが残したいディレクトリが名前付きボリュームになる（例：`claude-code` の `~/.claude`） |
| ボリュームに残った古いツールが、新しいイメージの物を隠す | 起動時に、`~/.local` と、プラグインが指定したディレクトリを、新しいイメージの物に更新する。自分で足したファイルは残る |
| ファイルの持ち主がホストとずれて、書き込めない | 起動時に、コンテナのユーザーの UID と GID を、プロジェクトの持ち主に合わせる |

ボリュームと、ホストから共有した所（プロジェクトなど）の外に置いたファイルは、コンテナを作り直すと消えます。`manage.sh clean`・`manage.sh clean volumes`・`docker compose down -v` は、ボリュームも消します。仕組みは[アーキテクチャ](https://sukekyo26.github.io/cocoon/ja/architecture.html)にあります。

## クイックスタート

Linux・macOS 13 以上・WSL2 のどれかと、Docker 23 以上（BuildKit が有効）、`docker compose` v2.18 以上が要ります。

cocoon を `~/.local/bin` に入れます。`PATH` に無ければ足してください。

```bash
curl -fsSL https://raw.githubusercontent.com/sukekyo26/cocoon/main/install.sh | sh
```

プロジェクトのディレクトリで環境を作り、起動します。

```bash
cd ~/projects/myapp
cocoon init                           # cocoon.toml を作る（最初の 1 回だけ）
cocoon gen                            # .devcontainer/ を書き出す
./.devcontainer/manage.sh up          # VS Code なら「Reopen in Container」でもよい
./.devcontainer/manage.sh exec bash   # コンテナの中でシェルを開く
```

`cocoon.toml` を変えたら、`cocoon gen` で書き出し、コンテナを作り直します。

- **VS Code を使うとき**：`cocoon gen` の後に「Rebuild Container」を実行します。ビルドと起動は、VS Code がします。
- **VS Code を使わないとき**：`manage.sh` でビルドして、起動し直します。

  ```bash
  cocoon gen
  ./.devcontainer/manage.sh build
  ./.devcontainer/manage.sh up
  ```

## ドキュメント

| ページ | こんなとき |
|---|---|
| [ホーム](https://sukekyo26.github.io/cocoon/ja/index.html) | 最初の手順を、画面の絵つきで見たい |
| [アーキテクチャ](https://sukekyo26.github.io/cocoon/ja/architecture.html) | 何が書き出され、コンテナの中で何が起きるかを知りたい |
| [cocoon.toml](https://sukekyo26.github.io/cocoon/ja/configuration.html) | `cocoon.toml` に書ける物を調べたい |
| [コマンド](https://sukekyo26.github.io/cocoon/ja/commands.html) | コンテナに入る・作り直す・消すコマンドや、フラグ、CI での使い方を知りたい |
| [プラグイン](https://sukekyo26.github.io/cocoon/ja/plugins.html) | 組み込みに無いツールを、自分で足したい |
| [CHANGELOG](CHANGELOG.ja.md) | リリースごとの変更を見たい |
