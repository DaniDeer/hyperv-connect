package shutdown

import (
	"errors"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

type guestShutdownTestFixture struct {
	authorization receipt.Receipt
	ready         receipt.Receipt
	stopped       receipt.Receipt
	completion    receipt.Receipt
}

func newGuestShutdownTestFixture() guestShutdownTestFixture {
	runID := strings.Repeat("1", 32)
	digest := strings.Repeat("a", 64)

	return guestShutdownTestFixture{
		authorization: receipt.Receipt{
			Kind:  receipt.ShutdownAuthorized,
			RunID: runID,
		},
		ready: receipt.Receipt{
			Kind:  receipt.ShutdownReady,
			RunID: runID,
			Counters: receipt.Counters{
				SentDatagrams:     1,
				ReceivedDatagrams: 1,
				SentBytes:         33,
				ReceivedBytes:     41,
			},
		},
		stopped: receipt.Receipt{
			Kind:          receipt.HostStopped,
			RunID:         runID,
			ConsoleSHA256: digest,
		},
		completion: receipt.Receipt{
			Kind:          receipt.GuestAccepted,
			RunID:         runID,
			ConsoleSHA256: digest,
			Counters: receipt.Counters{
				SentDatagrams:     3,
				ReceivedDatagrams: 3,
				SentBytes:         99,
				ReceivedBytes:     123,
			},
		},
	}
}

type guestShutdownTestStep struct {
	name   string
	before GuestState
	after  GuestState
	run    func(*Guest) error
}

func (fixture guestShutdownTestFixture) steps() []guestShutdownTestStep {
	return []guestShutdownTestStep{
		{
			name:   "authorization",
			before: GuestAwaitAuthorization,
			after:  GuestAdmitFlows,
			run: func(g *Guest) error {
				return g.AcceptAuthorization(fixture.authorization)
			},
		},
		{
			name:   "flow admission",
			before: GuestAdmitFlows,
			after:  GuestPublishReady,
			run: func(g *Guest) error {
				value, err := g.FlowsAdmitted(fixture.ready.Counters)
				if err != nil {
					return err
				}

				if value != fixture.ready {
					return errors.New("unexpected readiness receipt")
				}

				return nil
			},
		},
		{
			name:   "readiness publication",
			before: GuestPublishReady,
			after:  GuestAwaitHostShutdown,
			run: func(g *Guest) error {
				return g.ReadyPublished(fixture.ready)
			},
		},
		{
			name:   "host completion",
			before: GuestAwaitHostShutdown,
			after:  GuestVerifyTransportLoss,
			run: func(g *Guest) error {
				return g.AcceptHostStopped(fixture.stopped)
			},
		},
		{
			name:   "transport loss",
			before: GuestVerifyTransportLoss,
			after:  GuestReleaseSockets,
			run: func(g *Guest) error {
				return g.TransportLossObserved(
					fixture.completion.Counters,
				)
			},
		},
		{
			name:   "socket release",
			before: GuestReleaseSockets,
			after:  GuestStopService,
			run:    (*Guest).SocketsReleased,
		},
		{
			name:   "service termination",
			before: GuestStopService,
			after:  GuestPublishCompletion,
			run: func(g *Guest) error {
				value, err := g.ServiceStopped()
				if err != nil {
					return err
				}

				if value != fixture.completion {
					return errors.New("unexpected guest completion receipt")
				}

				return nil
			},
		},
		{
			name:   "completion publication",
			before: GuestPublishCompletion,
			after:  GuestCompleted,
			run: func(g *Guest) error {
				return g.CompletionPublished(fixture.completion)
			},
		},
	}
}

func advanceGuestShutdownTestState(
	t *testing.T,
	fixture guestShutdownTestFixture,
	target GuestState,
) *Guest {
	t.Helper()

	machine := NewGuest()

	for _, step := range fixture.steps() {
		if machine.State() == target {
			return machine
		}

		if machine.State() != step.before {
			t.Fatalf(
				"before %s: state=%v want=%v",
				step.name,
				machine.State(),
				step.before,
			)
		}

		if err := step.run(machine); err != nil {
			t.Fatalf("guest shutdown %s: %v", step.name, err)
		}

		if machine.State() != step.after {
			t.Fatalf(
				"after %s: state=%v want=%v",
				step.name,
				machine.State(),
				step.after,
			)
		}
	}

	if machine.State() != target {
		t.Fatalf("unreachable guest state: %v", target)
	}

	return machine
}

func verifyGuestShutdownRejectedReceipt(
	t *testing.T,
	machine *Guest,
	err error,
) {
	t.Helper()

	if !errors.Is(err, ErrInvalidReceipt) ||
		machine.State() != GuestFailed {
		t.Fatalf(
			"invalid guest receipt: state=%v err=%v",
			machine.State(),
			err,
		)
	}
}

func TestGuestShutdownStateContract(t *testing.T) {
	var missing *Guest
	var zero Guest

	if missing.State() != GuestInvalid ||
		zero.State() != GuestInvalid ||
		NewGuest().State() != GuestAwaitAuthorization {
		t.Fatal("invalid guest shutdown initial state contract")
	}
}

func TestGuestShutdownValidSequence(t *testing.T) {
	fixture := newGuestShutdownTestFixture()

	machine := advanceGuestShutdownTestState(
		t,
		fixture,
		GuestCompleted,
	)

	if machine.State() != GuestCompleted {
		t.Fatal("guest shutdown did not complete")
	}
}

func TestGuestShutdownInvalidAuthorization(t *testing.T) {
	fixture := newGuestShutdownTestFixture()

	invalidRun := fixture.authorization
	invalidRun.RunID = strings.Repeat("0", 32)

	invalidCounters := fixture.authorization
	invalidCounters.Counters = fixture.ready.Counters

	invalidDigest := fixture.authorization
	invalidDigest.ConsoleSHA256 = fixture.stopped.ConsoleSHA256

	for _, value := range []receipt.Receipt{
		{},
		fixture.ready,
		fixture.stopped,
		invalidRun,
		invalidCounters,
		invalidDigest,
	} {
		machine := NewGuest()

		verifyGuestShutdownRejectedReceipt(
			t,
			machine,
			machine.AcceptAuthorization(value),
		)
	}
}

func TestGuestShutdownInvalidAdmissionCounters(t *testing.T) {
	fixture := newGuestShutdownTestFixture()

	multiple := fixture.ready.Counters
	multiple.SentDatagrams = 2
	multiple.ReceivedDatagrams = 2

	unbalanced := fixture.ready.Counters
	unbalanced.ReceivedDatagrams = 0

	missingBytes := fixture.ready.Counters
	missingBytes.SentBytes = 0

	for _, counters := range []receipt.Counters{
		{},
		multiple,
		unbalanced,
		missingBytes,
	} {
		machine := advanceGuestShutdownTestState(
			t,
			fixture,
			GuestAdmitFlows,
		)

		value, err := machine.FlowsAdmitted(counters)

		if value != (receipt.Receipt{}) {
			t.Fatal("invalid admission published readiness evidence")
		}

		verifyGuestShutdownRejectedReceipt(t, machine, err)
	}
}

func TestGuestShutdownInvalidReadyPublication(t *testing.T) {
	fixture := newGuestShutdownTestFixture()

	foreign := fixture.ready
	foreign.RunID = strings.Repeat("2", 32)

	changed := fixture.ready
	changed.Counters.SentBytes++

	for _, value := range []receipt.Receipt{
		{},
		fixture.authorization,
		foreign,
		changed,
	} {
		machine := advanceGuestShutdownTestState(
			t,
			fixture,
			GuestPublishReady,
		)

		verifyGuestShutdownRejectedReceipt(
			t,
			machine,
			machine.ReadyPublished(value),
		)
	}
}

func TestGuestShutdownInvalidHostStopped(t *testing.T) {
	fixture := newGuestShutdownTestFixture()

	foreign := fixture.stopped
	foreign.RunID = strings.Repeat("2", 32)

	invalidDigest := fixture.stopped
	invalidDigest.ConsoleSHA256 = strings.Repeat("G", 64)

	invalidCounters := fixture.stopped
	invalidCounters.Counters = fixture.ready.Counters

	for _, value := range []receipt.Receipt{
		{},
		fixture.ready,
		foreign,
		invalidDigest,
		invalidCounters,
	} {
		machine := advanceGuestShutdownTestState(
			t,
			fixture,
			GuestAwaitHostShutdown,
		)

		verifyGuestShutdownRejectedReceipt(
			t,
			machine,
			machine.AcceptHostStopped(value),
		)
	}
}

func TestGuestShutdownInvalidTransportCounters(t *testing.T) {
	fixture := newGuestShutdownTestFixture()

	decreasedSent := fixture.ready.Counters
	decreasedSent.SentBytes--

	decreasedReceived := fixture.ready.Counters
	decreasedReceived.ReceivedBytes--

	unbalanced := fixture.completion.Counters
	unbalanced.ReceivedDatagrams--

	negative := fixture.completion.Counters
	negative.ReceivedBytes = -1

	for _, counters := range []receipt.Counters{
		{},
		decreasedSent,
		decreasedReceived,
		unbalanced,
		negative,
	} {
		machine := advanceGuestShutdownTestState(
			t,
			fixture,
			GuestVerifyTransportLoss,
		)

		verifyGuestShutdownRejectedReceipt(
			t,
			machine,
			machine.TransportLossObserved(counters),
		)
	}
}

func TestGuestShutdownInvalidCompletionPublication(t *testing.T) {
	fixture := newGuestShutdownTestFixture()

	foreign := fixture.completion
	foreign.RunID = strings.Repeat("2", 32)

	changedDigest := fixture.completion
	changedDigest.ConsoleSHA256 = strings.Repeat("b", 64)

	changedCounters := fixture.completion
	changedCounters.Counters.ReceivedBytes++

	for _, value := range []receipt.Receipt{
		{},
		fixture.ready,
		fixture.stopped,
		foreign,
		changedDigest,
		changedCounters,
	} {
		machine := advanceGuestShutdownTestState(
			t,
			fixture,
			GuestPublishCompletion,
		)

		verifyGuestShutdownRejectedReceipt(
			t,
			machine,
			machine.CompletionPublished(value),
		)
	}
}

func TestGuestShutdownInvalidTransitions(t *testing.T) {
	fixture := newGuestShutdownTestFixture()

	steps := fixture.steps()

	for _, expected := range steps {
		for _, unexpected := range steps {
			if expected.before == unexpected.before {
				continue
			}

			t.Run(expected.name+"/"+unexpected.name, func(t *testing.T) {
				machine := advanceGuestShutdownTestState(
					t,
					fixture,
					expected.before,
				)

				if err := unexpected.run(machine); !errors.Is(
					err,
					ErrInvalidTransition,
				) || machine.State() != GuestFailed {
					t.Fatalf(
						"unexpected transition: state=%v err=%v",
						machine.State(),
						err,
					)
				}
			})
		}
	}
}

func TestGuestShutdownRepeatedReceipts(t *testing.T) {
	fixture := newGuestShutdownTestFixture()

	for _, index := range []int{0, 2, 3} {
		step := fixture.steps()[index]

		t.Run(step.name, func(t *testing.T) {
			machine := advanceGuestShutdownTestState(
				t,
				fixture,
				step.after,
			)

			if err := step.run(machine); !errors.Is(
				err,
				ErrInvalidTransition,
			) || machine.State() != GuestFailed {
				t.Fatalf(
					"repeated receipt: state=%v err=%v",
					machine.State(),
					err,
				)
			}
		})
	}
}

func verifyGuestShutdownTerminalState(
	t *testing.T,
	machine *Guest,
	fixture guestShutdownTestFixture,
	expected GuestState,
) {
	t.Helper()

	for _, step := range fixture.steps() {
		if err := step.run(machine); !errors.Is(
			err,
			ErrInvalidTransition,
		) || machine.State() != expected {
			t.Fatalf(
				"terminal guest transition: operation=%s state=%v err=%v",
				step.name,
				machine.State(),
				err,
			)
		}
	}

	if err := machine.Fail(); !errors.Is(
		err,
		ErrInvalidTransition,
	) || machine.State() != expected {
		t.Fatalf("terminal guest failure transition: %v", err)
	}
}

func TestGuestShutdownFailedTerminal(t *testing.T) {
	fixture := newGuestShutdownTestFixture()

	for _, step := range fixture.steps() {
		t.Run(step.name, func(t *testing.T) {
			machine := advanceGuestShutdownTestState(
				t,
				fixture,
				step.before,
			)

			if err := machine.Fail(); err != nil ||
				machine.State() != GuestFailed {
				t.Fatalf("guest failure transition: %v", err)
			}

			verifyGuestShutdownTerminalState(
				t,
				machine,
				fixture,
				GuestFailed,
			)
		})
	}
}

func TestGuestShutdownCompletedTerminal(t *testing.T) {
	fixture := newGuestShutdownTestFixture()

	machine := advanceGuestShutdownTestState(
		t,
		fixture,
		GuestCompleted,
	)

	verifyGuestShutdownTerminalState(
		t,
		machine,
		fixture,
		GuestCompleted,
	)
}

func TestGuestShutdownInvalidHandles(t *testing.T) {
	fixture := newGuestShutdownTestFixture()

	var missing *Guest
	var zero Guest

	for _, machine := range []*Guest{missing, &zero} {
		verifyGuestShutdownTerminalState(
			t,
			machine,
			fixture,
			GuestInvalid,
		)
	}
}

func requireGuestShutdownTestSuccess(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

func TestGuestShutdownHostGuestCorrelation(t *testing.T) {
	fixture := newGuestShutdownTestFixture()

	host, err := NewHost(fixture.authorization.RunID)

	requireGuestShutdownTestSuccess(t, err)

	guest := NewGuest()

	requireGuestShutdownTestSuccess(t, host.BaselineVerified())

	requireGuestShutdownTestSuccess(
		t,
		host.AuthorizationPublished(fixture.authorization),
	)

	requireGuestShutdownTestSuccess(
		t,
		guest.AcceptAuthorization(fixture.authorization),
	)

	ready, err := guest.FlowsAdmitted(fixture.ready.Counters)

	requireGuestShutdownTestSuccess(t, err)

	requireGuestShutdownTestSuccess(t, guest.ReadyPublished(ready))
	requireGuestShutdownTestSuccess(t, host.AcceptGuestReady(ready))
	requireGuestShutdownTestSuccess(t, host.ActiveEvidenceVerified())
	requireGuestShutdownTestSuccess(t, host.ShutdownRequested())
	requireGuestShutdownTestSuccess(t, host.ExitObserved())

	var digest [32]byte

	for index := range digest {
		digest[index] = 0xaa
	}

	requireGuestShutdownTestSuccess(t, host.FinalEvidenceVerified(digest))
	requireGuestShutdownTestSuccess(t, host.ExitEvidencePublished())

	requireGuestShutdownTestSuccess(
		t,
		host.CompletionPublished(fixture.stopped),
	)

	requireGuestShutdownTestSuccess(
		t,
		guest.AcceptHostStopped(fixture.stopped),
	)

	requireGuestShutdownTestSuccess(
		t,
		guest.TransportLossObserved(fixture.completion.Counters),
	)

	requireGuestShutdownTestSuccess(t, guest.SocketsReleased())

	completion, err := guest.ServiceStopped()

	requireGuestShutdownTestSuccess(t, err)

	if guest.State() == GuestCompleted {
		t.Fatal("guest completed before receipt publication")
	}

	requireGuestShutdownTestSuccess(
		t,
		guest.CompletionPublished(completion),
	)

	requireGuestShutdownTestSuccess(
		t,
		host.AcceptGuestCompletion(completion),
	)

	requireGuestShutdownTestSuccess(t, host.Complete())

	if host.State() != HostCompleted ||
		guest.State() != GuestCompleted ||
		ready != fixture.ready ||
		completion != fixture.completion {
		t.Fatalf(
			"uncorrelated shutdown: host=%v guest=%v",
			host.State(),
			guest.State(),
		)
	}
}
