package host

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/exitevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/hostevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

//go:embed testdata/offline-shutdown.fixture
var offlineHostVerificationFixture string

func writeOfflineHostVerificationFixture(
	t *testing.T,
	mutate func(*hostOfflineContext),
) (string, hostOfflineContext) {
	t.Helper()

	directory := t.TempDir()

	value := hostOfflineContextTestValue(profile.ModeStandard)

	baseline := time.Date(
		2026, 12, 23, 12, 1, 0, 0, time.UTC,
	)

	value.shutdown = hostevidence.ShutdownExpectation{
		InstanceID:          "0123456789abcdef0123456789abcdef",
		VMID:                "abcdef0123456789abcdef0123456789",
		RuntimeID:           2,
		BaselineTime:        baseline,
		ReadinessAcceptedAt: baseline.Add(time.Second),
		ActiveTime:          baseline.Add(2 * time.Second),
		TCPRequests:         2,
		UDPRequests:         1,
	}

	data := []byte(offlineHostVerificationFixture)
	digest := sha256.Sum256(data)

	value.consoleLog = "offline-console.log"
	value.fileLog = "offline-managed.jsonl"
	value.fileDigest = digest

	value.ready.Counters = receipt.Counters{
		SentDatagrams:     1,
		ReceivedDatagrams: 1,
		SentBytes:         29,
		ReceivedBytes:     120,
	}

	value.accepted.Counters = value.ready.Counters
	value.stopped.ConsoleSHA256 = hex.EncodeToString(digest[:])
	value.accepted.ConsoleSHA256 = value.stopped.ConsoleSHA256

	consolePath := filepath.Join(directory, value.consoleLog)

	for _, name := range []string{
		value.consoleLog,
		value.fileLog,
	} {
		if err := os.WriteFile(
			filepath.Join(directory, name),
			data,
			0600,
		); err != nil {
			t.Fatal(err)
		}
	}

	if err := exitevidence.Publish(
		consolePath,
		process.ExitResult{Code: 0, Successful: true},
		digest,
	); err != nil {
		t.Fatal(err)
	}

	if mutate != nil {
		mutate(&value)
	}

	if err := publishHostOfflineContext(directory, value); err != nil {
		t.Fatal(err)
	}

	return directory, value
}

func TestVerifyOfflineHostEvidenceValid(t *testing.T) {
	directory, expected := writeOfflineHostVerificationFixture(t, nil)

	value, err := VerifyOfflineEvidence(
		directory,
		profile.ModeStandard,
	)

	if err != nil {
		t.Fatalf("complete host verification failed: %v", err)
	}

	host := value.HostEvidence()

	if host.InstanceID() != expected.shutdown.InstanceID ||
		host.VMID() != expected.shutdown.VMID ||
		host.RuntimeCount() != 2 ||
		host.ConsoleDigest() != sha256.Sum256([]byte(offlineHostVerificationFixture)) ||
		host.FileDigest() != expected.fileDigest ||
		value.Completion() != expected.accepted {
		t.Fatalf("offline verification lost qualified observations: %+v", value)
	}
}

func TestVerifyOfflineHostEvidenceAcquisitionFailure(t *testing.T) {
	value, err := VerifyOfflineEvidence(
		t.TempDir(),
		profile.ModeStandard,
	)

	if value != (VerifiedOfflineHostEvidence{}) ||
		!errors.Is(err, evidence.ErrEvidenceUnavailable) {
		t.Fatalf("missing context accepted: %+v, %v", value, err)
	}

	directory, context := writeOfflineHostVerificationFixture(t, nil)

	if err := os.Remove(
		filepath.Join(directory, context.fileLog),
	); err != nil {
		t.Fatal(err)
	}

	value, err = VerifyOfflineEvidence(
		directory,
		profile.ModeStandard,
	)

	if value != (VerifiedOfflineHostEvidence{}) ||
		!errors.Is(err, evidence.ErrEvidenceUnavailable) {
		t.Fatalf("missing host evidence accepted: %+v, %v", value, err)
	}
}

