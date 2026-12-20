package observability

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"sync"
	"testing"
)

const (
	testVMOne = "00000000-0000-4000-8000-000000000001"
	testVMTwo = "00000000-0000-4000-8000-000000000002"
)

func TestVMReferenceGenerator(t *testing.T) {
	first, err := NewVMReferenceGenerator()
	if err != nil {
		t.Fatal(err)
	}

	second, err := NewVMReferenceGenerator()
	if err != nil {
		t.Fatal(err)
	}

	reference := first(testVMOne)

	decoded, err := hex.DecodeString(reference)
	if err != nil || len(decoded) != 16 {
		t.Fatal("invalid opaque VM reference")
	}

	if first(testVMOne) != reference {
		t.Error("reference must remain stable within generator lifetime")
	}

	if first(testVMTwo) == reference {
		t.Error("different VMs must have different references")
	}

	if second(testVMOne) == reference {
		t.Error("independent generators must produce different references")
	}
}

func TestVMReferenceGeneratorConcurrent(t *testing.T) {
	generate, err := NewVMReferenceGenerator()
	if err != nil {
		t.Fatal(err)
	}

	expected := generate(testVMOne)

	var workers sync.WaitGroup

	for range 32 {
		workers.Go(func() {
			for range 100 {
				if generate(testVMOne) != expected {
					t.Error("inconsistent concurrent VM reference")
					return
				}
			}
		})
	}

	workers.Wait()
}

func TestRuntimeLoggerOpaqueVMReference(t *testing.T) {
	generate, err := NewVMReferenceGenerator()
	if err != nil {
		t.Fatal(err)
	}

	var output bytes.Buffer

	host := slog.New(
		slog.NewJSONHandler(&output, nil),
	)

	reference := generate(testVMOne)

	NewRuntimeLogger(host, reference, 1).Info("runtime.started")
	NewRuntimeLogger(host, reference, 2).Info("runtime.started")

	if bytes.Contains(output.Bytes(), []byte(testVMOne)) {
		t.Fatal("raw VM identity leaked into structured logs")
	}

	decoder := json.NewDecoder(&output)

	for _, expectedRuntime := range []uint64{1, 2} {
		var record struct {
			VMID      string `json:"vm.id"`
			RuntimeID uint64 `json:"runtime.id"`
		}

		if err := decoder.Decode(&record); err != nil {
			t.Fatal(err)
		}

		if record.VMID != reference {
			t.Error("runtime VM reference not preserved")
		}

		if record.RuntimeID != expectedRuntime {
			t.Errorf(
				"runtime ID = %d, want %d",
				record.RuntimeID,
				expectedRuntime,
			)
		}
	}
}
