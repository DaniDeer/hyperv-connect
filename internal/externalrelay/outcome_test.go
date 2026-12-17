package externalrelay

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/observability"
	"github.com/DaniDeer/hyperv-connect/internal/relay"
)

func TestClassifyOutcome(t *testing.T) {
	tests := []struct {
		name      string
		err       error
		cancelled bool
		expired   bool
		want      observability.Outcome
	}{
		{
			name: "success",
			want: observability.OutcomeSuccess,
		},
		{
			name:      "runtime cancellation",
			err:       context.Canceled,
			cancelled: true,
			want:      observability.OutcomeCancelled,
		},
		{
			name:    "session deadline exceeded",
			err:     context.DeadlineExceeded,
			expired: true,
			want:    observability.OutcomeCancelled,
		},
		{
			name: "idle expiration",
			err:  relay.ErrIdleTimeout,
			want: observability.OutcomeIdleTimeout,
		},
		{
			name: "datagram connection failure",
			err:  ErrDatagramConnect,
			want: observability.OutcomeConnectError,
		},
		{
			name: "stream connection failure",
			err:  ErrStreamConnect,
			want: observability.OutcomeConnectError,
		},
		{
			name: "wrapped connection failure",
			err: fmt.Errorf(
				"transport: %w",
				ErrStreamConnect,
			),
			want: observability.OutcomeConnectError,
		},
		{
			name: "native TCP connection timeout",
			err: errors.Join(
				ErrStreamConnect,
				context.DeadlineExceeded,
			),
			want: observability.OutcomeConnectError,
		},
		{
			name: "native UDP connection timeout",
			err: errors.Join(
				ErrDatagramConnect,
				context.DeadlineExceeded,
			),
			want: observability.OutcomeConnectError,
		},
		{
			name: "transport internal cancellation",
			err: errors.Join(
				ErrStreamConnect,
				context.Canceled,
			),
			want: observability.OutcomeConnectError,
		},
		{
			name: "TCP connection cancelled by runtime",
			err: errors.Join(
				ErrStreamConnect,
				context.Canceled,
			),
			cancelled: true,
			want:      observability.OutcomeCancelled,
		},
		{
			name: "UDP connection cancelled by runtime",
			err: errors.Join(
				ErrDatagramConnect,
				context.Canceled,
			),
			cancelled: true,
			want:      observability.OutcomeCancelled,
		},
		{
			name: "idle expiration with cleanup failure",
			err: errors.Join(
				relay.ErrIdleTimeout,
				errors.New("cleanup failure"),
			),
			want: observability.OutcomeIdleTimeout,
		},
		{
			name: "idle expiration followed by cancellation",
			err: errors.Join(
				relay.ErrIdleTimeout,
				context.Canceled,
			),
			cancelled: true,
			want:      observability.OutcomeIdleTimeout,
		},
		{
			name: "relay internal timeout",
			err:  context.DeadlineExceeded,
			want: observability.OutcomeRelayError,
		},
		{
			name: "relay failure",
			err:  errors.New("relay failure"),
			want: observability.OutcomeRelayError,
		},
		{
			name:      "unrelated relay failure during shutdown",
			err:       errors.New("relay failure"),
			cancelled: true,
			want:      observability.OutcomeRelayError,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var ctx context.Context
			var cancel context.CancelFunc

			if tc.expired {
				ctx, cancel = context.WithDeadline(
					context.Background(),
					time.Now().Add(-time.Second),
				)
			} else {
				ctx, cancel = context.WithCancel(
					context.Background(),
				)
			}

			defer cancel()

			if tc.cancelled {
				cancel()
			}

			got := ClassifyOutcome(ctx, tc.err)

			if got != tc.want {
				t.Fatalf(
					"expected %s, got %s",
					tc.want.String(),
					got.String(),
				)
			}
		})
	}
}
