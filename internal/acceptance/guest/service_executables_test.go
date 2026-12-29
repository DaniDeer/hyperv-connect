package guest

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type guestServiceExecutableTestInspector struct {
	available map[string]bool
	failures  map[string]error
	calls     []string
}

func (inspector *guestServiceExecutableTestInspector) inspect(
	_ context.Context,
	candidate string,
) (bool, error) {
	inspector.calls = append(
		inspector.calls,
		candidate,
	)

	return inspector.available[candidate],
		inspector.failures[candidate]
}

func assertGuestServiceExecutableResolution(
	t *testing.T,
	inspector *guestServiceExecutableTestInspector,
	expected guestServiceExecutables,
	expectedCalls []string,
) {
	t.Helper()

	actual, err := resolveGuestServiceExecutablesWith(
		t.Context(),
		inspector.inspect,
	)

	if err != nil || actual != expected {
		t.Fatalf(
			"executable resolution: actual=%+v want=%+v error=%v",
			actual,
			expected,
			err,
		)
	}

	if !reflect.DeepEqual(inspector.calls, expectedCalls) {
		t.Fatalf(
			"inspection order: actual=%q want=%q",
			inspector.calls,
			expectedCalls,
		)
	}
}

func assertGuestServiceExecutableFailure(
	t *testing.T,
	actual guestServiceExecutables,
	err error,
	cause error,
) {
	t.Helper()

	if actual != (guestServiceExecutables{}) {
		t.Fatalf("failed resolution retained executables: %+v", actual)
	}

	if !errors.Is(err, errGuestServiceExecutablesUnavailable) {
		t.Fatalf("unexpected resolution error: %v", err)
	}

	if cause != nil && !errors.Is(err, cause) {
		t.Fatalf("missing underlying resolution error: %v", err)
	}
}

func TestGuestServiceExecutablesNixOS(t *testing.T) {
	inspector := &guestServiceExecutableTestInspector{
		available: map[string]bool{
			"/run/wrappers/bin/sudo":               true,
			"/run/current-system/sw/bin/systemctl": true,
		},
	}

	assertGuestServiceExecutableResolution(
		t,
		inspector,
		guestServiceExecutables{
			sudo:      "/run/wrappers/bin/sudo",
			systemctl: "/run/current-system/sw/bin/systemctl",
		},
		[]string{
			"/run/wrappers/bin/sudo",
			"/run/current-system/sw/bin/systemctl",
		},
	)
}

