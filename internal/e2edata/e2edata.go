// Package e2edata reads the e2e data that Go tests share with
// e2e/docker-roundtrip.sh, e2e/plugin-e2e-detect.sh and plugin-e2e.yml.
package e2edata

import (
	"os"
	"strings"
	"testing"
)

// IDs returns the plugin ids of the list at path the way the shell consumers
// read it: one id per line, trimmed, skipping blanks and #-comments. CRLF is
// rejected: trimming would drop the '\r', but the shell's default IFS keeps it
// and the id never matches. An empty list fails the test.
func IDs(t *testing.T, path string) []string {
	t.Helper()
	body := read(t, path)
	if strings.Contains(body, "\r") {
		t.Fatalf("%s has CRLF line endings; save it with LF", path)
	}
	var ids []string
	for line := range strings.SplitSeq(body, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			ids = append(ids, line)
		}
	}
	if len(ids) == 0 {
		t.Fatalf("%s parsed empty; check its path and format", path)
	}
	return ids
}

// PinEntries returns the "id=version" entries of the pin_entries array in the
// script at path. A missing, unclosed or empty array fails the test.
func PinEntries(t *testing.T, path string) []string {
	t.Helper()
	_, rest, found := strings.Cut(read(t, path), "\npin_entries=(\n")
	if !found {
		t.Fatalf("%s has no pin_entries=( array", path)
	}
	array, _, found := strings.Cut(rest, "\n)\n")
	if !found {
		t.Fatalf("%s pin_entries array is not closed", path)
	}
	var pins []string
	for line := range strings.SplitSeq(array, "\n") {
		for field := range strings.FieldsSeq(line) {
			if strings.HasPrefix(field, "#") {
				break
			}
			pins = append(pins, field)
		}
	}
	if len(pins) == 0 {
		t.Fatalf("%s pin_entries parsed empty", path)
	}
	return pins
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:forbidigo,gosec // the E2E data file of this repo, not a host path
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
