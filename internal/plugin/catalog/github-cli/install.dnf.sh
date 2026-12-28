#!/usr/bin/env bash
# Install GitHub CLI (https://github.com/cli/cli) from its official rpm repository.
#
# gpgcheck=1 makes dnf refuse a package that is not signed with gpgkey's key.
# priority=10 is that of Amazon Linux's own repositories, so the newer version
# wins, as with apt.
set -euo pipefail

cat >/etc/yum.repos.d/gh-cli.repo <<'EOF'
[gh-cli]
name=GitHub CLI
baseurl=https://cli.github.com/packages/rpm
enabled=1
gpgcheck=1
gpgkey=https://cli.github.com/packages/githubcli-archive-keyring.asc
skip_if_unavailable=0
priority=10
EOF

dnf install -y --setopt=install_weak_deps=False --allowerasing gh
