//go:build linux

package operator

import (
	"context"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
	"golang.org/x/sys/unix"
)

func nativeInputPipe(t *testing.T) (*os.File, *os.File) {
	t.Helper()

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = reader.Close()
		_ = writer.Close()
	})

	return reader, writer
}

func nativeInputFlags(t *testing.T, file *os.File) int {
	t.Helper()

	raw, err := file.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}

	var flags int
	var flagErr error

	err = raw.Control(func(fd uintptr) {
		flags, flagErr = unix.FcntlInt(fd, unix.F_GETFL, 0)
	})

	if err != nil || flagErr != nil {
		t.Fatalf("observe source flags: %v, %v", err, flagErr)
	}

	return flags
}

func TestLinuxNativeInputSuccessiveReceipts(t *testing.T) {
	reader, writer := nativeInputPipe(t)

	flags := nativeInputFlags(t, reader)

	input, err := NewNativeInput(reader)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	expected := receipt.Receipt{
		Kind:  receipt.ShutdownAuthorized,
		RunID: "0123456789abcdef0123456789abcdef",
	}

	line, err := receipt.Encode(expected)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := writer.WriteString(
		line + "\r\n" + line + "\n",
	); err != nil {
		t.Fatal(err)
	}

	for index := range 2 {
		actual, err := ReadReceipt(ctx, nil, input)

		if err != nil || actual != expected {
			t.Fatalf(
				"receipt %d = %+v, %v",
				index,
				actual,
				err,
			)
		}
	}

	if actual := nativeInputFlags(t, reader); actual != flags {
		t.Fatalf("source flags changed: %d -> %d", flags, actual)
	}
}

func TestLinuxNativeInputDeadline(t *testing.T) {
	reader, writer := nativeInputPipe(t)

	flags := nativeInputFlags(t, reader)

	input, err := NewNativeInput(reader)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(
		t.Context(),
		4*nativeInputPollInterval,
	)
	defer cancel()

	_, err = input(ctx, nil)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("empty source deadline = %v", err)
	}

	if actual := nativeInputFlags(t, reader); actual != flags {
		t.Fatalf("source flags changed: %d -> %d", flags, actual)
	}

	// A cancelled observation must neither close the source nor leave
	// an abandoned reader capable of consuming subsequent input.
	if _, err := writer.WriteString("H"); err != nil {
		t.Fatal(err)
	}

	next, nextCancel := context.WithTimeout(
		t.Context(),
		time.Second,
	)
	defer nextCancel()

	value, err := input(next, nil)

	if err != nil || value != 'H' {
		t.Fatalf("subsequent observation = %q, %v", value, err)
	}
}

func TestLinuxNativeInputProcessExit(t *testing.T) {
	reader, _ := nativeInputPipe(t)

	input, err := NewNativeInput(reader)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	done := make(chan struct{})

	timer := time.AfterFunc(nativeInputPollInterval, func() {
		close(done)
	})
	defer timer.Stop()

	_, err = input(ctx, done)

	if !errors.Is(err, ErrObservedProcessExited) {
		t.Fatalf("pending source process exit = %v", err)
	}
}

func TestLinuxNativeInputCancellation(t *testing.T) {
	reader, _ := nativeInputPipe(t)

	input, err := NewNativeInput(reader)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	timer := time.AfterFunc(nativeInputPollInterval, cancel)
	defer timer.Stop()

	_, err = input(ctx, nil)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("pending source cancellation = %v", err)
	}
}

func TestLinuxNativeInputEOF(t *testing.T) {
	reader, writer := nativeInputPipe(t)

	input, err := NewNativeInput(reader)
	if err != nil {
		t.Fatal(err)
	}

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	_, err = input(ctx, nil)

	if !errors.Is(err, io.EOF) {
		t.Fatalf("native input EOF = %v", err)
	}
}

func TestLinuxNativeInputBlockingDescriptor(t *testing.T) {
	reader, writer := nativeInputPipe(t)

	raw, err := reader.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}

	var flagErr error

	if err := raw.Control(func(fd uintptr) {
		flags, err := unix.FcntlInt(fd, unix.F_GETFL, 0)
		if err != nil {
			flagErr = err
			return
		}

		_, flagErr = unix.FcntlInt(
			fd,
			unix.F_SETFL,
			flags&^unix.O_NONBLOCK,
		)
	}); err != nil || flagErr != nil {
		t.Fatalf("prepare blocking source: %v, %v", err, flagErr)
	}

	flags := nativeInputFlags(t, reader)

	if flags&unix.O_NONBLOCK != 0 {
		t.Fatal("source is not blocking")
	}

	input, err := NewNativeInput(reader)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(
		t.Context(),
		3*nativeInputPollInterval,
	)
	defer cancel()

	_, err = input(ctx, nil)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("blocking source deadline = %v", err)
	}

	if actual := nativeInputFlags(t, reader); actual != flags {
		t.Fatalf("source flags changed: %d -> %d", flags, actual)
	}

	if _, err := writer.WriteString("H"); err != nil {
		t.Fatal(err)
	}

	next, nextCancel := context.WithTimeout(
		t.Context(),
		time.Second,
	)
	defer nextCancel()

	value, err := input(next, nil)

	if err != nil || value != 'H' {
		t.Fatalf("blocking source input = %q, %v", value, err)
	}

	if actual := nativeInputFlags(t, reader); actual != flags {
		t.Fatalf("source flags changed: %d -> %d", flags, actual)
	}
}
