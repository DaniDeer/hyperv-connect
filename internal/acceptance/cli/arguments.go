// Package cli provides the native acceptance command line contract.
package cli

import (
	"errors"
	"strings"
	"unicode"
)

// ErrInvalidArguments identifies an invalid acceptance invocation.
var ErrInvalidArguments = errors.New("invalid acceptance command line")

// Command identifies an acceptance execution command.
type Command string

const (
	CommandHost   Command = "host"
	CommandGuest  Command = "guest"
	CommandVerify Command = "verify"
)

// Invocation describes an execution or static help request.
type Invocation struct {
	Command       Command
	ProfilePath   string
	HelpRequested bool
}

// Parse validates arguments without acquiring external resources.
func Parse(args []string) (Invocation, error) {
	if len(args) == 0 {
		return Invocation{}, ErrInvalidArguments
	}

	if len(args) == 1 && isHelpOption(args[0]) {
		return Invocation{
			HelpRequested: true,
		}, nil
	}

	command := Command(args[0])

	switch command {
	case CommandHost, CommandGuest, CommandVerify:
	default:
		return Invocation{}, ErrInvalidArguments
	}

	if len(args) == 2 && isHelpOption(args[1]) {
		return Invocation{
			Command:       command,
			HelpRequested: true,
		}, nil
	}

	var profilePath string

	switch len(args) {
	case 2:
		value, ok := strings.CutPrefix(args[1], "--profile=")
		if !ok {
			return Invocation{}, ErrInvalidArguments
		}

		profilePath = value

	case 3:
		if args[1] != "--profile" ||
			strings.HasPrefix(args[2], "-") {
			return Invocation{}, ErrInvalidArguments
		}

		profilePath = args[2]

	default:
		return Invocation{}, ErrInvalidArguments
	}

	if !validProfilePath(profilePath) {
		return Invocation{}, ErrInvalidArguments
	}

	return Invocation{
		Command:     command,
		ProfilePath: profilePath,
	}, nil
}

// isHelpOption recognizes the supported static help options.
func isHelpOption(value string) bool {
	return value == "-h" || value == "--help"
}

// validProfilePath validates the argument without accessing the filesystem.
func validProfilePath(value string) bool {
	return strings.TrimSpace(value) != "" &&
		strings.IndexFunc(value, unicode.IsControl) == -1
}
