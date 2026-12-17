package observability

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
)

const ServiceName = "hyperv-connect"

// NewServiceInstanceID creates an opaque identifier for
// one host process lifetime.
func NewServiceInstanceID() (string, error) {
	var id [16]byte

	if _, err := rand.Read(id[:]); err != nil {
		return "", fmt.Errorf(
			"generate service instance identity: %w",
			err,
		)
	}

	return hex.EncodeToString(id[:]), nil
}

// NewHostLogger creates the shared structured logging sink
// for one host process.
func NewHostLogger(
	output io.Writer,
	instanceID string,
) *slog.Logger {
	handler := slog.NewJSONHandler(
		output,
		&slog.HandlerOptions{
			Level: slog.LevelInfo,
		},
	)

	return slog.New(handler).With(
		slog.String("service.name", ServiceName),
		slog.String("service.instance.id", instanceID),
	)
}

// NewRuntimeLogger derives a logger for one authorized VM
// runtime without creating another logging sink.
//
// The VM reference must be an opaque diagnostic identity,
// not the original Hyper-V virtual machine identifier.
func NewRuntimeLogger(
	logger *slog.Logger,
	vmReference string,
	runtimeID uint64,
) *slog.Logger {
	return logger.With(
		slog.String("vm.id", vmReference),
		slog.Uint64("runtime.id", runtimeID),
	)
}
