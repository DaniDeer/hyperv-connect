package acceptance_test

import (
	"bytes"
	"embed"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

//go:embed host-profile.example.yaml guest-profile.example.yaml verify-profile.example.yaml
var exampleProfiles embed.FS

func profileExamples() []struct {
	name string
	role profile.Role
} {
	return []struct {
		name string
		role profile.Role
	}{
		{"host-profile.example.yaml", profile.RoleHost},
		{"guest-profile.example.yaml", profile.RoleGuest},
		{"verify-profile.example.yaml", profile.RoleVerify},
	}
}

func TestNativeAcceptanceProfileExamples(t *testing.T) {
	for _, example := range profileExamples() {
		t.Run(example.name, func(t *testing.T) {
			data, err := exampleProfiles.ReadFile(example.name)
			if err != nil {
				t.Fatalf("read embedded example: %v", err)
			}

			base := t.TempDir()

			decoded, err := profile.Decode(
				bytes.NewReader(data),
				base,
				example.role,
			)
			if err != nil {
				t.Fatalf("Decode() failed: %v", err)
			}

			assertProfileInvariants(t, decoded, example.role)

			if decoded.Mode() != profile.ModeStandard {
				t.Error("example profile has unexpected mode")
			}

			path := filepath.Join(base, example.name)

			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatalf("write temporary profile: %v", err)
			}

			loaded, err := profile.Load(path, example.role)
			if err != nil {
				t.Fatalf("Load() failed: %v", err)
			}

			if loaded != decoded {
				t.Error("Load() and Decode() returned different profiles")
			}

			if _, err := os.Stat(filepath.Join(base, "artifacts")); !errors.Is(
				err,
				os.ErrNotExist,
			) {
				t.Error("profile loading unexpectedly created artifacts")
			}

			if _, err := os.Stat(filepath.Join(base, "guest-acceptance")); !errors.Is(
				err,
				os.ErrNotExist,
			) {
				t.Error("profile loading unexpectedly created guest evidence")
			}
		})
	}
}

func TestNativeAcceptanceProfileRoleIsolation(t *testing.T) {
	roles := []profile.Role{
		profile.RoleHost,
		profile.RoleGuest,
		profile.RoleVerify,
	}

	for _, example := range profileExamples() {
		data, err := exampleProfiles.ReadFile(example.name)
		if err != nil {
			t.Fatalf("read embedded example: %v", err)
		}

		for _, role := range roles {
			if role == example.role {
				continue
			}

			t.Run(example.name+"/"+string(role), func(t *testing.T) {
				got, err := profile.Decode(
					bytes.NewReader(data),
					t.TempDir(),
					role,
				)

				if !errors.Is(err, profile.ErrInvalidProfile) {
					t.Fatalf("expected invalid profile error, got %v", err)
				}

				if got != (profile.Profile{}) {
					t.Error("role mismatch returned a partial profile")
				}
			})
		}
	}
}

func assertProfileInvariants(
	t *testing.T,
	value profile.Profile,
	expectedRole profile.Role,
) {
	t.Helper()

	if value.SchemaVersion() != 1 {
		t.Error("unexpected profile schema version")
	}

	if value.Role() != expectedRole {
		t.Error("profile role does not match expected role")
	}

	switch value.Mode() {
	case profile.ModeStandard, profile.ModeCapacity:
	default:
		t.Error("unsupported mode in validated profile")
	}

	host, hasHost := value.Host()
	guest, hasGuest := value.Guest()
	verify, hasVerify := value.Verify()

	switch expectedRole {
	case profile.RoleHost:
		if !hasHost || hasGuest || hasVerify {
			t.Error("invalid host profile ownership")
		}

		if !filepath.IsAbs(host.ArtifactDirectory) {
			t.Error("host directory is not absolute")
		}

	case profile.RoleGuest:
		if hasHost || !hasGuest || hasVerify {
			t.Error("invalid guest profile ownership")
		}

		if !filepath.IsAbs(guest.ReportDirectory) {
			t.Error("guest directory is not absolute")
		}

	case profile.RoleVerify:
		if hasHost || hasGuest || !hasVerify {
			t.Error("invalid verification profile ownership")
		}

		if !filepath.IsAbs(verify.ArtifactDirectory) ||
			!filepath.IsAbs(verify.HostEvidenceDirectory) ||
			!filepath.IsAbs(verify.GuestEvidenceDirectory) {
			t.Error("verification directory is not absolute")
		}

	default:
		t.Error("unsupported role in validated profile")
	}
}

func FuzzNativeAcceptanceProfileDecode(f *testing.F) {
	for _, example := range profileExamples() {
		data, err := exampleProfiles.ReadFile(example.name)
		if err != nil {
			f.Fatalf("read embedded example: %v", err)
		}

		f.Add(data, string(example.role))
	}

	f.Add([]byte(""), "host")
	f.Add([]byte("role: null"), "guest")
	f.Add([]byte("role: host\nrole: guest"), "host")
	f.Add([]byte("role: [guest"), "guest")
	f.Add([]byte("first: &value host\nsecond: *value"), "verify")
	f.Add([]byte("schemaVersion: 1\nrole: unknown"), "unknown")

	base := f.TempDir()

	f.Fuzz(func(t *testing.T, data []byte, role string) {
		expectedRole := profile.Role(role)

		got, err := profile.Decode(
			bytes.NewReader(data),
			base,
			expectedRole,
		)

		if err != nil {
			if !errors.Is(err, profile.ErrInvalidProfile) {
				t.Fatalf("unexpected error classification: %v", err)
			}

			if got != (profile.Profile{}) {
				t.Error("invalid input returned a partial profile")
			}

			return
		}

		assertProfileInvariants(t, got, expectedRole)
	})
}
