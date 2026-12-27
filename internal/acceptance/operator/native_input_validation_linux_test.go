//go:build linux

package operator

import (
	"errors"
	"os"
	"testing"
)

func TestLinuxNativeInputUnsupportedCharacterDevice(t *testing.T) {
	file, err := os.Open("/dev/null")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = file.Close()
	})

	input, err := NewNativeInput(file)

	if input != nil ||
		!errors.Is(err, ErrNativeInputUnavailable) {
		t.Fatalf("unsupported character device = %v", err)
	}
}

func TestLinuxNativeInputWriteOnlyPipe(t *testing.T) {
	_, writer := nativeInputPipe(t)

	input, err := NewNativeInput(writer)

	if input != nil ||
		!errors.Is(err, ErrNativeInputUnavailable) {
		t.Fatalf("write-only pipe input = %v", err)
	}
}
