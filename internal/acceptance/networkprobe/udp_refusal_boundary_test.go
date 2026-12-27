package networkprobe

import (
	"errors"
	"fmt"
	"syscall"
	"testing"
)

func TestUDPDeniedProbeWrappedAggregateRefusal(t *testing.T) {
	for _, err := range []error{
		errors.Join(syscall.ECONNREFUSED),
		fmt.Errorf("wrapped: %w", errors.Join(syscall.ECONNREFUSED)),
		errors.Join(
			fmt.Errorf("wrapped: %w", syscall.ECONNREFUSED),
			fmt.Errorf("wrapped: %w", syscall.ECONNREFUSED),
		),
		fmt.Errorf("wrapped: %w",
			errors.Join(syscall.ECONNREFUSED, syscall.ECONNRESET)),
	} {
		if explicitUDPRefusal(err) {
			t.Errorf("aggregate refusal accepted: %v", err)
		}
	}
}
