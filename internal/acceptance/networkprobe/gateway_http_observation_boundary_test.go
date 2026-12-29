package networkprobe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestGatewayHTTPObservationNestedCauses(t *testing.T) {
	unknown := errors.New("unclassified local failure")

	tests := []struct {
		name  string
		cause error
		want  bool
	}{
		{
			name: "wrapped negative",
			cause: fmt.Errorf(
				"wrapped: %w",
				syscall.ECONNRESET,
			),
			want: true,
		},
		{
			name: "nested negative causes",
			cause: errors.Join(
				errInvalidHTTPProbe,
				fmt.Errorf(
					"nested: %w",
					errors.Join(
						io.ErrUnexpectedEOF,
						os.ErrDeadlineExceeded,
					),
				),
			),
			want: true,
		},
		{
			name: "recognized and unknown causes",
			cause: errors.Join(
				errInvalidHTTPProbe,
				fmt.Errorf(
					"nested: %w",
					errors.Join(syscall.ECONNRESET, unknown),
				),
			),
		},
		{
			name:  "local resource exhaustion",
			cause: syscall.EMFILE,
		},
		{
			name:  "local endpoint unavailable",
			cause: syscall.EADDRNOTAVAIL,
		},
		{
			name:  "permission failure",
			cause: syscall.EACCES,
		},
		{
			name:  "locally closed socket",
			cause: net.ErrClosed,
		},
		{
			name:  "short write",
			cause: io.ErrShortWrite,
		},
		{
			name:  "explicit cancellation",
			cause: context.Canceled,
		},
		{
			name:  "missing cause",
			cause: nil,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := allGatewayHTTPObservationCauses(
				test.cause,
				gatewayHTTPObservationResponseCause,
			)

			if got != test.want {
				t.Fatalf(
					"classification=%t, want=%t, cause=%v",
					got,
					test.want,
					test.cause,
				)
			}
		})
	}
}

func TestGatewayHTTPObservationCauseBounds(t *testing.T) {
	exact := io.EOF

	for range gatewayHTTPObservationCauseLimit - 1 {
		exact = fmt.Errorf("wrapped: %w", exact)
	}

	if !allGatewayHTTPObservationCauses(
		exact,
		gatewayHTTPObservationResponseCause,
	) {
		t.Fatal("exact traversal boundary rejected")
	}

	oversized := fmt.Errorf("wrapped: %w", exact)

	if allGatewayHTTPObservationCauses(
		oversized,
		gatewayHTTPObservationResponseCause,
	) {
		t.Fatal("oversized error tree accepted")
	}

	wide := make(
		[]error,
		gatewayHTTPObservationCauseLimit,
	)

	for index := range wide {
		wide[index] = io.EOF
	}

	if allGatewayHTTPObservationCauses(
		errors.Join(wide...),
		gatewayHTTPObservationResponseCause,
	) {
		t.Fatal("oversized joined error accepted")
	}
}

func TestGatewayHTTPObservationContextClassification(t *testing.T) {
	tests := []struct {
		cause error
		want  bool
	}{
		{nil, true},
		{context.DeadlineExceeded, true},
		{
			fmt.Errorf("wrapped: %w", context.DeadlineExceeded),
			true,
		},
		{context.Canceled, false},
		{
			errors.Join(
				context.DeadlineExceeded,
				context.Canceled,
			),
			false,
		},
		{
			errors.Join(
				context.DeadlineExceeded,
				syscall.EIO,
			),
			false,
		},
	}

	for _, test := range tests {
		if got := gatewayHTTPObservationContextAllowed(
			test.cause,
		); got != test.want {
			t.Fatalf(
				"context classification=%t, want=%t, cause=%v",
				got,
				test.want,
				test.cause,
			)
		}
	}
}

func TestGatewayHTTPObservationUnattemptedExchange(t *testing.T) {
	state, err := classifyGatewayHTTPExchange(
		probeSocketObservation{},
		nil,
		nil,
	)

	if state != 0 ||
		!errors.Is(err, errGatewayHTTPObservationFailed) {
		t.Fatalf("unattempted exchange: state=%v err=%v", state, err)
	}
}

