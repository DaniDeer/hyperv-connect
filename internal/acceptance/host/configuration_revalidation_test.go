package host

import (
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
)

func configurationRevalidationFixture(
	t *testing.T,
) (hostPreflight, string, string) {
	t.Helper()

	directory := t.TempDir()

	document := productionConfigurationFixture +
		"\n" + hostPreflightTelemetryFixture

	settings := hostPreflightProfile(t, directory)

	writeHostPreflightConfiguration(
		t,
		directory,
		document,
	)

	preflight, err := prepareHostPreflight(
		settings,
		func() error {
			return nil
		},
	)
	if err != nil {
		t.Fatalf("prepareHostPreflight() failed: %v", err)
	}

	return preflight, directory, document
}

func TestProductionConfigurationRevalidationIdentity(t *testing.T) {
	preflight, _, document := configurationRevalidationFixture(t)

	expected := sha256.Sum256([]byte(document))

	if preflight.configurationDigest != expected {
		t.Error("preflight did not preserve configuration content identity")
	}
}

func TestProductionConfigurationRevalidationValid(t *testing.T) {
	preflight, _, _ := configurationRevalidationFixture(t)

	if err := revalidateProductionConfiguration(preflight); err != nil {
		t.Fatalf("revalidateProductionConfiguration() failed: %v", err)
	}
}

func TestProductionConfigurationRevalidationChanged(t *testing.T) {
	tests := []struct {
		name   string
		modify func(string) string
		want   error
	}{
		{
			name: "changed configuration comment",
			modify: func(document string) string {
				return document + "\n# changed configuration\n"
			},
			want: errProductionConfigurationChanged,
		},
		{
			name: "changed authorized virtual machine",
			modify: func(document string) string {
				return strings.Replace(
					document,
					"11111111-1111-1111-1111-111111111111",
					"22222222-2222-2222-2222-222222222222",
					1,
				)
			},
			want: errProductionConfigurationChanged,
		},
		{
			name: "changed telemetry interval",
			modify: func(document string) string {
				return strings.Replace(
					document,
					"interval: 10s",
					"interval: 20s",
					1,
				)
			},
			want: errProductionConfigurationChanged,
		},
		{
			name: "invalid replacement configuration",
			modify: func(_ string) string {
				return "invalid configuration: ["
			},
			want: errInvalidProductionConfiguration,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			preflight, directory, document :=
				configurationRevalidationFixture(t)

			writeHostPreflightConfiguration(
				t,
				directory,
				test.modify(document),
			)

			err := revalidateProductionConfiguration(preflight)

			if !errors.Is(err, test.want) {
				t.Errorf(
					"revalidateProductionConfiguration() error = %v, want %v",
					err,
					test.want,
				)
			}
		})
	}
}

func TestProductionConfigurationRevalidationUnavailable(t *testing.T) {
	var zero hostPreflight

	err := revalidateProductionConfiguration(zero)

	if !errors.Is(err, errProductionConfigurationUnavailable) {
		t.Errorf(
			"revalidateProductionConfiguration() error = %v, want %v",
			err,
			errProductionConfigurationUnavailable,
		)
	}
}
