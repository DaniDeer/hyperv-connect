package exitevidence

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestExitReportEncodingPreserved(t *testing.T) {
	directory := t.TempDir()
	consolePath := filepath.Join(directory, "host.log")
	digest := exitReportTestDigest()

	var expected bytes.Buffer

	if err := json.NewEncoder(&expected).Encode(
		exitReportPublicationFixture(),
	); err != nil {
		t.Fatal(err)
	}

	if err := Publish(
		consolePath,
		successfulExit(),
		digest,
	); err != nil {
		t.Fatal(err)
	}

	// #nosec G304 -- Reads the published report in the test-owned directory.
	actual, err := os.ReadFile(consolePath + ".exit.json")
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(actual, expected.Bytes()) {
		t.Fatalf(
			"exit report encoding changed: got %q, want %q",
			actual,
			expected.Bytes(),
		)
	}
}
