package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"sync"
	"time"

	"controlled-connectivity/internal/dnsproxy"
	"controlled-connectivity/internal/lifecycle"
	"controlled-connectivity/internal/policy"
	"controlled-connectivity/internal/transport"

	"github.com/containers/gvisor-tap-vsock/pkg/services/dhcp"
	"github.com/containers/gvisor-tap-vsock/pkg/tap"
	"github.com/containers/gvisor-tap-vsock/pkg/types"
	"github.com/miekg/dns"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/arp"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/icmp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
)

const (
	gatewayIP       = "192.168.127.1"
	gatewayMAC      = "5a:94:ef:e4:0c:dd"
	subnet          = "192.168.127.0/24"
	dnsName         = "gateway.hyperv-connect.test."
	mtu             = 1500
	nicID           = 1
	shutdownTimeout = 15 * time.Second
)

type bufferedConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	return c.reader.Read(p)
}

// networkRuntime owns the networking resources associated
// with one authorized VM transport connection.
type networkRuntime struct {
	lifecycle     *lifecycle.Runtime
	stack         *stack.Stack
	networkSwitch *tap.Switch
	t             transport.Transport
	dnsResolver   dnsproxy.Resolver

	closers []func(context.Context)
	workers sync.WaitGroup
}

func newNetworkRuntime(
	parent context.Context,
	p policy.Policy,
	mode forwardingMode,
	t transport.Transport,
) (*networkRuntime, error) {
	runtime := &networkRuntime{
		lifecycle: lifecycle.New(parent),
		t:         t,
	}

	if mode == forwardingExternalTest && t == nil {
		return runtime, fmt.Errorf(
			"external forwarding requires a transport provider",
		)
	}

	if err := runtime.createNetwork(p, mode); err != nil {
		return runtime, err
	}

	if err := runtime.startServices(); err != nil {
		return runtime, err
	}

	return runtime, nil
}

func (r *networkRuntime) createNetwork(
	p policy.Policy,
	mode forwardingMode,
) error {
	if p.DNSResolver() == policy.DNSResolverHost {
		r.dnsResolver = dnsproxy.NewSystemResolver()
	} else {
		r.dnsResolver = nil
	}

	endpoint, err := tap.NewLinkEndpoint(
		false, mtu, gatewayMAC, gatewayIP, nil,
	)
	if err != nil {
		return err
	}

	r.networkSwitch = tap.NewSwitch(false)

	endpoint.Connect(r.networkSwitch)
	r.networkSwitch.Connect(endpoint)

	r.stack = stack.New(stack.Options{
		NetworkProtocols: []stack.NetworkProtocolFactory{
			ipv4.NewProtocol,
			arp.NewProtocol,
		},
		TransportProtocols: []stack.TransportProtocolFactory{
			tcp.NewProtocol,
			udp.NewProtocol,
			icmp.NewProtocol4,
		},
	})

	if err := r.stack.CreateNIC(nicID, endpoint); err != nil {
		return fmt.Errorf("create NIC: %s", err)
	}

	address := tcpip.AddrFrom4Slice(
		net.ParseIP(gatewayIP).To4(),
	)

	if err := r.stack.AddProtocolAddress(
		nicID,
		tcpip.ProtocolAddress{
			Protocol:          ipv4.ProtocolNumber,
			AddressWithPrefix: address.WithPrefix(),
		},
		stack.AddressProperties{},
	); err != nil {
		return fmt.Errorf("add address: %s", err)
	}

	_, ipNet, err := net.ParseCIDR(subnet)
	if err != nil {
		return err
	}

	network, err := tcpip.NewSubnet(
		tcpip.AddrFromSlice(ipNet.IP),
		tcpip.MaskFromBytes(ipNet.Mask),
	)
	if err != nil {
		return fmt.Errorf("create subnet: %s", err)
	}

	r.stack.SetRouteTable([]tcpip.Route{
		{
			Destination: network,
			NIC:         nicID,
		},
	})

	if mode == forwardingExternalTest {
		if err := configureGateway(r.stack); err != nil {
			return err
		}

		log.Println("Generic IPv4 gateway enabled")
	}

	registerTCPHandler(
		r.stack,
		r.lifecycle,
		p,
		mode,
		r.t,
	)

	return nil
}

