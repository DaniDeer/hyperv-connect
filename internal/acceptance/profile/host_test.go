package profile

import (
	"errors"
	"strings"
	"testing"
)

const testHostRevision = "0123456789abcdef0123456789abcdef01234567"

func validHostDeclaration() *declaredHost {
	return &declaredHost{
		ArtifactDirectory: "./artifacts",
		ExpectedRevision:  testHostRevision,
		ProductionConfig:  "config.local.yaml",
		Evidence: &declaredHostEvidence{
			ConsoleLog: "host-acceptance.log",
			FileLog:    "host-managed.jsonl",
		},
	}
}

func validHostValue() HostProfile {
	return HostProfile{
		ArtifactDirectory: "./artifacts",
		ExpectedRevision:  testHostRevision,
		ProductionConfig:  "config.local.yaml",
		Evidence: HostEvidenceProfile{
			ConsoleLog: "host-acceptance.log",
			FileLog:    "host-managed.jsonl",
		},
	}
}

func TestValidateHostProfileValid(t *testing.T) {
	tests := []struct {
		name   string
		change func(*declaredHost, *HostProfile)
	}{
		{
			name: "standard_settings",
		},
		{
			name: "uppercase_revision",
			change: func(p *declaredHost, _ *HostProfile) {
				p.ExpectedRevision = declaredString(
					strings.ToUpper(testHostRevision),
				)
			},
		},
		{
			name: "directory_with_spaces",
			change: func(p *declaredHost, want *HostProfile) {
				p.ArtifactDirectory = "./local artifacts"
				want.ArtifactDirectory = "./local artifacts"
			},
		},
		{
			name: "safe_filename_characters",
			change: func(p *declaredHost, want *HostProfile) {
				p.ProductionConfig = "Config_01.local-YAML"
				want.ProductionConfig = "Config_01.local-YAML"
			},
		},
		{
			name: "maximum_filename_length",
			change: func(p *declaredHost, want *HostProfile) {
				name := strings.Repeat("a", 255)
				p.ProductionConfig = declaredString(name)
				want.ProductionConfig = name
			},
		},
		{
			name: "maximum_derived_filename_length",
			change: func(p *declaredHost, want *HostProfile) {
				name := strings.Repeat(
					"a",
					255-len(".observer.ready"),
				)

				p.Evidence.ConsoleLog = declaredString(name)
				want.Evidence.ConsoleLog = name
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			declared := validHostDeclaration()
			want := validHostValue()

			if test.change != nil {
				test.change(declared, &want)
			}

			got, err := validateHostProfile(declared)
			if err != nil {
				t.Fatalf("validateHostProfile() failed: %v", err)
			}

			if got != want {
				t.Error("validated host profile did not match expected value")
			}
		})
	}
}

func TestValidateHostProfileMissing(t *testing.T) {
	got, err := validateHostProfile(nil)

	if !errors.Is(err, errHostFields) {
		t.Fatalf("unexpected error: %v", err)
	}

	if got != (HostProfile{}) {
		t.Error("missing host settings returned partial configuration")
	}
}

