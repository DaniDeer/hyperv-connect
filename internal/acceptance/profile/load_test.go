package profile

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeTestProfile(t *testing.T, path, input string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(input), 0o600); err != nil {
		t.Fatalf("write profile fixture: %v", err)
	}
}

func TestLoadProfileValid(t *testing.T) {
	tests := []struct {
		name  string
		input string
		role  Role
	}{
		{"host", declaredHostYAML, RoleHost},
		{"guest", declaredGuestYAML, RoleGuest},
		{"verify", declaredVerifyYAML, RoleVerify},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			base := t.TempDir()
			path := filepath.Join(base, "profile.yaml")

			writeTestProfile(t, path, test.input)

			got, err := Load(path, test.role)
			if err != nil {
				t.Fatalf("Load() failed: %v", err)
			}

			want, err := Decode(
				strings.NewReader(test.input),
				base,
				test.role,
			)
			if err != nil {
				t.Fatalf("Decode() failed: %v", err)
			}

			if got != want {
				t.Error("loaded profile differs from directly decoded profile")
			}
		})
	}
}

func TestLoadProfileRelativePath(t *testing.T) {
	base := t.TempDir()
	t.Chdir(base)

	writeTestProfile(t, "host.yaml", declaredHostYAML)

	got, err := Load("host.yaml", RoleHost)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	host, ok := got.Host()

	if !ok || host.ArtifactDirectory != filepath.Join(base, "artifacts") {
		t.Error("relative profile path resolved incorrectly")
	}
}

func TestLoadProfileInvalid(t *testing.T) {
	base := t.TempDir()

	badYAML := filepath.Join(base, "bad.yaml")
	oversized := filepath.Join(base, "large.yaml")
	valid := filepath.Join(base, "host.yaml")

	writeTestProfile(t, badYAML, "role: [host")
	writeTestProfile(t, oversized, strings.Repeat("a", 64*1024+1))
	writeTestProfile(t, valid, declaredHostYAML)

	tests := []struct {
		name string
		path string
		role Role
		want error
	}{
		{"empty_path", "", RoleHost, errProfileFile},
		{"blank_path", " ", RoleHost, errProfileFile},
		{"control_character_path", "invalid\npath", RoleHost, errProfileFile},
		{
			"missing_file",
			filepath.Join(base, "nonpublic-file.yaml"),
			RoleHost,
			errProfileFile,
		},
		{"directory", base, RoleHost, errProfileFile},
		{"invalid_yaml", badYAML, RoleHost, errProfileYAML},
		{"oversized_file", oversized, RoleHost, errProfileTooLarge},
		{"role_mismatch", valid, RoleGuest, errProfileRole},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := Load(test.path, test.role)

			if !errors.Is(err, test.want) {
				t.Fatalf("unexpected loading error: %v", err)
			}

			if !errors.Is(err, ErrInvalidProfile) {
				t.Error("expected invalid profile classification")
			}

			if got != (Profile{}) {
				t.Error("failed loading returned a partial profile")
			}

			if strings.Contains(err.Error(), "nonpublic-") {
				t.Error("loading error exposed a private path")
			}
		})
	}
}

func TestLoadProfileRejectsSymlink(t *testing.T) {
	base := t.TempDir()

	target := filepath.Join(base, "target.yaml")
	link := filepath.Join(base, "link.yaml")

	writeTestProfile(t, target, declaredHostYAML)

	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symbolic link creation unavailable: %v", err)
		}

		t.Fatalf("create symbolic link: %v", err)
	}

	got, err := Load(link, RoleHost)

	if !errors.Is(err, errProfileFile) {
		t.Fatalf("unexpected loading error: %v", err)
	}

	if got != (Profile{}) {
		t.Error("symbolic link returned a profile")
	}
}

type trackedProfileFile struct {
	reader   io.Reader
	info     os.FileInfo
	statErr  error
	closeErr error
	reads    int
	closes   int
}

func (f *trackedProfileFile) Read(data []byte) (int, error) {
	f.reads++
	return f.reader.Read(data)
}

func (f *trackedProfileFile) Stat() (os.FileInfo, error) {
	return f.info, f.statErr
}

func (f *trackedProfileFile) Close() error {
	f.closes++
	return f.closeErr
}

func TestDecodeOpenedProfileLifecycle(t *testing.T) {
	base := t.TempDir()

	first := filepath.Join(base, "first.yaml")
	second := filepath.Join(base, "second.yaml")

	writeTestProfile(t, first, declaredHostYAML)
	writeTestProfile(t, second, declaredHostYAML)

	expected, err := os.Stat(first)
	if err != nil {
		t.Fatal(err)
	}

	other, err := os.Stat(second)
	if err != nil {
		t.Fatal(err)
	}

	directory, err := os.Stat(base)
	if err != nil {
		t.Fatal(err)
	}

	privateError := errors.New("nonpublic-file-operation-error")

	tests := []struct {
		name     string
		input    string
		info     os.FileInfo
		statErr  error
		closeErr error
		want     error
		wantAlso error
		read     bool
	}{
		{
			name:  "successful_decode_and_close",
			input: declaredHostYAML,
			info:  expected,
			read:  true,
		},
		{
			name:  "invalid_profile",
			input: "role: [host",
			info:  expected,
			want:  errProfileYAML,
			read:  true,
		},
		{
			name:     "close_failure",
			input:    declaredHostYAML,
			info:     expected,
			closeErr: privateError,
			want:     errProfileFileClose,
			read:     true,
		},
		{
			name:     "decode_and_close_failure",
			input:    "role: [host",
			info:     expected,
			closeErr: privateError,
			want:     errProfileYAML,
			wantAlso: errProfileFileClose,
			read:     true,
		},
		{
			name:    "stat_failure",
			input:   declaredHostYAML,
			statErr: privateError,
			want:    errProfileFile,
		},
		{
			name:  "changed_file_identity",
			input: declaredHostYAML,
			info:  other,
			want:  errProfileFile,
		},
		{
			name:  "nonregular_opened_file",
			input: declaredHostYAML,
			info:  directory,
			want:  errProfileFile,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			file := &trackedProfileFile{
				reader:   strings.NewReader(test.input),
				info:     test.info,
				statErr:  test.statErr,
				closeErr: test.closeErr,
			}

			got, err := decodeOpenedProfile(
				file,
				expected,
				base,
				RoleHost,
			)

			if !errors.Is(err, test.want) {
				t.Errorf("unexpected decoding error: %v", err)
			}

			if test.wantAlso != nil &&
				!errors.Is(err, test.wantAlso) {
				t.Error("secondary error classification was lost")
			}

			if test.want != nil && got != (Profile{}) {
				t.Error("failed decoding returned a partial profile")
			}

			if test.want == nil && got.Role() != RoleHost {
				t.Error("successful decoding returned an invalid profile")
			}

			if file.closes != 1 {
				t.Errorf("file closed %d times, want 1", file.closes)
			}

			if (file.reads > 0) != test.read {
				t.Error("unexpected file read behavior")
			}

			if err != nil &&
				strings.Contains(err.Error(), "nonpublic-") {
				t.Error("file operation exposed private information")
			}
		})
	}
}
