package profile

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestReadProfileValid(t *testing.T) {
	tests := []struct {
		name   string
		reader io.Reader
		want   []byte
	}{
		{
			name:   "empty_input",
			reader: strings.NewReader(""),
			want:   []byte{},
		},
		{
			name:   "small_input",
			reader: strings.NewReader("schemaVersion: 1\n"),
			want:   []byte("schemaVersion: 1\n"),
		},
		{
			name: "one_byte_reads",
			reader: iotest.OneByteReader(
				strings.NewReader("role: guest\n"),
			),
			want: []byte("role: guest\n"),
		},
		{
			name: "data_and_eof",
			reader: iotest.DataErrReader(
				strings.NewReader("mode: standard\n"),
			),
			want: []byte("mode: standard\n"),
		},
		{
			name: "below_limit",
			reader: bytes.NewReader(
				bytes.Repeat([]byte("a"), 64*1024-1),
			),
			want: bytes.Repeat([]byte("a"), 64*1024-1),
		},
		{
			name: "exact_limit",
			reader: bytes.NewReader(
				bytes.Repeat([]byte("a"), 64*1024),
			),
			want: bytes.Repeat([]byte("a"), 64*1024),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := readProfile(test.reader)
			if err != nil {
				t.Fatalf("readProfile() failed: %v", err)
			}

			if !bytes.Equal(got, test.want) {
				t.Errorf(
					"readProfile() returned %d bytes, want %d",
					len(got),
					len(test.want),
				)
			}
		})
	}
}

func TestReadProfileOversized(t *testing.T) {
	tests := []struct {
		name string
		size int
	}{
		{"one_byte_over_limit", 64*1024 + 1},
		{"well_over_limit", 64*1024 + 4096},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			reader := bytes.NewReader(
				bytes.Repeat([]byte("a"), test.size),
			)

			got, err := readProfile(reader)

			if !errors.Is(err, errProfileTooLarge) {
				t.Fatalf("unexpected error: %v", err)
			}

			if !errors.Is(err, ErrInvalidProfile) {
				t.Error("expected invalid profile classification")
			}

			if got != nil {
				t.Error("oversized input returned partial data")
			}

			wantRemaining := test.size - (64*1024 + 1)

			if reader.Len() != wantRemaining {
				t.Errorf(
					"remaining input = %d, want %d",
					reader.Len(),
					wantRemaining,
				)
			}
		})
	}
}

func TestReadProfileReadFailure(t *testing.T) {
	privateError := errors.New("nonpublic-reader-error")

	tests := []struct {
		name   string
		reader io.Reader
	}{
		{
			name:   "nil_reader",
			reader: nil,
		},
		{
			name:   "immediate_failure",
			reader: iotest.ErrReader(privateError),
		},
		{
			name: "failure_after_partial_input",
			reader: io.MultiReader(
				strings.NewReader("sensitive-profile-value"),
				iotest.ErrReader(privateError),
			),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := readProfile(test.reader)

			if !errors.Is(err, errProfileRead) {
				t.Fatalf("unexpected error: %v", err)
			}

			if !errors.Is(err, ErrInvalidProfile) {
				t.Error("expected invalid profile classification")
			}

			if got != nil {
				t.Error("failed input returned partial data")
			}

			if errors.Is(err, privateError) {
				t.Error("private reader error was retained")
			}

			if strings.Contains(err.Error(), privateError.Error()) ||
				strings.Contains(err.Error(), "sensitive-profile-value") {
				t.Error("profile diagnostic exposed private information")
			}
		})
	}
}
