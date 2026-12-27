package host

import (
	"errors"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/hostevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func shutdownModeTestExpectation() hostevidence.ShutdownExpectation {
	return hostevidence.ShutdownExpectation{
		InstanceID:          "capacity-instance",
		VMID:                "capacity-vm",
		RuntimeID:           2,
		BaselineTime:        capacityTestTime(30),
		ReadinessAcceptedAt: capacityTestTime(31),
		ActiveTime:          capacityTestTime(32),
		TCPRequests:         5,
		UDPRequests:         7,
	}
}

func unusedStandardShutdownModeVerifier(
	t *testing.T,
) hostShutdownFinalVerifier {
	t.Helper()

	return func(
		string,
		string,
		hostevidence.ShutdownExpectation,
	) (hostevidence.VerifiedHostShutdownEvidence, error) {
		t.Fatal("unexpected standard final verification")

		return hostevidence.VerifiedHostShutdownEvidence{}, nil
	}
}

func unusedAdditionalShutdownModeVerifier(
	t *testing.T,
) hostShutdownAdditionalVerifier {
	t.Helper()

	return func(
		string,
		string,
		hostevidence.ShutdownExpectation,
		func(evidence.Snapshot) error,
	) (hostevidence.VerifiedHostShutdownEvidence, error) {
		t.Fatal("unexpected additional final verification")

		return hostevidence.VerifiedHostShutdownEvidence{}, nil
	}
}

func TestHostShutdownModeVerifierStandard(t *testing.T) {
	expected := shutdownModeTestExpectation()
	calls := 0

	sentinel := errors.New("standard verification result")

	verify, err := newHostShutdownModeVerifierWith(
		profile.ModeStandard,
		hostCapacityBaseline{},
		func(
			consolePath string,
			filePath string,
			actual hostevidence.ShutdownExpectation,
		) (hostevidence.VerifiedHostShutdownEvidence, error) {
			calls++

			if consolePath != "console.jsonl" ||
				filePath != "file.jsonl" ||
				actual != expected {
				t.Fatal("standard verification inputs changed")
			}

			return hostevidence.VerifiedHostShutdownEvidence{}, sentinel
		},
		unusedAdditionalShutdownModeVerifier(t),
	)

	if err != nil || verify == nil || calls != 0 {
		t.Fatalf("standard verifier construction = %v", err)
	}

	result, err := verify("console.jsonl", "file.jsonl", expected)

	if !errors.Is(err, sentinel) ||
		result != (hostevidence.VerifiedHostShutdownEvidence{}) ||
		calls != 1 {
		t.Fatalf("standard verification result = %v, calls = %d", err, calls)
	}
}

func TestHostShutdownModeVerifierCapacity(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)
	expected := shutdownModeTestExpectation()

	tests := []struct {
		name        string
		invalidFile bool
	}{
		{"both sinks valid", false},
		{"file capacity evidence invalid", true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			console := finalCapacityTestSnapshot(
				t,
				finalCapacityTestTimeline(),
			)

			fileRecords := finalCapacityTestTimeline()

			if test.invalidFile {
				fileRecords[9] = capacityTestMetric(
					9, 1, 0, 1, 6, 4, 0, 0,
				)
			}

			file := finalCapacityTestSnapshot(t, fileRecords)

			calls := 0
			checks := 0

			verify, err := newHostShutdownModeVerifierWith(
				profile.ModeCapacity,
				baseline,
				unusedStandardShutdownModeVerifier(t),
				func(
					consolePath string,
					filePath string,
					actual hostevidence.ShutdownExpectation,
					check func(evidence.Snapshot) error,
				) (hostevidence.VerifiedHostShutdownEvidence, error) {
					calls++

					if consolePath != "console.jsonl" ||
						filePath != "file.jsonl" ||
						actual != expected ||
						check == nil {
						t.Fatal("incorrect capacity verification inputs")
					}

					for _, snapshot := range []evidence.Snapshot{
						console,
						file,
					} {
						checks++

						if err := check(snapshot); err != nil {
							return hostevidence.VerifiedHostShutdownEvidence{}, err
						}
					}

					// Only the mode-specific callback composition
					// is under test here. Generic evidence verification
					// is independently qualified in hostevidence.
					return hostevidence.VerifiedHostShutdownEvidence{}, nil
				},
			)

			if err != nil || verify == nil || calls != 0 {
				t.Fatalf("capacity verifier construction = %v", err)
			}

			result, err := verify("console.jsonl", "file.jsonl", expected)

			if test.invalidFile {
				if !errors.Is(err, errInvalidHostCapacityEvidence) {
					t.Fatalf("invalid capacity verification error = %v", err)
				}
			} else if err != nil {
				t.Fatalf("valid capacity verification rejected: %v", err)
			}

			if calls != 1 || checks != 2 {
				t.Fatalf("verification calls = %d, checks = %d", calls, checks)
			}

			if result != (hostevidence.VerifiedHostShutdownEvidence{}) {
				t.Fatal("unexpected synthetic verification result")
			}
		})
	}
}

