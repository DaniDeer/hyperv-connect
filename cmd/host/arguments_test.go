package main

import (
	"bytes"
	"errors"
	"flag"
	"strings"
	"testing"
)

func TestParseHostArguments(t *testing.T) {
	var output bytes.Buffer

	got, err := parseHostArguments(
		[]string{
			"-config", "config.yaml",
			"-vm-id", "test-vm",
			"-allow-tcp", "192.0.2.10:8080",
			"-enable-external-tcp-test",
		},
		&output,
	)
	if err != nil {
		t.Fatal(err)
	}

	want := hostArguments{
		configPath:         "config.yaml",
		vmID:               "test-vm",
		allowedDestination: "192.0.2.10:8080",
		enableExternalTest: true,
	}

	if got != want {
		t.Fatalf("unexpected argument settings: %+v", got)
	}

	if output.Len() != 0 {
		t.Fatal("valid arguments produced diagnostic output")
	}
}

func TestParseHostArgumentDefaults(t *testing.T) {
	got, err := parseHostArguments(nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	if got != (hostArguments{}) {
		t.Fatalf("unexpected default arguments: %+v", got)
	}
}

func TestParseHostArgumentsPrivacy(t *testing.T) {
	const canary = "private-cli-diagnostic-canary"

	tests := []struct {
		name string
		args []string
	}{
		{
			name: "invalid boolean",
			args: []string{
				"-enable-external-tcp-test=" + canary,
			},
		},
		{
			name: "unknown option",
			args: []string{
				"-" + canary,
			},
		},
		{
			name: "missing option value",
			args: []string{
				"-config",
			},
		},
		{
			name: "unexpected positional argument",
			args: []string{
				canary,
			},
		},
		{
			name: "partial configuration",
			args: []string{
				"-config", canary,
				"-enable-external-tcp-test=" + canary,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer

			got, err := parseHostArguments(
				tt.args,
				&output,
			)

			if !errors.Is(err, errHostCommandLine) {
				t.Fatalf("unexpected parser error: %v", err)
			}

			if got != (hostArguments{}) {
				t.Fatal("invalid arguments returned partial settings")
			}

			if strings.Contains(err.Error(), canary) {
				t.Fatal("private argument leaked through error")
			}

			if output.Len() != 0 {
				t.Fatal("invalid arguments produced uncontrolled output")
			}

			if hostFailureReason(err) != "invalid_command_line" {
				t.Fatal("unexpected command line failure classification")
			}
		})
	}
}

func TestParseHostArgumentsHelp(t *testing.T) {
	const canary = "private-cli-diagnostic-canary"

	for _, help := range []string{"-h", "--help"} {
		t.Run(help, func(t *testing.T) {
			var output bytes.Buffer

			got, err := parseHostArguments(
				[]string{
					"-config", canary,
					help,
				},
				&output,
			)

			if !errors.Is(err, flag.ErrHelp) {
				t.Fatalf("unexpected help result: %v", err)
			}

			if got != (hostArguments{}) {
				t.Fatal("help returned active configuration")
			}

			data := output.String()

			if strings.Contains(data, canary) {
				t.Fatal("private argument leaked through help")
			}

			for _, option := range []string{
				"-config",
				"-vm-id",
				"-allow-tcp",
				"-enable-local-test-forwarding",
				"-enable-local-relay-test",
				"-enable-external-tcp-test",
			} {
				if !strings.Contains(data, option) {
					t.Errorf("missing help option: %s", option)
				}
			}
		})
	}
}
