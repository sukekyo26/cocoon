---
name: 🐛 Bug report
about: Report a cocoon bug
title: "[BUG] "
labels: ["bug"]
---

## Summary
<!-- Required. What is broken and who hits it, in 1–2 sentences. -->


## Impact
<!-- Optional — agents: required.
     Who hits it and under which settings, how bad it is, and any workaround.
     Severity: blocker (you cannot use cocoon or the container it generates at all) / major (a feature is broken, but a workaround exists) / minor (cosmetic, or only in rare setups).
     If more than one level applies, pick the more severe one. -->
- Who / when:
- Severity:
- Workaround:

## Steps to reproduce
<!-- Required. The minimal commands, starting from the version in Environment. -->
1.
2.

## Expected / Actual
<!-- Required. Paste the real output; trim, but do not paraphrase. -->
Expected:

Actual:

```text
(output here)
```

## Environment
<!-- Required. Paste cocoon.toml below, and only the generated files that matter (e.g. Dockerfile, docker-compose.yml).
     Never paste ~/.cocoon/sudo-password, or the .devcontainer/.env.local of older versions. Mask secret values, e.g. in [container.shell.env]. -->
- cocoon version: <!-- output of `cocoon version`; built from source: branch and commit -->
- OS / arch: <!-- e.g. Linux x86_64 / macOS arm64 / WSL2 -->
- Docker: <!-- `docker --version` -->
- docker compose: <!-- `docker compose version` -->
- Shell: <!-- bash 5.x / zsh 5.x / fish -->
- Locale: <!-- `echo $LANG` -->

```toml
(cocoon.toml content)
```

## Verified / not verified
<!-- Optional — agents: required. What you ran and saw, versus what you read in code or inferred. -->


## Suspected cause
<!-- Optional — agents: required. The root as far as you know, with file:line. Write "None" if not known, and say what is not verified above. -->


## Fix options
<!-- Optional — agents: required. Options with trade-offs; say which you recommend and why. -->


## Acceptance criteria
<!-- Optional — agents: required. The behaviour that shows it is fixed, as a user or a test sees it. -->
- [ ]

## Related
<!-- Optional. Related issues and PRs, and where it was found (a PR, a work ID). -->
