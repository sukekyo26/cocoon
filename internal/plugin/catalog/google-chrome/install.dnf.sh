#!/usr/bin/env bash
# Install Google Chrome (https://www.google.com/chrome/) from Google's official
# rpm repository. Chrome for Linux ships amd64 only (this plugin is in
# e2e/arm64-exclude.txt).
#
# gpgcheck=1 makes dnf refuse a package that is not signed with gpgkey's key.
# priority=10 is that of Amazon Linux's own repositories, so the newer version
# wins, as with apt.
set -euo pipefail

cat >/etc/yum.repos.d/google-chrome.repo <<'EOF'
[google-chrome]
name=Google Chrome
baseurl=https://dl.google.com/linux/chrome/rpm/stable/x86_64
enabled=1
gpgcheck=1
gpgkey=https://dl.google.com/linux/linux_signing_key.pub
skip_if_unavailable=0
priority=10
EOF

dnf install -y --setopt=install_weak_deps=False --allowerasing google-chrome-stable
