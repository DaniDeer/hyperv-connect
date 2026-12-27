package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/artifact"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

var errAcceptanceTestFailure = errors.New("host acceptance operation failed")

var acceptanceTestStages = []string{
	"preflight",
	"artifacts",
	"run-id",
	"destinations",
	"regressions",
	"regression-report",
	"start",
	"runtime",
	"acceptance-report",
}

type hostAcceptanceTestFixture struct {
	t           *testing.T
	mode        profile.Mode
	settings    profile.HostProfile
	preflight   hostPreflight
	verified    artifact.VerifiedHostArtifacts
	owned       *hostProcess
	regressions hostRegressionResult
	runID       string
	calls       []string
	failAt      string
	after       func(string)
}

func newHostAcceptanceTestFixture(
	t *testing.T,
	mode profile.Mode,
) *hostAcceptanceTestFixture {
	t.Helper()

	directory := t.TempDir()

	settings := profile.HostProfile{
		ArtifactDirectory: directory,
		ExpectedRevision:  "9b7160a35df13ee6ec92b5260d3a36537fa5c293",
		ProductionConfig:  "host.yaml",
	}

	return &hostAcceptanceTestFixture{
		t:        t,
		mode:     mode,
		settings: settings,
		preflight: hostPreflight{
			productionConfigPath: filepath.Join(directory, "host.yaml"),
			evidence: evidenceDestinations{
				workingDirectory: directory,
				consolePath:      filepath.Join(directory, "console.jsonl"),
				filePath:         filepath.Join(directory, "managed.jsonl"),
			},
		},
		owned: &hostProcess{},
		regressions: hostRegressionResult{
			completed: [3]bool{true, true, true},
		},
		runID: runtimeTestRunID,
	}
}

func (f *hostAcceptanceTestFixture) step(name string) error {
	f.calls = append(f.calls, name)

	if f.after != nil {
		f.after(name)
	}

	if f.failAt == name {
		return errAcceptanceTestFailure
	}

	return nil
}

func (f *hostAcceptanceTestFixture) operations() hostAcceptanceOperations {
	return hostAcceptanceOperations{
		preflight: func(settings profile.HostProfile) (hostPreflight, error) {
			if !reflect.DeepEqual(settings, f.settings) {
				f.t.Fatal("host profile changed")
			}
			return f.preflight, f.step("preflight")
		},
		verifyArtifacts: func(
			directory string, revision string,
		) (artifact.VerifiedHostArtifacts, error) {
			if directory != f.settings.ArtifactDirectory ||
				revision != f.settings.ExpectedRevision {
				f.t.Fatal("artifact verification parameters changed")
			}
			return f.verified, f.step("artifacts")
		},
		newRunID: func() (string, error) {
			return f.runID, f.step("run-id")
		},
		validateReportDestinations: func(
			destinations evidenceDestinations,
			fresh bool,
		) error {
			if !reflect.DeepEqual(destinations, f.preflight.evidence) || !fresh {
				f.t.Fatal("incorrect report destination revalidation")
			}
			return f.step("destinations")
		},
		runRegressions: func(
			_ context.Context,
			verified artifact.VerifiedHostArtifacts,
		) (hostRegressionResult, error) {
			if !reflect.DeepEqual(verified, f.verified) {
				f.t.Fatal("verified artifact identity changed")
			}
			return f.regressions, f.step("regressions")
		},
		publishRegressionReport: func(
			directory string,
			q hostReportQualification,
		) error {
			if directory != f.settings.ArtifactDirectory ||
				!q.regressionReady() ||
				q.regressionReportPublished ||
				q.shutdownCompleted ||
				q.acceptanceReady() {
				f.t.Fatal("unqualified regression report")
			}

			if err := f.step("regression-report"); err != nil {
				return err
			}

			return publishHostRegressionReport(directory, q)
		},
		startConnector: func(
			preflight hostPreflight,
			verified artifact.VerifiedHostArtifacts,
		) (*hostProcess, error) {
			if !reflect.DeepEqual(preflight, f.preflight) ||
				!reflect.DeepEqual(verified, f.verified) {
				f.t.Fatal("connector launch lost qualified inputs")
			}

			if _, err := os.Stat(filepath.Join(
				f.settings.ArtifactDirectory,
				hostRegressionReportFilename,
			)); err != nil {
				f.t.Fatal("connector launch preceded regression report")
			}

			if err := f.step("start"); err != nil {
				return nil, err
			}

			return f.owned, nil
		},
		runRuntime: func(
			ctx context.Context,
			mode profile.Mode,
			runID string,
			owned *hostProcess,
			destinations evidenceDestinations,
		) error {
			if mode != f.mode ||
				runID != f.runID ||
				owned != f.owned ||
				!reflect.DeepEqual(destinations, f.preflight.evidence) {
				f.t.Fatal("runtime acquisition identity changed")
			}

			return errors.Join(f.step("runtime"), ctx.Err())
		},
		publishAcceptanceReport: func(
			directory string,
			q hostReportQualification,
		) error {
			if directory != f.settings.ArtifactDirectory ||
				!q.acceptanceReady() {
				f.t.Fatal("unqualified acceptance report")
			}

			if err := f.step("acceptance-report"); err != nil {
				return err
			}

			return publishHostAcceptanceReport(directory, q)
		},
	}
}

func (f *hostAcceptanceTestFixture) run(ctx context.Context) error {
	return runHostAcceptanceWith(
		ctx, f.mode, f.settings, f.operations(),
	)
}

