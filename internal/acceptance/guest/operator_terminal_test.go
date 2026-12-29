package guest

import (
	"context"
	"errors"
	"os"
	"runtime"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/operator"
)

type guestOperatorTerminalTestInfo struct {
	os.FileInfo
	mode os.FileMode
}

func (info guestOperatorTerminalTestInfo) Mode() os.FileMode {
	return info.mode
}

func guestOperatorTerminalFixture(
	t *testing.T,
) (*os.File, os.FileInfo) {
	t.Helper()

	file, err := os.Open(os.DevNull)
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

	return file, guestOperatorTerminalTestInfo{
		FileInfo: info,
		mode:     os.ModeDevice | os.ModeCharDevice | 0o600,
	}
}

func guestOperatorTerminalTestBinding(
	t *testing.T,
) operator.ByteInput {
	t.Helper()

	return func(
		context.Context,
		<-chan struct{},
	) (byte, error) {
		t.Fatal("terminal validation consumed operator input")
		return 0, nil
	}
}

func TestGuestOperatorTerminalValid(t *testing.T) {
	file, info := guestOperatorTerminalFixture(t)

	var operations []string

	err := validateGuestOperatorTerminalWith(
		t.Context(),
		file,
		"linux",
		func(input *os.File) (os.FileInfo, error) {
			operations = append(operations, "inspect")

			if input != file {
				t.Fatal("filesystem observation received foreign input")
			}

			return info, nil
		},
		func(input *os.File) (operator.ByteInput, error) {
			operations = append(operations, "bind")

			if input != file {
				t.Fatal("operator binding received foreign input")
			}

			return guestOperatorTerminalTestBinding(t), nil
		},
	)

	if err != nil {
		t.Fatalf("valid terminal rejected: %v", err)
	}

	if len(operations) != 2 ||
		operations[0] != "inspect" ||
		operations[1] != "bind" {
		t.Fatalf("unexpected validation sequence: %v", operations)
	}

	if _, err := file.Stat(); err != nil {
		t.Fatalf("borrowed input was closed: %v", err)
	}
}

func TestGuestOperatorTerminalRejectedModes(t *testing.T) {
	file, info := guestOperatorTerminalFixture(t)

	for _, mode := range []os.FileMode{
		0o600,
		os.ModeDir | 0o700,
		os.ModeNamedPipe | 0o600,
		os.ModeSocket | 0o600,
		os.ModeDevice | 0o600,
		os.ModeSymlink | 0o777,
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
					t.Fatal("non-terminal reached native binding")
					return nil, nil
				},
			)

			if !errors.Is(err, errGuestOperatorTerminal) {
				t.Fatalf("invalid input mode accepted: %v %v", mode, err)
			}
		})
	}
}

func TestGuestOperatorTerminalObservationFailure(t *testing.T) {
	file, _ := guestOperatorTerminalFixture(t)
	failure := errors.New("terminal observation failed")

	err := validateGuestOperatorTerminalWith(
		t.Context(),
		file,
		"linux",
		func(*os.File) (os.FileInfo, error) {
			return nil, failure
		},
		func(*os.File) (operator.ByteInput, error) {
			t.Fatal("failed observation reached native binding")
			return nil, nil
		},
	)

	if !errors.Is(err, errGuestOperatorTerminal) ||
		!errors.Is(err, failure) {
		t.Fatalf("observation failure classification: %v", err)
	}
}

func TestGuestOperatorTerminalMissingObservation(t *testing.T) {
	file, _ := guestOperatorTerminalFixture(t)

	err := validateGuestOperatorTerminalWith(
		t.Context(),
		file,
		"linux",
		func(*os.File) (os.FileInfo, error) {
			return nil, nil
		},
		func(*os.File) (operator.ByteInput, error) {
			t.Fatal("missing observation reached native binding")
			return nil, nil
		},
	)

	if !errors.Is(err, errGuestOperatorTerminal) {
		t.Fatalf("missing observation accepted: %v", err)
	}
}

func TestGuestOperatorTerminalBindingFailure(t *testing.T) {
	file, info := guestOperatorTerminalFixture(t)

	err := validateGuestOperatorTerminalWith(
		t.Context(),
		file,
		"linux",
		func(*os.File) (os.FileInfo, error) {
			return info, nil
		},
		func(*os.File) (operator.ByteInput, error) {
			return nil, operator.ErrNativeInputUnavailable
		},
	)

	if !errors.Is(err, errGuestOperatorTerminal) ||
		!errors.Is(err, operator.ErrNativeInputUnavailable) {
		t.Fatalf("native binding failure classification: %v", err)
	}
}

func TestGuestOperatorTerminalMissingBinding(t *testing.T) {
	file, info := guestOperatorTerminalFixture(t)

	err := validateGuestOperatorTerminalWith(
		t.Context(),
		file,
		"linux",
		func(*os.File) (os.FileInfo, error) {
			return info, nil
		},
		func(*os.File) (operator.ByteInput, error) {
			return nil, nil
		},
	)

	if !errors.Is(err, errGuestOperatorTerminal) {
		t.Fatalf("missing native binding accepted: %v", err)
	}
}

func TestGuestOperatorTerminalCancelledBeforeStart(t *testing.T) {
	file, _ := guestOperatorTerminalFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := validateGuestOperatorTerminalWith(
		ctx,
		file,
		"linux",
		func(*os.File) (os.FileInfo, error) {
			t.Fatal("cancelled validation reached observation")
			return nil, nil
		},
		func(*os.File) (operator.ByteInput, error) {
			t.Fatal("cancelled validation reached binding")
			return nil, nil
		},
	)

	if !errors.Is(err, errGuestOperatorTerminal) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("initial cancellation classification: %v", err)
	}
}