func TestGuestServiceExecutablesConventionalLinux(t *testing.T) {
	inspector := &guestServiceExecutableTestInspector{
		available: map[string]bool{
			"/usr/bin/sudo":      true,
			"/usr/bin/systemctl": true,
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

func TestGuestServiceExecutablesTraditionalBin(t *testing.T) {
	inspector := &guestServiceExecutableTestInspector{
		available: map[string]bool{
			"/bin/sudo":      true,
			"/bin/systemctl": true,
		},
	}

	assertGuestServiceExecutableResolution(
		t,
		inspector,
		guestServiceExecutables{
			sudo:      "/bin/sudo",
			systemctl: "/bin/systemctl",
		},
		[]string{
			"/run/wrappers/bin/sudo",
			"/usr/bin/sudo",
			"/bin/sudo",
			"/run/current-system/sw/bin/systemctl",
			"/usr/bin/systemctl",
			"/bin/systemctl",
		},
	)
}

func TestGuestServiceExecutablesMixedInstallation(t *testing.T) {
	inspector := &guestServiceExecutableTestInspector{
		available: map[string]bool{
			"/run/wrappers/bin/sudo": true,
			"/usr/bin/systemctl":     true,
		},
	}

	assertGuestServiceExecutableResolution(
		t,
		inspector,
		guestServiceExecutables{
			sudo:      "/run/wrappers/bin/sudo",
			systemctl: "/usr/bin/systemctl",
		},
		[]string{
			"/run/wrappers/bin/sudo",
			"/run/current-system/sw/bin/systemctl",
			"/usr/bin/systemctl",
		},
	)
}

func TestGuestServiceExecutablesNixOSPriority(t *testing.T) {
	inspector := &guestServiceExecutableTestInspector{
		available: map[string]bool{
			"/run/wrappers/bin/sudo":               true,
			"/usr/bin/sudo":                        true,
			"/bin/sudo":                            true,
			"/run/current-system/sw/bin/systemctl": true,
			"/usr/bin/systemctl":                   true,
			"/bin/systemctl":                       true,
		},
	}

	assertGuestServiceExecutableResolution(
		t,
		inspector,
		guestServiceExecutables{
			sudo:      "/run/wrappers/bin/sudo",
			systemctl: "/run/current-system/sw/bin/systemctl",
		},
		[]string{
			"/run/wrappers/bin/sudo",
			"/run/current-system/sw/bin/systemctl",
		},
	)
}

func TestGuestServiceExecutablesMissingSudo(t *testing.T) {
	inspector := &guestServiceExecutableTestInspector{
		available: map[string]bool{
			"/usr/bin/systemctl": true,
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
		nil,
	)

	expected := []string{
		"/run/wrappers/bin/sudo",
		"/usr/bin/sudo",
		"/bin/sudo",
	}

	if !reflect.DeepEqual(inspector.calls, expected) {
		t.Fatalf("unexpected inspection order: %q", inspector.calls)
	}
}

func TestGuestServiceExecutablesMissingSystemctl(t *testing.T) {
	inspector := &guestServiceExecutableTestInspector{
		available: map[string]bool{
			"/run/wrappers/bin/sudo": true,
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
		nil,
	)

	expected := []string{
		"/run/wrappers/bin/sudo",
		"/run/current-system/sw/bin/systemctl",
		"/usr/bin/systemctl",
		"/bin/systemctl",
	}

	if !reflect.DeepEqual(inspector.calls, expected) {
		t.Fatalf("unexpected inspection order: %q", inspector.calls)
	}
}

func TestGuestServiceExecutablesUntrustedSudo(t *testing.T) {
	inspector := &guestServiceExecutableTestInspector{
		available: map[string]bool{
			"/usr/bin/sudo":      true,
			"/usr/bin/systemctl": true,
		},
		failures: map[string]error{
			"/run/wrappers/bin/sudo": errGuestServiceExecutableUntrusted,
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
		errGuestServiceExecutableUntrusted,
	)

	expected := []string{
		"/run/wrappers/bin/sudo",
	}

	if !reflect.DeepEqual(inspector.calls, expected) {
		t.Fatalf("untrusted sudo allowed fallback: %q", inspector.calls)
	}
}

func TestGuestServiceExecutablesUntrustedSystemctl(t *testing.T) {
	inspector := &guestServiceExecutableTestInspector{
		available: map[string]bool{
			"/run/wrappers/bin/sudo": true,
			"/usr/bin/systemctl":     true,
		},
		failures: map[string]error{
			"/run/current-system/sw/bin/systemctl": errGuestServiceExecutableUntrusted,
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
		errGuestServiceExecutableUntrusted,
	)

	expected := []string{
		"/run/wrappers/bin/sudo",
		"/run/current-system/sw/bin/systemctl",
	}

	if !reflect.DeepEqual(inspector.calls, expected) {
		t.Fatalf(
			"untrusted systemctl allowed fallback: %q",
			inspector.calls,
		)
	}
}

func TestGuestServiceExecutablesInspectionFailure(t *testing.T) {
	cause := errors.New("native inspection failed")

	inspector := &guestServiceExecutableTestInspector{
		available: map[string]bool{
			"/usr/bin/sudo": true,
		},
		failures: map[string]error{
			"/run/wrappers/bin/sudo": cause,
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

	if len(inspector.calls) != 1 {
		t.Fatalf("inspection failure allowed fallback: %q", inspector.calls)
	}
}

func TestGuestServiceExecutablesInconsistentInspection(t *testing.T) {
	cause := errors.New("inconsistent native inspection")

	inspector := &guestServiceExecutableTestInspector{
		available: map[string]bool{
			"/run/wrappers/bin/sudo": true,
		},
		failures: map[string]error{
			"/run/wrappers/bin/sudo": cause,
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

	if len(inspector.calls) != 1 {
		t.Fatalf("inconsistent result allowed fallback: %q", inspector.calls)
	}
}

func TestGuestServiceExecutablesCancelledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	inspector := &guestServiceExecutableTestInspector{}

	actual, err := resolveGuestServiceExecutablesWith(
		ctx,
		inspector.inspect,
	)

	assertGuestServiceExecutableFailure(
		t,
		actual,
		err,
		context.Canceled,
	)

	if len(inspector.calls) != 0 {
		t.Fatal("inspection started after cancellation")
	}
}

func TestGuestServiceExecutablesCancelledAfterSudo(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var calls []string

	actual, err := resolveGuestServiceExecutablesWith(
		ctx,
		func(
			_ context.Context,
			candidate string,
		) (bool, error) {
			calls = append(calls, candidate)

			cancel()

			return true, nil
		},
	)

	assertGuestServiceExecutableFailure(
		t,
		actual,
		err,
		context.Canceled,
	)

	expected := []string{
		"/run/wrappers/bin/sudo",
	}

	if !reflect.DeepEqual(calls, expected) {
		t.Fatalf("unexpected cancelled inspection: %q", calls)
	}
}

func TestGuestServiceExecutablesCancelledAfterSystemctl(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var calls []string

	actual, err := resolveGuestServiceExecutablesWith(
		ctx,
		func(
			_ context.Context,
			candidate string,
		) (bool, error) {
			calls = append(calls, candidate)

			if len(calls) == 2 {
				cancel()
			}

			return true, nil
		},
	)

	assertGuestServiceExecutableFailure(
		t,
		actual,
		err,
		context.Canceled,
	)

	expected := []string{
		"/run/wrappers/bin/sudo",
		"/run/current-system/sw/bin/systemctl",
	}

	if !reflect.DeepEqual(calls, expected) {
		t.Fatalf("unexpected cancelled inspection: %q", calls)
	}
}

func TestGuestServiceExecutablesCombinedFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	cause := errors.New("native inspection interrupted")

	calls := 0

	actual, err := resolveGuestServiceExecutablesWith(
		ctx,
		func(
			_ context.Context,
			_ string,
		) (bool, error) {
			calls++

			cancel()

			return false, cause
		},
	)

	assertGuestServiceExecutableFailure(
		t,
		actual,
		err,
		cause,
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("missing cancellation evidence: %v", err)
	}

	if calls != 1 {
		t.Fatalf("unexpected inspection count: %d", calls)
	}
}

func TestGuestServiceExecutablesInvalidDependencies(t *testing.T) {
	actual, err := resolveGuestServiceExecutablesWith(
		t.Context(),
		nil,
	)

	assertGuestServiceExecutableFailure(
		t,
		actual,
		err,
		nil,
	)

	inspector := &guestServiceExecutableTestInspector{}

	actual, err = resolveGuestServiceExecutablesWith(
		nil, //nolint:staticcheck // Explicit invalid-context regression.
		inspector.inspect,
	)

	assertGuestServiceExecutableFailure(
		t,
		actual,
		err,
		nil,
	)

	if len(inspector.calls) != 0 {
		t.Fatal("invalid context started inspection")
	}
}
