package profile

import (
	"errors"
	"strings"
	"testing"
)

func validVerifyDeclaration() *declaredVerify {
	return &declaredVerify{
		ArtifactDirectory:      "./artifacts",
		HostEvidenceDirectory:  "./host-evidence",
		GuestEvidenceDirectory: "./guest-evidence",
		ExpectedRevision:       testHostRevision,
	}
}

func validVerifyValue() VerifyProfile {
	return VerifyProfile{
		ArtifactDirectory:      "./artifacts",
		HostEvidenceDirectory:  "./host-evidence",
		GuestEvidenceDirectory: "./guest-evidence",
		ExpectedRevision:       testHostRevision,
	}
}

func TestValidateVerifyProfileValid(t *testing.T) {
	tests := []struct {
		name   string
		change func(*declaredVerify, *VerifyProfile)
	}{
		{
			name: "standard_settings",
		},
		{
			name: "uppercase_revision",
			change: func(p *declaredVerify, _ *VerifyProfile) {
				p.ExpectedRevision = declaredString(
					strings.ToUpper(testHostRevision),
				)
			},
		},
		{
			name: "directories_with_spaces",
			change: func(p *declaredVerify, want *VerifyProfile) {
				p.ArtifactDirectory = "./local artifacts"
				p.HostEvidenceDirectory = "./host evidence"
				p.GuestEvidenceDirectory = "./guest evidence"

				want.ArtifactDirectory = "./local artifacts"
				want.HostEvidenceDirectory = "./host evidence"
				want.GuestEvidenceDirectory = "./guest evidence"
			},
		},
		{
			name: "shared_artifact_and_host_evidence_directory",
			change: func(p *declaredVerify, want *VerifyProfile) {
				p.HostEvidenceDirectory = p.ArtifactDirectory
				want.HostEvidenceDirectory = want.ArtifactDirectory
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			declared := validVerifyDeclaration()
			want := validVerifyValue()

			if test.change != nil {
				test.change(declared, &want)
			}

			got, err := validateVerifyProfile(declared)
			if err != nil {
				t.Fatalf("validateVerifyProfile() failed: %v", err)
			}

			if got != want {
				t.Error("validated verification profile does not match expected value")
			}
		})
	}
}

func TestValidateVerifyProfileMissing(t *testing.T) {
	got, err := validateVerifyProfile(nil)

	if !errors.Is(err, errVerifyFields) {
		t.Fatalf("unexpected error: %v", err)
	}

	if !errors.Is(err, ErrInvalidProfile) {
		t.Error("expected invalid profile classification")
	}

	if got != (VerifyProfile{}) {
		t.Error("missing verification profile returned partial settings")
	}
}

func TestValidateVerifyProfileInvalid(t *testing.T) {
	tests := []struct {
		name   string
		change func(*declaredVerify)
		want   error
	}{
		{
			"missing_artifact_directory",
			func(p *declaredVerify) { p.ArtifactDirectory = "" },
			errProfileDirectory,
		},
		{
			"blank_artifact_directory",
			func(p *declaredVerify) { p.ArtifactDirectory = " " },
			errProfileDirectory,
		},
		{
			"invalid_artifact_directory",
			func(p *declaredVerify) { p.ArtifactDirectory = "artifact\npath" },
			errProfileDirectory,
		},
		{
			"missing_host_evidence_directory",
			func(p *declaredVerify) { p.HostEvidenceDirectory = "" },
			errProfileDirectory,
		},
		{
			"blank_host_evidence_directory",
			func(p *declaredVerify) { p.HostEvidenceDirectory = " " },
			errProfileDirectory,
		},
		{
			"invalid_host_evidence_directory",
			func(p *declaredVerify) { p.HostEvidenceDirectory = "host\x00path" },
			errProfileDirectory,
		},
		{
			"missing_guest_evidence_directory",
			func(p *declaredVerify) { p.GuestEvidenceDirectory = "" },
			errProfileDirectory,
		},
		{
			"blank_guest_evidence_directory",
			func(p *declaredVerify) { p.GuestEvidenceDirectory = " " },
			errProfileDirectory,
		},
		{
			"invalid_guest_evidence_directory",
			func(p *declaredVerify) { p.GuestEvidenceDirectory = "guest\npath" },
			errProfileDirectory,
		},
		{
			"missing_revision",
			func(p *declaredVerify) { p.ExpectedRevision = "" },
			errProfileRevision,
		},
		{
			"short_revision",
			func(p *declaredVerify) { p.ExpectedRevision = "b9b573b" },
			errProfileRevision,
		},
		{
			"oversized_revision",
			func(p *declaredVerify) {
				p.ExpectedRevision = declaredString(strings.Repeat("a", 41))
			},
			errProfileRevision,
		},
		{
			"nonhex_revision",
			func(p *declaredVerify) {
				p.ExpectedRevision = declaredString(strings.Repeat("z", 40))
			},
			errProfileRevision,
		},
		{
			"sensitive_invalid_path",
			func(p *declaredVerify) {
				p.HostEvidenceDirectory = "nonpublic-evidence\npath"
			},
			errProfileDirectory,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			declared := validVerifyDeclaration()
			test.change(declared)

			got, err := validateVerifyProfile(declared)

			if !errors.Is(err, test.want) {
				t.Fatalf("unexpected validation error: %v", err)
			}

			if !errors.Is(err, ErrInvalidProfile) {
				t.Error("expected invalid profile classification")
			}

			if got != (VerifyProfile{}) {
				t.Error("invalid verification profile returned partial settings")
			}

			if strings.Contains(err.Error(), "nonpublic-") {
				t.Error("verification diagnostic exposed private information")
			}
		})
	}
}
