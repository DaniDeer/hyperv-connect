package artifact

import (
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

const declaredBuildHeaderFixture = `Source revision: d71cdb8aa755ea1ff62c0084a77db399c0c1da0a
Source tree: de7bd80cd2958a7e9916e804e8241ce059217625
Source state: clean
Branch: feature/hvc-at02-native-acceptance
Build timestamp: 2026-12-23T14:32:42Z
Target: windows/amd64
CGO_ENABLED: 0
go version go1.26.12 linux/amd64
`

const declaredBuildDescriptionFixture = `
=== Module graph ===
github.com/DaniDeer/hyperv-connect
golang.org/x/sys v0.50.0

=== Host binary metadata ===
hyperv-connect-host.exe: go1.26.12
	build	GOOS=windows
	build	GOARCH=amd64
	build	CGO_ENABLED=0
	build	vcs.modified=false
`

func TestReadBuildMetadataValid(t *testing.T) {
	full := declaredBuildHeaderFixture + declaredBuildDescriptionFixture

	tests := []struct {
		name  string
		input string
	}{
		{
			"existing_package_layout",
			full,
		},
		{
			"CRLF_line_endings",
			strings.ReplaceAll(full, "\n", "\r\n"),
		},
		{
			"no_final_newline",
			strings.TrimSuffix(full, "\n"),
		},
		{
			"header_only",
			declaredBuildHeaderFixture,
		},
		{
			"header_without_final_newline",
			strings.TrimSuffix(declaredBuildHeaderFixture, "\n"),
		},
		{
			"optional_descriptive_header_fields_omitted",
			strings.ReplaceAll(
				strings.ReplaceAll(
					declaredBuildHeaderFixture,
					"Branch: feature/hvc-at02-native-acceptance\n",
					"",
				),
				"Build timestamp: 2026-12-23T14:32:42Z\n",
				"",
			),
		},
	}

	expected := declaredBuildMetadata{
		sourceRevision: "d71cdb8aa755ea1ff62c0084a77db399c0c1da0a",
		sourceTree:     "de7bd80cd2958a7e9916e804e8241ce059217625",
		sourceState:    "clean",
		target:         "windows/amd64",
		cgoEnabled:     "0",
		goVersion:      "go1.26.12",
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := readBuildMetadata(
				strings.NewReader(test.input),
			)
			if err != nil {
				t.Fatalf("readBuildMetadata() failed: %v", err)
			}

			if got != expected {
				t.Error("readBuildMetadata() returned incorrect declarations")
			}
		})
	}
}

func TestReadBuildMetadataDeclaredValues(t *testing.T) {
	input := strings.ReplaceAll(
		declaredBuildHeaderFixture,
		"Source state: clean",
		"Source state: dirty",
	)

	input = strings.ReplaceAll(
		input,
		"Target: windows/amd64",
		"Target: linux/amd64",
	)

	input = strings.ReplaceAll(
		input,
		"CGO_ENABLED: 0",
		"CGO_ENABLED: 1",
	)

	got, err := readBuildMetadata(
		iotest.OneByteReader(strings.NewReader(input)),
	)
	if err != nil {
		t.Fatalf("readBuildMetadata() failed: %v", err)
	}

	if got.sourceState != "dirty" ||
		got.target != "linux/amd64" ||
		got.cgoEnabled != "1" {
		t.Error("readBuildMetadata() modified declared values")
	}
}

func TestReadBuildMetadataMissingDeclarations(t *testing.T) {
	required := []string{
		"Source revision: d71cdb8aa755ea1ff62c0084a77db399c0c1da0a",
		"Source tree: de7bd80cd2958a7e9916e804e8241ce059217625",
		"Source state: clean",
		"Target: windows/amd64",
		"CGO_ENABLED: 0",
		"go version go1.26.12 linux/amd64",
	}

	for _, declaration := range required {
		t.Run(declaration, func(t *testing.T) {
			input := strings.Replace(
				declaredBuildHeaderFixture,
				declaration+"\n",
				"",
				1,
			)

			got, err := readBuildMetadata(
				strings.NewReader(input + declaredBuildDescriptionFixture),
			)

			assertBuildMetadataFailure(
				t, got, err, errInvalidBuildMetadata,
			)
		})
	}
}

func TestReadBuildMetadataDuplicateDeclarations(t *testing.T) {
	duplicates := []string{
		"Source revision: d71cdb8aa755ea1ff62c0084a77db399c0c1da0a",
		"Source tree: de7bd80cd2958a7e9916e804e8241ce059217625",
		"Source state: clean",
		"Target: windows/amd64",
		"CGO_ENABLED: 0",
		"go version go1.26.12 linux/amd64",
	}

	for _, duplicate := range duplicates {
		t.Run(duplicate, func(t *testing.T) {
			input := declaredBuildHeaderFixture + duplicate + "\n"

			got, err := readBuildMetadata(
				strings.NewReader(input),
			)

			assertBuildMetadataFailure(
				t, got, err, errInvalidBuildMetadata,
			)
		})
	}
}

