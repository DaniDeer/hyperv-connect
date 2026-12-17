package transport

import (
	"fmt"
)

// newExternalTransport composes the native TCP and UDP
// providers used by external forwarding.
//
// Destination authorization remains the responsibility
// of the protocol-specific forwarding handlers.
// NewExternalTransport creates the combined native TCP and UDP transport.
func NewExternalTransport() (*Combo, error) {
	settings := NewConfig()

	tcpTransport, err := NewDirect(settings)
	if err != nil {
		return nil, fmt.Errorf(
			"initialize TCP transport: %w", err,
		)
	}

	udpTransport, err := NewSimpleUDP(settings)
	if err != nil {
		return nil, fmt.Errorf(
			"initialize UDP transport: %w", err,
		)
	}

	return NewCombo(
		tcpTransport,
		udpTransport,
	)
}
