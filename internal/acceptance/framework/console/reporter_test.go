package console_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/framework"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/framework/console"
)

func consoleEvent(
	sequence uint64,
	kind framework.EventKind,
	state framework.State,
	step string,
	parent string,
	title string,
) framework.Event {
	return framework.Event{
		ExecutionID:  "run-example",
		PlanID:       "example",
		Sequence:     sequence,
		Kind:         kind,
		State:        state,
		StepID:       step,
		ParentStepID: parent,
		Title:        title,
		Timestamp: time.Date(
			2030, time.January, 1,
			0, 0, 0, 0,
			time.UTC,
		),
	}
}

func runStartedEvent() framework.Event {
	return consoleEvent(
		1,
		framework.EventRunStarted,
		framework.StateRunning,
		"",
		"",
		"Example acceptance",
	)
}

func deliverEvents(
	t *testing.T,
	reporter *console.Reporter,
	events ...framework.Event,
) {
	t.Helper()

	for _, event := range events {
		if err := event.Validate(); err != nil {
			t.Fatalf("invalid independent event fixture: %v", err)
		}

		if err := reporter.Report(t.Context(), event); err != nil {
			t.Fatalf(
				"event %d delivery failed: %v",
				event.Sequence,
				err,
			)
		}
	}
}

func TestConsoleLifecycleOutput(t *testing.T) {
	t.Parallel()

	var output bytes.Buffer

	reporter, err := console.New(console.Config{
		Output: &output,
	})
	if err != nil {
		t.Fatal(err)
	}

	wait := consoleEvent(
		4,
		framework.EventStepWaiting,
		framework.StateWaiting,
		"check",
		"group",
		"Check dependency",
	)

	wait.Elapsed = time.Second
	wait.Observation = framework.WaitObservation{
		Message:  "Await dependency",
		Deadline: wait.Timestamp.Add(time.Minute),
	}

	resumed := consoleEvent(
		5,
		framework.EventStepResumed,
		framework.StateRunning,
		"check",
		"group",
		"Check dependency",
	)

	resumed.Elapsed = 2 * time.Second

	completed := consoleEvent(
		6,
		framework.EventStepCompleted,
		framework.StatePassed,
		"check",
		"group",
		"Check dependency",
	)

	completed.Elapsed = 3 * time.Second

	skipped := consoleEvent(
		7,
		framework.EventStepCompleted,
		framework.StateSkipped,
		"optional",
		"group",
		"Optional check",
	)

	skipped.SkipReason = "Not applicable"

	groupCompleted := consoleEvent(
		8,
		framework.EventStepCompleted,
		framework.StatePassed,
		"group",
		"",
		"Acceptance group",
	)

	groupCompleted.Elapsed = 3 * time.Second

	finalized := consoleEvent(
		10,
		framework.EventFinalizationCompleted,
		framework.StatePassed,
		"",
		"",
		"Finalize scenario",
	)

	finalized.Elapsed = time.Second

	terminal := consoleEvent(
		11,
		framework.EventRunCompleted,
		framework.StatePassed,
		"",
		"",
		"Example acceptance",
	)

	terminal.Elapsed = 4 * time.Second

	deliverEvents(
		t,
		reporter,
		runStartedEvent(),
		consoleEvent(
			2,
			framework.EventStepStarted,
			framework.StateRunning,
			"group",
			"",
			"Acceptance group",
		),
		consoleEvent(
			3,
			framework.EventStepStarted,
			framework.StateRunning,
			"check",
			"group",
			"Check dependency",
		),
		wait,
		resumed,
		completed,
		skipped,
		groupCompleted,
		consoleEvent(
			9,
			framework.EventFinalizationStarted,
			framework.StateRunning,
			"",
			"",
			"Finalize scenario",
		),
		finalized,
		terminal,
	)

	expected := strings.Join([]string{
		`RUN STARTED plan=example execution=run-example title="Example acceptance"`,
		`  STEP STARTED id=group title="Acceptance group"`,
		`    STEP STARTED id=check title="Check dependency"`,
		`    STEP WAITING id=check title="Check dependency" elapsed=1s message="Await dependency" deadline=2030-01-01T00:01:00Z`,
		`    STEP RESUMED id=check title="Check dependency" elapsed=2s`,
		`    STEP PASSED id=check title="Check dependency" elapsed=3s`,
		`    STEP SKIPPED id=optional title="Optional check" elapsed=0s reason="Not applicable"`,
		`  STEP PASSED id=group title="Acceptance group" elapsed=3s`,
		`FINALIZATION STARTED title="Finalize scenario"`,
		`FINALIZATION PASSED title="Finalize scenario" elapsed=1s`,
		`RUN PASSED plan=example execution=run-example title="Example acceptance" elapsed=4s`,
	}, "\n") + "\n"

	if output.String() != expected {
		t.Fatalf(
			"unexpected lifecycle output:\ngot:\n%s\nwant:\n%s",
			output.String(),
			expected,
		)
	}
}

