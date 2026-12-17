package gateway

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/policy"
	"github.com/DaniDeer/hyperv-connect/internal/transport"
)

// TestExternalRelayAuthorizationIntegration verifies that
// authorization flows correctly through the relay chain.
func TestExternalRelayAuthorizationIntegration(t *testing.T) {
	tests := []struct {
		name            string
		policyDest      string
		connectDest     string
		shouldAuthorize bool
	}{
		{
			name:            "exact match authorized",
			policyDest:      "192.168.1.1:443",
			connectDest:     "192.168.1.1:443",
			shouldAuthorize: true,
		},
		{
			name:            "different host denied",
			policyDest:      "192.168.1.1:443",
			connectDest:     "192.168.1.2:443",
			shouldAuthorize: false,
		},
		{
			name:            "different port denied",
			policyDest:      "192.168.1.1:443",
			connectDest:     "192.168.1.1:80",
			shouldAuthorize: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := policy.New(tt.policyDest)
			if err != nil {
				t.Fatalf("policy creation failed: %v", err)
			}

			connectAddr := netip.MustParseAddrPort(tt.connectDest)

			allowed := p.AllowsTCP(connectAddr)

			if allowed != tt.shouldAuthorize {
				t.Errorf(
					"authorization mismatch: policy=%s, dest=%s, got=%v, want=%v",
					tt.policyDest,
					tt.connectDest,
					allowed,
					tt.shouldAuthorize,
				)
			}
		})
	}
}

// TestExternalRelayErrorRecovery verifies that relay failures
// don't cause runtime corruption.
func TestExternalRelayErrorRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// Test multiple consecutive failures
	for i := 0; i < 3; i++ {
		guestConn := &mockConnection{
			name:   "guest",
			closed: false,
		}

		p, err := policy.New("192.168.1.1:443")
		if err != nil {
			t.Fatalf("policy creation failed: %v", err)
		}

		// Transport that always fails
		transport := &mockTransportFailure{
			failureReason: "simulated failure",
		}

		destination := netip.MustParseAddrPort("192.168.1.1:443")

		// Should handle failure gracefully
		result, err := serveExternalRelay(ctx, guestConn, destination, p, transport)

		if err == nil {
			t.Errorf("iteration %d: relay should have failed", i)
		}

		if result.LeftToRight != 0 || result.RightToLeft != 0 {
			t.Errorf("iteration %d: relay result should be zero", i)
		}

		// Connection should be closed
		if !guestConn.closed {
			t.Errorf("iteration %d: connection should be closed", i)
		}
	}

	// Runtime should still be functional (implicit verification)
}

// TestExternalRelayContextPropagation verifies that context deadline
// is properly propagated to the transport.
func TestExternalRelayContextPropagation(t *testing.T) {
	now := time.Now()
	deadline := now.Add(2 * time.Second)

	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	guestConn := &mockConnection{
		name:   "guest",
		closed: false,
	}

	p, err := policy.New("192.168.1.1:443")
	if err != nil {
		t.Fatalf("policy creation failed: %v", err)
	}

	transport := &mockTransportSuccess{
		returnConn: &mockConnection{name: "external"},
	}

	destination := netip.MustParseAddrPort("192.168.1.1:443")

	// Run relay (will complete immediately due to mock)
	_, _ = serveExternalRelay(ctx, guestConn, destination, p, transport)

	// Verify transport received context with deadline
	if transport.connectCtx == nil {
		t.Fatal("transport.ConnectTCP should receive context")
	}

	receiveDeadline, hasDeadline := transport.connectCtx.Deadline()
	if !hasDeadline {
		t.Fatal("transport context should have deadline")
	}

	// Verify deadline is close to expected (within 1 second)
	diff := receiveDeadline.Sub(deadline)
	if diff < -1*time.Second || diff > 1*time.Second {
		t.Errorf(
			"deadline mismatch: expected ~%v, got %v (diff=%v)",
			deadline,
			receiveDeadline,
			diff,
		)
	}
}

// TestExternalRelayConnectionOwnership verifies that relay takes
// proper ownership of connections.
func TestExternalRelayConnectionOwnership(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	guestConn := &mockConnection{
		name:   "guest",
		closed: false,
	}

	externalConn := &mockConnection{
		name:   "external",
		closed: false,
	}

	p, err := policy.New("192.168.1.1:443")
	if err != nil {
		t.Fatalf("policy creation failed: %v", err)
	}

	transport := &mockTransportSuccess{
		returnConn: externalConn,
	}

	destination := netip.MustParseAddrPort("192.168.1.1:443")

	// Run relay
	_, _ = serveExternalRelay(ctx, guestConn, destination, p, transport)

	// Verify relay took ownership of both connections
	if !guestConn.closed {
		t.Fatal("relay should have taken ownership of guest connection")
	}

	if !externalConn.closed {
		t.Fatal("relay should have taken ownership of external connection")
	}
}

// TestExternalModeIntegrationScenarios verifies complete integration
// scenarios from policy through relay.
func TestExternalModeIntegrationScenarios(t *testing.T) {
	scenarios := []struct {
		name           string
		policyDest     string
		connectDest    string
		transportFails bool
		expectError    bool
		errorContains  string
	}{
		{
			name:           "authorized connection succeeds",
			policyDest:     "192.168.1.1:443",
			connectDest:    "192.168.1.1:443",
			transportFails: false,
			expectError:    false,
		},
		{
			name:           "unauthorized destination denied",
			policyDest:     "192.168.1.1:443",
			connectDest:    "8.8.8.8:53",
			transportFails: false,
			expectError:    true,
			errorContains:  "denied by policy",
		},
		{
			name:           "transport failure handled",
			policyDest:     "192.168.1.1:443",
			connectDest:    "192.168.1.1:443",
			transportFails: true,
			expectError:    true,
			errorContains:  "transport connection",
		},
	}

	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			guestConn := &mockConnection{
				name:   "guest",
				closed: false,
			}

			p, err := policy.New(scenario.policyDest)
			if err != nil {
				t.Fatalf("policy creation failed: %v", err)
			}

			var t2 transport.Transport
			if scenario.transportFails {
				t2 = &mockTransportFailure{
					failureReason: "simulated failure",
				}
			} else {
				t2 = &mockTransportSuccess{
					returnConn: &mockConnection{name: "external"},
				}
			}

			destination := netip.MustParseAddrPort(scenario.connectDest)

			_, err = serveExternalRelay(ctx, guestConn, destination, p, t2)

			if scenario.expectError && err == nil {
				t.Error("relay should have returned error")
			}

			if !scenario.expectError && err != nil {
				t.Errorf("relay should not have returned error: %v", err)
			}

			if scenario.expectError && err != nil {
				if scenario.errorContains != "" && !strings.Contains(err.Error(), scenario.errorContains) {
					t.Errorf(
						"error message should contain %q: %v",
						scenario.errorContains,
						err,
					)
				}
			}
		})
	}
}
