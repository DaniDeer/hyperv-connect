// Package framework provides generic declarative acceptance execution.
package framework

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxIdentityLength = 64
	maxTitleLength    = 256
	maxReasonLength   = 512
	maxPlanDepth      = 16
	maxPlanSteps      = 1024
)

// ErrInvalidPlan identifies an invalid acceptance plan.
var ErrInvalidPlan = errors.New("invalid acceptance plan")

// WaitObservation describes an operation's current wait condition.
type WaitObservation struct {
	Message  string
	Deadline time.Time
}

// Progress provides execution-scoped operation observations.
type Progress interface {
	Wait(WaitObservation) error
	Resume() error
}

// Operation executes an acceptance step.
type Operation func(context.Context, Progress) error

// Finalizer completes scenario-owned resource finalization.
type Finalizer func(context.Context) error

// Plan declares an ordered acceptance scenario.
type Plan struct {
	ID       string
	Title    string
	Steps    []Step
	Finalize Finalizer
}

// Step declares an operation, group, or explicitly skipped step.
type Step struct {
	ID         string
	Title      string
	Operation  Operation
	Children   []Step
	SkipReason string
}

// Validate checks a complete plan without executing its operations.
func (p Plan) Validate() error {
	if !validIdentity(p.ID) {
		return invalidPlan("invalid plan identity")
	}

	if !validText(p.Title, maxTitleLength) {
		return invalidPlan("invalid plan title")
	}

	validator := planValidator{
		seen:      make(map[string]struct{}),
		remaining: maxPlanSteps,
	}

	return validator.validateSteps(p.Steps, 1)
}

type planValidator struct {
	seen      map[string]struct{}
	remaining int
}

func (v *planValidator) validateSteps(steps []Step, depth int) error {
	if depth > maxPlanDepth {
		return invalidPlan("maximum step nesting depth exceeded")
	}

	if len(steps) == 0 {
		return invalidPlan("empty step sequence")
	}

	if len(steps) > v.remaining {
		return invalidPlan("maximum step count exceeded")
	}

	for index := range steps {
		if v.remaining == 0 {
			return invalidPlan("maximum step count exceeded")
		}

		v.remaining--

		if err := v.validateStep(steps[index], depth); err != nil {
			return fmt.Errorf("step %d: %w", index+1, err)
		}
	}

	return nil
}

func (v *planValidator) validateStep(step Step, depth int) error {
	if !validIdentity(step.ID) {
		return invalidPlan("invalid step identity")
	}

	if _, exists := v.seen[step.ID]; exists {
		return invalidPlan("duplicate step identity or cyclic structure")
	}

	v.seen[step.ID] = struct{}{}

	if !validText(step.Title, maxTitleLength) {
		return invalidPlan("invalid step title")
	}

	operation := step.Operation != nil
	group := step.Children != nil
	skipped := step.SkipReason != ""

	switch {
	case skipped:
		if operation || group {
			return invalidPlan("skipped step contains executable content")
		}

		if !validText(step.SkipReason, maxReasonLength) {
			return invalidPlan("invalid skip reason")
		}

		return nil

	case group:
		if operation {
			return invalidPlan("group contains an operation")
		}

		return v.validateSteps(step.Children, depth+1)

	case operation:
		return nil

	default:
		return invalidPlan("missing step operation")
	}
}

func validIdentity(value string) bool {
	if len(value) == 0 || len(value) > maxIdentityLength {
		return false
	}

	if !lowercaseLetter(value[0]) {
		return false
	}

	for index := 1; index < len(value); index++ {
		character := value[index]

		if lowercaseLetter(character) || digit(character) {
			continue
		}

		if character == '-' &&
			value[index-1] != '-' &&
			index < len(value)-1 {
			continue
		}

		return false
	}

	return true
}

func lowercaseLetter(character byte) bool {
	return character >= 'a' && character <= 'z'
}

func digit(character byte) bool {
	return character >= '0' && character <= '9'
}

func validText(value string, limit int) bool {
	if len(value) == 0 ||
		len(value) > limit ||
		!utf8.ValidString(value) ||
		strings.TrimSpace(value) == "" {
		return false
	}

	for _, character := range value {
		if unicode.IsControl(character) || unicode.Is(unicode.Cf, character) {
			return false
		}
	}

	return true
}

func invalidPlan(reason string) error {
	return fmt.Errorf("%w: %s", ErrInvalidPlan, reason)
}