func TestConsoleFailureOutput(t *testing.T) {
	t.Parallel()

	var output bytes.Buffer

	reporter, err := console.New(console.Config{
		Output: &output,
	})
	if err != nil {
		t.Fatal(err)
	}

	failed := consoleEvent(
		3,
		framework.EventStepCompleted,
		framework.StateFailed,
		"check",
		"",
		"Technical check",
	)

	failed.Elapsed = 2 * time.Second
	failed.Failure = framework.FailureDeadline

	terminal := consoleEvent(
		6,
		framework.EventRunCompleted,
		framework.StateFailed,
		"",
		"",
		"Example acceptance",
	)

	terminal.Elapsed = 2 * time.Second
	terminal.Failure = framework.FailureDeadline

	deliverEvents(
		t,
		reporter,
		runStartedEvent(),
		consoleEvent(
			2,
			framework.EventStepStarted,
			framework.StateRunning,
			"check",
			"",
			"Technical check",
		),
		failed,
		consoleEvent(
			4,
			framework.EventStepCompleted,
			framework.StateNotRun,
			"group",
			"",
			"Unreached group",
		),
		consoleEvent(
			5,
			framework.EventStepCompleted,
			framework.StateNotRun,
			"child",
			"group",
			"Unreached child",
		),
		terminal,
	)

	expected := strings.Join([]string{
		`RUN STARTED plan=example execution=run-example title="Example acceptance"`,
		`  STEP STARTED id=check title="Technical check"`,
		`  STEP FAILED id=check title="Technical check" elapsed=2s failure=deadline`,
		`  STEP NOT-RUN id=group title="Unreached group" elapsed=0s`,
		`    STEP NOT-RUN id=child title="Unreached child" elapsed=0s`,
		`RUN FAILED plan=example execution=run-example title="Example acceptance" elapsed=2s failure=deadline`,
	}, "\n") + "\n"

	if output.String() != expected {
		t.Fatalf(
			"unexpected failure output:\ngot:\n%s\nwant:\n%s",
			output.String(),
			expected,
		)
	}
}

type failingConsoleWriter struct {
	failure error
	calls   int
}

func (w *failingConsoleWriter) Write(_ []byte) (int, error) {
	w.calls++

	return 0, w.failure
}

func TestConsoleWriterFailure(t *testing.T) {
	t.Parallel()

	failure := errors.New("original console writer failure")

	writer := &failingConsoleWriter{
		failure: failure,
	}

	reporter, err := console.New(console.Config{
		Output: writer,
	})
	if err != nil {
		t.Fatal(err)
	}

	err = reporter.Report(t.Context(), runStartedEvent())

	if !errors.Is(err, failure) || writer.calls != 1 {
		t.Fatal("original console writer failure was not preserved")
	}

	terminal := consoleEvent(
		2,
		framework.EventRunCompleted,
		framework.StatePassed,
		"",
		"",
		"Example acceptance",
	)

	err = reporter.Report(t.Context(), terminal)

	if !errors.Is(err, failure) || writer.calls != 2 {
		t.Fatal("writer failure corrupted event stream advancement")
	}
}

