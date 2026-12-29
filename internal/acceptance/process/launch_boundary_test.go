package process_test

import (
	"errors"
	"os"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

func TestAcceptanceAuditBoundaryProcessClosedOutput(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	directory := t.TempDir()

	output, err := os.CreateTemp(directory, "closed-output-")
	if err != nil {
		t.Fatal(err)
	}

	if err := output.Close(); err != nil {
		t.Fatal(err)
	}

	owned, err := process.Start(process.Spec{
		Executable:       executable,
		WorkingDirectory: directory,
		Output:           output,
	})

	if owned != nil || !errors.Is(err, process.ErrInvalidSpec) {
		t.Fatalf("closed output accepted: %v", err)
	}
}
