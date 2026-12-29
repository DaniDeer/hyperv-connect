package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func TestNativeVerifyCommandDependenciesBinding(t *testing.T) {
	for _, mode := range []profile.Mode{
		profile.ModeStandard,
		profile.ModeCapacity,
	} {
		t.Run(string(mode), func(t *testing.T) {
			ctx := t.Context()

			settings := profile.VerifyProfile{
				ArtifactDirectory:      t.TempDir(),
				HostEvidenceDirectory:  t.TempDir(),
				GuestEvidenceDirectory: t.TempDir(),
				ExpectedRevision:       strings.Repeat("a", 40),
			}

			expected := errors.New("native offline verification failed")
			calls := 0

			original := nativeCommandDependencies(
				nil, nil, nil, nil, nil,
			)

			deps := bindNativeVerify(
				original,
				func(
					observed context.Context,
					observedMode profile.Mode,
					loaded profile.VerifyProfile,
				) error {
					calls++

					if observed != ctx ||
						observedMode != mode ||
						loaded != settings {
						t.Fatal("native verification inputs changed")
					}

					return expected
				},
			)

			if deps.loadProfile == nil ||
				deps.host != nil ||
				deps.guest != nil ||
				deps.verify == nil ||
				original.verify != nil ||
				calls != 0 {
				t.Fatal("incorrect native verification binding")
			}

			err := deps.verify(ctx, mode, settings)

			if !errors.Is(err, expected) || calls != 1 {
				t.Fatalf("verify handler: calls=%d err=%v", calls, err)
			}
		})
	}
}

func TestNativeVerifyCommandDependenciesCoexistence(t *testing.T) {
	hostCalls := 0
	guestCalls := 0
	verifyCalls := 0

	original := nativeCommandDependencies(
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

	deps := bindNativeVerify(
		original,
		func(
			context.Context,
			profile.Mode,
			profile.VerifyProfile,
		) error {
			verifyCalls++

			return nil
		},
	)

	if deps.loadProfile == nil ||
		deps.host == nil ||
		deps.guest == nil ||
		deps.verify == nil ||
		original.verify != nil {
		t.Fatal("native command handlers do not coexist")
	}

	if hostCalls != 0 || guestCalls != 0 || verifyCalls != 0 {
		t.Fatal("binding executed a command")
	}

	if err := deps.host(
		t.Context(),
		profile.ModeStandard,
		profile.HostProfile{},
	); err != nil {
		t.Fatal(err)
	}

	if err := deps.guest(
		t.Context(),
		profile.ModeCapacity,
		profile.GuestProfile{},
	); err != nil {
		t.Fatal(err)
	}

	if err := deps.verify(
		t.Context(),
		profile.ModeStandard,
		profile.VerifyProfile{},
	); err != nil {
		t.Fatal(err)
	}

	if hostCalls != 1 || guestCalls != 1 || verifyCalls != 1 {
		t.Fatalf(
			"unexpected handler calls: host=%d guest=%d verify=%d",
			hostCalls,
			guestCalls,
			verifyCalls,
		)
	}
}

func TestNativeVerifyCommandDependenciesStaticHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer

	deps := bindNativeVerify(
		nativeCommandDependencies(nil, nil, nil, nil, nil),
		func(
			context.Context,
			profile.Mode,
			profile.VerifyProfile,
		) error {
			t.Fatal("static help invoked offline verification")

			return nil
		},
	)

	code := run(
		t.Context(),
		[]string{"verify", "--help"},
		&stdout,
		&stderr,
		deps,
	)

	if code != exitSuccess ||
		stdout.Len() == 0 ||
		stderr.Len() != 0 {
		t.Fatalf("native verify static help: exit code=%d", code)
	}
}
