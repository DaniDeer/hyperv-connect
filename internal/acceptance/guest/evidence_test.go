package guest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/reportfile"
)

const expectedGuestEvidenceTAP = `TAP version 13
ok 1 - Guest interface exists
ok 2 - Expected guest IPv4 address
ok 3 - Default route through gateway
ok 4 - Local HTTP service
ok 5 - Local DNS over UDP
ok 6 - Local DNS over TCP
ok 7 - Default system resolver
ok 8 - Host DNS over UDP
ok 9 - Host DNS over TCP
ok 10 - Host DNS through system resolver
ok 11 - External TCP: no authorized endpoint configured # SKIP
ok 12 - Negative TCP policy: no test endpoint configured # SKIP
1..12
`

const expectedGuestRecoveryEvidenceTAP = `TAP version 13
1..3
ok 1 - Initial gateway connectivity
ok 2 - Transport interruption
ok 3 - Gateway recovery
# Recovery observation: 3 seconds
`

func newGuestInitialEvidenceFixture() guestEvidence {
	return guestEvidence{
		phase: guestEvidenceInitial,
		mode:  profile.ModeStandard,
		counters: receipt.Counters{
			SentDatagrams:     4,
			ReceivedDatagrams: 4,
			SentBytes:         132,
			ReceivedBytes:     164,
		},
	}
}

func requireGuestEvidenceFiles(
	t *testing.T,
	files []guestEvidenceFile,
	names ...string,
) {
	t.Helper()

	if len(files) != len(names) {
		t.Fatalf("unexpected evidence file count: %d", len(files))
	}

	for index, name := range names {
		if files[index].name != name ||
			files[index].content == "" ||
			!strings.HasSuffix(files[index].content, "\n") {
			t.Fatalf("invalid evidence file: %+v", files[index])
		}
	}
}

func TestGuestEvidenceInitial(t *testing.T) {
	files, err := renderGuestEvidence(newGuestInitialEvidenceFixture())
	if err != nil {
		t.Fatal(err)
	}

	requireGuestEvidenceFiles(
		t, files, "network-initial.log", "guest.tap",
	)

	if files[1].content != expectedGuestEvidenceTAP ||
		!strings.Contains(files[0].content, "Sent datagrams: 4\n") ||
		!strings.Contains(files[0].content, "Received bytes: 164\n") ||
		!strings.Contains(files[0].content, "PASS: initial network probes completed.") {
		t.Fatalf("unexpected initial evidence: %+v", files)
	}
}

func TestGuestEvidenceCapacity(t *testing.T) {
	evidence := newGuestInitialEvidenceFixture()
	evidence.mode = profile.ModeCapacity

	files, err := renderGuestEvidence(evidence)
	if err != nil {
		t.Fatal(err)
	}

	requireGuestEvidenceFiles(
		t,
		files,
		"network-initial.log",
		"network-capacity.log",
		"guest.tap",
	)

	if files[2].content != expectedGuestEvidenceTAP ||
		!strings.Contains(
			files[1].content,
			"host rejection and metric evidence is still required",
		) {
		t.Fatalf("incorrect capacity evidence: %+v", files)
	}
}

func TestGuestEvidenceRecovery(t *testing.T) {
	evidence := guestEvidence{
		phase:   guestEvidenceRecovery,
		mode:    profile.ModeStandard,
		elapsed: 3500 * time.Millisecond,
	}

	files, err := renderGuestEvidence(evidence)
	if err != nil {
		t.Fatal(err)
	}

	requireGuestEvidenceFiles(t, files, "recovery.tap")

	if files[0].content != expectedGuestRecoveryEvidenceTAP {
		t.Fatalf("incorrect recovery TAP: %q", files[0].content)
	}

	evidence.mode = profile.ModeCapacity

	files, err = renderGuestEvidence(evidence)
	if err != nil {
		t.Fatal(err)
	}

	requireGuestEvidenceFiles(t, files, "network-hold.log", "recovery.tap")

	if files[1].content != expectedGuestRecoveryEvidenceTAP ||
		!strings.Contains(files[0].content, "Recovery hold sockets explicitly released") {
		t.Fatalf("incorrect capacity recovery evidence: %+v", files)
	}
}

func TestGuestEvidenceRecovered(t *testing.T) {
	evidence := guestEvidence{
		phase: guestEvidenceRecovered,
		mode:  profile.ModeCapacity,
		counters: receipt.Counters{
			SentDatagrams:     1,
			ReceivedDatagrams: 1,
			SentBytes:         33,
			ReceivedBytes:     41,
		},
	}

	files, err := renderGuestEvidence(evidence)
	if err != nil {
		t.Fatal(err)
	}

	requireGuestEvidenceFiles(
		t, files, "network-recovered.log", "guest-recovered.tap",
	)

	if files[1].content != expectedGuestEvidenceTAP ||
		!strings.Contains(files[0].content, "Received datagrams: 1\n") {
		t.Fatalf("incorrect recovered evidence: %+v", files)
	}
}

