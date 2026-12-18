package gateway

import (
	"context"
	"fmt"
	"log/slog"
	"net"

	"github.com/miekg/dns"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"

	"github.com/DaniDeer/hyperv-connect/internal/dnsproxy"
)

func (r *Runtime) startDNS() error {
	ctx, cancel := context.WithCancel(r.lifecycle.Context())

	handler, err := dnsproxy.NewHandler(
		ctx,
		r.dnsResolver,
		dnsName,
		net.ParseIP(gatewayIP),
		dnsproxy.DefaultLookupTimeout,
	)
	if err != nil {
		cancel()
		return fmt.Errorf(
			"create DNS handler: %w",
			err,
		)
	}

	address := virtualAddress(53)

	udpConn, err := gonet.DialUDP(
		r.stack,
		&address,
		nil,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		cancel()
		return err
	}

	tcpListener, err := gonet.ListenTCP(
		r.stack,
		address,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		cancel()
		_ = udpConn.Close()
		return err
	}

	newDNSHandler := func(udp bool) dns.Handler {
		protocol := "tcp"

		if udp {
			protocol = "udp"
		}

		logger := r.serviceLogger("dns", protocol)

		return dns.HandlerFunc(func(
			w dns.ResponseWriter,
			req *dns.Msg,
		) {
			response := handler.Resolve(req)

			dnsproxy.PrepareResponse(
				req,
				response,
				udp,
			)

			if err := w.WriteMsg(response); err != nil {
				logger.Warn(
					"service.response.failed",
					slog.String("reason", "write_failed"),
				)
			}
		})
	}

	udpServer := &dns.Server{
		PacketConn: udpConn,
		Handler:    newDNSHandler(true),
	}

	tcpServer := &dns.Server{
		Listener: tcpListener,
		Handler:  newDNSHandler(false),
	}

	r.startDNSServer(
		"udp",
		udpServer,
		func() { _ = udpConn.Close() },
	)

	r.startDNSServer(
		"tcp",
		tcpServer,
		func() { _ = tcpListener.Close() },
	)

	// Service closers execute in reverse registration order.
	// Cancel pending DNS lookups before stopping the servers.
	r.closers = append(
		r.closers,
		func(context.Context) {
			cancel()
		},
	)

	resolverMode := "local"

	if r.dnsResolver != nil {
		resolverMode = "host"
	}

	r.runtimeLogger().Info(
		"dns.resolver.configured",
		slog.String("component", "gateway.service"),
		slog.String("service.kind", "dns"),
		slog.String("mode", resolverMode),
	)

	return nil
}

// startDNSServer synchronizes service startup with shutdown.
// Shutdown must not race with ActivateAndServe initialization.
func (r *Runtime) startDNSServer(
	protocol string,
	server *dns.Server,
	closeSocket func(),
) {
	started := make(chan struct{})
	done := make(chan struct{})

	server.NotifyStartedFunc = func() {
		close(started)
	}

	r.closers = append(r.closers, func(ctx context.Context) {
		select {
		case <-started:
			_ = server.ShutdownContext(ctx)

		case <-done:

		case <-ctx.Done():
		}

		closeSocket()
	})

	logger := r.serviceLogger("dns", protocol)

	r.startWorker(func() {
		defer close(done)

		logger.Info("service.started")

		err := server.ActivateAndServe()

		logServiceTermination(
			logger,
			r.lifecycle.Context().Err() != nil,
			err,
		)
	})
}
