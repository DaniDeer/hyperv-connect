package verify

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestVerifyTAPEvidenceBoundaryForeignRoles(t *testing.T) {
	fixtures := []struct {
		kind    acceptanceTAPKind
		content string
	}{
		{tapHostRegression, verifyTestHostRegressionTAP},
		{tapHostAcceptance, verifyTestHostAcceptanceTAP},
		{tapGuestConnectivity, verifyTestGuestConnectivityTAP},
		{tapGuestRecovery, verifyTestGuestRecoveryTAP},
	}

	for _, source := range fixtures {
		path := writeVerifyTAPFixture(t, source.content)

		for _, destination := range fixtures {
			if source.kind == destination.kind {
				continue
			}

			duration, err := verifyTAPEvidence(path, destination.kind)

			if !errors.Is(err, errInvalidAcceptanceTAP) || duration != 0 {
				t.Fatalf(
					"report role %d accepted as %d: %v",
					source.kind, destination.kind, err,
				)
			}
		}
	}
}

func TestVerifyTAPEvidenceBoundaryIndependentContracts(t *testing.T) {
	for _, kind := range []acceptanceTAPKind{
		tapHostRegression,
		tapHostAcceptance,
		tapGuestConnectivity,
		tapGuestRecovery,
	} {
		first := expectedTAPChecks(kind)
		second := expectedTAPChecks(kind)

		if len(first) == 0 || !slices.Equal(first, second) {
			t.Fatal("inconsistent acceptance TAP contract")
		}

		original := second[0]

		first[0].Description = "caller modification"
		first[0].Skipped = true
		first[0].SkipReason = "caller modification"

		if second[0] != original ||
			expectedTAPChecks(kind)[0] != original {
			t.Fatal("one observation changed a shared TAP contract")
		}
	}
}

func TestVerifyTAPEvidenceBoundaryExtraCheck(t *testing.T) {
	content := strings.Replace(
		verifyTestHostRegressionTAP,
		"1..10\n",
		"ok 11 - Additional successful check\n1..11\n",
		1,
	)

	duration, err := verifyTAPEvidence(
		writeVerifyTAPFixture(t, content),
		tapHostRegression,
	)

	if !errors.Is(err, errInvalidAcceptanceTAP) || duration != 0 {
		t.Fatalf("unexpected check accepted: %v", err)
	}
}

func TestVerifyTAPEvidenceBoundaryReorderedDescriptions(t *testing.T) {
	content := strings.Replace(
		verifyTestGuestConnectivityTAP,
		"ok 5 - Local DNS over UDP\nok 6 - Local DNS over TCP\n",
		"ok 5 - Local DNS over TCP\nok 6 - Local DNS over UDP\n",
		1,
	)

	duration, err := verifyTAPEvidence(
		writeVerifyTAPFixture(t, content),
		tapGuestConnectivity,
	)

	if !errors.Is(err, errInvalidAcceptanceTAP) || duration != 0 {
		t.Fatalf("reordered checks accepted: %v", err)
	}
}

func TestVerifyTAPEvidenceBoundaryEquivalentPlanPosition(t *testing.T) {
	content := strings.Replace(
		verifyTestHostRegressionTAP, "1..10\n", "", 1,
	)

	content = strings.Replace(
		content,
		"TAP version 13\n",
		"TAP version 13\n1..10\n",
		1,
	)

	duration, err := verifyTAPEvidence(
		writeVerifyTAPFixture(t, content),
		tapHostRegression,
	)

	if err != nil || duration != 0 {
		t.Fatalf("equivalent plan positioning rejected: %v", err)
	}
}

func TestVerifyTAPEvidenceBoundaryInvalidRolePrecedence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.tap")

	duration, err := verifyTAPEvidence(path, 255)

	if !errors.Is(err, errInvalidAcceptanceTAP) || duration != 0 {
		t.Fatalf("invalid role reached report acquisition: %v", err)
	}
}

func TestVerifyTAPEvidenceBoundaryRecoverySyntax(t *testing.T) {
	for _, comment := range []string{
		"Recovery observation: +12 seconds",
		"Recovery observation:  12 seconds",
		"Recovery observation: 12 second",
		"Recovery observation: 12 seconds later",
		"Recovery observations: 12 seconds",
		"Recovery observation: -0 seconds",
	} {
		t.Run(comment, func(t *testing.T) {
			content := strings.Replace(
				verifyTestGuestRecoveryTAP,
				"Recovery observation: 12 seconds",
				comment,
				1,
			)

			duration, err := verifyTAPEvidence(
				writeVerifyTAPFixture(t, content),
				tapGuestRecovery,
			)

			if !errors.Is(err, errInvalidAcceptanceTAP) || duration != 0 {
				t.Fatalf("noncanonical recovery observation accepted: %v", err)
			}
		})
	}
}
