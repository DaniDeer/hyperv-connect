package networkprobe

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
)

func TestExternalCapacityLifecycleNativeBindings(t *testing.T) {
	operations := newNativeExternalCapacityOperations()

	if !operations.valid() {
		t.Fatal("incomplete native capacity dependencies")
	}

	f := newExternalCapacityLifecycleFixture(t)

	f.tcpTargets[1] = f.tcpTargets[0]

	err := runExternalCapacity(
		t.Context(), f.source, f.tcpTargets, f.udpTarget, 3,
	)

	if !errors.Is(err, errInvalidProbeSocket) {
		t.Fatalf("invalid native capacity configuration: %v", err)
	}
}

func TestExternalCapacityLifecycleInconsistentAcquisition(t *testing.T) {
	f := newExternalCapacityLifecycleFixture(t)

	operations := f.operations()

	operations.acquireUDP = func(
		context.Context,
		netip.Addr,
		netip.AddrPort,
	) (net.Conn, error) {
		return f.udp, errExternalCapacityLifecycleTestFailure
	}

	err := runExternalCapacityWith(
		t.Context(), f.source, f.tcpTargets, f.udpTarget, 3, operations,
	)

	if !errors.Is(err, errExternalCapacityLifecycleTestFailure) ||
		f.tcp.closed != 1 ||
		f.udp.closed != 1 {
		t.Fatalf("inconsistent capacity acquisition: %v", err)
	}
}

func TestExternalCapacityLifecycleAliasedSocket(t *testing.T) {
	f := newExternalCapacityLifecycleFixture(t)

	operations := f.operations()

	operations.acquireUDP = func(
		context.Context,
		netip.Addr,
		netip.AddrPort,
	) (net.Conn, error) {
		return f.tcp, nil
	}

	err := runExternalCapacityWith(
		t.Context(), f.source, f.tcpTargets, f.udpTarget, 3, operations,
	)

	if !errors.Is(err, errInvalidProbeSocket) ||
		f.tcp.closed != 1 ||
		f.udp.closed != 0 {
		t.Fatalf("aliased capacity socket error = %v", err)
	}
}

func TestExternalCapacityLifecycleNativeTCPLiveness(t *testing.T) {
	t.Run("quiet", func(t *testing.T) {
		client, _ := newTCPObservationTestPair(t)

		if err := verifyExternalCapacityTCP(t.Context(), client); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("available_data", func(t *testing.T) {
		client, server := newTCPObservationTestPair(t)

		if _, err := server.Write([]byte{0x42}); err != nil {
			t.Fatal(err)
		}

		if err := verifyExternalCapacityTCP(t.Context(), client); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("closed", func(t *testing.T) {
		client, server := newTCPObservationTestPair(t)

		if err := server.CloseWrite(); err != nil {
			t.Fatal(err)
		}

		err := verifyExternalCapacityTCP(t.Context(), client)

		if !errors.Is(err, errExternalCapacityLivenessFailed) ||
			!errors.Is(err, io.EOF) {
			t.Fatalf("closed TCP session accepted: %v", err)
		}
	})
}

func TestExternalCapacityLifecycleLivenessResetFailure(t *testing.T) {
	conn := &tcpCapacityElapsedTestConn{}

	conn.resetErr = errExternalCapacityLifecycleTestCleanup

	err := verifyExternalCapacityTCP(t.Context(), conn)

	if !errors.Is(err, errExternalCapacityLifecycleTestCleanup) ||
		conn.resets != 1 ||
		conn.closed != 0 {
		t.Fatalf("TCP liveness reset failure: %v", err)
	}
}

func TestExternalCapacityLifecycleLivenessEarlyTimeout(t *testing.T) {
	conn := &tcpCapacityObservationTestConn{
		readErr: context.DeadlineExceeded,
	}

	err := verifyExternalCapacityTCP(t.Context(), conn)

	if !errors.Is(err, errExternalCapacityLivenessFailed) ||
		conn.closed != 0 {
		t.Fatalf("early liveness timeout accepted: %v", err)
	}
}
