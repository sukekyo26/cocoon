package gencli

import (
	"testing"

	"charm.land/huh/v2"
)

// StubPrompts answers the prompts with answer, in place of a terminal.
func StubPrompts(t *testing.T, answer func(huh.Field) error) {
	t.Helper()
	old := runField
	t.Cleanup(func() { runField = old })
	runField = answer
	StubTerminalCheck(t, func(string) error { return nil })
}

// StubTerminalCheck replaces the check for a terminal that can show prompts.
func StubTerminalCheck(t *testing.T, check func(key string) error) {
	t.Helper()
	old := ensurePromptable
	t.Cleanup(func() { ensurePromptable = old })
	ensurePromptable = check
}
