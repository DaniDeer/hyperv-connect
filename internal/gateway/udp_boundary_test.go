package gateway

import (
	"net/netip"
	"testing"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

func TestUDPUnicastBoundary(t *testing.T) {
	tests := []struct {
		name      string
		address   string
		broadcast bool
		want      bool
	}{
		{
			name:      "limited-broadcast",
			address:   "255.255.255.255",
			broadcast: true,
			want:      true,
		},
		{
			name:      "directed-broadcast",
			address:   "192.168.127.255",
			broadcast: true,
			want:      true,
		},
		{
			name:      "broadcast-metadata",
			address:   "192.0.2.127",
			broadcast: true,
			want:      true,
		},
		{
			name:    "ipv4-link-local-multicast",
			address: "224.0.0.1",
			want:    true,
		},
		{
			name:    "ipv4-administrative-multicast",
			address: "239.255.255.250",
			want:    true,
		},
		{
			name:    "ipv6-multicast",
			address: "ff02::1",
			want:    true,
		},
		{
			name:    "gateway-unicast",
			address: "192.168.127.1",
		},
		{
			name:    "private-unicast",
			address: "10.0.0.10",
		},
		{
			name:    "external-unicast",
			address: "198.51.100.10",
		},
		{
			name:    "unicast-ending-in-255",
			address: "10.0.0.255",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			address := netip.MustParseAddr(tt.address)

			id := stack.TransportEndpointID{
				LocalAddress: tcpip.AddrFromSlice(
					address.AsSlice(),
				),
			}

			pkt := stack.NewPacketBuffer(
				stack.PacketBufferOptions{},
			)
			defer pkt.DecRef()

			pkt.NetworkPacketInfo.LocalAddressBroadcast =
				tt.broadcast

			if got := isNonUnicastUDP(id, pkt); got != tt.want {
				t.Fatalf(
					"non-unicast classification: got %t, want %t",
					got,
					tt.want,
				)
			}
		})
	}
}