func TestGuestEvidenceShutdown(t *testing.T) {
	value := receipt.Receipt{
		Kind:          receipt.GuestAccepted,
		RunID:         strings.Repeat("1", 32),
		ConsoleSHA256: strings.Repeat("a", 64),
		Counters: receipt.Counters{
			SentDatagrams:     3,
			ReceivedDatagrams: 3,
			SentBytes:         99,
			ReceivedBytes:     123,
		},
	}

	files, err := renderGuestEvidence(guestEvidence{
		phase:      guestEvidenceShutdown,
		mode:       profile.ModeStandard,
		completion: value,
	})

	if err != nil {
		t.Fatal(err)
	}

	requireGuestEvidenceFiles(t, files, "network-shutdown.log")

	for _, expected := range []string{
		"Transport loss independently observed",
		"Owned sockets released",
		"Managed guest service stopped",
		value.RunID,
		value.ConsoleSHA256,
		"Received bytes: 123\n",
	} {
		if !strings.Contains(files[0].content, expected) {
			t.Fatalf("missing shutdown evidence: %q", expected)
		}
	}

	if strings.Contains(files[0].content, "SHUTDOWN-COMPLETE") ||
		strings.Contains(files[0].content, "GUEST-ACCEPTED") {
		t.Fatal("human-readable evidence contains a synchronization marker")
	}
}

func TestGuestEvidenceInvalid(t *testing.T) {
	for _, evidence := range []guestEvidence{
		{},
		{
			phase: guestEvidenceInitial,
			mode:  profile.ModeStandard,
		},
		{
			phase:   guestEvidenceRecovery,
			mode:    profile.ModeStandard,
			elapsed: -time.Second,
		},
		{
			phase:   guestEvidenceRecovery,
			mode:    profile.ModeStandard,
			elapsed: 120 * time.Second,
		},
		{
			phase: guestEvidenceShutdown,
			mode:  profile.ModeStandard,
		},
		{
			phase: guestEvidenceRecovery,
			mode:  profile.Mode("unknown"),
		},
	} {
		files, err := renderGuestEvidence(evidence)

		if len(files) != 0 || !errors.Is(err, errInvalidGuestEvidence) {
			t.Fatalf("invalid evidence accepted: %+v %v", evidence, err)
		}
	}
}

func TestGuestEvidenceInvalidDestination(t *testing.T) {
	err := publishGuestEvidence(
		t.Context(),
		"relative",
		newGuestInitialEvidenceFixture(),
	)

	if !errors.Is(err, errInvalidGuestEvidence) {
		t.Fatalf("invalid report destination accepted: %v", err)
	}
}

func TestGuestEvidenceCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	calls := 0

	err := publishGuestEvidenceWith(
		ctx,
		t.TempDir(),
		newGuestInitialEvidenceFixture(),
		func(_ string, _ []byte) error {
			calls++
			cancel()

			return nil
		},
	)

	if calls != 1 ||
		!errors.Is(err, errGuestEvidence) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("publication continued after cancellation: %d %v", calls, err)
	}
}

func TestGuestEvidencePublicationFailure(t *testing.T) {
	directory := t.TempDir()
	failure := errors.New("publication failed")
	calls := 0

	err := publishGuestEvidenceWith(
		t.Context(),
		directory,
		newGuestInitialEvidenceFixture(),
		func(path string, contents []byte) error {
			calls++

			if path != filepath.Join(directory, "network-initial.log") ||
				len(contents) == 0 {
				t.Fatal("unexpected publication operation")
			}

			return failure
		},
	)

	if calls != 1 ||
		!errors.Is(err, errGuestEvidence) ||
		!errors.Is(err, failure) {
		t.Fatalf("publication failure lost: %d %v", calls, err)
	}
}

func TestGuestEvidenceNativePublication(t *testing.T) {
	directory := t.TempDir()

	evidence := newGuestInitialEvidenceFixture()

	if err := publishGuestEvidence(
		t.Context(), directory, evidence,
	); err != nil {
		t.Fatal(err)
	}

	root, err := os.OpenRoot(directory)
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	}()

	tap, err := root.ReadFile("guest.tap")
	if err != nil || string(tap) != expectedGuestEvidenceTAP {
		t.Fatalf("incorrect published TAP: %q %v", tap, err)
	}

	original, err := root.ReadFile("network-initial.log")
	if err != nil {
		t.Fatal(err)
	}

	evidence.counters.SentBytes++

	err = publishGuestEvidence(t.Context(), directory, evidence)

	if !errors.Is(err, errGuestEvidence) ||
		!errors.Is(err, reportfile.ErrExists) {
		t.Fatalf("existing evidence accepted: %v", err)
	}

	actual, err := root.ReadFile("network-initial.log")

	if err != nil || string(actual) != string(original) {
		t.Fatalf("existing evidence changed: %q %v", actual, err)
	}

	t.Log("Native TAP publication and no-replacement evidence verified")
}
