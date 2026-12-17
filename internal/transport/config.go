package transport

import (
	"fmt"
	"time"
)

// Config holds configuration parameters for transport providers.
type Config struct {
	// Timeout for native transport connection establishment.
	ConnectTimeout time.Duration
}

// NewConfig creates a transport configuration with validated parameters.
func NewConfig() *Config {
	return &Config{
		ConnectTimeout: 5 * time.Second,
	}
}

// Validate checks the transport configuration for consistency and correctness.
func (tc *Config) Validate() error {
	if tc.ConnectTimeout <= 0 {
		return fmt.Errorf(
			"invalid transport connect timeout: %v (must be positive)",
			tc.ConnectTimeout,
		)
	}

	if tc.ConnectTimeout > 60*time.Second {
		return fmt.Errorf(
			"transport connect timeout too long: %v (maximum 60s)",
			tc.ConnectTimeout,
		)
	}

	return nil
}
