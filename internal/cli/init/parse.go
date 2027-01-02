package initcli

import (
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/sukekyo26/cocoon/internal/aliasbundles"
	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/packagecategories"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/suggest"
)

var (
	rxServiceName = regexp.MustCompile(config.ServiceNamePattern)
	rxUsername    = regexp.MustCompile(`^[a-z_][a-z0-9_-]*$`)
	// rxImageVersionInput must stay in lockstep with config.rxImageVersion
	// so prompts reject the same set `cocoon gen` does (Docker tag spec:
	// alnum / underscore can lead, period / hyphen cannot).
	rxImageVersionInput = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
)

// versionStringValidator checks a typed version: a plugin version as
// config.ParseVersion does, an image version against rxImageVersionInput.
// Upstream existence is intentionally NOT verified. When latestSentinel is
// non-empty (the plugin picker's "LATEST" row, "leave unpinned"), the word
// "latest" in any case is accepted unconditionally, typed or picked, and the
// rest is checked as an enable version (config.ParseVersion). Empty input is
// always rejected so a stray Enter does not silently encode as a sentinel.
func versionStringValidator(cat *i18n.Catalog, formatErrKey, latestSentinel string) func(string) error {
	return func(s string) error {
		s = strings.TrimSpace(s)
		if latestSentinel != "" && config.IsLatestWord(s) {
			return nil
		}
		if s == "" {
			return errors.New(cat.Msg("init_err_required")) //nolint:err113 // user-facing prompt
		}
		if latestSentinel != "" {
			if _, err := config.ParseVersion(s); err != nil {
				return errors.New(cat.Msg(formatErrKey)) //nolint:err113 // user-facing prompt
			}
			return nil
		}
		if !rxImageVersionInput.MatchString(s) {
			return errors.New(cat.Msg(formatErrKey)) //nolint:err113 // user-facing prompt
		}
		return nil
	}
}

// imageVersionValidator checks a typed image version, and that it is of the
// release cocoon supports of image.
func imageVersionValidator(cat *i18n.Catalog, image config.Image) func(string) error {
	checkFormat := versionStringValidator(cat, "init_err_image_version_fmt", "")
	return func(s string) error {
		if err := checkFormat(s); err != nil {
			return err
		}
		if tag := strings.TrimSpace(s); !image.AcceptsTag(tag) {
			//nolint:err113 // user-facing prompt
			return errors.New(cat.Msg("err_field_image_version_release", image.Name, image.Release, image.Release, tag))
		}
		return nil
	}
}

// makeStrictValidator surfaces a localized sentence instead of the raw
// regex. Strict-on-empty is safe only because each Input is a standalone
// huh.Form with no previous group, so the validator cannot trap the user
// in a blurred-with-error field.
func makeStrictValidator(pattern *regexp.Regexp, charsKey string, cat *i18n.Catalog) func(string) error {
	return func(s string) error {
		if s == "" {
			return errors.New(cat.Msg("init_err_required")) //nolint:err113 // user-facing prompt
		}
		if !pattern.MatchString(s) {
			return errors.New(cat.Msg(charsKey)) //nolint:err113 // user-facing prompt
		}
		return nil
	}
}

