package lifecycle

import (
	"context"
	"fmt"
)

// ShutdownStep represents one ordered resource cleanup operation.
type ShutdownStep struct {
	Name string
	Run  func(context.Context) error
}

// Shutdown executes cleanup steps sequentially within a shared
// context deadline.
//
// Subsequent steps are not started after a step failure or
// context cancellation.
//
// A step that ignores context cancellation may remain active
// after Shutdown returns. The caller must treat failed cleanup
// as fatal and must not reuse the affected runtime.
func Shutdown(
	ctx context.Context,
	steps ...ShutdownStep,
) error {
	for _, step := range steps {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf(
				"shutdown before %q: %w",
				step.Name,
				err,
			)
		}

		done := make(chan error, 1)

		go func() {
			done <- step.Run(ctx)
		}()

		select {
		case err := <-done:
			if contextErr := ctx.Err(); contextErr != nil {
				return fmt.Errorf(
					"shutdown step %q: %w",
					step.Name,
					contextErr,
				)
			}

			if err != nil {
				return fmt.Errorf(
					"shutdown step %q: %w",
					step.Name,
					err,
				)
			}

		case <-ctx.Done():
			return fmt.Errorf(
				"shutdown step %q: %w",
				step.Name,
				ctx.Err(),
			)
		}
	}

	return ctx.Err()
}
