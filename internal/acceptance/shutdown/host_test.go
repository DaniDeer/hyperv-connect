package shutdown

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

const shutdownRunID = "0123456789abcdef0123456789abcdef"

type hostFixture struct {
	authorization receipt.Receipt
	ready         receipt.Receipt
	stopped       receipt.Receipt
	accepted      receipt.Receipt
	digest        [sha256.Size]byte
}

func newHostFixture() hostFixture {
	digest := sha256.Sum256([]byte("qualified console evidence\n"))
	encoded := hex.EncodeToString(digest[:])

	return hostFixture{
		authorization: receipt.Receipt{
			Kind:  receipt.ShutdownAuthorized,
			RunID: shutdownRunID,
		},
		ready: receipt.Receipt{
			Kind:  receipt.ShutdownReady,
			RunID: shutdownRunID,
			Counters: receipt.Counters{
				SentDatagrams:     1,
				ReceivedDatagrams: 1,
				SentBytes:         128,
				ReceivedBytes:     128,
			},
		},
		stopped: receipt.Receipt{
			Kind:          receipt.HostStopped,
			RunID:         shutdownRunID,
			ConsoleSHA256: encoded,
		},
		accepted: receipt.Receipt{
			Kind:          receipt.GuestAccepted,
			RunID:         shutdownRunID,
			ConsoleSHA256: encoded,
			Counters: receipt.Counters{
				SentDatagrams:     3,
				ReceivedDatagrams: 3,
				SentBytes:         384,
				ReceivedBytes:     384,
			},
		},
		digest: digest,
	}
}

type hostStep struct {
	name string
	next HostState
	run  func(*Host) error
}

func hostSteps(f hostFixture) []hostStep {
	return []hostStep{
		{
			"baseline",
			HostAuthorizeGuest,
			(*Host).BaselineVerified,
		},
		{
			"authorization",
			HostAwaitGuestReady,
			func(h *Host) error {
				return h.AuthorizationPublished(f.authorization)
			},
		},
		{
			"readiness",
			HostAwaitActiveEvidence,
			func(h *Host) error {
				return h.AcceptGuestReady(f.ready)
			},
		},
		{
			"active_evidence",
			HostRequestShutdown,
			(*Host).ActiveEvidenceVerified,
		},
		{
			"shutdown_request",
			HostAwaitExit,
			(*Host).ShutdownRequested,
		},
		{
			"process_exit",
			HostVerifyFinalEvidence,
			(*Host).ExitObserved,
		},
		{
			"final_evidence",
			HostPublishExitEvidence,
			func(h *Host) error {
				return h.FinalEvidenceVerified(f.digest)
			},
		},
		{
			"exit_report",
			HostPublishCompletion,
			(*Host).ExitEvidencePublished,
		},
		{
			"host_completion",
			HostAwaitGuestCompletion,
			func(h *Host) error {
				return h.CompletionPublished(f.stopped)
			},
		},
		{
			"guest_completion",
			HostFinalVerification,
			func(h *Host) error {
				return h.AcceptGuestCompletion(f.accepted)
			},
		},
		{
			"complete",
			HostCompleted,
			(*Host).Complete,
		},
	}
}

func hostAt(t *testing.T, count int) *Host {
	t.Helper()

	h, err := NewHost(shutdownRunID)
	if err != nil {
		t.Fatalf("NewHost() failed: %v", err)
	}

	if h.State() != HostAwaitInactiveBaseline {
		t.Fatalf("initial state = %v", h.State())
	}

	for _, step := range hostSteps(newHostFixture())[:count] {
		if err := step.run(h); err != nil {
			t.Fatalf("%s transition failed: %v", step.name, err)
		}

		if h.State() != step.next {
			t.Fatalf(
				"%s state = %v, want %v",
				step.name,
				h.State(),
				step.next,
			)
		}
	}

	return h
}

func TestHostShutdownTransitions(t *testing.T) {
	f := newHostFixture()

	for _, value := range []receipt.Receipt{
		f.authorization,
		f.ready,
		f.stopped,
		f.accepted,
	} {
		if _, err := receipt.Encode(value); err != nil {
			t.Fatalf("invalid receipt fixture: %v", err)
		}
	}

	h := hostAt(t, len(hostSteps(f)))

	if h.State() != HostCompleted {
		t.Fatalf("final state = %v, want completed", h.State())
	}
}

func TestHostShutdownInvalidRunIdentity(t *testing.T) {
	for _, value := range []string{
		"",
		"invalid",
		strings.Repeat("0", 32),
		strings.ToUpper(shutdownRunID),
		shutdownRunID + "0",
		shutdownRunID[:31],
		" " + shutdownRunID,
	} {
		h, err := NewHost(value)

		if !errors.Is(err, ErrInvalidRunIdentity) {
			t.Errorf("NewHost(%q) error = %v", value, err)
		}

		if h != nil {
			t.Errorf("NewHost(%q) returned an invalid host", value)
		}
	}
}

func TestHostShutdownInvalidTransitions(t *testing.T) {
	steps := hostSteps(newHostFixture())

	for current := 0; current <= len(steps); current++ {
		for index, step := range steps {
			if current == index {
				continue
			}

			h := hostAt(t, current)

			want := HostFailed
			if h.State() == HostCompleted {
				want = HostCompleted
			}

			err := step.run(h)

			if !errors.Is(err, ErrInvalidTransition) {
				t.Fatalf(
					"state index %d, transition %s: error = %v",
					current,
					step.name,
					err,
				)
			}

			if h.State() != want {
				t.Fatalf(
					"state index %d, transition %s: state = %v, want %v",
					current,
					step.name,
					h.State(),
					want,
				)
			}
		}
	}
}

