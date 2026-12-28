package plugin

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/sukekyo26/cocoon/internal/config"
)

// CheckSettings checks the [plugins] settings of the config file that only
// the loaded manifests can judge: a pin on a plugin that is not
// version_capable, a [plugins.methods] value the plugin does not declare,
// [plugins.options] keys and values that do not fit the plugin, and a plugin
// that says no way to install on image. It is the one
// place these rules live, so cocoon gen, lock and lock --check stop on them
// alike. Every problem is returned together as a *config.ValidationError on
// configPath (nil when there is none). Ids with no loaded plugin are skipped:
// config validation and LoadEnabledFromFS reject them first.
func CheckSettings(
	spec config.PluginsSpec, plugins map[string]*Plugin, image config.Image, configPath string,
) error {
	a := config.NewAccumulator()
	// Enable is EnableRaw with each entry reduced to its id, in the same order
	// and length (materializePlugins fails on any entry it cannot reduce), so
	// the index names the entry the user wrote.
	for i, id := range spec.Enable {
		if p := plugins[id]; p != nil && !p.Version.VersionCapable && spec.Versions[id].Spec != "" {
			a.AddCode("err_field_plugins_pin_not_capable", []any{id, id}, "plugins", "enable", strconv.Itoa(i))
		}
	}
	checkImageSupport(a, spec, plugins, image)
	for _, id := range slices.Sorted(maps.Keys(spec.Methods)) {
		p := plugins[id]
		if p == nil {
			continue
		}
		if _, err := ResolveMethod(p, id, spec.Methods, image.Family); errors.Is(err, ErrUnknownMethod) {
			declared := strings.Join(slices.Sorted(maps.Keys(p.Install.Methods)), ", ")
			a.AddCode("err_field_plugins_method_undeclared", []any{id, spec.Methods[id], declared}, "plugins", "methods", id)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(spec.OptionsRaw)) {
		if p := plugins[id]; p != nil {
			checkOptions(a, id, p, spec.Versions[id], spec.Methods, image.Family)
		}
	}
	if errs := a.Errors(); len(errs) > 0 {
		return &config.ValidationError{Path: configPath, Errors: errs}
	}
	return nil
}

// ImageSupportErrors returns the problems CheckSettings finds in how the enabled
// plugins install on image, for a caller that has no config file yet.
func ImageSupportErrors(spec config.PluginsSpec, plugins map[string]*Plugin, image config.Image) []config.FieldError {
	a := config.NewAccumulator()
	checkImageSupport(a, spec, plugins, image)
	return a.Errors()
}

// checkImageSupport refuses an enabled plugin that does not say which packages
// it needs on image, or has no install method that works there. A plugin
// states the first with the section of the image's package manager, so one that
// lists packages only for the other is refused rather than built without them.
func checkImageSupport(
	a *config.Accumulator, spec config.PluginsSpec, plugins map[string]*Plugin, image config.Image,
) {
	family := string(image.Family)
	for i, id := range spec.Enable {
		p := plugins[id]
		if p == nil {
			continue
		}
		index := strconv.Itoa(i)
		if p.packagesUnknownOn(image.Family) {
			a.AddCode("err_field_plugins_packages_unknown", []any{id, image.Name, family, family}, "plugins", "enable", index)
		}
		if _, err := ResolveMethod(p, id, spec.Methods, image.Family); !errors.Is(err, ErrMethodWrongFamily) {
			continue
		}
		usable := UsableMethods(p, image.Family)
		names := strings.Join(usable, ", ")
		switch chosen := spec.Methods[id]; {
		case len(usable) == 0:
			a.AddCode("err_field_plugins_no_method", []any{id, image.Name, family, family}, "plugins", "enable", index)
		case chosen != "":
			a.AddCode("err_field_plugins_method_wrong_image", []any{id, chosen, image.Name, names}, "plugins", "methods", id)
		default:
			a.AddCode("err_field_plugins_default_method_wrong_image",
				[]any{id, p.Install.DefaultMethod, image.Name, id, names}, "plugins", "enable", index)
		}
	}
}

// packagesUnknownOn reports whether p lists packages for the other package
// manager and says nothing for family's.
func (p *Plugin) packagesUnknownOn(family config.Family) bool {
	hasApt := p.Apt != nil && len(p.Apt.Packages) > 0
	hasDnf := p.Dnf != nil && len(p.Dnf.Packages) > 0
	if family == config.FamilyDnf {
		return hasApt && p.Dnf == nil
	}
	return hasDnf && p.Apt == nil
}

// checkOptions checks one [plugins.options].<id> table against plugin p.
func checkOptions(
	a *config.Accumulator, id string, p *Plugin, ov config.PluginVersionOverride, methods map[string]string,
	family config.Family,
) {
	// The generator ignores every override of a plugin that is not
	// version_capable, so any table here would be silently dropped.
	if !p.Version.VersionCapable {
		a.AddCode("err_field_plugins_options_not_capable", []any{id}, "plugins", "options", id)
		return
	}
	declared := p.Install.ExtraVersions
	for _, k := range slices.Sorted(maps.Keys(ov.Extra)) {
		spec, ok := declared[k]
		_, isArray := ov.ExtraArrays[k]
		switch {
		case !ok && len(declared) == 0:
			a.AddCode("err_field_plugins_option_none", []any{id}, "plugins", "options", id, k)
		case !ok:
			names := strings.Join(slices.Sorted(maps.Keys(declared)), ", ")
			a.AddCode("err_field_plugins_option_undeclared", []any{id, k, names}, "plugins", "options", id, k)
		case isArray && !spec.List:
			a.AddCode("err_field_plugins_option_not_list", []any{id, k}, "plugins", "options", id, k)
		}
	}
	code, args := manualChecksumError(id, p, methods, family)
	if code == "" {
		if p.Version.SharesChecksum() && ov.ChecksumAmd64 != nil && ov.ChecksumArm64 != nil &&
			*ov.ChecksumAmd64 != *ov.ChecksumArm64 {
			a.AddCode("err_field_plugins_checksum_shared_differ", []any{id}, "plugins", "options", id, "checksum_arm64")
		}
		return
	}
	if ov.ChecksumAmd64 != nil {
		a.AddCode(code, args, "plugins", "options", id, "checksum_amd64")
	}
	if ov.ChecksumArm64 != nil {
		a.AddCode(code, args, "plugins", "options", id, "checksum_arm64")
	}
}

// TakesManualChecksum reports whether plugin p, installed on an image of family
// with the method that methods ([plugins.methods]) choose, takes
// checksum_<arch> in [plugins.options].
func TakesManualChecksum(id string, p *Plugin, methods map[string]string, family config.Family) bool {
	code, _ := manualChecksumError(id, p, methods, family)
	return code == ""
}

// manualChecksumError returns why plugin p cannot take a hand-typed checksum
// from [plugins.options], or "" when it can: only a binary / archive method
// verifies a per-arch checksum, and a pgp plugin verifies in its install
// script. An unknown method is left to the [plugins.methods] check.
func manualChecksumError(
	id string, p *Plugin, methods map[string]string, family config.Family,
) (string, []any) {
	if method, err := ResolveMethod(p, id, methods, family); err == nil && !MethodVerifiesByChecksum(method) {
		return "err_field_plugins_checksum_method", []any{id, method}
	}
	if !p.Version.VerifiesByChecksum() {
		return "err_field_plugins_checksum_verify", []any{id, p.Version.Verify}
	}
	return "", nil
}
