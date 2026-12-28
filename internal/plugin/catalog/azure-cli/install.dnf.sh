#!/usr/bin/env bash
# Install the Azure CLI (https://learn.microsoft.com/cli/azure) — the `az`
# command — from Microsoft's official rpm repository.
#
# gpgcheck=1 makes dnf refuse a package that is not signed with gpgkey's key.
# priority=10 is that of Amazon Linux's own repositories, so the newer version
# wins, as with apt.
set -euo pipefail

cat >/etc/yum.repos.d/azure-cli.repo <<'EOF'
[azure-cli]
name=Azure CLI
baseurl=https://packages.microsoft.com/yumrepos/azure-cli
enabled=1
gpgcheck=1
gpgkey=https://packages.microsoft.com/keys/microsoft.asc
skip_if_unavailable=0
priority=10
EOF

dnf install -y --setopt=install_weak_deps=False --allowerasing azure-cli
