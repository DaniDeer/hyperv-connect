package framework

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

type callerOwnedReporter struct {
	events []Event
	closed bool
}

func (r *callerOwnedReporter) Report(
	_ context.Context,
	event Event,
) error {
	r.events = append(r.events, event)

	return nil
}

func (r *callerOwnedReporter) Close() error {
	r.closed = true

	return nil
}

func TestReporterBoundary(t *testing.T) {
	t.Parallel()

	t.Run("cooperative reporting deadline", func(t *testing.T) {
		reportFailure := errors.New("reporting deadline reached")

		calls := 0

		plan := sequencePlan(
			sequenceCheck(
				"check",
				func(context.Context) error {
					calls++

					return nil
				},
			),
		)

		result := Run(
			t.Context(),
			plan,
			Config{
				ReportingBudget: time.Nanosecond,
				Reporter: func(
					ctx context.Context,
					_ Event,
				) error {
					<-ctx.Done()

					return errors.Join(reportFailure, ctx.Err())
				},
			},
		)

		if result.State != StateFailed ||
			!errors.Is(result.ReporterError, reportFailure) ||
			!errors.Is(result.ReporterError, context.DeadlineExceeded) {
			t.Fatal("reporting deadline failure was not preserved")
		}

		if result.ExecutionError != nil || calls != 1 {
			t.Fatal("reporting deadline interrupted technical operation")
		}

		requireSequenceStates(t, result.Steps, "check:passed")
	})

	t.Run("nil return after reporting deadline", func(t *testing.T) {
		plan := sequencePlan(
			sequenceSkip("optional"),
		)

		calls := 0

		result := Run(
			t.Context(),
			plan,
			Config{
				ReportingBudget: time.Nanosecond,
				Reporter: func(
					ctx context.Context,
					_ Event,
				) error {
					calls++

					<-ctx.Done()

					return nil
				},
			},
		)

		if result.State != StateFailed ||
			!errors.Is(result.ReporterError, context.DeadlineExceeded) ||
			result.ExecutionError != nil ||
			calls != 3 {
			t.Fatal("expired reporter incorrectly succeeded")
		}
	})

	t.Run("active reporter cancellation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var events []Event

		calls := 0
		finalizations := 0

		plan := sequencePlan(
			sequenceCheck(
				"check",
				func(context.Context) error {
					calls++

					return nil
				},
			),
		)

		plan.Finalize = func(cleanup context.Context) error {
			finalizations++

			return cleanup.Err()
		}

		result := Run(
			ctx,
			plan,
			Config{
				ReportingBudget:    time.Minute,
				FinalizationBudget: time.Minute,
				Reporter: func(
					reportContext context.Context,
					event Event,
				) error {
					events = append(events, event)

					if event.Kind == EventStepStarted {
						cancel()

						<-reportContext.Done()

						return reportContext.Err()
					}

					return reportContext.Err()
				},
			},
		)

		if result.State != StateFailed ||
			!errors.Is(result.ReporterError, context.Canceled) ||
			!errors.Is(result.ExecutionError, context.Canceled) ||
			result.FinalizationError != nil ||
			calls != 0 ||
			finalizations != 1 {
			t.Fatalf("active reporter cancellation failed: %v", result.Err())
		}

		requireSequenceStates(t, result.Steps, "check:cancelled")

		if len(events) != 6 {
			t.Fatalf("unexpected event count: %d", len(events))
		}

		terminal := events[len(events)-1]

		if terminal.Kind != EventRunCompleted ||
			terminal.State != StateFailed ||
			terminal.Failure != FailureReporting {
			t.Fatal("mandatory reporter cancellation was not classified")
		}
	})

	t.Run("already cancelled execution", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		var events []EventKind

		plan := sequencePlan(
			sequenceCheck(
				"check",
				func(context.Context) error {
					t.Error("cancelled operation executed")

					return nil
				},
			),
		)

		result := Run(
			ctx,
			plan,
			Config{
				ReportingBudget: time.Minute,
				Reporter: func(
					reportContext context.Context,
					event Event,
				) error {
					events = append(events, event.Kind)

					return reportContext.Err()
				},
			},
		)

		if result.State != StateCancelled ||
			result.ReporterError != nil ||
			!errors.Is(result.ExecutionError, context.Canceled) {
			t.Fatal("cancelled execution prevented completion reporting")
		}

		expected := []EventKind{
			EventRunStarted,
			EventStepCompleted,
			EventRunCompleted,
		}

		if !slices.Equal(events, expected) {
			t.Fatal("incomplete pre-cancelled reporting lifecycle")
		}
	})

	t.Run("independent reporting deadline scope", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(
			t.Context(),
			time.Minute,
		)
		defer cancel()

		parentDeadline, exists := ctx.Deadline()
		if !exists {
			t.Fatal("missing parent context deadline")
		}

		activeEvents := 0
		independentEvents := 0

		plan := sequencePlan(
			sequenceCheck(
				"check",
				func(operationContext context.Context) error {
					deadline, exists := operationContext.Deadline()

					if !exists || !deadline.Equal(parentDeadline) {
						t.Error("reporting changed operation deadline")
					}

					return nil
				},
			),
		)

		result := Run(
			ctx,
			plan,
			Config{
				ReportingBudget: time.Hour,
				Reporter: func(
					reportContext context.Context,
					event Event,
				) error {
					deadline, exists := reportContext.Deadline()

					if !exists {
						t.Error("reporting deadline missing")

						return nil
					}

					if event.Kind == EventStepStarted {
						activeEvents++

						if !deadline.Equal(parentDeadline) {
							t.Error("active event lost parent deadline")
						}
					} else {
						independentEvents++

						if !deadline.After(parentDeadline) {
							t.Error("completion event inherited parent deadline")
						}
					}

					return nil
				},
			},
		)

		if result.State != StatePassed ||
			result.Err() != nil ||
			activeEvents != 1 ||
			independentEvents != 3 {
			t.Fatal("unexpected reporting deadline scope")
		}
	})

	t.Run("terminal callback failure", func(t *testing.T) {
		failure := errors.New("terminal reporter failure")

		terminalCalls := 0

		result := Run(
			t.Context(),
			sequencePlan(
				sequenceSkip("optional"),
			),
			Config{
				ReportingBudget: time.Minute,
				Reporter: func(
					_ context.Context,
					event Event,
				) error {
					if event.Kind == EventRunCompleted {
						terminalCalls++

						return failure
					}

					return nil
				},
			},
		)

		if result.State != StateFailed ||
			!errors.Is(result.ReporterError, failure) ||
			result.ExecutionError != nil ||
			terminalCalls != 1 {
			t.Fatal("terminal reporter failure was not isolated")
		}
	})

	t.Run("caller owned reporter remains reusable", func(t *testing.T) {
		reporter := &callerOwnedReporter{}

		config := Config{
			ReportingBudget: time.Minute,
			Reporter:        reporter.Report,
		}

		plan := sequencePlan(
			sequenceSkip("optional"),
		)

		for range 2 {
			result := Run(t.Context(), plan, config)

			if result.State != StatePassed || result.Err() != nil {
				t.Fatal("caller owned reporter could not be reused")
			}

			if reporter.closed {
				t.Fatal("framework closed caller owned reporter")
			}
		}

		if len(reporter.events) != 6 {
			t.Fatal("incomplete reporter reuse evidence")
		}

		if reporter.events[0].ExecutionID ==
			reporter.events[3].ExecutionID {
			t.Fatal("reused reporter shared execution identity")
		}

		if err := reporter.Close(); err != nil {
			t.Fatal(err)
		}

		if !reporter.closed {
			t.Fatal("caller retained no reporter resource ownership")
		}
	})

	t.Run("concurrent independent executions", func(t *testing.T) {
		type outcome struct {
			result RunResult
			events []Event
		}

		results := make(chan outcome, 2)
		start := make(chan struct{})

		plan := sequencePlan(
			sequenceSkip("optional"),
		)

		for range 2 {
			go func() {
				<-start

				var events []Event

				result := Run(
					t.Context(),
					plan,
					Config{
						ReportingBudget: time.Minute,
						Reporter: func(
							_ context.Context,
							event Event,
						) error {
							events = append(events, event)

							return nil
						},
					},
				)

				results <- outcome{
					result: result,
					events: events,
				}
			}()
		}

		close(start)

		identities := make(map[string]struct{})

		for range 2 {
			observed := <-results

			if observed.result.State != StatePassed ||
				observed.result.Err() != nil {
				t.Fatal("concurrent reporter execution failed")
			}

			if len(observed.events) != 3 {
				t.Fatal("incomplete independent event stream")
			}

			identity := observed.events[0].ExecutionID

			for index, event := range observed.events {
				if event.ExecutionID != identity ||
					event.Sequence != uint64(index+1) {
					t.Fatal("concurrent event stream identity corrupted")
				}

				if err := event.Validate(); err != nil {
					t.Fatal(err)
				}
			}

			identities[identity] = struct{}{}
		}

		if len(identities) != 2 {
			t.Fatal("concurrent executions shared publisher state")
		}
	})

	t.Run("serialized public progress callbacks", func(t *testing.T) {
		var events []EventKind
		var retained Progress

		waiting := make(chan struct{})
		release := make(chan struct{})

		plan := sequencePlan(
			Step{
				ID:    "progress",
				Title: "Concurrent progress",
				Operation: func(
					_ context.Context,
					progress Progress,
				) error {
					retained = progress

					waitDone := make(chan error, 1)

					go func() {
						waitDone <- progress.Wait(
							WaitObservation{
								Message: "Waiting",
							},
						)
					}()

					select {
					case <-waiting:
					case err := <-waitDone:
						return errors.Join(
							errors.New("missing synchronous wait event"),
							err,
						)
					}

					resumeStarted := make(chan struct{})
					resumeDone := make(chan error, 1)

					go func() {
						close(resumeStarted)

						resumeDone <- progress.Resume()
					}()

					<-resumeStarted

					close(release)

					return errors.Join(
						<-waitDone,
						<-resumeDone,
					)
				},
			},
		)

		result := Run(
			t.Context(),
			plan,
			Config{
				ReportingBudget: time.Minute,
				Reporter: func(
					_ context.Context,
					event Event,
				) error {
					if event.Kind == EventStepWaiting {
						close(waiting)
						<-release
					}

					events = append(events, event.Kind)

					return nil
				},
			},
		)

		if result.State != StatePassed || result.Err() != nil {
			t.Fatalf("serialized public reporting failed: %v", result.Err())
		}

		expected := []EventKind{
			EventRunStarted,
			EventStepStarted,
			EventStepWaiting,
			EventStepResumed,
			EventStepCompleted,
			EventRunCompleted,
		}

		if !slices.Equal(events, expected) {
			t.Fatalf("invalid public progress event ordering: %v", events)
		}

		if err := retained.Resume(); !errors.Is(err, ErrProgressClosed) {
			t.Fatal("completed progress remained active")
		}

		if !slices.Equal(events, expected) {
			t.Fatal("closed progress invoked public reporter")
		}
	})
}
