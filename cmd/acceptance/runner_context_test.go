package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func TestRunCancellationDuringProfileLoad(t *testing.T) {
	tests := []struct {
		name      string
		loaderErr error
	}{
		{
			name: "successful profile load",
		},
		{
			name:      "invalid profile after cancellation",
			loaderErr: profile.ErrInvalidProfile,
		},
		{
			name: "unexpected failure after cancellation",
			loaderErr: errors.New(
				"sensitive loader failure",
			),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			var stdout bytes.Buffer
			var stderr bytes.Buffer

			loaded := loadDispatchProfile(
				t,
				profile.Role("verify"),
				profile.Mode("standard"),
			)

			loadCalls := 0

			deps := unexpectedExecutionDependencies(t)

			deps.loadProfile = func(
				_ string,
				_ profile.Role,
			) (profile.Profile, error) {
				loadCalls++

				cancel()

				if test.loaderErr != nil {
					return profile.Profile{}, test.loaderErr
				}

				return loaded, nil
			}

			got := run(
				ctx,
				[]string{"verify", "--profile", "private/verify.yaml"},
				&stdout,
				&stderr,
				deps,
			)

			if got != 1 {
				t.Errorf("run() exit code = %d, want 1", got)
			}

			if loadCalls != 1 {
				t.Errorf("profile loader calls = %d, want 1", loadCalls)
			}

			if stdout.Len() != 0 {
				t.Error("run() wrote unexpected standard output")
			}

			const want = "acceptance execution cancelled\n"

			if stderr.String() != want {
				t.Error("run() wrote noncanonical cancellation diagnostics")
			}
		})
	}
}

func TestRunCancellationDuringHandler(t *testing.T) {
	tests := []struct {
		name       string
		handlerErr error
	}{
		{
			name: "successful handler after cancellation",
		},
		{
			name: "failed handler after cancellation",
			handlerErr: errors.New(
				"sensitive handler failure",
			),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			var stdout bytes.Buffer
			var stderr bytes.Buffer

			loaded := loadDispatchProfile(
				t,
				profile.Role("verify"),
				profile.Mode("capacity"),
			)

			calls := 0

			deps := unexpectedExecutionDependencies(t)

			deps.loadProfile = func(
				_ string,
				_ profile.Role,
			) (profile.Profile, error) {
				return loaded, nil
			}

			deps.verify = func(
				handlerContext context.Context,
				_ profile.Mode,
				_ profile.VerifyProfile,
			) error {
				calls++

				cancel()

				if !errors.Is(handlerContext.Err(), context.Canceled) {
					t.Error("handler did not observe context cancellation")
				}

				return test.handlerErr
			}

			got := run(
				ctx,
				[]string{"verify", "--profile", "private/verify.yaml"},
				&stdout,
				&stderr,
				deps,
			)

			if got != 1 {
				t.Errorf("run() exit code = %d, want 1", got)
			}

			if calls != 1 {
				t.Errorf("execution handler calls = %d, want 1", calls)
			}

			if stdout.Len() != 0 {
				t.Error("run() wrote unexpected standard output")
			}

			const want = "acceptance execution cancelled\n"

			if stderr.String() != want {
				t.Error("run() wrote noncanonical cancellation diagnostics")
			}
		})
	}
}

func TestRunReturnedContextFailure(t *testing.T) {
	tests := []struct {
		name       string
		fromLoader bool
		err        error
		diagnostic string
	}{
		{
			name:       "loader cancellation",
			fromLoader: true,
			err:        context.Canceled,
			diagnostic: "acceptance execution cancelled\n",
		},
		{
			name:       "loader deadline exceeded",
			fromLoader: true,
			err:        context.DeadlineExceeded,
			diagnostic: "acceptance execution deadline exceeded\n",
		},
		{
			name:       "handler cancellation",
			err:        context.Canceled,
			diagnostic: "acceptance execution cancelled\n",
		},
		{
			name:       "handler deadline exceeded",
			err:        context.DeadlineExceeded,
			diagnostic: "acceptance execution deadline exceeded\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout bytes.Buffer
			var stderr bytes.Buffer

			loaded := loadDispatchProfile(
				t,
				profile.Role("verify"),
				profile.Mode("standard"),
			)

			wrappedErr := fmt.Errorf(
				"sensitive execution details: %w",
				test.err,
			)

			loadCalls := 0
			handlerCalls := 0

			deps := unexpectedExecutionDependencies(t)

			deps.loadProfile = func(
				_ string,
				_ profile.Role,
			) (profile.Profile, error) {
				loadCalls++

				if test.fromLoader {
					return profile.Profile{}, wrappedErr
				}

				return loaded, nil
			}

			if !test.fromLoader {
				deps.verify = func(
					_ context.Context,
					_ profile.Mode,
					_ profile.VerifyProfile,
				) error {
					handlerCalls++
					return wrappedErr
				}
			}

			got := run(
				context.Background(),
				[]string{"verify", "--profile", "private/verify.yaml"},
				&stdout,
				&stderr,
				deps,
			)

			if got != 1 {
				t.Errorf("run() exit code = %d, want 1", got)
			}

			if loadCalls != 1 {
				t.Errorf("profile loader calls = %d, want 1", loadCalls)
			}

			wantHandlerCalls := 1
			if test.fromLoader {
				wantHandlerCalls = 0
			}

			if handlerCalls != wantHandlerCalls {
				t.Errorf(
					"execution handler calls = %d, want %d",
					handlerCalls,
					wantHandlerCalls,
				)
			}

			if stdout.Len() != 0 {
				t.Error("run() wrote unexpected standard output")
			}

			if stderr.String() != test.diagnostic {
				t.Error("run() wrote noncanonical context failure diagnostics")
			}
		})
	}
}

func TestRunDeadlineBeforeProfileLoading(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		context.Background(),
		time.Unix(1, 0),
	)
	defer cancel()

	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatal("test context deadline has not expired")
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer

	got := run(
		ctx,
		[]string{"host", "--profile", "private/host.yaml"},
		&stdout,
		&stderr,
		unexpectedExecutionDependencies(t),
	)

	if got != 1 {
		t.Errorf("run() exit code = %d, want 1", got)
	}

	if stdout.Len() != 0 {
		t.Error("run() wrote unexpected standard output")
	}

	const want = "acceptance execution deadline exceeded\n"

	if stderr.String() != want {
		t.Error("run() wrote noncanonical deadline diagnostics")
	}
}
