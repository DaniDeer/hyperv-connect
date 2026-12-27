package host

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

const (
	hostShutdownBaselineTimeout = 90 * time.Second
	hostShutdownActiveTimeout   = 30 * time.Second
)

var errInvalidShutdownEvidence = errors.New(
	"host shutdown: invalid readiness evidence",
)

// hostShutdownBaseline preserves the qualified inactive runtime identity
// and request counters observed before shutdown authorization.
type hostShutdownBaseline struct {
	instanceID  string
	vmID        string
	runtimeID   uint64
	timestamp   time.Time
	tcpRequests uint64
	udpRequests uint64
}

// hostShutdownActive preserves the correlated active shutdown observation
// and the accepted guest readiness boundary.
type hostShutdownActive struct {
	baseline      hostShutdownBaseline
	acceptedAfter time.Time
	timestamp     time.Time
}

func (b hostShutdownBaseline) valid() bool {
	return strings.TrimSpace(b.instanceID) != "" &&
		strings.TrimSpace(b.vmID) != "" &&
		b.runtimeID == 2 &&
		!b.timestamp.IsZero() &&
		b.tcpRequests < maxHostFlowCounter &&
		b.udpRequests > 0 &&
		b.udpRequests < maxHostFlowCounter
}

func (b hostShutdownBaseline) matches(other hostShutdownBaseline) bool {
	return b.instanceID == other.instanceID &&
		b.vmID == other.vmID &&
		b.runtimeID == other.runtimeID &&
		b.timestamp.Equal(other.timestamp) &&
		b.tcpRequests == other.tcpRequests &&
		b.udpRequests == other.udpRequests
}

func findHostShutdownBaseline(
	snapshot evidence.Snapshot,
	now time.Time,
) (hostShutdownBaseline, bool, error) {
	if now.IsZero() {
		return hostShutdownBaseline{}, false, errInvalidShutdownEvidence
	}

	var latest hostShutdownMetric

	err := visitHostShutdownMetrics(
		snapshot,
		func(metric hostShutdownMetric) error {
			latest = metric

			return nil
		},
	)
	if err != nil {
		return hostShutdownBaseline{}, false, err
	}

	if latest.baseline.tcpRequests >= maxHostFlowCounter ||
		latest.baseline.udpRequests >= maxHostFlowCounter {
		return hostShutdownBaseline{}, false, errInvalidShutdownEvidence
	}

	if !latest.baseline.valid() ||
		!latest.inactive() ||
		!latest.fresh(now) {
		return hostShutdownBaseline{}, false, nil
	}

	return latest.baseline, true, nil
}

func evaluateHostShutdownActive(
	snapshot evidence.Snapshot,
	baseline hostShutdownBaseline,
	acceptedAfter time.Time,
	now time.Time,
) (hostShutdownActive, bool, error) {
	if !baseline.valid() ||
		now.IsZero() ||
		acceptedAfter.IsZero() ||
		acceptedAfter.Before(baseline.timestamp) ||
		acceptedAfter.After(now) {
		return hostShutdownActive{}, false, errInvalidShutdownEvidence
	}

	progress := hostShutdownProgress{
		baseline:    baseline,
		tcpRequests: baseline.tcpRequests,
		udpRequests: baseline.udpRequests,
	}

	if err := visitHostShutdownMetrics(
		snapshot,
		progress.observe,
	); err != nil {
		return hostShutdownActive{}, false, err
	}

	if !progress.foundBaseline {
		return hostShutdownActive{}, false, errInvalidShutdownEvidence
	}

	latest := progress.latest

	if !latest.baseline.timestamp.After(acceptedAfter) ||
		!latest.fresh(now) ||
		!latest.active() ||
		latest.baseline.tcpRequests != baseline.tcpRequests+1 ||
		latest.baseline.udpRequests != baseline.udpRequests+1 {
		return hostShutdownActive{}, false, nil
	}

	return hostShutdownActive{
		baseline:      baseline,
		acceptedAfter: acceptedAfter,
		timestamp:     latest.baseline.timestamp,
	}, true, nil
}

type hostShutdownProgress struct {
	baseline      hostShutdownBaseline
	foundBaseline bool
	tcpRequests   uint64
	udpRequests   uint64
	latest        hostShutdownMetric
}

func (p *hostShutdownProgress) observe(metric hostShutdownMetric) error {
	current := metric.baseline

	p.latest = metric

	if current.timestamp.Before(p.baseline.timestamp) {
		return nil
	}

	if current.timestamp.Equal(p.baseline.timestamp) {
		if p.foundBaseline ||
			!p.baseline.matches(current) ||
			!metric.inactive() {
			return errInvalidShutdownEvidence
		}

		p.foundBaseline = true

		return nil
	}

	if !p.foundBaseline ||
		current.instanceID != p.baseline.instanceID ||
		current.vmID != p.baseline.vmID ||
		current.runtimeID != p.baseline.runtimeID ||
		current.tcpRequests < p.tcpRequests ||
		current.udpRequests < p.udpRequests ||
		current.tcpRequests > p.baseline.tcpRequests+1 ||
		current.udpRequests > p.baseline.udpRequests+1 {
		return errInvalidShutdownEvidence
	}

	p.tcpRequests = current.tcpRequests
	p.udpRequests = current.udpRequests

	return nil
}

func (o hostReadinessObserver) waitForShutdownBaseline(
	ctx context.Context,
) (hostShutdownBaseline, error) {
	var baseline hostShutdownBaseline

	err := o.wait(
		ctx,
		hostShutdownBaselineTimeout,
		func(snapshot evidence.Snapshot) (bool, error) {
			candidate, ready, err := findHostShutdownBaseline(
				snapshot,
				o.now(),
			)
			if err != nil {
				return false, err
			}

			if ready {
				baseline = candidate
			}

			return ready, nil
		},
	)

	if err != nil {
		return hostShutdownBaseline{}, err
	}

	return baseline, nil
}

func (o hostReadinessObserver) waitForShutdownActive(
	ctx context.Context,
	baseline hostShutdownBaseline,
	acceptedAfter time.Time,
) (hostShutdownActive, error) {
	var active hostShutdownActive

	err := o.wait(
		ctx,
		hostShutdownActiveTimeout,
		func(snapshot evidence.Snapshot) (bool, error) {
			candidate, ready, err := evaluateHostShutdownActive(
				snapshot,
				baseline,
				acceptedAfter,
				o.now(),
			)
			if err != nil {
				return false, err
			}

			if ready {
				active = candidate
			}

			return ready, nil
		},
	)

	if err != nil {
		return hostShutdownActive{}, err
	}

	return active, nil
}
