package guest

import (
	"context"
	"errors"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/operator"
)

func TestGuestOperatorTerminalExpiredDeadline(t *testing.T) {
	file, _ := guestOperatorTerminalFixture(t)

	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	err := validateGuestOperatorTerminalWith(
		ctx,
		file,
		"linux",
		func(*os.File) (os.FileInfo, error) {
			t.Fatal("expired context reached observation")
			return nil, nil
		},
		func(*os.File) (operator.ByteInput, error) {
			t.Fatal("expired context reached native binding")
			return nil, nil
		},
	)

	if !errors.Is(err, errGuestOperatorTerminal) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired context classification: %v", err)
	}
}

func TestGuestOperatorTerminalCombinedObservationCancellation(t *testing.T) {
	file, info := guestOperatorTerminalFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	failure := errors.New("terminal observation interrupted")

	err := validateGuestOperatorTerminalWith(
		ctx,
		file,
		"linux",
		func(*os.File) (os.FileInfo, error) {
			cancel()
			return info, failure
		},
		func(*os.File) (operator.ByteInput, error) {
			t.Fatal("cancelled observation reached native binding")
			return nil, nil
		},
	)

	if !errors.Is(err, errGuestOperatorTerminal) ||
		!errors.Is(err, failure) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("combined observation cancellation: %v", err)
	}
}

func TestGuestOperatorTerminalCombinedBindingCancellation(t *testing.T) {
	file, info := guestOperatorTerminalFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	failure := errors.New("native terminal binding interrupted")

	err := validateGuestOperatorTerminalWith(
		ctx,
		file,
		"linux",
		func(*os.File) (os.FileInfo, error) {
			return info, nil
		},
		func(*os.File) (operator.ByteInput, error) {
			cancel()
			return guestOperatorTerminalTestBinding(t), failure
		},
	)

	if !errors.Is(err, errGuestOperatorTerminal) ||
		!errors.Is(err, failure) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("combined binding cancellation: %v", err)
	}

	if _, err := file.Stat(); err != nil {
		t.Fatalf("borrowed input closed: %v", err)
	}
}

func TestGuestOperatorTerminalInconsistentObservation(t *testing.T) {
	file, info := guestOperatorTerminalFixture(t)
	failure := errors.New("inconsistent observation")

	err := validateGuestOperatorTerminalWith(
		t.Context(),
		file,
		"linux",
		func(*os.File) (os.FileInfo, error) {
			return info, failure
		},
		func(*os.File) (operator.ByteInput, error) {
			t.Fatal("inconsistent observation reached binding")
			return nil, nil
		},
	)

	if !errors.Is(err, errGuestOperatorTerminal) ||
		!errors.Is(err, failure) {
		t.Fatalf("inconsistent observation classification: %v", err)
	}
}

func TestGuestOperatorTerminalInconsistentBinding(t *testing.T) {
	file, info := guestOperatorTerminalFixture(t)
	failure := errors.New("inconsistent native binding")

	err := validateGuestOperatorTerminalWith(
		t.Context(),
		file,
		"linux",
		func(*os.File) (os.FileInfo, error) {
			return info, nil
		},
		func(*os.File) (operator.ByteInput, error) {
			return guestOperatorTerminalTestBinding(t), failure
		},
	)

	if !errors.Is(err, errGuestOperatorTerminal) ||
		!errors.Is(err, failure) {
		t.Fatalf("inconsistent binding classification: %v", err)
	}
}

func TestGuestOperatorTerminalMixedDeviceModes(t *testing.T) {
	file, info := guestOperatorTerminalFixture(t)

	for _, mode := range []os.FileMode{
		os.ModeCharDevice | 0o600,
		os.ModeDevice | os.ModeCharDevice | os.ModeNamedPipe | 0o600,
		os.ModeDevice | os.ModeCharDevice | os.ModeSocket | 0o600,
		os.ModeDevice | os.ModeCharDevice | os.ModeIrregular | 0o600,
	} {
		t.Run(mode.String(), func(t *testing.T) {
			err := validateGuestOperatorTerminalWith(
				t.Context(),
				file,
				"linux",
				func(*os.File) (os.FileInfo, error) {
					return guestOperatorTerminalTestInfo{
						FileInfo: info,
						mode:     mode,
					}, nil
				},
				func(*os.File) (operator.ByteInput, error) {
					t.Fatal("invalid device mode reached binding")
					return nil, nil
				},
			)

			if !errors.Is(err, errGuestOperatorTerminal) {
				t.Fatalf("invalid device mode accepted: %v %v", mode, err)
			}
		})
	}
}

func TestGuestOperatorTerminalNativeWriteOnlyTerminal(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native Linux terminal access mode regression")
	}

	file, err := os.OpenFile("/dev/ptmx", os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})

	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}

	if info.Mode()&os.ModeType != (os.ModeDevice | os.ModeCharDevice) {
		t.Fatalf("invalid native terminal fixture: %v", info.Mode())
	}

	err = validateGuestOperatorTerminal(t.Context(), file)

	if !errors.Is(err, errGuestOperatorTerminal) ||
		!errors.Is(err, operator.ErrNativeInputUnavailable) {
		t.Fatalf("write-only terminal classification: %v", err)
	}

	if _, err := file.Stat(); err != nil {
		t.Fatalf("borrowed terminal closed: %v", err)
	}
}

func TestGuestOperatorTerminalOperatorPipeCompatibility(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native Linux operator pipe compatibility regression")
	}

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := errors.Join(reader.Close(), writer.Close()); err != nil {
			t.Error(err)
		}
	})

	adapter, err := operator.NewNativeInput(reader)
	if err != nil || adapter == nil {
		t.Fatalf("general operator pipe compatibility lost: %v", err)
	}

	err = validateGuestOperatorTerminal(t.Context(), reader)

	if !errors.Is(err, errGuestOperatorTerminal) {
		t.Fatalf("guest accepted non-interactive pipe: %v", err)
	}

	if _, err := reader.Stat(); err != nil {
		t.Fatalf("borrowed pipe closed: %v", err)
	}
}
