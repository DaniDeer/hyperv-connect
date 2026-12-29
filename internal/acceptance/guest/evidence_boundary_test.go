package guest

import (
	"context"
	"errors"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/reportfile"
)

func TestGuestEvidenceInvalidPhaseCounters(t *testing.T) {
	for _, counters := range []receipt.Counters{
		{
			SentDatagrams:     3,
			ReceivedDatagrams: 3,
			SentBytes:         99,
			ReceivedBytes:     123,
		},
		{
			SentDatagrams:     4,
			ReceivedDatagrams: 3,
			SentBytes:         132,
			ReceivedBytes:     123,
		},
		{
			SentDatagrams:     4,
			ReceivedDatagrams: 4,
			SentBytes:         0,
			ReceivedBytes:     164,
		},
		{
			SentDatagrams:     4,
			ReceivedDatagrams: 4,
			SentBytes:         132,
			ReceivedBytes:     -1,
		},
	} {
		evidence := newGuestInitialEvidenceFixture()
		evidence.counters = counters

		files, err := renderGuestEvidence(evidence)

		if len(files) != 0 ||
			!errors.Is(err, errInvalidGuestEvidence) {
			t.Fatalf("invalid initial counters accepted: %+v %v", counters, err)
		}
	}

	evidence := newGuestInitialEvidenceFixture()
	evidence.phase = guestEvidenceRecovered

	files, err := renderGuestEvidence(evidence)

	if len(files) != 0 ||
		!errors.Is(err, errInvalidGuestEvidence) {
		t.Fatalf("initial counters accepted for recovered phase: %v", err)
	}
}

func TestGuestEvidenceMaximumByteCounters(t *testing.T) {
	evidence := newGuestInitialEvidenceFixture()

	evidence.counters.SentBytes = math.MaxInt64
	evidence.counters.ReceivedBytes = math.MaxInt64

	files, err := renderGuestEvidence(evidence)
	if err != nil {
		t.Fatal(err)
	}

	requireGuestEvidenceFiles(
		t, files, "network-initial.log", "guest.tap",
	)

	if !strings.Contains(
		files[0].content,
		"Sent bytes: 9223372036854775807\n",
	) || !strings.Contains(
		files[0].content,
		"Received bytes: 9223372036854775807\n",
	) {
		t.Fatal("maximum byte counters changed during rendering")
	}
}

func TestGuestEvidenceRecoveryDurationBoundaries(t *testing.T) {
	for _, test := range []struct {
		elapsed time.Duration
		line    string
	}{
		{
			elapsed: 0,
			line:    "# Recovery observation: 0 seconds\n",
		},
		{
			elapsed: time.Second - time.Nanosecond,
			line:    "# Recovery observation: 0 seconds\n",
		},
		{
			elapsed: time.Second,
			line:    "# Recovery observation: 1 seconds\n",
		},
		{
			elapsed: 120*time.Second - time.Nanosecond,
			line:    "# Recovery observation: 119 seconds\n",
		},
	} {
		files, err := renderGuestEvidence(guestEvidence{
			phase:   guestEvidenceRecovery,
			mode:    profile.ModeStandard,
			elapsed: test.elapsed,
		})

		if err != nil {
			t.Fatal(err)
		}

		requireGuestEvidenceFiles(t, files, "recovery.tap")

		if !strings.HasSuffix(files[0].content, test.line) {
			t.Fatalf("incorrect duration evidence: %q", files[0].content)
		}
	}
}

func TestGuestEvidenceInconsistentPhaseFields(t *testing.T) {
	initial := newGuestInitialEvidenceFixture()

	completion := receipt.Receipt{
		Kind:          receipt.GuestAccepted,
		RunID:         strings.Repeat("1", 32),
		ConsoleSHA256: strings.Repeat("a", 64),
		Counters: receipt.Counters{
			SentDatagrams:     1,
			ReceivedDatagrams: 1,
			SentBytes:         33,
			ReceivedBytes:     41,
		},
	}

	for _, evidence := range []guestEvidence{
		{
			phase:    guestEvidenceInitial,
			mode:     profile.ModeStandard,
			counters: initial.counters,
			elapsed:  time.Second,
		},
		{
			phase:      guestEvidenceInitial,
			mode:       profile.ModeStandard,
			counters:   initial.counters,
			completion: completion,
		},
		{
			phase:    guestEvidenceRecovery,
			mode:     profile.ModeCapacity,
			counters: initial.counters,
		},
		{
			phase:      guestEvidenceShutdown,
			mode:       profile.ModeStandard,
			completion: completion,
			elapsed:    time.Second,
		},
		{
			phase:      guestEvidenceShutdown,
			mode:       profile.ModeStandard,
			completion: completion,
			counters:   initial.counters,
		},
		{
			phase: guestEvidencePhase(255),
			mode:  profile.ModeStandard,
		},
	} {
		files, err := renderGuestEvidence(evidence)

		if len(files) != 0 ||
			!errors.Is(err, errInvalidGuestEvidence) {
			t.Fatalf("inconsistent evidence accepted: %+v %v", evidence, err)
		}
	}
}

