package clihelpers

import "errors"

// ErrUsage signals a bad invocation (missing argument, unknown subcommand,
// mutually exclusive flags). The binary boundary maps it to exit code 2.
var ErrUsage = errors.New("usage error")

// ErrFailure signals a runtime failure of a cocoon subcommand (validation
// failure, write error, generation error). The binary boundary maps it to
// exit code 1.
var ErrFailure = errors.New("failure")

// ErrOutOfDate signals that cocoon read the config file and the lock and found
// .devcontainer/ or cocoon.lock not matching it, the lock missing, or a newer
// cocoon release. The binary boundary maps it to exit code 3.
var ErrOutOfDate = errors.New("out of date")

// ErrCanceled is returned when the user aborts an interactive prompt
// (Ctrl-C / Esc). The binary boundary maps it to exit code 130.
var ErrCanceled = errors.New("canceled")
