package observability

import (
	"fmt"
	"log/slog"

	"github.com/DaniDeer/go-logx/logx"
	"github.com/DaniDeer/hyperv-connect/internal/config"
)

// NewManagedHostLogger creates the shared logging resources
// for one host process lifetime.
//
// The caller owns the returned result and must invoke its
// cleanup function after all logging producers have stopped.
//
// Acquisition failures are returned without silently
// falling back to another logging configuration.
func NewManagedHostLogger(
	settings config.LoggingSettings,
) (*logx.Result, error) {
	instanceID, err := NewServiceInstanceID()
	if err != nil {
		return nil, err
	}

	cfg := logx.Config{
		DefaultAttrs: []slog.Attr{
			slog.String("service.name", ServiceName),
			slog.String("service.instance.id", instanceID),
		},
	}

	if settings.ConsoleEnabled() {
		cfg.Console = &logx.ConsoleConfig{
			Level: settings.ConsoleLevel(),
			JSON:  true,
		}
	}

	if settings.FilePath() != "" {
		cfg.File = &logx.FileConfig{
			Filename: settings.FilePath(),
			Level:    settings.FileLevel(),
		}
	}

	result, err := logx.New(cfg)
	if err != nil {
		return nil, fmt.Errorf(
			"initialize host logger: %w",
			err,
		)
	}

	return result, nil
}
