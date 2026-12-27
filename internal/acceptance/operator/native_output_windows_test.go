//go:build windows

package operator

import (
	"errors"
	"os"
	"testing"
)

func TestWindowsNativeOutputRedirectedPipe(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = reader.Close()
		_ = writer.Close()
	})

	output, err := NewNativeOutput(writer)

	if output != nil ||
		!errors.Is(err, ErrNativeOutputUnavailable) {
		t.Fatalf("redirected console output = %v", err)
	}
}
