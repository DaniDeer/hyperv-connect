package hostevidence

import (
	"slices"
	"testing"
)

func TestCompareHostEvidenceAdditionalCriticalRecord(t *testing.T) {
	t.Parallel()

	consoleRecords := hostEvidenceTestLifecycleFixture()
	fileRecords := slices.Clone(consoleRecords)

	fileRecords = append(
		fileRecords,
		hostEvidenceTestRecord("host.waiting", "INFO", ""),
	)

	assertHostSinksMismatched(t, consoleRecords, fileRecords)
}

func TestCompareHostEvidenceMatchingDependencyErrors(t *testing.T) {
	t.Parallel()

	records := hostEvidenceTestLifecycleFixture()

	records = append(
		records,
		hostEvidenceTestRecord("dependency.diagnostic", "ERROR", ""),
	)

	console := hostEvidenceTestSnapshot(t, records...)
	file := hostEvidenceTestSnapshot(t, records...)

	if err := compareHostEvidence(console, file); err != nil {
		t.Fatalf("matching dependency diagnostic rejected: %v", err)
	}
}

func TestCompareHostEvidenceInvalidExcludedRecord(t *testing.T) {
	t.Parallel()

	consoleRecords := hostEvidenceTestLifecycleFixture()

	t.Run("malformed excluded record", func(t *testing.T) {
		fileRecords := slices.Clone(consoleRecords)

		fileRecords = append(
			fileRecords,
			`{"msg":"unrelated.event","level":"DEBUG"}`,
		)

		console := hostEvidenceTestSnapshot(t, consoleRecords...)
		file := hostEvidenceTestSnapshot(t, fileRecords...)

		if err := compareHostEvidence(console, file); err == nil {
			t.Fatal("invalid excluded record accepted")
		}
	})

	t.Run("mixed identity in DEBUG record", func(t *testing.T) {
		fileRecords := slices.Clone(consoleRecords)

		fileRecords = append(
			fileRecords,
			hostEvidenceTestRecord("host.waiting", "DEBUG", ""),
		)

		flowFixtureSetField(
			t,
			fileRecords,
			len(fileRecords)-1,
			"service.instance.id",
			`"22222222222222222222222222222222"`,
		)

		console := hostEvidenceTestSnapshot(t, consoleRecords...)
		file := hostEvidenceTestSnapshot(t, fileRecords...)

		if err := compareHostEvidence(console, file); err == nil {
			t.Fatal("mixed identity in excluded record accepted")
		}
	})
}

func TestCompareHostEvidenceCriticalLevelMismatch(t *testing.T) {
	t.Parallel()

	consoleRecords := hostEvidenceTestLifecycleFixture()
	fileRecords := slices.Clone(consoleRecords)

	flowFixtureSetField(
		t,
		fileRecords,
		0,
		"level",
		`"WARN"`,
	)

	assertHostSinksMismatched(t, consoleRecords, fileRecords)
}

func TestCompareHostEvidenceMissingCriticalRecords(t *testing.T) {
	t.Parallel()

	consoleRecords := hostEvidenceTestLifecycleFixture()

	fileRecords := []string{
		hostEvidenceTestRecord("host.waiting", "DEBUG", ""),
	}

	assertHostSinksMismatched(t, consoleRecords, fileRecords)
}
