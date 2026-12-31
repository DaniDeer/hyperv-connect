package framework

import "context"

// Check adapts a framework-independent check to an acceptance operation.
// A nil check produces a nil operation.
func Check(check func(context.Context) error) Operation {
	if check == nil {
		return nil
	}

	return func(ctx context.Context, _ Progress) error {
		return check(ctx)
	}
}
