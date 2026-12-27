// Package hostevidence verifies completed native host acceptance evidence.
package hostevidence

import (
	"errors"
	"strings"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

var (
	errInvalidHostRecord = errors.New(
		"host evidence: invalid structured record",
	)
	errHostLoggingFailure = errors.New(
		"host evidence: logging failure reported",
	)
	errMixedHostIdentity = errors.New(
		"host evidence: mixed host or VM identity",
	)
	errEmptyHostEvidence = errors.New(
		"host evidence: empty record stream",
	)
)

type hostRecord struct {
	record     evidence.Record
	message    string
	level      string
	instanceID string
	vmID       string
	runtimeID  uint64
	timestamp  time.Time
}

type hostEvidenceIdentity struct {
	instanceID string
	vmID       string
}

// decodeHostRecord validates the structured record envelope and scope.
func decodeHostRecord(record evidence.Record) (hostRecord, error) {
	message, _ := record.String("msg")
	service, _ := record.String("service.name")

	if strings.TrimSpace(message) == "" ||
		service != "hyperv-connect" {
		return hostRecord{}, errInvalidHostRecord
	}

	// Independent post-cleanup logging diagnostics may lack the managed
	// logger's identity. Their presence nevertheless invalidates acceptance.
	if message == "logging.diagnostics" {
		return hostRecord{}, errHostLoggingFailure
	}

	level, _ := record.String("level")
	instanceID, _ := record.String("service.instance.id")

	if !isHostEvidenceLevel(level) ||
		!isHostEvidenceReference(instanceID) {
		return hostRecord{}, errInvalidHostRecord
	}

	rawTimestamp, ok := record.String("time")
	if !ok {
		return hostRecord{}, errInvalidHostRecord
	}

	timestamp, err := time.Parse(time.RFC3339Nano, rawTimestamp)
	if err != nil || timestamp.IsZero() {
		return hostRecord{}, errInvalidHostRecord
	}

	vmID, runtimeID, err := decodeHostRecordScope(record, message)
	if err != nil {
		return hostRecord{}, err
	}

	return hostRecord{
		record:     record,
		message:    message,
		level:      level,
		instanceID: instanceID,
		vmID:       vmID,
		runtimeID:  runtimeID,
		timestamp:  timestamp,
	}, nil
}

func isHostEvidenceLevel(level string) bool {
	switch level {
	case "DEBUG", "INFO", "WARN", "ERROR":
		return true
	default:
		return false
	}
}

func isHostEvidenceReference(value string) bool {
	if len(value) != 32 {
		return false
	}

	for i := 0; i < len(value); i++ {
		character := value[i]

		digit := character >= '0' && character <= '9'
		hex := character >= 'a' && character <= 'f'

		if !digit && !hex {
			return false
		}
	}

	return true
}

func decodeHostRecordScope(
	record evidence.Record,
	message string,
) (string, uint64, error) {
	hasVM := record.Has("vm.id")
	hasRuntime := record.Has("runtime.id")

	if hasVM != hasRuntime {
		return "", 0, errInvalidHostRecord
	}

	if !hasRuntime {
		if requiresHostRuntimeScope(message) {
			return "", 0, errInvalidHostRecord
		}

		return "", 0, nil
	}

	if strings.HasPrefix(message, "host.") {
		return "", 0, errInvalidHostRecord
	}

	vmID, _ := record.String("vm.id")
	runtimeID, ok := record.Uint64("runtime.id")

	if !isHostEvidenceReference(vmID) ||
		!ok ||
		runtimeID == 0 {
		return "", 0, errInvalidHostRecord
	}

	return vmID, runtimeID, nil
}

func requiresHostRuntimeScope(message string) bool {
	if message == "vm.connected" {
		return true
	}

	namespace, _, found := strings.Cut(message, ".")
	if !found {
		return false
	}

	switch namespace {
	case "runtime", "network", "service", "dns", "flow", "metrics":
		return true
	default:
		return false
	}
}

// visitHostRecords validates every record and enforces a single host
// instance and VM identity throughout the supplied evidence stream.
//
// A visitor may observe a valid prefix before a later failure.
// No successful identity result is returned for a failed stream.
func visitHostRecords(
	snapshot evidence.Snapshot,
	visit func(hostRecord) error,
) (hostEvidenceIdentity, error) {
	if visit == nil {
		return hostEvidenceIdentity{}, errInvalidHostRecord
	}

	var identity hostEvidenceIdentity

	err := snapshot.VisitRecords(func(record evidence.Record) error {
		decoded, err := decodeHostRecord(record)
		if err != nil {
			return err
		}

		if err := identity.observe(decoded); err != nil {
			return err
		}

		return visit(decoded)
	})

	if err != nil {
		return hostEvidenceIdentity{}, err
	}

	if identity.instanceID == "" {
		return hostEvidenceIdentity{}, errEmptyHostEvidence
	}

	return identity, nil
}

func (i *hostEvidenceIdentity) observe(record hostRecord) error {
	if i.instanceID == "" {
		i.instanceID = record.instanceID
	} else if i.instanceID != record.instanceID {
		return errMixedHostIdentity
	}

	if record.vmID != "" {
		if i.vmID == "" {
			i.vmID = record.vmID
		} else if i.vmID != record.vmID {
			return errMixedHostIdentity
		}
	}

	return nil
}
