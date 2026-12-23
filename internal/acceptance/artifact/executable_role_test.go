package artifact

import (
	"errors"
	"runtime/debug"
	"testing"
)

type executableRoleFixture struct {
	filename    string
	packagePath string
}

// executableRoleFixtures defines the expected associations
// independently of the production artifact role mapping.
func executableRoleFixtures() []executableRoleFixture {
	return []executableRoleFixture{
		{
			filename:    "hyperv-connect-host.exe",
			packagePath: "github.com/DaniDeer/hyperv-connect/cmd/host",
		},
		{
			filename:    "hyperv-connect-acceptance.exe",
			packagePath: "github.com/DaniDeer/hyperv-connect/cmd/acceptance",
		},
		{
			filename:    "hyperv-connect-host.test.exe",
			packagePath: "github.com/DaniDeer/hyperv-connect/cmd/host",
		},
		{
			filename:    "hyperv-connect-gateway.test.exe",
			packagePath: "github.com/DaniDeer/hyperv-connect/internal/gateway.test",
		},
		{
			filename:    "hyperv-connect-dependencylog.test.exe",
			packagePath: "github.com/DaniDeer/hyperv-connect/internal/dependencylog.test",
		},
	}
}

func TestValidateExecutableRoleValid(t *testing.T) {
	for _, fixture := range executableRoleFixtures() {
		t.Run(fixture.filename, func(t *testing.T) {
			metadata := &debug.BuildInfo{
				Path: fixture.packagePath,
			}

			if err := validateExecutableRole(
				fixture.filename,
				metadata,
			); err != nil {
				t.Fatalf(
					"validateExecutableRole() failed: %v",
					err,
				)
			}
		})
	}
}

func TestValidateExecutableRoleMismatch(t *testing.T) {
	fixtures := executableRoleFixtures()

	for _, expected := range fixtures {
		for _, actual := range fixtures {
			// The production host and its regression executable
			// intentionally share an embedded package path.
			if expected.packagePath == actual.packagePath {
				continue
			}

			t.Run(
				expected.filename+"/"+actual.filename,
				func(t *testing.T) {
					metadata := &debug.BuildInfo{
						Path: actual.packagePath,
					}

					err := validateExecutableRole(
						expected.filename,
						metadata,
					)

					if !errors.Is(
						err,
						errUnexpectedExecutablePackage,
					) {
						t.Errorf(
							"validateExecutableRole() error = %v, want %v",
							err,
							errUnexpectedExecutablePackage,
						)
					}
				},
			)
		}
	}
}

func TestValidateExecutableRoleInvalidPackage(t *testing.T) {
	tests := []struct {
		name        string
		packagePath string
	}{
		{
			name:        "missing package path",
			packagePath: "",
		},
		{
			name:        "relative package path",
			packagePath: "cmd/host",
		},
		{
			name:        "unrelated module",
			packagePath: "example.invalid/hyperv-connect/cmd/host",
		},
		{
			name:        "unexpected test package suffix",
			packagePath: "github.com/DaniDeer/hyperv-connect/cmd/host.test",
		},
		{
			name:        "different package case",
			packagePath: "github.com/DaniDeer/hyperv-connect/cmd/Host",
		},
		{
			name:        "additional package suffix",
			packagePath: "github.com/DaniDeer/hyperv-connect/cmd/host-extra",
		},
		{
			name:        "trailing package whitespace",
			packagePath: "github.com/DaniDeer/hyperv-connect/cmd/host ",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			metadata := &debug.BuildInfo{
				Path: test.packagePath,
			}

			err := validateExecutableRole(
				"hyperv-connect-host.exe",
				metadata,
			)

			if !errors.Is(
				err,
				errUnexpectedExecutablePackage,
			) {
				t.Errorf(
					"validateExecutableRole() error = %v, want %v",
					err,
					errUnexpectedExecutablePackage,
				)
			}
		})
	}
}

func TestValidateExecutableRoleUnknownFilename(t *testing.T) {
	tests := []string{
		"",
		"unknown.exe",
		"hyperv-connect-guest",
		"hyperv-connect-host",
		"HYPERV-CONNECT-HOST.EXE",
		"hyperv-connect-host.EXE",
		"./hyperv-connect-host.exe",
		"../hyperv-connect-host.exe",
		"subdir/hyperv-connect-host.exe",
		"hyperv-connect-host.exe ",
		"hyperv-connect-host.exe.bak",
		"build-info.txt",
		"SHA256SUMS",
	}

	for _, filename := range tests {
		t.Run(filename, func(t *testing.T) {
			metadata := &debug.BuildInfo{
				Path: "github.com/DaniDeer/hyperv-connect/cmd/host",
			}

			err := validateExecutableRole(
				filename,
				metadata,
			)

			if !errors.Is(
				err,
				errUnknownExecutableRole,
			) {
				t.Errorf(
					"validateExecutableRole() error = %v, want %v",
					err,
					errUnknownExecutableRole,
				)
			}
		})
	}
}

func TestValidateExecutableRoleMissingMetadata(t *testing.T) {
	for _, fixture := range executableRoleFixtures() {
		t.Run(fixture.filename, func(t *testing.T) {
			err := validateExecutableRole(
				fixture.filename,
				nil,
			)

			if !errors.Is(
				err,
				errInvalidEmbeddedBuildIdentity,
			) {
				t.Errorf(
					"validateExecutableRole() error = %v, want %v",
					err,
					errInvalidEmbeddedBuildIdentity,
				)
			}
		})
	}
}
