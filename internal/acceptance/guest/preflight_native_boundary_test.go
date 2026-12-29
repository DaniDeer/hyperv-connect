package guest

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/operator"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func TestGuestNativePreflightInvalidDependencyMembers(t *testing.T) {
	tests := map[string]func(*guestNativePreflightOperations){
		"terminal": func(ops *guestNativePreflightOperations) {
			ops.validateTerminal = nil
		},
		"input": func(ops *guestNativePreflightOperations) {
			ops.bindInput = nil
		},
		"receipt": func(ops *guestNativePreflightOperations) {
			ops.bindReceipt = nil
		},
		"instructions": func(ops *guestNativePreflightOperations) {
			ops.bindInstruction = nil
		},
		"report": func(ops *guestNativePreflightOperations) {
			ops.validateReport = nil
		},
		"network": func(ops *guestNativePreflightOperations) {
			ops.validateNetwork = nil
		},
		"service": func(ops *guestNativePreflightOperations) {
			ops.prepareService = nil
		},
		"create": func(ops *guestNativePreflightOperations) {
			ops.createReport = nil
		},
	}

	for name, invalidate := range tests {
		t.Run(name, func(t *testing.T) {
			fixture := newGuestNativePreflightTestFixture(t)
			operations := fixture.operations()

			invalidate(&operations)

			result, err := prepareNativeGuestPreflightWith(
				t.Context(),
				profile.ModeStandard,
				fixture.base.settings,
				fixture.streams,
				operations,
			)

			if !errors.Is(err, errGuestPreflight) ||
				result.prepared != (guestPreflight{}) ||
				!guestNativePreflightNoAdapters(result) ||
				len(fixture.base.calls) != 0 {
				t.Fatalf(
					"invalid dependency accepted: result=%+v err=%v",
					result,
					err,
				)
			}

			fixture.verifyBorrowedStreams()
		})
	}
}

func TestGuestNativePreflightExpiredDeadline(t *testing.T) {
	fixture := newGuestNativePreflightTestFixture(t)

	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	result, err := prepareNativeGuestPreflightWith(
		ctx,
		profile.ModeStandard,
		fixture.base.settings,
		fixture.streams,
		fixture.operations(),
	)

	if !errors.Is(err, errGuestPreflight) ||
		!errors.Is(err, context.DeadlineExceeded) ||
		result.prepared != (guestPreflight{}) ||
		!guestNativePreflightNoAdapters(result) ||
		len(fixture.base.calls) != 0 {
		t.Fatalf(
			"expired preflight accepted: result=%+v err=%v",
			result,
			err,
		)
	}

	fixture.verifyBorrowedStreams()
}

func TestGuestNativePreflightCombinedBindingCancellation(t *testing.T) {
	fixture := newGuestNativePreflightTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	failure := errors.New("receipt binding failed")
	operations := fixture.operations()
	bindReceipt := operations.bindReceipt

	operations.bindReceipt = func(
		file *os.File,
	) (operator.LineOutput, error) {
		adapter, err := bindReceipt(file)
		if err != nil || adapter == nil {
			t.Fatalf("invalid receipt fixture: %v", err)
		}

		cancel()

		return adapter, failure
	}

	result, err := prepareNativeGuestPreflightWith(
		ctx,
		profile.ModeStandard,
		fixture.base.settings,
		fixture.streams,
		operations,
	)

	if !errors.Is(err, errGuestPreflight) ||
		!errors.Is(err, failure) ||
		!errors.Is(err, context.Canceled) ||
		result.prepared != (guestPreflight{}) ||
		!guestNativePreflightNoAdapters(result) {
		t.Fatalf(
			"combined binding failure lost: result=%+v err=%v",
			result,
			err,
		)
	}

	if len(fixture.base.calls) != 3 {
		t.Fatalf("unexpected operations: %v", fixture.base.calls)
	}

	fixture.verifyBorrowedStreams()
}

func TestGuestNativePreflightInconsistentInputBinding(t *testing.T) {
	fixture := newGuestNativePreflightTestFixture(t)

	failure := errors.New("inconsistent input acquisition")
	operations := fixture.operations()
	bindInput := operations.bindInput

	operations.bindInput = func(
		file *os.File,
	) (operator.ByteInput, error) {
		adapter, err := bindInput(file)
		if err != nil || adapter == nil {
			t.Fatalf("invalid input fixture: %v", err)
		}

		return adapter, failure
	}

	result, err := prepareNativeGuestPreflightWith(
		t.Context(),
		profile.ModeStandard,
		fixture.base.settings,
		fixture.streams,
		operations,
	)

	if !errors.Is(err, errGuestPreflight) ||
		!errors.Is(err, failure) ||
		result.prepared != (guestPreflight{}) ||
		!guestNativePreflightNoAdapters(result) {
		t.Fatalf(
			"inconsistent input transferred: result=%+v err=%v",
			result,
			err,
		)
	}

	if len(fixture.base.calls) != 2 {
		t.Fatalf("unexpected operations: %v", fixture.base.calls)
	}

	fixture.verifyBorrowedStreams()
}

func TestGuestNativePreflightReportAcquiredWithFailure(t *testing.T) {
	fixture := newGuestNativePreflightTestFixture(t)

	failure := errors.New("report creation completion failed")
	operations := fixture.operations()

	operations.createReport = func(
		context.Context,
		string,
	) (bool, error) {
		return true, failure
	}

	result, err := prepareNativeGuestPreflightWith(
		t.Context(),
		profile.ModeStandard,
		fixture.base.settings,
		fixture.streams,
		operations,
	)

	expected := guestPreflight{
		reportDirectory: fixture.base.settings.ReportDirectory,
	}

	if !errors.Is(err, errGuestPreflight) ||
		!errors.Is(err, failure) ||
		result.prepared != expected ||
		!guestNativePreflightNoAdapters(result) {
		t.Fatalf(
			"incorrect partial resource transfer: result=%+v err=%v",
			result,
			err,
		)
	}

	fixture.verifyBorrowedStreams()
}

func TestGuestNativePreflightNativeMissingContext(t *testing.T) {
	fixture := newGuestNativePreflightTestFixture(t)

	var missing context.Context

	result, err := prepareNativeGuestPreflight(
		missing,
		profile.ModeStandard,
		fixture.base.settings,
		fixture.streams,
	)

	if !errors.Is(err, errGuestPreflight) ||
		result.prepared != (guestPreflight{}) ||
		!guestNativePreflightNoAdapters(result) {
		t.Fatalf(
			"missing context accepted: result=%+v err=%v",
			result,
			err,
		)
	}

	fixture.verifyBorrowedStreams()
}
