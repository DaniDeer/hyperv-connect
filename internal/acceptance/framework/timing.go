package framework

import "time"

// executionClock provides the framework-owned time acquisition boundary.
type executionClock interface {
	Now() time.Time
}

// systemClock supplies the native monotonic-capable Go time source.
type systemClock struct{}

func (systemClock) Now() time.Time {
	return time.Now()
}

// elapsedSince measures elapsed execution time without modifying the
// execution context. Negative clock differences are normalized to zero.
func elapsedSince(clock executionClock, started time.Time) time.Duration {
	return max(0, clock.Now().Sub(started))
}
