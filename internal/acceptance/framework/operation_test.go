package framework_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/framework"
)

type checkContextKey struct{}

func TestCheckOperation(t *testing.T) {
	t.Parallel()

	calls := 0

	adapted := framework.Check(func(context.Context) error {
		calls++
		return nil
	})

	if calls != 0 {
		t.Fatal("check executed during adaptation")
	}

	if adapted == nil {
		t.Fatal("valid check produced a nil operation")
	}

	if err := adapted(context.Background(), nil); err != nil {
		t.Fatalf("successful check returned failure: %v", err)
	}

	if calls != 1 {
		t.Fatalf("expected one check invocation, got %d", calls)
	}

	if err := adapted(context.Background(), nil); err != nil {
		t.Fatalf("repeated check returned failure: %v", err)
	}

	if calls != 2 {
		t.Fatalf("expected two check invocations, got %d", calls)
	}
}

func TestCheckContext(t *testing.T) {
	t.Parallel()

	ctx := context.WithValue(
		context.Background(),
		checkContextKey{},
		"example",
	)

	var received context.Context

	adapted := framework.Check(func(actual context.Context) error {
		received = actual
		return nil
	})

	if adapted == nil {
		t.Fatal("valid check produced a nil operation")
	}

	if err := adapted(ctx, nil); err != nil {
		t.Fatalf("check returned failure: %v", err)
	}

	if received != ctx {
		t.Fatal("adapter replaced the supplied context")
	}

	if received.Value(checkContextKey{}) != "example" {
		t.Fatal("adapter lost context value")
	}
}

func TestCheckError(t *testing.T) {
	t.Parallel()

	cause := errors.New("original check failure")
	wrapped := fmt.Errorf("technical check: %w", cause)

	adapted := framework.Check(func(context.Context) error {
		return wrapped
	})

	if adapted == nil {
		t.Fatal("valid check produced a nil operation")
	}

	actual := adapted(context.Background(), nil)

	if !errors.Is(actual, cause) {
		t.Fatal("original error cause not preserved")
	}

	if actual != wrapped { //nolint:errorlint // Verify unchanged error identity.
		t.Fatal("adapter replaced the original returned error")
	}
}

func TestCheckPlanIntegration(t *testing.T) {
	t.Parallel()

	calls := 0

	verify := func(context.Context) error {
		calls++
		return nil
	}

	value := framework.Plan{
		ID:    "transparent-check",
		Title: "Transparent check integration",
		Steps: []framework.Step{
			{
				ID:        "verify",
				Title:     "Verify technical requirement",
				Operation: framework.Check(verify),
			},
		},
	}

	if err := value.Validate(); err != nil {
		t.Fatalf("adapted operation rejected by plan: %v", err)
	}

	if calls != 0 {
		t.Fatal("plan validation executed the adapted check")
	}

	if err := value.Steps[0].Operation(
		context.Background(),
		nil,
	); err != nil {
		t.Fatalf("adapted operation returned failure: %v", err)
	}

	if calls != 1 {
		t.Fatalf("unexpected check invocation count: %d", calls)
	}
}

func TestCheckControls(t *testing.T) {
	t.Parallel()

	if framework.Check(nil) != nil {
		t.Fatal("nil check produced an executable operation")
	}

	value := framework.Plan{
		ID:    "invalid-check",
		Title: "Invalid check integration",
		Steps: []framework.Step{
			{
				ID:        "missing",
				Title:     "Missing check",
				Operation: framework.Check(nil),
			},
		},
	}

	if err := value.Validate(); !errors.Is(
		err,
		framework.ErrInvalidPlan,
	) {
		t.Fatalf("nil adapted check accepted: %v", err)
	}
}
