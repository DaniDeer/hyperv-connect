package host

import (
	"errors"
	"os"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/artifact"
)

func TestStartHostConnectorUnverifiedArtifacts(t *testing.T) {
	preflight, _, _ := configurationRevalidationFixture(t)

	owned, err := startHostConnector(
		preflight,
		artifact.VerifiedHostArtifacts{},
	)

	if !errors.Is(err, errHostArtifactDirectoryMismatch) {
		t.Errorf("startHostConnector() error = %v", err)
	}

	if owned != nil {
		t.Error("unverified launch returned an owned process")
	}

	if _, err := os.Lstat(
		preflight.evidence.consolePath,
	); !errors.Is(err, os.ErrNotExist) {
		t.Error("unverified launch acquired console evidence")
	}
}
