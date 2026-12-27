//go:build windows

package operator

import (
	"errors"
	"os"
	"testing"
	"unsafe"
)

func TestWindowsNativeInputRecordLayout(t *testing.T) {
	var record consoleInputRecord

	if unsafe.Sizeof(record) != 20 {
		t.Fatalf(
			"INPUT_RECORD size = %d",
			unsafe.Sizeof(record),
		)
	}

	if unsafe.Offsetof(record.eventType) != 0 ||
		unsafe.Offsetof(record.keyDown) != 4 ||
		unsafe.Offsetof(record.repeat) != 8 ||
		unsafe.Offsetof(record.character) != 14 {
		t.Fatal("unexpected native console input record layout")
	}
}

func TestWindowsNativeInputRedirectedPipe(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = reader.Close()
		_ = writer.Close()
	})

	input, err := NewNativeInput(reader)

	if input != nil ||
		!errors.Is(err, ErrNativeInputUnavailable) {
		t.Fatalf("redirected console input = %v", err)
	}
}
