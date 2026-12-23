package profile

import "fmt"

// VerifyProfile contains offline acceptance verification settings.
type VerifyProfile struct {
	ArtifactDirectory      string
	HostEvidenceDirectory  string
	GuestEvidenceDirectory string
	ExpectedRevision       string
}

var errVerifyFields = fmt.Errorf(
	"%w: missing verification settings",
	ErrInvalidProfile,
)

// validateVerifyProfile validates offline verification settings.
func validateVerifyProfile(
	declared *declaredVerify,
) (VerifyProfile, error) {
	if declared == nil {
		return VerifyProfile{}, errVerifyFields
	}

	artifactDirectory := string(declared.ArtifactDirectory)
	hostDirectory := string(declared.HostEvidenceDirectory)
	guestDirectory := string(declared.GuestEvidenceDirectory)

	if !validDirectorySetting(artifactDirectory) ||
		!validDirectorySetting(hostDirectory) ||
		!validDirectorySetting(guestDirectory) {
		return VerifyProfile{}, errProfileDirectory
	}

	revision, ok := normalizeRevision(string(declared.ExpectedRevision))
	if !ok {
		return VerifyProfile{}, errProfileRevision
	}

	return VerifyProfile{
		ArtifactDirectory:      artifactDirectory,
		HostEvidenceDirectory:  hostDirectory,
		GuestEvidenceDirectory: guestDirectory,
		ExpectedRevision:       revision,
	}, nil
}
