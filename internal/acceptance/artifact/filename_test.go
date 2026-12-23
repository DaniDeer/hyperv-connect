package artifact

import (
	"strings"
	"testing"
)

func TestValidArtifactFilename(t *testing.T) {
	tests := []struct {
		name     string
		filename string
	}{
		{"production_host", "hyperv-connect-host.exe"},
		{"acceptance_cli", "hyperv-connect-acceptance.exe"},
		{"regression_executable", "hyperv-connect-gateway.test.exe"},
		{"build_metadata", "build-info.txt"},
		{"uppercase_filename", "README.md"},
		{"numeric_prefix", "20261223-build.txt"},
		{"underscore", "host_profile.yaml"},
		{"multiple_extensions", "artifact.tar.gz"},
		{"single_character", "a"},
		{"single_digit", "1"},
		{"internal_consecutive_dots", "artifact..exe"},
		{"device_name_prefix", "console.txt"},
		{"device_name_suffix", "artifact.CON"},
		{"maximum_length", strings.Repeat("a", 255)},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if !isValidArtifactFilename(test.filename) {
				t.Error("valid artifact filename rejected")
			}
		})
	}
}

func TestInvalidArtifactFilename(t *testing.T) {
	tests := []struct {
		name     string
		filename string
	}{
		{"empty_filename", ""},
		{"current_directory", "."},
		{"parent_directory", ".."},
		{"hidden_filename", ".artifact"},
		{"leading_hyphen", "-artifact"},
		{"leading_underscore", "_artifact"},
		{"trailing_dot", "artifact."},
		{"trailing_multiple_dots", "artifact.."},
		{"leading_space", " artifact.exe"},
		{"trailing_space", "artifact.exe "},
		{"internal_space", "host artifact.exe"},
		{"forward_slash", "directory/artifact.exe"},
		{"backslash", `directory\artifact.exe`},
		{"forward_parent_traversal", "../artifact.exe"},
		{"backward_parent_traversal", `..\artifact.exe`},
		{"absolute_unix_path", "/artifact.exe"},
		{"absolute_windows_path", `C:\artifact.exe`},
		{"drive_relative_path", "C:artifact.exe"},
		{"root_relative_windows_path", `\artifact.exe`},
		{"unc_path", `\\server\share\artifact.exe`},
		{"alternate_data_stream", "artifact.exe:stream"},
		{"wildcard", "artifact*.exe"},
		{"question_mark", "artifact?.exe"},
		{"quotation_mark", "artifact\".exe"},
		{"less_than", "artifact<.exe"},
		{"greater_than", "artifact>.exe"},
		{"pipe", "artifact|.exe"},
		{"percent_character", "artifact%.exe"},
		{"dollar_character", "artifact$.exe"},
		{"null_character", "artifact\x00.exe"},
		{"newline_character", "artifact\n.exe"},
		{"carriage_return", "artifact\r.exe"},
		{"tab_character", "artifact\t.exe"},
		{"delete_character", "artifact\x7f.exe"},
		{"unicode_letter", "artifäct.exe"},
		{"unicode_separator", "artifact／name.exe"},
		{"reserved_console", "CON"},
		{"reserved_console_extension", "con.txt"},
		{"reserved_printer", "PRN"},
		{"reserved_auxiliary", "AuX.exe"},
		{"reserved_null", "nul"},
		{"reserved_serial_zero", "COM0"},
		{"reserved_serial_first", "com1.exe"},
		{"reserved_serial_last", "COM9.log"},
		{"reserved_parallel_zero", "LPT0"},
		{"reserved_parallel_first", "lpt1.txt"},
		{"reserved_parallel_last", "LpT9.exe"},
		{"reserved_multiple_extensions", "CON.archive.tar"},
		{"excessive_length", strings.Repeat("a", 256)},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if isValidArtifactFilename(test.filename) {
				t.Error("invalid artifact filename accepted")
			}
		})
	}
}
