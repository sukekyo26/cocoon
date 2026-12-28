#!/usr/bin/env bash
# Install Docker CLI (client only, to use host Docker daemon via socket mount)
# https://github.com/docker/cli
#
# Docker publishes no rpm for Amazon Linux: EL_RELEASE, which cocoon sets, is the
# Enterprise Linux release whose rpms fit the base image. docker-entrypoint.sh
# gives the container user access to the socket, as with install.apt.sh.
#
# gpgcheck=1 makes dnf refuse a package that is not signed with gpgkey's key.
# priority=10 is that of Amazon Linux's own repositories, so the newer version
# wins, as with apt.
set -euo pipefail

cat >/etc/yum.repos.d/docker-ce.repo <<EOF
[docker-ce]
name=Docker CE
baseurl=https://download.docker.com/linux/centos/${EL_RELEASE}/\$basearch/stable
enabled=1
gpgcheck=1
gpgkey=https://download.docker.com/linux/centos/gpg
skip_if_unavailable=0
priority=10
EOF

dnf install -y --setopt=install_weak_deps=False --allowerasing docker-ce-cli docker-compose-plugin

# The rpm puts the zsh completion where only Debian's zsh looks.
if [ -e /usr/share/zsh/vendor-completions/_docker ]; then
  mkdir -p /usr/share/zsh/site-functions
  ln -sf ../vendor-completions/_docker /usr/share/zsh/site-functions/_docker
fi
