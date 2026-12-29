package guest

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func TestGuestPreflightInvalidDependencyMembers(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*guestPreflightOperations)
	}{
		{
			"operator",
			func(ops *guestPreflightOperations) {
				ops.validateOperator = nil
			},
		},
		{
			"report validation",
			func(ops *guestPreflightOperations) {
				ops.validateReport = nil
			},
		},
		{
			"network",
			func(ops *guestPreflightOperations) {
				ops.validateNetwork = nil
			},
		},
		{
			"service preparation",
			func(ops *guestPreflightOperations) {
				ops.prepareService = nil
			},
		},
		{
			"report creation",
			func(ops *guestPreflightOperations) {
				ops.createReport = nil
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newGuestPreflightTestFixture(t)
			ops := f.operations()

			test.mutate(&ops)

			result, err := prepareGuestPreflightWith(
				t.Context(),
				profile.ModeStandard,
				f.settings,
				ops,
			)

			if result != (guestPreflight{}) ||
				!errors.Is(err, errGuestPreflight) ||
				len(f.calls) != 0 {
				t.Fatalf("invalid dependency accepted: %+v %v", result, err)
			}
		})
	}
}

func TestGuestPreflightInvalidSettingsClassification(t *testing.T) {
	f := newGuestPreflightTestFixture(t)
	f.settings.Probes.DNS.ExpectedRCode = 16

	result, err := prepareGuestPreflightWith(
		t.Context(),
		profile.ModeStandard,
		f.settings,
		f.operations(),
	)

	if result != (guestPreflight{}) ||
		!errors.Is(err, errGuestPreflight) ||
		!errors.Is(err, errGuestPreflightSettings) ||
		len(f.calls) != 0 {
		t.Fatalf("invalid probe settings classification: %+v %v", result, err)
	}
}

func TestGuestPreflightExpiredDeadline(t *testing.T) {
	f := newGuestPreflightTestFixture(t)

	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	result, err := prepareGuestPreflightWith(
		ctx,
		profile.ModeStandard,
		f.settings,
		f.operations(),
	)

	if result != (guestPreflight{}) ||
		!errors.Is(err, errGuestPreflight) ||
		!errors.Is(err, context.DeadlineExceeded) ||
		len(f.calls) != 0 {
		t.Fatalf("expired preflight deadline: %+v %v", result, err)
	}
}

func TestGuestPreflightZeroDNSCode(t *testing.T) {
	f := newGuestPreflightTestFixture(t)
	f.settings.Probes.DNS.ExpectedRCode = 0

	result, err := prepareGuestPreflightWith(
		t.Context(),
		profile.ModeStandard,
		f.settings,
		f.operations(),
	)

	if err != nil || result.service != f.service {
		t.Fatalf("valid zero DNS response code: %+v %v", result, err)
	}

	if result.external.DNSRCode != 0 ||
		!slices.Equal(f.calls, guestPreflightTestStages()) {
		t.Fatal("zero DNS response code configuration not preserved")
	}

	if err := result.service.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestGuestPreflightForeignPreparationFailure(t *testing.T) {
	f := newGuestPreflightTestFixture(t)
	f.service.owned = true

	ops := f.operations()
	ops.prepareService = func(
		context.Context,
	) (*guestServiceLifecycle, error) {
		f.calls = append(f.calls, "service")
		return f.service, f.failure
	}

	result, err := prepareGuestPreflightWith(
		t.Context(),
		profile.ModeStandard,
		f.settings,
		ops,
	)

	if result != (guestPreflight{}) ||
		!errors.Is(err, errGuestPreflight) ||
		!errors.Is(err, errGuestPreflightOwnership) ||
		!errors.Is(err, f.failure) ||
		!f.service.owned ||
		f.service.closed {
		t.Fatalf("foreign service incorrectly acquired: %+v %v", result, err)
	}
}

func TestGuestPreflightCombinedCreationCancellation(t *testing.T) {
	f := newGuestPreflightTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	ops := f.operations()
	ops.createReport = func(
		context.Context,
		string,
	) (bool, error) {
		f.calls = append(f.calls, "create")
		cancel()
		return true, f.failure
	}

	result, err := prepareGuestPreflightWith(
		ctx,
		profile.ModeCapacity,
		f.settings,
		ops,
	)

	expected := guestPreflight{
		reportDirectory: f.settings.ReportDirectory,
	}

	if result != expected ||
		!errors.Is(err, errGuestPreflight) ||
		!errors.Is(err, f.failure) ||
		!errors.Is(err, context.Canceled) ||
		!f.service.closed ||
		f.service.owned {
		t.Fatalf("combined report acquisition failure: %+v %v", result, err)
	}
}

func TestGuestPreflightNativeReportIntegration(t *testing.T) {
	f := newGuestPreflightTestFixture(t)
	ops := f.operations()

	ops.validateReport = validateGuestReportDirectory
	ops.createReport = createGuestReportDirectory

	result, err := prepareGuestPreflightWith(
		t.Context(),
		profile.ModeStandard,
		f.settings,
		ops,
	)

	if err != nil ||
		result.reportDirectory != f.settings.ReportDirectory ||
		result.service != f.service {
		t.Fatalf("native report integration: %+v %v", result, err)
	}

	info, err := os.Lstat(result.reportDirectory)
	if err != nil || !info.IsDir() {
		t.Fatalf("qualified report directory unavailable: %v", err)
	}

	if err := result.service.Close(t.Context()); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Lstat(result.reportDirectory); err != nil {
		t.Fatalf("service cleanup removed acquired report directory: %v", err)
	}
}

func TestGuestPreflightNativeReportCollision(t *testing.T) {
	f := newGuestPreflightTestFixture(t)
	ops := f.operations()

	ops.validateReport = validateGuestReportDirectory
	ops.createReport = createGuestReportDirectory

	ops.prepareService = func(
		context.Context,
	) (*guestServiceLifecycle, error) {
		// Simulate competing directory creation after preflight
		// observation but before exclusive acquisition.
		if err := os.Mkdir(f.settings.ReportDirectory, 0o700); err != nil {
			t.Fatal(err)
		}

		return f.service, nil
	}

	result, err := prepareGuestPreflightWith(
		t.Context(),
		profile.ModeStandard,
		f.settings,
		ops,
	)

	if result != (guestPreflight{}) ||
		!errors.Is(err, errGuestPreflight) ||
		!errors.Is(err, errGuestReportDirectoryExists) ||
		!f.service.closed ||
		f.service.owned {
		t.Fatalf("native report collision: %+v %v", result, err)
	}

	info, err := os.Lstat(f.settings.ReportDirectory)
	if err != nil || !info.IsDir() {
		t.Fatalf("competing report directory removed: %v", err)
	}
}
