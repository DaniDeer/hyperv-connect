package externalrelay

import (
	"context"
	"errors"

	"github.com/DaniDeer/hyperv-connect/internal/observability"
	"github.com/DaniDeer/hyperv-connect/internal/relay"
)

// ClassifyOutcome maps relay errors to bounded observability
// outcomes. Cancellation is attributed to the flow only when
// its owning context has actually been cancelled or expired.
func ClassifyOutcome(
	ctx context.Context,
	err error,
) observability.Outcome {
	switch {
	case err == nil:
		return observability.OutcomeSuccess

	case errors.Is(err, relay.ErrIdleTimeout):
		return observability.OutcomeIdleTimeout

	case ctx.Err() != nil &&
		(errors.Is(err, context.Canceled) ||
			errors.Is(err, context.DeadlineExceeded) ||
			errors.Is(err, ctx.Err())):
		return observability.OutcomeCancelled

	case errors.Is(err, ErrDatagramConnect),
		errors.Is(err, ErrStreamConnect):
		return observability.OutcomeConnectError

	default:
		return observability.OutcomeRelayError
	}
}
