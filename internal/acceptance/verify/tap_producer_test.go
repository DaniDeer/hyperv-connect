package verify

import (
	_ "embed"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

//go:embed testdata/host-acceptance-producer.fixture
var hostAcceptanceProducerFixture string

func writeHostAcceptanceProducerFixture(
	t *testing.T,
	content string,
) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "host-acceptance.tap")

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestVerifyTAPProducerHostAcceptance(t *testing.T) {
	path := writeHostAcceptanceProducerFixture(
		t,
		hostAcceptanceProducerFixture,
	)

	duration, err := verifyTAPEvidence(path, tapHostAcceptance)

	if err != nil || duration != 0 {
		t.Fatalf("canonical host producer TAP rejected: %v", err)
	}
}

func TestVerifyTAPProducerRejectNoncanonicalDescription(t *testing.T) {
	const canonical = "Windows dependency regression explicitly skipped"
	const noncanonical = "Windows dependency diagnostic regression explicitly skipped"

	if strings.Count(hostAcceptanceProducerFixture, canonical) != 1 {
		t.Fatal("canonical producer description unavailable")
	}

	content := strings.Replace(
		hostAcceptanceProducerFixture,
		canonical,
		noncanonical,
		1,
	)

	path := writeHostAcceptanceProducerFixture(t, content)

	duration, err := verifyTAPEvidence(path, tapHostAcceptance)

	if duration != 0 || !errors.Is(err, errInvalidAcceptanceTAP) {
		t.Fatalf("noncanonical host TAP description accepted: %v", err)
	}
}
