package gateway

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"runtime"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/config"
)

type forwardingBenchmarkWorker struct {
	conn     net.Conn
	response []byte
}

func benchmarkParallelExchange(
	worker forwardingBenchmarkWorker,
	payload []byte,
	datagram bool,
) error {
	n, err := worker.conn.Write(payload)
	if err != nil {
		return err
	}

	if n != len(payload) {
		return io.ErrShortWrite
	}

	if datagram {
		n, err = worker.conn.Read(worker.response)
	} else {
		n, err = io.ReadFull(worker.conn, worker.response)
	}

	if err != nil {
		return err
	}

	if !bytes.Equal(payload, worker.response[:n]) {
		return fmt.Errorf("forwarding payload mismatch")
	}

	return nil
}

func benchmarkParallelForwarding(
	b *testing.B,
	datagram bool,
	size, parallelism int,
) {
	b.Helper()

	workers := runtime.GOMAXPROCS(0) * parallelism
	limit := config.DefaultTCPMaxActiveSessions

	if datagram {
		limit = config.DefaultUDPMaxActiveFlows
	}

	if workers > limit {
		b.Skipf(
			"worker count %d exceeds forwarding capacity %d",
			workers,
			limit,
		)
	}

	f := newForwardingBenchmarkFixture(b)

	payload := bytes.Repeat([]byte{0x5a}, size)

	connections := make([]net.Conn, 0, workers)
	available := make(chan forwardingBenchmarkWorker, workers)

	defer func() {
		for _, conn := range connections {
			_ = conn.Close()
		}
	}()

	for i := 0; i < workers; i++ {
		var conn net.Conn
		responseSize := size

		if datagram {
			conn = f.openUDP(b)
			responseSize++
		} else {
			conn = f.openTCP(b)
		}

		connections = append(connections, conn)

		worker := forwardingBenchmarkWorker{
			conn:     conn,
			response: make([]byte, responseSize),
		}

		if err := benchmarkParallelExchange(
			worker,
			payload,
			datagram,
		); err != nil {
			b.Fatal(err)
		}

		available <- worker
	}

	b.SetParallelism(parallelism)
	b.ReportAllocs()
	b.SetBytes(2 * int64(size))

	b.ResetTimer()

	b.RunParallel(func(pb *testing.PB) {
		var worker forwardingBenchmarkWorker

		select {
		case worker = <-available:
		default:
			b.Error("missing parallel forwarding worker")
			f.runtime.cancel()
			return
		}

		for pb.Next() {
			if err := benchmarkParallelExchange(
				worker,
				payload,
				datagram,
			); err != nil {
				b.Errorf("parallel forwarding: %v", err)
				f.runtime.cancel()
				return
			}
		}
	})

	b.StopTimer()

	if b.Failed() {
		return
	}

	b.ReportMetric(float64(workers), "workers")

	attempts := f.host.tcpProvider.attempts.Load()

	if datagram {
		attempts = f.host.udpProvider.attempts.Load()
	}

	if attempts != uint64(workers) { // #nosec G115 -- Positive bounded worker count.
		b.Fatalf(
			"native connections: got %d, want %d",
			attempts,
			workers,
		)
	}
}

func BenchmarkForwardingParallelTCP(b *testing.B) {
	for _, parallelism := range []int{1, 2, 4} {
		b.Run(
			fmt.Sprintf("Parallelism%d", parallelism),
			func(b *testing.B) {
				benchmarkParallelForwarding(
					b,
					false,
					16384,
					parallelism,
				)
			},
		)
	}
}

func BenchmarkForwardingParallelUDP(b *testing.B) {
	for _, parallelism := range []int{1, 2, 4} {
		b.Run(
			fmt.Sprintf("Parallelism%d", parallelism),
			func(b *testing.B) {
				benchmarkParallelForwarding(
					b,
					true,
					1200,
					parallelism,
				)
			},
		)
	}
}
