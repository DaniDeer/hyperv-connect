package profile

import (
	"errors"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDecodeProfileValid(t *testing.T) {
	base := filepath.Join(t.TempDir(), "not-created")

	tests := []struct {
		name  string
		input string
		role  Role
		mode  Mode
	}{
		{"host", declaredHostYAML, RoleHost, ModeStandard},
		{"guest", declaredGuestYAML, RoleGuest, ModeCapacity},
		{"verify", declaredVerifyYAML, RoleVerify, ModeStandard},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := Decode(
				strings.NewReader(test.input),
				base,
				test.role,
			)

			if err != nil {
				t.Fatalf("Decode() failed: %v", err)
			}

			if got.SchemaVersion() != 1 ||
				got.Role() != test.role ||
				got.Mode() != test.mode {
				t.Error("unexpected validated profile metadata")
			}

			host, hasHost := got.Host()
			guest, hasGuest := got.Guest()
			verify, hasVerify := got.Verify()

			if hasHost != (test.role == RoleHost) ||
				hasGuest != (test.role == RoleGuest) ||
				hasVerify != (test.role == RoleVerify) {
				t.Error("unexpected role-specific profile ownership")
			}

			switch test.role {
			case RoleHost:
				want := validHostValue()
				want.ArtifactDirectory = filepath.Join(base, "artifacts")

				if host != want {
					t.Error("unexpected validated host profile")
				}

			case RoleGuest:
				want := validGuestValue()
				want.ReportDirectory = filepath.Join(
					base,
					"guest-acceptance",
				)

				if guest != want {
					t.Error("unexpected validated guest profile")
				}

			case RoleVerify:
				want := validVerifyValue()

				want.ArtifactDirectory = filepath.Join(base, "artifacts")
				want.HostEvidenceDirectory = filepath.Join(
					base,
					"host-evidence",
				)
				want.GuestEvidenceDirectory = filepath.Join(
					base,
					"guest-evidence",
				)

				if verify != want {
					t.Error("unexpected validated verification profile")
				}
			}

			if !hasHost && host != (HostProfile{}) {
				t.Error("inactive host profile is not empty")
			}

			if !hasGuest && guest != (GuestProfile{}) {
				t.Error("inactive guest profile is not empty")
			}

			if !hasVerify && verify != (VerifyProfile{}) {
				t.Error("inactive verification profile is not empty")
			}
		})
	}

	if _, err := os.Stat(base); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("Decode() unexpectedly created the base directory")
	}
}

func TestDecodeProfileInvalid(t *testing.T) {
	base := t.TempDir()

	tests := []struct {
		name   string
		reader io.Reader
		base   string
		role   Role
		want   error
	}{
		{
			"relative_base",
			strings.NewReader(declaredHostYAML),
			"relative",
			RoleHost,
			errProfileBaseDirectory,
		},
		{
			"invalid_base",
			strings.NewReader(declaredHostYAML),
			base + "\ninvalid",
			RoleHost,
			errProfileBaseDirectory,
		},
		{
			"empty_base",
			strings.NewReader(declaredHostYAML),
			"",
			RoleHost,
			errProfileBaseDirectory,
		},
		{
			"nil_reader",
			nil,
			base,
			RoleHost,
			errProfileRead,
		},
		{
			"oversized_input",
			strings.NewReader(strings.Repeat("a", 64*1024+1)),
			base,
			RoleHost,
			errProfileTooLarge,
		},
		{
			"invalid_yaml",
			strings.NewReader("role: [host"),
			base,
			RoleHost,
			errProfileYAML,
		},
		{
			"unknown_field",
			strings.NewReader("unknown: value"),
			base,
			RoleHost,
			errProfileFields,
		},
		{
			"missing_schema_version",
			strings.NewReader("role: host"),
			base,
			RoleHost,
			errProfileVersion,
		},
		{
			"role_mismatch",
			strings.NewReader(declaredHostYAML),
			base,
			RoleGuest,
			errProfileRole,
		},
		{
			"unknown_expected_role",
			strings.NewReader(declaredHostYAML),
			base,
			Role("unknown"),
			errProfileRole,
		},
		{
			"invalid_host_settings",
			strings.NewReader(strings.Replace(
				declaredHostYAML,
				"config.local.yaml",
				"../config.local.yaml",
				1,
			)),
			base,
			RoleHost,
			errHostFilename,
		},
		{
			"invalid_guest_settings",
			strings.NewReader(strings.Replace(
				declaredGuestYAML,
				"expectedRCode: 3",
				"expectedRCode: 16",
				1,
			)),
			base,
			RoleGuest,
			errGuestDNS,
		},
		{
			"invalid_verification_settings",
			strings.NewReader(strings.Replace(
				declaredVerifyYAML,
				testHostRevision,
				"invalid",
				1,
			)),
			base,
			RoleVerify,
			errProfileRevision,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := Decode(test.reader, test.base, test.role)

			if !errors.Is(err, test.want) {
				t.Fatalf("unexpected decoding error: %v", err)
			}

			if !errors.Is(err, ErrInvalidProfile) {
				t.Error("expected invalid profile classification")
			}

			if got != (Profile{}) {
				t.Error("invalid input returned a partial profile")
			}
		})
	}
}

