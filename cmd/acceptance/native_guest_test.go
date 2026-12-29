package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func TestNativeGuestCommandDependenciesBinding(t *testing.T) {
	for _, mode := range []profile.Mode{
		profile.ModeStandard,
		profile.ModeCapacity,
	} {
		t.Run(string(mode), func(t *testing.T) {
			ctx := t.Context()

			settings := profile.GuestProfile{
				ReportDirectory: t.TempDir(),
			}

			expected := errors.New("native guest execution failed")
			calls := 0

			deps := nativeCommandDependencies(
				os.Stdin,
				os.Stdout,
				os.Stderr,
				nil,
				func(
					observed context.Context,
					observedMode profile.Mode,
					loaded profile.GuestProfile,
					input *os.File,
					output *os.File,
					diagnostics *os.File,
				) error {
					calls++

					if observed != ctx ||
						observedMode != mode ||
						!reflect.DeepEqual(loaded, settings) ||
						input != os.Stdin ||
						output != os.Stdout ||
						diagnostics != os.Stderr {
						t.Fatal("native guest execution inputs changed")
					}

					return expected
				},
			)

			if deps.loadProfile == nil ||
				deps.host != nil ||
				deps.guest == nil ||
				deps.verify != nil ||
				calls != 0 {
				t.Fatal("incorrect native guest binding")
			}

			err := deps.guest(ctx, mode, settings)

			if !errors.Is(err, expected) || calls != 1 {
				t.Fatalf("guest handler: calls=%d err=%v", calls, err)
			}
		})
	}
}

func TestNativeGuestCommandDependenciesCoexistence(t *testing.T) {
	hostCalls := 0
	guestCalls := 0

	deps := nativeCommandDependencies(
		os.Stdin,
		os.Stdout,
		os.Stderr,
		func(
			context.Context,
			profile.Mode,
			profile.HostProfile,
			*os.File,
			*os.File,
			*os.File,
		) error {
			hostCalls++

			return nil
		},
		func(
			context.Context,
			profile.Mode,
			profile.GuestProfile,
			*os.File,
			*os.File,
			*os.File,
		) error {
			guestCalls++

			return nil
		},
	)

	if deps.loadProfile == nil ||
		deps.host == nil ||
		deps.guest == nil ||
		deps.verify != nil {
		t.Fatal("independent native role binding missing")
	}

	if hostCalls != 0 || guestCalls != 0 {
		t.Fatal("dependency binding executed a native handler")
	}

	ctx := t.Context()

	if err := deps.host(
		ctx,
		profile.ModeStandard,
		profile.HostProfile{},
	); err != nil {
		t.Fatal(err)
	}

	if hostCalls != 1 || guestCalls != 0 {
		t.Fatal("host execution invoked unrelated handler")
	}

	if err := deps.guest(
		ctx,
		profile.ModeCapacity,
		profile.GuestProfile{},
	); err != nil {
		t.Fatal(err)
	}

	if hostCalls != 1 || guestCalls != 1 {
		t.Fatal("guest execution invoked unrelated handler")
	}
}

func TestNativeGuestCommandDependenciesStaticHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer

	deps := nativeCommandDependencies(
		nil,
		nil,
		nil,
		nil,
		func(
			context.Context,
			profile.Mode,
			profile.GuestProfile,
			*os.File,
			*os.File,
			*os.File,
		) error {
			t.Fatal("static help invoked native guest execution")

			return nil
		},
	)

	code := run(
		t.Context(),
		[]string{"guest", "--help"},
		&stdout,
		&stderr,
		deps,
	)

	if code != exitSuccess ||
		stdout.Len() == 0 ||
		stderr.Len() != 0 {
		t.Fatalf("native guest static help: exit code=%d", code)
	}
}