func TestGatewayHTTPObservationCombinedContextFailure(t *testing.T) {
	cause := errors.Join(
		context.DeadlineExceeded,
		syscall.EIO,
	)

	state, err := classifyGatewayHTTPExchange(
		probeSocketObservation{
			attempted:    true,
			operationErr: syscall.ECONNRESET,
			contextErr:   cause,
		},
		nil,
		nil,
	)

	if state != 0 ||
		!errors.Is(err, errGatewayHTTPObservationFailed) ||
		!errors.Is(err, cause) ||
		!errors.Is(err, syscall.ECONNRESET) ||
		!errors.Is(err, syscall.EIO) {
		t.Fatalf("combined failure: state=%v err=%v", state, err)
	}
}

func serveGatewayHTTPObservationFixture(
	listener net.Listener,
	response string,
) (result error) {
	conn, err := listener.Accept()
	if err != nil {
		return err
	}

	defer func() {
		result = errors.Join(result, conn.Close())
	}()

	if err := conn.SetDeadline(
		time.Now().Add(5 * time.Second),
	); err != nil {
		return err
	}

	request := make([]byte, len(httpProbeRequest))

	if _, err := io.ReadFull(conn, request); err != nil {
		return err
	}

	if string(request) != httpProbeRequest {
		return errors.New("unexpected gateway HTTP request")
	}

	if _, err := io.WriteString(conn, response); err != nil {
		return err
	}

	var trailing [1]byte

	count, err := conn.Read(trailing[:])

	if count != 0 || !errors.Is(err, io.EOF) {
		return errors.Join(
			fmt.Errorf(
				"client connection was not closed: count=%d",
				count,
			),
			err,
		)
	}

	return nil
}

func qualifyGatewayHTTPObservationLoopback(
	t *testing.T,
	response string,
	want GatewayHTTPObservation,
) {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		t.Context(),
		10*time.Second,
	)
	defer cancel()

	var configuration net.ListenConfig

	listener, err := configuration.Listen(
		ctx,
		"tcp4",
		"127.0.0.1:0",
	)
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = listener.Close()
	}()

	target, err := netip.ParseAddrPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	serverResult := make(chan error, 1)

	go func() {
		serverResult <- serveGatewayHTTPObservationFixture(
			listener,
			response,
		)
	}()

	settings := GatewayHTTPSettings{
		Source:  netip.MustParseAddr("127.0.0.2"),
		Gateway: netip.MustParseAddr("127.0.0.1"),
	}

	state, err := observeGatewayHTTPWith(
		ctx,
		settings,
		func(
			execution context.Context,
			network string,
			source netip.Addr,
			requested netip.AddrPort,
		) (net.Conn, probeSocketObservation) {
			if network != "tcp4" ||
				source != settings.Source ||
				requested != netip.AddrPortFrom(
					settings.Gateway,
					localConnectivityHTTPPort,
				) {
				t.Fatal("unexpected native gateway endpoint binding")
			}

			// Only the fixture substitutes an ephemeral port.
			// Production retains the fixed gateway service port.
			return acquireNativeGatewayHTTPObservation(
				execution,
				network,
				source,
				target,
			)
		},
		exchangeNativeGatewayHTTPObservation,
	)

	if err != nil || state != want {
		t.Fatalf(
			"native gateway observation=%v, want=%v, err=%v",
			state,
			want,
			err,
		)
	}

	select {
	case err := <-serverResult:
		if err != nil {
			t.Fatal(err)
		}

	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	t.Log("Native gateway HTTP request, classification and TCP closure verified")
}

func TestGatewayHTTPObservationNativeLoopbackReachable(t *testing.T) {
	response := fmt.Sprintf(
		"HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n%s",
		len(httpProbeResponseBody),
		httpProbeResponseBody,
	)

	qualifyGatewayHTTPObservationLoopback(
		t,
		response,
		GatewayHTTPReachable,
	)
}

func TestGatewayHTTPObservationNativeLoopbackUnavailable(t *testing.T) {
	body := strings.Repeat("X", len(httpProbeResponseBody))

	response := fmt.Sprintf(
		"HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n%s",
		len(body),
		body,
	)

	qualifyGatewayHTTPObservationLoopback(
		t,
		response,
		GatewayHTTPUnavailable,
	)
}
