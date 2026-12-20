package observability

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
)

func benchmarkLocal(b *testing.B, logger *slog.Logger) *Local {
	b.Helper()

	local := NewLocal(logger)

	b.Cleanup(func() {
		ctx, cancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer cancel()

		if err := local.Shutdown(ctx); err != nil {
			b.Errorf("provider shutdown: %v", err)
		}
	})

	return local
}

func benchmarkProviders(b *testing.B, mode string) *Observability {
	b.Helper()

	switch mode {
	case "Noop":
		return New(Providers{})
	case "Local":
		return benchmarkLocal(b, nil).Telemetry()
	default:
		b.Fatalf("unknown provider mode: %s", mode)
		return nil
	}
}

func benchmarkTransfer(protocol Protocol) Transfer {
	transfer := Transfer{
		SentBytes:     1024,
		ReceivedBytes: 1024,
	}

	if protocol == ProtocolUDP {
		transfer.SentDatagrams = 1
		transfer.ReceivedDatagrams = 1
	}

	return transfer
}

func BenchmarkFlowMetrics(b *testing.B) {
	for _, mode := range []string{"Noop", "Local"} {
		b.Run(mode, func(b *testing.B) {
			for _, protocol := range []Protocol{
				ProtocolTCP,
				ProtocolUDP,
			} {
				b.Run(protocol.String(), func(b *testing.B) {
					metrics, err := NewFlowMetrics(
						benchmarkProviders(b, mode),
					)
					if err != nil {
						b.Fatal(err)
					}

					ctx := context.Background()
					transfer := benchmarkTransfer(protocol)

					b.ReportAllocs()

					for b.Loop() {
						metrics.Requested(ctx, protocol)
						metrics.Admitted(ctx, protocol)
						metrics.Connected(
							ctx,
							protocol,
							OutcomeSuccess,
							time.Millisecond,
						)
						metrics.Finished(
							ctx,
							protocol,
							OutcomeSuccess,
							time.Second,
							transfer,
						)
					}
				})
			}
		})
	}
}

func BenchmarkFlowObserver(b *testing.B) {
	for _, mode := range []string{"Noop", "Local"} {
		b.Run(mode, func(b *testing.B) {
			for _, protocol := range []Protocol{
				ProtocolTCP,
				ProtocolUDP,
			} {
				b.Run(protocol.String(), func(b *testing.B) {
					observer, err := NewFlowObserver(
						benchmarkProviders(b, mode),
					)
					if err != nil {
						b.Fatal(err)
					}

					ctx := context.Background()
					transfer := benchmarkTransfer(protocol)

					b.ReportAllocs()

					for b.Loop() {
						observer.Requested(ctx, protocol)

						_, flow := observer.StartFlow(
							ctx,
							protocol,
						)

						flow.Connected(
							OutcomeSuccess,
							time.Millisecond,
						)

						flow.Finish(
							OutcomeSuccess,
							transfer,
						)
					}
				})
			}
		})
	}
}

func BenchmarkFlowRejection(b *testing.B) {
	for _, mode := range []string{"Noop", "Local"} {
		b.Run(mode, func(b *testing.B) {
			for _, protocol := range []Protocol{
				ProtocolTCP,
				ProtocolUDP,
			} {
				b.Run(protocol.String(), func(b *testing.B) {
					observer, err := NewFlowObserver(
						benchmarkProviders(b, mode),
					)
					if err != nil {
						b.Fatal(err)
					}

					ctx := context.Background()

					b.ReportAllocs()

					for b.Loop() {
						observer.Requested(ctx, protocol)
						observer.Rejected(
							ctx,
							protocol,
							RejectPolicy,
						)
					}
				})
			}
		})
	}
}

func seedBenchmarkMetrics(
	b *testing.B,
	local *Local,
) {
	b.Helper()

	metrics, err := NewFlowMetrics(local.Telemetry())
	if err != nil {
		b.Fatal(err)
	}

	ctx := context.Background()

	for _, protocol := range []Protocol{
		ProtocolTCP,
		ProtocolUDP,
	} {
		metrics.Requested(ctx, protocol)
		metrics.Rejected(ctx, protocol, RejectPolicy)

		metrics.Requested(ctx, protocol)
		metrics.Admitted(ctx, protocol)

		metrics.Connected(
			ctx,
			protocol,
			OutcomeSuccess,
			time.Millisecond,
		)

		metrics.Finished(
			ctx,
			protocol,
			OutcomeSuccess,
			time.Second,
			benchmarkTransfer(protocol),
		)
	}
}

func BenchmarkMetricSnapshot(b *testing.B) {
	for _, mode := range []string{
		"Collect",
		"Emit",
		"Disabled",
	} {
		b.Run(mode, func(b *testing.B) {
			level := slog.LevelInfo

			if mode == "Disabled" {
				level = slog.LevelWarn
			}

			logger := slog.New(
				slog.NewJSONHandler( //nolint:sloglint // Measure metric snapshot JSON serialization.
					io.Discard,
					&slog.HandlerOptions{
						Level: level,
					},
				),
			)

			local := benchmarkLocal(b, logger)
			seedBenchmarkMetrics(b, local)

			ctx := context.Background()

			b.ReportAllocs()

			for b.Loop() {
				switch mode {
				case "Collect":
					if _, err := local.Collect(ctx); err != nil {
						b.Fatal(err)
					}
				case "Emit", "Disabled":
					if err := local.EmitSnapshot(
						ctx,
						SnapshotPeriodic,
					); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}
}

func BenchmarkLocalLifecycle(b *testing.B) {
	ctx := context.Background()

	b.ReportAllocs()

	for b.Loop() {
		local := NewLocal(nil)

		if _, err := NewFlowObserver(
			local.Telemetry(),
		); err != nil {
			_ = local.Shutdown(ctx)
			b.Fatal(err)
		}

		if err := local.Shutdown(ctx); err != nil {
			b.Fatal(err)
		}
	}
}
