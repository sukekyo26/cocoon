<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/cocoon-dark.svg">
    <img alt="cocoon" src="docs/assets/cocoon-light.svg" width="480">
  </picture>
</h1>

[![Go CI](https://github.com/sukekyo26/cocoon/actions/workflows/go-ci.yml/badge.svg)](https://github.com/sukekyo26/cocoon/actions/workflows/go-ci.yml)
[![E2E](https://github.com/sukekyo26/cocoon/actions/workflows/e2e.yml/badge.svg)](https://github.com/sukekyo26/cocoon/actions/workflows/e2e.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

[日本語版 README](docs/README.ja.md)

**Creates a Docker development environment from one config file.**

You write neither `Dockerfile` nor `docker-compose.yml`. Write what you need in `cocoon.toml` and run `cocoon gen`, and you get everything in `.devcontainer/`. To change something later, edit `cocoon.toml`, then generate and build again.

> [!WARNING]
> **Project status: alpha (v0.x).** Commands, the config file and the plugin format can change in any release. Read the [CHANGELOG](CHANGELOG.md) before you upgrade.

## Why cocoon?

Besides sparing you the Docker files, cocoon keeps your logins and settings and updates your tools when you rebuild the container. Plugins install the tools: `cocoon plugin list` shows the built-in ones.

| Trouble when you rebuild a container | What cocoon does |
|---|---|
| Logins and settings are lost | Enable a plugin, and the directories it wants to keep become named volumes, such as `~/.claude` for `claude-code` |
| Old tools left in a volume hide the new ones in the image | At startup, it updates `~/.local`, and the directories that plugins specify, from the new image. Files you added stay |
| File owners differ from the host, so you cannot write | At startup, it gives the container user the UID and GID of the project's owner |

When the container is recreated, files are lost unless they are in a volume or in a place shared from the host, such as your project. `manage.sh clean`, `manage.sh clean volumes` and `docker compose down -v` delete the volumes too. How it works is in [Architecture](https://sukekyo26.github.io/cocoon/en/architecture.html).

## Quick start

You need Linux, macOS 13 or later, or WSL2, with Docker 23 or later (BuildKit enabled) and `docker compose` v2.18 or later.

Install cocoon in `~/.local/bin`. If that is not in your `PATH`, add it.

```bash
curl -fsSL https://raw.githubusercontent.com/sukekyo26/cocoon/main/install.sh | sh
```

Create the environment in your project's directory, and start it.

```bash
cd ~/projects/myapp
cocoon init                           # create cocoon.toml (only the first time)
cocoon gen                            # generate .devcontainer/
./.devcontainer/manage.sh up          # or "Reopen in Container" in VS Code
./.devcontainer/manage.sh exec bash   # open a shell in the container
```

After you change `cocoon.toml`, generate with `cocoon gen` and recreate the container. Do it either in VS Code or in a terminal, not both.

- **In VS Code**: Run "Rebuild Container" after `cocoon gen`. VS Code builds and starts the container.
- **In a terminal**: Generate, build and start again.

  ```bash
  cocoon gen
  ./.devcontainer/manage.sh build
  ./.devcontainer/manage.sh up
  ```

## Documentation

| Page | When you want to |
|---|---|
| [Home](https://sukekyo26.github.io/cocoon/en/index.html) | Go through the first steps with pictures |
| [Architecture](https://sukekyo26.github.io/cocoon/en/architecture.html) | Know what is generated, and what happens inside the container |
| [cocoon.toml](https://sukekyo26.github.io/cocoon/en/configuration.html) | Look up what you can write in `cocoon.toml` |
| [Commands](https://sukekyo26.github.io/cocoon/en/commands.html) | Look up flags, work with the container, or use cocoon in CI |
| [Plugins](https://sukekyo26.github.io/cocoon/en/plugins.html) | Add a tool that is not built in |
| [CHANGELOG](CHANGELOG.md) | See what changed in each release |
