package host

import (
	"crypto/sha256"
	"errors"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/hostevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/reportfile"
)

const (
	hostOfflineContextFilename = "host-qualification.json"
	hostOfflineContextVersion  = 1
	maxHostOfflineContextBytes = 8192
)

var errInvalidHostOfflineContext = errors.New(
	"invalid host offline verification context",
)

// hostOfflineContext retains live qualification observations for
// subsequent independent verification of completed evidence.
//
// The context is not itself proof of successful host acceptance.
type hostOfflineContext struct {
	mode       profile.Mode
	consoleLog string
	fileLog    string
	fileDigest [sha256.Size]byte

	ready    receipt.Receipt
	stopped  receipt.Receipt
	accepted receipt.Receipt

	shutdown hostevidence.ShutdownExpectation
	capacity hostCapacityBaseline
}

func (value hostOfflineContext) validNames() bool {
	if !profile.ValidEvidenceFilename(value.consoleLog) ||
		!profile.ValidEvidenceFilename(value.fileLog) ||
		strings.EqualFold(value.consoleLog, value.fileLog) ||
		strings.EqualFold(value.consoleLog+".exit.json", value.fileLog) {
		return false
	}

	reserved := [...]string{
		hostOfflineContextFilename,
		hostRegressionReportFilename,
		hostAcceptanceReportFilename,
	}

	for _, name := range reserved {
		if strings.EqualFold(value.consoleLog, name) ||
			strings.EqualFold(value.fileLog, name) {
			return false
		}
	}

	return true
}

func (value hostOfflineContext) validCapacity() bool {
	baseline := value.capacity

	if !baseline.valid(baseline.timestamp) ||
		baseline.instanceID != value.shutdown.InstanceID ||
		baseline.vmID != value.shutdown.VMID ||
		!baseline.timestamp.Before(value.shutdown.BaselineTime) {
		return false
	}

	counters := baseline.counters

	for _, number := range [...]uint64{
		counters.tcpRequests,
		counters.udpRequests,
		counters.tcpRejected,
		counters.udpRejected,
	} {
		if number > maxHostFlowCounter {
			return false
		}
	}

	return true
}

func (value hostOfflineContext) valid() bool {
	if !value.validNames() ||
		!value.shutdown.Valid() {
		return false
	}

	if err := receipt.ValidateCompletion(
		value.ready,
		value.stopped,
		value.accepted,
	); err != nil {
		return false
	}

	switch value.mode {
	case profile.ModeStandard:
		return value.capacity == (hostCapacityBaseline{})

	case profile.ModeCapacity:
		return value.validCapacity()

	default:
		return false
	}
}

// readHostOfflineContext observes exactly one bounded final record.
// Its contents must subsequently be checked against the actual host
// evidence, exit report, and independently acquired guest evidence.
func readHostOfflineContext(
	path string,
) (hostOfflineContext, error) {
	record, err := evidence.ReadFinalRecord(
		path,
		maxHostOfflineContextBytes,
	)
	if err != nil {
		return hostOfflineContext{}, err
	}

	return decodeHostOfflineContext(record)
}

// publishHostOfflineContext publishes the complete context without
// replacing an existing evidence destination.
func publishHostOfflineContext(
	directory string,
	value hostOfflineContext,
) error {
	if !isCleanAbsolutePath(directory) ||
		strings.IndexFunc(directory, unicode.IsControl) != -1 {
		return errInvalidHostOfflineContext
	}

	content, err := encodeHostOfflineContext(value)
	if err != nil {
		return err
	}

	return reportfile.Publish(
		filepath.Join(directory, hostOfflineContextFilename),
		content,
	)
}
