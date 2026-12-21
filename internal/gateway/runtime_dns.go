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
		r.resourceSettings.DNSMaxConcurrentLookups(),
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

	rawTCPListener, err := gonet.ListenTCP(
		r.stack,
		address,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		cancel()
		_ = udpConn.Close()
		return err
	}

	tcpListener := newLimitedTCPListener(
		rawTCPListener,
		r.resourceSettings.DNSMaxTCPConnections(),
	)

	udpLogger := r.serviceLogger("dns", "udp")
	tcpLogger := r.serviceLogger("dns", "tcp")

	udpService := newDNSUDPService(
		udpConn,
		handler.Resolve,
		udpLogger,
		r.resourceSettings.DNSMaxUDPRequests(),
	)

	tcpServer := &dns.Server{
		Listener: tcpListener,
		Handler: dns.HandlerFunc(func(
			w dns.ResponseWriter,
			req *dns.Msg,
		) {
			response := handler.Resolve(req)

			dnsproxy.PrepareResponse(req, response, false)

			if err := w.WriteMsg(response); err != nil {
				tcpLogger.Warn(
					"service.response.failed",
					slog.String("reason", "write_failed"),
				)
			}
		}),
	}

	r.closers = append(r.closers, func(context.Context) {
		_ = udpConn.Close()
	})

	r.startServiceWorker(udpLogger, func() error {
		return udpService.serve(ctx, cancel)
	})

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

	r.startServiceWorker(logger, func() error {
		defer close(done)

		return server.ActivateAndServe()
	})
}
