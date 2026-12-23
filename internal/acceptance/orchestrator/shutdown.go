package orchestrator

import "errors"

// ShutdownState represents a local shutdown protocol state.
type ShutdownState string

const (
	ShutdownUninitialized ShutdownState = ""

	HostAwaitInactiveBaseline ShutdownState = "host.await_inactive_baseline"
	HostAwaitGuestReady       ShutdownState = "host.await_guest_ready"
	HostAwaitActiveEvidence   ShutdownState = "host.await_active_evidence"
	HostAwaitShutdownRequest  ShutdownState = "host.await_shutdown_request"
	HostAwaitExit             ShutdownState = "host.await_exit"
	HostAwaitGuestCompletion  ShutdownState = "host.await_guest_completion"
	HostFinalVerification     ShutdownState = "host.final_verification"

	GuestAwaitAuthorization  ShutdownState = "guest.await_authorization"
	GuestAdmitFlows          ShutdownState = "guest.admit_flows"
	GuestAwaitHostShutdown   ShutdownState = "guest.await_host_shutdown"
	GuestVerifyTransportLoss ShutdownState = "guest.verify_transport_loss"
	GuestReleaseSockets      ShutdownState = "guest.release_sockets"
	GuestStopService         ShutdownState = "guest.stop_service"

	ShutdownCompleted ShutdownState = "completed"
	ShutdownFailed    ShutdownState = "failed"
)

// ShutdownEvent represents a validated local protocol event.
type ShutdownEvent string

const (
	EventInactiveBaselineVerified ShutdownEvent = "inactive_baseline_verified"
	EventGuestReadyAccepted       ShutdownEvent = "guest_ready_accepted"
	EventActiveFlowsVerified      ShutdownEvent = "active_flows_verified"
	EventShutdownRequested        ShutdownEvent = "shutdown_requested"
	EventHostExitVerified         ShutdownEvent = "host_exit_verified"
	EventGuestCompletionAccepted  ShutdownEvent = "guest_completion_accepted"
	EventFinalEvidenceVerified    ShutdownEvent = "final_evidence_verified"

	EventAuthorizationAccepted ShutdownEvent = "authorization_accepted"
	EventFlowsAdmitted         ShutdownEvent = "flows_admitted"
	EventHostStoppedAccepted   ShutdownEvent = "host_stopped_accepted"
	EventTransportLossVerified ShutdownEvent = "transport_loss_verified"
	EventSocketsReleased       ShutdownEvent = "sockets_released"
	EventGuestServiceStopped   ShutdownEvent = "guest_service_stopped"

	EventTimeout  ShutdownEvent = "timeout"
	EventCanceled ShutdownEvent = "canceled"
	EventFailure  ShutdownEvent = "failure"
)

var (
	ErrInvalidShutdownTransition = errors.New("invalid shutdown transition")
	ErrShutdownTerminal          = errors.New("shutdown state is terminal")
	ErrShutdownTimeout           = errors.New("shutdown timed out")
	ErrShutdownCanceled          = errors.New("shutdown canceled")
	ErrShutdownOperationFailed   = errors.New("shutdown operation failed")
)

// ShutdownMachine owns the local shutdown protocol state.
// It is intended for use by a single orchestrator.
type ShutdownMachine struct {
	state ShutdownState
}

// NewHostShutdown creates an initialized host shutdown machine.
func NewHostShutdown() *ShutdownMachine {
	return &ShutdownMachine{
		state: HostAwaitInactiveBaseline,
	}
}

// NewGuestShutdown creates an initialized guest shutdown machine.
func NewGuestShutdown() *ShutdownMachine {
	return &ShutdownMachine{
		state: GuestAwaitAuthorization,
	}
}

// State returns the current shutdown state.
func (m *ShutdownMachine) State() ShutdownState {
	return m.state
}

// Advance applies a validated shutdown protocol event.
// Invalid transitions fail closed; terminal states remain immutable.
func (m *ShutdownMachine) Advance(event ShutdownEvent) error {
	if m.state == ShutdownCompleted || m.state == ShutdownFailed {
		return ErrShutdownTerminal
	}

	expected, next := shutdownTransition(m.state)
	if next == ShutdownUninitialized {
		m.state = ShutdownFailed
		return ErrInvalidShutdownTransition
	}

	switch event {
	case EventTimeout:
		m.state = ShutdownFailed
		return ErrShutdownTimeout
	case EventCanceled:
		m.state = ShutdownFailed
		return ErrShutdownCanceled
	case EventFailure:
		m.state = ShutdownFailed
		return ErrShutdownOperationFailed
	}

	if event != expected {
		m.state = ShutdownFailed
		return ErrInvalidShutdownTransition
	}

	m.state = next

	return nil
}

// shutdownTransition defines the expected successful event and its
// successor for each active local shutdown state.
func shutdownTransition(state ShutdownState) (ShutdownEvent, ShutdownState) {
	switch state {
	case HostAwaitInactiveBaseline:
		return EventInactiveBaselineVerified, HostAwaitGuestReady
	case HostAwaitGuestReady:
		return EventGuestReadyAccepted, HostAwaitActiveEvidence
	case HostAwaitActiveEvidence:
		return EventActiveFlowsVerified, HostAwaitShutdownRequest
	case HostAwaitShutdownRequest:
		return EventShutdownRequested, HostAwaitExit
	case HostAwaitExit:
		return EventHostExitVerified, HostAwaitGuestCompletion
	case HostAwaitGuestCompletion:
		return EventGuestCompletionAccepted, HostFinalVerification
	case HostFinalVerification:
		return EventFinalEvidenceVerified, ShutdownCompleted

	case GuestAwaitAuthorization:
		return EventAuthorizationAccepted, GuestAdmitFlows
	case GuestAdmitFlows:
		return EventFlowsAdmitted, GuestAwaitHostShutdown
	case GuestAwaitHostShutdown:
		return EventHostStoppedAccepted, GuestVerifyTransportLoss
	case GuestVerifyTransportLoss:
		return EventTransportLossVerified, GuestReleaseSockets
	case GuestReleaseSockets:
		return EventSocketsReleased, GuestStopService
	case GuestStopService:
		return EventGuestServiceStopped, ShutdownCompleted

	default:
		return "", ShutdownUninitialized
	}
}
