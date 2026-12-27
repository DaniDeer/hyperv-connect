package host

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

func finalCapacityTestTimeline() []string {
	return append(
		capacityTestTimeline(),
		capacityTestEvent(29, 0, "host.shutdown.requested", ""),
		capacityTestFlow(30, 2, "udp", "cancelled"),
		capacityTestEvent(31, 2, "runtime.stopped", `,"active_handlers":0`),
		capacityTestEvent(32, 2, "runtime.cleanup.completed", ""),
		capacityTestEvent(33, 0, "host.stopped", ""),
	)
}

func finalCapacityTestSnapshot(
	t *testing.T,
	records []string,
) evidence.Snapshot {
	t.Helper()

	path := filepath.Join(t.TempDir(), "final-capacity.jsonl")

	if err := os.WriteFile(
		path,
		[]byte(strings.Join(records, "\n")+"\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	snapshot, err := evidence.ReadFinalSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}

	return snapshot
}

func TestVerifyFinalHostCapacityValid(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)
	records := finalCapacityTestTimeline()

	snapshot := finalCapacityTestSnapshot(t, records)

	if err := verifyFinalHostCapacity(snapshot, baseline); err != nil {
		t.Fatalf("valid final capacity evidence rejected: %v", err)
	}
}

func TestVerifyFinalHostCapacityInvalidBaseline(t *testing.T) {
	valid := capacityTestAcquireBaseline(t)

	tests := []struct {
		name   string
		mutate func(*hostCapacityBaseline)
	}{
		{
			"zero value",
			func(b *hostCapacityBaseline) {
				*b = hostCapacityBaseline{}
			},
		},
		{
			"wrong instance",
			func(b *hostCapacityBaseline) {
				b.instanceID = "another-instance"
			},
		},
		{
			"wrong VM",
			func(b *hostCapacityBaseline) {
				b.vmID = "another-vm"
			},
		},
		{
			"wrong runtime",
			func(b *hostCapacityBaseline) {
				b.runtimeID = 2
			},
		},
		{
			"wrong timestamp",
			func(b *hostCapacityBaseline) {
				b.timestamp = capacityTestTime(10)
			},
		},
		{
			"wrong TCP counter",
			func(b *hostCapacityBaseline) {
				b.counters.tcpRequests++
			},
		},
		{
			"wrong UDP counter",
			func(b *hostCapacityBaseline) {
				b.counters.udpRequests++
			},
		},
		{
			"invalid active TCP",
			func(b *hostCapacityBaseline) {
				b.counters.tcpActive = 1
			},
		},
		{
			"invalid active UDP",
			func(b *hostCapacityBaseline) {
				b.counters.udpActive = 0
			},
		},
	}

	snapshot := finalCapacityTestSnapshot(
		t,
		finalCapacityTestTimeline(),
	)

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			baseline := valid
			test.mutate(&baseline)

			if err := verifyFinalHostCapacity(
				snapshot,
				baseline,
			); err == nil {
				t.Fatal("invalid retained baseline accepted")
			}
		})
	}
}

func TestVerifyFinalHostCapacityMissingEvidence(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)

	tests := []struct {
		name  string
		index int
	}{
		{"initial UDP idle expiration", 8},
		{"retained baseline", 9},
		{"TCP capacity rejection", 10},
		{"UDP capacity rejection", 11},
		{"saturation snapshot", 12},
		{"first successful TCP readmission", 13},
		{"second successful TCP readmission", 15},
		{"UDP expiration after saturation", 16},
		{"TCP release snapshot", 17},
		{"active recovery snapshot", 18},
		{"cancelled TCP flow", 19},
		{"cancelled UDP flow", 20},
		{"initial runtime stop", 21},
		{"recovered runtime start", 25},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			records := finalCapacityTestTimeline()

			records = slices.Delete(
				records,
				test.index,
				test.index+1,
			)

			snapshot := finalCapacityTestSnapshot(t, records)

			if err := verifyFinalHostCapacity(
				snapshot,
				baseline,
			); err == nil {
				t.Fatal("incomplete capacity sequence accepted")
			}
		})
	}
}

