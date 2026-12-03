package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/Microsoft/go-winio"
	"github.com/Microsoft/go-winio/pkg/guid"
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

	"controlled-connectivity/internal/policy"
)

const (
	serviceID  = "00000400-FACB-11E6-BD58-64006A7986D3"
	gatewayIP  = "192.168.127.1"
	gatewayMAC = "5a:94:ef:e4:0c:dd"
	subnet     = "192.168.127.0/24"
	dnsName    = "gateway.hyperv-connect.test."
	mtu        = 1500
	nicID      = 1
)

type bufferedConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	return c.reader.Read(p)
}

func main() {
	vmID := flag.String("vm-id", "", "Authorized Hyper-V VM ID")
	allowedDestination := flag.String(
		"allow-tcp",
		"",
		"Allowed TCP destination (IPv4:port)",
	)
	enableLocalTest := flag.Bool("enable-local-test-forwarding", false, "Enable isolated TCP echo test; no external forwarding")
	enableLocalRelay := flag.Bool(
		"enable-local-relay-test",
		false,
		"Enable isolated TCP streaming relay test",
	)
	flag.Parse()

	if *enableLocalTest && *enableLocalRelay {
		log.Fatal("Local echo and relay test modes are mutually exclusive")
	}

	accessPolicy, err := policy.New(*allowedDestination)
	if err != nil {
		log.Fatal("Invalid access policy: ", err)
	}

	vm, err := guid.FromString(*vmID)
	if err != nil {
		log.Fatal("Invalid VM ID: ", err)
	}

	service, err := guid.FromString(serviceID)
	if err != nil {
		log.Fatal(err)
	}

	s, networkSwitch, err := createNetwork(
		accessPolicy,
		*enableLocalTest,
		*enableLocalRelay,
	)
	if err != nil {
		log.Fatal(err)
	}

	if err := startServices(s); err != nil {
		log.Fatal(err)
	}

	listener, err := winio.ListenHvsock(&winio.HvsockAddr{
		VMID:      winio.HvsockGUIDWildcard(),
		ServiceID: service,
	})
	if err != nil {
		log.Fatal(err)
	}
	defer listener.Close()

	log.Println("Isolated gVisor networking experiment")
	log.Println("External forwarding: disabled")
	log.Printf("Local TCP test: %t", *enableLocalTest)
	log.Printf("Local relay test: %t", *enableLocalRelay)
	log.Println("Waiting for authorized VM...")

	for {
		conn, err := listener.Accept()
		if err != nil {
			log.Fatal(err)
		}

		remote, ok := conn.RemoteAddr().(*winio.HvsockAddr)
		if !ok || remote.VMID != vm {
			conn.Close()
			log.Println("Rejected unauthorized VM")
			continue
		}

		log.Println("Authorized VM connected")

		if err := serve(conn, networkSwitch); err != nil {
			log.Printf("Session ended: %v", err)
		}

		conn.Close()
	}
}

