package generate

// HomeFilesHostPathPrefix is the compose-source prefix for [home_files]
// entries. Uses ${HOME:?…} so docker compose / sh fail fast when HOME is
// unset on the host instead of silently mounting `/<rel>`. Callers append
// `/<rel>` per file. Identical shape to CertsHostPath; a future refactor
// can unify both.
const HomeFilesHostPathPrefix = "${HOME:?HOME must be set on the host}"
