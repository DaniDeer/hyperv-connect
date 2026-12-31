package console_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/framework"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/framework/console"
)

type shortConsoleWriter struct {
	calls int
}

func (w *shortConsoleWriter) Write(data []byte) (int, error) {
	w.calls++

	return len(data) - 1, nil
}

type recoverableConsoleWriter struct {
	bytes.Buffer

	failure error
	calls   int
}

func (w *recoverableConsoleWriter) Write(data []byte) (int, error) {
	w.calls++

	if w.calls == 1 {
		return 0, w.failure
	}

	return w.Buffer.Write(data)
}

func (w *recoverableConsoleWriter) WriteString(data string) (int, error) {
	return w.Write([]byte(data))
}

type ownedConsoleWriter struct {
	bytes.Buffer

	closed bool
}

func (w *ownedConsoleWriter) Close() error {
	w.closed = true

	return nil
}

func newBoundaryReporter(
	t *testing.T,
	output io.Writer,
) *console.Reporter {
	t.Helper()

	reporter, err := console.New(console.Config{
		Output: output,
	})
	if err != nil {
		t.Fatal(err)
	}

	return reporter
}

func TestConsoleBoundary(t *testing.T) {
	t.Parallel()

	t.Run("typed nil output", func(t *testing.T) {
		var output *bytes.Buffer

		reporter, err := console.New(console.Config{
			Output: output,
		})

		if reporter != nil ||
			!errors.Is(err, console.ErrInvalidConfig) {
			t.Fatal("typed nil output accepted")
		}
	})

	t.Run("invalid event does not advance stream", func(t *testing.T) {
		var output bytes.Buffer

		reporter := newBoundaryReporter(t, &output)

		deliverEvents(t, reporter, runStartedEvent())

		original := output.String()

		event := consoleEvent(
			2,
			framework.EventStepStarted,
			framework.StatePassed,
			"check",
			"",
			"Invalid event",
		)

		if err := reporter.Report(
			t.Context(),
			event,
		); !errors.Is(err, framework.ErrInvalidEvent) {
			t.Fatal("invalid event accepted")
		}

		if output.String() != original {
			t.Fatal("invalid event produced output")
		}

		event.State = framework.StateRunning

		deliverEvents(t, reporter, event)
	})

	t.Run("duplicate terminal step", func(t *testing.T) {
		var output bytes.Buffer

		reporter := newBoundaryReporter(t, &output)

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
				"Check",
			),
			consoleEvent(
				3,
				framework.EventStepCompleted,
				framework.StatePassed,
				"check",
				"",
				"Check",
			),
		)

		original := output.String()

		duplicate := consoleEvent(
			4,
			framework.EventStepCompleted,
			framework.StatePassed,
			"check",
			"",
			"Check",
		)

		if err := reporter.Report(
			t.Context(),
			duplicate,
		); !errors.Is(err, console.ErrInvalidStream) {
			t.Fatal("duplicate terminal step accepted")
		}

		if output.String() != original {
			t.Fatal("duplicate terminal step produced output")
		}

		deliverEvents(
			t,
			reporter,
			consoleEvent(
				4,
				framework.EventRunCompleted,
				framework.StatePassed,
				"",
				"",
				"Example acceptance",
			),
		)
	})

	t.Run("active children prevent group completion", func(t *testing.T) {
		reporter := newBoundaryReporter(t, io.Discard)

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
				"Group",
			),
			consoleEvent(
				3,
				framework.EventStepStarted,
				framework.StateRunning,
				"child",
				"group",
				"Child",
			),
		)

		event := consoleEvent(
			4,
			framework.EventStepCompleted,
			framework.StatePassed,
			"group",
			"",
			"Group",
		)

		if err := reporter.Report(
			t.Context(),
			event,
		); !errors.Is(err, console.ErrInvalidStream) {
			t.Fatal("group completed with active child")
		}

		deliverEvents(
			t,
			reporter,
			consoleEvent(
				4,
				framework.EventStepCompleted,
				framework.StatePassed,
				"child",
				"group",
				"Child",
			),
			consoleEvent(
				5,
				framework.EventStepCompleted,
				framework.StatePassed,
				"group",
				"",
				"Group",
			),
			consoleEvent(
				6,
				framework.EventRunCompleted,
				framework.StatePassed,
				"",
				"",
				"Example acceptance",
			),
		)
	})

	t.Run("maximum presentation depth", func(t *testing.T) {
		reporter := newBoundaryReporter(t, io.Discard)

		deliverEvents(t, reporter, runStartedEvent())

		parent := ""

		for index := range 16 {
			id := fmt.Sprintf("step-%d", index+1)

			deliverEvents(
				t,
				reporter,
				consoleEvent(
					uint64(index+2),
					framework.EventStepCompleted,
					framework.StateNotRun,
					id,
					parent,
					"Unreached step",
				),
			)

			parent = id
		}

		event := consoleEvent(
			18,
			framework.EventStepCompleted,
			framework.StateNotRun,
			"excessive",
			parent,
			"Excessive nesting",
		)

		if err := reporter.Report(
			t.Context(),
			event,
		); !errors.Is(err, console.ErrInvalidStream) {
			t.Fatal("excessive presentation depth accepted")
		}
	})

	t.Run("maximum presentation count", func(t *testing.T) {
		reporter := newBoundaryReporter(t, io.Discard)

		deliverEvents(t, reporter, runStartedEvent())

		for index := range 1024 {
			event := consoleEvent(
				uint64(index+2),
				framework.EventStepCompleted,
				framework.StateSkipped,
				fmt.Sprintf("step-%d", index+1),
				"",
				"Optional step",
			)

			event.SkipReason = "Not applicable"

			deliverEvents(t, reporter, event)
		}

		excessive := consoleEvent(
			1026,
			framework.EventStepCompleted,
			framework.StateSkipped,
			"excessive",
			"",
			"Excessive step",
		)

		excessive.SkipReason = "Not applicable"

		if err := reporter.Report(
			t.Context(),
			excessive,
		); !errors.Is(err, console.ErrInvalidStream) {
			t.Fatal("excessive presentation count accepted")
		}

		deliverEvents(
			t,
			reporter,
			consoleEvent(
				1026,
				framework.EventRunCompleted,
				framework.StatePassed,
				"",
				"",
				"Example acceptance",
			),
		)
	})

	t.Run("cancelled output context", func(t *testing.T) {
		var output bytes.Buffer

		reporter := newBoundaryReporter(t, &output)

		deliverEvents(t, reporter, runStartedEvent())

		original := output.String()

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		event := consoleEvent(
			2,
			framework.EventStepStarted,
			framework.StateRunning,
			"check",
			"",
			"Check",
		)

		if err := reporter.Report(
			ctx,
			event,
		); !errors.Is(err, context.Canceled) {
			t.Fatal("cancelled output context was not respected")
		}

		if output.String() != original {
			t.Fatal("cancelled context produced output")
		}

		completed := consoleEvent(
			3,
			framework.EventStepCompleted,
			framework.StateCancelled,
			"check",
			"",
			"Check",
		)

		completed.Failure = framework.FailureCancellation

		terminal := consoleEvent(
			4,
			framework.EventRunCompleted,
			framework.StateCancelled,
			"",
			"",
			"Example acceptance",
		)

		terminal.Failure = framework.FailureCancellation

		deliverEvents(t, reporter, completed, terminal)

		if !strings.Contains(
			output.String(),
			"RUN CANCELLED",
		) {
			t.Fatal("cancelled delivery prevented completion output")
		}
	})

	t.Run("short output write", func(t *testing.T) {
		writer := &shortConsoleWriter{}

		reporter := newBoundaryReporter(t, writer)

		if err := reporter.Report(
			t.Context(),
			runStartedEvent(),
		); !errors.Is(err, io.ErrShortWrite) {
			t.Fatal("short output write accepted")
		}

		if writer.calls != 1 {
			t.Fatal("short output write was retried")
		}
	})

	t.Run("recovery after output failure", func(t *testing.T) {
		failure := errors.New("temporary writer failure")

		writer := &recoverableConsoleWriter{
			failure: failure,
		}

		reporter := newBoundaryReporter(t, writer)

		if err := reporter.Report(
			t.Context(),
			runStartedEvent(),
		); !errors.Is(err, failure) {
			t.Fatal("original output failure missing")
		}

		deliverEvents(
			t,
			reporter,
			consoleEvent(
				2,
				framework.EventRunCompleted,
				framework.StatePassed,
				"",
				"",
				"Example acceptance",
			),
		)

		if writer.calls != 2 ||
			!strings.HasPrefix(writer.String(), "RUN PASSED") {
			t.Fatal("output failure prevented subsequent event delivery")
		}
	})

	t.Run("safe single line text", func(t *testing.T) {
		var output bytes.Buffer

		reporter := newBoundaryReporter(t, &output)

		event := runStartedEvent()
		event.Title = "Quoted \"title\"\u2028continued\u2029text"

		deliverEvents(t, reporter, event)

		text := output.String()

		if strings.ContainsAny(text, "\x1b\r\u2028\u2029") ||
			strings.Count(text, "\n") != 1 {
			t.Fatal("presentation text escaped the output line")
		}
	})

	t.Run("missing and expired wait deadlines", func(t *testing.T) {
		var output bytes.Buffer

		reporter := newBoundaryReporter(t, &output)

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
				"Check",
			),
		)

		wait := consoleEvent(
			3,
			framework.EventStepWaiting,
			framework.StateWaiting,
			"check",
			"",
			"Check",
		)

		wait.Observation.Message = "Waiting without deadline"

		deliverEvents(t, reporter, wait)

		if strings.Contains(output.String(), "deadline=") {
			t.Fatal("undeclared deadline was fabricated")
		}

		deliverEvents(
			t,
			reporter,
			consoleEvent(
				4,
				framework.EventStepResumed,
				framework.StateRunning,
				"check",
				"",
				"Check",
			),
		)

		wait.Sequence = 5
		wait.Observation.Message = "Expired observation"
		wait.Observation.Deadline = wait.Timestamp.Add(-time.Second)

		deliverEvents(t, reporter, wait)

		if !strings.Contains(
			output.String(),
			"deadline=2029-12-31T23:59:59Z",
		) {
			t.Fatal("declared expired deadline was modified")
		}
	})

	t.Run("caller owned output", func(t *testing.T) {
		writer := &ownedConsoleWriter{}

		reporter := newBoundaryReporter(t, writer)

		deliverEvents(
			t,
			reporter,
			runStartedEvent(),
			consoleEvent(
				2,
				framework.EventRunCompleted,
				framework.StatePassed,
				"",
				"",
				"Example acceptance",
			),
		)

		if writer.closed {
			t.Fatal("console reporter closed caller owned output")
		}

		if _, err := writer.WriteString("caller controlled output\n"); err != nil {
			t.Fatal(err)
		}

		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}

		if !writer.closed {
			t.Fatal("caller lost output resource ownership")
		}
	})

	t.Run("independent concurrent reporters", func(t *testing.T) {
		for index := range 2 {
			t.Run(fmt.Sprintf("execution-%d", index), func(t *testing.T) {
				t.Parallel()

				var output bytes.Buffer

				reporter := newBoundaryReporter(t, &output)

				result := framework.Run(
					t.Context(),
					framework.Plan{
						ID:    "independent",
						Title: "Independent run",
						Steps: []framework.Step{
							{
								ID:         "optional",
								Title:      "Optional check",
								SkipReason: "Not applicable",
							},
						},
					},
					framework.Config{
						Reporter:        reporter.Report,
						ReportingBudget: time.Minute,
					},
				)

				if result.State != framework.StatePassed ||
					result.Err() != nil {
					t.Fatal("independent console execution failed")
				}

				if strings.Count(output.String(), "\n") != 3 {
					t.Fatal("independent console output was corrupted")
				}
			})
		}
	})
}
