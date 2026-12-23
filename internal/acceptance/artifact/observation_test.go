package artifact

import (
	"errors"
	"io"
	"os"
	"testing"
)

func TestObserveArtifactFileLifecycle(t *testing.T) {
	operationFailure := errors.New("synthetic read operation failure")
	cleanupFailure := errors.New("synthetic close operation failure")

	tests := []struct {
		name           string
		operationError error
		closeError     error
		want           error
	}{
		{
			name: "successful observation",
		},
		{
			name:           "operation failure",
			operationError: operationFailure,
			want:           operationFailure,
		},
		{
			name:       "cleanup failure",
			closeError: cleanupFailure,
			want:       errArtifactCloseFailure,
		},
		{
			name:           "primary failure preserved",
			operationError: operationFailure,
			closeError:     cleanupFailure,
			want:           operationFailure,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()

			const filename = "artifact.bin"
			const content = "qualified artifact content"

			writeArtifactFileFixture(
				t,
				directory,
				filename,
				content,
			)

			root := artifactFileRootFixture(t, directory)

			var acquired *os.File

			operationCalls := 0
			closeCalls := 0

			observed, err := observeArtifactFile(
				root,
				filename,
				nil,
				func(file *os.File) error {
					operationCalls++
					acquired = file

					data, readErr := io.ReadAll(file)
					if readErr != nil {
						t.Errorf("read acquired artifact: %v", readErr)
						return readErr
					}

					if string(data) != content {
						t.Errorf(
							"artifact content = %q, want %q",
							data,
							content,
						)
					}

					return test.operationError
				},
				func(file *os.File) error {
					closeCalls++

					if file != acquired {
						t.Error("cleanup received a different file handle")
					}

					if closeErr := file.Close(); closeErr != nil {
						return closeErr
					}

					return test.closeError
				},
			)

			if !errors.Is(err, test.want) {
				t.Errorf(
					"observeArtifactFile() error = %v, want %v",
					err,
					test.want,
				)
			}

			if operationCalls != 1 {
				t.Errorf(
					"operation calls = %d, want 1",
					operationCalls,
				)
			}

			if closeCalls != 1 {
				t.Errorf(
					"cleanup calls = %d, want 1",
					closeCalls,
				)
			}

			if acquired != nil {
				if _, err := acquired.Stat(); err == nil {
					t.Error("artifact file handle remains open")
				}
			}

			current, statErr := root.Stat(filename)
			if statErr != nil {
				t.Fatalf("artifact root unavailable after observation: %v", statErr)
			}

			if test.want != nil {
				if observed != nil {
					t.Error("failed observation returned partial file identity")
				}

				return
			}

			if observed == nil {
				t.Fatal("successful observation returned no file identity")
			}

			if !os.SameFile(observed, current) {
				t.Error("observed identity does not match artifact file")
			}

			if observed.Size() != int64(len(content)) {
				t.Errorf(
					"observed size = %d, want %d",
					observed.Size(),
					len(content),
				)
			}
		})
	}
}

func TestObserveArtifactFileExpectedIdentity(t *testing.T) {
	tests := []struct {
		name             string
		expectedFilename string
		want             error
		wantCalls        int
	}{
		{
			name:             "matching expected identity",
			expectedFilename: "artifact.bin",
			wantCalls:        1,
		},
		{
			name:             "different expected identity",
			expectedFilename: "different.bin",
			want:             errArtifactFileChanged,
			wantCalls:        0,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()

			for _, filename := range []string{
				"artifact.bin",
				"different.bin",
			} {
				writeArtifactFileFixture(
					t,
					directory,
					filename,
					"identical content",
				)
			}

			root := artifactFileRootFixture(t, directory)

			expected, err := root.Stat(test.expectedFilename)
			if err != nil {
				t.Fatalf("inspect expected fixture: %v", err)
			}

			operationCalls := 0
			closeCalls := 0

			observed, err := observeArtifactFile(
				root,
				"artifact.bin",
				expected,
				func(_ *os.File) error {
					operationCalls++
					return nil
				},
				func(file *os.File) error {
					closeCalls++
					return file.Close()
				},
			)

			if !errors.Is(err, test.want) {
				t.Errorf(
					"observeArtifactFile() error = %v, want %v",
					err,
					test.want,
				)
			}

			if operationCalls != test.wantCalls {
				t.Errorf(
					"operation calls = %d, want %d",
					operationCalls,
					test.wantCalls,
				)
			}

			if closeCalls != 1 {
				t.Errorf("cleanup calls = %d, want 1", closeCalls)
			}

			if test.want != nil {
				if observed != nil {
					t.Error("failed observation returned partial identity")
				}

				return
			}

			if observed == nil || !os.SameFile(expected, observed) {
				t.Error("successful observation lost expected file identity")
			}
		})
	}
}

func TestObserveArtifactFileChanged(t *testing.T) {
	directory := t.TempDir()

	const filename = "artifact.bin"

	writeArtifactFileFixture(
		t,
		directory,
		filename,
		"original",
	)

	root := artifactFileRootFixture(t, directory)

	closeCalls := 0

	observed, err := observeArtifactFile(
		root,
		filename,
		nil,
		func(_ *os.File) error {
			writeArtifactFileFixture(
				t,
				directory,
				filename,
				"changed artifact content",
			)

			return nil
		},
		func(file *os.File) error {
			closeCalls++
			return file.Close()
		},
	)

	if !errors.Is(err, errArtifactFileChanged) {
		t.Errorf(
			"observeArtifactFile() error = %v, want %v",
			err,
			errArtifactFileChanged,
		)
	}

	if observed != nil {
		t.Error("changed artifact returned partial identity")
	}

	if closeCalls != 1 {
		t.Errorf("cleanup calls = %d, want 1", closeCalls)
	}
}

func TestObserveArtifactFileInvalidInputs(t *testing.T) {
	directory := t.TempDir()

	writeArtifactFileFixture(
		t,
		directory,
		"artifact.bin",
		"fixture",
	)

	root := artifactFileRootFixture(t, directory)

	operation := func(_ *os.File) error {
		t.Error("invalid observation invoked read operation")
		return nil
	}

	closeFile := func(file *os.File) error {
		t.Error("invalid observation unexpectedly acquired a file")
		return file.Close()
	}

	tests := []struct {
		name      string
		filename  string
		operation artifactReadOperation
		closeFile artifactFileCloser
		want      error
	}{
		{
			name:      "missing read operation",
			filename:  "artifact.bin",
			closeFile: closeFile,
			want:      errArtifactReadFailure,
		},
		{
			name:      "missing cleanup operation",
			filename:  "artifact.bin",
			operation: operation,
			want:      errArtifactCloseFailure,
		},
		{
			name:      "missing artifact",
			filename:  "missing.bin",
			operation: operation,
			closeFile: closeFile,
			want:      errArtifactFileUnavailable,
		},
		{
			name:      "invalid artifact filename",
			filename:  "../artifact.bin",
			operation: operation,
			closeFile: closeFile,
			want:      errInvalidArtifactFilename,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			observed, err := observeArtifactFile(
				root,
				test.filename,
				nil,
				test.operation,
				test.closeFile,
			)

			if !errors.Is(err, test.want) {
				t.Errorf(
					"observeArtifactFile() error = %v, want %v",
					err,
					test.want,
				)
			}

			if observed != nil {
				t.Error("invalid observation returned partial identity")
			}
		})
	}
}