func createNetwork(
	p policy.Policy,
	enableLocalTest bool,
	enableLocalRelay bool,
) (*stack.Stack, *tap.Switch, error) {
	endpoint, err := tap.NewLinkEndpoint(
		false, mtu, gatewayMAC, gatewayIP, nil,
	)
	if err != nil {
		return nil, nil, err
	}

	networkSwitch := tap.NewSwitch(false)

	endpoint.Connect(networkSwitch)
	networkSwitch.Connect(endpoint)

	s := stack.New(stack.Options{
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

	if err := s.CreateNIC(nicID, endpoint); err != nil {
		return nil, nil, fmt.Errorf("create NIC: %s", err)
	}

	registerTCPHandler(
		s,
		p,
		enableLocalTest,
		enableLocalRelay,
	)

	address := tcpip.AddrFrom4Slice(
		net.ParseIP(gatewayIP).To4(),
	)

	if err := s.AddProtocolAddress(
		nicID,
		tcpip.ProtocolAddress{
			Protocol:          ipv4.ProtocolNumber,
			AddressWithPrefix: address.WithPrefix(),
		},
		stack.AddressProperties{},
	); err != nil {
		return nil, nil, fmt.Errorf("add address: %s", err)
	}

	_, ipNet, err := net.ParseCIDR(subnet)
	if err != nil {
		return nil, nil, err
	}

	network, err := tcpip.NewSubnet(
		tcpip.AddrFromSlice(ipNet.IP),
		tcpip.MaskFromBytes(ipNet.Mask),
	)
	if err != nil {
		return nil, nil, err
	}

	s.SetRouteTable([]tcpip.Route{
		{
			Destination: network,
			NIC:         nicID,
		},
	})

	return s, networkSwitch, nil
}

func virtualAddress(port uint16) tcpip.FullAddress {
	return tcpip.FullAddress{
		NIC:  nicID,
		Addr: tcpip.AddrFrom4Slice(net.ParseIP(gatewayIP).To4()),
		Port: port,
	}
}

func startServices(s *stack.Stack) error {
	httpListener, err := gonet.ListenTCP(
		s, virtualAddress(8080), ipv4.ProtocolNumber,
	)
	if err != nil {
		return err
	}

	go func() {
		mux := http.NewServeMux()

		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			log.Printf("HTTP request from %s", r.RemoteAddr)
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprintln(w, "PASS: native TCP networking")
		})

		server := &http.Server{
			Handler:           mux,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       5 * time.Second,
			WriteTimeout:      5 * time.Second,
		}

		log.Printf("HTTP service: %s:8080", gatewayIP)
		log.Printf("HTTP service ended: %v", server.Serve(httpListener))
	}()

	udpAddress := virtualAddress(9000)

	udpConn, err := gonet.DialUDP(
		s, &udpAddress, nil, ipv4.ProtocolNumber,
	)
	if err != nil {
		return err
	}

	go func() {
		log.Printf("UDP service: %s:9000", gatewayIP)

		buffer := make([]byte, 2048)

		for {
			n, remote, err := udpConn.ReadFrom(buffer)
			if err != nil {
				log.Printf("UDP service ended: %v", err)
				return
			}

			log.Printf("UDP request from %s", remote)

			if _, err := udpConn.WriteTo(buffer[:n], remote); err != nil {
				log.Printf("UDP response failed: %v", err)
			}
		}
	}()

	return startDNS(s)
}

func startDNS(s *stack.Stack) error {
	address := virtualAddress(53)

	udpConn, err := gonet.DialUDP(
		s, &address, nil, ipv4.ProtocolNumber,
	)
	if err != nil {
		return err
	}

	tcpListener, err := gonet.ListenTCP(
		s, address, ipv4.ProtocolNumber,
	)
	if err != nil {
		udpConn.Close()
		return err
	}

	handler := dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		response := new(dns.Msg)
		response.SetReply(r)
		response.Authoritative = true
		response.RecursionAvailable = false

		if len(r.Question) != 1 {
			response.Rcode = dns.RcodeFormatError
		} else {
			q := r.Question[0]

			log.Printf("DNS query: %s type=%d", q.Name, q.Qtype)

			if q.Qclass != dns.ClassINET {
				response.Rcode = dns.RcodeRefused
			} else if dns.CanonicalName(q.Name) != dnsName {
				response.Rcode = dns.RcodeNameError
			} else if q.Qtype == dns.TypeA {
				response.Answer = append(response.Answer, &dns.A{
					Hdr: dns.RR_Header{
						Name:   q.Name,
						Rrtype: dns.TypeA,
						Class:  dns.ClassINET,
						Ttl:    60,
					},
					A: net.ParseIP(gatewayIP).To4(),
				})
			}
		}

		if err := w.WriteMsg(response); err != nil {
			log.Printf("DNS response failed: %v", err)
		}
	})

	udpServer := &dns.Server{
		PacketConn: udpConn,
		Handler:    handler,
	}

	tcpServer := &dns.Server{
		Listener: tcpListener,
		Handler:  handler,
	}

	go func() {
		log.Printf("DNS UDP service: %s:53", gatewayIP)
		log.Printf("DNS UDP ended: %v", udpServer.ActivateAndServe())
	}()

	go func() {
		log.Printf("DNS TCP service: %s:53", gatewayIP)
		log.Printf("DNS TCP ended: %v", tcpServer.ActivateAndServe())
	}()

	return nil
}

func serve(conn net.Conn, networkSwitch *tap.Switch) error {
	reader := bufio.NewReader(conn)

	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return err
	}

	req, err := http.ReadRequest(reader)
	if err != nil {
		return err
	}
	defer req.Body.Close()

	if req.Method != http.MethodPost ||
		req.URL.Path != "/connect" ||
		req.ContentLength != 0 ||
		len(req.TransferEncoding) != 0 {
		return fmt.Errorf("invalid connection request")
	}

	if err := conn.SetDeadline(time.Time{}); err != nil {
		return err
	}

	log.Println("Ethernet transport established")

	return networkSwitch.Accept(
		context.Background(),
		&bufferedConn{
			Conn:   conn,
			reader: reader,
		},
		types.HyperKitProtocol,
	)
}