func TestValidateHostProfileInvalid(t *testing.T) {
	tests := []struct {
		name   string
		change func(*declaredHost)
		want   error
	}{
		{
			"missing_evidence",
			func(p *declaredHost) { p.Evidence = nil },
			errHostFields,
		},
		{
			"missing_artifact_directory",
			func(p *declaredHost) { p.ArtifactDirectory = "" },
			errProfileDirectory,
		},
		{
			"blank_artifact_directory",
			func(p *declaredHost) { p.ArtifactDirectory = " " },
			errProfileDirectory,
		},
		{
			"control_character_directory",
			func(p *declaredHost) { p.ArtifactDirectory = "local\npath" },
			errProfileDirectory,
		},
		{
			"missing_revision",
			func(p *declaredHost) { p.ExpectedRevision = "" },
			errProfileRevision,
		},
		{
			"short_revision",
			func(p *declaredHost) { p.ExpectedRevision = "b9b573b" },
			errProfileRevision,
		},
		{
			"nonhex_revision",
			func(p *declaredHost) {
				p.ExpectedRevision = declaredString(strings.Repeat("z", 40))
			},
			errProfileRevision,
		},
		{
			"missing_production_config",
			func(p *declaredHost) { p.ProductionConfig = "" },
			errHostFilename,
		},
		{
			"missing_console_log",
			func(p *declaredHost) { p.Evidence.ConsoleLog = "" },
			errHostFilename,
		},
		{
			"missing_file_log",
			func(p *declaredHost) { p.Evidence.FileLog = "" },
			errHostFilename,
		},
		{
			"relative_traversal",
			func(p *declaredHost) { p.ProductionConfig = "../config.yaml" },
			errHostFilename,
		},
		{
			"windows_absolute_path",
			func(p *declaredHost) { p.ProductionConfig = `C:\config.yaml` },
			errHostFilename,
		},
		{
			"forward_slash",
			func(p *declaredHost) { p.ProductionConfig = "dir/config.yaml" },
			errHostFilename,
		},
		{
			"backslash",
			func(p *declaredHost) { p.ProductionConfig = `dir\config.yaml` },
			errHostFilename,
		},
		{
			"alternate_data_stream",
			func(p *declaredHost) { p.Evidence.ConsoleLog = "host.log:stream" },
			errHostFilename,
		},
		{
			"trailing_dot",
			func(p *declaredHost) { p.Evidence.ConsoleLog = "host.log." },
			errHostFilename,
		},
		{
			"trailing_space",
			func(p *declaredHost) { p.Evidence.ConsoleLog = "host.log " },
			errHostFilename,
		},
		{
			"leading_underscore",
			func(p *declaredHost) { p.ProductionConfig = "_config.yaml" },
			errHostFilename,
		},
		{
			"non_ascii_filename",
			func(p *declaredHost) { p.ProductionConfig = "konfigüration.yaml" },
			errHostFilename,
		},
		{
			"reserved_con",
			func(p *declaredHost) { p.ProductionConfig = "CON.txt" },
			errHostFilename,
		},
		{
			"reserved_prn",
			func(p *declaredHost) { p.ProductionConfig = "prn" },
			errHostFilename,
		},
		{
			"reserved_aux",
			func(p *declaredHost) { p.Evidence.FileLog = "AUX.log" },
			errHostFilename,
		},
		{
			"reserved_nul",
			func(p *declaredHost) { p.Evidence.FileLog = "nul.log" },
			errHostFilename,
		},
		{
			"reserved_com",
			func(p *declaredHost) { p.Evidence.FileLog = "COM1.log" },
			errHostFilename,
		},
		{
			"reserved_lpt",
			func(p *declaredHost) { p.Evidence.FileLog = "LPT0.log" },
			errHostFilename,
		},
		{
			"oversized_filename",
			func(p *declaredHost) {
				p.ProductionConfig = declaredString(strings.Repeat("a", 256))
			},
			errHostFilename,
		},
		{
			"oversized_derived_filename",
			func(p *declaredHost) {
				p.Evidence.ConsoleLog = declaredString(
					strings.Repeat("a", 255-len(".observer.ready")+1),
				)
			},
			errHostFilename,
		},
		{
			"identical_logs",
			func(p *declaredHost) {
				p.Evidence.FileLog = p.Evidence.ConsoleLog
			},
			errHostCollision,
		},
		{
			"case_insensitive_log_collision",
			func(p *declaredHost) {
				p.Evidence.FileLog = declaredString(
					strings.ToUpper(string(p.Evidence.ConsoleLog)),
				)
			},
			errHostCollision,
		},
		{
			"production_config_collision",
			func(p *declaredHost) {
				p.Evidence.FileLog = p.ProductionConfig
			},
			errHostCollision,
		},
		{
			"derived_exit_report_collision",
			func(p *declaredHost) {
				p.Evidence.FileLog = p.Evidence.ConsoleLog + ".exit.json"
			},
			errHostCollision,
		},
		{
			"derived_observer_report_collision",
			func(p *declaredHost) {
				p.Evidence.FileLog = p.Evidence.ConsoleLog + ".observer.ready"
			},
			errHostCollision,
		},
		{
			"manifest_collision",
			func(p *declaredHost) { p.ProductionConfig = "SHA256SUMS" },
			errHostCollision,
		},
		{
			"build_metadata_collision",
			func(p *declaredHost) { p.Evidence.FileLog = "Build-Info.txt" },
			errHostCollision,
		},
		{
			"connector_binary_collision",
			func(p *declaredHost) {
				p.Evidence.FileLog = "hyperv-connect-host.exe"
			},
			errHostCollision,
		},
		{
			"regression_report_collision",
			func(p *declaredHost) { p.Evidence.FileLog = "host-regression.tap" },
			errHostCollision,
		},
		{
			"acceptance_report_collision",
			func(p *declaredHost) { p.Evidence.FileLog = "HOST-ACCEPTANCE.TAP" },
			errHostCollision,
		},
		{
			"sensitive_invalid_filename",
			func(p *declaredHost) {
				p.ProductionConfig = "../nonpublic-config.yaml"
			},
			errHostFilename,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			declared := validHostDeclaration()
			test.change(declared)

			got, err := validateHostProfile(declared)

			if !errors.Is(err, test.want) {
				t.Fatalf("unexpected validation error: %v", err)
			}

			if !errors.Is(err, ErrInvalidProfile) {
				t.Error("expected invalid profile classification")
			}

			if got != (HostProfile{}) {
				t.Error("invalid host input returned partial configuration")
			}

			if strings.Contains(err.Error(), "nonpublic-") {
				t.Error("host diagnostic exposed private information")
			}
		})
	}
}