func TestConsoleStreamIntegrity(t *testing.T) {
	t.Parallel()

	var output bytes.Buffer

	reporter, err := console.New(console.Config{
		Output: &output,
	})
	if err != nil {
		t.Fatal(err)
	}

	deliverEvents(t, reporter, runStartedEvent())

	original := output.String()

	invalid := consoleEvent(
		3,
		framework.EventStepStarted,
		framework.StateRunning,
		"check",
		"",
		"Technical check",
	)

	if err := reporter.Report(
		t.Context(),
		invalid,
	); !errors.Is(err, console.ErrInvalidStream) {
		t.Fatal("event sequence gap accepted")
	}

	invalid.Sequence = 2
	invalid.ExecutionID = "run-unrelated"

	if err := reporter.Report(
		t.Context(),
		invalid,
	); !errors.Is(err, console.ErrInvalidStream) {
		t.Fatal("unrelated execution accepted")
	}

	invalid.ExecutionID = "run-example"
	invalid.ParentStepID = "unknown-parent"

	if err := reporter.Report(
		t.Context(),
		invalid,
	); !errors.Is(err, console.ErrInvalidStream) {
		t.Fatal("unknown parent accepted")
	}

	if output.String() != original {
		t.Fatal("rejected events modified console output")
	}

	terminal := consoleEvent(
		2,
		framework.EventRunCompleted,
		framework.StatePassed,
		"",
		"",
		"Example acceptance",
	)

	deliverEvents(t, reporter, terminal)

	original = output.String()

	terminal.Sequence = 3

	if err := reporter.Report(
		t.Context(),
		terminal,
	); !errors.Is(err, console.ErrInvalidStream) {
		t.Fatal("closed event stream accepted additional events")
	}

	if output.String() != original {
		t.Fatal("closed event stream produced additional output")
	}
}

func TestConsoleFrameworkIntegration(t *testing.T) {
	t.Parallel()

	var output bytes.Buffer

	reporter, err := console.New(console.Config{
		Output: &output,
	})
	if err != nil {
		t.Fatal(err)
	}

	calls := 0

	result := framework.Run(
		t.Context(),
		framework.Plan{
			ID:    "integration",
			Title: "Console integration",
			Steps: []framework.Step{
				{
					ID:    "check",
					Title: "Independent check",
					Operation: framework.Check(
						func(context.Context) error {
							calls++

							return nil
						},
					),
				},
			},
		},
		framework.Config{
			Reporter:        reporter.Report,
			ReportingBudget: time.Minute,
		},
	)

	if result.State != framework.StatePassed ||
		result.Err() != nil ||
		calls != 1 {
		t.Fatalf("technical acceptance changed: %v", result.Err())
	}

	lines := strings.Split(
		strings.TrimSuffix(output.String(), "\n"),
		"\n",
	)

	expected := []string{
		"RUN STARTED plan=integration",
		"  STEP STARTED id=check",
		"  STEP PASSED id=check",
		"RUN PASSED plan=integration",
	}

	if len(lines) != len(expected) {
		t.Fatalf("incomplete integration output: %v", lines)
	}

	for index, prefix := range expected {
		if !strings.HasPrefix(lines[index], prefix) {
			t.Fatalf(
				"unexpected integration output line: %s",
				lines[index],
			)
		}
	}

	if strings.ContainsAny(output.String(), "\x1b\r") {
		t.Fatal("plain console emitted terminal redraw controls")
	}
}

func TestConsoleControls(t *testing.T) {
	t.Parallel()

	t.Run("missing output", func(t *testing.T) {
		reporter, err := console.New(console.Config{})

		if reporter != nil ||
			!errors.Is(err, console.ErrInvalidConfig) {
			t.Fatal("missing console output accepted")
		}
	})

	t.Run("construction does not write", func(t *testing.T) {
		var output bytes.Buffer

		reporter, err := console.New(console.Config{
			Output: &output,
		})

		if reporter == nil ||
			err != nil ||
			output.Len() != 0 {
			t.Fatal("console construction produced output")
		}
	})
}
