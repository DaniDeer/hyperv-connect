package artifact

import (
	"errors"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
)

func embeddedDeclaredIdentityFixture() declaredBuildMetadata {
	return declaredBuildMetadata{
		sourceRevision: expectedSourceRevisionFixture,
		sourceTree:     "de7bd80cd2958a7e9916e804e8241ce059217625",
		sourceState:    "clean",
		target:         "windows/amd64",
		cgoEnabled:     "0",
		goVersion:      "go1.26.12",
	}
}

func executableBuildIdentityFixture() *debug.BuildInfo {
	return &debug.BuildInfo{
		GoVersion: "go1.26.12",
		Path:      "github.com/DaniDeer/hyperv-connect/cmd/host",
		Main: debug.Module{
			Path:    "github.com/DaniDeer/hyperv-connect",
			Version: "(devel)",
		},
		Settings: []debug.BuildSetting{
			{Key: "-buildmode", Value: "exe"},
			{Key: "-trimpath", Value: "true"},
			{Key: "GOOS", Value: "windows"},
			{Key: "GOARCH", Value: "amd64"},
			{Key: "CGO_ENABLED", Value: "0"},
			{Key: "vcs", Value: "git"},
			{Key: "vcs.revision", Value: expectedSourceRevisionFixture},
			{Key: "vcs.modified", Value: "false"},
		},
	}
}

func replaceExecutableBuildSetting(
	t *testing.T,
	metadata *debug.BuildInfo,
	key string,
	value string,
) {
	t.Helper()

	for i := range metadata.Settings {
		if metadata.Settings[i].Key == key {
			metadata.Settings[i].Value = value
			return
		}
	}

	t.Fatalf("fixture setting %q not found", key)
}

func TestValidateExecutableBuildIdentityValid(t *testing.T) {
	tests := []struct {
		name   string
		modify func(*debug.BuildInfo, *declaredBuildMetadata)
	}{
		{
			name: "matching build identity",
		},
		{
			name: "different setting order",
			modify: func(info *debug.BuildInfo, _ *declaredBuildMetadata) {
				slices.Reverse(info.Settings)
			},
		},
		{
			name: "additional build settings",
			modify: func(info *debug.BuildInfo, _ *declaredBuildMetadata) {
				info.Settings = append(
					info.Settings,
					debug.BuildSetting{Key: "GOAMD64", Value: "v1"},
					debug.BuildSetting{Key: "-compiler", Value: "gc"},
					debug.BuildSetting{
						Key:   "vcs.time",
						Value: "2026-12-23T14:32:42Z",
					},
				)
			},
		},
		{
			name: "uppercase embedded revision",
			modify: func(info *debug.BuildInfo, _ *declaredBuildMetadata) {
				for i := range info.Settings {
					if info.Settings[i].Key == "vcs.revision" {
						info.Settings[i].Value = strings.ToUpper(
							expectedSourceRevisionFixture,
						)
					}
				}
			},
		},
		{
			name: "matching alternative Go version",
			modify: func(info *debug.BuildInfo, declared *declaredBuildMetadata) {
				info.GoVersion = "go1.26.13"
				declared.goVersion = "go1.26.13"
			},
		},
		{
			name: "module pseudo version",
			modify: func(info *debug.BuildInfo, _ *declaredBuildMetadata) {
				info.Main.Version = "v0.0.0-20261223143242-d71cdb8aa755"
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			metadata := executableBuildIdentityFixture()
			declared := embeddedDeclaredIdentityFixture()

			if test.modify != nil {
				test.modify(metadata, &declared)
			}

			if err := validateExecutableBuildIdentity(
				metadata,
				declared,
				expectedSourceRevisionFixture,
			); err != nil {
				t.Fatalf(
					"validateExecutableBuildIdentity() failed: %v",
					err,
				)
			}
		})
	}
}

