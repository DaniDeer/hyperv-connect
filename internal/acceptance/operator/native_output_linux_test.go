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

func TestLinuxNativeOutputReceipt(t *testing.T) {
	reader, writer := nativeInputPipe(t)

	flags := nativeInputFlags(t, writer)

	output, err := NewNativeOutput(writer)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	value := receipt.Receipt{
		Kind:  receipt.ShutdownAuthorized,
		RunID: "0123456789abcdef0123456789abcdef",
	}

	if err := WriteReceipt(ctx, nil, output, value); err != nil {
		t.Fatal(err)
	}

	if err := reader.SetReadDeadline(
		time.Now().Add(time.Second),
	); err != nil {
		t.Fatal(err)
	}

	var buffer [len(nativeOutputTestLine)]byte

	if _, err := io.ReadFull(reader, buffer[:]); err != nil {
		t.Fatal(err)
	}

	if string(buffer[:]) != nativeOutputTestLine {
		t.Fatalf("native output = %q", buffer)
	}

	if actual := nativeInputFlags(t, writer); actual != flags {
		t.Fatalf("output flags changed: %d -> %d", flags, actual)
	}
}

func fillNativeOutputPipe(t *testing.T, writer *os.File) int {
	t.Helper()

	if err := writer.SetWriteDeadline(
		time.Now().Add(50 * time.Millisecond),
	); err != nil {
		t.Fatal(err)
	}

	defer func() {
		if err := writer.SetWriteDeadline(time.Time{}); err != nil {
			t.Error(err)
		}
	}()

	var buffer [4096]byte

	total := 0

	for range 1024 {
		count, err := writer.Write(buffer[:])
		total += count

		if errors.Is(err, os.ErrDeadlineExceeded) {
			return total
		}

		if err != nil {
			t.Fatal(err)
		}
	}

	t.Fatal("failed to saturate native output pipe")

	return 0
}

func TestLinuxNativeOutputSaturatedPipe(t *testing.T) {
	reader, writer := nativeInputPipe(t)

	filled := fillNativeOutputPipe(t, writer)

	if filled == 0 {
		t.Fatal("native output pipe was not populated")
	}

	flags := nativeInputFlags(t, writer)

	output, err := NewNativeOutput(writer)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(
		t.Context(),
		3*nativeInputPollInterval,
	)
	defer cancel()

	err = output(ctx, nil, nativeOutputTestLine)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("saturated output deadline = %v", err)
	}

	if actual := nativeInputFlags(t, writer); actual != flags {
		t.Fatalf("output flags changed: %d -> %d", flags, actual)
	}

	if err := reader.SetReadDeadline(
		time.Now().Add(time.Second),
	); err != nil {
		t.Fatal(err)
	}

	if _, err := io.CopyN(
		io.Discard,
		reader,
		int64(filled),
	); err != nil {
		t.Fatal(err)
	}

	next, nextCancel := context.WithTimeout(
		t.Context(),
		time.Second,
	)
	defer nextCancel()

	if err := output(next, nil, nativeOutputTestLine); err != nil {
		t.Fatalf("subsequent native output = %v", err)
	}

	var buffer [len(nativeOutputTestLine)]byte

	if _, err := io.ReadFull(reader, buffer[:]); err != nil {
		t.Fatal(err)
	}

	if string(buffer[:]) != nativeOutputTestLine {
		t.Fatalf("subsequent output = %q", buffer)
	}
}

func TestLinuxNativeOutputBlockingDescriptor(t *testing.T) {
	reader, writer := nativeInputPipe(t)

	filled := fillNativeOutputPipe(t, writer)
	if filled == 0 {
		t.Fatal("native output pipe was not populated")
	}

	raw, err := writer.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}

	var flagErr error

	err = raw.Control(func(fd uintptr) {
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
	})

	if err != nil || flagErr != nil {
		t.Fatalf("prepare blocking output: %v, %v", err, flagErr)
	}

	flags := nativeInputFlags(t, writer)

	if flags&unix.O_NONBLOCK != 0 {
		t.Fatal("output descriptor is not blocking")
	}

	output, err := NewNativeOutput(writer)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(
		t.Context(),
		3*nativeInputPollInterval,
	)
	defer cancel()

	err = output(ctx, nil, nativeOutputTestLine)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("blocking output deadline = %v", err)
	}

	if actual := nativeInputFlags(t, writer); actual != flags {
		t.Fatalf("output flags changed: %d -> %d", flags, actual)
	}

	if err := reader.SetReadDeadline(
		time.Now().Add(time.Second),
	); err != nil {
		t.Fatal(err)
	}

	if _, err := io.CopyN(
		io.Discard,
		reader,
		int64(filled),
	); err != nil {
		t.Fatal(err)
	}

	next, nextCancel := context.WithTimeout(
		t.Context(),
		time.Second,
	)
	defer nextCancel()

	if err := output(next, nil, nativeOutputTestLine); err != nil {
		t.Fatal(err)
	}

	var buffer [len(nativeOutputTestLine)]byte

	if _, err := io.ReadFull(reader, buffer[:]); err != nil {
		t.Fatal(err)
	}

	if string(buffer[:]) != nativeOutputTestLine {
		t.Fatalf("blocking descriptor output = %q", buffer)
	}

	if actual := nativeInputFlags(t, writer); actual != flags {
		t.Fatalf("output flags changed: %d -> %d", flags, actual)
	}
}

func TestLinuxNativeOutputReadOnlyPipe(t *testing.T) {
	reader, _ := nativeInputPipe(t)

	output, err := NewNativeOutput(reader)

	if output != nil ||
		!errors.Is(err, ErrNativeOutputUnavailable) {
		t.Fatalf("read-only pipe output = %v", err)
	}
}
