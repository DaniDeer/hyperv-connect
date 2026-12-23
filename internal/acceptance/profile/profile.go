package profile

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Profile contains a validated acceptance configuration.
type Profile struct {
	header profileHeader
	host   HostProfile
	guest  GuestProfile
	verify VerifyProfile
}

var errProfileBaseDirectory = fmt.Errorf(
	"%w: invalid profile base directory",
	ErrInvalidProfile,
)

// SchemaVersion returns the validated schema version.
func (p Profile) SchemaVersion() int64 {
	return p.header.schemaVersion
}

// Role returns the validated acceptance role.
func (p Profile) Role() Role {
	return p.header.role
}

// Mode returns the validated acceptance mode.
func (p Profile) Mode() Mode {
	return p.header.mode
}

// Host returns a copy of the validated host configuration.
func (p Profile) Host() (HostProfile, bool) {
	return p.host, p.header.role == RoleHost
}

// Guest returns a copy of the validated guest configuration.
func (p Profile) Guest() (GuestProfile, bool) {
	return p.guest, p.header.role == RoleGuest
}

// Verify returns a copy of the validated verification configuration.
func (p Profile) Verify() (VerifyProfile, bool) {
	return p.verify, p.header.role == RoleVerify
}

// Decode reads and validates an acceptance profile.
func Decode(
	reader io.Reader,
	baseDirectory string,
	expectedRole Role,
) (Profile, error) {
	if !validDirectorySetting(baseDirectory) ||
		!filepath.IsAbs(baseDirectory) {
		return Profile{}, errProfileBaseDirectory
	}

	data, err := readProfile(reader)
	if err != nil {
		return Profile{}, err
	}

	declared, err := decodeDeclaredProfile(data)
	if err != nil {
		return Profile{}, err
	}

	header, err := validateCommonProfile(declared, expectedRole)
	if err != nil {
		return Profile{}, err
	}

	result := Profile{
		header: header,
	}

	var directories []*string

	switch header.role {
	case RoleHost:
		result.host, err = validateHostProfile(declared.Host)

		directories = []*string{
			&result.host.ArtifactDirectory,
		}

	case RoleGuest:
		result.guest, err = validateGuestProfile(declared.Guest)

		directories = []*string{
			&result.guest.ReportDirectory,
		}

	case RoleVerify:
		result.verify, err = validateVerifyProfile(declared.Verify)

		directories = []*string{
			&result.verify.ArtifactDirectory,
			&result.verify.HostEvidenceDirectory,
			&result.verify.GuestEvidenceDirectory,
		}

	default:
		return Profile{}, errProfileRole
	}

	if err != nil {
		return Profile{}, err
	}

	for _, directory := range directories {
		resolved, err := resolveDirectory(baseDirectory, *directory)
		if err != nil {
			return Profile{}, err
		}

		*directory = resolved
	}

	return result, nil
}

// resolveDirectory resolves a directory against a validated absolute base.
func resolveDirectory(baseDirectory, directory string) (string, error) {
	if !validDirectorySetting(directory) {
		return "", errProfileDirectory
	}

	if filepath.IsAbs(directory) {
		return filepath.Clean(directory), nil
	}

	if filepath.VolumeName(directory) != "" ||
		os.IsPathSeparator(directory[0]) {
		return "", errProfileDirectory
	}

	return filepath.Join(baseDirectory, directory), nil
}
