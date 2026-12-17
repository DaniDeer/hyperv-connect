package testutil

import (
	"errors"
	"io"
	"log/slog"
	"math"
	"net"
	"os"
	"testing"
)

// CloseResource closes a test-owned resource.
//
// Already closed resources are expected in cancellation and
// concurrent cleanup tests. Other close failures fail the test.
func CloseResource(t testing.TB, resource io.Closer) {
	t.Helper()

	err := resource.Close()

	if err != nil &&
		!errors.Is(err, net.ErrClosed) &&
		!errors.Is(err, os.ErrClosed) {
		t.Errorf("close test resource: %v", err)
	}
}

// NewEnabledDiscardLogger creates an output-free test logger
// that retains normal Info-level admission semantics.
//
// Unlike slog.DiscardHandler, this permits tests to exercise
// audit rate limiting and enabled-level observability paths.
func NewEnabledDiscardLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil)) //nolint:sloglint // Preserve enabled-level test semantics.
}

// CheckedInt64 converts a test counter without truncation.
func CheckedInt64(t testing.TB, value uint64) int64 {
	t.Helper()

	if value > math.MaxInt64 {
		t.Errorf("test value exceeds int64: %d", value)
		return 0
	}

	return int64(value)
}

// CheckedUint64 converts a nonnegative test value.
func CheckedUint64(t testing.TB, value int) uint64 {
	t.Helper()

	if value < 0 {
		t.Errorf("negative unsigned test value: %d", value)
		return 0
	}

	return uint64(value)
}

// CheckedUint16 converts a test value to a bounded protocol field.
func CheckedUint16(t testing.TB, value int) uint16 {
	t.Helper()

	if value < 0 || value > math.MaxUint16 {
		t.Errorf("test value exceeds uint16 range: %d", value)
		return 0
	}

	return uint16(value)
}

// CheckedByte converts a test value to a single byte.
func CheckedByte(t testing.TB, value int) byte {
	t.Helper()

	if value < 0 || value > math.MaxUint8 {
		t.Errorf("test value exceeds byte range: %d", value)
		return 0
	}

	return byte(value)
}
