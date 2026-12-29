package guest

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestGuestServiceExecutablesExpiredDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	inspector := &guestServiceExecutableTestInspector{}

	actual, err := resolveGuestServiceExecutablesWith(
		ctx,
		inspector.inspect,
	)

	assertGuestServiceExecutableFailure(
		t,
		actual,
		err,
		context.DeadlineExceeded,
	)

	if len(inspector.calls) != 0 {
		t.Fatal("expired context started inspection")
	}
}

func TestGuestServiceExecutablesCancellationDuringAbsence(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	calls := 0

	actual, err := resolveGuestServiceExecutablesWith(
		ctx,
		func(
			_ context.Context,
			_ string,
		) (bool, error) {
			calls++

			cancel()

			return false, nil
		},
	)

	assertGuestServiceExecutableFailure(
		t,
		actual,
		err,
		context.Canceled,
	)

	if calls != 1 {
		t.Fatalf("cancelled absence allowed fallback: %d", calls)
	}
}

func TestGuestServiceExecutablesContextOwnership(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var calls []string

	actual, err := resolveGuestServiceExecutablesWith(
		ctx,
		func(
			observed context.Context,
			candidate string,
		) (bool, error) {
			if observed != ctx {
				t.Fatal("inspection replaced caller context")
			}

			calls = append(calls, candidate)

			return true, nil
		},
	)

	expected := guestServiceExecutables{
		sudo:      "/run/wrappers/bin/sudo",
		systemctl: "/run/current-system/sw/bin/systemctl",
	}

	if err != nil || actual != expected {
		t.Fatalf(
			"unexpected executable resolution: actual=%+v error=%v",
			actual,
			err,
		)
	}

	if len(calls) != 2 {
		t.Fatalf("unexpected inspection count: %d", len(calls))
	}
}

func TestGuestServiceExecutablesFallbackInspectionFailure(t *testing.T) {
	cause := errors.New("secondary candidate inspection failed")

	inspector := &guestServiceExecutableTestInspector{
		available: map[string]bool{
			"/bin/sudo":      true,
			"/bin/systemctl": true,
		},
		failures: map[string]error{
			"/usr/bin/sudo": cause,
		},
	}

	actual, err := resolveGuestServiceExecutablesWith(
		t.Context(),
		inspector.inspect,
	)

	assertGuestServiceExecutableFailure(
		t,
		actual,
		err,
		cause,
	)

	expected := []string{
		"/run/wrappers/bin/sudo",
		"/usr/bin/sudo",
	}

	if !reflect.DeepEqual(inspector.calls, expected) {
		t.Fatalf(
			"failed secondary inspection allowed fallback: %q",
			inspector.calls,
		)
	}
}

func TestGuestServiceExecutablesRepeatedResolution(t *testing.T) {
	first := &guestServiceExecutableTestInspector{
		available: map[string]bool{
			"/run/wrappers/bin/sudo":               true,
			"/run/current-system/sw/bin/systemctl": true,
		},
	}

	firstResult, err := resolveGuestServiceExecutablesWith(
		t.Context(),
		first.inspect,
	)
	if err != nil {
		t.Fatal(err)
	}

	second := &guestServiceExecutableTestInspector{
		available: map[string]bool{
			"/usr/bin/sudo":      true,
			"/usr/bin/systemctl": true,
		},
	}

	secondResult, err := resolveGuestServiceExecutablesWith(
		t.Context(),
		second.inspect,
	)
	if err != nil {
		t.Fatal(err)
	}

	if firstResult != (guestServiceExecutables{
		sudo:      "/run/wrappers/bin/sudo",
		systemctl: "/run/current-system/sw/bin/systemctl",
	}) {
		t.Fatalf("unexpected first resolution: %+v", firstResult)
	}

	if secondResult != (guestServiceExecutables{
		sudo:      "/usr/bin/sudo",
		systemctl: "/usr/bin/systemctl",
	}) {
		t.Fatalf("unexpected second resolution: %+v", secondResult)
	}
}

func TestGuestServiceExecutablesIgnorePATH(t *testing.T) {
	t.Setenv("PATH", "/untrusted/programs")

	inspector := &guestServiceExecutableTestInspector{
		available: map[string]bool{
			"/untrusted/programs/sudo":      true,
			"/untrusted/programs/systemctl": true,
			"/usr/bin/sudo":                 true,
			"/usr/bin/systemctl":            true,
		},
	}

	assertGuestServiceExecutableResolution(
		t,
		inspector,
		guestServiceExecutables{
			sudo:      "/usr/bin/sudo",
			systemctl: "/usr/bin/systemctl",
		},
		[]string{
			"/run/wrappers/bin/sudo",
			"/usr/bin/sudo",
			"/run/current-system/sw/bin/systemctl",
			"/usr/bin/systemctl",
		},
	)
}
