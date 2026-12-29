package verify

import (
	"strings"
	"testing"
)

func TestVerifyTAPProducerBoundaryStrictContract(t *testing.T) {
	const canonical = "ok 9 - Windows dependency regression explicitly skipped # SKIP"

	if strings.Count(hostAcceptanceProducerFixture, canonical) != 1 {
		t.Fatal("canonical host producer check unavailable")
	}

	tests := []struct {
		name        string
		replacement string
	}{
		{
			name:        "missing skip",
			replacement: "ok 9 - Windows dependency regression explicitly skipped",
		},
		{
			name:        "unexpected skip reason",
			replacement: canonical + " unavailable",
		},
		{
			name:        "changed capitalization",
			replacement: "ok 9 - Windows Dependency regression explicitly skipped # SKIP",
		},
		{
			name:        "changed check number",
			replacement: "ok 10 - Windows dependency regression explicitly skipped # SKIP",
		},
		{
			name:        "failed check",
			replacement: "not ok 9 - Windows dependency regression explicitly skipped",
		},
		{
			name:        "missing check",
			replacement: "",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			content := strings.Replace(
				hostAcceptanceProducerFixture,
				canonical,
				test.replacement,
				1,
			)

			path := writeHostAcceptanceProducerFixture(t, content)

			duration, err := verifyTAPEvidence(
				path,
				tapHostAcceptance,
			)

			if err == nil || duration != 0 {
				t.Fatal("noncanonical producer TAP contract accepted")
			}
		})
	}
}
