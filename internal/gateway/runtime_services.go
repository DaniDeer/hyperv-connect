package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/dependencylog"

	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

// startWorker registers a service worker before starting it.
func (r *Runtime) startWorker(fn func()) {
	r.workers.Add(1)

	go func() {
		defer r.workers.Done()
		fn()
	}()
}

// startServiceWorker publishes the service lifecycle marker
// synchronously before launching the registered worker.
//
// The marker establishes startup ordering. It does not imply
// that the service has already processed network requests.
func (r *Runtime) startServiceWorker(
	logger *slog.Logger,
	fn func() error,
) {
	logger.Info("service.started")

	r.startWorker(func() {
		err := fn()

		ctx := r.lifecycle.Context()
		stopping := ctx.Err() != nil

		if !stopping {
			r.lifecycle.StopWithCause(
				ErrRuntimeServiceFailure,
			)

			// A concurrent normal or parent shutdown may
			// have established the cancellation cause first.
			stopping = !errors.Is(
				context.Cause(ctx),
				ErrRuntimeServiceFailure,
			)
		}

		logServiceTermination(logger, stopping, err)
	})
}

func (r *Runtime) startServices() error {
	rawHTTPListener, err := gonet.ListenTCP(
		r.stack, virtualAddress(8080), ipv4.ProtocolNumber,
	)
	if err != nil {
		return err
	}

	httpListener := newLimitedTCPListener(
		rawHTTPListener,
		r.resourceSettings.HTTPMaxConnections(),
	)

	httpLogger := r.serviceLogger("http", "tcp")

	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		httpLogger.Debug("service.request.received")
		w.Header().Set("Content-Type", "text/plain")
		if _, err := fmt.Fprintln(w, "PASS: native TCP networking"); err != nil {
			httpLogger.Warn(
				"service.response.failed",
				slog.String("reason", "write_failed"),
			)
		}
	})

	httpServer := &http.Server{
		ErrorLog:          dependencylog.NewHTTPErrorLogger(httpLogger),
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		BaseContext: func(net.Listener) context.Context {
			return r.lifecycle.Context()
		},
	}

	r.closers = append(r.closers, func(ctx context.Context) {
		if err := httpServer.Shutdown(ctx); err != nil {
			_ = httpServer.Close()
		}

		_ = httpListener.Close()
	})

	r.startServiceWorker(httpLogger, func() error {
		return httpServer.Serve(httpListener)
	})

	udpAddress := virtualAddress(9000)

	udpConn, err := gonet.DialUDP(
		r.stack, &udpAddress, nil, ipv4.ProtocolNumber,
	)
	if err != nil {
		return err
	}

	r.closers = append(r.closers, func(context.Context) {
		_ = udpConn.Close()
	})

	udpLogger := r.serviceLogger("udp", "udp")

	r.startServiceWorker(udpLogger, func() error {
		// Preserve every valid IPv4 UDP payload, including datagrams
		// that span multiple guest-side IP packets at the configured MTU.
		buffer := make([]byte, maxIPv4UDPPayload)

		for {
			n, remote, err := udpConn.ReadFrom(buffer)
			if err != nil {
				return err
			}

			udpLogger.Debug("service.request.received")

			if _, err := udpConn.WriteTo(
				buffer[:n],
				remote,
			); err != nil {
				udpLogger.Warn(
					"service.response.failed",
					slog.String("reason", "write_failed"),
				)
			}
		}
	})

	if err := r.startDNS(); err != nil {
		return err
	}

	return r.startDHCP()
}
