package cli

const rootHelp = `Usage:
  hyperv-connect-acceptance COMMAND --profile PATH
  hyperv-connect-acceptance COMMAND --help

Commands:
  host    Run native Windows host acceptance
  guest   Run native Linux guest acceptance
  verify  Verify existing acceptance evidence offline

Options:
  --profile PATH   Path to a declarative acceptance profile
  -h, --help       Show help
`

const hostHelp = `Usage:
  hyperv-connect-acceptance host --profile PATH

Run native Windows host acceptance.

Options:
  --profile PATH   Path to a declarative host profile
  -h, --help       Show help
`

const guestHelp = `Usage:
  hyperv-connect-acceptance guest --profile PATH

Run native Linux guest acceptance.
Guest success represents local acceptance only.

Options:
  --profile PATH   Path to a declarative guest profile
  -h, --help       Show help
`

const verifyHelp = `Usage:
  hyperv-connect-acceptance verify --profile PATH

Verify existing acceptance evidence offline.
No network probes or managed service operations are performed.

Options:
  --profile PATH   Path to a declarative verification profile
  -h, --help       Show help
`

// Help returns static help for an acceptance command.
// The zero command identifies root help.
func Help(command Command) (string, error) {
	switch command {
	case "":
		return rootHelp, nil
	case CommandHost:
		return hostHelp, nil
	case CommandGuest:
		return guestHelp, nil
	case CommandVerify:
		return verifyHelp, nil
	default:
		return "", ErrInvalidArguments
	}
}
