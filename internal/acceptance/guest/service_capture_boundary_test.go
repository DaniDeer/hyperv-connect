package guest

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

func TestGuestServiceStateCaptureNoWriteAllocations(t *testing.T) {
	full := bytes.Repeat(
		[]byte{'a'},
		guestServiceStateMaxBytes,
	)

	additional := []byte{'b'}

	allocations := testing.AllocsPerRun(
		100,
		func() {
			var capture guestServiceStateCapture

			n, err := capture.Write(full)
			if err != nil || n != len(full) {
				t.Fatal("bounded write failed")
			}

			n, err = capture.Write(additional)
			if err != nil || n != len(additional) {
				t.Fatal("overflow write failed")
			}

			n, err = capture.Write(full)
			if err != nil || n != len(full) {
				t.Fatal("discarded write failed")
			}
		},
	)

	if allocations != 0 {
		t.Fatalf(
			"capture writes allocated memory: %.2f",
			allocations,
		)
	}
}

func TestGuestServiceStateCaptureLargeOutput(t *testing.T) {
	var capture guestServiceStateCapture

	data := bytes.Repeat([]byte{'x'}, 1024*1024)

	for range 8 {
		writeGuestServiceCaptureFixture(
			t,
			&capture,
			data,
		)
	}

	assertGuestServiceCaptureOverflow(t, &capture)

	if capture.size != 0 {
		t.Fatalf("overflow retained data size: %d", capture.size)
	}

	for _, value := range capture.data {
		if value != 0 {
			t.Fatal("invalidated capture retained output data")
		}
	}
}

func TestGuestServiceStateCaptureBinaryIsolation(t *testing.T) {
	var capture guestServiceStateCapture

	data := []byte{
		0x00,
		0x01,
		0x0a,
		0x7f,
		0x80,
		0xff,
	}

	writeGuestServiceCaptureFixture(t, &capture, data)

	assertGuestServiceCaptureSnapshot(t, &capture, data)
}

// TestGuestServiceCaptureChild is invoked as a real native
// child process by the capture integration regression.
func TestGuestServiceCaptureChild(t *testing.T) {
	for index, argument := range os.Args {
		if argument != "--guest-service-capture-child" {
			continue
		}

		if len(os.Args) <= index+1 {
			t.Fatal("missing process fixture mode")
		}

		switch os.Args[index+1] {
		case "valid":
			if _, err := fmt.Fprint(
				os.Stdout,
				"LoadState=loaded\n"+
					"ActiveState=inactive\n"+
					"SubState=dead\n"+
					"Result=success\n",
			); err != nil {
				t.Fatal(err)
			}

		case "overflow":
			if _, err := os.Stdout.Write(
				bytes.Repeat([]byte{'x'}, 128*1024),
			); err != nil {
				t.Fatal(err)
			}

		default:
			t.Fatal("unknown process fixture mode")
		}

		if _, err := fmt.Fprint(
			os.Stderr,
			"independent process diagnostic",
		); err != nil {
			t.Fatal(err)
		}

		os.Exit(0)
	}
}

func runGuestServiceCaptureChild(
	t *testing.T,
	mode string,
	capture *guestServiceStateCapture,
	stderr *bytes.Buffer,
) {
	t.Helper()

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	owned, err := process.StartWithStreams(
		process.StreamSpec{
			Executable: executable,
			Arguments: []string{
				"-test.run=^TestGuestServiceCaptureChild$",
				"--",
				"--guest-service-capture-child",
				mode,
			},
			WorkingDirectory: t.TempDir(),
			Stdout:           capture,
			Stderr:           stderr,
			WaitDelay:        5 * time.Second,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if owned == nil {
		t.Fatal("missing acquired child process")
	}

	t.Cleanup(func() {
		if err := owned.Kill(); err != nil {
			t.Errorf("terminate capture fixture: %v", err)
		}

		ctx, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()

		if _, err := owned.Wait(ctx); err != nil {
			t.Errorf("observe capture fixture exit: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(
		t.Context(),
		10*time.Second,
	)
	defer cancel()

	result, err := owned.Wait(ctx)

	if err != nil || !result.Successful || result.Code != 0 {
		t.Fatalf(
			"unexpected process exit: result=%+v error=%v",
			result,
			err,
		)
	}
}

func TestGuestServiceStateCaptureNativeProcess(t *testing.T) {
	t.Run("valid state", func(t *testing.T) {
		var capture guestServiceStateCapture
		var stderr bytes.Buffer

		runGuestServiceCaptureChild(
			t,
			"valid",
			&capture,
			&stderr,
		)

		data, err := capture.snapshot()
		if err != nil {
			t.Fatal(err)
		}

		state, err := parseGuestServiceState(data)
		if err != nil {
			t.Fatal(err)
		}

		if err := validateGuestServiceStopped(state); err != nil {
			t.Fatal(err)
		}

		if stderr.String() != "independent process diagnostic" {
			t.Fatalf("unexpected stderr: %q", stderr.String())
		}
	})

	t.Run("oversized output", func(t *testing.T) {
		var capture guestServiceStateCapture
		var stderr bytes.Buffer

		runGuestServiceCaptureChild(
			t,
			"overflow",
			&capture,
			&stderr,
		)

		assertGuestServiceCaptureOverflow(t, &capture)

		if stderr.String() != "independent process diagnostic" {
			t.Fatalf("unexpected stderr: %q", stderr.String())
		}
	})
}
