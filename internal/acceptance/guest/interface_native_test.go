package guest

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"
)

var errNativeInterfaceTestFailure = errors.New(
	"native interface observation failed",
)

type nativeInterfaceTestFixture struct {
	interfaceValue *net.Interface
	addressValues  []net.Addr
	lookupError    error
	addressError   error
	lookupCalls    int
	addressCalls   int
	lookupName     string
	afterLookup    func()
	afterAddresses func()
}

func newNativeInterfaceTestFixture() *nativeInterfaceTestFixture {
	return &nativeInterfaceTestFixture{
		interfaceValue: &net.Interface{
			Name:  "hvconnect0",
			Index: 7,
		},
		addressValues: []net.Addr{
			&net.IPNet{
				IP:   net.IP{192, 168, 127, 2},
				Mask: net.CIDRMask(24, 32),
			},
		},
	}
}

func (f *nativeInterfaceTestFixture) lookup(
	name string,
) (*net.Interface, error) {
	f.lookupCalls++
	f.lookupName = name

	if f.afterLookup != nil {
		f.afterLookup()
	}

	return f.interfaceValue, f.lookupError
}

func (f *nativeInterfaceTestFixture) addresses(
	_ *net.Interface,
) ([]net.Addr, error) {
	f.addressCalls++

	if f.afterAddresses != nil {
		f.afterAddresses()
	}

	return f.addressValues, f.addressError
}

func (f *nativeInterfaceTestFixture) observe(
	ctx context.Context,
) (guestInterfaceObservation, error) {
	return observeGuestInterfaceWith(
		ctx,
		"hvconnect0",
		f.lookup,
		f.addresses,
	)
}

func assertEmptyNativeInterfaceObservation(
	t *testing.T,
	observed guestInterfaceObservation,
) {
	t.Helper()

	if observed.name != "" ||
		observed.index != 0 ||
		observed.addresses != nil {
		t.Fatalf("partial interface observation: %+v", observed)
	}
}

func TestNativeGuestInterfaceValid(t *testing.T) {
	f := newNativeInterfaceTestFixture()

	observed, err := f.observe(t.Context())

	expected := []netip.Prefix{
		netip.MustParsePrefix("192.168.127.2/24"),
	}

	if err != nil ||
		observed.name != "hvconnect0" ||
		observed.index != 7 ||
		!slices.Equal(observed.addresses, expected) ||
		f.lookupName != "hvconnect0" ||
		f.lookupCalls != 1 ||
		f.addressCalls != 1 {
		t.Fatalf(
			"native observation: %+v, lookup=%d, addresses=%d, err=%v",
			observed, f.lookupCalls, f.addressCalls, err,
		)
	}

	if err := validateGuestInterface(
		guestInterfaceTestSettings(),
		observed,
	); err != nil {
		t.Fatalf("observed interface validation failed: %v", err)
	}
}

func TestNativeGuestInterfaceAddressFamilies(t *testing.T) {
	f := newNativeInterfaceTestFixture()

	f.addressValues = []net.Addr{
		&net.IPNet{
			IP:   net.ParseIP("192.168.127.2"),
			Mask: net.CIDRMask(24, 32),
		},
		&net.IPNet{
			IP:   net.ParseIP("fe80::1234"),
			Mask: net.CIDRMask(64, 128),
		},
		&net.IPNet{
			IP:   net.ParseIP("::ffff:192.168.127.3"),
			Mask: net.CIDRMask(120, 128),
		},
	}

	expected := []netip.Prefix{
		netip.MustParsePrefix("192.168.127.2/24"),
		netip.MustParsePrefix("fe80::1234/64"),
		netip.MustParsePrefix("::ffff:192.168.127.3/120"),
	}

	observed, err := f.observe(t.Context())

	if err != nil ||
		!slices.Equal(observed.addresses, expected) {
		t.Fatalf("address family conversion: %+v, %v", observed, err)
	}
}

func TestNativeGuestInterfaceNoAddresses(t *testing.T) {
	f := newNativeInterfaceTestFixture()
	f.addressValues = nil

	observed, err := f.observe(t.Context())

	if err != nil ||
		observed.name != "hvconnect0" ||
		observed.index != 7 ||
		len(observed.addresses) != 0 {
		t.Fatalf("empty native address inventory: %+v, %v", observed, err)
	}

	if err := validateGuestInterface(
		guestInterfaceTestSettings(),
		observed,
	); !errors.Is(err, errGuestAddressUnavailable) {
		t.Fatalf("missing address classification: %v", err)
	}
}

func TestNativeGuestInterfaceLookupFailure(t *testing.T) {
	f := newNativeInterfaceTestFixture()

	f.interfaceValue = nil
	f.lookupError = errNativeInterfaceTestFailure

	observed, err := f.observe(t.Context())

	assertEmptyNativeInterfaceObservation(t, observed)

	if !errors.Is(err, errGuestInterfaceUnavailable) ||
		!errors.Is(err, errNativeInterfaceTestFailure) ||
		f.lookupCalls != 1 ||
		f.addressCalls != 0 {
		t.Fatalf("lookup failure not preserved: %v", err)
	}
}

func TestNativeGuestInterfaceAddressFailure(t *testing.T) {
	f := newNativeInterfaceTestFixture()
	f.addressError = errNativeInterfaceTestFailure

	observed, err := f.observe(t.Context())

	assertEmptyNativeInterfaceObservation(t, observed)

	if !errors.Is(err, errGuestInterfaceUnavailable) ||
		!errors.Is(err, errNativeInterfaceTestFailure) ||
		f.lookupCalls != 1 ||
		f.addressCalls != 1 {
		t.Fatalf("address failure not preserved: %v", err)
	}
}