func TestValidateExecutableBuildIdentityInvalid(t *testing.T) {
	tests := []struct {
		name   string
		modify func(*debug.BuildInfo, *declaredBuildMetadata)
		want   error
	}{
		{
			name: "missing module",
			modify: func(info *debug.BuildInfo, _ *declaredBuildMetadata) {
				info.Main.Path = ""
			},
			want: errUnexpectedEmbeddedModule,
		},
		{
			name: "unrelated module",
			modify: func(info *debug.BuildInfo, _ *declaredBuildMetadata) {
				info.Main.Path = "example.invalid/unrelated"
			},
			want: errUnexpectedEmbeddedModule,
		},
		{
			name: "replaced main module",
			modify: func(info *debug.BuildInfo, _ *declaredBuildMetadata) {
				info.Main.Replace = &debug.Module{
					Path: "../replacement",
				}
			},
			want: errUnexpectedEmbeddedModule,
		},
		{
			name: "missing embedded Go version",
			modify: func(info *debug.BuildInfo, _ *declaredBuildMetadata) {
				info.GoVersion = ""
			},
			want: errUnexpectedEmbeddedGoVersion,
		},
		{
			name: "different embedded Go version",
			modify: func(info *debug.BuildInfo, _ *declaredBuildMetadata) {
				info.GoVersion = "go1.26.13"
			},
			want: errUnexpectedEmbeddedGoVersion,
		},
		{
			name: "invalid embedded Go version",
			modify: func(info *debug.BuildInfo, _ *declaredBuildMetadata) {
				info.GoVersion = "invalid"
			},
			want: errUnexpectedEmbeddedGoVersion,
		},
		{
			name: "missing build settings",
			modify: func(info *debug.BuildInfo, _ *declaredBuildMetadata) {
				info.Settings = nil
			},
			want: errMissingEmbeddedBuildSetting,
		},
		{
			name: "duplicate additional setting",
			modify: func(info *debug.BuildInfo, _ *declaredBuildMetadata) {
				info.Settings = append(
					info.Settings,
					debug.BuildSetting{Key: "GOAMD64", Value: "v1"},
					debug.BuildSetting{Key: "GOAMD64", Value: "v1"},
				)
			},
			want: errDuplicateEmbeddedBuildSetting,
		},
		{
			name: "unclean declared source",
			modify: func(_ *debug.BuildInfo, declared *declaredBuildMetadata) {
				declared.sourceState = "dirty"
			},
			want: errUncleanBuildSource,
		},
		{
			name: "invalid declared source revision",
			modify: func(_ *debug.BuildInfo, declared *declaredBuildMetadata) {
				declared.sourceRevision = "invalid"
			},
			want: errInvalidDeclaredRevision,
		},
		{
			name: "inconsistent declared revision",
			modify: func(_ *debug.BuildInfo, declared *declaredBuildMetadata) {
				declared.sourceRevision = strings.Repeat("a", 40)
			},
			want: errUnexpectedSourceRevision,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			metadata := executableBuildIdentityFixture()
			declared := embeddedDeclaredIdentityFixture()

			test.modify(metadata, &declared)

			err := validateExecutableBuildIdentity(
				metadata,
				declared,
				expectedSourceRevisionFixture,
			)

			if !errors.Is(err, test.want) {
				t.Errorf(
					"validateExecutableBuildIdentity() error = %v, want %v",
					err,
					test.want,
				)
			}
		})
	}
}