func TestHostShutdownFailureTerminal(t *testing.T) {
	steps := hostSteps(newHostFixture())

	for current := range steps {
		h := hostAt(t, current)

		if err := h.Fail(); err != nil {
			t.Fatalf("Fail() at state index %d: %v", current, err)
		}

		if h.State() != HostFailed {
			t.Fatalf("state after Fail() = %v", h.State())
		}

		for _, step := range steps {
			if err := step.run(h); !errors.Is(err, ErrInvalidTransition) {
				t.Fatalf("failed run accepted %s: %v", step.name, err)
			}

			if h.State() != HostFailed {
				t.Fatalf("failed run changed state: %v", h.State())
			}
		}

		if err := h.Fail(); !errors.Is(err, ErrInvalidTransition) {
			t.Fatalf("repeated Fail() error = %v", err)
		}
	}

	h := hostAt(t, len(steps))

	if err := h.Fail(); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("completed Fail() error = %v", err)
	}

	if h.State() != HostCompleted {
		t.Fatalf("completed run changed state: %v", h.State())
	}
}

func TestHostShutdownInvalidReceipt(t *testing.T) {
	f := newHostFixture()

	wrongRun := strings.Repeat("a", 32)
	wrongDigest := strings.Repeat("b", 64)

	type testCase struct {
		name   string
		before int
		value  receipt.Receipt
		change func(*receipt.Receipt)
		accept func(*Host, receipt.Receipt) error
	}

	tests := []testCase{
		{
			"authorization_wrong_run",
			1, f.authorization,
			func(r *receipt.Receipt) { r.RunID = wrongRun },
			(*Host).AuthorizationPublished,
		},
		{
			"authorization_wrong_kind",
			1, f.authorization,
			func(r *receipt.Receipt) { r.Kind = receipt.ShutdownReady },
			(*Host).AuthorizationPublished,
		},
		{
			"readiness_wrong_run",
			2, f.ready,
			func(r *receipt.Receipt) { r.RunID = wrongRun },
			(*Host).AcceptGuestReady,
		},
		{
			"readiness_wrong_kind",
			2, f.ready,
			func(r *receipt.Receipt) { r.Kind = receipt.GuestAccepted },
			(*Host).AcceptGuestReady,
		},
		{
			"readiness_invalid_counters",
			2, f.ready,
			func(r *receipt.Receipt) {
				r.Counters.SentDatagrams = 2
				r.Counters.ReceivedDatagrams = 2
			},
			(*Host).AcceptGuestReady,
		},
		{
			"host_completion_wrong_run",
			8, f.stopped,
			func(r *receipt.Receipt) { r.RunID = wrongRun },
			(*Host).CompletionPublished,
		},
		{
			"host_completion_wrong_digest",
			8, f.stopped,
			func(r *receipt.Receipt) { r.ConsoleSHA256 = wrongDigest },
			(*Host).CompletionPublished,
		},
		{
			"host_completion_wrong_kind",
			8, f.stopped,
			func(r *receipt.Receipt) { r.Kind = receipt.GuestAccepted },
			(*Host).CompletionPublished,
		},
		{
			"guest_completion_wrong_run",
			9, f.accepted,
			func(r *receipt.Receipt) { r.RunID = wrongRun },
			(*Host).AcceptGuestCompletion,
		},
		{
			"guest_completion_wrong_digest",
			9, f.accepted,
			func(r *receipt.Receipt) { r.ConsoleSHA256 = wrongDigest },
			(*Host).AcceptGuestCompletion,
		},
		{
			"guest_completion_wrong_kind",
			9, f.accepted,
			func(r *receipt.Receipt) { r.Kind = receipt.HostStopped },
			(*Host).AcceptGuestCompletion,
		},
		{
			"guest_completion_decreasing_counters",
			9, f.accepted,
			func(r *receipt.Receipt) {
				r.Counters.SentBytes = 64
				r.Counters.ReceivedBytes = 64
			},
			(*Host).AcceptGuestCompletion,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := hostAt(t, tc.before)
			value := tc.value
			tc.change(&value)

			if err := tc.accept(h, value); !errors.Is(err, ErrInvalidReceipt) {
				t.Fatalf("receipt error = %v, want invalid receipt", err)
			}

			if h.State() != HostFailed {
				t.Fatalf("invalid receipt left state = %v", h.State())
			}

			if err := h.Complete(); !errors.Is(err, ErrInvalidTransition) {
				t.Fatalf("invalid receipt permitted completion: %v", err)
			}
		})
	}
}

func TestHostShutdownIndependentRuns(t *testing.T) {
	first := hostAt(t, 0)
	second := hostAt(t, 0)

	if err := first.BaselineVerified(); err != nil {
		t.Fatalf("first baseline: %v", err)
	}

	if first.State() != HostAuthorizeGuest {
		t.Fatalf("first state = %v", first.State())
	}

	if second.State() != HostAwaitInactiveBaseline {
		t.Fatalf("independent state changed: %v", second.State())
	}
}

func TestHostShutdownZeroValue(t *testing.T) {
	var zero Host

	for _, h := range []*Host{nil, &zero} {
		if h.State() != HostInvalid {
			t.Fatalf("uninitialized state = %v", h.State())
		}

		for _, step := range hostSteps(newHostFixture()) {
			if err := step.run(h); !errors.Is(err, ErrInvalidTransition) {
				t.Fatalf("uninitialized %s error = %v", step.name, err)
			}
		}

		if err := h.Fail(); !errors.Is(err, ErrInvalidTransition) {
			t.Fatalf("uninitialized Fail() error = %v", err)
		}

		if h.State() != HostInvalid {
			t.Fatalf("uninitialized state changed: %v", h.State())
		}
	}
}
