<!--
Release PR: develop → main. Authored by the version-bump / pr-create skills, not by hand.
Title MUST be `feat: release vX.Y.Z` (Conventional Commits). The CHANGELOG + VERSION
PR into develop is titled `chore: prepare release vX.Y.Z` so the two stay distinct.
On merge, the VERSION change triggers `.github/workflows/release.yml`:
tag vX.Y.Z → cross-compile → SHA256SUMS → gh release.

Normal feature / fix PRs use the default `.github/pull_request_template.md` instead.
-->

## Release

`vA.B.C` → `vX.Y.Z`
<!-- Normally a patch bump, even with Added or BREAKING entries. Minor / major only when the user decides. -->

## Released changes
<!-- Mirror, verbatim, the `## [X.Y.Z]` section just added to CHANGELOG.md / docs/CHANGELOG.ja.md.
     Keep only the categories that actually have entries; delete the empty ones.
     Categories are Added / Changed / Fixed / Removed only — no Security heading
     (security fixes live under Fixed with a `**Security**:` prefix). -->

### Added
-

### Changed
-

### Fixed
-

### Removed
-

## Breaking changes
<!-- List each BREAKING entry and its migration path
     (config key / flag / API surface + the rewrite users follow), or write "None". -->
None

## Release checklist
- [ ] `VERSION` and `internal/version/version.go` bumped to `X.Y.Z` in lockstep
- [ ] `## [X.Y.Z] - YYYY-MM-DD` added to **both** `CHANGELOG.md` and `docs/CHANGELOG.ja.md`; `[Unreleased]` left in place but empty; compare links updated in both
- [ ] `[Unreleased]` reviewed for the net diff — counterbalanced / out-of-scope entries removed (changelog skill)
- [ ] `just ci` green locally
- [ ] On merge, `release.yml` tags `vX.Y.Z` and publishes the GitHub release
