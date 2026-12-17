package dnsproxy

import (
	"context"
	"net"
)

// Resolver defines the host name resolution interface.
type Resolver interface {
	LookupIP(
		ctx context.Context,
		network string,
		host string,
	) ([]net.IP, error)
}

// NewSystemResolver creates a resolver using the host
// operating system's name resolution configuration.
func NewSystemResolver() Resolver {
	return &net.Resolver{
		PreferGo: false,
	}
}
