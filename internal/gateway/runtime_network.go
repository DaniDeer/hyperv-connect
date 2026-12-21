package gateway

import (
	"fmt"
	"net"

	"github.com/containers/gvisor-tap-vsock/pkg/tap"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/network/arp"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/icmp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"

	"github.com/DaniDeer/hyperv-connect/internal/dnsproxy"
	"github.com/DaniDeer/hyperv-connect/internal/policy"
)

func (r *Runtime) createNetwork(
	p policy.Policy,
	mode ForwardingMode,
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
		return fmt.Errorf("create subnet: %w", err)
	}

	r.stack.SetRouteTable([]tcpip.Route{
		{
			Destination: network,
			NIC:         nicID,
		},
	})

	if mode == ForwardingExternalTest {
		if err := configureGateway(r.stack); err != nil {
			return err
		}

		r.runtimeLogger().Info("network.ipv4.gateway.enabled")
	}

	if err := registerTCPHandler(
		r.stack,
		r.lifecycle,
		p,
		mode,
		r.t,
		r.flowObserver,
		r.tcpAudit,
		r.resourceSettings,
	); err != nil {
		return fmt.Errorf("register TCP forwarder: %w", err)
	}

	if err := registerUDPHandler(
		r.stack,
		r.lifecycle,
		p,
		mode,
		r.t,
		r.flowObserver,
		r.udpAudit,
		r.resourceSettings,
	); err != nil {
		return fmt.Errorf("register UDP forwarder: %w", err)
	}

	return nil
}

func virtualAddress(port uint16) tcpip.FullAddress {
	return tcpip.FullAddress{
		NIC:  nicID,
		Addr: tcpip.AddrFrom4Slice(net.ParseIP(gatewayIP).To4()),
		Port: port,
	}
}

// configureGateway enables nonlocal IPv4 address handling
// for policy-controlled external TCP and UDP forwarding.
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
