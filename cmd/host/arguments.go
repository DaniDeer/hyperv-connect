package main

import (
	"errors"
	"flag"
	"io"
)

var errHostCommandLine = errors.New("invalid host command line")

// hostArguments contains parsed CLI settings without acquiring
// logging, networking or telemetry resources.
type hostArguments struct {
	configPath         string
	vmID               string
	allowedDestination string
	enableLocalTest    bool
	enableLocalRelay   bool
	enableExternalTest bool
}

// parseHostArguments validates command line syntax without
// exposing argument values through standard flag diagnostics.
//
// Help consists only of static option descriptions and defaults.
func parseHostArguments(
	args []string,
	helpOutput io.Writer,
) (hostArguments, error) {
	var result hostArguments

	flags := flag.NewFlagSet(
		"hyperv-connect",
		flag.ContinueOnError,
	)

	flags.SetOutput(io.Discard)

	flags.StringVar(
		&result.configPath,
		"config",
		"",
		"Path to declarative YAML configuration",
	)

	flags.StringVar(
		&result.vmID,
		"vm-id",
		"",
		"Authorized Hyper-V VM ID",
	)

	flags.StringVar(
		&result.allowedDestination,
		"allow-tcp",
		"",
		"Allowed TCP destination (IPv4:port)",
	)

	flags.BoolVar(
		&result.enableLocalTest,
		"enable-local-test-forwarding",
		false,
		"Enable isolated TCP echo test; no external forwarding",
	)

	flags.BoolVar(
		&result.enableLocalRelay,
		"enable-local-relay-test",
		false,
		"Enable isolated TCP streaming relay test",
	)

	flags.BoolVar(
		&result.enableExternalTest,
		"enable-external-tcp-test",
		false,
		"Enable authorized external TCP connectivity test",
	)

	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			if helpOutput != nil {
				flags.SetOutput(helpOutput)
				flags.Usage()
			}

			return hostArguments{}, flag.ErrHelp
		}

		// Parser errors can contain arbitrary argument values.
		return hostArguments{}, errHostCommandLine
	}

	if flags.NArg() != 0 {
		return hostArguments{}, errHostCommandLine
	}

	return result, nil
}
