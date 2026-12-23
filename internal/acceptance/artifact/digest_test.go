package artifact

import (
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestCalculateArtifactDigestValid(t *testing.T) {
	const emptyDigest = "e3b0c44298fc1c149afbf4c8996fb924" +
		"27ae41e4649b934ca495991b7852b855"

	const abcDigest = "ba7816bf8f01cfea414140de5dae2223" +
		"b00361a396177a9cb410ff61f20015ad"

	const millionADigest = "cdc76e5c9914fb9281a1c7e284d73e67" +
		"f1809a48a497200e046d39ccc7112cd0"

	tests := []struct {
		name   string
		reader io.Reader
		want   string
	}{
		{
			"empty_artifact",
			strings.NewReader(""),
			emptyDigest,
		},
		{
			"known_abc_vector",
			strings.NewReader("abc"),
			abcDigest,
		},
		{
			"one_byte_reads",
			iotest.OneByteReader(strings.NewReader("abc")),
			abcDigest,
		},
		{
			"final_data_with_EOF",
			iotest.DataErrReader(strings.NewReader("abc")),
			abcDigest,
		},
		{
			"multiple_reader_segments",
			io.MultiReader(
				strings.NewReader("a"),
				strings.NewReader("b"),
				strings.NewReader("c"),
			),
			abcDigest,
		},
		{
			"million_byte_reference_vector",
			strings.NewReader(strings.Repeat("a", 1000000)),
			millionADigest,
		},
		{
			"incrementally_generated_reference_vector",
			io.LimitReader(repeatingArtifactReader{}, 1000000),
			millionADigest,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := calculateArtifactDigest(test.reader)
			if err != nil {
				t.Fatalf("calculateArtifactDigest() failed: %v", err)
			}

			if hex.EncodeToString(got[:]) != test.want {
				t.Error("calculateArtifactDigest() returned an incorrect SHA-256 digest")
			}
		})
	}
}

// repeatingArtifactReader generates input incrementally
// without retaining the complete artifact in memory.
type repeatingArtifactReader struct{}

func (repeatingArtifactReader) Read(buffer []byte) (int, error) {
	for i := range buffer {
		buffer[i] = 'a'
	}

	return len(buffer), nil
}

func TestCalculateArtifactDigestReadFailure(t *testing.T) {
	failure := errors.New("sensitive underlying artifact read diagnostics")

	tests := []struct {
		name   string
		reader io.Reader
	}{
		{
			"missing_reader",
			nil,
		},
		{
			"immediate_read_failure",
			iotest.ErrReader(failure),
		},
		{
			"partial_read_failure",
			io.MultiReader(
				strings.NewReader("partial artifact contents"),
				iotest.ErrReader(failure),
			),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := calculateArtifactDigest(test.reader)

			if !errors.Is(err, errArtifactReadFailure) {
				t.Fatalf("calculateArtifactDigest() returned an unexpected error: %v", err)
			}

			if err.Error() != errArtifactReadFailure.Error() {
				t.Error("calculateArtifactDigest() returned noncanonical diagnostics")
			}

			if got != ([32]byte{}) {
				t.Error("calculateArtifactDigest() returned a partial digest")
			}
		})
	}
}
