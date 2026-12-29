package host

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/hostevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func encodeHostOfflineShutdown(
	value hostevidence.ShutdownExpectation,
) map[string]any {
	return map[string]any{
		"instanceID":          value.InstanceID,
		"vmID":                value.VMID,
		"runtimeID":           value.RuntimeID,
		"baselineTime":        value.BaselineTime.UTC(),
		"readinessAcceptedAt": value.ReadinessAcceptedAt.UTC(),
		"activeTime":          value.ActiveTime.UTC(),
		"tcpRequests":         value.TCPRequests,
		"udpRequests":         value.UDPRequests,
	}
}

func encodeHostOfflineCapacity(
	value hostCapacityBaseline,
) map[string]any {
	return map[string]any{
		"instanceID":  value.instanceID,
		"vmID":        value.vmID,
		"runtimeID":   value.runtimeID,
		"timestamp":   value.timestamp.UTC(),
		"tcpActive":   value.counters.tcpActive,
		"udpActive":   value.counters.udpActive,
		"tcpRequests": value.counters.tcpRequests,
		"udpRequests": value.counters.udpRequests,
		"tcpRejected": value.counters.tcpRejected,
		"udpRejected": value.counters.udpRejected,
	}
}

func encodeHostOfflineReceipts(
	value hostOfflineContext,
) (map[string]any, error) {
	result := make(map[string]any, 3)

	for _, item := range [...]struct {
		name  string
		value receipt.Receipt
	}{
		{"ready", value.ready},
		{"stopped", value.stopped},
		{"accepted", value.accepted},
	} {
		line, err := receipt.Encode(item.value)
		if err != nil {
			return nil, errors.Join(errInvalidHostOfflineContext, err)
		}

		result[item.name] = line
	}

	return result, nil
}

func encodeHostOfflineContext(
	value hostOfflineContext,
) ([]byte, error) {
	if !value.valid() {
		return nil, errInvalidHostOfflineContext
	}

	record, err := encodeHostOfflineReceipts(value)
	if err != nil {
		return nil, err
	}

	record["schemaVersion"] = hostOfflineContextVersion
	record["mode"] = value.mode
	record["consoleLog"] = value.consoleLog
	record["fileLog"] = value.fileLog
	record["fileSHA256"] = hex.EncodeToString(value.fileDigest[:])
	record["shutdown"] = encodeHostOfflineShutdown(value.shutdown)

	if value.mode == profile.ModeCapacity {
		record["capacity"] = encodeHostOfflineCapacity(value.capacity)
	}

	content, err := json.Marshal(record)
	if err != nil {
		return nil, errors.Join(errInvalidHostOfflineContext, err)
	}

	return append(content, '\n'), nil
}

// hostOfflineRecordReader accumulates field validation failures so
// absent or incorrectly typed fields cannot become valid zero values.
type hostOfflineRecordReader struct {
	record  evidence.Record
	invalid bool
}

func (r *hostOfflineRecordReader) readString(name string) string {
	value, ok := r.record.String(name)
	if !ok {
		r.invalid = true
	}

	return value
}

func (r *hostOfflineRecordReader) readUint64(name string) uint64 {
	value, ok := r.record.Uint64(name)
	if !ok {
		r.invalid = true
	}

	return value
}

func (r *hostOfflineRecordReader) readTime(name string) time.Time {
	raw := r.readString(name)

	value, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil || value.IsZero() ||
		value.UTC().Format(time.RFC3339Nano) != raw {
		r.invalid = true
		return time.Time{}
	}

	return value.UTC()
}

func (r *hostOfflineRecordReader) readReceipt(name string) receipt.Receipt {
	value, err := receipt.Parse(r.readString(name))
	if err != nil {
		r.invalid = true
		return receipt.Receipt{}
	}

	return value
}

func (r *hostOfflineRecordReader) readDigest(name string) [sha256.Size]byte {
	raw := r.readString(name)
	var value [sha256.Size]byte

	if len(raw) != hex.EncodedLen(len(value)) {
		r.invalid = true
		return value
	}

	_, err := hex.Decode(value[:], []byte(raw))
	if err != nil || hex.EncodeToString(value[:]) != raw {
		r.invalid = true
		return [sha256.Size]byte{}
	}

	return value
}

