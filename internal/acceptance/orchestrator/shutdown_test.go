package orchestrator

import (
	"errors"
	"testing"
)

type shutdownStep struct {
	event ShutdownEvent
	state ShutdownState
}

type shutdownScenario struct {
	name    string
	new     func() *ShutdownMachine
	initial ShutdownState
	steps   []shutdownStep
}

func shutdownScenarios() []shutdownScenario {
	return []shutdownScenario{
		{
			name:    "host",
			new:     NewHostShutdown,
			initial: HostAwaitInactiveBaseline,
			steps: []shutdownStep{
				{EventInactiveBaselineVerified, HostAwaitGuestReady},
				{EventGuestReadyAccepted, HostAwaitActiveEvidence},
				{EventActiveFlowsVerified, HostAwaitShutdownRequest},
				{EventShutdownRequested, HostAwaitExit},
				{EventHostExitVerified, HostAwaitGuestCompletion},
				{EventGuestCompletionAccepted, HostFinalVerification},
				{EventFinalEvidenceVerified, ShutdownCompleted},
			},
		},
		{
			name:    "guest",
			new:     NewGuestShutdown,
			initial: GuestAwaitAuthorization,
			steps: []shutdownStep{
				{EventAuthorizationAccepted, GuestAdmitFlows},
				{EventFlowsAdmitted, GuestAwaitHostShutdown},
				{EventHostStoppedAccepted, GuestVerifyTransportLoss},
				{EventTransportLossVerified, GuestReleaseSockets},
				{EventSocketsReleased, GuestStopService},
				{EventGuestServiceStopped, ShutdownCompleted},
			},
		},
	}
}

func successEvents() []ShutdownEvent {
	var events []ShutdownEvent

	for _, scenario := range shutdownScenarios() {
		for _, step := range scenario.steps {
			events = append(events, step.event)
		}
	}

	return events
}

func advanceToStep(
	t *testing.T,
	scenario shutdownScenario,
	index int,
) *ShutdownMachine {
	t.Helper()

	machine := scenario.new()

	if got := machine.State(); got != scenario.initial {
		t.Fatalf("initial state: got %q, want %q", got, scenario.initial)
	}

	for _, step := range scenario.steps[:index] {
		if err := machine.Advance(step.event); err != nil {
			t.Fatalf("advance %q: %v", step.event, err)
		}

		if got := machine.State(); got != step.state {
			t.Fatalf("state: got %q, want %q", got, step.state)
		}
	}

	return machine
}

func TestShutdownSuccessfulTransitions(t *testing.T) {
	for _, scenario := range shutdownScenarios() {
		t.Run(scenario.name, func(t *testing.T) {
			machine := advanceToStep(t, scenario, len(scenario.steps))

			if machine.State() != ShutdownCompleted {
				t.Fatal("shutdown did not complete")
			}
		})
	}
}

func TestShutdownRejectsInvalidTransitions(t *testing.T) {
	events := append(
		successEvents(),
		ShutdownEvent(""),
		ShutdownEvent("unknown_event"),
	)

	for _, scenario := range shutdownScenarios() {
		for index, expected := range scenario.steps {
			for _, event := range events {
				if event == expected.event {
					continue
				}

				name := scenario.name + "/" +
					string(expected.event) + "/" +
					string(event)

				t.Run(name, func(t *testing.T) {
					machine := advanceToStep(t, scenario, index)

					err := machine.Advance(event)
					if !errors.Is(err, ErrInvalidShutdownTransition) {
						t.Fatalf("unexpected error: %v", err)
					}

					if machine.State() != ShutdownFailed {
						t.Fatal("invalid transition did not fail closed")
					}
				})
			}
		}
	}
}

func TestShutdownFailureEvents(t *testing.T) {
	failures := []struct {
		event ShutdownEvent
		err   error
	}{
		{EventTimeout, ErrShutdownTimeout},
		{EventCanceled, ErrShutdownCanceled},
		{EventFailure, ErrShutdownOperationFailed},
	}

	for _, scenario := range shutdownScenarios() {
		for index, step := range scenario.steps {
			for _, failure := range failures {
				name := scenario.name + "/" +
					string(step.event) + "/" +
					string(failure.event)

				t.Run(name, func(t *testing.T) {
					machine := advanceToStep(t, scenario, index)

					err := machine.Advance(failure.event)
					if !errors.Is(err, failure.err) {
						t.Fatalf(
							"got error %v, want %v",
							err, failure.err,
						)
					}

					if machine.State() != ShutdownFailed {
						t.Fatal("failure event did not terminate shutdown")
					}
				})
			}
		}
	}
}

func TestShutdownTerminalStatesAreImmutable(t *testing.T) {
	events := append(
		successEvents(),
		EventTimeout,
		EventCanceled,
		EventFailure,
		ShutdownEvent("unknown_event"),
		ShutdownEvent(""),
	)

	for _, scenario := range shutdownScenarios() {
		for _, terminal := range []ShutdownState{
			ShutdownCompleted,
			ShutdownFailed,
		} {
			for _, event := range events {
				name := scenario.name + "/" +
					string(terminal) + "/" +
					string(event)

				t.Run(name, func(t *testing.T) {
					var machine *ShutdownMachine

					switch terminal {
					case ShutdownCompleted:
						machine = advanceToStep(
							t, scenario, len(scenario.steps),
						)
					case ShutdownFailed:
						machine = scenario.new()

						if err := machine.Advance(EventFailure); !errors.Is(
							err, ErrShutdownOperationFailed,
						) {
							t.Fatalf("unexpected failure error: %v", err)
						}
					default:
						t.Fatal("unsupported test terminal state")
					}

					err := machine.Advance(event)

					if !errors.Is(err, ErrShutdownTerminal) {
						t.Fatalf("unexpected terminal error: %v", err)
					}

					if machine.State() != terminal {
						t.Fatal("terminal state was modified")
					}
				})
			}
		}
	}
}

func TestShutdownUninitializedMachineFailsClosed(t *testing.T) {
	var machine ShutdownMachine

	if machine.State() != ShutdownUninitialized {
		t.Fatal("unexpected zero-value state")
	}

	err := machine.Advance(EventInactiveBaselineVerified)

	if !errors.Is(err, ErrInvalidShutdownTransition) {
		t.Fatalf("unexpected error: %v", err)
	}

	if machine.State() != ShutdownFailed {
		t.Fatal("uninitialized machine did not fail closed")
	}
}
