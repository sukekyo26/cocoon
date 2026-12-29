// Package sudopasswordcli implements `cocoon sudo-password`, which sets the
// password of password sudo for every project of the user.
package sudopasswordcli

import (
	"bufio"
	"errors"
	"io"
	"strings"

	"charm.land/huh/v2"
	"github.com/spf13/cobra"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/logx"
	"github.com/sukekyo26/cocoon/internal/sudopass"
)

const command = "cocoon sudo-password"

// Test seams: the prompts read only from a terminal.
var (
	stdinIsTerminal = clihelpers.StdinIsTerminal
	runField        = clihelpers.RunField
)

func NewCommand(stdout, stderr io.Writer) *cobra.Command {
	cat := i18n.New(i18n.Detect())
	cmd := &cobra.Command{
		Use:           "sudo-password",
		Short:         cat.Msg("cmd_sudo_password_short"),
		Long:          cat.Msg("cmd_sudo_password_long"),
		Args:          clihelpers.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return run(cmd.InOrStdin(), logx.New(stdout, stderr), i18n.New(i18n.Detect()))
		},
	}
	clihelpers.AttachHelpAlias(cmd)
	return cmd
}

func run(stdin io.Reader, log *logx.Logger, cat *i18n.Catalog) error {
	path, err := sudopass.Path()
	if err != nil {
		return clihelpers.FailureWrap(err, "")
	}
	if err = sudopass.CheckWrite(path); err != nil {
		return clihelpers.TargetErr(err, fsx.RoleSudoSecret, command)
	}
	inContainer := generate.InContainer()
	if inContainer { // before the prompt: afterwards the password is typed for nothing
		log.Warn(cat.Msg("sudo_password_in_container_warning", path))
	}
	password, err := read(stdin, log, cat)
	if err != nil {
		return err
	}
	if err := sudopass.Write(path, password); err != nil {
		return clihelpers.TargetErr(err, fsx.RoleSudoSecret, command)
	}
	log.Success(cat.Msg("sudo_password_wrote", path))
	if !inContainer {
		log.Info(cat.Msg("sudo_password_restart"))
	}
	return nil
}

func read(stdin io.Reader, log *logx.Logger, cat *i18n.Catalog) (string, error) {
	if stdinIsTerminal() {
		return Ask(log, cat)
	}
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", clihelpers.FailureWrap(err, "err_sudo_password_stdin")
	}
	password := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if key := sudopass.Problem(password); key != "" {
		return "", clihelpers.FailureErr("err_sudo_password_unusable", cat.Msg(key))
	}
	return password, nil
}

// Ask prompts for the password twice, until both are the same.
func Ask(log *logx.Logger, cat *i18n.Catalog) (string, error) {
	for {
		var first, second string
		if err := runField(passwordInput(cat, &first)); err != nil {
			return "", err
		}
		again := huh.NewInput().
			Title(cat.Msg("sudo_password_prompt_again")).
			EchoMode(huh.EchoModePassword).
			Value(&second)
		if err := runField(again); err != nil {
			return "", err
		}
		if first == second {
			return first, nil
		}
		log.Warn(cat.Msg("sudo_password_mismatch"))
	}
}

func passwordInput(cat *i18n.Catalog, target *string) *huh.Input {
	return huh.NewInput().
		Title(cat.Msg("sudo_password_prompt")).
		Description(cat.Msg("sudo_password_desc")).
		EchoMode(huh.EchoModePassword).
		Validate(func(s string) error {
			if key := sudopass.Problem(s); key != "" {
				return errors.New(cat.Msg(key)) //nolint:err113 // user-facing prompt
			}
			return nil
		}).
		Value(target)
}