func TestGuestEvidenceInvalidShutdownReceipts(t *testing.T) {
	valid := receipt.Receipt{
		Kind:          receipt.GuestAccepted,
		RunID:         strings.Repeat("1", 32),
		ConsoleSHA256: strings.Repeat("a", 64),
		Counters: receipt.Counters{
			SentDatagrams:     1,
			ReceivedDatagrams: 1,
			SentBytes:         33,
			ReceivedBytes:     41,
		},
	}

	wrongKind := valid
	wrongKind.Kind = receipt.HostStopped

	wrongDigest := valid
	wrongDigest.ConsoleSHA256 = strings.Repeat("A", 64)

	wrongRun := valid
	wrongRun.RunID = strings.Repeat("0", 32)

	wrongCounters := valid
	wrongCounters.Counters.ReceivedDatagrams = 0

	for _, value := range []receipt.Receipt{
		wrongKind,
		wrongDigest,
		wrongRun,
		wrongCounters,
	} {
		files, err := renderGuestEvidence(guestEvidence{
			phase:      guestEvidenceShutdown,
			mode:       profile.ModeStandard,
			completion: value,
		})

		if len(files) != 0 ||
			!errors.Is(err, errInvalidGuestEvidence) {
			t.Fatalf("invalid shutdown receipt accepted: %+v %v", value, err)
		}
	}
}

func TestGuestEvidenceMissingPublicationDependencies(t *testing.T) {
	var missing context.Context

	directory := t.TempDir()
	evidence := newGuestInitialEvidenceFixture()

	calls := 0

	publish := func(_ string, _ []byte) error {
		calls++

		return nil
	}

	for _, err := range []error{
		publishGuestEvidenceWith(
			missing,
			directory,
			evidence,
			publish,
		),
		publishGuestEvidenceWith(
			t.Context(),
			directory,
			evidence,
			nil,
		),
	} {
		if !errors.Is(err, errInvalidGuestEvidence) {
			t.Fatalf("invalid publication dependency accepted: %v", err)
		}
	}

	if calls != 0 {
		t.Fatal("invalid publication acquired a destination")
	}
}

func TestGuestEvidenceCancelledBeforePublication(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	calls := 0

	err := publishGuestEvidenceWith(
		ctx,
		t.TempDir(),
		newGuestInitialEvidenceFixture(),
		func(_ string, _ []byte) error {
			calls++

			return nil
		},
	)

	if calls != 0 ||
		!errors.Is(err, errGuestEvidence) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled publication executed: %d %v", calls, err)
	}
}

func TestGuestEvidenceCombinedPublicationCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	failure := errors.New("publication operation failed")
	calls := 0

	err := publishGuestEvidenceWith(
		ctx,
		t.TempDir(),
		newGuestInitialEvidenceFixture(),
		func(_ string, _ []byte) error {
			calls++
			cancel()

			return failure
		},
	)

	if calls != 1 ||
		!errors.Is(err, errGuestEvidence) ||
		!errors.Is(err, failure) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("combined publication failure lost: %d %v", calls, err)
	}
}

func TestGuestEvidenceSecondDestinationCollision(t *testing.T) {
	directory := t.TempDir()

	root, err := os.OpenRoot(directory)
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	}()

	const existing = "existing report must remain unchanged\n"

	if err := root.WriteFile(
		"guest.tap",
		[]byte(existing),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	err = publishGuestEvidence(
		t.Context(),
		directory,
		newGuestInitialEvidenceFixture(),
	)

	if !errors.Is(err, errGuestEvidence) ||
		!errors.Is(err, reportfile.ErrExists) {
		t.Fatalf("existing TAP report accepted: %v", err)
	}

	actual, err := root.ReadFile("guest.tap")

	if err != nil || string(actual) != existing {
		t.Fatalf("existing TAP report changed: %q %v", actual, err)
	}

	log, err := root.ReadFile("network-initial.log")

	if err != nil || !strings.Contains(
		string(log),
		"PASS: initial network probes completed.",
	) {
		t.Fatalf("completed network evidence lost: %q %v", log, err)
	}

	entries, err := os.ReadDir(directory)

	if err != nil || len(entries) != 2 {
		t.Fatalf("unexpected publication residue: %v %v", entries, err)
	}

	t.Log("Completed evidence preserved after subsequent TAP collision")
}
