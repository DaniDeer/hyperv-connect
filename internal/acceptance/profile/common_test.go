package profile

import (
	"errors"
	"strings"
	"testing"
)

func commonDeclaration(role Role, mode Mode) declaredProfile {
	result := declaredProfile{
		SchemaVersion: declaredNumber(1),
		Role:          declaredString(role),
		Mode:          declaredString(mode),
	}

	switch role {
	case RoleHost:
		result.Host = &declaredHost{}

	case RoleGuest:
		result.Guest = &declaredGuest{}

	case RoleVerify:
		result.Verify = &declaredVerify{}
	}

	return result
}

func TestValidateCommonProfileValid(t *testing.T) {
	tests := []struct {
		name string
		role Role
		mode Mode
	}{
		{"host_standard", RoleHost, ModeStandard},
		{"host_capacity", RoleHost, ModeCapacity},
		{"guest_standard", RoleGuest, ModeStandard},
		{"guest_capacity", RoleGuest, ModeCapacity},
		{"verify_standard", RoleVerify, ModeStandard},
		{"verify_capacity", RoleVerify, ModeCapacity},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			declared := commonDeclaration(test.role, test.mode)

			got, err := validateCommonProfile(declared, test.role)
			if err != nil {
				t.Fatalf("validateCommonProfile() failed: %v", err)
			}

			want := profileHeader{
				schemaVersion: 1,
				role:          test.role,
				mode:          test.mode,
			}

			if got != want {
				t.Errorf(
					"validateCommonProfile() = %+v, want %+v",
					got,
					want,
				)
			}
		})
	}
}

func TestValidateCommonProfileInvalid(t *testing.T) {
	tests := []struct {
		name     string
		baseRole Role
		expected Role
		change   func(*declaredProfile)
		want     error
	}{
		{
			"missing_version", RoleHost, RoleHost,
			func(p *declaredProfile) {
				p.SchemaVersion = nil
			},
			errProfileVersion,
		},
		{
			"zero_version", RoleHost, RoleHost,
			func(p *declaredProfile) {
				p.SchemaVersion = declaredNumber(0)
			},
			errProfileVersion,
		},
		{
			"negative_version", RoleHost, RoleHost,
			func(p *declaredProfile) {
				p.SchemaVersion = declaredNumber(-1)
			},
			errProfileVersion,
		},
		{
			"unsupported_version", RoleHost, RoleHost,
			func(p *declaredProfile) {
				p.SchemaVersion = declaredNumber(2)
			},
			errProfileVersion,
		},
		{
			"missing_role", RoleHost, RoleHost,
			func(p *declaredProfile) {
				p.Role = ""
			},
			errProfileRole,
		},
		{
			"unknown_role", RoleHost, RoleHost,
			func(p *declaredProfile) {
				p.Role = "nonpublic-unknown-role"
			},
			errProfileRole,
		},
		{
			"uppercase_role", RoleHost, RoleHost,
			func(p *declaredProfile) {
				p.Role = "HOST"
			},
			errProfileRole,
		},
		{
			"host_guest_mismatch", RoleHost, RoleGuest,
			nil,
			errProfileRole,
		},
		{
			"guest_verify_mismatch", RoleGuest, RoleVerify,
			nil,
			errProfileRole,
		},
		{
			"verify_host_mismatch", RoleVerify, RoleHost,
			nil,
			errProfileRole,
		},
		{
			"empty_expected_role", RoleHost, "",
			nil,
			errProfileRole,
		},
		{
			"unknown_expected_role", RoleHost, Role("unknown"),
			nil,
			errProfileRole,
		},
		{
			"matching_unknown_roles", Role("unknown"), Role("unknown"),
			nil,
			errProfileRole,
		},
		{
			"missing_mode", RoleHost, RoleHost,
			func(p *declaredProfile) {
				p.Mode = ""
			},
			errProfileMode,
		},
		{
			"unknown_mode", RoleHost, RoleHost,
			func(p *declaredProfile) {
				p.Mode = "nonpublic-unknown-mode"
			},
			errProfileMode,
		},
		{
			"uppercase_mode", RoleHost, RoleHost,
			func(p *declaredProfile) {
				p.Mode = "STANDARD"
			},
			errProfileMode,
		},
		{
			"missing_host_section", RoleHost, RoleHost,
			func(p *declaredProfile) {
				p.Host = nil
			},
			errProfileSection,
		},
		{
			"missing_guest_section", RoleGuest, RoleGuest,
			func(p *declaredProfile) {
				p.Guest = nil
			},
			errProfileSection,
		},
		{
			"missing_verify_section", RoleVerify, RoleVerify,
			func(p *declaredProfile) {
				p.Verify = nil
			},
			errProfileSection,
		},
		{
			"host_with_guest_section", RoleHost, RoleHost,
			func(p *declaredProfile) {
				p.Guest = &declaredGuest{}
			},
			errProfileSection,
		},
		{
			"host_with_verify_section", RoleHost, RoleHost,
			func(p *declaredProfile) {
				p.Verify = &declaredVerify{}
			},
			errProfileSection,
		},
		{
			"guest_with_host_section", RoleGuest, RoleGuest,
			func(p *declaredProfile) {
				p.Host = &declaredHost{}
			},
			errProfileSection,
		},
		{
			"guest_with_verify_section", RoleGuest, RoleGuest,
			func(p *declaredProfile) {
				p.Verify = &declaredVerify{}
			},
			errProfileSection,
		},
		{
			"verify_with_host_section", RoleVerify, RoleVerify,
			func(p *declaredProfile) {
				p.Host = &declaredHost{}
			},
			errProfileSection,
		},
		{
			"verify_with_guest_section", RoleVerify, RoleVerify,
			func(p *declaredProfile) {
				p.Guest = &declaredGuest{}
			},
			errProfileSection,
		},
		{
			"all_sections", RoleHost, RoleHost,
			func(p *declaredProfile) {
				p.Guest = &declaredGuest{}
				p.Verify = &declaredVerify{}
			},
			errProfileSection,
		},
		{
			"wrong_section_only", RoleHost, RoleHost,
			func(p *declaredProfile) {
				p.Host = nil
				p.Guest = &declaredGuest{}
			},
			errProfileSection,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			declared := commonDeclaration(
				test.baseRole,
				ModeStandard,
			)

			if test.change != nil {
				test.change(&declared)
			}

			got, err := validateCommonProfile(
				declared,
				test.expected,
			)

			if !errors.Is(err, test.want) {
				t.Fatalf("unexpected validation error: %v", err)
			}

			if !errors.Is(err, ErrInvalidProfile) {
				t.Error("expected invalid profile classification")
			}

			if got != (profileHeader{}) {
				t.Error("invalid profile returned a partial header")
			}

			if strings.Contains(err.Error(), "nonpublic-") {
				t.Error("profile diagnostic exposed private information")
			}
		})
	}
}
