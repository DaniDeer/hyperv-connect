package hostevidence

import (
	"errors"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

const maxFinalMetricPoints = 128

var (
	errInvalidFinalMetricSnapshot = errors.New(
		"host evidence: invalid metric snapshot",
	)
	errInvalidFinalMetricSum = errors.New(
		"host evidence: invalid metric sum",
	)
)

// finalMetricSnapshot contains the bounded collection of structured
// metric points from a host evidence record.
type finalMetricSnapshot struct {
	metrics []evidence.Record
}

func readFinalMetricSnapshot(
	record evidence.Record,
) (finalMetricSnapshot, error) {
	snapshot, ok := record.Object("snapshot")
	if !ok {
		return finalMetricSnapshot{}, errInvalidFinalMetricSnapshot
	}

	version, ok := snapshot.Uint64("schemaVersion")
	if !ok || version != 1 {
		return finalMetricSnapshot{}, errInvalidFinalMetricSnapshot
	}

	service, ok := snapshot.String("service")
	if !ok || service != "hyperv-connect" {
		return finalMetricSnapshot{}, errInvalidFinalMetricSnapshot
	}

	metrics, ok := snapshot.Objects("metrics")
	if !ok || len(metrics) > maxFinalMetricPoints {
		return finalMetricSnapshot{}, errInvalidFinalMetricSnapshot
	}

	return finalMetricSnapshot{metrics: metrics}, nil
}

// findSum observes an optional cumulative sum.
//
// A missing point is distinct from an explicitly recorded zero.
// Malformed or ambiguous matching points are rejected.
func (s finalMetricSnapshot) findSum(
	metric string,
	protocol string,
	dimension string,
	dimensionValue string,
	monotonic bool,
) (uint64, bool, error) {
	if metric == "" || protocol == "" ||
		(dimension == "") != (dimensionValue == "") ||
		dimension == "protocol" {
		return 0, false, errInvalidFinalMetricSum
	}

	name := "hyperv_connect." + metric

	var result uint64
	var found bool

	for _, point := range s.metrics {
		matches, err := matchesFinalMetricPoint(
			point,
			name,
			protocol,
			dimension,
			dimensionValue,
		)
		if err != nil {
			return 0, false, err
		}

		if !matches {
			continue
		}

		if found {
			return 0, false, errInvalidFinalMetricSum
		}

		value, err := readFinalMetricSum(point, monotonic)
		if err != nil {
			return 0, false, err
		}

		result = value
		found = true
	}

	return result, found, nil
}

// sum requires exactly one valid matching cumulative sum.
func (s finalMetricSnapshot) sum(
	metric string,
	protocol string,
	dimension string,
	dimensionValue string,
	monotonic bool,
) (uint64, error) {
	value, found, err := s.findSum(
		metric,
		protocol,
		dimension,
		dimensionValue,
		monotonic,
	)
	if err != nil {
		return 0, err
	}

	if !found {
		return 0, errInvalidFinalMetricSum
	}

	return value, nil
}

// matchesFinalMetricPoint establishes the exact metric identity.
//
// Points belonging to other names, protocols or dimension values
// do not contribute to the requested sum.
func matchesFinalMetricPoint(
	point evidence.Record,
	name string,
	protocol string,
	dimension string,
	dimensionValue string,
) (bool, error) {
	pointName, ok := point.String("name")
	if !ok || pointName != name {
		return false, nil
	}

	attrs, ok := point.Object("attributes")
	if !ok {
		return false, errInvalidFinalMetricSum
	}

	pointProtocol, ok := attrs.String("protocol")
	if !ok || pointProtocol == "" {
		return false, errInvalidFinalMetricSum
	}

	if pointProtocol != protocol {
		return false, nil
	}

	if dimension == "" {
		if attrs.FieldCount() != 1 {
			return false, errInvalidFinalMetricSum
		}

		return true, nil
	}

	value, ok := attrs.String(dimension)
	if !ok || value == "" {
		return false, errInvalidFinalMetricSum
	}

	if value != dimensionValue {
		return false, nil
	}

	if attrs.FieldCount() != 2 {
		return false, errInvalidFinalMetricSum
	}

	return true, nil
}

// readFinalMetricSum validates the aggregation contract and reads
// the exact unsigned integer value without floating-point conversion.
func readFinalMetricSum(
	point evidence.Record,
	monotonic bool,
) (uint64, error) {
	pointType, ok := point.String("type")
	if !ok || pointType != "sum" {
		return 0, errInvalidFinalMetricSum
	}

	temporality, ok := point.String("temporality")
	if !ok || temporality != "cumulative" {
		return 0, errInvalidFinalMetricSum
	}

	pointMonotonic, ok := point.Bool("monotonic")
	if !ok || pointMonotonic != monotonic {
		return 0, errInvalidFinalMetricSum
	}

	value, ok := point.Uint64("value")
	if !ok {
		return 0, errInvalidFinalMetricSum
	}

	return value, nil
}
