package artifact

import (
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"testing"
)

func inspectionArtifactFixture(
	t *testing.T,
) (*os.Root, string, verifiedArtifact) {
	t.Helper()

	directory := t.TempDir()

	writeArtifactFileFixture(
		t,
		directory,
		"artifact.exe",
		"abc",
	)

	root := artifactFileRootFixture(t, directory)

	info, err := root.Stat("artifact.exe")
	if err != nil {
		t.Fatalf("inspect fixture identity: %v", err)
	}

	return root, directory, verifiedArtifact{
		filename: "artifact.exe",
		digest:   sha256.Sum256([]byte("abc")),
		info:     info,
	}
}

func TestInspectVerifiedArtifactValid(t *testing.T) {
	root, _, artifact := inspectionArtifactFixture(t)

	var acquired *os.File
	calls := 0

	err := inspectVerifiedArtifact(
		root,
		artifact,
		func(file *os.File) error {
			acquired = file
			calls++

			content, err := io.ReadAll(file)
			if err != nil {
				return err
			}

			if string(content) != "abc" {
				t.Errorf(
					"inspection content = %q, want abc",
					content,
				)
			}

			info, err := file.Stat()
			if err != nil {
				return err
			}

			if !os.SameFile(info, artifact.info) {
				t.Errorf("unexpected inspected file identity")
			}

			return nil
		},
	)

	if err != nil {
		t.Fatalf("inspectVerifiedArtifact() failed: %v", err)
	}

	if calls != 1 {
		t.Errorf("inspection calls = %d, want 1", calls)
	}

	if acquired == nil {
		t.Fatal("inspection file handle unavailable")
	}

	assertAcquisitionHandleClosed(t, acquired)

	if _, err := root.Stat("."); err != nil {
		t.Errorf("artifact directory ownership lost: %v", err)
	}
}

func TestInspectVerifiedArtifactInvalidInputs(t *testing.T) {
	tests := []struct {
		name      string
		mutate    func(*verifiedArtifact)
		missingOp bool
		want      error
	}{
		{
			name: "missing previous file identity",
			mutate: func(artifact *verifiedArtifact) {
				artifact.info = nil
			},
			want: errArtifactFileChanged,
		},
		{
			name: "unexpected digest",
			mutate: func(artifact *verifiedArtifact) {
				artifact.digest = sha256.Sum256([]byte("xyz"))
			},
			want: errArtifactChecksumMismatch,
		},
		{
			name:      "missing inspection operation",
			missingOp: true,
			want:      errArtifactReadFailure,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root, _, artifact := inspectionArtifactFixture(t)

			if test.mutate != nil {
				test.mutate(&artifact)
			}

			calls := 0

			operation := artifactReadOperation(
				func(_ *os.File) error {
					calls++
					return nil
				},
			)

			if test.missingOp {
				operation = nil
			}

			err := inspectVerifiedArtifact(
				root,
				artifact,
				operation,
			)

			if !errors.Is(err, test.want) {
				t.Errorf(
					"inspectVerifiedArtifact() error = %v, want %v",
					err,
					test.want,
				)
			}

			if calls != 0 {
				t.Errorf("unexpected inspection calls = %d", calls)
			}
		})
	}
}

func TestInspectVerifiedArtifactChangedBeforeInspection(t *testing.T) {
	root, directory, artifact := inspectionArtifactFixture(t)

	writeArtifactFileFixture(
		t,
		directory,
		"artifact.exe",
		"changed artifact content",
	)

	calls := 0

	err := inspectVerifiedArtifact(
		root,
		artifact,
		func(_ *os.File) error {
			calls++
			return nil
		},
	)

	if !errors.Is(err, errArtifactFileChanged) {
		t.Errorf("inspectVerifiedArtifact() error = %v", err)
	}

	if calls != 0 {
		t.Errorf("unexpected inspection calls = %d", calls)
	}
}

func TestInspectVerifiedArtifactChangedDuringInspection(t *testing.T) {
	root, directory, artifact := inspectionArtifactFixture(t)

	var acquired *os.File
	calls := 0

	err := inspectVerifiedArtifact(
		root,
		artifact,
		func(file *os.File) error {
			acquired = file
			calls++

			writeArtifactFileFixture(
				t,
				directory,
				"artifact.exe",
				"abd",
			)

			return nil
		},
	)

	if !errors.Is(err, errArtifactFileChanged) {
		t.Errorf(
			"inspectVerifiedArtifact() error = %v, want %v",
			err,
			errArtifactFileChanged,
		)
	}

	if calls != 1 {
		t.Errorf("inspection calls = %d, want 1", calls)
	}

	if acquired != nil {
		assertAcquisitionHandleClosed(t, acquired)
	}
}

func TestInspectVerifiedArtifactOperationFailure(t *testing.T) {
	root, _, artifact := inspectionArtifactFixture(t)

	operationFailure := errors.New("synthetic inspection failure")

	var acquired *os.File
	calls := 0

	err := inspectVerifiedArtifact(
		root,
		artifact,
		func(file *os.File) error {
			acquired = file
			calls++
			return operationFailure
		},
	)

	if !errors.Is(err, operationFailure) {
		t.Errorf(
			"inspection error = %v, want %v",
			err,
			operationFailure,
		)
	}

	if calls != 1 {
		t.Errorf("inspection calls = %d, want 1", calls)
	}

	if acquired != nil {
		assertAcquisitionHandleClosed(t, acquired)
	}

	if _, err := root.Stat("."); err != nil {
		t.Errorf("artifact directory ownership lost: %v", err)
	}
}
