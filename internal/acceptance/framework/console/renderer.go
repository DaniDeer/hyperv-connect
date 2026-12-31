package console

import (
	"fmt"
	"strings"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/framework"
)

// renderEvent produces one complete diagnostic output line.
// Presentation text is quoted to preserve the line boundary.
func renderEvent(event framework.Event, depth int) string {
	line := renderSubject(event, depth)

	switch event.Kind {
	case framework.EventRunStarted,
		framework.EventStepStarted,
		framework.EventFinalizationStarted:
	default:
		line += " elapsed=" + event.Elapsed.String()
	}

	if event.Kind == framework.EventStepWaiting {
		line += fmt.Sprintf(
			" message=%q",
			event.Observation.Message,
		)

		if !event.Observation.Deadline.IsZero() {
			line += " deadline=" +
				event.Observation.Deadline.UTC().Format(time.RFC3339Nano)
		}
	}

	if event.SkipReason != "" {
		line += fmt.Sprintf(" reason=%q", event.SkipReason)
	}

	if event.Failure != framework.FailureNone {
		line += " failure=" + string(event.Failure)
	}

	return line + "\n"
}

func renderSubject(event framework.Event, depth int) string {
	label := renderLabel(event)

	switch event.Kind {
	case framework.EventRunStarted,
		framework.EventRunCompleted:
		return fmt.Sprintf(
			"RUN %s plan=%s execution=%s title=%q",
			label,
			event.PlanID,
			event.ExecutionID,
			event.Title,
		)

	case framework.EventFinalizationStarted,
		framework.EventFinalizationCompleted:
		return fmt.Sprintf(
			"FINALIZATION %s title=%q",
			label,
			event.Title,
		)

	default:
		return fmt.Sprintf(
			"%sSTEP %s id=%s title=%q",
			strings.Repeat("  ", depth),
			label,
			event.StepID,
			event.Title,
		)
	}
}

func renderLabel(event framework.Event) string {
	switch event.Kind {
	case framework.EventRunStarted,
		framework.EventStepStarted,
		framework.EventFinalizationStarted:
		return "STARTED"

	case framework.EventStepResumed:
		return "RESUMED"

	default:
		return strings.ToUpper(string(event.State))
	}
}
