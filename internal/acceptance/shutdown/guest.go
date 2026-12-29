package shutdown

import "github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"

// GuestState identifies the current guest shutdown coordination phase.
type GuestState uint8

const (
	GuestInvalid GuestState = iota
	GuestAwaitAuthorization
	GuestAdmitFlows
	GuestPublishReady
	GuestAwaitHostShutdown
	GuestVerifyTransportLoss
	GuestReleaseSockets
	GuestStopService
	GuestPublishCompletion
	GuestCompleted
	GuestFailed
)

// Guest owns the state and receipt identities of one guest shutdown run.
//
// External operations must be qualified by the owning coordinator
// before their corresponding state transitions are recorded.
// The owning coordinator must serialize state machine operations.
type Guest struct {
	state      GuestState
	runID      string
	ready      receipt.Receipt
	stopped    receipt.Receipt
	completion receipt.Receipt
}

// NewGuest creates a guest shutdown state machine awaiting authorization.
func NewGuest() *Guest {
	return &Guest{
		state: GuestAwaitAuthorization,
	}
}

// State returns the current shutdown state.
func (g *Guest) State() GuestState {
	if g == nil {
		return GuestInvalid
	}

	return g.state
}

// AcceptAuthorization records a valid host shutdown authorization.
func (g *Guest) AcceptAuthorization(value receipt.Receipt) error {
	if err := g.expect(GuestAwaitAuthorization); err != nil {
		return err
	}

	if err := receipt.ValidateRun(
		value,
		receipt.ShutdownAuthorized,
		value.RunID,
	); err != nil {
		return g.rejectReceipt()
	}

	g.runID = value.RunID
	g.state = GuestAdmitFlows

	return nil
}

// FlowsAdmitted records qualified flow admission and constructs
// the readiness receipt for subsequent publication.
func (g *Guest) FlowsAdmitted(
	counters receipt.Counters,
) (receipt.Receipt, error) {
	if err := g.expect(GuestAdmitFlows); err != nil {
		return receipt.Receipt{}, err
	}

	value := receipt.Receipt{
		Kind:     receipt.ShutdownReady,
		RunID:    g.runID,
		Counters: counters,
	}

	if err := receipt.ValidateRun(
		value,
		receipt.ShutdownReady,
		g.runID,
	); err != nil {
		return receipt.Receipt{}, g.rejectReceipt()
	}

	g.ready = value
	g.state = GuestPublishReady

	return value, nil
}

// ReadyPublished records successful publication of the exact
// readiness receipt constructed during flow admission.
func (g *Guest) ReadyPublished(value receipt.Receipt) error {
	if err := g.expect(GuestPublishReady); err != nil {
		return err
	}

	if value != g.ready {
		return g.rejectReceipt()
	}

	g.state = GuestAwaitHostShutdown

	return nil
}

// AcceptHostStopped records the correlated host completion receipt.
func (g *Guest) AcceptHostStopped(value receipt.Receipt) error {
	if err := g.expect(GuestAwaitHostShutdown); err != nil {
		return err
	}

	if err := receipt.ValidateRun(
		value,
		receipt.HostStopped,
		g.runID,
	); err != nil {
		return g.rejectReceipt()
	}

	g.stopped = value
	g.state = GuestVerifyTransportLoss

	return nil
}

// TransportLossObserved records independently qualified transport loss
// and validates the final exchange counters against readiness evidence.
//
// Completion evidence is retained internally until socket release
// and managed service shutdown have both been recorded.
func (g *Guest) TransportLossObserved(counters receipt.Counters) error {
	if err := g.expect(GuestVerifyTransportLoss); err != nil {
		return err
	}

	value := receipt.Receipt{
		Kind:          receipt.GuestAccepted,
		RunID:         g.runID,
		ConsoleSHA256: g.stopped.ConsoleSHA256,
		Counters:      counters,
	}

	if err := receipt.ValidateCompletion(
		g.ready,
		g.stopped,
		value,
	); err != nil {
		return g.rejectReceipt()
	}

	g.completion = value
	g.state = GuestReleaseSockets

	return nil
}

// SocketsReleased records successful release of the owned flow resources.
func (g *Guest) SocketsReleased() error {
	return g.advance(
		GuestReleaseSockets,
		GuestStopService,
	)
}

// ServiceStopped records qualified managed service shutdown and returns
// the correlated completion receipt for subsequent publication.
func (g *Guest) ServiceStopped() (receipt.Receipt, error) {
	if err := g.advance(
		GuestStopService,
		GuestPublishCompletion,
	); err != nil {
		return receipt.Receipt{}, err
	}

	return g.completion, nil
}

// CompletionPublished records publication of the exact completion
// receipt and permanently completes the guest shutdown run.
func (g *Guest) CompletionPublished(value receipt.Receipt) error {
	if err := g.expect(GuestPublishCompletion); err != nil {
		return err
	}

	if value != g.completion {
		return g.rejectReceipt()
	}

	g.state = GuestCompleted

	return nil
}

// Fail permanently invalidates an incomplete guest shutdown run.
func (g *Guest) Fail() error {
	if !g.active() {
		return ErrInvalidTransition
	}

	g.state = GuestFailed

	return nil
}

func (g *Guest) active() bool {
	return g != nil &&
		g.state >= GuestAwaitAuthorization &&
		g.state <= GuestPublishCompletion
}

func (g *Guest) expect(expected GuestState) error {
	if !g.active() {
		return ErrInvalidTransition
	}

	if g.state != expected {
		g.state = GuestFailed

		return ErrInvalidTransition
	}

	return nil
}

func (g *Guest) advance(expected, next GuestState) error {
	if err := g.expect(expected); err != nil {
		return err
	}

	g.state = next

	return nil
}

func (g *Guest) rejectReceipt() error {
	g.state = GuestFailed

	return ErrInvalidReceipt
}