func TestHostShutdownModeVerifierIdentity(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)

	verify, err := newHostShutdownModeVerifierWith(
		profile.ModeCapacity,
		baseline,
		unusedStandardShutdownModeVerifier(t),
		unusedAdditionalShutdownModeVerifier(t),
	)

	if err != nil || verify == nil {
		t.Fatalf("capacity verifier construction = %v", err)
	}

	tests := []struct {
		name   string
		mutate func(*hostevidence.ShutdownExpectation)
	}{
		{
			"wrong instance",
			func(e *hostevidence.ShutdownExpectation) {
				e.InstanceID = "another-instance"
			},
		},
		{
			"wrong VM",
			func(e *hostevidence.ShutdownExpectation) {
				e.VMID = "another-vm"
			},
		},
		{
			"wrong runtime",
			func(e *hostevidence.ShutdownExpectation) {
				e.RuntimeID = 1
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			expected := shutdownModeTestExpectation()
			test.mutate(&expected)

			result, err := verify(
				"console.jsonl",
				"file.jsonl",
				expected,
			)

			if !errors.Is(err, errInvalidHostCapacityEvidence) ||
				result != (hostevidence.VerifiedHostShutdownEvidence{}) {
				t.Fatalf("uncorrelated capacity expectation accepted: %v", err)
			}
		})
	}
}

func TestHostShutdownModeVerifierInvalid(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)

	standard := unusedStandardShutdownModeVerifier(t)
	additional := unusedAdditionalShutdownModeVerifier(t)

	tests := []struct {
		name       string
		mode       profile.Mode
		baseline   hostCapacityBaseline
		standard   hostShutdownFinalVerifier
		additional hostShutdownAdditionalVerifier
	}{
		{
			"unknown mode",
			profile.Mode("unknown"),
			hostCapacityBaseline{},
			standard,
			additional,
		},
		{
			"missing mode",
			profile.Mode(""),
			hostCapacityBaseline{},
			standard,
			additional,
		},
		{
			"missing capacity baseline",
			profile.ModeCapacity,
			hostCapacityBaseline{},
			standard,
			additional,
		},
		{
			"unexpected standard baseline",
			profile.ModeStandard,
			baseline,
			standard,
			additional,
		},
		{
			"missing standard verifier",
			profile.ModeStandard,
			hostCapacityBaseline{},
			nil,
			additional,
		},
		{
			"missing additional verifier",
			profile.ModeCapacity,
			baseline,
			standard,
			nil,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			verify, err := newHostShutdownModeVerifierWith(
				test.mode,
				test.baseline,
				test.standard,
				test.additional,
			)

			if err == nil || verify != nil {
				t.Fatal("invalid mode verifier constructed")
			}
		})
	}
}

func TestHostShutdownModeVerifierNativeConstruction(t *testing.T) {
	tests := []struct {
		mode     profile.Mode
		baseline hostCapacityBaseline
	}{
		{
			profile.ModeStandard,
			hostCapacityBaseline{},
		},
		{
			profile.ModeCapacity,
			capacityTestAcquireBaseline(t),
		},
	}

	for _, test := range tests {
		t.Run(string(test.mode), func(t *testing.T) {
			verify, err := newHostShutdownModeVerifier(
				test.mode,
				test.baseline,
			)

			if err != nil || verify == nil {
				t.Fatalf("native mode verifier construction = %v", err)
			}
		})
	}
}

func TestHostShutdownModeVerifierBinding(t *testing.T) {
	owned, destinations := ownedShutdownFixture(t)
	input, output := unusedOwnedShutdownIO(t)

	termination, err := newHostTermination(owned)
	if err != nil {
		t.Fatal(err)
	}

	expected := shutdownModeTestExpectation()
	sentinel := errors.New("bound final verification failure")
	calls := 0

	operations, err := bindOwnedHostShutdownOperationsWithVerifier(
		owned,
		destinations,
		termination,
		input,
		output,
		func(
			consolePath string,
			filePath string,
			actual hostevidence.ShutdownExpectation,
		) (hostevidence.VerifiedHostShutdownEvidence, error) {
			calls++

			if consolePath != destinations.consolePath ||
				filePath != destinations.filePath ||
				actual != expected {
				t.Fatal("bound final verification inputs changed")
			}

			return hostevidence.VerifiedHostShutdownEvidence{}, sentinel
		},
	)

	if err != nil || calls != 0 {
		t.Fatalf("mode-aware shutdown binding = %v", err)
	}

	if operations.termination != termination ||
		operations.verifyFinal == nil {
		t.Fatal("shutdown termination or verifier binding changed")
	}

	result, err := operations.verifyFinal(expected)

	if !errors.Is(err, sentinel) || result != nil || calls != 1 {
		t.Fatalf("bound verification result = %v, calls = %d", err, calls)
	}
}

func TestHostShutdownModeVerifierBindingMissingVerifier(t *testing.T) {
	owned, destinations := ownedShutdownFixture(t)
	input, output := unusedOwnedShutdownIO(t)

	termination, err := newHostTermination(owned)
	if err != nil {
		t.Fatal(err)
	}

	operations, err := bindOwnedHostShutdownOperationsWithVerifier(
		owned,
		destinations,
		termination,
		input,
		output,
		nil,
	)

	if err == nil || operations.verifyFinal != nil {
		t.Fatal("missing final verifier permitted shutdown binding")
	}
}