func TestVerifyOfflineHostEvidenceCorrelationFailures(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*hostOfflineContext)
	}{
		{
			"managed file digest",
			func(value *hostOfflineContext) {
				value.fileDigest[0] ^= 1
			},
		},
		{
			"foreign console digest",
			func(value *hostOfflineContext) {
				value.stopped.ConsoleSHA256 = hostOfflineContextTestConsoleDigest
				value.accepted.ConsoleSHA256 = value.stopped.ConsoleSHA256
			},
		},
		{
			"foreign runtime identity",
			func(value *hostOfflineContext) {
				value.shutdown.VMID = hostOfflineContextTestVM
			},
		},
		{
			"incorrect shutdown baseline",
			func(value *hostOfflineContext) {
				value.shutdown.TCPRequests++
			},
		},
		{
			"uncorrelated guest counters",
			func(value *hostOfflineContext) {
				value.accepted.Counters.SentDatagrams = 8
				value.accepted.Counters.ReceivedDatagrams = 8
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			directory, _ := writeOfflineHostVerificationFixture(
				t, tt.mutate,
			)

			value, err := VerifyOfflineEvidence(
				directory,
				profile.ModeStandard,
			)

			if value != (VerifiedOfflineHostEvidence{}) || err == nil {
				t.Fatalf("uncorrelated evidence accepted: %+v, %v", value, err)
			}
		})
	}
}

func TestVerifyOfflineHostEvidenceMissingExit(t *testing.T) {
	directory, context := writeOfflineHostVerificationFixture(t, nil)

	path, err := exitevidence.ReportPath(
		filepath.Join(directory, context.consoleLog),
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	value, err := VerifyOfflineEvidence(
		directory,
		profile.ModeStandard,
	)

	if value != (VerifiedOfflineHostEvidence{}) ||
		!errors.Is(err, evidence.ErrEvidenceUnavailable) {
		t.Fatalf("missing exit evidence accepted: %+v, %v", value, err)
	}
}

func TestVerifyOfflineHostEvidenceModeMismatch(t *testing.T) {
	directory, _ := writeOfflineHostVerificationFixture(t, nil)

	value, err := VerifyOfflineEvidence(
		directory,
		profile.ModeCapacity,
	)

	if value != (VerifiedOfflineHostEvidence{}) ||
		!errors.Is(err, errInvalidOfflineHostEvidence) {
		t.Fatalf("standard evidence accepted as capacity: %+v, %v", value, err)
	}
}

func TestVerifyOfflineHostEvidenceCapacityRequiresCapacityLogs(t *testing.T) {
	directory, _ := writeOfflineHostVerificationFixture(
		t,
		func(value *hostOfflineContext) {
			value.mode = profile.ModeCapacity

			value.capacity = hostCapacityBaseline{
				instanceID: value.shutdown.InstanceID,
				vmID:       value.shutdown.VMID,
				runtimeID:  1,
				timestamp:  value.shutdown.BaselineTime.Add(-time.Minute),
				counters: hostCapacityCounters{
					udpActive:   1,
					tcpRequests: 4,
					udpRequests: 5,
				},
			}
		},
	)

	value, err := VerifyOfflineEvidence(
		directory,
		profile.ModeCapacity,
	)

	if value != (VerifiedOfflineHostEvidence{}) || err == nil {
		t.Fatalf("capacity accepted without saturation evidence: %+v, %v", value, err)
	}
}

func TestVerifyOfflineHostEvidenceInvalidContract(t *testing.T) {
	for _, path := range []string{"", "relative"} {
		value, err := VerifyOfflineEvidence(
			path,
			profile.ModeStandard,
		)

		if value != (VerifiedOfflineHostEvidence{}) ||
			!errors.Is(err, errInvalidOfflineHostEvidence) {
			t.Fatalf("invalid path accepted: %+v, %v", value, err)
		}
	}

	value, err := VerifyOfflineEvidence(
		t.TempDir(),
		profile.Mode("unknown"),
	)

	if value != (VerifiedOfflineHostEvidence{}) ||
		!errors.Is(err, errInvalidOfflineHostEvidence) {
		t.Fatalf("invalid mode accepted: %+v, %v", value, err)
	}
}
