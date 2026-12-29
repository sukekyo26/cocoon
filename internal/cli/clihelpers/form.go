package clihelpers

import (
	"errors"

	"charm.land/huh/v2"
)

// RunField asks one question on a form of its own. Shift+Tab then has no
// previous field to land on, so the keymap drops its help text.
func RunField(field huh.Field) error {
	return FormErr(FitToTerminal(huh.NewForm(huh.NewGroup(field)).WithKeyMap(KeyMapWithoutPrevHelp())).Run())
}

// FormErr classifies the error of a prompt form's Run.
func FormErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, huh.ErrUserAborted) {
		return CanceledErr()
	}
	return FailureWrap(err, "err_prompt")
}

// KeyMapWithoutPrevHelp strips the Shift+Tab "back" help text from every
// field profile. The binding still routes through Update (no-op) so the
// keystroke is silently ignored rather than erroring.
func KeyMapWithoutPrevHelp() *huh.KeyMap {
	km := huh.NewDefaultKeyMap()
	km.Confirm.Prev.SetHelp("", "")
	km.FilePicker.Prev.SetHelp("", "")
	km.Input.Prev.SetHelp("", "")
	km.MultiSelect.Prev.SetHelp("", "")
	km.Note.Prev.SetHelp("", "")
	km.Select.Prev.SetHelp("", "")
	km.Text.Prev.SetHelp("", "")
	return km
}
