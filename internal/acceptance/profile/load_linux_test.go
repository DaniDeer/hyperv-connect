package profile

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
)

func TestLoadProfileRejectsFIFO(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.fifo")

	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatalf("create FIFO fixture: %v", err)
	}

	got, err := Load(path, RoleHost)

	if !errors.Is(err, errProfileFile) {
		t.Fatalf("unexpected loading error: %v", err)
	}

	if got != (Profile{}) {
		t.Error("FIFO returned a profile")
	}
}