func virtualAddress(port uint16) tcpip.FullAddress {
	return tcpip.FullAddress{
		NIC:  nicID,
		Addr: tcpip.AddrFrom4Slice(net.ParseIP(gatewayIP).To4()),
		Port: port,
	}
}

// startWorker registers a service worker before starting it.
func (r *networkRuntime) startWorker(fn func()) {
	r.workers.Add(1)

	go func() {
		defer r.workers.Done()
		fn()
	}()
}

func (r *networkRuntime) startServices() error {
	httpListener, err := gonet.ListenTCP(
		r.stack, virtualAddress(8080), ipv4.ProtocolNumber,
	)
	if err != nil {
		return err
	}

	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, req *http.Request) {
		log.Printf("HTTP request from %s", req.RemoteAddr)
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprintln(w, "PASS: native TCP networking")
	})

	httpServer := &http.Server{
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

	r.startWorker(func() {
		log.Printf("HTTP service: %s:8080", gatewayIP)
		log.Printf(
			"HTTP service ended: %v",
			httpServer.Serve(httpListener),
		)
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

	r.startWorker(func() {
		log.Printf("UDP service: %s:9000", gatewayIP)

		buffer := make([]byte, 2048)

		for {
			n, remote, err := udpConn.ReadFrom(buffer)
			if err != nil {
				log.Printf("UDP service ended: %v", err)
				return
			}

			log.Printf("UDP request from %s", remote)

			if _, err := udpConn.WriteTo(
				buffer[:n],
				remote,
			); err != nil {
				log.Printf("UDP response failed: %v", err)
			}
		}
	})

	if err := r.startDNS(); err != nil {
		return err
	}

	return r.startDHCP()
}

func (r *networkRuntime) startDNS() error {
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
				log.Printf(
					"DNS response failed: %v",
					err,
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
		"UDP",
		udpServer,
		func() { _ = udpConn.Close() },
	)

	r.startDNSServer(
		"TCP",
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

	if r.dnsResolver != nil {
		log.Println("DNS resolver: native host")
	} else {
		log.Println("DNS resolver: local records only")
	}

	return nil
}

// startDNSServer synchronizes service startup with shutdown.
// Shutdown must not race with ActivateAndServe initialization.
func (r *networkRuntime) startDNSServer(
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

	r.startWorker(func() {
		defer close(done)

		log.Printf(
			"DNS %s service: %s:53",
			protocol,
			gatewayIP,
		)

		log.Printf(
			"DNS %s ended: %v",
			protocol,
			server.ActivateAndServe(),
		)
	})
}

// Serve handles the transport associated with this runtime.
func (r *networkRuntime) Serve(conn net.Conn) error {
	reader := bufio.NewReader(conn)

	transportCleanupDone := make(chan struct{})

	stop := context.AfterFunc(
		r.lifecycle.Context(),
		func() {
			defer close(transportCleanupDone)

			_ = conn.Close()
		},
	)

	defer func() {
		if !stop() {
			<-transportCleanupDone
		}
	}()

	if err := conn.SetDeadline(
		time.Now().Add(10 * time.Second),
	); err != nil {
		return err
	}

	req, err := http.ReadRequest(reader)
	if err != nil {
		return err
	}

	if req.Method != http.MethodPost ||
		req.URL.Path != "/connect" ||
		req.ContentLength != 0 ||
		len(req.TransferEncoding) != 0 {
		return fmt.Errorf("invalid connection request")
	}

	defer req.Body.Close()

	if err := conn.SetDeadline(time.Time{}); err != nil {
		return err
	}

	log.Println("Ethernet transport established")

	return r.networkSwitch.Accept(
		r.lifecycle.Context(),
		&bufferedConn{
			Conn:   conn,
			reader: reader,
		},
		types.HyperKitProtocol,
	)
}

// Shutdown stops admission, cancels sessions and services,
// and destroys the network stack within a shared time budget.
//
// A failed shutdown must be treated as fatal by the caller.
// The runtime must not be reused.
func (r *networkRuntime) Shutdown(conn net.Conn) error {
	started := time.Now()

	log.Printf(
		"VM runtime stopping: active_handlers=%d",
		r.lifecycle.Active(),
	)

	r.lifecycle.Stop()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		shutdownTimeout,
	)
	defer cancel()

	steps := []lifecycle.ShutdownStep{
		{
			Name: "close transport",
			Run: func(context.Context) error {
				// The transport may already have been closed
				// by the switch or cancellation callback.
				_ = conn.Close()
				return nil
			},
		},
		{
			Name: "stop internal services",
			Run: func(ctx context.Context) error {
				for i := len(r.closers) - 1; i >= 0; i-- {
					if err := ctx.Err(); err != nil {
						return err
					}

					r.closers[i](ctx)
				}

				return ctx.Err()
			},
		},
		{
			Name: "drain admitted handlers",
			Run: func(ctx context.Context) error {
				return r.lifecycle.Wait(ctx)
			},
		},
		{
			Name: "drain service workers",
			Run: func(context.Context) error {
				r.workers.Wait()
				return nil
			},
		},
		{
			Name: "destroy network stack",
			Run: func(context.Context) error {
				if r.stack != nil {
					r.stack.Destroy()
				}

				return nil
			},
		},
	}

	// Instrument each step independently while preserving
	// the shared shutdown deadline and execution order.
	for i := range steps {
		name := steps[i].Name
		run := steps[i].Run

		steps[i].Run = func(ctx context.Context) error {
			stepStarted := time.Now()

			log.Printf(
				"VM runtime shutdown step started: step=%q",
				name,
			)

			if err := run(ctx); err != nil {
				log.Printf(
					"VM runtime shutdown step failed: step=%q duration=%s error=%v",
					name,
					time.Since(stepStarted),
					err,
				)

				return err
			}

			log.Printf(
				"VM runtime shutdown step completed: step=%q duration=%s",
				name,
				time.Since(stepStarted),
			)

			return nil
		}
	}

	if err := lifecycle.Shutdown(ctx, steps...); err != nil {
		return fmt.Errorf(
			"runtime shutdown failed after %s: %w",
			time.Since(started),
			err,
		)
	}

	log.Printf(
		"VM runtime stopped: duration=%s active_handlers=%d",
		time.Since(started),
		r.lifecycle.Active(),
	)

	return nil
}

// newDHCPPool creates an address pool for an isolated VM network.
func newDHCPPool() (*tap.IPPool, error) {
	pool, err := tap.NewIPPool(subnet)
	if err != nil {
		return nil, fmt.Errorf("create DHCP pool: %w", err)
	}

	if err := pool.Reserve(gatewayIP, gatewayMAC); err != nil {
		return nil, fmt.Errorf("reserve gateway address: %w", err)
	}

	if err := pool.Reserve(
		"192.168.127.255",
		"reserved-broadcast",
	); err != nil {
		return nil, fmt.Errorf("reserve broadcast address: %w", err)
	}

	return pool, nil
}

// startDHCP starts the DHCP service for the isolated VM network.
func (r *networkRuntime) startDHCP() error {
	pool, err := newDHCPPool()
	if err != nil {
		return err
	}

	configuration := &types.Configuration{
		MTU:               mtu,
		Subnet:            subnet,
		GatewayIP:         gatewayIP,
		GatewayMacAddress: gatewayMAC,
	}

	server, err := dhcp.New(
		configuration,
		r.stack,
		pool,
	)
	if err != nil {
		return fmt.Errorf("create DHCP server: %w", err)
	}

	r.closers = append(r.closers, func(context.Context) {
		_ = server.Underlying.Close()
	})

	r.startWorker(func() {
		log.Printf(
			"DHCP service started: subnet=%s gateway=%s",
			subnet,
			gatewayIP,
		)

		err := server.Serve()

		if r.lifecycle.Context().Err() == nil {
			log.Printf("DHCP service ended unexpectedly: %v", err)
		} else {
			log.Println("DHCP service stopped")
		}
	})

	return nil
}

// configureGateway enables nonlocal IPv4 address handling
// for policy-controlled external TCP forwarding.
func configureGateway(s *stack.Stack) error {
	if err := s.SetSpoofing(nicID, true); err != nil {
		return fmt.Errorf(
			"enable gateway spoofing: %s",
			err,
		)
	}

	if err := s.SetPromiscuousMode(nicID, true); err != nil {
		return fmt.Errorf(
			"enable gateway promiscuous mode: %s",
			err,
		)
	}

	return nil
}
