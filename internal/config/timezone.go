package config

import (
	_ "embed"
	"strings"
)

// timezonesFile lists one timezone name per line; an old name is followed by
// the current name that replaces it. The names are those of Go's
// lib/time/zoneinfo.zip. Old means absent from the tzdata package of
// ubuntu:26.04 and debian:13 (2026f), where only tzdata-legacy has it; its
// replacement is the L line of tzdata.zi. Sort the names again by that rule
// when Go brings a new name (a test fails then) or cocoon starts to support a
// newer ubuntu or debian.
//
//go:embed timezones.txt
var timezonesFile string

// timezoneIssue returns the code and args of what is wrong with v as
// [locale].timezone, or "" when every supported image knows the name. An empty
// v sets no TZ, and docker compose replaces a $ reference on the host, so
// neither is looked up. time.LoadLocation is not used because it reads the
// host's zoneinfo first, and its answer would differ between machines.
func timezoneIssue(v string) (string, []any) {
	if v == "" || strings.Contains(v, "$") {
		return "", nil
	}
	for line := range strings.Lines(timezonesFile) {
		name, current, old := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		switch {
		case name != v:
		case old:
			return "err_field_timezone_old", []any{v, current}
		default:
			return "", nil
		}
	}
	return "err_field_timezone_unknown", []any{v}
}
