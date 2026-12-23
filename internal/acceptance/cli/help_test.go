package cli

import (
	"errors"
	"testing"
)

func TestHelpValid(t *testing.T) {
	tests := []struct {
		name    string
		command Command
		want    string
	}{
		{
			name:    "root",
			command: "",
			want: `Usage:
  hyperv-connect-acceptance COMMAND --profile PATH
  hyperv-connect-acceptance COMMAND --help

Commands:
  host    Run native Windows host acceptance
  guest   Run native Linux guest acceptance
  verify  Verify existing acceptance evidence offline

Options:
  --profile PATH   Path to a declarative acceptance profile
  -h, --help       Show help
`,
		},
		{
			name:    "host",
			command: CommandHost,
			want: `Usage:
  hyperv-connect-acceptance host --profile PATH

Run native Windows host acceptance.

Options:
  --profile PATH   Path to a declarative host profile
  -h, --help       Show help
`,
		},
		{
			name:    "guest",
			command: CommandGuest,
			want: `Usage:
  hyperv-connect-acceptance guest --profile PATH

Run native Linux guest acceptance.
Guest success represents local acceptance only.

Options:
  --profile PATH   Path to a declarative guest profile
  -h, --help       Show help
`,
		},
		{
			name:    "verify",
			command: CommandVerify,
			want: `Usage:
  hyperv-connect-acceptance verify --profile PATH

Verify existing acceptance evidence offline.
No network probes or managed service operations are performed.

Options:
  --profile PATH   Path to a declarative verification profile
  -h, --help       Show help
`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := Help(test.command)
			if err != nil {
				t.Fatalf("Help() returned an unexpected error: %v", err)
			}

			if got != test.want {
				t.Errorf("Help() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestHelpInvalid(t *testing.T) {
	tests := []struct {
		name    string
		command Command
	}{
		{"unknown_command", Command("unknown")},
		{"uppercase_command", Command("HOST")},
		{"blank_command", Command(" ")},
		{"sensitive_command", Command("nonpublic-test-value")},
		{"control_character", Command("host\n")},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := Help(test.command)

			if !errors.Is(err, ErrInvalidArguments) {
				t.Fatalf("Help() returned an unexpected error: %v", err)
			}

			if err.Error() != ErrInvalidArguments.Error() {
				t.Error("Help() returned noncanonical error diagnostics")
			}

			if got != "" {
				t.Errorf("Help() returned partial help: %q", got)
			}
		})
	}
}

func TestHelpFromInvocation(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"root", []string{"--help"}},
		{"host", []string{"host", "--help"}},
		{"guest", []string{"guest", "-h"}},
		{"verify", []string{"verify", "--help"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			invocation, err := Parse(test.args)
			if err != nil {
				t.Fatalf("Parse() failed: %v", err)
			}

			if !invocation.HelpRequested {
				t.Fatal("expected a help invocation")
			}

			if invocation.ProfilePath != "" {
				t.Fatal("help invocation requires no profile")
			}

			help, err := Help(invocation.Command)
			if err != nil {
				t.Fatalf("Help() failed: %v", err)
			}

			if help == "" {
				t.Error("Help() returned empty output")
			}
		})
	}
}