func TestGuestOperatorTerminalCancelledAfterObservation(t *testing.T) {
	file, info := guestOperatorTerminalFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	err := validateGuestOperatorTerminalWith(
		ctx,
		file,
		"linux",
		func(*os.File) (os.FileInfo, error) {
			cancel()
			return info, nil
		},
		func(*os.File) (operator.ByteInput, error) {
			t.Fatal("cancellation after observation reached binding")
			return nil, nil
		},
	)

	if !errors.Is(err, errGuestOperatorTerminal) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("observation cancellation classification: %v", err)
	}
}

func TestGuestOperatorTerminalCancelledAfterBinding(t *testing.T) {
	file, info := guestOperatorTerminalFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	err := validateGuestOperatorTerminalWith(
		ctx,
		file,
		"linux",
		func(*os.File) (os.FileInfo, error) {
			return info, nil
		},
		func(*os.File) (operator.ByteInput, error) {
			cancel()
			return guestOperatorTerminalTestBinding(t), nil
		},
	)

	if !errors.Is(err, errGuestOperatorTerminal) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("binding cancellation classification: %v", err)
	}

	if _, err := file.Stat(); err != nil {
		t.Fatalf("cancelled binding closed borrowed input: %v", err)
	}
}

func TestGuestOperatorTerminalUnsupported(t *testing.T) {
	file, _ := guestOperatorTerminalFixture(t)

	for _, platform := range []string{
		"windows",
		"darwin",
		"freebsd",
		"",
	} {
		t.Run(platform, func(t *testing.T) {
			err := validateGuestOperatorTerminalWith(
				t.Context(),
				file,
				platform,
				func(*os.File) (os.FileInfo, error) {
					t.Fatal("unsupported platform reached observation")
					return nil, nil
				},
				func(*os.File) (operator.ByteInput, error) {
					t.Fatal("unsupported platform reached binding")
					return nil, nil
				},
			)

			if !errors.Is(err, errGuestOperatorTerminal) ||
				!errors.Is(err, errGuestOperatorTerminalPlatform) {
				t.Fatalf("unsupported platform classification: %v", err)
			}
		})
	}
}

func TestGuestOperatorTerminalInvalidDependencies(t *testing.T) {
	file, _ := guestOperatorTerminalFixture(t)

	var missing context.Context

	inspect := func(*os.File) (os.FileInfo, error) {
		t.Fatal("invalid dependencies reached observation")
		return nil, nil
	}

	bind := func(*os.File) (operator.ByteInput, error) {
		t.Fatal("invalid dependencies reached binding")
		return nil, nil
	}

	for _, test := range []struct {
		ctx     context.Context
		input   *os.File
		inspect guestOperatorTerminalInspect
		bind    guestOperatorTerminalBind
	}{
		{missing, file, inspect, bind},
		{t.Context(), nil, inspect, bind},
		{t.Context(), file, nil, bind},
		{t.Context(), file, inspect, nil},
	} {
		err := validateGuestOperatorTerminalWith(
			test.ctx,
			test.input,
			"linux",
			test.inspect,
			test.bind,
		)

		if !errors.Is(err, errGuestOperatorTerminal) {
			t.Fatalf("invalid dependencies accepted: %v", err)
		}
	}
}

func TestGuestOperatorTerminalNativeTerminal(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native Linux pseudo-terminal regression")
	}

	file, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})

	if err := validateGuestOperatorTerminal(
		t.Context(),
		file,
	); err != nil {
		t.Fatalf("native pseudo-terminal rejected: %v", err)
	}

	if _, err := file.Stat(); err != nil {
		t.Fatalf("native borrowed terminal closed: %v", err)
	}
}

func TestGuestOperatorTerminalNativePipe(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := errors.Join(reader.Close(), writer.Close()); err != nil {
			t.Error(err)
		}
	})

	err = validateGuestOperatorTerminal(t.Context(), reader)

	if !errors.Is(err, errGuestOperatorTerminal) {
		t.Fatalf("pipe accepted as interactive terminal: %v", err)
	}

	if _, err := reader.Stat(); err != nil {
		t.Fatalf("borrowed pipe closed: %v", err)
	}
}

func TestGuestOperatorTerminalNativeNonTerminalDevice(t *testing.T) {
	file, _ := guestOperatorTerminalFixture(t)

	err := validateGuestOperatorTerminal(t.Context(), file)

	if !errors.Is(err, errGuestOperatorTerminal) {
		t.Fatalf("non-terminal device accepted: %v", err)
	}
}

func TestGuestOperatorTerminalNativeRegularFile(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "input-*")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})

	err = validateGuestOperatorTerminal(t.Context(), file)

	if !errors.Is(err, errGuestOperatorTerminal) {
		t.Fatalf("regular file accepted: %v", err)
	}
}

func TestGuestOperatorTerminalNativeClosedInput(t *testing.T) {
	file, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}

	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	err = validateGuestOperatorTerminal(t.Context(), file)

	if !errors.Is(err, errGuestOperatorTerminal) {
		t.Fatalf("closed input accepted: %v", err)
	}
}

func TestGuestOperatorTerminalNativeCancelled(t *testing.T) {
	file, _ := guestOperatorTerminalFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := validateGuestOperatorTerminal(ctx, file)

	if !errors.Is(err, errGuestOperatorTerminal) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("native cancellation classification: %v", err)
	}
}