func (f *hostAcceptanceTestFixture) assertReports(
	regression bool,
	acceptance bool,
) {
	f.t.Helper()

	for _, tc := range []struct {
		filename string
		exists   bool
	}{
		{hostRegressionReportFilename, regression},
		{hostAcceptanceReportFilename, acceptance},
	} {
		_, err := os.Stat(filepath.Join(
			f.settings.ArtifactDirectory, tc.filename,
		))

		if tc.exists && err != nil {
			f.t.Fatalf("missing report %s: %v", tc.filename, err)
		}

		if !tc.exists && !errors.Is(err, os.ErrNotExist) {
			f.t.Fatalf("unexpected report %s: %v", tc.filename, err)
		}
	}
}

func TestHostAcceptanceOrchestrationValid(t *testing.T) {
	for _, mode := range []profile.Mode{
		profile.ModeStandard, profile.ModeCapacity,
	} {
		t.Run(string(mode), func(t *testing.T) {
			f := newHostAcceptanceTestFixture(t, mode)

			err := f.run(t.Context())
			if err != nil || !slices.Equal(f.calls, acceptanceTestStages) {
				t.Fatalf("acceptance: calls=%v err=%v", f.calls, err)
			}

			f.assertReports(true, true)
		})
	}
}

func TestHostAcceptanceOrchestrationPhaseFailures(t *testing.T) {
	for i, stage := range acceptanceTestStages {
		t.Run(stage, func(t *testing.T) {
			f := newHostAcceptanceTestFixture(t, profile.ModeCapacity)
			f.failAt = stage

			err := f.run(t.Context())

			if !errors.Is(err, errAcceptanceTestFailure) ||
				!slices.Equal(f.calls, acceptanceTestStages[:i+1]) {
				t.Fatalf("failure at %s: calls=%v err=%v",
					stage, f.calls, err)
			}

			f.assertReports(i > 5, false)
		})
	}
}

func TestHostAcceptanceOrchestrationCancellation(t *testing.T) {
	for i, stage := range acceptanceTestStages[:8] {
		t.Run(stage, func(t *testing.T) {
			f := newHostAcceptanceTestFixture(t, profile.ModeStandard)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			f.after = func(name string) {
				if name == stage {
					cancel()
				}
			}

			err := f.run(ctx)
			end := i + 1

			// A process successfully acquired during cancellation
			// must still transfer to the runtime cleanup owner.
			if stage == "start" {
				end++
			}

			if !errors.Is(err, context.Canceled) ||
				!slices.Equal(f.calls, acceptanceTestStages[:end]) {
				t.Fatalf("cancelled at %s: calls=%v err=%v",
					stage, f.calls, err)
			}

			f.assertReports(i >= 5, false)
		})
	}
}

func TestHostAcceptanceOrchestrationIncompleteRegression(t *testing.T) {
	f := newHostAcceptanceTestFixture(t, profile.ModeStandard)
	f.regressions.completed[1] = false

	err := f.run(t.Context())

	if err == nil || !slices.Equal(f.calls, acceptanceTestStages[:5]) {
		t.Fatalf("incomplete regression: calls=%v err=%v", f.calls, err)
	}

	f.assertReports(false, false)
}

func TestHostAcceptanceOrchestrationInvalidRunIdentity(t *testing.T) {
	f := newHostAcceptanceTestFixture(t, profile.ModeStandard)
	f.runID = "invalid"

	err := f.run(t.Context())

	if err == nil || !slices.Equal(f.calls, acceptanceTestStages[:3]) {
		t.Fatalf("invalid run identity: calls=%v err=%v", f.calls, err)
	}

	f.assertReports(false, false)
}

func TestHostAcceptanceOrchestrationMissingProcess(t *testing.T) {
	f := newHostAcceptanceTestFixture(t, profile.ModeStandard)
	f.owned = nil

	err := f.run(t.Context())

	if err == nil || !slices.Equal(f.calls, acceptanceTestStages[:7]) {
		t.Fatalf("missing process: calls=%v err=%v", f.calls, err)
	}

	f.assertReports(true, false)
}

func TestHostAcceptanceOrchestrationInvalidDependencies(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*hostAcceptanceOperations)
	}{
		{"preflight", func(o *hostAcceptanceOperations) { o.preflight = nil }},
		{"artifacts", func(o *hostAcceptanceOperations) { o.verifyArtifacts = nil }},
		{"run-id", func(o *hostAcceptanceOperations) { o.newRunID = nil }},
		{"destinations", func(o *hostAcceptanceOperations) { o.validateReportDestinations = nil }},
		{"regressions", func(o *hostAcceptanceOperations) { o.runRegressions = nil }},
		{"regression-report", func(o *hostAcceptanceOperations) { o.publishRegressionReport = nil }},
		{"start", func(o *hostAcceptanceOperations) { o.startConnector = nil }},
		{"runtime", func(o *hostAcceptanceOperations) { o.runRuntime = nil }},
		{"acceptance-report", func(o *hostAcceptanceOperations) { o.publishAcceptanceReport = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHostAcceptanceTestFixture(t, profile.ModeStandard)
			ops := f.operations()
			tc.mutate(&ops)

			err := runHostAcceptanceWith(
				t.Context(), f.mode, f.settings, ops,
			)

			if err == nil || len(f.calls) != 0 {
				t.Fatalf("invalid dependency: calls=%v err=%v", f.calls, err)
			}

			f.assertReports(false, false)
		})
	}
}

func TestHostAcceptanceOrchestrationCancelledBeforeStart(t *testing.T) {
	f := newHostAcceptanceTestFixture(t, profile.ModeStandard)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := f.run(ctx)

	if !errors.Is(err, context.Canceled) || len(f.calls) != 0 {
		t.Fatalf("cancelled acceptance: calls=%v err=%v", f.calls, err)
	}

	f.assertReports(false, false)
}
