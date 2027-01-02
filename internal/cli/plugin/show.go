package plugincli

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/logx"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

func newShowCmd(stdout, stderr io.Writer) *cobra.Command {
	cat := i18n.New(i18n.Detect())
	cmd := &cobra.Command{
		Use:           "show <id>",
		Short:         cat.Msg("cmd_plugin_show_short"),
		Long:          cat.Msg("cmd_plugin_show_long"),
		Args:          clihelpers.ExactArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(_ *cobra.Command, args []string) error {
			return runShow(stdout, stderr, args[0])
		},
	}
	return cmd
}

func runShow(stdout, stderr io.Writer, id string) error {
	layered, err := resolveLayered()
	if err != nil {
		return err
	}
	src := layered.Source(id)
	if src == "" {
		return clihelpers.UsageErr("err_pluginshow_not_found", id, plugin.SuggestIDs(layered, id))
	}
	p, err := loadPluginFromLayer(layered, id)
	if err != nil {
		return clihelpers.FailureWrap(err, "")
	}

	log := logx.New(stdout, stderr)
	// Label widths are pre-padded so colored bold sits flush against the
	// value with no extra separator; matches the legacy %s%s layout.
	row := func(label, value string) { log.Infof("%s%s", log.Bold(label), value) }
	row("id:           ", id)
	row("source:       ", src)
	row("name:         ", p.Metadata.Name)
	row("description:  ", p.Metadata.Description)
	row("url:          ", p.Metadata.URL)
	row("requires_root: ", strconv.FormatBool(p.Install.RequiresRoot))
	row("version_capable: ", strconv.FormatBool(p.Version.VersionCapable))
	if p.Version.VersionCapable {
		verify := p.Version.Verify
		if verify == "" {
			verify = plugin.VerifyChecksum
		}
		row("verify:       ", verify)
	}
	if p.Apt != nil && len(p.Apt.Packages) > 0 {
		pkgs := append([]string(nil), p.Apt.Packages...)
		sort.Strings(pkgs)
		row("apt_packages: ", strings.Join(pkgs, ", "))
	}
	if p.Dnf != nil && len(p.Dnf.Packages) > 0 {
		row("dnf_packages: ", strings.Join(slices.Sorted(slices.Values(p.Dnf.Packages)), ", "))
	}
	if len(p.Install.Path) > 0 {
		row("path:         ", strings.Join(p.Install.Path, ", "))
	}
	if len(p.Install.Volumes) > 0 {
		row("volumes:      ", strings.Join(p.Install.Volumes, ", "))
	}

	if len(p.Install.Env) > 0 {
		keys := slices.Sorted(maps.Keys(p.Install.Env))
		log.Info(log.Bold("env:"))
		for _, k := range keys {
			log.Infof("  %s=%s", k, p.Install.Env[k])
		}
	}
	printOptions(log, p)
	if err := log.StdoutErr(); err != nil {
		return fmt.Errorf("print plugin: %w", err)
	}
	return nil
}

// printOptions prints the settings [plugins.options] takes for p.
func printOptions(log *logx.Logger, p *plugin.Plugin) {
	// gen refuses [plugins.options] for a plugin that is not version_capable.
	if !p.Version.VersionCapable || len(p.Install.ExtraVersions) == 0 {
		return
	}
	log.Info(log.Bold("options:"))
	for _, k := range slices.Sorted(maps.Keys(p.Install.ExtraVersions)) {
		log.Infof("  %s=%s", k, optionDefault(p.Install.ExtraVersions[k]))
	}
}

// optionDefault returns the default of spec, a list as the array the config
// file takes. The manifest check keeps quotes and backslashes out of it.
func optionDefault(spec plugin.ExtraVersionSpec) string {
	if !spec.List {
		return spec.Default
	}
	tokens := strings.Fields(spec.Default)
	if len(tokens) == 0 {
		return "[]"
	}
	return `["` + strings.Join(tokens, `", "`) + `"]`
}