func TestProfileZeroValue(t *testing.T) {
	var profile Profile

	if profile.SchemaVersion() != 0 ||
		profile.Role() != "" ||
		profile.Mode() != "" {
		t.Error("zero profile has unexpected metadata")
	}

	if got, ok := profile.Host(); ok || got != (HostProfile{}) {
		t.Error("zero profile exposes host settings")
	}

	if got, ok := profile.Guest(); ok || got != (GuestProfile{}) {
		t.Error("zero profile exposes guest settings")
	}

	if got, ok := profile.Verify(); ok || got != (VerifyProfile{}) {
		t.Error("zero profile exposes verification settings")
	}
}

func TestProfileAccessorOwnership(t *testing.T) {
	base := t.TempDir()

	profile, err := Decode(
		strings.NewReader(declaredGuestYAML),
		base,
		RoleGuest,
	)
	if err != nil {
		t.Fatalf("Decode() failed: %v", err)
	}

	original, ok := profile.Guest()
	if !ok {
		t.Fatal("missing guest profile")
	}

	modified := original
	modified.ReportDirectory = "changed"
	modified.Network.Interface = "changed"
	modified.Probes.TCP.Allowed[0] = netip.MustParseAddrPort(
		"192.0.2.100:80",
	)

	restored, ok := profile.Guest()
	if !ok || restored != original {
		t.Error("guest accessor exposed mutable profile state")
	}

	if modified == original {
		t.Error("ownership regression did not modify the returned copy")
	}
}

func TestResolveDirectory(t *testing.T) {
	base := t.TempDir()
	absolute := filepath.Join(base, "absolute")

	tests := []struct {
		name      string
		directory string
		want      string
	}{
		{"relative", "reports", filepath.Join(base, "reports")},
		{"absolute", absolute, absolute},
		{"current_directory", ".", base},
		{
			"clean_relative_path",
			"nested/../reports",
			filepath.Join(base, "reports"),
		},
		{
			"parent_directory",
			"../reports",
			filepath.Join(filepath.Dir(base), "reports"),
		},
		{
			"literal_environment_expression",
			"$HOME/reports",
			filepath.Join(base, "$HOME", "reports"),
		},
		{
			"literal_home_expression",
			"~/reports",
			filepath.Join(base, "~", "reports"),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := resolveDirectory(base, test.directory)
			if err != nil {
				t.Fatalf("resolveDirectory() failed: %v", err)
			}

			if got != test.want {
				t.Errorf(
					"resolveDirectory() = %q, want %q",
					got,
					test.want,
				)
			}
		})
	}
}

func TestResolveDirectoryInvalid(t *testing.T) {
	base := t.TempDir()

	for _, directory := range []string{"", " ", "invalid\npath"} {
		got, err := resolveDirectory(base, directory)

		if !errors.Is(err, errProfileDirectory) {
			t.Fatalf("unexpected path validation error: %v", err)
		}

		if got != "" {
			t.Error("invalid directory returned a partial path")
		}
	}
}

func TestResolveDirectoryWindowsAmbiguity(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires native Windows filesystem semantics")
	}

	base := t.TempDir()

	for _, directory := range []string{
		`C:relative`,
		`\relative`,
		`/relative`,
	} {
		got, err := resolveDirectory(base, directory)

		if !errors.Is(err, errProfileDirectory) {
			t.Fatalf("unexpected path validation error: %v", err)
		}

		if got != "" {
			t.Error("ambiguous directory returned a partial path")
		}
	}
}
