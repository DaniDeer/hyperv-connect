package acceptance_test

import (
	"debug/buildinfo"
	"debug/elf"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/artifact"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func nativePackageTestInputs(t *testing.T) (string, string) {
	t.Helper()

	directory := os.Getenv("HVC_ACCEPTANCE_PACKAGE_DIR")
	revision := os.Getenv("HVC_ACCEPTANCE_PACKAGE_REVISION")

	if directory == "" && revision == "" {
		t.Skip("native package qualification requires an extracted archive")
	}

	if directory == "" || revision == "" {
		t.Fatal("incomplete native package qualification settings")
	}

	if !filepath.IsAbs(directory) ||
		filepath.Clean(directory) != directory {
		t.Fatal("invalid native package directory")
	}

	return directory, revision
}

func nativePackageTestRoot(t *testing.T, directory string) *os.Root {
	t.Helper()

	root, err := os.OpenRoot(directory)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})

	return root
}

func nativePackageTestManifest(t *testing.T, root *os.Root) map[string]bool {
	t.Helper()

	content, err := root.ReadFile("SHA256SUMS")
	if err != nil {
		t.Fatal(err)
	}

	names := make(map[string]bool)

	for _, line := range strings.Split(
		strings.TrimSuffix(string(content), "\n"),
		"\n",
	) {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			t.Fatalf("invalid checksum manifest entry: %q", line)
		}

		name := strings.TrimPrefix(fields[1], "*")

		if names[name] {
			t.Fatalf("duplicate checksum manifest entry: %q", name)
		}

		names[name] = true
	}

	return names
}

func requireNativePackageEntries(
	t *testing.T,
	root *os.Root,
	required []string,
) {
	t.Helper()

	names := nativePackageTestManifest(t, root)

	for _, name := range required {
		info, err := root.Stat(name)
		if err != nil {
			t.Errorf("missing required package entry %q: %v", name, err)

			continue
		}

		if !info.Mode().IsRegular() || !names[name] {
			t.Errorf("unqualified package entry: %q", name)
		}
	}
}

func TestNativeAcceptancePackageContents(t *testing.T) {
	directory, _ := nativePackageTestInputs(t)

	root := nativePackageTestRoot(t, directory)

	requireNativePackageEntries(
		t,
		root,
		[]string{
			"hyperv-connect-host.exe",
			"hyperv-connect-acceptance.exe",
			"hyperv-connect-acceptance",
			"hyperv-connect-host.test.exe",
			"hyperv-connect-gateway.test.exe",
			"hyperv-connect-dependencylog.test.exe",
			"host-profile.example.yaml",
			"guest-profile.example.yaml",
			"verify-profile.example.yaml",
			"build-info.txt",
		},
	)
}

func TestNativeAcceptancePackageArtifactVerification(t *testing.T) {
	directory, revision := nativePackageTestInputs(t)

	verified, err := artifact.VerifyHostArtifacts(directory, revision)
	if err != nil {
		t.Fatalf("canonical artifact verification failed: %v", err)
	}

	if verified.SourceRevision() != revision ||
		verified.Directory() != directory ||
		verified.GoVersion() != runtime.Version() {
		t.Fatal("verified artifact identity mismatch")
	}

	for _, name := range []string{
		"hyperv-connect-host.exe",
		"hyperv-connect-acceptance.exe",
		"hyperv-connect-acceptance",
		"hyperv-connect-host.test.exe",
		"hyperv-connect-gateway.test.exe",
		"hyperv-connect-dependencylog.test.exe",
	} {
		if _, ok := verified.Digest(name); !ok {
			t.Errorf("missing qualified executable digest: %s", name)
		}
	}
}

func TestNativeAcceptancePackageLinuxCLI(t *testing.T) {
	directory, revision := nativePackageTestInputs(t)

	root := nativePackageTestRoot(t, directory)

	file, err := root.Open("hyperv-connect-acceptance")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})

	executable, err := elf.NewFile(file)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := executable.Close(); err != nil {
			t.Error(err)
		}
	})

	if executable.Class != elf.ELFCLASS64 ||
		executable.Machine != elf.EM_X86_64 ||
		executable.Type != elf.ET_EXEC {
		t.Fatal("incorrect Linux acceptance executable format")
	}

	metadata, err := buildinfo.Read(file)
	if err != nil {
		t.Fatal(err)
	}

	if metadata.Path != "github.com/DaniDeer/hyperv-connect/cmd/acceptance" ||
		metadata.Main.Path != "github.com/DaniDeer/hyperv-connect" ||
		metadata.Main.Replace != nil ||
		metadata.GoVersion != runtime.Version() {
		t.Fatal("incorrect Linux acceptance executable identity")
	}

	settings := make(map[string]string)

	for _, setting := range metadata.Settings {
		if _, exists := settings[setting.Key]; exists {
			t.Fatalf("duplicate embedded build setting: %s", setting.Key)
		}

		settings[setting.Key] = setting.Value
	}

	required := map[string]string{
		"GOOS":         "linux",
		"GOARCH":       "amd64",
		"CGO_ENABLED":  "0",
		"-trimpath":    "true",
		"-buildmode":   "exe",
		"vcs":          "git",
		"vcs.revision": revision,
		"vcs.modified": "false",
	}

	for key, expected := range required {
		if settings[key] != expected {
			t.Errorf(
				"embedded setting %s = %q, want %q",
				key,
				settings[key],
				expected,
			)
		}
	}
}

func TestNativeAcceptancePackageProfiles(t *testing.T) {
	directory, _ := nativePackageTestInputs(t)

	for _, role := range []profile.Role{
		profile.RoleHost,
		profile.RoleGuest,
		profile.RoleVerify,
	} {
		t.Run(string(role), func(t *testing.T) {
			path := filepath.Join(
				directory,
				string(role)+"-profile.example.yaml",
			)

			loaded, err := profile.Load(path, role)
			if err != nil {
				t.Fatal(err)
			}

			if loaded.SchemaVersion() != 1 || loaded.Role() != role {
				t.Fatal("incorrect packaged profile identity")
			}
		})
	}
}

func TestNativeAcceptancePackageLegacyEntries(t *testing.T) {
	directory, _ := nativePackageTestInputs(t)

	root := nativePackageTestRoot(t, directory)

	requireNativePackageEntries(
		t,
		root,
		[]string{
			"host.ps1",
			"evidence.ps1",
			"evidence-test.ps1",
			"exit-evidence.ps1",
			"exit-evidence-test.ps1",
			"watch-host-exit.ps1",
			"start-host.ps1",
			"guest.sh",
			"recovery.sh",
			"start-guest.sh",
			"network-probes.py",
			"network-probes-test.py",
			"network-performance.py",
			"network-performance-test.py",
			"watch-host-performance.ps1",
			"host-performance-test.ps1",
			"recovery-test.py",
			"run-guest.sh",
			"run-guest-test.py",
			"run-host.ps1",
			"run-host-test.ps1",
			"guest-profile.example.env",
			"host-telemetry.example.yaml",
			"capacity-resources.example.yaml",
			"README.md",
		},
	)
}