func TestValidateExecutableBuildIdentityRequiredSettings(t *testing.T) {
	keys := []string{
		"-buildmode",
		"-trimpath",
		"GOOS",
		"GOARCH",
		"CGO_ENABLED",
		"vcs",
		"vcs.revision",
		"vcs.modified",
	}

	for _, key := range keys {
		t.Run("missing "+key, func(t *testing.T) {
			metadata := executableBuildIdentityFixture()

			metadata.Settings = slices.DeleteFunc(
				metadata.Settings,
				func(setting debug.BuildSetting) bool {
					return setting.Key == key
				},
			)

			err := validateExecutableBuildIdentity(
				metadata,
				embeddedDeclaredIdentityFixture(),
				expectedSourceRevisionFixture,
			)

			if !errors.Is(err, errMissingEmbeddedBuildSetting) {
				t.Errorf(
					"missing setting %q: error = %v, want %v",
					key,
					err,
					errMissingEmbeddedBuildSetting,
				)
			}
		})

		t.Run("duplicate "+key, func(t *testing.T) {
			metadata := executableBuildIdentityFixture()

			metadata.Settings = append(
				metadata.Settings,
				debug.BuildSetting{Key: key, Value: "duplicate"},
			)

			err := validateExecutableBuildIdentity(
				metadata,
				embeddedDeclaredIdentityFixture(),
				expectedSourceRevisionFixture,
			)

			if !errors.Is(err, errDuplicateEmbeddedBuildSetting) {
				t.Errorf(
					"duplicate setting %q: error = %v, want %v",
					key,
					err,
					errDuplicateEmbeddedBuildSetting,
				)
			}
		})
	}
}

func TestValidateExecutableBuildIdentitySettingValues(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
		want  error
	}{
		{
			"shared library",
			"-buildmode", "c-shared",
			errUnexpectedEmbeddedBuildSetting,
		},
		{
			"disabled trimpath",
			"-trimpath", "false",
			errUnexpectedEmbeddedBuildSetting,
		},
		{
			"Linux target",
			"GOOS", "linux",
			errUnexpectedEmbeddedBuildSetting,
		},
		{
			"ARM64 target",
			"GOARCH", "arm64",
			errUnexpectedEmbeddedBuildSetting,
		},
		{
			"enabled CGO",
			"CGO_ENABLED", "1",
			errUnexpectedEmbeddedBuildSetting,
		},
		{
			"non Git VCS",
			"vcs", "hg",
			errUnexpectedEmbeddedBuildSetting,
		},
		{
			"empty setting",
			"GOOS", "",
			errUnexpectedEmbeddedBuildSetting,
		},
		{
			"short source revision",
			"vcs.revision", "d71cdb8",
			errInvalidEmbeddedSourceRevision,
		},
		{
			"non hexadecimal revision",
			"vcs.revision", strings.Repeat("z", 40),
			errInvalidEmbeddedSourceRevision,
		},
		{
			"unexpected source revision",
			"vcs.revision", strings.Repeat("a", 40),
			errUnexpectedEmbeddedSourceRevision,
		},
		{
			"dirty build source",
			"vcs.modified", "true",
			errUncleanEmbeddedBuildSource,
		},
		{
			"invalid modified setting",
			"vcs.modified", "unknown",
			errUncleanEmbeddedBuildSource,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			metadata := executableBuildIdentityFixture()

			replaceExecutableBuildSetting(
				t,
				metadata,
				test.key,
				test.value,
			)

			err := validateExecutableBuildIdentity(
				metadata,
				embeddedDeclaredIdentityFixture(),
				expectedSourceRevisionFixture,
			)

			if !errors.Is(err, test.want) {
				t.Errorf(
					"validateExecutableBuildIdentity() error = %v, want %v",
					err,
					test.want,
				)
			}
		})
	}
}

func TestValidateExecutableBuildIdentityInvalidInputs(t *testing.T) {
	declared := embeddedDeclaredIdentityFixture()

	err := validateExecutableBuildIdentity(
		nil,
		declared,
		expectedSourceRevisionFixture,
	)

	if !errors.Is(err, errInvalidEmbeddedBuildIdentity) {
		t.Errorf(
			"nil metadata: error = %v, want %v",
			err,
			errInvalidEmbeddedBuildIdentity,
		)
	}

	err = validateExecutableBuildIdentity(
		executableBuildIdentityFixture(),
		declared,
		"invalid",
	)

	if !errors.Is(err, errInvalidExpectedRevision) {
		t.Errorf(
			"invalid expected revision: error = %v, want %v",
			err,
			errInvalidExpectedRevision,
		)
	}
}
