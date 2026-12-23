package receipt

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

const alternateRunID = "fedcba9876543210fedcba9876543210"

func TestGenerateRunID(t *testing.T) {
	entropy := []byte{
		0x01, 0x23, 0x45, 0x67,
		0x89, 0xab, 0xcd, 0xef,
		0x01, 0x23, 0x45, 0x67,
		0x89, 0xab, 0xcd, 0xef,
	}

	got, err := generateRunID(bytes.NewReader(entropy))
	if err != nil {
		t.Fatal(err)
	}

	if got != testRunID {
		t.Fatalf("unexpected run identifier: %q", got)
	}
}

func TestGenerateRunIDRejectsInvalidEntropy(t *testing.T) {
	tests := []struct {
		name    string
		entropy []byte
	}{
		{"empty entropy", nil},
		{"insufficient entropy", []byte{1, 2, 3}},
		{"all-zero entropy", make([]byte, 16)},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := generateRunID(bytes.NewReader(test.entropy))

			if !errors.Is(err, ErrRunIDGeneration) {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != "" {
				t.Fatal("invalid entropy produced a run identifier")
			}
		})
	}
}

func TestNewRunID(t *testing.T) {
	got, err := NewRunID()
	if err != nil {
		t.Fatal(err)
	}

	_, err = Encode(Receipt{
		Kind:  ShutdownAuthorized,
		RunID: got,
	})
	if err != nil {
		t.Fatal("generated run identifier is not valid")
	}
}

func TestValidateRun(t *testing.T) {
	for _, test := range validReceipts() {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateRun(
				test.want,
				test.want.Kind,
				testRunID,
			)
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestValidateRunRejectsMismatches(t *testing.T) {
	authorized := Receipt{
		Kind:  ShutdownAuthorized,
		RunID: testRunID,
	}

	tests := []struct {
		name    string
		receipt Receipt
		kind    Kind
		runID   string
		want    error
	}{
		{
			"wrong message kind",
			authorized,
			ShutdownReady,
			testRunID,
			ErrReceiptMismatch,
		},
		{
			"different run",
			authorized,
			ShutdownAuthorized,
			alternateRunID,
			ErrReceiptMismatch,
		},
		{
			"invalid expected run",
			authorized,
			ShutdownAuthorized,
			"invalid",
			ErrInvalidReceipt,
		},
		{
			"invalid receipt",
			Receipt{},
			ShutdownAuthorized,
			testRunID,
			ErrInvalidReceipt,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateRun(
				test.receipt,
				test.kind,
				test.runID,
			)

			if !errors.Is(err, test.want) {
				t.Fatalf("got %v, want %v", err, test.want)
			}
		})
	}
}

func completionReceipts() (Receipt, Receipt, Receipt) {
	ready := Receipt{
		Kind:     ShutdownReady,
		RunID:    testRunID,
		Counters: Counters{1, 1, 33, 123},
	}

	stopped := Receipt{
		Kind:          HostStopped,
		RunID:         testRunID,
		ConsoleSHA256: testHash,
	}

	accepted := Receipt{
		Kind:          GuestAccepted,
		RunID:         testRunID,
		ConsoleSHA256: testHash,
		Counters:      Counters{3, 3, 99, 369},
	}

	return ready, stopped, accepted
}

func TestValidateCompletion(t *testing.T) {
	ready, stopped, accepted := completionReceipts()

	t.Run("additional completed exchanges", func(t *testing.T) {
		if err := ValidateCompletion(ready, stopped, accepted); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("no additional completed exchanges", func(t *testing.T) {
		final := accepted
		final.Counters = ready.Counters

		if err := ValidateCompletion(ready, stopped, final); err != nil {
			t.Fatal(err)
		}
	})
}

func TestValidateCompletionRejectsMismatches(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Receipt, *Receipt, *Receipt)
	}{
		{
			"readiness from another run",
			func(ready, _, _ *Receipt) {
				ready.RunID = alternateRunID
			},
		},
		{
			"host receipt from another run",
			func(_, stopped, _ *Receipt) {
				stopped.RunID = alternateRunID
			},
		},
		{
			"completion from another run",
			func(_, _, accepted *Receipt) {
				accepted.RunID = alternateRunID
			},
		},
		{
			"host evidence hash mismatch",
			func(_, _, accepted *Receipt) {
				accepted.ConsoleSHA256 = strings.Repeat("a", 64)
			},
		},
		{
			"reversed receipt kinds",
			func(_, stopped, accepted *Receipt) {
				*stopped, *accepted = *accepted, *stopped
			},
		},
		{
			"sent bytes decreased",
			func(_, _, accepted *Receipt) {
				accepted.Counters.SentBytes = 32
			},
		},
		{
			"received bytes decreased",
			func(_, _, accepted *Receipt) {
				accepted.Counters.ReceivedBytes = 122
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ready, stopped, accepted := completionReceipts()

			test.change(&ready, &stopped, &accepted)

			err := ValidateCompletion(ready, stopped, accepted)

			if !errors.Is(err, ErrReceiptMismatch) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestValidateCompletionRejectsInvalidReceipts(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Receipt, *Receipt, *Receipt)
	}{
		{
			"invalid readiness",
			func(ready, _, _ *Receipt) {
				*ready = Receipt{}
			},
		},
		{
			"invalid host hash",
			func(_, stopped, _ *Receipt) {
				stopped.ConsoleSHA256 = ""
			},
		},
		{
			"invalid completion counters",
			func(_, _, accepted *Receipt) {
				accepted.Counters.SentDatagrams = 0
			},
		},
		{
			"negative completion bytes",
			func(_, _, accepted *Receipt) {
				accepted.Counters.ReceivedBytes = -1
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ready, stopped, accepted := completionReceipts()

			test.change(&ready, &stopped, &accepted)

			err := ValidateCompletion(ready, stopped, accepted)

			if !errors.Is(err, ErrInvalidReceipt) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
