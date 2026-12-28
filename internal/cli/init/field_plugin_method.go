package initcli

import (
	"fmt"

	"charm.land/huh/v2"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// promptPluginMethodsForMulti shows one method picker per enabled plugin with
// two or more install methods that work on the images of family. Plugins with
// fewer are silently skipped — there is no real choice and the
// extra prompt would just add friction. Plugins whose pick is already present
// in picks (typically pre-filled from --plugin-methods on the same interactive
// run) are skipped so the flag wins and the user is not re-prompted. The
// non-interactive (--yes) path bypasses this function entirely via
// applyDefaults. The chosen method is recorded in picks; absent entries leave
// the plugin on its DefaultMethod at install time.
func promptPluginMethodsForMulti(
	cat *i18n.Catalog,
	plugins map[string]*plugin.Plugin,
	enable []string,
	picks map[string]string,
	family config.Family,
) error {
	for _, id := range enable {
		p, ok := plugins[id]
		if !ok {
			continue
		}
		if len(plugin.UsableMethods(p, family)) < 2 {
			continue
		}
		if _, alreadyPicked := picks[id]; alreadyPicked {
			continue
		}
		method, err := promptOnePluginMethod(cat, id, p, family)
		if err != nil {
			return err
		}
		picks[id] = method
	}
	return nil
}

// promptOnePluginMethod renders a huh.Select listing every method that works on
// the images of family, each annotated with its description. The method cocoon
// gen would use is pre-selected so pressing Enter on the prompt is a no-op for
// the common case (user accepts the recommendation).
func promptOnePluginMethod(
	cat *i18n.Catalog, id string, p *plugin.Plugin, family config.Family,
) (string, error) {
	picked, err := plugin.ResolveMethod(p, id, nil, family)
	if err != nil {
		return "", clihelpers.FailureWrap(err, "")
	}
	names := plugin.UsableMethods(p, family)

	options := make([]huh.Option[string], 0, len(names))
	for _, name := range names {
		label := fmt.Sprintf("%s — %s", name, p.Install.Methods[name].Description)
		options = append(options, huh.NewOption(label, name))
	}

	field := huh.NewSelect[string]().
		Title(fmt.Sprintf(cat.Msg("init_prompt_plugin_method"), id)).
		Description(cat.Msg("init_desc_plugin_method")).
		Options(options...).
		Value(&picked)
	if err := runSingleFieldForm(field); err != nil {
		return "", err
	}
	return picked, nil
}
