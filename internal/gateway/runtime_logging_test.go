package gateway

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestShutdownFailureReason(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "deadline",
			err:  context.DeadlineExceeded,
			want: "deadline_exceeded",
		},
		{
			name: "wrapped deadline",
			err: fmt.Errorf(
				"sensitive detail: %w",
				context.DeadlineExceeded,
			),
			want: "deadline_exceeded",
		},
		{
			name: "cancelled",
			err:  context.Canceled,
			want: "cancelled",
		},
		{
			name: "arbitrary error",
			err:  errors.New("sensitive diagnostic detail"),
			want: "shutdown_failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := shutdownFailureReason(tt.err); got != tt.want {
				t.Errorf(
					"failure reason = %q, want %q",
					got,
					tt.want,
				)
			}
		})
	}
}
