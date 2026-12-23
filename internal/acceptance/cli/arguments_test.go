package cli

import (
	"errors"
	"slices"
	"testing"
)

func TestParseValid(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want Invocation
	}{
		{
			name: "host",
			args: []string{"host", "--profile", "host.local.yaml"},
			want: Invocation{
				Command:     CommandHost,
				ProfilePath: "host.local.yaml",
			},
		},
		{
			name: "guest",
			args: []string{"guest", "--profile", "guest.local.yaml"},
			want: Invocation{
				Command:     CommandGuest,
				ProfilePath: "guest.local.yaml",
			},
		},
		{
			name: "verify",
			args: []string{"verify", "--profile", "verify.local.yaml"},
			want: Invocation{
				Command:     CommandVerify,
				ProfilePath: "verify.local.yaml",
			},
		},
		{
			name: "equals_form",
			args: []string{"host", "--profile=host.local.yaml"},
			want: Invocation{
				Command:     CommandHost,
				ProfilePath: "host.local.yaml",
			},
		},
		{
			name: "path_with_spaces",
			args: []string{"guest", "--profile", "local profiles/guest.yaml"},
			want: Invocation{
				Command:     CommandGuest,
				ProfilePath: "local profiles/guest.yaml",
			},
		},
		{
			name: "root_short_help",
			args: []string{"-h"},
			want: Invocation{
				HelpRequested: true,
			},
		},
		{
			name: "root_long_help",
			args: []string{"--help"},
			want: Invocation{
				HelpRequested: true,
			},
		},
		{
			name: "host_help",
			args: []string{"host", "--help"},
			want: Invocation{
				Command:       CommandHost,
				HelpRequested: true,
			},
		},
		{
			name: "guest_help",
			args: []string{"guest", "-h"},
			want: Invocation{
				Command:       CommandGuest,
				HelpRequested: true,
			},
		},
		{
			name: "verify_help",
			args: []string{"verify", "--help"},
			want: Invocation{
				Command:       CommandVerify,
				HelpRequested: true,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			original := slices.Clone(test.args)

			got, err := Parse(test.args)
			if err != nil {
				t.Fatalf("Parse() returned an unexpected error: %v", err)
			}

			if got != test.want {
				t.Errorf("Parse() = %+v, want %+v", got, test.want)
			}

			if !slices.Equal(test.args, original) {
				t.Error("Parse() modified the argument slice")
			}
		})
	}
}

func TestParseInvalid(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"nil_arguments", nil},
		{"empty_arguments", []string{}},
		{"empty_command", []string{""}},
		{"unknown_command", []string{"unknown"}},
		{"uppercase_command", []string{"HOST"}},
		{"root_profile", []string{"--profile", "profile.yaml"}},
		{"missing_profile", []string{"host"}},
		{"missing_profile_value", []string{"host", "--profile"}},
		{"empty_profile_value", []string{"host", "--profile", ""}},
		{"blank_profile_value", []string{"host", "--profile", " "}},
		{"empty_equals_value", []string{"host", "--profile="}},
		{"implicit_profile", []string{"host", "profile.yaml"}},
		{"unsupported_option", []string{"host", "--unknown"}},
		{"unsupported_short_option", []string{"host", "-profile", "a.yaml"}},
		{"help_as_profile_value", []string{"host", "--profile", "--help"}},
		{
			"repeated_profile",
			[]string{"host", "--profile", "a.yaml", "--profile", "b.yaml"},
		},
		{
			"repeated_mixed_profile",
			[]string{"host", "--profile=a.yaml", "--profile", "b.yaml"},
		},
		{
			"unexpected_positional_argument",
			[]string{"guest", "--profile", "a.yaml", "unexpected"},
		},
		{
			"unsupported_mode_override",
			[]string{"guest", "--profile", "a.yaml", "--mode", "capacity"},
		},
		{
			"help_with_execution_arguments",
			[]string{"verify", "--help", "--profile", "a.yaml"},
		},
		{
			"execution_arguments_with_help",
			[]string{"verify", "--profile", "a.yaml", "--help"},
		},
		{
			"root_help_with_command",
			[]string{"--help", "host"},
		},
		{
			"repeated_help",
			[]string{"host", "-h", "--help"},
		},
		{
			"sensitive_unknown_option",
			[]string{"host", "--secret=nonpublic-test-value"},
		},
		{
			"null_character",
			[]string{"host", "--profile", "a\x00.yaml"},
		},
		{
			"newline_character",
			[]string{"host", "--profile", "a\n.yaml"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			original := slices.Clone(test.args)

			got, err := Parse(test.args)

			if !errors.Is(err, ErrInvalidArguments) {
				t.Fatalf("Parse() returned an unexpected error: %v", err)
			}

			if err.Error() != ErrInvalidArguments.Error() {
				t.Error("Parse() returned noncanonical error diagnostics")
			}

			if got != (Invocation{}) {
				t.Errorf("Parse() returned a partial invocation: %+v", got)
			}

			if !slices.Equal(test.args, original) {
				t.Error("Parse() modified the argument slice")
			}
		})
	}
}
