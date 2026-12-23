package profile

import "fmt"

// Role identifies the acceptance profile role.
type Role string

const (
	RoleHost   Role = "host"
	RoleGuest  Role = "guest"
	RoleVerify Role = "verify"
)

// Mode identifies the acceptance qualification mode.
type Mode string

const (
	ModeStandard Mode = "standard"
	ModeCapacity Mode = "capacity"
)

const profileSchemaVersion = 1

var (
	errProfileVersion = fmt.Errorf(
		"%w: unsupported schema version",
		ErrInvalidProfile,
	)

	errProfileRole = fmt.Errorf(
		"%w: invalid profile role",
		ErrInvalidProfile,
	)

	errProfileMode = fmt.Errorf(
		"%w: invalid acceptance mode",
		ErrInvalidProfile,
	)

	errProfileSection = fmt.Errorf(
		"%w: invalid role-specific section",
		ErrInvalidProfile,
	)
)

type profileHeader struct {
	schemaVersion int64
	role          Role
	mode          Mode
}

// validateCommonProfile validates the shared profile contract.
func validateCommonProfile(
	declared declaredProfile,
	expectedRole Role,
) (profileHeader, error) {
	if declared.SchemaVersion == nil ||
		*declared.SchemaVersion != profileSchemaVersion {
		return profileHeader{}, errProfileVersion
	}

	role := Role(declared.Role)

	switch role {
	case RoleHost, RoleGuest, RoleVerify:
	default:
		return profileHeader{}, errProfileRole
	}

	if role != expectedRole {
		return profileHeader{}, errProfileRole
	}

	mode := Mode(declared.Mode)

	switch mode {
	case ModeStandard, ModeCapacity:
	default:
		return profileHeader{}, errProfileMode
	}

	switch role {
	case RoleHost:
		if declared.Host == nil ||
			declared.Guest != nil ||
			declared.Verify != nil {
			return profileHeader{}, errProfileSection
		}

	case RoleGuest:
		if declared.Guest == nil ||
			declared.Host != nil ||
			declared.Verify != nil {
			return profileHeader{}, errProfileSection
		}

	case RoleVerify:
		if declared.Verify == nil ||
			declared.Host != nil ||
			declared.Guest != nil {
			return profileHeader{}, errProfileSection
		}
	}

	return profileHeader{
		schemaVersion: int64(*declared.SchemaVersion),
		role:          role,
		mode:          mode,
	}, nil
}
