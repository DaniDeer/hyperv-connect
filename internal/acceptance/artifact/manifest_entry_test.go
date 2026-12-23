package artifact

import (
	"errors"
	"strings"
	"testing"
)

const manifestDigestFixture = "000102030405060708090a0b0c0d0e0f" +
	"101112131415161718191a1b1c1d1e1f"

func TestParseManifestEntryValid(t *testing.T) {
	expectedDigest := [32]byte{
		0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07,
		0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
		0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17,
		0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
	}

	tests := []struct {
		name     string
		digest   string
		marker   string
		filename string
	}{
		{
			"text_marker",
			manifestDigestFixture,
			"  ",
			"hyperv-connect-host.exe",
		},
		{
			"binary_marker",
			manifestDigestFixture,
			" *",
			"hyperv-connect-host.test.exe",
		},
		{
			"uppercase_digest",
			strings.ToUpper(manifestDigestFixture),
			"  ",
			"build-info.txt",
		},
		{
			"mixed_case_digest",
			strings.ToUpper(manifestDigestFixture[:32]) +
				manifestDigestFixture[32:],
			" *",
			"README.md",
		},
		{
			"minimum_filename_length",
			manifestDigestFixture,
			"  ",
			"a",
		},
		{
			"maximum_filename_length",
			manifestDigestFixture,
			"  ",
			strings.Repeat("a", 255),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			line := test.digest + test.marker + test.filename

			got, err := parseManifestEntry(line)
			if err != nil {
				t.Fatalf("parseManifestEntry() failed: %v", err)
			}

			if got.filename != test.filename {
				t.Error("parseManifestEntry() changed the filename")
			}

			if got.digest != expectedDigest {
				t.Error("parseManifestEntry() returned an incorrect digest")
			}
		})
	}
}

func TestParseManifestEntryInvalid(t *testing.T) {
	tests := []struct {
		name string
		line string
	}{
		{"empty_line", ""},
		{"blank_line", "  "},
		{"missing_filename", manifestDigestFixture + "  "},
		{"missing_binary_filename", manifestDigestFixture + " *"},
		{"missing_separator", manifestDigestFixture + "artifact.exe"},
		{"short_digest", manifestDigestFixture[:63] + "  artifact.exe"},
		{"long_digest", manifestDigestFixture + "0  artifact.exe"},
		{"invalid_digest", strings.Repeat("g", 64) + "  artifact.exe"},
		{"signed_digest", "-" + manifestDigestFixture[:63] + "  artifact.exe"},
		{"leading_space", " " + manifestDigestFixture + "  artifact.exe"},
		{"single_space", manifestDigestFixture + " artifact.exe"},
		{"three_spaces", manifestDigestFixture + "   artifact.exe"},
		{"tab_separator", manifestDigestFixture + "\t artifact.exe"},
		{"second_marker_tab", manifestDigestFixture + " \tartifact.exe"},
		{"invalid_marker", manifestDigestFixture + " +artifact.exe"},
		{"missing_binary_separator", manifestDigestFixture + "*artifact.exe"},
		{"double_binary_marker", manifestDigestFixture + " **artifact.exe"},
		{"trailing_space", manifestDigestFixture + "  artifact.exe "},
		{"trailing_newline", manifestDigestFixture + "  artifact.exe\n"},
		{"trailing_carriage_return", manifestDigestFixture + "  artifact.exe\r"},
		{"embedded_null", manifestDigestFixture + "  artifact\x00.exe"},
		{"parent_traversal", manifestDigestFixture + "  ../artifact.exe"},
		{"absolute_path", manifestDigestFixture + "  /artifact.exe"},
		{"windows_path", manifestDigestFixture + `  C:\artifact.exe`},
		{"reserved_filename", manifestDigestFixture + "  CON.txt"},
		{"invalid_unicode_filename", manifestDigestFixture + "  artifäct.exe"},
		{"excessive_filename_length", manifestDigestFixture + "  " +
			strings.Repeat("a", 256)},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseManifestEntry(test.line)

			if !errors.Is(err, errInvalidManifestEntry) {
				t.Fatalf("parseManifestEntry() returned an unexpected error: %v", err)
			}

			if err.Error() != errInvalidManifestEntry.Error() {
				t.Error("parseManifestEntry() returned noncanonical diagnostics")
			}

			if got != (manifestEntry{}) {
				t.Error("parseManifestEntry() returned a partial entry")
			}
		})
	}
}