// parsePackageCategories rejects unknown ids. Used by --package-categories.
func parsePackageCategories(raw string) ([]string, error) {
	var ids []string
	for part := range strings.SplitSeq(raw, ",") {
		id := strings.TrimSpace(part)
		if id == "" {
			continue
		}
		if packagecategories.ByID(id) == nil {
			return nil, clihelpers.UsageErr("err_initparse_unknown_package_category", id)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// parsePorts validates entries through config.ValidateShortForm so init
// accepts the same set `cocoon gen` does. (nil, nil) for blank input;
// the renderer treats nil as "user opted out" and emits the commented
// [ports] template.
func parsePorts(raw string) ([]string, error) {
	var ports []string
	for part := range strings.SplitSeq(raw, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		if err := config.ValidateShortForm(p); err != nil {
			return nil, clihelpers.UsageWrap(err, "err_initparse_ports")
		}
		ports = append(ports, p)
	}
	return ports, nil
}

// parseAliasBundles rejects unknown ids. Used by --alias-bundles.
func parseAliasBundles(raw string) ([]string, error) {
	var ids []string
	for part := range strings.SplitSeq(raw, ",") {
		id := strings.TrimSpace(part)
		if id == "" {
			continue
		}
		if aliasbundles.AliasBundleByID(id) == nil {
			return nil, clihelpers.UsageErr("err_initparse_unknown_alias_bundle", id)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// parsePlugins rejects duplicate ids:
// config validation rejects a `[plugins].enable` list with duplicates, so
// catching it here keeps init's fail-fast-before-writing contract.
func parsePlugins(raw string, plugins map[string]*plugin.Plugin) ([]string, error) {
	var ids []string
	seen := make(map[string]struct{})
	for part := range strings.SplitSeq(raw, ",") {
		id := strings.TrimSpace(part)
		if id == "" {
			continue
		}
		if _, ok := plugins[id]; !ok {
			return nil, clihelpers.UsageErr("err_initparse_unknown_plugin", id, suggestPlugin(id, plugins))
		}
		if _, dup := seen[id]; dup {
			return nil, clihelpers.UsageErr("err_initparse_plugins_duplicate", id)
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids, nil
}

// parsePluginVersions parses `--plugin-versions=<id>=<ref>,…` into a map of
// bare versions; <ref> "latest" (any case) maps to "" (unpinned, written as a
// bare "<id>"). Each id must be a known plugin, listed in enabled (--plugins),
// and version_capable, and each other <ref> a version config.ParseVersion
// accepts; any violation returns ErrUsage. Empty input returns a
// non-nil empty map (nilnil lint). Duplicate ids are rejected so a typo
// can't silently pick the last value.
func parsePluginVersions(raw string, plugins map[string]*plugin.Plugin, enabled []string) (map[string]string, error) {
	enabledSet := make(map[string]struct{}, len(enabled))
	for _, id := range enabled {
		enabledSet[id] = struct{}{}
	}
	out := map[string]string{}
	for part := range strings.SplitSeq(raw, ",") {
		token := strings.TrimSpace(part)
		if token == "" {
			continue
		}
		id, ref, found := strings.Cut(token, "=")
		id, ref = strings.TrimSpace(id), strings.TrimSpace(ref)
		if !found || id == "" || ref == "" {
			return nil, clihelpers.UsageErr("err_initparse_plugin_versions_token", token)
		}
		p, ok := plugins[id]
		if !ok {
			return nil, clihelpers.UsageErr("err_initparse_plugin_versions_unknown_plugin", id, suggestPlugin(id, plugins))
		}
		if !p.Version.VersionCapable {
			return nil, clihelpers.UsageErr("err_initparse_plugin_versions_not_capable", id)
		}
		if _, on := enabledSet[id]; !on {
			return nil, clihelpers.UsageErr("err_initparse_plugin_versions_not_enabled", id)
		}
		if _, dup := out[id]; dup {
			return nil, clihelpers.UsageErr("err_initparse_plugin_versions_duplicate", id)
		}
		if config.IsLatestWord(ref) {
			out[id] = ""
			continue
		}
		ov, err := config.ParseVersion(ref)
		if err != nil {
			reason := clihelpers.L(config.VersionReasonKey(err))
			return nil, clihelpers.UsageErr("err_initparse_plugin_versions_version", token, reason)
		}
		out[id] = ov.Pin
	}
	// Returning an empty (non-nil) map for an all-whitespace input is fine —
	// the writer falls back to the commented template when len == 0, and
	// keeping a non-nil sentinel keeps `nilnil` happy without forcing a
	// custom error for "I parsed your input but it was empty."
	return out, nil
}

// parsePluginMethods parses `--plugin-methods=<id>=<method>,…` into a map.
// Each id must be a known plugin, listed in enabled (--plugins), and declare
// [install.methods] in plugin.toml. The method must be one of the declared
// keys. Empty input returns a non-nil empty map (nilnil lint); duplicate ids
// are rejected so a typo cannot silently pick the last value.
func parsePluginMethods(raw string, plugins map[string]*plugin.Plugin, enabled []string) (map[string]string, error) {
	enabledSet := make(map[string]struct{}, len(enabled))
	for _, id := range enabled {
		enabledSet[id] = struct{}{}
	}
	out := map[string]string{}
	for part := range strings.SplitSeq(raw, ",") {
		token := strings.TrimSpace(part)
		if token == "" {
			continue
		}
		if strings.Count(token, "=") != 1 {
			return nil, clihelpers.UsageErr("err_initparse_plugin_methods_token", token)
		}
		eq := strings.IndexByte(token, '=')
		id := strings.TrimSpace(token[:eq])
		method := strings.TrimSpace(token[eq+1:])
		if id == "" || method == "" {
			return nil, clihelpers.UsageErr("err_initparse_plugin_methods_token", token)
		}
		p, ok := plugins[id]
		if !ok {
			return nil, clihelpers.UsageErr("err_initparse_plugin_methods_unknown_plugin", id, suggestPlugin(id, plugins))
		}
		if _, on := enabledSet[id]; !on {
			return nil, clihelpers.UsageErr("err_initparse_plugin_methods_not_enabled", id)
		}
		if len(p.Install.Methods) == 0 {
			return nil, clihelpers.UsageErr("err_initparse_plugin_methods_none", id)
		}
		if _, declared := p.Install.Methods[method]; !declared {
			return nil, clihelpers.UsageErr("err_initparse_plugin_methods_no_method", id, method)
		}
		if _, dup := out[id]; dup {
			return nil, clihelpers.UsageErr("err_initparse_plugin_methods_duplicate", id)
		}
		out[id] = method
	}
	return out, nil
}

func suggestPlugin(id string, plugins map[string]*plugin.Plugin) suggest.Hint {
	return suggest.Near(id, slices.Collect(maps.Keys(plugins)))
}
