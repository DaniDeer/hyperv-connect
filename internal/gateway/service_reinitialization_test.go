package gateway

import (
	"context"
	"testing"
	"time"
)

// TestInternalServiceReinitialization verifies internal service
// availability across independent runtime generations sharing
// the same host context and transport provider.
func TestInternalServiceReinitialization(t *testing.T) {
	parent, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	defer cancel()

	provider := &securityProbeTransport{}

	for _, generation := range []string{
		"generation-1",
		"generation-2",
	} {
		if !t.Run(generation, func(t *testing.T) {
			testInternalHTTPUDPServiceIsolation(
				t, parent, provider,
			)

			testInternalDNSServiceIsolation(
				t, parent, provider,
			)

			testInternalDHCPServiceIsolation(
				t, parent, provider,
			)
		}) {
			return
		}

		if err := parent.Err(); err != nil {
			t.Fatalf("shared host context cancelled: %v", err)
		}

		if len(provider.snapshot()) != 0 {
			t.Fatal("unexpected external transport delegation")
		}

		t.Logf("PASS: Internal services: %s", generation)
	}

	t.Log("PASS: Internal service reinitialization")
}
