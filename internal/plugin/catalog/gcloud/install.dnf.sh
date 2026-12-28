#!/usr/bin/env bash
# Install the Google Cloud CLI (https://cloud.google.com/sdk)
# Provides gcloud, gsutil and bq from the official rpm repository. EL_RELEASE,
# which cocoon sets, is the Enterprise Linux release whose rpms fit the base image.
#
# gpgcheck=1 makes dnf refuse a package that is not signed with gpgkey's key.
# priority=10 is that of Amazon Linux's own repositories, so the newer version
# wins, as with apt.
set -euo pipefail

cat >/etc/yum.repos.d/google-cloud-cli.repo <<EOF
[google-cloud-cli]
name=Google Cloud CLI
baseurl=https://packages.cloud.google.com/yum/repos/cloud-sdk-el${EL_RELEASE}-\$basearch
enabled=1
gpgcheck=1
gpgkey=https://packages.cloud.google.com/yum/doc/rpm-package-key.gpg
skip_if_unavailable=0
priority=10
EOF

dnf install -y --setopt=install_weak_deps=False --allowerasing google-cloud-cli
