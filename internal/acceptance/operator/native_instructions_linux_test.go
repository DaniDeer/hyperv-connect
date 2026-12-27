//go:build linux

package operator

import (
	"context"
	"io"
	"os"
	"testing"
	"time"
)

func TestNativeInstructionOutputRealPipe(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		if err := reader.Close(); err != nil {
			t.Errorf("close test pipe reader: %v", err)
		}
	}()

	defer func() {
		if err := writer.Close(); err != nil {
			t.Errorf("close test pipe writer: %v", err)
		}
	}()

	output, err := NewNativeInstructionOutput(writer)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	const want = "Start guest acceptance now.\n"

	if err := output(ctx, nil, want); err != nil {
		t.Fatal(err)
	}

	if err := reader.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	data := make([]byte, len(want))

	if _, err := io.ReadFull(reader, data); err != nil {
		t.Fatal(err)
	}

	if string(data) != want {
		t.Fatalf("instruction output = %q", data)
	}

	if _, err := writer.Stat(); err != nil {
		t.Fatal("instruction adapter closed borrowed output")
	}
}
