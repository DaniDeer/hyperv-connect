package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"controlled-connectivity/internal/policy"
	"controlled-connectivity/internal/relay"
)

// NOTE: These are mock-based tests validating relay logic with mock connections.
// Real acceptance tests would require end-to-end validation through actual
// network transport and external relay infrastructure. These tests verify:
// - Policy enforcement at relay boundaries
// - Connection lifecycle management
// - Error handling during relay operations
//
// For production validation, these must be supplemented with:
// - Real network socket validation
// - Actual upstream connection verification
// - Multi-VM connectivity scenarios
// - Resource limit enforcement under load

// TestExternalRelayAuthorizedDestination verifies that authorized
// destinations can establish external connections.
func TestExternalRelayAuthorizedDestination(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Create a mock external connection
	guestConn := &mockConnection{
		name:   "guest",
		closed: false,
	}

	externalConn := &mockConnection{
		name:   "external",
		closed: false,
	}

	// Create a permissive policy
	p, err := policy.New("192.168.1.1:443")
	if err != nil {
		t.Fatalf("policy creation failed: %v", err)
	}

	// Create a mock transport that succeeds
	transport := &mockTransportSuccess{
		returnConn: externalConn,
	}

	destination := netip.MustParseAddrPort("192.168.1.1:443")

	// Test external relay with authorized destination
	result, err := serveExternalRelay(ctx, guestConn, destination, p, transport)

	// Should succeed
	if err != nil {
		t.Errorf("serveExternalRelay failed: %v", err)
	}

	// Should have called transport.ConnectTCP
	if !transport.connectCalled {
		t.Fatal("transport.ConnectTCP was not called")
	}

	// Should have attempted relay
	if result.LeftToRight < 0 || result.RightToLeft < 0 {
		t.Errorf("invalid relay result: %+v", result)
	}
}

// TestExternalRelayUnauthorizedDestination verifies that unauthorized
// destinations are rejected.
func TestExternalRelayUnauthorizedDestination(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	guestConn := &mockConnection{
		name:   "guest",
		closed: false,
	}

	// Create a restrictive policy (only allows 192.168.1.1:443)
	p, err := policy.New("192.168.1.1:443")
	if err != nil {
		t.Fatalf("policy creation failed: %v", err)
	}

	// Create a mock transport
	transport := &mockTransportSuccess{
		returnConn: &mockConnection{name: "external"},
	}

	// Try to connect to unauthorized destination
	destination := netip.MustParseAddrPort("8.8.8.8:53")

	result, err := serveExternalRelay(ctx, guestConn, destination, p, transport)

	// Should be rejected by policy
	if err == nil {
		t.Fatal("serveExternalRelay should reject unauthorized destination")
	}

	if !strings.Contains(err.Error(), "denied by policy") {
		t.Errorf("unexpected error: %v", err)
	}

	// Transport should not have been called
	if transport.connectCalled {
		t.Fatal("transport.ConnectTCP should not be called for unauthorized destination")
	}

	// No bytes should be transferred
	if result.LeftToRight != 0 || result.RightToLeft != 0 {
		t.Errorf("unexpected relay result: %+v", result)
	}
}

// TestExternalRelayTransportUnavailable verifies that unavailable
// transport is rejected.
func TestExternalRelayTransportUnavailable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	guestConn := &mockConnection{
		name:   "guest",
		closed: false,
	}

	p, err := policy.New("192.168.1.1:443")
	if err != nil {
		t.Fatalf("policy creation failed: %v", err)
	}

	destination := netip.MustParseAddrPort("192.168.1.1:443")

	// Test with nil transport
	result, err := serveExternalRelay(ctx, guestConn, destination, p, nil)

	// Should be rejected
	if err == nil {
		t.Fatal("serveExternalRelay should reject nil transport")
	}

	if !strings.Contains(err.Error(), "unavailable") {
		t.Errorf("unexpected error: %v", err)
	}

	if result.LeftToRight != 0 || result.RightToLeft != 0 {
		t.Errorf("unexpected relay result: %+v", result)
	}
}

// TestExternalRelayTransportConnectionFailure verifies that transport
// connection failures are handled safely.
func TestExternalRelayTransportConnectionFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	guestConn := &mockConnection{
		name:   "guest",
		closed: false,
	}

	p, err := policy.New("192.168.1.1:443")
	if err != nil {
		t.Fatalf("policy creation failed: %v", err)
	}

	// Create a transport that fails to connect
	transport := &mockTransportFailure{
		failureReason: "connection refused",
	}

	destination := netip.MustParseAddrPort("192.168.1.1:443")

	result, err := serveExternalRelay(ctx, guestConn, destination, p, transport)

	// Should report transport error
	if err == nil {
		t.Fatal("serveExternalRelay should report transport connection failure")
	}

	if !strings.Contains(err.Error(), "transport connection") {
		t.Errorf("unexpected error: %v", err)
	}

	if result.LeftToRight != 0 || result.RightToLeft != 0 {
		t.Errorf("unexpected relay result: %+v", result)
	}

	// Guest connection should be closed
	if !guestConn.closed {
		t.Fatal("guest connection should be closed on transport failure")
	}
}