func TestVerifyFinalHostCapacityChangedEvidence(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)

	tests := []struct {
		name   string
		index  int
		record string
	}{
		{
			"changed baseline",
			9,
			capacityTestMetric(9, 1, 0, 1, 6, 4, 0, 0),
		},
		{
			"incorrect saturation counter",
			12,
			capacityTestMetric(12, 1, 1, 1, 8, 6, 1, 1),
		},
		{
			"incorrect release counter",
			17,
			capacityTestMetric(17, 1, 0, 0, 10, 7, 2, 1),
		},
		{
			"missing active TCP",
			18,
			capacityTestMetric(18, 1, 0, 1, 10, 8, 2, 1),
		},
		{
			"missing active UDP",
			18,
			capacityTestMetric(18, 1, 1, 0, 10, 8, 2, 1),
		},
		{
			"wrong TCP recovery outcome",
			19,
			capacityTestFlow(19, 1, "tcp", "success"),
		},
		{
			"wrong UDP recovery outcome",
			20,
			capacityTestFlow(20, 1, "udp", "idle_timeout"),
		},
		{
			"wrong runtime identity",
			12,
			capacityTestMetric(12, 2, 1, 1, 7, 6, 1, 1),
		},
		{
			"malformed metric snapshot",
			12,
			capacityTestEvent(
				12,
				1,
				"metrics.snapshot",
				`,"trigger":"periodic","snapshot":{}`,
			),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			records := finalCapacityTestTimeline()
			records[test.index] = test.record

			snapshot := finalCapacityTestSnapshot(t, records)

			if err := verifyFinalHostCapacity(
				snapshot,
				baseline,
			); err == nil {
				t.Fatal("changed capacity evidence accepted")
			}
		})
	}
}

func TestVerifyFinalHostCapacityDuplicateBaseline(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)
	records := finalCapacityTestTimeline()

	records = slices.Insert(records, 10, records[9])

	if err := verifyFinalHostCapacity(
		finalCapacityTestSnapshot(t, records),
		baseline,
	); err == nil {
		t.Fatal("duplicate retained baseline accepted")
	}
}

func TestVerifyFinalHostCapacityIdentity(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)

	tests := []struct {
		name string
		old  string
		new  string
	}{
		{
			"wrong instance",
			`"service.instance.id":"capacity-instance"`,
			`"service.instance.id":"unexpected-instance"`,
		},
		{
			"wrong VM",
			`"vm.id":"capacity-vm"`,
			`"vm.id":"unexpected-vm"`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			records := finalCapacityTestTimeline()

			changed := strings.Replace(
				records[12],
				test.old,
				test.new,
				1,
			)

			if changed == records[12] {
				t.Fatal("identity mutation did not change evidence")
			}

			records[12] = changed

			if err := verifyFinalHostCapacity(
				finalCapacityTestSnapshot(t, records),
				baseline,
			); err == nil {
				t.Fatal("uncorrelated capacity evidence accepted")
			}
		})
	}
}

func TestVerifyFinalHostCapacityRecoveryFreshness(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)
	records := finalCapacityTestTimeline()

	records[19] = capacityTestFlow(34, 1, "tcp", "cancelled")
	records[20] = capacityTestFlow(35, 1, "udp", "cancelled")

	if err := verifyFinalHostCapacity(
		finalCapacityTestSnapshot(t, records),
		baseline,
	); err == nil {
		t.Fatal("stale recovery activity accepted")
	}
}

func TestVerifyFinalHostCapacityLateInitialRuntimeEvidence(t *testing.T) {
	baseline := capacityTestAcquireBaseline(t)
	records := finalCapacityTestTimeline()

	records = slices.Insert(
		records,
		29,
		capacityTestRejection(29, 1, "tcp", "capacity"),
	)

	if err := verifyFinalHostCapacity(
		finalCapacityTestSnapshot(t, records),
		baseline,
	); err == nil {
		t.Fatal("late initial runtime evidence accepted")
	}
}

func TestVerifyFinalHostCapacityEmptySnapshot(t *testing.T) {
	if err := verifyFinalHostCapacity(
		evidence.Snapshot{},
		capacityTestAcquireBaseline(t),
	); err == nil {
		t.Fatal("empty capacity evidence accepted")
	}
}
