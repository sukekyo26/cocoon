package plugin

import (
	"fmt"
)

// FormatEnableEntry renders one [plugins].enable array element for id:
// "<id>=<version>" for a bare version, and "<id>" for "" (no pin).
func FormatEnableEntry(id, version string) string {
	if version == "" {
		return id
	}
	return id + "=" + version
}

// FormatMethodLine returns one assignment line for [plugins.methods]:
//
//	<id> = "<method>"
//
// The output ends with exactly one newline. This is the per-id body emitted
// under the shared `[plugins.methods]` section header.
func FormatMethodLine(id, method string) string {
	return fmt.Sprintf("%s = %q\n", id, method)
}