// TestExternalRelayContextCancellation verifies that context cancellation
// terminates the relay.
func TestExternalRelayContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	guestConn := &mockConnection{
		name:   "guest",
		closed: false,
	}

	p, err := policy.New("192.168.1.1:443")
	if err != nil {
		t.Fatalf("policy creation failed: %v", err)
	}

	// Cancel context immediately
	cancel()

	transport := &mockTransportSuccess{
		returnConn: &mockConnection{name: "external"},
	}

	destination := netip.MustParseAddrPort("192.168.1.1:443")

	result, err := serveExternalRelay(ctx, guestConn, destination, p, transport)

	// Should report context cancellation
	if err == nil {
		t.Fatal("serveExternalRelay should report context cancellation")
	}

	if !strings.Contains(err.Error(), "context cancelled") && !strings.Contains(err.Error(), "canceled") {
		t.Errorf("unexpected error: %v", err)
	}

	// No relay should occur
	if result.LeftToRight != 0 || result.RightToLeft != 0 {
		t.Errorf("unexpected relay result: %+v", result)
	}
}

// TestExternalRelaySessionCleanup verifies that all connections are
// properly closed when relay terminates.
func TestExternalRelaySessionCleanup(t *testing.T) {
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
	_, err = serveExternalRelay(ctx, guestConn, destination, p, transport)

	// Both connections should be closed
	if !guestConn.closed {
		t.Fatal("guest connection should be closed after relay")
	}

	if !externalConn.closed {
		t.Fatal("external connection should be closed after relay")
	}
}

// TestExternalRelayWithLifecycle verifies that relay respects transport
// lifecycle (context, timeout).
func TestExternalRelayWithLifecycle(t *testing.T) {
	// Create a context with explicit timeout
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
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

	// Transport.ConnectTCP should be called with the relay context
	_, err = serveExternalRelay(ctx, guestConn, destination, p, transport)

	// Verify transport was called with context
	if !transport.connectCalled {
		t.Fatal("transport.ConnectTCP should be called")
	}

	// Verify context was passed
	if transport.connectCtx == nil {
		t.Fatal("transport.ConnectTCP should receive context")
	}

	// Verify deadline is preserved
	deadline, hasDeadline := transport.connectCtx.Deadline()
	if !hasDeadline {
		t.Fatal("transport context should have deadline")
	}

	if deadline.Before(time.Now()) {
		t.Fatal("transport context deadline should not be in the past")
	}
}

// Mock transport implementations for testing

type mockTransportSuccess struct {
	returnConn    relay.Connection
	connectCalled bool
	connectCtx    context.Context
}

func (m *mockTransportSuccess) ConnectTCP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.Connection, error) {
	m.connectCalled = true
	m.connectCtx = ctx
	return m.returnConn, nil
}

func (m *mockTransportSuccess) ConnectUDP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.DatagramConnection, error) {
	return nil, fmt.Errorf("UDP not supported by this transport")
}

type mockTransportFailure struct {
	failureReason string
	connectCalled bool
}

func (m *mockTransportFailure) ConnectTCP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.Connection, error) {
	m.connectCalled = true
	return nil, fmt.Errorf("connection failed: %s", m.failureReason)
}

func (m *mockTransportFailure) ConnectUDP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.DatagramConnection, error) {
	return nil, fmt.Errorf("UDP not supported by this transport")
}

type mockConnection struct {
	name     string
	closed   bool
	readErr  error
	writeErr error
}

func (m *mockConnection) Read(p []byte) (int, error) {
	if m.readErr != nil {
		return 0, m.readErr
	}
	// Return EOF to signal end of stream
	return 0, io.EOF
}

func (m *mockConnection) Write(p []byte) (int, error) {
	if m.writeErr != nil {
		return 0, m.writeErr
	}
	return len(p), nil
}

func (m *mockConnection) Close() error {
	m.closed = true
	return nil
}

func (m *mockConnection) LocalAddr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(192, 168, 127, 1), Port: 9000}
}

func (m *mockConnection) RemoteAddr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(192, 168, 1, 1), Port: 443}
}

func (m *mockConnection) SetDeadline(t time.Time) error {
	return nil
}

func (m *mockConnection) SetReadDeadline(t time.Time) error {
	return nil
}

func (m *mockConnection) SetWriteDeadline(t time.Time) error {
	return nil
}

func (m *mockConnection) CloseWrite() error {
	return nil
}
