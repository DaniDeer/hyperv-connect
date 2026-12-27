//go:build linux

package operator

import (
	"errors"
	"os"
	"testing"
)

func TestLinuxNativeOutputUnsupportedCharacterDevice(t *testing.T) {
	file, err := os.OpenFile("/dev/null", os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = file.Close()
	})

	output, err := NewNativeOutput(file)

	if output != nil ||
		!errors.Is(err, ErrNativeOutputUnavailable) {
		t.Fatalf("unsupported output character device = %v", err)
	}
}