func TestNativeGuestInterfaceMissingIdentity(t *testing.T) {
	f := newNativeInterfaceTestFixture()
	f.interfaceValue = nil

	observed, err := f.observe(t.Context())

	assertEmptyNativeInterfaceObservation(t, observed)

	if !errors.Is(err, errGuestInterfaceUnavailable) ||
		f.lookupCalls != 1 ||
		f.addressCalls != 0 {
		t.Fatalf("missing interface identity accepted: %v", err)
	}
}

func TestNativeGuestInterfaceWrongIdentity(t *testing.T) {
	f := newNativeInterfaceTestFixture()
	f.interfaceValue.Name = "eth0"

	observed, err := f.observe(t.Context())

	assertEmptyNativeInterfaceObservation(t, observed)

	if !errors.Is(err, errGuestInterfaceUnavailable) ||
		f.lookupCalls != 1 ||
		f.addressCalls != 0 {
		t.Fatalf("wrong interface identity accepted: %v", err)
	}
}

func TestNativeGuestInterfaceInvalidIndex(t *testing.T) {
	f := newNativeInterfaceTestFixture()
	f.interfaceValue.Index = 0

	observed, err := f.observe(t.Context())

	assertEmptyNativeInterfaceObservation(t, observed)

	if !errors.Is(err, errGuestInterfaceUnavailable) ||
		f.lookupCalls != 1 ||
		f.addressCalls != 0 {
		t.Fatalf("invalid interface index accepted: %v", err)
	}
}

func TestNativeGuestInterfaceMalformedAddresses(t *testing.T) {
	cases := []struct {
		name  string
		value net.Addr
	}{
		{
			name: "nil address",
		},
		{
			name:  "typed nil address",
			value: (*net.IPNet)(nil),
		},
		{
			name: "unsupported address type",
			value: &net.IPAddr{
				IP: net.ParseIP("192.168.127.2"),
			},
		},
		{
			name: "missing IP",
			value: &net.IPNet{
				Mask: net.CIDRMask(24, 32),
			},
		},
		{
			name: "noncontiguous mask",
			value: &net.IPNet{
				IP:   net.IP{192, 168, 127, 2},
				Mask: net.IPMask{255, 0, 255, 0},
			},
		},
		{
			name: "IPv6 address with IPv4 mask",
			value: &net.IPNet{
				IP:   net.ParseIP("fe80::1234"),
				Mask: net.CIDRMask(24, 32),
			},
		},
		{
			name: "IPv4 address with IPv6 mask",
			value: &net.IPNet{
				IP:   net.IP{192, 168, 127, 2},
				Mask: net.CIDRMask(64, 128),
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newNativeInterfaceTestFixture()

			f.addressValues = append(f.addressValues, tc.value)

			observed, err := f.observe(t.Context())

			assertEmptyNativeInterfaceObservation(t, observed)

			if !errors.Is(err, errGuestInterfaceUnavailable) ||
				f.addressCalls != 1 {
				t.Fatalf("malformed address accepted: %v", err)
			}
		})
	}
}

func TestNativeGuestInterfaceCancelledBeforeStart(t *testing.T) {
	f := newNativeInterfaceTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	observed, err := f.observe(ctx)

	assertEmptyNativeInterfaceObservation(t, observed)

	if !errors.Is(err, context.Canceled) ||
		f.lookupCalls != 0 ||
		f.addressCalls != 0 {
		t.Fatalf("cancelled observation started: %v", err)
	}
}

func TestNativeGuestInterfaceCancelledAfterLookup(t *testing.T) {
	f := newNativeInterfaceTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.afterLookup = cancel

	observed, err := f.observe(ctx)

	assertEmptyNativeInterfaceObservation(t, observed)

	if !errors.Is(err, context.Canceled) ||
		f.lookupCalls != 1 ||
		f.addressCalls != 0 {
		t.Fatalf("address observation started after cancellation: %v", err)
	}
}

func TestNativeGuestInterfaceCancelledAfterAddresses(t *testing.T) {
	f := newNativeInterfaceTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.afterAddresses = cancel

	observed, err := f.observe(ctx)

	assertEmptyNativeInterfaceObservation(t, observed)

	if !errors.Is(err, context.Canceled) ||
		f.lookupCalls != 1 ||
		f.addressCalls != 1 {
		t.Fatalf("cancelled address observation published: %v", err)
	}
}

func TestNativeGuestInterfaceInvalidDependencies(t *testing.T) {
	f := newNativeInterfaceTestFixture()

	cases := []struct {
		name          string
		ctx           context.Context
		interfaceName string
		lookup        guestInterfaceLookup
		addresses     guestInterfaceAddresses
	}{
		{
			name:          "nil context",
			interfaceName: "hvconnect0",
			lookup:        f.lookup,
			addresses:     f.addresses,
		},
		{
			name:      "empty name",
			ctx:       t.Context(),
			lookup:    f.lookup,
			addresses: f.addresses,
		},
		{
			name:          "missing lookup",
			ctx:           t.Context(),
			interfaceName: "hvconnect0",
			addresses:     f.addresses,
		},
		{
			name:          "missing address observer",
			ctx:           t.Context(),
			interfaceName: "hvconnect0",
			lookup:        f.lookup,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			observed, err := observeGuestInterfaceWith(
				tc.ctx,
				tc.interfaceName,
				tc.lookup,
				tc.addresses,
			)

			assertEmptyNativeInterfaceObservation(t, observed)

			if !errors.Is(err, errGuestInterfaceUnavailable) ||
				f.lookupCalls != 0 ||
				f.addressCalls != 0 {
				t.Fatalf("invalid observation dependencies: %v", err)
			}
		})
	}
}