func decodeHostOfflineShutdown(
	record evidence.Record,
) (hostevidence.ShutdownExpectation, error) {
	if record.FieldCount() != 8 {
		return hostevidence.ShutdownExpectation{}, errInvalidHostOfflineContext
	}

	reader := hostOfflineRecordReader{record: record}

	value := hostevidence.ShutdownExpectation{
		InstanceID:          reader.readString("instanceID"),
		VMID:                reader.readString("vmID"),
		RuntimeID:           reader.readUint64("runtimeID"),
		BaselineTime:        reader.readTime("baselineTime"),
		ReadinessAcceptedAt: reader.readTime("readinessAcceptedAt"),
		ActiveTime:          reader.readTime("activeTime"),
		TCPRequests:         reader.readUint64("tcpRequests"),
		UDPRequests:         reader.readUint64("udpRequests"),
	}

	if reader.invalid {
		return hostevidence.ShutdownExpectation{}, errInvalidHostOfflineContext
	}

	return value, nil
}

func decodeHostOfflineCapacity(
	record evidence.Record,
) (hostCapacityBaseline, error) {
	if record.FieldCount() != 10 {
		return hostCapacityBaseline{}, errInvalidHostOfflineContext
	}

	reader := hostOfflineRecordReader{record: record}

	value := hostCapacityBaseline{
		instanceID: reader.readString("instanceID"),
		vmID:       reader.readString("vmID"),
		runtimeID:  reader.readUint64("runtimeID"),
		timestamp:  reader.readTime("timestamp"),
		counters: hostCapacityCounters{
			tcpActive:   reader.readUint64("tcpActive"),
			udpActive:   reader.readUint64("udpActive"),
			tcpRequests: reader.readUint64("tcpRequests"),
			udpRequests: reader.readUint64("udpRequests"),
			tcpRejected: reader.readUint64("tcpRejected"),
			udpRejected: reader.readUint64("udpRejected"),
		},
	}

	if reader.invalid {
		return hostCapacityBaseline{}, errInvalidHostOfflineContext
	}

	return value, nil
}

func decodeHostOfflineMode(
	record evidence.Record,
	mode profile.Mode,
) (hostCapacityBaseline, error) {
	switch mode {
	case profile.ModeStandard:
		if record.FieldCount() != 9 || record.Has("capacity") {
			return hostCapacityBaseline{}, errInvalidHostOfflineContext
		}

		return hostCapacityBaseline{}, nil

	case profile.ModeCapacity:
		capacity, ok := record.Object("capacity")

		if !ok || record.FieldCount() != 10 {
			return hostCapacityBaseline{}, errInvalidHostOfflineContext
		}

		return decodeHostOfflineCapacity(capacity)

	default:
		return hostCapacityBaseline{}, errInvalidHostOfflineContext
	}
}

func decodeHostOfflineContext(
	record evidence.Record,
) (hostOfflineContext, error) {
	reader := hostOfflineRecordReader{record: record}

	if reader.readUint64("schemaVersion") != hostOfflineContextVersion {
		return hostOfflineContext{}, errInvalidHostOfflineContext
	}

	value := hostOfflineContext{
		mode:       profile.Mode(reader.readString("mode")),
		consoleLog: reader.readString("consoleLog"),
		fileLog:    reader.readString("fileLog"),
		fileDigest: reader.readDigest("fileSHA256"),
		ready:      reader.readReceipt("ready"),
		stopped:    reader.readReceipt("stopped"),
		accepted:   reader.readReceipt("accepted"),
	}

	shutdown, ok := record.Object("shutdown")
	if !ok || reader.invalid {
		return hostOfflineContext{}, errInvalidHostOfflineContext
	}

	expected, err := decodeHostOfflineShutdown(shutdown)
	if err != nil {
		return hostOfflineContext{}, err
	}

	value.shutdown = expected

	capacity, err := decodeHostOfflineMode(record, value.mode)
	if err != nil {
		return hostOfflineContext{}, err
	}

	value.capacity = capacity

	if !value.valid() {
		return hostOfflineContext{}, errInvalidHostOfflineContext
	}

	return value, nil
}
