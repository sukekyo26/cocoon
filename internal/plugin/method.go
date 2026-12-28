package plugin

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/sukekyo26/cocoon/internal/config"
)

// ErrNilPlugin is returned by ResolveMethod when called with a nil
// *Plugin. Exposed as a sentinel so callers (and tests) can match the
// failure class via errors.Is.
var ErrNilPlugin = errors.New("plugin: nil plugin pointer")

// ErrUnknownMethod is returned by ResolveMethod when the config file's
// [plugins.methods] map names an install method that the plugin does
// not declare in [install.methods]. The wrapped message includes the
// method name but omits the plugin id; callers add their own plugin-id
// context (e.g. via fmt.Errorf("plugin %q: %w", id, err)) to avoid
// duplicate-id wrapping.
var ErrUnknownMethod = errors.New("unknown install method")

// ErrDefaultMethodUndeclared is returned by ResolveMethod when the plugin's
// default_method is not one of its [install.methods] (Methods empty,
// default_method empty or undeclared). The loader refuses such a plugin, so
// only a *Plugin built in code reaches it. The generator stops on it, naming
// the plugin; the settings and checksum-warning callers skip the plugin.
var ErrDefaultMethodUndeclared = errors.New("default_method is not declared in [install.methods]")

// ErrMethodWrongFamily is returned by ResolveMethod when the method to use
// installs with a package manager the base image does not have.
var ErrMethodWrongFamily = errors.New("install method does not work on this base image")

// methodWorksOn reports whether an install method works on the images of
// family: "apt" and "dnf" need that package manager, any other works on all.
func methodWorksOn(method string, family config.Family) bool {
	switch method {
	case string(config.FamilyApt):
		return family != config.FamilyDnf
	case string(config.FamilyDnf):
		return family == config.FamilyDnf
	default:
		return true
	}
}

// UsableMethods returns the install methods of p that work on the images of
// family, sorted.
func UsableMethods(p *Plugin, family config.Family) []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(p.Install.Methods)),
		func(m string) bool { return !methodWorksOn(m, family) })
}

// ResolveMethod selects which install.<name>.sh to use for the plugin
// identified by id. methods is the config file's [plugins.methods]
// map (may be nil or empty) and family that of the base image. It returns a
// method p declares, or an error: methods[id] when set, else
// p.Install.DefaultMethod, else, when the default is another family's package
// manager, the method named after family.
//
// Returns ErrNilPlugin when p is nil, ErrDefaultMethodUndeclared when p's
// default_method is not declared (checked first, so a plugin without
// methods fails the same with or without an override), ErrUnknownMethod
// when methods[id] points at an undeclared method, and ErrMethodWrongFamily
// when the method does not work on family's images. Callers can distinguish
// the failure class via errors.Is.
func ResolveMethod(p *Plugin, id string, methods map[string]string, family config.Family) (string, error) {
	if p == nil {
		return "", fmt.Errorf("%w: id %q", ErrNilPlugin, id)
	}
	if _, ok := p.Install.Methods[p.Install.DefaultMethod]; !ok {
		return "", fmt.Errorf("%w: %q", ErrDefaultMethodUndeclared, p.Install.DefaultMethod)
	}
	if chosen := methods[id]; chosen != "" {
		if _, ok := p.Install.Methods[chosen]; !ok {
			return "", fmt.Errorf("%w: %q", ErrUnknownMethod, chosen)
		}
		if !methodWorksOn(chosen, family) {
			return "", fmt.Errorf("%w: %q", ErrMethodWrongFamily, chosen)
		}
		return chosen, nil
	}
	if methodWorksOn(p.Install.DefaultMethod, family) {
		return p.Install.DefaultMethod, nil
	}
	if _, ok := p.Install.Methods[string(family)]; ok {
		return string(family), nil
	}
	return "", fmt.Errorf("%w: %q", ErrMethodWrongFamily, p.Install.DefaultMethod)
}

// MethodVerifiesByChecksum reports whether the selected install method
// category consumes the $CHECKSUM_AMD64 / $CHECKSUM_ARM64 env pair. Only binary
// and archive download a discrete asset and run sha256sum -c; installer (runs
// an upstream installer script), apt and dnf verify by other means and
// ignore the variables. Any other (custom) category is treated as
// checksum-capable.
func MethodVerifiesByChecksum(method string) bool {
	switch method {
	case "installer", "apt", "dnf":
		return false
	default:
		return true
	}
}