func TestReadBuildMetadataInvalid(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"empty_metadata", ""},
		{"blank_metadata", "\n"},
		{"description_only", declaredBuildDescriptionFixture},
		{
			"empty_source_revision",
			strings.Replace(
				declaredBuildHeaderFixture,
				"d71cdb8aa755ea1ff62c0084a77db399c0c1da0a",
				"",
				1,
			),
		},
		{
			"empty_source_state",
			strings.Replace(
				declaredBuildHeaderFixture,
				"Source state: clean",
				"Source state: ",
				1,
			),
		},
		{
			"malformed_target_separator",
			strings.Replace(
				declaredBuildHeaderFixture,
				"Target: windows/amd64",
				"Target:windows/amd64",
				1,
			),
		},
		{
			"leading_declaration_space",
			" " + declaredBuildHeaderFixture,
		},
		{
			"trailing_value_space",
			strings.Replace(
				declaredBuildHeaderFixture,
				"Source state: clean",
				"Source state: clean ",
				1,
			),
		},
		{
			"embedded_null",
			strings.Replace(
				declaredBuildHeaderFixture,
				"Source state: clean",
				"Source state: clean\x00",
				1,
			),
		},
		{
			"malformed_go_version",
			strings.Replace(
				declaredBuildHeaderFixture,
				"go version go1.26.12 linux/amd64",
				"go version go1.26.12",
				1,
			),
		},
		{
			"bare_carriage_return",
			strings.TrimSuffix(declaredBuildHeaderFixture, "\n") + "\r",
		},
		{
			"conflicting_revision",
			declaredBuildHeaderFixture +
				"Source revision: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n",
		},
		{
			"unknown_header_field",
			declaredBuildHeaderFixture +
				"Unknown declaration: value\n",
		},
		{
			"required_declaration_inside_description",
			strings.Replace(
				declaredBuildHeaderFixture,
				"Source state: clean\n",
				"",
				1,
			) + declaredBuildDescriptionFixture +
				"Source state: clean\n",
		},
		{
			"duplicate_declaration_inside_description",
			declaredBuildHeaderFixture +
				declaredBuildDescriptionFixture +
				"Source state: clean\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := readBuildMetadata(
				strings.NewReader(test.input),
			)

			assertBuildMetadataFailure(
				t, got, err, errInvalidBuildMetadata,
			)
		})
	}
}

func TestReadBuildMetadataReadFailure(t *testing.T) {
	failure := errors.New("sensitive underlying metadata diagnostics")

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
				strings.NewReader(declaredBuildHeaderFixture),
				iotest.ErrReader(failure),
			),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := readBuildMetadata(test.reader)

			assertBuildMetadataFailure(
				t, got, err, errBuildMetadataReadFailure,
			)
		})
	}
}

func TestReadBuildMetadataSizeLimit(t *testing.T) {
	prefix := declaredBuildHeaderFixture + "\n=== Module graph ===\n"

	maximum := prefix + strings.Repeat(
		"x", 1048576-len(prefix),
	)

	t.Run("maximum_size", func(t *testing.T) {
		got, err := readBuildMetadata(
			strings.NewReader(maximum),
		)
		if err != nil {
			t.Fatalf("readBuildMetadata() failed: %v", err)
		}

		if got.sourceState != "clean" {
			t.Error("maximum-sized metadata lost required declarations")
		}
	})

	t.Run("size_limit_exceeded", func(t *testing.T) {
		got, err := readBuildMetadata(
			strings.NewReader(maximum + "x"),
		)

		assertBuildMetadataFailure(
			t, got, err, errBuildMetadataTooLarge,
		)
	})

	t.Run("bounded_data_consumption", func(t *testing.T) {
		reader := strings.NewReader(
			strings.Repeat("x", 2097152),
		)

		got, err := readBuildMetadata(reader)

		assertBuildMetadataFailure(
			t, got, err, errBuildMetadataTooLarge,
		)

		if consumed := 2097152 - reader.Len(); consumed > 1048577 {
			t.Errorf("metadata reader consumed %d bytes beyond its bound", consumed)
		}
	})
}

func assertBuildMetadataFailure(
	t *testing.T,
	got declaredBuildMetadata,
	err error,
	want error,
) {
	t.Helper()

	if !errors.Is(err, want) {
		t.Fatalf("readBuildMetadata() error = %v, want %v", err, want)
	}

	if err.Error() != want.Error() {
		t.Error("readBuildMetadata() returned noncanonical diagnostics")
	}

	if got != (declaredBuildMetadata{}) {
		t.Error("readBuildMetadata() returned partial metadata")
	}
}
