package gateway

import (
	"context"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/externalrelay"
	"github.com/DaniDeer/hyperv-connect/internal/observability"

	"github.com/DaniDeer/hyperv-connect/internal/relay"
)

// serveObservedLocalRelay connects the guest stream to a dedicated,
// isolated native TCP echo service and instruments the native dial.
//
// The listener is created by this process and bound exclusively
// to loopback. No guest-provided address is used for dialing.
func serveObservedLocalRelay(
	ctx context.Context,
	guest relay.Connection,
	flow *observability.Flow,
) (relay.Result, error) {
	var result relay.Result

	defer closeLocalRelayResource(guest)

	if err := ctx.Err(); err != nil {
		return result, err
	}

	listener, err := net.ListenTCP(
		"tcp4",
		&net.TCPAddr{
			IP: net.IPv4(127, 0, 0, 1),
		},
	)
	if err != nil {
		return result, fmt.Errorf("local listener: %w", err)
	}
	defer closeLocalRelayResource(listener)

	if deadline, ok := ctx.Deadline(); ok {
		if err := listener.SetDeadline(deadline); err != nil {
			return result, err
		}
	}

	stopListener := context.AfterFunc(ctx, func() {
		_ = listener.Close()
	})
	defer stopListener()

	dialer := net.Dialer{
		Timeout: 2 * time.Second,
	}

	started := time.Now()

	conn, err := dialer.DialContext(
		ctx,
		"tcp4",
		listener.Addr().String(),
	)

	duration := time.Since(started)

	if err != nil {
		connectErr := fmt.Errorf(
			"local test connection: %w: %w",
			externalrelay.ErrStreamConnect,
			err,
		)

		if flow != nil {
			flow.Connected(
				externalrelay.ClassifyOutcome(ctx, connectErr),
				duration,
			)
		}

		return result, connectErr
	}

	if flow != nil {
		flow.Connected(
			observability.OutcomeSuccess,
			duration,
		)
	}
	defer closeLocalRelayResource(conn)

	target := conn.(*net.TCPConn)

	service, err := listener.AcceptTCP()
	if err != nil {
		return result, fmt.Errorf("local test accept: %w", err)
	}
	defer closeLocalRelayResource(service)

	// Only accept the connection created by this process.
	if service.RemoteAddr().String() != target.LocalAddr().String() {
		return result, fmt.Errorf("unexpected local test peer")
	}

	// No additional connections are needed.
	_ = listener.Close()

	if deadline, ok := ctx.Deadline(); ok {
		if err := service.SetDeadline(deadline); err != nil {
			return result, err
		}
	}

	serviceDone := make(chan error, 1)

	go func() {
		defer closeLocalRelayResource(service)

		buffer := make([]byte, relay.BufferSize)

		reader := struct{ io.Reader }{service}
		writer := struct{ io.Writer }{service}

		_, err := io.CopyBuffer(writer, reader, buffer)

		if err == nil {
			err = service.CloseWrite()
		}

		serviceDone <- err
	}()

	result, relayErr := relay.Relay(ctx, guest, target)

	_ = service.Close()

	serviceErr := <-serviceDone

	if relayErr != nil {
		return result, relayErr
	}

	if serviceErr != nil {
		return result, fmt.Errorf("local test service: %w", serviceErr)
	}

	return result, nil
}

// closeLocalRelayResource provides best-effort fallback cleanup.
// Resources may already have been closed by cancellation or the
// stream relay. Preserve the primary connection and transfer outcome.
func closeLocalRelayResource(resource io.Closer) {
	_ = resource.Close()
}
