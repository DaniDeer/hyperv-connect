// Package shutdown defines acceptance shutdown state transitions.
package shutdown

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

var (
	// ErrInvalidRunIdentity identifies an invalid shutdown run identity.
	ErrInvalidRunIdentity = errors.New("shutdown: invalid run identity")

	// ErrInvalidTransition identifies an unexpected shutdown transition.
	ErrInvalidTransition = errors.New("shutdown: invalid state transition")

	// ErrInvalidReceipt identifies an invalid correlated shutdown receipt.
	ErrInvalidReceipt = errors.New("shutdown: invalid receipt")
)

// HostState identifies the current host shutdown coordination phase.
type HostState uint8

const (
	HostInvalid HostState = iota
	HostAwaitInactiveBaseline
	HostAuthorizeGuest
	HostAwaitGuestReady
	HostAwaitActiveEvidence
	HostRequestShutdown
	HostAwaitExit
	HostVerifyFinalEvidence
	HostPublishExitEvidence
	HostPublishCompletion
	HostAwaitGuestCompletion
	HostFinalVerification
	HostCompleted
	HostFailed
)

// Host owns the state and receipt identities of one host shutdown run.
//
// External operations must be qualified by the owning coordinator
// before their corresponding state transitions are recorded.
//
// The owning coordinator must serialize state machine operations.
type Host struct {
	state         HostState
	runID         string
	ready         receipt.Receipt
	stopped       receipt.Receipt
	consoleDigest [sha256.Size]byte
}

// NewHost creates a host shutdown state machine for the given run.
func NewHost(runID string) (*Host, error) {
	authorization := receipt.Receipt{
		Kind:  receipt.ShutdownAuthorized,
		RunID: runID,
	}

	if _, err := receipt.Encode(authorization); err != nil {
		return nil, ErrInvalidRunIdentity
	}

	return &Host{
		state: HostAwaitInactiveBaseline,
		runID: runID,
	}, nil
}

// State returns the current shutdown state.
func (h *Host) State() HostState {
	if h == nil {
		return HostInvalid
	}

	return h.state
}

// BaselineVerified records qualified inactive runtime evidence.
func (h *Host) BaselineVerified() error {
	return h.advance(
		HostAwaitInactiveBaseline,
		HostAuthorizeGuest,
	)
}

// AuthorizationPublished records successful authorization publication.
func (h *Host) AuthorizationPublished(value receipt.Receipt) error {
	if err := h.validateReceipt(
		HostAuthorizeGuest,
		receipt.ShutdownAuthorized,
		value,
	); err != nil {
		return err
	}

	h.state = HostAwaitGuestReady

	return nil
}

// AcceptGuestReady records the correlated guest readiness receipt.
func (h *Host) AcceptGuestReady(value receipt.Receipt) error {
	if err := h.validateReceipt(
		HostAwaitGuestReady,
		receipt.ShutdownReady,
		value,
	); err != nil {
		return err
	}

	h.ready = value
	h.state = HostAwaitActiveEvidence

	return nil
}

// ActiveEvidenceVerified records qualified active shutdown evidence.
func (h *Host) ActiveEvidenceVerified() error {
	return h.advance(
		HostAwaitActiveEvidence,
		HostRequestShutdown,
	)
}

// ShutdownRequested records successful cooperative interruption.
func (h *Host) ShutdownRequested() error {
	return h.advance(
		HostRequestShutdown,
		HostAwaitExit,
	)
}

// ExitObserved records successful owned process termination.
func (h *Host) ExitObserved() error {
	return h.advance(
		HostAwaitExit,
		HostVerifyFinalEvidence,
	)
}

// FinalEvidenceVerified records the qualified final console digest.
func (h *Host) FinalEvidenceVerified(digest [sha256.Size]byte) error {
	if err := h.expect(HostVerifyFinalEvidence); err != nil {
		return err
	}

	h.consoleDigest = digest
	h.state = HostPublishExitEvidence

	return nil
}

// ExitEvidencePublished records successful exit report publication.
func (h *Host) ExitEvidencePublished() error {
	return h.advance(
		HostPublishExitEvidence,
		HostPublishCompletion,
	)
}

// CompletionPublished records successful host completion publication.
func (h *Host) CompletionPublished(value receipt.Receipt) error {
	if err := h.validateReceipt(
		HostPublishCompletion,
		receipt.HostStopped,
		value,
	); err != nil {
		return err
	}

	if value.ConsoleSHA256 != hex.EncodeToString(h.consoleDigest[:]) {
		return h.rejectReceipt()
	}

	h.stopped = value
	h.state = HostAwaitGuestCompletion

	return nil
}

// AcceptGuestCompletion records the correlated guest completion.
func (h *Host) AcceptGuestCompletion(value receipt.Receipt) error {
	if err := h.expect(HostAwaitGuestCompletion); err != nil {
		return err
	}

	if err := receipt.ValidateCompletion(
		h.ready,
		h.stopped,
		value,
	); err != nil {
		return h.rejectReceipt()
	}

	h.state = HostFinalVerification

	return nil
}

// Complete records successful final shutdown acceptance.
func (h *Host) Complete() error {
	return h.advance(
		HostFinalVerification,
		HostCompleted,
	)
}

// Fail permanently invalidates an incomplete shutdown run.
func (h *Host) Fail() error {
	if !h.active() {
		return ErrInvalidTransition
	}

	h.state = HostFailed

	return nil
}

func (h *Host) active() bool {
	return h != nil &&
		h.state >= HostAwaitInactiveBaseline &&
		h.state <= HostFinalVerification
}

func (h *Host) expect(expected HostState) error {
	if !h.active() {
		return ErrInvalidTransition
	}

	if h.state != expected {
		h.state = HostFailed

		return ErrInvalidTransition
	}

	return nil
}

func (h *Host) advance(expected, next HostState) error {
	if err := h.expect(expected); err != nil {
		return err
	}

	h.state = next

	return nil
}

func (h *Host) validateReceipt(
	expected HostState,
	kind receipt.Kind,
	value receipt.Receipt,
) error {
	if err := h.expect(expected); err != nil {
		return err
	}

	if err := receipt.ValidateRun(value, kind, h.runID); err != nil {
		return h.rejectReceipt()
	}

	return nil
}

func (h *Host) rejectReceipt() error {
	h.state = HostFailed

	return ErrInvalidReceipt
}
