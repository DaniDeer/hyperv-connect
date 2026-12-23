package artifact

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func manifestLine(filename string) string {
	return manifestDigestFixture + "  " + filename
}

func manifestEntriesFixture(count int) string {
	var result strings.Builder

	for i := 0; i < count; i++ {
		result.WriteString(
			manifestLine(fmt.Sprintf("artifact-%03d.exe", i)),
		)
		result.WriteByte('\n')
	}

	return result.String()
}

func maximumManifestSizeFixture() string {
	var result strings.Builder

	for i := 0; i < 256; i++ {
		filename := fmt.Sprintf("%03d", i) +
			strings.Repeat("a", 186)

		result.WriteString(manifestLine(filename))
		result.WriteByte('\n')
	}

	return result.String()
}

func TestReadChecksumManifestValid(t *testing.T) {
	first := manifestLine("hyperv-connect-host.exe")
	second := strings.ToUpper(manifestDigestFixture) +
		" *hyperv-connect-host.test.exe"

	expectedDigest := [32]byte{
		0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07,
		0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
		0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17,
		0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
	}

	tests := []struct {
		name  string
		input string
	}{
		{"LF", first + "\n" + second + "\n"},
		{"CRLF", first + "\r\n" + second + "\r\n"},
		{"mixed_line_endings", first + "\n" + second + "\r\n"},
		{"no_final_newline", first + "\n" + second},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := readChecksumManifest(
				strings.NewReader(test.input),
			)
			if err != nil {
				t.Fatalf("readChecksumManifest() failed: %v", err)
			}

			if len(got) != 2 {
				t.Fatalf("manifest entries = %d, want 2", len(got))
			}

			want := []string{
				"hyperv-connect-host.exe",
				"hyperv-connect-host.test.exe",
			}

			for i, entry := range got {
				if entry.filename != want[i] {
					t.Errorf("incorrect filename or entry order at index %d", i)
				}

				if entry.digest != expectedDigest {
					t.Errorf("incorrect digest at index %d", i)
				}
			}
		})
	}
}

func TestReadChecksumManifestSingleEntry(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"without_newline", manifestLine("README.md")},
		{"with_LF", manifestLine("README.md") + "\n"},
		{"with_CRLF", manifestLine("README.md") + "\r\n"},
		{"maximum_entry_length", manifestLine(strings.Repeat("a", 255)) + "\r\n"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := readChecksumManifest(
				iotest.OneByteReader(strings.NewReader(test.input)),
			)
			if err != nil {
				t.Fatalf("readChecksumManifest() failed: %v", err)
			}

			if len(got) != 1 {
				t.Fatalf("manifest entries = %d, want 1", len(got))
			}
		})
	}
}

func TestReadChecksumManifestLimits(t *testing.T) {
	tests := []struct {
		name  string
		input string
		count int
	}{
		{
			"maximum_entry_count",
			manifestEntriesFixture(512),
			512,
		},
		{
			"maximum_manifest_size",
			maximumManifestSizeFixture(),
			256,
		},
	}

	if len(maximumManifestSizeFixture()) != 65536 {
		t.Fatal("incorrect maximum manifest size fixture")
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := readChecksumManifest(
				strings.NewReader(test.input),
			)
			if err != nil {
				t.Fatalf("readChecksumManifest() failed: %v", err)
			}

			if len(got) != test.count {
				t.Errorf("manifest entries = %d, want %d", len(got), test.count)
			}

			for i, entry := range got {
				if entry.filename == "" {
					t.Errorf("empty filename at index %d", i)
				}
			}
		})
	}
}

func TestReadChecksumManifestInvalid(t *testing.T) {
	first := manifestLine("artifact.exe")

	tests := []struct {
		name  string
		input string
		want  error
	}{
		{"empty_manifest", "", errInvalidChecksumManifest},
		{"blank_manifest", "\n", errInvalidChecksumManifest},
		{"blank_first_line", "\n" + first, errInvalidChecksumManifest},
		{"blank_middle_line", first + "\n\n" +
			manifestLine("other.exe"), errInvalidChecksumManifest},
		{"blank_final_line", first + "\n\n", errInvalidChecksumManifest},
		{"bare_carriage_return", first + "\r", errInvalidChecksumManifest},
		{"malformed_first_entry", "invalid\n" + first, errInvalidChecksumManifest},
		{"malformed_final_entry", first + "\ninvalid", errInvalidChecksumManifest},
		{"invalid_filename", manifestLine("../artifact.exe"), errInvalidChecksumManifest},
		{"oversized_entry", manifestLine(strings.Repeat("a", 256)), errInvalidChecksumManifest},
		{"duplicate_filename", first + "\n" + first, errDuplicateManifestEntry},
		{"case_variant_duplicate", first + "\n" +
			manifestLine("ARTIFACT.exe"), errDuplicateManifestEntry},
		{"mixed_marker_duplicate", first + "\n" +
			manifestDigestFixture + " *artifact.exe", errDuplicateManifestEntry},
		{"manifest_self_reference", manifestLine("SHA256SUMS"), errManifestSelfReference},
		{"case_variant_self_reference", manifestLine("sha256sums"), errManifestSelfReference},
		{"self_reference_after_valid_entry", first + "\n" +
			manifestLine("Sha256Sums"), errManifestSelfReference},
		{"entry_count_exceeded", manifestEntriesFixture(513), errTooManyManifestEntries},
		{"manifest_size_exceeded", maximumManifestSizeFixture() + "\n", errChecksumManifestTooLarge},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := readChecksumManifest(
				strings.NewReader(test.input),
			)

			assertManifestFailure(t, got, err, test.want)
		})
	}
}

func TestReadChecksumManifestReadFailure(t *testing.T) {
	failure := errors.New("sensitive underlying read diagnostics")

	tests := []struct {
		name   string
		reader io.Reader
	}{
		{"missing_reader", nil},
		{"immediate_failure", iotest.ErrReader(failure)},
		{
			"partial_read_failure",
			io.MultiReader(
				strings.NewReader(manifestLine("artifact.exe")+"\n"),
				iotest.ErrReader(failure),
			),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := readChecksumManifest(test.reader)

			assertManifestFailure(
				t, got, err, errManifestReadFailure,
			)
		})
	}
}

func TestReadChecksumManifestBoundedRead(t *testing.T) {
	reader := strings.NewReader(strings.Repeat("a", 131072))

	got, err := readChecksumManifest(reader)

	assertManifestFailure(t, got, err, errChecksumManifestTooLarge)

	if consumed := 131072 - reader.Len(); consumed > 65537 {
		t.Errorf("reader consumed %d bytes beyond the configured bound", consumed)
	}
}

func assertManifestFailure(
	t *testing.T,
	got []manifestEntry,
	err error,
	want error,
) {
	t.Helper()

	if !errors.Is(err, want) {
		t.Fatalf("readChecksumManifest() error = %v, want %v", err, want)
	}

	if err.Error() != want.Error() {
		t.Error("readChecksumManifest() returned noncanonical diagnostics")
	}

	if got != nil {
		t.Error("readChecksumManifest() returned a partial manifest")
	}
}
