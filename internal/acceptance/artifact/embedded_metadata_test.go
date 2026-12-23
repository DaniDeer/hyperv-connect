package artifact

import (
	"bytes"
	"errors"
	"io"
	"os"
	"runtime"
	"testing"
)

func TestReadEmbeddedBuildMetadataValid(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve test executable: %v", err)
	}

	// #nosec G304 -- Opens the running test executable returned by the operating system.
	file, err := os.Open(executable)
	if err != nil {
		t.Fatalf("open test executable: %v", err)
	}

	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Errorf("close test executable: %v", err)
		}
	})

	const initialPosition = 7

	if _, err := file.Seek(
		initialPosition,
		io.SeekStart,
	); err != nil {
		t.Fatalf("position test executable: %v", err)
	}

	metadata, err := readEmbeddedBuildMetadata(file)
	if err != nil {
		t.Fatalf(
			"readEmbeddedBuildMetadata() failed: %v",
			err,
		)
	}

	if metadata == nil {
		t.Fatal("readEmbeddedBuildMetadata() returned nil metadata")
	}

	if metadata.GoVersion != runtime.Version() {
		t.Errorf(
			"embedded Go version = %q, want %q",
			metadata.GoVersion,
			runtime.Version(),
		)
	}

	const expectedPackage = "github.com/DaniDeer/hyperv-connect/internal/acceptance/artifact.test"

	if metadata.Path != expectedPackage {
		t.Errorf(
			"embedded package path = %q, want %q",
			metadata.Path,
			expectedPackage,
		)
	}

	const expectedModule = "github.com/DaniDeer/hyperv-connect"

	if metadata.Main.Path != expectedModule {
		t.Errorf(
			"embedded module path = %q, want %q",
			metadata.Main.Path,
			expectedModule,
		)
	}

	position, err := file.Seek(0, io.SeekCurrent)
	if err != nil {
		t.Fatalf("observe executable position: %v", err)
	}

	if position != initialPosition {
		t.Errorf(
			"reader position = %d, want %d",
			position,
			initialPosition,
		)
	}

	var signature [4]byte

	if _, err := file.ReadAt(signature[:], 0); err != nil {
		t.Errorf("reader unavailable after metadata extraction: %v", err)
	}
}

type failingEmbeddedMetadataReader struct{}

func (failingEmbeddedMetadataReader) ReadAt(
	_ []byte,
	_ int64,
) (int, error) {
	return 0, errors.New("synthetic executable read failure")
}

func TestReadEmbeddedBuildMetadataInvalid(t *testing.T) {
	peWithoutGoMetadata := windowsExecutableFixture(
		0x8664,
		0x020b,
		0x0022,
	)

	tests := []struct {
		name   string
		reader io.ReaderAt
	}{
		{
			name:   "missing reader",
			reader: nil,
		},
		{
			name:   "empty executable",
			reader: bytes.NewReader(nil),
		},
		{
			name:   "non executable text",
			reader: bytes.NewReader([]byte("not an executable")),
		},
		{
			name:   "truncated executable",
			reader: bytes.NewReader(peWithoutGoMetadata[:64]),
		},
		{
			name:   "PE executable without Go build metadata",
			reader: bytes.NewReader(peWithoutGoMetadata),
		},
		{
			name:   "executable read failure",
			reader: failingEmbeddedMetadataReader{},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			metadata, err := readEmbeddedBuildMetadata(
				test.reader,
			)

			if !errors.Is(
				err,
				errEmbeddedBuildMetadataUnavailable,
			) {
				t.Errorf(
					"readEmbeddedBuildMetadata() error = %v, want %v",
					err,
					errEmbeddedBuildMetadataUnavailable,
				)
			}

			if metadata != nil {
				t.Errorf(
					"readEmbeddedBuildMetadata() returned partial metadata: %v",
					metadata,
				)
			}
		})
	}
}
