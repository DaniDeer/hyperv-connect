package host

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func TestHostAcceptanceOrchestrationInvalidMode(t *testing.T) {
	f := newHostAcceptanceTestFixture(t, profile.Mode("invalid"))

	err := f.run(t.Context())

	if !errors.Is(err, errHostAcceptanceUnavailable) ||
		len(f.calls) != 0 {
		t.Fatalf("invalid mode: calls=%v err=%v", f.calls, err)
	}

	f.assertReports(false, false)
}

func TestHostAcceptanceOrchestrationNilContext(t *testing.T) {
	f := newHostAcceptanceTestFixture(t, profile.ModeStandard)

	err := f.run(nil) //nolint:staticcheck // Deliberately verify nil context rejection.

	if !errors.Is(err, errHostAcceptanceUnavailable) ||
		len(f.calls) != 0 {
		t.Fatalf("nil context: calls=%v err=%v", f.calls, err)
	}

	f.assertReports(false, false)
}

func TestHostAcceptanceOrchestrationRegressionCollision(t *testing.T) {
	f := newHostAcceptanceTestFixture(t, profile.ModeStandard)

	path := filepath.Join(
		f.settings.ArtifactDirectory,
		hostRegressionReportFilename,
	)

	const existing = "existing regression report\n"

	if err := os.WriteFile(path, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}

	err := f.run(t.Context())

	if err == nil || !slices.Equal(f.calls, acceptanceTestStages[:6]) {
		t.Fatalf("regression collision: calls=%v err=%v", f.calls, err)
	}

	data, err := os.ReadFile(path) // #nosec G304 -- Test-owned temporary report.
	if err != nil || string(data) != existing {
		t.Fatal("regression collision modified existing report")
	}

	f.assertReports(true, false)
}

func TestHostAcceptanceOrchestrationFinalCollision(t *testing.T) {
	f := newHostAcceptanceTestFixture(t, profile.ModeCapacity)

	path := filepath.Join(
		f.settings.ArtifactDirectory,
		hostAcceptanceReportFilename,
	)

	const existing = "competing acceptance report\n"

	f.after = func(name string) {
		if name == "runtime" {
			if err := os.WriteFile(path, []byte(existing), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}

	err := f.run(t.Context())

	if err == nil || !slices.Equal(f.calls, acceptanceTestStages) {
		t.Fatalf("final collision: calls=%v err=%v", f.calls, err)
	}

	data, err := os.ReadFile(path) // #nosec G304 -- Test-owned temporary report.
	if err != nil || string(data) != existing {
		t.Fatal("final publication modified competing report")
	}

	f.assertReports(true, true)
}
