package guest

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
)

func TestNativeGuestInterfacePrefixBoundaries(t *testing.T) {
	cases := []struct {
		input    string
		ones     int
		bits     int
		expected string
	}{
		{
			input:    "192.168.127.2",
			ones:     0,
			bits:     32,
			expected: "192.168.127.2/0",
		},
		{
			input:    "192.168.127.2",
			ones:     32,
			bits:     32,
			expected: "192.168.127.2/32",
		},
		{
			input:    "2001:db8::1234",
			ones:     0,
			bits:     128,
			expected: "2001:db8::1234/0",
		},
		{
			input:    "2001:db8::1234",
			ones:     128,
			bits:     128,
			expected: "2001:db8::1234/128",
		},
	}

	for _, tc := range cases {
		t.Run(tc.expected, func(t *testing.T) {
			observed, err := nativeGuestInterfacePrefix(
				&net.IPNet{
					IP:   net.ParseIP(tc.input),
					Mask: net.CIDRMask(tc.ones, tc.bits),
				},
			)

			if err != nil ||
				observed != netip.MustParsePrefix(tc.expected) {
				t.Fatalf("prefix boundary: %v, %v", observed, err)
			}
		})
	}
}

func TestNativeGuestInterfaceLookupCombinedCancellation(t *testing.T) {
	f := newNativeInterfaceTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.lookupError = errNativeInterfaceTestFailure
	f.afterLookup = cancel

	observed, err := f.observe(ctx)

	assertEmptyNativeInterfaceObservation(t, observed)

	if !errors.Is(err, errGuestInterfaceUnavailable) ||
		!errors.Is(err, errNativeInterfaceTestFailure) ||
		!errors.Is(err, context.Canceled) ||
		f.lookupCalls != 1 ||
		f.addressCalls != 0 {
		t.Fatalf("combined lookup failure not preserved: %v", err)
	}
}

func TestNativeGuestInterfaceAddressCombinedCancellation(t *testing.T) {
	f := newNativeInterfaceTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.addressError = errNativeInterfaceTestFailure
	f.afterAddresses = cancel

	observed, err := f.observe(ctx)

	assertEmptyNativeInterfaceObservation(t, observed)

	if !errors.Is(err, errGuestInterfaceUnavailable) ||
		!errors.Is(err, errNativeInterfaceTestFailure) ||
		!errors.Is(err, context.Canceled) ||
		f.lookupCalls != 1 ||
		f.addressCalls != 1 {
		t.Fatalf("combined address failure not preserved: %v", err)
	}
}

func TestNativeGuestInterfaceAddressOwnership(t *testing.T) {
	f := newNativeInterfaceTestFixture()

	network := &net.IPNet{
		IP:   net.IP{192, 168, 127, 2},
		Mask: net.CIDRMask(24, 32),
	}

	f.addressValues = []net.Addr{network}

	observed, err := f.observe(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	network.IP[3] = 3
	network.Mask[3] = 255

	if len(observed.addresses) != 1 ||
		observed.addresses[0] !=
			netip.MustParsePrefix("192.168.127.2/24") {
		t.Fatalf("published addresses alias native input: %+v", observed)
	}
}

func TestNativeGuestInterfaceExactAddressBinding(t *testing.T) {
	f := newNativeInterfaceTestFixture()

	observed, err := observeGuestInterfaceWith(
		t.Context(),
		"hvconnect0",
		f.lookup,
		func(network *net.Interface) ([]net.Addr, error) {
			if network != f.interfaceValue {
				t.Fatal("address lookup received unrelated interface")
			}

			return f.addresses(network)
		},
	)

	if err != nil ||
		observed.name != "hvconnect0" ||
		observed.index != 7 ||
		f.addressCalls != 1 {
		t.Fatalf("incorrect native address binding: %+v, %v", observed, err)
	}
}

func TestNativeGuestInterfaceNativeLoopback(t *testing.T) {
	interfaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}

	for _, network := range interfaces {
		if network.Flags&net.FlagLoopback == 0 {
			continue
		}

		addresses, err := network.Addrs()
		if err != nil {
			t.Fatal(err)
		}

		if len(addresses) == 0 {
			continue
		}

		observed, err := observeGuestInterface(
			t.Context(),
			network.Name,
		)

		if err != nil ||
			observed.name != network.Name ||
			observed.index != network.Index ||
			len(observed.addresses) == 0 {
			t.Fatalf("native loopback observation: %+v, %v", observed, err)
		}

		for _, prefix := range observed.addresses {
			if prefix.Addr().IsLoopback() {
				return
			}
		}

		t.Fatal("native loopback address missing from observation")
	}

	t.Skip("no configured native loopback interface available")
}

func TestNativeGuestInterfaceNativeInvalidName(t *testing.T) {
	observed, err := observeGuestInterface(t.Context(), "")

	assertEmptyNativeInterfaceObservation(t, observed)

	if !errors.Is(err, errGuestInterfaceUnavailable) {
		t.Fatalf("invalid native interface name accepted: %v", err)
	}
}
