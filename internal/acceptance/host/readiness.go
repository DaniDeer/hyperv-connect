package host

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

const (
	hostListenerTimeout         = 30 * time.Second
	hostInitialReadinessTimeout = 300 * time.Second
	hostCapacityBaselineTimeout = 30 * time.Second
	hostCapacityEvidenceTimeout = 90 * time.Second
	hostRecoveryTimeout         = 600 * time.Second
)

var errInvalidHostReadiness = errors.New(
	"host readiness: invalid observation",
)

// hostReadinessObserver binds all live readiness observations to
// the console evidence and completion signal of one owned process.
type hostReadinessObserver struct {
	path string
	done <-chan struct{}
	now  func() time.Time
}

func newHostReadinessObserver(
	owned *hostProcess,
) (hostReadinessObserver, error) {
	if owned == nil ||
		owned.process == nil ||
		owned.console == nil {
		return hostReadinessObserver{}, errInvalidHostReadiness
	}

	observer := hostReadinessObserver{
		path: owned.console.Name(),
		done: owned.process.Done(),
		now:  time.Now,
	}

	if !observer.valid() {
		return hostReadinessObserver{}, errInvalidHostReadiness
	}

	return observer, nil
}

func (o hostReadinessObserver) valid() bool {
	return o.done != nil &&
		o.now != nil &&
		filepath.IsAbs(o.path) &&
		filepath.Clean(o.path) == o.path &&
		!strings.ContainsRune(o.path, 0)
}

func (o hostReadinessObserver) wait(
	ctx context.Context,
	timeout time.Duration,
	evaluate func(evidence.Snapshot) (bool, error),
) error {
	if ctx == nil ||
		!o.valid() ||
		timeout <= 0 ||
		evaluate == nil {
		return errInvalidHostReadiness
	}

	bounded, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	return evidence.WaitForSnapshot(
		bounded,
		o.done,
		o.path,
		evaluate,
	)
}

func (o hostReadinessObserver) waitForListener(ctx context.Context) error {
	return o.wait(
		ctx,
		hostListenerTimeout,
		func(snapshot evidence.Snapshot) (bool, error) {
			lifecycle, err := evaluateHostLifecycle(snapshot)
			if err != nil {
				return false, err
			}

			return lifecycle.phase == hostLifecycleWaiting, nil
		},
	)
}

func (o hostReadinessObserver) waitForInitialConnectivity(
	ctx context.Context,
	requireCapacity bool,
) error {
	return o.wait(
		ctx,
		hostInitialReadinessTimeout,
		func(snapshot evidence.Snapshot) (bool, error) {
			flows, err := evaluateHostFlowReadiness(
				snapshot,
				requireCapacity,
			)
			if err != nil {
				return false, err
			}

			return flows.initial &&
				flows.lifecycle.phase == hostLifecycleRuntimeReady, nil
		},
	)
}

func (o hostReadinessObserver) waitForCapacityBaseline(
	ctx context.Context,
) (hostCapacityBaseline, error) {
	var baseline hostCapacityBaseline

	err := o.wait(
		ctx,
		hostCapacityBaselineTimeout,
		func(snapshot evidence.Snapshot) (bool, error) {
			candidate, ready, err := findHostCapacityBaseline(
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
		return hostCapacityBaseline{}, err
	}

	return baseline, nil
}

func (o hostReadinessObserver) waitForCapacitySaturation(
	ctx context.Context,
	baseline hostCapacityBaseline,
) error {
	return o.wait(
		ctx,
		hostCapacityEvidenceTimeout,
		func(snapshot evidence.Snapshot) (bool, error) {
			capacity, err := evaluateHostCapacity(
				snapshot,
				baseline,
				o.now(),
			)
			if err != nil {
				return false, err
			}

			lifecycle, err := evaluateHostLifecycle(snapshot)
			if err != nil {
				return false, err
			}

			return capacity.freshSaturation &&
				lifecycle.phase == hostLifecycleRuntimeReady, nil
		},
	)
}

func (o hostReadinessObserver) waitForRecovery(
	ctx context.Context,
	requireCapacity bool,
	baseline hostCapacityBaseline,
) error {
	return o.wait(
		ctx,
		hostRecoveryTimeout,
		func(snapshot evidence.Snapshot) (bool, error) {
			if requireCapacity {
				capacity, err := evaluateHostCapacity(
					snapshot,
					baseline,
					o.now(),
				)
				if err != nil {
					return false, err
				}

				return capacity.recovered, nil
			}

			flows, err := evaluateHostFlowReadiness(snapshot, false)
			if err != nil {
				return false, err
			}

			return flows.recovered &&
				flows.lifecycle.phase == hostLifecycleRecovered, nil
		},
	)
}
