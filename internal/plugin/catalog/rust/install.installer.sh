#!/usr/bin/env bash
# Install Rust toolchain via rustup (https://github.com/rust-lang/rustup)
#
# rustup itself adds `. "$HOME/.cargo/env"` to ~/.profile, ~/.bashrc and
# ~/.zshenv, and conf.d/rustup.fish for fish, so this script writes no rc
# line of its own (it would duplicate rustup's).
set -euo pipefail

curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --retry-delay 2 --retry-all-errors \
  https://sh.rustup.rs -o /tmp/rust-install.sh
sh /tmp/rust-install.sh -y --default-toolchain stable --component clippy --component rustfmt
rm /tmp/rust-install.sh
